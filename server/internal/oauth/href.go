package oauth

import (
	"os"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/weburl"
)

// HTTPURL is the standard's spelling of an absolute http(s) address without
// credentials; false for anything else.
func HTTPURL(raw string) (string, bool) {
	u, ok := weburl.Parse(raw)
	if !ok || !u.IsHTTP() || u.Username != "" || u.Password != "" || u.Hostname == "" {
		return "", false
	}
	return u.String(), true
}

// ConfiguredOrigin is the origin ORIGIN names, "" when it is unset or not an http(s) URL.
func ConfiguredOrigin() string {
	u, ok := weburl.Parse(strings.TrimSpace(os.Getenv("ORIGIN")))
	if !ok || !u.IsHTTP() {
		return ""
	}
	return u.Origin()
}
