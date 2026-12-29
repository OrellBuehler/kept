package oauth

import (
	"context"
	"net/url"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/scopes"
	"github.com/OrellBuehler/kept/server/internal/weburl"
)

// The authorization endpoint's logic. A request is validated once, when it
// arrives (client, redirect URI, PKCE, resource), and stored for the signed-in
// user. The consent page only ever refers to that stored request by its id:
// nothing the browser submits later can change the client, the redirect URI,
// the challenge or the resource the code is bound to.

// Parameters that must not be repeated (RFC 6749 section 3.1).
var singleValued = []string{"client_id", "redirect_uri", "response_type", "scope", "state", "code_challenge", "code_challenge_method"}

// Kinds of a BeginResult.
const (
	// Invalid: the client or its redirect URI cannot be trusted: show an error, redirect nowhere.
	Invalid = "invalid"
	// Redirect: the request is wrong but the redirect URI is trusted: tell the client.
	Redirect = "redirect"
	// Consent: the request is stored for this user; send them to the consent page.
	Consent = "consent"
)

type BeginResult struct {
	Kind     string
	Message  string
	Location string
	ID       string
}

func (r BeginResult) JSONObject() jsonx.Object {
	key, value := "id", r.ID
	switch r.Kind {
	case Invalid:
		key, value = "message", r.Message
	case Redirect:
		key, value = "location", r.Location
	}
	return jsonx.Object{{Key: "kind", Value: r.Kind}, {Key: key, Value: value}}
}

// redirectWith is redirectURI with the parameters added to its query (an
// existing query is kept).
func redirectWith(redirectURI string, params []weburl.Param) (string, error) {
	u, ok := weburl.Parse(redirectURI)
	if !ok {
		return "", errs.New(errs.Invalid, "The redirect address is not a URL.")
	}
	u.SetQuery(params)
	return u.String(), nil
}

// errorRedirect is an error response to the client (RFC 6749 section
// 4.1.2.1); `iss` per RFC 9207. Only a loopback redirect address (the app on
// this very device) is sent the error. A request that never reached the consent
// page must not make a signed-in owner's browser jump to any other registered
// address, so there the owner sees the error instead.
func errorRedirect(redirectURI, issuer, code, description string, state []string) (BeginResult, error) {
	if !DescribeRedirectURI(redirectURI).Loopback {
		return BeginResult{Kind: Invalid, Message: description}, nil
	}
	params := []weburl.Param{{"error", code}, {"error_description", description}}
	if len(state) > 0 {
		params = append(params, weburl.Param{"state", state[0]})
	}
	location, err := redirectWith(redirectURI, append(params, weburl.Param{"iss", issuer}))
	return BeginResult{Kind: Redirect, Location: location}, err
}

