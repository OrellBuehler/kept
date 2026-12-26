package oauth

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/scopes"
	"github.com/OrellBuehler/kept/server/internal/weburl"
)

type Client struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	RedirectURIs []string   `json:"redirectUris"`
	ClientURI    *string    `json:"clientUri"`
	CreatedAt    db.Instant `json:"createdAt"`
	UpdatedAt    db.Instant `json:"updatedAt"`
}

type ClientMetadata struct {
	Name         string   `json:"name"`
	RedirectURIs []string `json:"redirectUris"`
	ClientURI    *string  `json:"clientUri"`
}

var grantTypes = []string{"authorization_code", "refresh_token"}

// CleanClientName: names are shown to the owner as the application's own words,
// so control and formatting characters (a right-to-left override, zero-width
// characters) are removed, whitespace collapsed and the length bounded.
func CleanClientName(raw string) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.C, unicode.Zl, unicode.Zp) || unassigned(r) {
			return -1
		}
		return r
	}, raw)
	name := js.Trim(js.Head(js.Trim(js.CollapseSpace(cleaned)), ClientNameMax))
	if name == "" {
		return "Unnamed application"
	}
	return name
}

// unicode.C has no table for the code points that are not assigned (category Cn).
func unassigned(r rune) bool {
	return !unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S, unicode.Z, unicode.C)
}

func invalidMetadata(description string) *Error {
	return oauthError("invalid_client_metadata", description)
}

// ParseRegistration validates the metadata of a registration request (RFC
// 7591), decoded from JSON. Only what Kept acts on is read; everything else
// (logo, policy links, software ids, scope) is ignored and never stored or
// shown. What Kept would have to refuse (a secret-based authentication method,
// other grant types) is an error, not silently dropped, so a client never
// believes it holds something it does not.
func ParseRegistration(body any) (*ClientMetadata, error) {
	object, isObject := body.(map[string]any)
	if !isObject {
		return nil, invalidMetadata("The request is invalid.")
	}
	p := form.ParseJSON(object)
	// list reads an array of at most `length` UTF-16 units per item.
	list := func(name string, length int) []string {
		out := p.Strings(name)
		for i, v := range out {
			p.Text(name+"."+strconv.Itoa(i), v).Max(length)
		}
		return out
	}
	var uris []string
	if _, sent := p.Raw("redirect_uris"); !sent {
		p.Abort("redirect_uris", form.Expected("array", nil, false))
	} else {
		uris = list("redirect_uris", RedirectURIMax)
		if uris != nil && p.OK() {
			if len(uris) == 0 {
				p.Fail("redirect_uris", "At least one redirect URI is required.")
			} else if len(uris) > MaxRedirectURIs {
				p.Fail("redirect_uris", "At most "+strconv.Itoa(MaxRedirectURIs)+" redirect URIs.")
			}
		}
	}
	p.Maybe("client_name").Max(1000)
	clientURI := p.Maybe("client_uri").Max(ClientURIMax).Ptr()
	method := p.Maybe("token_endpoint_auth_method").Max(64).Ptr()
	var lists [2][]string
	for i, name := range []string{"grant_types", "response_types"} {
		lists[i] = list(name, 100)
		if len(lists[i]) > 10 {
			p.Fail(name, "Too big: expected array to have <=10 items")
		}
	}
	grants, responses := lists[0], lists[1]
	if !p.OK() {
		issue := p.Issues()[0]
		field, _, _ := strings.Cut(issue.Path, ".")
		if field == "redirect_uris" {
			return nil, oauthError("invalid_redirect_uri", issue.Message)
		}
		return nil, invalidMetadata(field + " is invalid.")
	}
	if method != nil && *method != "none" {
		return nil, invalidMetadata("Only public clients are supported: token_endpoint_auth_method must be none.")
	}
	if slices.ContainsFunc(grants, func(g string) bool { return !slices.Contains(grantTypes, g) }) {
		return nil, invalidMetadata("Only the authorization_code and refresh_token grant types are supported.")
	}
	if grants != nil && !slices.Contains(grants, "authorization_code") {
		return nil, invalidMetadata("The authorization_code grant type is required.")
	}
	if slices.ContainsFunc(responses, func(t string) bool { return t != "code" }) {
		return nil, invalidMetadata("Only the code response type is supported.")
	}
	meta := &ClientMetadata{RedirectURIs: []string{}}
	for _, uri := range uris {
		if !slices.Contains(meta.RedirectURIs, uri) {
			meta.RedirectURIs = append(meta.RedirectURIs, uri)
		}
	}
	for _, uri := range meta.RedirectURIs {
		if checked := CheckRedirectURI(uri); !checked.OK {
			return nil, oauthError("invalid_redirect_uri", "A redirect URI "+checked.Reason+".")
		}
	}
	if clientURI != nil && *clientURI != "" {
		u, ok := weburl.Parse(*clientURI)
		if !ok || !u.IsHTTP() {
			return nil, invalidMetadata("client_uri must be an http or https URL.")
		}
		href := u.String()
		meta.ClientURI = &href
	}
	name, _ := object["client_name"].(string)
	meta.Name = CleanClientName(name)
	return meta, nil
}

