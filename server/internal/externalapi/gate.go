// Package externalapi is the token REST API under /api/external/v1: its gate,
// its lists and lookups (which the MCP server shares) and the links companion
// apps attach to bills and transactions.
package externalapi

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/web"
)

const (
	// RequestsPerMinute per token.
	RequestsPerMinute = 120
	// AuthFailuresPerIP: rejected tokens per client address per window before that address is told to back off.
	AuthFailuresPerIP = 20
)

var (
	// tokenLimiter counts every request of a token (never refunded); the "failures" of this limiter are requests.
	tokenLimiter = auth.NewLimiter(60_000, RequestsPerMinute, auth.Unlimited, auth.Unlimited)
	// authFailureLimiter counts presented tokens that were refused; a request that authenticates gives its attempt back.
	authFailureLimiter = auth.NewLimiter(auth.WindowMs, AuthFailuresPerIP, AuthFailuresPerIP, auth.Unlimited)
)

// ResetLimiters forgets every count. Tests only.
func ResetLimiters() {
	tokenLimiter.Reset()
	authFailureLimiter.Reset()
}

// Credentials is what a token surface needs to check a bearer credential.
type Credentials struct {
	// Requests limits the calls of one credential.
	Requests *auth.Limiter
	// Challenge of a 401; "" for the default one.
	Challenge string
	// RejectedChallenge is that of a 401 for a credential that was presented and refused.
	RejectedChallenge string
	// Verify looks the presented string up.
	Verify func(ctx context.Context, presented string) (auth.Verification, error)
}

// Authenticate checks the bearer credential of a token surface: the address's
// budget for refused credentials, the credential itself and its request limit.
// Shared by the external API and the MCP server, so every surface protects the
// same way and shares the per-address budget. The response is nil when the
// credential is good.
func Authenticate(e *web.Event, c Credentials) (auth.CredentialAuth, *web.Response, error) {
	var none auth.CredentialAuth
	presented := web.BearerToken(e)
	if presented == "" {
		return none, web.Unauthorized("A bearer token is required.", c.Challenge), nil
	}
	ip := auth.ClientKey(e.Address)
	attempt := authFailureLimiter.Acquire(ip, ip)
	if !attempt.Allowed {
		return none, web.TooManyRequests(attempt.RetryAfterMs, "Too many rejected tokens, try again later."), nil
	}
	verified, err := c.Verify(e.Ctx, presented)
	if err != nil {
		attempt.Release()
		return none, nil, err
	}
	if !verified.OK {
		// A token that exists but is revoked or expired is a stale client, not a guess: it
		// must not burn the address's budget and lock out clients with valid tokens.
		if verified.Reason != "invalid" {
			attempt.Release()
		}
		message := "The token is not valid."
		switch verified.Reason {
		case "revoked":
			message = "This token has been revoked."
		case "expired":
			message = "This token has expired."
		}
		challenge := c.RejectedChallenge
		if challenge == "" {
			challenge = c.Challenge
		}
		return none, web.Unauthorized(message, challenge), nil
	}
	attempt.Release()
	if rate := c.Requests.Acquire(verified.Token.ID, verified.Token.ID); !rate.Allowed {
		return none, web.TooManyRequests(rate.RetryAfterMs, "Rate limit exceeded."), nil
	}
	return verified.Token, nil, nil
}

type tokenKey struct{}

// gate authenticates /api/external/v1: only `Authorization: Bearer kept_…`
// counts. Cookies are never read and no user is signed in, so no session-only
// handler can be reached with a token (nor a token handler with a cookie).
// Applies to every method and every path under the prefix, routed or not.
func gate(e *web.Event, next func(e *web.Event) *web.Response) *web.Response {
	e.Cookies, e.User, e.Session, e.Grant = web.NewCookies(nil), nil, nil, nil
	token, refused, err := Authenticate(e, Credentials{Requests: tokenLimiter, Verify: auth.VerifyAPIToken})
	if err != nil {
		return web.Failed(e, err)
	}
	if refused != nil {
		return refused
	}
	e.Grant = auth.GrantFromAPIToken(token)
	e.Ctx = context.WithValue(audit.As(e.Ctx, e.Grant.Actor(audit.API)), tokenKey{}, token)
	return web.NoStore(web.AsJSONError(next(e)))
}

func init() { web.ExternalAPIGate = gate }
