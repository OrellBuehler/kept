package auth

import (
	"slices"

	"github.com/OrellBuehler/kept/server/internal/scopes"
	"github.com/OrellBuehler/kept/server/internal/visibility"
)

// CredentialAuth is what a credential record contributes to its grant.
type CredentialAuth struct {
	ID     string `json:"id"`
	UserID string `json:"userId"`
	// Name is the credential's name when it was verified: a display snapshot for the change log.
	Name        string      `json:"name"`
	Scopes      []string    `json:"scopes"`
	CategoryIDs scopes.List `json:"categoryIds"`
	AccountIDs  scopes.List `json:"accountIds"`
	// HiddenFields that are nil hide nothing.
	HiddenFields []string `json:"hiddenFields"`
}

// grantFrom takes the scopes a credential holds, minus those that cannot honour
// its restrictions, plus implied ones: a credential stored with such a
// combination still never reads past its restriction.
func grantFrom(kind string, c CredentialAuth) *Grant {
	hidden := []string{}
	for _, f := range scopes.HiddenFields {
		if slices.Contains(c.HiddenFields, f) {
			hidden = append(hidden, f)
		}
	}
	refused := map[string]bool{}
	for _, conflict := range scopes.ScopeConflicts(c.Scopes, scopes.Restrictions{CategoryIDs: c.CategoryIDs, AccountIDs: c.AccountIDs, HiddenFields: hidden}) {
		refused[conflict.Scope] = true
	}
	held := []string{}
	add := func(s string) {
		if !slices.Contains(held, s) {
			held = append(held, s)
		}
	}
	for _, s := range c.Scopes {
		if refused[s] {
			continue
		}
		add(s)
		for _, implied := range scopes.Implied[s] {
			add(implied)
		}
	}
	return &Grant{
		UserID:     c.UserID,
		Credential: Credential{Kind: kind, ID: c.ID},
		Name:       c.Name,
		Scopes:     held,
		Visibility: visibility.Visibility{CategoryIDs: c.CategoryIDs, AccountIDs: c.AccountIDs, HiddenFields: hidden},
	}
}

// GrantFromAPIToken is the grant of an authenticated API token.
func GrantFromAPIToken(token CredentialAuth) *Grant { return grantFrom(KindAPIToken, token) }

// GrantFromConnection is the grant of an OAuth connection's access token. The
// connection id is the credential id, so the change log attributes what it
// changed to the connection, whatever access token it used.
func GrantFromConnection(connection CredentialAuth) *Grant {
	return grantFrom(KindMCPConnection, connection)
}

func (g *Grant) HasScopes(wanted []string) bool {
	return !slices.ContainsFunc(wanted, func(s string) bool { return !g.HasScope(s) })
}
