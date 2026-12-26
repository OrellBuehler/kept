// Package mcp is the MCP server at /api/mcp (Streamable HTTP, stateless, JSON
// answers): its gate, the protocol and the tools.
package mcp

import (
	"context"
	"net/url"
	"os"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/externalapi"
	"github.com/OrellBuehler/kept/server/internal/oauth"
	"github.com/OrellBuehler/kept/server/internal/web"
)

// RequestsPerMinute per credential. A model's turn is several requests
// (initialize, the notification, tools/list, each tools/call), so this is higher
// than the REST limit.
const RequestsPerMinute = 300

var tokenLimiter = auth.NewLimiter(60_000, RequestsPerMinute, auth.Unlimited, auth.Unlimited)

// ResetLimiters forgets every count. Tests only.
func ResetLimiters() { tokenLimiter.Reset() }

// Challenge is that of a 401. It names the protected-resource metadata, where an
// OAuth-capable client finds the authorization server (RFC 9728); invalidToken
// marks that a credential was presented and refused (RFC 6750).
func Challenge(origin string, invalidToken bool) string {
	parts := []string{`Bearer realm="kept"`}
	if invalidToken {
		parts = append(parts, `error="invalid_token"`)
	}
	return strings.Join(append(parts, `resource_metadata="`+oauth.ResourceMetadataURLOf(origin)+`"`), ", ")
}

// originRefused: the transport requires the server to validate Origin so that a
// web page cannot reach a server on a home network through DNS rebinding. A
// request without an Origin (every non-browser client) passes. One with an
// origin must be this instance's configured ORIGIN or listed in
// KEPT_MCP_ALLOWED_ORIGINS. Without ORIGIN the request's own Host is
// attacker-controlled under DNS rebinding, so it is never trusted as our own.
func originRefused(e *web.Event) bool {
	values := e.Header.Values("Origin")
	if len(values) == 0 {
		return false
	}
	origin := strings.Join(values, ", ")
	if own := oauth.ConfiguredOrigin(); own != "" && origin == own {
		return false
	}
	for _, allowed := range strings.Split(os.Getenv("KEPT_MCP_ALLOWED_ORIGINS"), ",") {
		if allowed = strings.TrimRight(strings.TrimSpace(allowed), "/"); allowed != "" && origin == allowed {
			return false
		}
	}
	return true
}

// authenticate turns the credential of a request into a grant. An OAuth access
// token is recognised by its prefix and checked against its connection;
// everything else is an API token. Both pass the same per-address refusal budget
// and a per-credential request limit.
func authenticate(e *web.Event) (*auth.Grant, *web.Response, error) {
	origin := externalapi.PublicOrigin(e.URL)
	credentials := externalapi.Credentials{
		Requests:          tokenLimiter,
		Challenge:         Challenge(origin, false),
		RejectedChallenge: Challenge(origin, true),
		Verify:            auth.VerifyAPIToken,
	}
	grant := auth.GrantFromAPIToken
	if oauth.IsAccessToken(web.BearerToken(e)) {
		requestURL := *e.URL
		credentials.Verify = verifyAccess(&requestURL)
		grant = auth.GrantFromConnection
	}
	token, refused, err := externalapi.Authenticate(e, credentials)
	if err != nil || refused != nil {
		return nil, refused, err
	}
	return grant(token), nil, nil
}

func verifyAccess(requestURL *url.URL) func(context.Context, string) (auth.Verification, error) {
	return func(ctx context.Context, presented string) (auth.Verification, error) {
		return oauth.VerifyAccessToken(ctx, presented, requestURL)
	}
}

// gate authenticates /api/mcp: only `Authorization: Bearer` counts (an API token
// or an OAuth access token), cookies never do. Applies to every method and path
// under the prefix. Everything the request changes is attributed to this
// connection in the change log.
func gate(e *web.Event, next func(e *web.Event) *web.Response) *web.Response {
	e.Cookies, e.User, e.Session, e.Grant = web.NewCookies(nil), nil, nil, nil
	if originRefused(e) {
		return web.NoStore(web.Message(403, "This origin is not allowed."))
	}
	grant, refused, err := authenticate(e)
	if err != nil {
		return web.Failed(e, err)
	}
	if refused != nil {
		return web.NoStore(refused)
	}
	e.Grant = grant
	e.Ctx = audit.As(e.Ctx, grant.Actor(audit.MCP))
	return web.NoStore(web.AsJSONError(next(e)))
}

func init() {
	web.MCPGate = gate
	web.RegisterEndpoint(web.Endpoint{Route: "api/mcp", Methods: map[string]web.Handler{"POST": serve, "GET": serve, "DELETE": serve}})
}