// BeginAuthorization validates a request to the authorization endpoint and
// stores it for the signed-in user.
func BeginAuthorization(ctx context.Context, userID string, params url.Values, requestURL *url.URL) (BeginResult, error) {
	invalid := func(message string) (BeginResult, error) { return BeginResult{Kind: Invalid, Message: message}, nil }
	for _, name := range singleValued {
		if len(params[name]) > 1 {
			return invalid("The request repeats a parameter.")
		}
	}
	if params.Get("client_id") == "" {
		return invalid("The request names no application.")
	}
	client, err := GetClient(ctx, params.Get("client_id"))
	if err != nil {
		return BeginResult{}, err
	}
	if client == nil {
		return invalid("This application is not registered with this server. Remove the server in the application and add it again.")
	}
	redirectURI := params.Get("redirect_uri")
	if !params.Has("redirect_uri") {
		if len(client.RedirectURIs) != 1 || client.RedirectURIs[0] == "" {
			return invalid("The request has no redirect address.")
		}
		redirectURI = client.RedirectURIs[0]
	} else if !MatchRedirectURI(client.RedirectURIs, redirectURI) {
		return invalid("The redirect address does not match the one this application registered.")
	}

	// From here on the redirect address is the client's own: a loopback one is told of problems, any other shows an error page.
	issuer := IssuerOf(requestURL)
	var state []string
	if params.Has("state") {
		state = params["state"][:1]
	}
	fail := func(code, description string) (BeginResult, error) {
		return errorRedirect(redirectURI, issuer, code, description, state)
	}
	if state != nil && js.Len(state[0]) > StateMax {
		return errorRedirect(redirectURI, issuer, "invalid_request", "The state parameter is too long.", nil)
	}
	if params.Get("response_type") != "code" {
		return fail("unsupported_response_type", "Only the code response type is supported.")
	}
	challenge := params.Get("code_challenge")
	if !codeChallenge.MatchString(challenge) {
		return fail("invalid_request", "A PKCE code_challenge (S256) is required.")
	}
	if params.Get("code_challenge_method") != "S256" {
		return fail("invalid_request", "The code_challenge_method must be S256.")
	}
	if slices.ContainsFunc(params["resource"], func(r string) bool { return js.Len(r) > ResourceParamMax || !IsMCPResource(r, requestURL) }) {
		return fail("invalid_target", "The resource is not this server's MCP endpoint.")
	}
	if js.Len(params.Get("scope")) > ScopeParamMax {
		return fail("invalid_scope", "The scope parameter is too long.")
	}

	id, err := db.TxValue(ctx, "oauth-authorizations:"+userID, func(ctx context.Context) (string, error) {
		pending, err := db.All[string](ctx, "SELECT id FROM oauth_authorizations WHERE user_id = ? AND code_hash IS NULL ORDER BY created_at, id", userID)
		if err != nil {
			return "", err
		}
		if drop := len(pending) - (MaxPendingRequestsPerUser - 1); drop > 0 {
			if _, err := db.Delete(ctx, "oauth_authorizations", "id IN (?)", pending[:drop]); err != nil {
				return "", err
			}
		}
		var stored *string
		if state != nil {
			stored = &state[0]
		}
		return db.Insert(ctx, "oauth_authorizations", db.Values{
			"user_id": userID, "client_id": client.ID, "redirect_uri": redirectURI, "state": stored, "code_challenge": challenge,
			"resource": MCPResourceOf(requestURL), "requested_scopes": db.ToJSON(ParseScopeParam(params.Get("scope"))),
			"expires_at": clock.Now().Add(PendingRequestTTLMs),
		})
	})
	return BeginResult{Kind: Consent, ID: id}, err
}

type PendingConsent struct {
	ID                 string  `json:"id"`
	ClientName         string  `json:"clientName"`
	ClientURI          *string `json:"clientUri"`
	RedirectURI        string  `json:"redirectUri"`
	RedirectHost       string  `json:"redirectHost"`
	RedirectIsLoopback bool    `json:"redirectIsLoopback"`
	// Scopes to tick: what the client asked for, else every read permission.
	Scopes         []string `json:"scopes"`
	AskedForScopes bool     `json:"askedForScopes"`
}

var authorizationColumns = db.Cols[model.OauthAuthorization]("")

// pendingRequest is the user's stored request that is still waiting for
// consent and its client, or nil.
func pendingRequest(ctx context.Context, userID, id string) (*model.OauthAuthorization, *Client, error) {
	row, err := db.First[model.OauthAuthorization](ctx, "SELECT "+authorizationColumns+" FROM oauth_authorizations WHERE user_id = ? AND id = ? AND code_hash IS NULL", userID, id)
	if row == nil || err != nil || row.ExpiresAt <= clock.Now() {
		return nil, nil, err
	}
	client, err := GetClient(ctx, row.ClientID)
	if client == nil || err != nil || !MatchRedirectURI(client.RedirectURIs, row.RedirectUri) {
		return nil, nil, err
	}
	return row, client, nil
}

// LoadPendingConsent is what the consent page shows, or nil.
func LoadPendingConsent(ctx context.Context, userID, id string) (*PendingConsent, error) {
	if id == "" || js.Len(id) > 128 {
		return nil, nil
	}
	row, client, err := pendingRequest(ctx, userID, id)
	if row == nil || err != nil {
		return nil, err
	}
	var requested []string
	if err := row.RequestedScopes.Into(&requested); err != nil {
		return nil, err
	}
	asked := len(requested) > 0
	if !asked {
		requested = slices.Clone(DefaultScopes)
	}
	where := DescribeRedirectURI(row.RedirectUri)
	return &PendingConsent{
		ID: row.ID, ClientName: client.Name, ClientURI: client.ClientURI, RedirectURI: row.RedirectUri,
		RedirectHost: where.Host, RedirectIsLoopback: where.Loopback, Scopes: requested, AskedForScopes: asked,
	}, nil
}

