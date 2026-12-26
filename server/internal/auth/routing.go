package auth

import (
	"strconv"
	"strings"
	"unicode/utf8"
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

// IsCalendarFeedPath: a calendar subscription (`/calendar/<token>.ics`). The
// token in the address is the only credential, and cookies are never read. A
// mistyped address counts too: sent to the login page, it would leave its token
// in `redirectTo`.
func IsCalendarFeedPath(p string) bool { return strings.HasPrefix(p, "/calendar/") }

func IsPublicPath(p string) bool {
	if IsCalendarFeedPath(p) || publicExact[p] || oauthClientPaths[p] || strings.HasPrefix(p, "/api/public/") || strings.HasPrefix(p, "/api/auth/passkey/login/") {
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
func IsCrossOriginPath(p string) bool {
	return oauthClientPaths[p] || p == MCPPath || IsExternalAPIPath(p)
}

// decodePath is JavaScript's decodeURI: escapes of reserved characters stay, and
// a path with a broken escape is left as it is.
func decodePath(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] != '%' {
			b.WriteByte(p[i])
			continue
		}
		if i+2 >= len(p) {
			return p
		}
		c, err := strconv.ParseUint(p[i+1:i+3], 16, 8)
		if err != nil {
			return p
		}
		if strings.IndexByte(";/?:@&=+$,#", byte(c)) >= 0 {
			b.WriteString(p[i : i+3])
		} else {
			b.WriteByte(byte(c))
		}
		i += 2
	}
	if d := b.String(); utf8.ValidString(d) {
		return d
	}
	return p
}

// The prefixes are compared decoded, the way the router matches, so no
// spelling of one is treated as a session route.
func under(p, prefix string) bool {
	p = decodePath(p)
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
	rest, ok := strings.CutPrefix(decodePath(p), AppAPIPrefix)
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
