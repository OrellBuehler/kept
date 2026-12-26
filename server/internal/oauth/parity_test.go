package oauth_test

import (
	"context"
	"net/url"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/oauth"
	"github.com/OrellBuehler/kept/server/internal/parity"
)

// at moves the clock for a call that was recorded with a time of its own. The
// rows it changes were still stamped updated_at by the real clock of the
// recording, so the returned function puts that back.
func at(now *int64, table string) func() {
	if now == nil {
		return func() {}
	}
	recorded := clock.Now()
	clock.Freeze(clock.Instant(*now))
	return func() {
		if _, err := db.Exec(context.Background(), "UPDATE "+table+" SET updated_at = ? WHERE updated_at = ?", recorded, clock.Instant(*now)); err != nil {
			panic(err)
		}
	}
}

func address(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"oauth/authorize.beginAuthorization": func(ctx context.Context, userID string, params url.Values, at string) (oauth.BeginResult, error) {
			return oauth.BeginAuthorization(ctx, userID, params, address(at))
		},
		"oauth/authorize.loadPendingConsent": func(ctx context.Context, userID, id string, now *int64) (*oauth.PendingConsent, error) {
			defer at(now, "oauth_authorizations")()
			return oauth.LoadPendingConsent(ctx, userID, id)
		},
		"oauth/clients.cleanClientName": oauth.CleanClientName,
		"oauth/clients.getClient":       oauth.GetClient,
		"oauth/clients.parseRegistration": func(body any) (*oauth.ClientMetadata, error) {
			return oauth.ParseRegistration(body)
		},
		"oauth/clients.registerClient": func(ctx context.Context, meta oauth.ClientMetadata, now *int64) (*oauth.Client, error) {
			recorded := clock.Now()
			defer at(now, "oauth_clients")()
			client, err := oauth.RegisterClient(ctx, meta)
			if now != nil && err == nil {
				// The new row is stamped by the clock, not by the time passed in.
				client.CreatedAt, client.UpdatedAt = recorded, recorded
				_, err = db.Exec(ctx, "UPDATE oauth_clients SET created_at = ?, updated_at = ? WHERE id = ?", recorded, recorded, client.ID)
			}
			return client, err
		},
		"oauth/clients.sweepUnusedClients": func(ctx context.Context, now *int64) error {
			defer at(now, "oauth_clients")()
			return oauth.SweepUnusedClients(ctx)
		},
		"oauth/connections.listConnections":  oauth.ListConnections,
		"oauth/connections.renameConnection": oauth.RenameConnection,
		"oauth/connections.revokeConnection": oauth.RevokeConnection,
		"oauth/connections.verifyAccessToken": func(ctx context.Context, presented, requestURL string, now *int64) (auth.Verification, error) {
			defer at(now, "mcp_connections")()
			return oauth.VerifyAccessToken(ctx, presented, address(requestURL))
		},
		"oauth/maintenance.sweepOAuth": func(ctx context.Context, now *int64) error {
			defer at(now, "mcp_connections")()
			return oauth.SweepOAuth(ctx)
		},
		"oauth/redirect-uri.checkRedirectUri": func(raw string) any {
			c := oauth.CheckRedirectURI(raw)
			if c.OK {
				return map[string]any{"ok": true, "url": c.Href}
			}
			return map[string]any{"ok": false, "reason": c.Reason}
		},
		"oauth/redirect-uri.describeRedirectUri": oauth.DescribeRedirectURI,
		"oauth/redirect-uri.matchRedirectUri":    oauth.MatchRedirectURI,
		"oauth/secrets.hashSecret":               oauth.HashSecret,
		"oauth/token.exchangeAuthorizationCode": func(ctx context.Context, in oauth.CodeExchange, requestURL string, now *int64) (*oauth.TokenResponse, error) {
			defer at(now, "oauth_authorizations")()
			return oauth.ExchangeAuthorizationCode(ctx, in, address(requestURL))
		},
		"oauth/token.refreshTokens": func(ctx context.Context, in oauth.Refresh, requestURL string, now *int64) (*oauth.TokenResponse, error) {
			defer at(now, "oauth_tokens")()
			return oauth.RefreshTokens(ctx, in, address(requestURL))
		},
		"oauth/token.revokeToken": oauth.RevokeToken,
	}, parity.Skip{
		"oauth/maintenance.registerOAuthSweep":   "starts a timer of the recording process; nothing to compare",
		"oauth/maintenance.unregisterOAuthSweep": "stops that timer",
	})
}
