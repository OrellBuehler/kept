package oauth

import (
	"os"
	"strings"
)

// HTTPURL is the standard's spelling of an absolute http(s) address without
// credentials; false for anything else.
func HTTPURL(raw string) (string, bool) {
	u, ok := parseURL(raw)
	if !ok || (u.scheme != "http" && u.scheme != "https") || u.username != "" || u.password != "" || u.host == "" {
		return "", false
	}
	return u.String(), true
}

// ConfiguredOrigin is the origin ORIGIN names, "" when it is unset or not an http(s) URL.
func ConfiguredOrigin() string {
	u, ok := parseURL(strings.TrimSpace(os.Getenv("ORIGIN")))
	if !ok || (u.scheme != "http" && u.scheme != "https") {
		return ""
	}
	return u.Origin()
}
