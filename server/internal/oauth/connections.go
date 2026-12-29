package oauth

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/scopes"
)

const (
	// ConnectionLastUsedThrottleMs: lastUsedAt is written at most this often per connection.
	ConnectionLastUsedThrottleMs = 60_000
	ConnectionNameMax            = 64
)

type ConnectionInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// ClientName is the name the application registered under (untrusted text).
	ClientName   string      `json:"clientName"`
	Scopes       []string    `json:"scopes"`
	CategoryIDs  scopes.List `json:"categoryIds"`
	AccountIDs   scopes.List `json:"accountIds"`
	HiddenFields []string    `json:"hiddenFields"`
	LastUsedAt   *int64      `json:"lastUsedAt"`
	ExpiresAt    *int64      `json:"expiresAt"`
	RevokedAt    *int64      `json:"revokedAt"`
	CreatedAt    int64       `json:"createdAt"`
}

// CountActiveConnections counts the user's connections that are neither revoked nor expired.
func CountActiveConnections(ctx context.Context, userID string) (int64, error) {
	return db.Value[int64](ctx, "SELECT count(*) FROM mcp_connections WHERE user_id = ? AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?)",
		userID, clock.Now())
}

func AssertConnectionRoom(active int64) error {
	if active < MaxActiveConnections {
		return nil
	}
	return errs.New(errs.Invalid, "You can have at most "+strconv.Itoa(MaxActiveConnections)+" connected apps. Revoke one first.")
}

var connectionColumns = db.Cols[model.McpConnection]("m")

func credentialOf(c model.McpConnection) (auth.CredentialAuth, error) {
	out := auth.CredentialAuth{ID: c.ID, UserID: c.UserID, Name: c.Name, Scopes: []string{}, HiddenFields: []string{}}
	for _, f := range []struct {
		column db.JSON
		into   any
	}{{c.Scopes, &out.Scopes}, {c.CategoryIds, (*[]string)(&out.CategoryIDs)}, {c.AccountIds, (*[]string)(&out.AccountIDs)}, {c.HiddenFields, &out.HiddenFields}} {
		if err := f.column.Into(f.into); err != nil {
			return out, err
		}
	}
	return out, nil
}

// ListConnections lists the user's connections, newest first, revoked and expired ones included.
func ListConnections(ctx context.Context, userID string) ([]ConnectionInfo, error) {
	rows, err := db.All[struct {
		model.McpConnection
		ClientName string `db:"client_name"`
	}](ctx, "SELECT "+connectionColumns+`, c.name AS client_name FROM mcp_connections m JOIN oauth_clients c ON c.id = m.client_id
		WHERE m.user_id = ? ORDER BY m.created_at DESC, m.id`, userID)
	if err != nil {
		return nil, err
	}
	out := make([]ConnectionInfo, len(rows))
	for i, r := range rows {
		c, err := credentialOf(r.McpConnection)
		if err != nil {
			return nil, err
		}
		out[i] = ConnectionInfo{
			ID: r.ID, Name: r.Name, ClientName: r.ClientName, Scopes: c.Scopes, CategoryIDs: c.CategoryIDs, AccountIDs: c.AccountIDs,
			HiddenFields: c.HiddenFields, LastUsedAt: auth.Millis(r.LastUsedAt), ExpiresAt: auth.Millis(r.ExpiresAt),
			RevokedAt: auth.Millis(r.RevokedAt), CreatedAt: int64(r.CreatedAt),
		}
	}
	return out, nil
}

// revokeConnection ends a connection inside a transaction: it is marked
// revoked, and every token checks its connection, so nothing it issued works
// again (the token rows stay until the connection is swept, so a stale client
// is told "revoked" rather than "unknown"). Idempotent; reports whether this
// call revoked it. reason is "" when the owner did, "client" when its own
// client signed out and "reused" when a used code or token came back.
func revokeConnection(ctx context.Context, connectionID, reason string) (bool, error) {
	revoked, err := db.All[struct {
		UserID string `db:"user_id"`
		Name   string `db:"name"`
	}](ctx, "UPDATE mcp_connections SET revoked_at = ?, updated_at = ? WHERE id = ? AND revoked_at IS NULL RETURNING user_id, name",
		clock.Now(), clock.Now(), connectionID)
	if err != nil || len(revoked) == 0 {
		return false, err
	}
	c := revoked[0]
	about, actorID := auth.Subject{ID: connectionID, Name: c.Name}, ""
	if reason != "" {
		ctx, actorID, about.After = asConnection(ctx, c.UserID, connectionID, c.Name), connectionID, audit.Snapshot{"reason": reason}
	}
	return true, auth.LogEvent(ctx, "mcp_connection_revoked", c.UserID, actorID, about)
}

// asConnection makes a connection the actor of what its client asks for while
// it holds no access token yet, or none that is good.
func asConnection(ctx context.Context, userID, id, name string) context.Context {
	return audit.As(ctx, audit.Actor{Kind: audit.MCP, UserID: userID, TokenID: &id, Label: &name})
}