func expiredRequest() error {
	return errs.New(errs.NotFoundCode, "This sign-in request has expired. Start again from the application.")
}

func answerParams(state *string, issuer string, first ...weburl.Param) []weburl.Param {
	if state != nil {
		first = append(first, weburl.Param{"state", *state})
	}
	return append(first, weburl.Param{"iss", issuer})
}

// ApproveAuthorization stores the owner's choice and a one-time code on the
// stored request, and returns where to send the browser. Everything the code is
// bound to comes from the stored request.
func ApproveAuthorization(ctx context.Context, userID, id string, choice auth.TokenAccess, requestURL *url.URL) (string, error) {
	code := NewAuthorizationCode()
	return db.TxValue(ctx, "oauth-authorizations:"+userID, func(ctx context.Context) (string, error) {
		now := clock.Now()
		row, client, err := pendingRequest(ctx, userID, id)
		if err != nil {
			return "", err
		}
		if row == nil {
			return "", expiredRequest()
		}
		active, err := CountActiveConnections(ctx, userID)
		if err != nil {
			return "", err
		}
		if err := AssertConnectionRoom(active); err != nil {
			return "", err
		}
		if err := auth.AssertExpiry(choice.ExpiresAt); err != nil {
			return "", err
		}
		if err := auth.AssertOwnRestrictions(ctx, userID, choice.CategoryIDs, choice.AccountIDs); err != nil {
			return "", err
		}
		approved, err := db.UpdateRows[string](ctx, "oauth_authorizations", db.Values{
			"code_hash": HashSecret(code), "approved_at": now, "expires_at": now.Add(CodeTTLMs),
			"scopes": db.ToJSON(choice.Scopes), "category_ids": scopes.List(choice.CategoryIDs).DB(),
			"account_ids": scopes.List(choice.AccountIDs).DB(), "hidden_fields": scopes.List(choice.HiddenFields).DB(),
			"connection_expires_at": choice.ExpiresAt,
		}, "id = ? AND code_hash IS NULL", row.ID)
		if err != nil {
			return "", err
		}
		if len(approved) == 0 {
			return "", expiredRequest()
		}
		// The connection itself is recorded when the app redeems the code, as the app;
		// this is who allowed it, and from which sign-in.
		if _, err := audit.Record(ctx, audit.Entry{UserID: userID, Action: "mcp_connection.allow", EntityID: row.ID, Summary: &client.Name}); err != nil {
			return "", err
		}
		return redirectWith(row.RedirectUri, answerParams(row.State, IssuerOf(requestURL), weburl.Param{"code", code}))
	})
}

// DenyAuthorization drops the stored request and tells the client `access_denied`.
func DenyAuthorization(ctx context.Context, userID, id string, requestURL *url.URL) (string, error) {
	type answer struct {
		RedirectURI string  `db:"redirect_uri"`
		State       *string `db:"state"`
	}
	row, err := db.First[answer](ctx, "DELETE FROM oauth_authorizations WHERE user_id = ? AND id = ? AND code_hash IS NULL RETURNING redirect_uri, state", userID, id)
	if err != nil {
		return "", err
	}
	if row == nil {
		return "", expiredRequest()
	}
	return redirectWith(row.RedirectURI, answerParams(row.State, IssuerOf(requestURL),
		weburl.Param{"error", "access_denied"}, weburl.Param{"error_description", "The owner did not allow access."}))
}

// SweepAuthorizations removes requests and codes that were never used or are long past.
func SweepAuthorizations(ctx context.Context) error {
	_, err := db.Delete(ctx, "oauth_authorizations", "expires_at < ?", clock.Now().Add(-AuthorizationRetentionMs))
	return err
}
