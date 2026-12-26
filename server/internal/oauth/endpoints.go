package oauth

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/web"
	"github.com/OrellBuehler/kept/server/internal/weburl"
)

// The request handlers of the public endpoints (metadata, registration, token,
// revocation). Every answer, error or not, carries the CORS headers: a
// browser-based client must be able to read why a request failed.
//
// CORS: these carry no cookie and no ambient credential (a public client proves
// itself with the single-use code and its PKCE verifier, in the body), so any
// origin may read the answer and `Access-Control-Allow-Credentials` is never
// sent. That is not access control: a page that can reach this server can ask
// for a token only with a code it was given. The authorization endpoint is a
// browser navigation with the owner's session cookie and has no CORS headers.

var corsHeaders = [][2]string{
	{"Access-Control-Allow-Origin", "*"},
	{"Access-Control-Allow-Methods", "GET, POST, OPTIONS"},
	{"Access-Control-Allow-Headers", "content-type, authorization, mcp-protocol-version"},
	{"Access-Control-Max-Age", "86400"},
}

func withCORS(r *web.Response) *web.Response {
	for _, h := range corsHeaders {
		r.Set(h[0], h[1])
	}
	return r
}

func Preflight(*web.Event) (*web.Response, error) {
	return withCORS(web.NewResponse(204, "", nil)), nil
}

const jsonType = "application/json;charset=utf-8"

// a JSON answer that must not be cached (tokens, registrations).
func oauthJSON(status int, body any) *web.Response {
	return withCORS(web.NewResponse(status, jsonType, jsonx.Marshal(body)).Set("Cache-Control", "no-store").Set("Pragma", "no-cache"))
}

// MetadataJSON is a cacheable public metadata document.
func MetadataJSON(body any) *web.Response {
	return withCORS(web.NewResponse(200, jsonType, jsonx.Marshal(body)).Set("Cache-Control", "public, max-age=300"))
}

var (
	// TokenFailureLimiter counts failed token calls per address; a success gives its attempt back.
	TokenFailureLimiter = auth.NewLimiter(auth.WindowMs, TokenFailuresPerIP, TokenFailuresPerIP, auth.Unlimited)
	// RegistrationLimiter counts registrations per address and hour; never refunded.
	RegistrationLimiter = auth.NewLimiter(hourMs, RegistrationsPerHour, RegistrationsPerHour, auth.Unlimited)
	// RevocationLimiter counts revocations per address; they never fail, so this only bounds the work.
	RevocationLimiter = auth.NewLimiter(auth.WindowMs, 120, 120, auth.Unlimited)
)

// acquire takes one attempt of the address from the limiter.
func acquire(limiter *auth.Limiter, e *web.Event) (*auth.Attempt, error) {
	ip := auth.ClientKey(e.Address)
	attempt := limiter.Acquire(ip, ip)
	if !attempt.Allowed {
		return nil, &Error{Code: "temporarily_unavailable", Description: "Too many requests, try again later.", Status: 429,
			Headers: map[string]string{"Retry-After": strconv.FormatInt(max(1, (attempt.RetryAfterMs+999)/1000), 10)}}
	}
	return attempt, nil
}

func bodyText(e *web.Event) (string, error) {
	declared, err := strconv.ParseFloat(e.Header.Get("Content-Length"), 64)
	if err == nil && declared > MaxBodyBytes || len(e.Body) > MaxBodyBytes {
		return "", &Error{Code: "invalid_request", Description: "The request body is too large.", Status: 413}
	}
	return strings.ToValidUTF8(string(e.Body), "\uFFFD"), nil
}

// readForm reads an `application/x-www-form-urlencoded` body. A repeated field
// is refused (RFC 6749 section 3.2), except `resource`, where only the first
// counts: the token is bound to this server's MCP endpoint whatever else is named.
func readForm(e *web.Event) (*form.Form, error) {
	if !strings.HasPrefix(strings.ToLower(e.Header.Get("Content-Type")), "application/x-www-form-urlencoded") {
		return nil, oauthError("invalid_request", "The content type must be application/x-www-form-urlencoded.")
	}
	text, err := bodyText(e)
	if err != nil {
		return nil, err
	}
	sent, err := e.Form()
	if err != nil {
		// A stray "%" is kept as it is, not refused.
		sent = &form.Form{}
		for _, p := range weburl.ParseQuery(text) {
			sent.Add(p[0], p[1])
		}
	}
	out := &form.Form{}
	for _, entry := range sent.Entries {
		if !out.Has(entry.Name) {
			out.Add(entry.Name, entry.Value)
		} else if entry.Name != "resource" {
			return nil, oauthError("invalid_request", "A parameter is repeated.")
		}
	}
	return out, nil
}