func findConnection(ctx context.Context, userID, id string) (*model.McpConnection, error) {
	row, err := db.First[model.McpConnection](ctx, "SELECT "+connectionColumns+" FROM mcp_connections m WHERE m.user_id = ? AND m.id = ? LIMIT 1", userID, id)
	if err == nil && row == nil {
		err = errs.NotFound("Connection")
	}
	return row, err
}

// RevokeConnection is permanent and idempotent; another user's connection is "not found".
func RevokeConnection(ctx context.Context, userID, id string) error {
	return db.Tx(ctx, func(ctx context.Context) error {
		if _, err := findConnection(ctx, userID, id); err != nil {
			return err
		}
		_, err := revokeConnection(ctx, id, "")
		return err
	})
}

// RenameConnection sets the name shown in the change log from now on; entries
// already written keep theirs.
func RenameConnection(ctx context.Context, userID, id, name string) error {
	clean := js.Trim(name)
	if clean == "" || js.Len(clean) > ConnectionNameMax {
		return errs.ForField(errs.Invalid, "Enter a name of 1 to "+strconv.Itoa(ConnectionNameMax)+" characters.", "name")
	}
	return db.Tx(ctx, func(ctx context.Context) error {
		row, err := findConnection(ctx, userID, id)
		if err != nil || row.Name == clean {
			return err
		}
		if _, err := db.Update(ctx, "mcp_connections", db.Values{"name": clean}, "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "mcp_connection.update", EntityID: id, Summary: &clean,
			Before: audit.Snapshot{"name": row.Name}, After: audit.Snapshot{"name": clean}})
		return err
	})
}

// UpdateConnectionHiddenFields changes what a connected app must not see. It is
// refused when it holds a permission that cannot work without it. Takes effect
// on its next request.
func UpdateConnectionHiddenFields(ctx context.Context, userID, id string, hidden []string) error {
	chosen := scopes.NormalizeHidden(hidden)
	return db.Tx(ctx, func(ctx context.Context) error {
		row, err := findConnection(ctx, userID, id)
		if err != nil {
			return err
		}
		if row.RevokedAt != nil {
			return errs.New(errs.Invalid, "This connection has been revoked.")
		}
		c, err := credentialOf(*row)
		if err != nil {
			return err
		}
		if err := auth.AssertNoHiddenConflicts(c.Scopes, c.CategoryIDs, c.AccountIDs, chosen); err != nil {
			return err
		}
		if _, err := db.Update(ctx, "mcp_connections", db.Values{"hidden_fields": scopes.List(chosen).DB()}, "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		return auth.LogEvent(ctx, "mcp_connection_updated", userID, "", auth.Subject{ID: id, Name: row.Name,
			Before: audit.Snapshot{"hiddenFields": c.HiddenFields}, After: audit.Snapshot{"hiddenFields": chosen}})
	})
}

// VerifyAccessToken looks a presented access token up by its hash. Refused: an
// unknown or malformed token, an expired token, a revoked or expired
// connection, and a token issued for another resource than this server's MCP
// endpoint (its audience). The grant is auth.GrantFromConnection of the result.
// lastUsedAt of the connection is refreshed at most once per throttle period.
func VerifyAccessToken(ctx context.Context, presented string, requestURL *url.URL) (auth.Verification, error) {
	refuse := func(reason string) (auth.Verification, error) { return auth.Verification{Reason: reason}, nil }
	if !strings.HasPrefix(presented, AccessTokenPrefix) || js.Len(presented) > MaxSecretLength {
		return refuse("invalid")
	}
	row, err := db.First[struct {
		model.McpConnection
		TokenExpiresAt db.Instant `db:"token_expires_at"`
	}](ctx, "SELECT "+connectionColumns+`, t.expires_at AS token_expires_at FROM oauth_tokens t
		JOIN mcp_connections m ON m.id = t.connection_id WHERE t.token_hash = ? AND t.kind = 'access'`, HashSecret(presented))
	if err != nil {
		return auth.Verification{}, err
	}
	now := clock.Now()
	switch {
	case row == nil:
		return refuse("invalid")
	case row.RevokedAt != nil:
		return refuse("revoked")
	case row.TokenExpiresAt <= now || row.ExpiresAt != nil && *row.ExpiresAt <= now:
		return refuse("expired")
	case row.Resource != MCPResourceOf(requestURL):
		return refuse("invalid")
	}
	stale := now.Add(-ConnectionLastUsedThrottleMs)
	if row.LastUsedAt == nil || *row.LastUsedAt <= stale {
		if _, err := db.Update(ctx, "mcp_connections", db.Values{"last_used_at": now}, "id = ? AND (last_used_at IS NULL OR last_used_at < ?)", row.ID, stale); err != nil {
			return auth.Verification{}, err
		}
	}
	credential, err := credentialOf(row.McpConnection)
	return auth.Verification{OK: err == nil, Token: credential}, err
}
