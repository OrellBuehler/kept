package auth

import (
	"context"
	"os"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/db"
)

const (
	SessionCookie      = "kept_session"
	SessionLifetimeMs  = 30 * 24 * 60 * 60 * 1000
	sessionRefreshLeft = 15 * 24 * 60 * 60 * 1000
)

// HashToken is what a token is stored as.
func HashToken(token string) string { return crypto.SHA256(token) }

// CreateSession signs a user in; the token is only ever returned here.
func CreateSession(ctx context.Context, userID string) (token string, s SessionInfo, err error) {
	token = crypto.Token(32)
	s = SessionInfo{HashToken(token), clock.Now().Add(SessionLifetimeMs)}
	_, err = db.Insert(ctx, "sessions", db.Values{"id": s.ID, "user_id": userID, "expires_at": s.ExpiresAt})
	return token, s, err
}

type ValidatedSession struct {
	User    SessionUser
	Session SessionInfo
	// Refreshed: the expiry was extended and the cookie should be sent again.
	Refreshed bool
}

// ValidateSession returns the session of a token, or nil when it has ended.
func ValidateSession(ctx context.Context, token string) (*ValidatedSession, error) {
	return ValidateSessionAt(ctx, token, clock.Now())
}

// ValidateSessionAt is ValidateSession at a given moment.
func ValidateSessionAt(ctx context.Context, token string, now db.Instant) (*ValidatedSession, error) {
	id := HashToken(token)
	row, err := db.First[struct {
		SessionUser
		ExpiresAt db.Instant `db:"expires_at"`
	}](ctx, `SELECT s.expires_at, u.id, u.username, u.display_name, u.role
		FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.id = ? LIMIT 1`, id)
	if row == nil || err != nil {
		return nil, err
	}
	if row.ExpiresAt <= now {
		_, err := db.Delete(ctx, "sessions", "id = ?", id)
		return nil, err
	}
	out := &ValidatedSession{User: row.SessionUser, Session: SessionInfo{id, row.ExpiresAt}}
	if row.ExpiresAt-now < sessionRefreshLeft {
		out.Session.ExpiresAt = now.Add(SessionLifetimeMs)
		out.Refreshed = true
		if _, err := db.Update(ctx, "sessions", db.Values{"expires_at": out.Session.ExpiresAt}, "id = ?", id); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func InvalidateSession(ctx context.Context, sessionID string) error {
	_, err := db.Delete(ctx, "sessions", "id = ?", sessionID)
	return err
}

// InvalidateUserSessions ends every session of a user except one ("" for all).
func InvalidateUserSessions(ctx context.Context, userID, except string) error {
	_, err := db.Delete(ctx, "sessions", "user_id = ? AND id <> ?", userID, except)
	return err
}

func PurgeExpiredSessions(ctx context.Context) error {
	_, err := db.Delete(ctx, "sessions", "expires_at < ?", clock.Now())
	return err
}

// CookiesInsecure: KEPT_COOKIE_SECURE=false allows cookies over plain HTTP.
func CookiesInsecure() bool { return os.Getenv("KEPT_COOKIE_SECURE") == "false" }

func CountUsers(ctx context.Context) (int64, error) {
	return db.Value[int64](ctx, "SELECT count(*) FROM users")
}