var clientColumns = db.Cols[model.OauthClient]("c")

const unconnected = "NOT EXISTS (SELECT 1 FROM mcp_connections m WHERE m.client_id = "

func clientOf(row model.OauthClient) (*Client, error) {
	c := &Client{ID: row.ID, Name: row.Name, ClientURI: row.ClientUri, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
	return c, row.RedirectUris.Into(&c.RedirectURIs)
}

// RegisterClient stores a client. Registration is open, so the table is
// bounded: unused clients are swept first, then a full table evicts the oldest
// client without a connection, and refuses only when every client has one.
func RegisterClient(ctx context.Context, meta ClientMetadata) (*Client, error) {
	return db.TxValue(ctx, "oauth-clients", func(ctx context.Context) (*Client, error) {
		if err := SweepUnusedClients(ctx); err != nil {
			return nil, err
		}
		count, err := db.Value[int64](ctx, "SELECT count(*) FROM oauth_clients")
		if err != nil {
			return nil, err
		}
		if count >= MaxClients {
			// Open registration must not be a way to lock everyone else out for a
			// day: the oldest client nobody has connected through makes room.
			oldest, err := db.First[string](ctx, "SELECT c.id FROM oauth_clients c WHERE "+unconnected+"c.id) ORDER BY c.created_at, c.id LIMIT 1")
			if err != nil {
				return nil, err
			}
			if oldest == nil {
				return nil, &Error{Code: "temporarily_unavailable", Description: "Too many applications are registered. Try again later.",
					Status: 503, Headers: map[string]string{"Retry-After": "3600"}}
			}
			if _, err := db.Delete(ctx, "oauth_clients", "id = ?", *oldest); err != nil {
				return nil, err
			}
		}
		now := clock.Now()
		row, err := db.InsertRow[model.OauthClient](ctx, "oauth_clients", db.Values{
			"created_at": now, "updated_at": now,
			"name": meta.Name, "redirect_uris": scopes.List(meta.RedirectURIs).DB(), "client_uri": meta.ClientURI,
		})
		if err != nil {
			return nil, err
		}
		return clientOf(*row)
	})
}

// GetClient is the registered client, or nil.
func GetClient(ctx context.Context, id string) (*Client, error) {
	if id == "" || js.Len(id) > 128 {
		return nil, nil
	}
	row, err := db.First[model.OauthClient](ctx, "SELECT "+clientColumns+" FROM oauth_clients c WHERE c.id = ?", id)
	if row == nil || err != nil {
		return nil, err
	}
	return clientOf(*row)
}

// SweepUnusedClients removes clients nobody connected through after UnusedClientTTLMs.
func SweepUnusedClients(ctx context.Context) error {
	_, err := db.Delete(ctx, "oauth_clients", "created_at < ? AND "+unconnected+"oauth_clients.id)", clock.Now().Add(-UnusedClientTTLMs))
	return err
}
