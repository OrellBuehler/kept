package auth

import (
	"net/url"
	"strings"
)

// Paths an OAuth client calls itself, without the owner's session.
var oauthClientPaths = map[string]bool{"/oauth/register": true, "/oauth/token": true, "/oauth/revoke": true}

var oauthMetadata = []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-authorization-server"}

var publicExact = map[string]bool{"/login": true, "/login/verify": true, "/setup": true, "/api/health": true}

const (
	ExternalAPIPrefix = "/api/external/v1"
	MCPPath           = "/api/mcp"
	AppAPIPrefix      = "/api/app/v1"
)

func IsPublicPath(p string) bool {
	if publicExact[p] || oauthClientPaths[p] || strings.HasPrefix(p, "/api/public/") || strings.HasPrefix(p, "/api/auth/passkey/login/") {
		return true
	}
	for _, m := range oauthMetadata {
		if p == m || strings.HasPrefix(p, m+"/") {
			return true
		}
	}
	return false
}

// IsCrossOriginPath: paths called from other origins with a form-encoded body
// and no Origin header, the only places the form-post origin check does not
// apply. Nothing there reads a cookie.
func IsCrossOriginPath(p string) bool { return oauthClientPaths[p] || p == MCPPath }

// The prefixes are compared decoded, the way the router matches, so no
// spelling of one is treated as a session route.
func under(p, prefix string) bool {
	if d, err := url.PathUnescape(p); err == nil {
		p = d
	}
	return p == prefix || strings.HasPrefix(p, prefix+"/")
}

func IsExternalAPIPath(p string) bool { return under(p, ExternalAPIPrefix) }
func IsMCPPath(p string) bool         { return under(p, MCPPath) }
func IsAppAPIPath(p string) bool      { return under(p, AppAPIPrefix) }
func IsAPIPath(p string) bool         { return p == "/api" || strings.HasPrefix(p, "/api/") }

var appAPIPublic = map[string]bool{
	"/server": true, "/auth/login": true, "/auth/verify": true, "/auth/browser": true, "/auth/browser/token": true,
}

// IsPublicAppAPIPath: paths of the app API that answer without a session.
func IsPublicAppAPIPath(p string) bool {
	if d, err := url.PathUnescape(p); err == nil {
		p = d
	}
	rest, ok := strings.CutPrefix(p, AppAPIPrefix)
	return ok && appAPIPublic[rest]
}

// SafeRedirect allows only same-origin relative paths; anything else is "/".
func SafeRedirect(v string) string {
	if v == "" || v[0] != '/' || strings.HasPrefix(v, "//") || strings.HasPrefix(v, `/\`) {
		return "/"
	}
	for _, r := range v {
		if r <= 0x1f || r == 0x7f || r == '\\' {
			return "/"
		}
	}
	return v
}
