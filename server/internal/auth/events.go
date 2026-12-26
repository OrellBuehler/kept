package auth

import (
	"context"
	"log"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// LogEvent records a security event; actorID "" is the user. In a transaction
// the row commits or rolls back with it and the log line waits for the commit.
// Pass ids only, never secrets, codes or credentials.
func LogEvent(ctx context.Context, kind, userID, actorID string) error {
	if actorID == "" {
		actorID = userID
	}
	if _, err := db.Insert(ctx, "auth_events", db.Values{"type": kind, "user_id": userID, "actor_id": actorID}); err != nil {
		return err
	}
	db.AfterCommit(ctx, func(context.Context) {
		log.Print(jsonx.MarshalString(jsonx.Object{{Key: "event", Value: "auth." + kind}, {Key: "userId", Value: userID}, {Key: "actorId", Value: actorID}}))
	})
	return nil
}
