package auth_test

import (
	"context"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/scopes"
)

// at moves the clock for a call that was recorded with a time of its own. The
// rows it changes were still stamped updated_at by the real clock of the
// recording, so the returned function puts that back.
func at(now *int64) func() {
	if now == nil {
		return func() {}
	}
	recorded := clock.Now()
	clock.Freeze(clock.Instant(*now))
	return func() {
		if _, err := db.Exec(context.Background(), "UPDATE api_tokens SET updated_at = ? WHERE updated_at = ?", recorded, clock.Instant(*now)); err != nil {
			panic(err)
		}
	}
}

func grantView(g *auth.Grant) map[string]any {
	return map[string]any{
		"userId": g.UserID, "credential": g.Credential, "name": g.Name, "scopes": g.Scopes, "hiddenFields": g.HiddenFields,
		"categoryIds": scopes.List(g.CategoryIDs), "accountIds": scopes.List(g.AccountIDs),
	}
}

func TestAPITokenParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"auth/api-tokens.createApiToken": func(ctx context.Context, userID string, in auth.NewAPIToken, now *int64) (*auth.CreatedAPIToken, error) {
			recorded := clock.Now()
			defer at(now)()
			created, err := auth.CreateAPIToken(ctx, userID, in)
			if now != nil && err == nil {
				// The new row is stamped by the clock, not by the time passed in.
				created.Info.CreatedAt = int64(recorded)
				_, err = db.Exec(ctx, "UPDATE api_tokens SET created_at = ?, updated_at = ? WHERE id = ?", recorded, recorded, created.Info.ID)
			}
			return created, err
		},
		"auth/api-tokens.listApiTokens": auth.ListAPITokens,
		"auth/api-tokens.revokeApiToken": func(ctx context.Context, userID, id string, now *int64) error {
			defer at(now)()
			return auth.RevokeAPIToken(ctx, userID, id)
		},
		"auth/api-tokens.verifyApiToken": func(ctx context.Context, presented string, now *int64) (auth.Verification, error) {
			defer at(now)()
			return auth.VerifyAPIToken(ctx, presented)
		},
		"auth/grant.actorOf": func(g auth.Grant, kind string) any { return g.Actor(kind) },
		"auth/grant.grantFromApiToken": func(c auth.CredentialAuth) map[string]any {
			return grantView(auth.GrantFromAPIToken(c))
		},
		"auth/grant.grantFromConnection": func(c auth.CredentialAuth) map[string]any {
			return grantView(auth.GrantFromConnection(c))
		},
		"auth/grant.hasScope":  func(g auth.Grant, s string) bool { return g.HasScope(s) },
		"auth/grant.hasScopes": func(g auth.Grant, s []string) bool { return g.HasScopes(s) },
		"lib/api-tokens.scopeConflicts": func(held []string, r scopes.Restrictions) []scopes.ScopeConflict {
			return scopes.ScopeConflicts(held, r)
		},
	}, nil)
}
