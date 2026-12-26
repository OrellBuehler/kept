package oauth

import (
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/scopes"
)

// `links:write` belongs to the REST API's companion links; the MCP server has
// no tool for it, and OAuth tokens never reach the REST API, so a connection
// cannot hold it.
func withoutLinks(list []string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return s == "links:write" })
}

var (
	ConnectionScopes = withoutLinks(scopes.All)
	// ConnectionScopeGroups are the permission groups the consent page offers.
	ConnectionScopeGroups = func() []scopes.Group {
		out := make([]scopes.Group, len(scopes.Groups))
		for i, g := range scopes.Groups {
			out[i] = scopes.Group{Title: g.Title, Scopes: withoutLinks(g.Scopes)}
		}
		return out
	}()
	// DefaultScopes is what is ticked when a client asks for nothing: every
	// read permission, no write permission.
	DefaultScopes = slices.DeleteFunc(slices.Clone(ConnectionScopes), IsWriteScope)
)

// IsWriteScope: whether a permission lets the holder change data (or revert changes).
func IsWriteScope(scope string) bool { return slices.Contains(scopes.Groups[1].Scopes, scope) }

// NeedsConfirmation: granting a permission that changes data needs the owner's
// password (and code), as creating an API token does.
func NeedsConfirmation(granted []string) bool { return slices.ContainsFunc(granted, IsWriteScope) }

// ParseScopeParam reads the permissions a client's `scope` parameter names.
// Names Kept does not know (`offline_access`, a resource name from another
// server) are ignored: the owner decides what is granted on the consent page,
// and the token response says what was.
func ParseScopeParam(raw string) []string {
	out := []string{}
	for _, part := range strings.FieldsFunc(raw, js.IsSpace) {
		if slices.Contains(ConnectionScopes, part) && !slices.Contains(out, part) {
			out = append(out, part)
		}
	}
	return out
}
