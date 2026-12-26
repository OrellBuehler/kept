package ledger

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/events"
)

// billsAllocatedIn lists the bills that have a payment allocated among the
// transactions (aliased t) matching where. Read before those rows are deleted:
// the allocations cascade with them.
func billsAllocatedIn(ctx context.Context, userID, where string, args ...any) ([]string, error) {
	return db.All[string](ctx, "SELECT a.bill_id FROM bill_allocations a JOIN transactions t ON t.id = a.transaction_id WHERE a.user_id = ? AND "+
		where+" GROUP BY a.bill_id ORDER BY a.bill_id", append([]any{userID}, args...)...)
}

// announceBills announces the bills after the commit: their status is derived
// from allocations that just went away.
func announceBills(ctx context.Context, userID string, billIDs []string) {
	for _, id := range billIDs {
		db.AfterCommit(ctx, func(ctx context.Context) { events.BillChanged(ctx, userID, id) })
	}
}

// BillsAllocatedIn and AnnounceBills are for undoing an import, which removes payments.
func BillsAllocatedIn(ctx context.Context, userID, where string, args ...any) ([]string, error) {
	return billsAllocatedIn(ctx, userID, where, args...)
}

func AnnounceBills(ctx context.Context, userID string, billIDs []string) {
	announceBills(ctx, userID, billIDs)
}