// answer turns an *Error into its response.
func answer(handle web.Handler) web.Handler {
	return func(e *web.Event) (*web.Response, error) {
		res, err := handle(e)
		if refusal, ok := err.(*Error); ok {
			return withCORS(refusal.Response()), nil
		}
		return res, err
	}
}

// HandleRegister (RFC 7591): open registration of public clients; every field
// validated, the table bounded.
var HandleRegister = answer(func(e *web.Event) (*web.Response, error) {
	if _, err := acquire(RegistrationLimiter, e); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(strings.ToLower(e.Header.Get("Content-Type")), "application/json") {
		return nil, invalidMetadata("The content type must be application/json.")
	}
	text, err := bodyText(e)
	if err != nil {
		return nil, err
	}
	var body any
	if json.Unmarshal([]byte(text), &body) != nil {
		return nil, invalidMetadata("The body is not valid JSON.")
	}
	meta, err := ParseRegistration(body)
	if err != nil {
		return nil, err
	}
	client, err := RegisterClient(e.Ctx, *meta)
	if err != nil {
		return nil, err
	}
	out := jsonx.Object{
		{Key: "client_id", Value: client.ID},
		{Key: "client_id_issued_at", Value: int64(client.CreatedAt) / 1000},
		{Key: "client_name", Value: client.Name},
		{Key: "redirect_uris", Value: client.RedirectURIs},
	}
	if client.ClientURI != nil && *client.ClientURI != "" {
		out = append(out, jsonx.Member{Key: "client_uri", Value: *client.ClientURI})
	}
	return oauthJSON(201, append(out,
		jsonx.Member{Key: "grant_types", Value: grantTypes},
		jsonx.Member{Key: "response_types", Value: []string{"code"}},
		jsonx.Member{Key: "token_endpoint_auth_method", Value: "none"})), nil
})

// HandleToken (RFC 6749 section 3.2): the authorization code and refresh token grants.
var HandleToken = answer(func(e *web.Event) (*web.Response, error) {
	attempt, err := acquire(TokenFailureLimiter, e)
	if err != nil {
		return nil, err
	}
	f, err := readForm(e)
	if err != nil {
		return nil, err
	}
	grant := f.Value("grant_type")
	if grant == "" {
		return nil, oauthError("invalid_request", "The grant_type is missing.")
	}
	if grant != "authorization_code" && grant != "refresh_token" {
		return nil, oauthError("unsupported_grant_type", "Only authorization_code and refresh_token are supported.")
	}
	p := form.Parse(f)
	field := func(name string, max int) string { return p.Str(name).Min(1).Max(max).Get() }
	optional := func(name string, max int) *string { return p.Maybe(name).Min(1).Max(max).Ptr() }
	var run func() (*TokenResponse, error)
	if grant == "authorization_code" {
		in := CodeExchange{
			Code: field("code", MaxSecretLength), RedirectURI: field("redirect_uri", 512), CodeVerifier: field("code_verifier", 128),
			ClientID: field("client_id", 128), Resource: optional("resource", ResourceParamMax),
		}
		run = func() (*TokenResponse, error) { return ExchangeAuthorizationCode(e.Ctx, in, e.URL) }
	} else {
		in := Refresh{
			RefreshToken: field("refresh_token", MaxSecretLength), ClientID: field("client_id", 128),
			Scope: optional("scope", ScopeParamMax), Resource: optional("resource", ResourceParamMax),
		}
		run = func() (*TokenResponse, error) { return RefreshTokens(e.Ctx, in, e.URL) }
	}
	if !p.OK() {
		return nil, oauthError("invalid_request", "A required parameter is missing or invalid.")
	}
	tokens, err := run()
	if err != nil {
		return nil, err
	}
	attempt.Release()
	return oauthJSON(200, tokens), nil
})

// HandleRevoke (RFC 7009): ends the connection a token belongs to. Unknown tokens are not an error.
var HandleRevoke = answer(func(e *web.Event) (*web.Response, error) {
	if _, err := acquire(RevocationLimiter, e); err != nil {
		return nil, err
	}
	f, err := readForm(e)
	if err != nil {
		return nil, err
	}
	p := form.Parse(f)
	in := Revocation{Token: p.Str("token").Min(1).Max(MaxSecretLength).Get(), ClientID: p.Str("client_id").Min(1).Max(128).Get()}
	p.Maybe("token_type_hint").Max(32)
	if !p.OK() {
		return nil, oauthError("invalid_request", "The token and client_id are required.")
	}
	client, err := GetClient(e.Ctx, in.ClientID)
	if err != nil {
		return nil, err
	}
	if client != nil {
		if err := RevokeToken(e.Ctx, in); err != nil {
			return nil, err
		}
	}
	return oauthJSON(200, jsonx.Object{}), nil
})

// ResetLimiters forgets all attempts. Tests only.
func ResetLimiters() {
	TokenFailureLimiter.Reset()
	RegistrationLimiter.Reset()
	RevocationLimiter.Reset()
}
