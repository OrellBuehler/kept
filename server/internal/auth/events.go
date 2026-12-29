package auth

import (
	"context"
	"log"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// auditActions are the names of the security events in the audit log.
var auditActions = map[string]string{
	"totp_enabled":               "two_factor.enable",
	"totp_disabled":              "two_factor.disable",
	"recovery_codes_regenerated": "two_factor.renew_codes",
	"recovery_code_used":         "two_factor.use_code",
	"two_factor_reset":           "two_factor.reset",
	"passkey_added":              "passkey.create",
	"passkey_removed":            "passkey.delete",
	"password_reset":             "password.reset",
	"api_token_created":          "api_token.create",
	"api_token_updated":          "api_token.update",
	"api_token_revoked":          "api_token.revoke",
	"mcp_connection_granted":     "mcp_connection.create",
	"mcp_connection_updated":     "mcp_connection.update",
	"mcp_connection_revoked":     "mcp_connection.revoke",
	"calendar_link_created":      "calendar_link.create",
	"calendar_link_updated":      "calendar_link.update",
	"calendar_link_revoked":      "calendar_link.delete",
}

// Subject is what a security event was about: a key, an app or a link. The
// zero value is the person's own sign-in.
type Subject struct {
	ID string
	// Name as it was then.
	Name          string
	Before, After audit.Snapshot
}

// LogEvent records a security event in the security log and the owner's audit
// log; actorID "" is the owner. The rows commit or roll back with the caller's
// transaction and the log line waits for the commit. Pass ids, names and
// settings only, never secrets, codes or credentials.
func LogEvent(ctx context.Context, kind, userID, actorID string, about Subject) error {
	if actorID == "" {
		actorID = userID
	}
	return db.Tx(ctx, func(ctx context.Context) error {
		if _, err := db.Insert(ctx, "auth_events", db.Values{"type": kind, "user_id": userID, "actor_id": actorID}); err != nil {
			return err
		}
		db.AfterCommit(ctx, func(context.Context) {
			log.Print(jsonx.MarshalString(jsonx.Object{{Key: "event", Value: "auth." + kind}, {Key: "userId", Value: userID}, {Key: "actorId", Value: actorID}}))
		})
		ctx, err := actingFor(ctx, userID, actorID)
		if err != nil {
			return err
		}
		return record(ctx, auditActions[kind], userID, about)
	})
}

func record(ctx context.Context, action, userID string, about Subject) error {
	e := audit.Entry{UserID: userID, Action: action, EntityID: about.ID, Before: about.Before, After: about.After}
	if about.ID == "" {
		e.EntityID = userID
	}
	if about.Name != "" {
		e.Summary = &about.Name
	}
	_, err := audit.Record(ctx, e)
	return err
}

// actingFor makes someone other than the owner the actor: an administrator or
// the command on the server. Anyone else is the actor already.
func actingFor(ctx context.Context, userID, actorID string) (context.Context, error) {
	if actorID == userID {
		return ctx, nil
	}
	if actorID == serverActor.ID {
		return audit.AsSystem(ctx, serverActor.Username), nil
	}
	name, err := db.First[string](ctx, "SELECT username FROM users WHERE id = ? LIMIT 1", actorID)
	// A connected app that ends its own connection is no user; the caller made it the actor.
	if err != nil || name == nil {
		return ctx, err
	}
	return audit.As(ctx, audit.Actor{Kind: audit.Admin, Label: name}), nil
}

// StartSession signs a user in and records it. method is how they proved who
// they are: password, code, passkey, browser (an app, approved on the web) or setup.
func StartSession(ctx context.Context, userID, method string) (token string, s SessionInfo, err error) {
	err = db.Tx(ctx, func(ctx context.Context) error {
		if token, s, err = CreateSession(ctx, userID); err != nil {
			return err
		}
		return record(audit.SignedIn(ctx, userID, s.ID), "session.create", userID,
			Subject{ID: audit.SessionRef(s.ID), After: audit.Snapshot{"signInMethod": method}})
	})
	return token, s, err
}

// EndSession signs a person out of one session and records it.
func EndSession(ctx context.Context, userID, sessionID string) error {
	return db.Tx(ctx, func(ctx context.Context) error {
		if err := InvalidateSession(ctx, sessionID); err != nil {
			return err
		}
		return record(ctx, "session.delete", userID, Subject{ID: audit.SessionRef(sessionID)})
	})
}

const (
	refusedWindowMs = 60 * 60 * 1000
	// maxRefusedPerWindow keeps someone who guesses passwords from filling the log.
	maxRefusedPerWindow = 20
)

// RefuseSecondStep counts a wrong second factor and notes it: whoever it was had
// the password.
func RefuseSecondStep(ctx context.Context, pending PendingLogin, claimed int64, method string) error {
	bg.Go(ctx, func(ctx context.Context) error { return recordRefused(ctx, pending.UserID, method) })
	return FailClaimedAttempt(ctx, pending.ID, claimed)
}

// recordRefused notes a failed sign-in in the log of the account it was for;
// method is the step that failed.
func recordRefused(ctx context.Context, userID, method string) error {
	recent, err := db.Value[int64](ctx, "SELECT count(*) FROM change_log WHERE user_id = ? AND action = 'session.refuse' AND created_at > ?",
		userID, clock.Now().Add(-refusedWindowMs))
	if err != nil || recent >= maxRefusedPerWindow {
		return err
	}
	return db.Tx(ctx, func(ctx context.Context) error {
		return record(audit.SignedIn(ctx, userID, ""), "session.refuse", userID, Subject{After: audit.Snapshot{"signInMethod": method}})
	})
}
