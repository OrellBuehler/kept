package oauth

import (
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/js"
)

// Redirect URIs of OAuth clients (RFC 8252, OAuth 2.1).
//
// Allowed: `https` to any host, and `http` to a loopback host (`127.0.0.1`,
// `[::1]`, `localhost`) for native apps that listen on a local port. Never
// `http` to another host, and no other scheme: `javascript:`, `data:` and
// friends would turn the redirect into script execution, and the apps people
// actually run against a self-hosted server (command-line tools, desktop
// editors) use loopback. No credentials and no fragment in the URI.

var loopbackHosts = []string{"127.0.0.1", "[::1]", "localhost"}

// RedirectCheck is whether an address may be registered, and if not, why.
type RedirectCheck struct {
	OK     bool
	Reason string
	// Href is the address as read, when it is allowed.
	Href string
	url  *webURL
}

func CheckRedirectURI(raw string) RedirectCheck {
	refuse := func(reason string) RedirectCheck { return RedirectCheck{Reason: reason} }
	if raw == "" || js.Len(raw) > RedirectURIMax {
		return refuse("is empty or too long")
	}
	if strings.ContainsFunc(raw, func(r rune) bool { return r <= 0x20 || r == 0x7f || r == '\\' }) {
		return refuse("contains a space, backslash or control character")
	}
	u, ok := parseURL(raw)
	switch {
	case !ok:
		return refuse("is not an absolute URI")
	case u.fragment != "" || strings.Contains(raw, "#"):
		return refuse("must not contain a fragment")
	case u.username != "" || u.password != "":
		return refuse("must not contain credentials")
	case u.scheme == "https":
		if u.host == "" {
			return refuse("has no host")
		}
	case u.scheme == "http":
		if !slices.Contains(loopbackHosts, u.host) {
			return refuse("uses http for a host that is not this device (only https, or http to localhost, 127.0.0.1 or [::1])")
		}
	default:
		return refuse("must use https, or http on a loopback address")
	}
	return RedirectCheck{OK: true, Href: u.String(), url: u}
}

func isLoopback(u *webURL) bool { return u.scheme == "http" && slices.Contains(loopbackHosts, u.host) }

// MatchRedirectURI: whether requested is one of the registered URIs, byte for
// byte, except that a loopback URI also matches on another port, because a
// native app picks a free one at run time (RFC 8252 section 7.3).
func MatchRedirectURI(registered []string, requested string) bool {
	if slices.Contains(registered, requested) {
		return true
	}
	wanted := CheckRedirectURI(requested)
	if !wanted.OK || !isLoopback(wanted.url) {
		return false
	}
	return slices.ContainsFunc(registered, func(r string) bool {
		known := CheckRedirectURI(r)
		return known.OK && isLoopback(known.url) && known.url.host == wanted.url.host &&
			known.url.path == wanted.url.path && known.url.query == wanted.url.query
	})
}

// RedirectTarget is where the owner would be sent, for display.
type RedirectTarget struct {
	Host     string `json:"host"`
	Loopback bool   `json:"loopback"`
}

func DescribeRedirectURI(raw string) RedirectTarget {
	checked := CheckRedirectURI(raw)
	if !checked.OK {
		return RedirectTarget{}
	}
	return RedirectTarget{checked.url.Host(), isLoopback(checked.url)}
}
