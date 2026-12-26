package oauth

import (
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/weburl"
)

// Redirect URIs of OAuth clients (RFC 8252, OAuth 2.1).
//
// Allowed: `https` to any host, and `http` to a loopback host (`127.0.0.1`,
// `[::1]`, `localhost`) for native apps that listen on a local port. Never
// `http` to another host, and no other scheme: `javascript:`, `data:` and
// friends would turn the redirect into script execution, and the apps people
// actually run against a self-hosted server (command-line tools, desktop
// editors) use loopback. No credentials and no fragment in the URI.

var loopbackHosts = []string{"127.0.0.1", "::1", "localhost"}

// RedirectCheck is whether an address may be registered, and if not, why.
type RedirectCheck struct {
	OK     bool
	Reason string
	// Href is the address as read, when it is allowed.
	Href string
	url  *weburl.URL
}

func CheckRedirectURI(raw string) RedirectCheck {
	refuse := func(reason string) RedirectCheck { return RedirectCheck{Reason: reason} }
	if raw == "" || js.Len(raw) > RedirectURIMax {
		return refuse("is empty or too long")
	}
	if strings.ContainsFunc(raw, func(r rune) bool { return r <= 0x20 || r == 0x7f || r == '\\' }) {
		return refuse("contains a space, backslash or control character")
	}
	u, ok := weburl.Parse(raw)
	switch {
	case !ok:
		return refuse("is not an absolute URI")
	case u.Fragment != "" || strings.Contains(raw, "#"):
		return refuse("must not contain a fragment")
	case u.Username != "" || u.Password != "":
		return refuse("must not contain credentials")
	case u.Scheme == "https":
		if u.Hostname == "" {
			return refuse("has no host")
		}
	case u.Scheme == "http":
		if !slices.Contains(loopbackHosts, u.Hostname) {
			return refuse("uses http for a host that is not this device (only https, or http to localhost, 127.0.0.1 or [::1])")
		}
	default:
		return refuse("must use https, or http on a loopback address")
	}
	return RedirectCheck{OK: true, Href: u.String(), url: u}
}

func isLoopback(u *weburl.URL) bool {
	return u.Scheme == "http" && slices.Contains(loopbackHosts, u.Hostname)
}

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
		return known.OK && isLoopback(known.url) && known.url.Hostname == wanted.url.Hostname &&
			known.url.Path == wanted.url.Path && known.url.Query == wanted.url.Query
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
