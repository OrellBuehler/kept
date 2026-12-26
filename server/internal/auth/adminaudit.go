package auth

import (
	"context"
	"log"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

const AuditLogPageSize = 20

type AdminAuditEntry struct {
	ID             string     `db:"id" json:"id"`
	Action         string     `db:"action" json:"action"`
	ActorUsername  string     `db:"actor_username" json:"actorUsername"`
	TargetUsername *string    `db:"target_username" json:"targetUsername"`
	Details        *string    `db:"details" json:"details"`
	CreatedAt      db.Instant `db:"created_at" json:"createdAt"`
}

// AdminActionDetails says on whom an action was and how; Details "" is none.
type AdminActionDetails struct {
	Target  *UserRef `json:"target"`
	Details string   `json:"details"`
}

func insertAdminAction(ctx context.Context, actor UserRef, action string, opts AdminActionDetails) error {
	v := db.Values{"actor_user_id": actor.ID, "actor_username": actor.Username, "action": action,
		"target_user_id": nil, "target_username": nil, "details": nil}
	if opts.Target != nil {
		v["target_user_id"], v["target_username"] = opts.Target.ID, opts.Target.Username
	}
	if opts.Details != "" {
		v["details"] = opts.Details
	}
	_, err := db.Insert(ctx, "admin_audit_log", v)
	return err
}

func logAdminAction(actor UserRef, action string, target *UserRef) {
	var targetID any
	if target != nil {
		targetID = target.ID
	}
	log.Print(jsonx.MarshalString(jsonx.Object{{Key: "event", Value: "admin." + action}, {Key: "actorId", Value: actor.ID}, {Key: "targetId", Value: targetID}}))
}

// RecordAdminAction records an administrator action: ids, usernames and short
// context only, never secrets. In a transaction the row commits or rolls back
// with the change and the log line waits for the commit.
func RecordAdminAction(ctx context.Context, actor UserRef, action string, opts AdminActionDetails) error {
	if err := insertAdminAction(ctx, actor, action, opts); err != nil {
		return err
	}
	db.AfterCommit(ctx, func(context.Context) { logAdminAction(actor, action, opts.Target) })
	return nil
}

const confirmRateLimited = "admin_confirm_rate_limited"

// RecordConfirmationRateLimited notes a confirmation refused for being over the
// rate limit, at most once per limiter window and administrator so a flood
// cannot fill the table. The look-up and the insert share one locked
// transaction: run apart, parallel refusals would all see "none yet".
func RecordConfirmationRateLimited(ctx context.Context, actor UserRef) error {
	return db.TxLock(ctx, "admin-confirm-rate-limited:"+actor.ID, func(ctx context.Context) error {
		recent, err := db.First[string](ctx, "SELECT id FROM admin_audit_log WHERE actor_user_id = ? AND action = ? AND created_at > ? LIMIT 1",
			actor.ID, confirmRateLimited, clock.Now().Add(-WindowMs))
		if err != nil || recent != nil {
			return err
		}
		return RecordAdminAction(ctx, actor, confirmRateLimited, AdminActionDetails{})
	})
}

// ListAdminAuditLog is newest first, for administrators only.
func ListAdminAuditLog(ctx context.Context, role string, limit int) ([]AdminAuditEntry, error) {
	if role != RoleAdmin {
		return nil, Err(Forbidden, "Administrator access required.")
	}
	return db.All[AdminAuditEntry](ctx, "SELECT "+db.Cols[AdminAuditEntry]("")+
		" FROM admin_audit_log ORDER BY created_at DESC, id DESC LIMIT ?", limit)
}
