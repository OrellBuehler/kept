package bills

import (
	"context"
	"time"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jobs"
)

// HeldDocumentTTL is how long the uploaded document of a bill deleted through the
// API or MCP is kept, so that reverting the delete in the change log gets the
// document back.
const HeldDocumentTTL = 30 * 24 * time.Hour

// HoldsDocumentOnDelete says whether the bill delete that is running was made by
// a connection (an API token or an MCP connection) rather than by the owner at
// the screen. What an assistant does must be revertible in full, so it never
// destroys the file; the owner's own delete keeps removing it at once.
func HoldsDocumentOnDelete(ctx context.Context) bool {
	a := audit.Current(ctx)
	return a != nil && (a.Kind == audit.MCP || a.Kind == audit.API)
}

const (
	heldBatch     = 200
	sweepInterval = time.Hour
	firstRunDelay = 10 * time.Minute
)

// SweepHeldDocuments removes the held documents whose time is up and that
// nothing references. A document referenced again (reverted delete, or the same
// file uploaded since) is never deleted: the reference check is part of the
// delete statement, and its hold is lifted. Returns how many were removed. now
// is in epoch milliseconds, the current time when left out.
func SweepHeldDocuments(ctx context.Context, now ...int64) (int, error) {
	at := db.Now()
	if len(now) > 0 {
		at = db.Instant(now[0])
	}
	if _, err := db.Update(ctx, "documents", db.Values{"held_until": nil}, "held_until <= ? AND "+Referenced, at); err != nil {
		return 0, err
	}
	stale, err := db.All[struct {
		ID     string `db:"id"`
		UserID string `db:"user_id"`
	}](ctx, "SELECT id, user_id FROM documents WHERE held_until <= ? AND source = 'upload' AND "+Unreferenced+
		" ORDER BY held_until, id LIMIT ?", at, heldBatch)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, d := range stale {
		ok, err := DeleteDocumentWhere(ctx, d.UserID, d.ID, "held_until <= ? AND source = 'upload' AND "+Unreferenced, at)
		if err != nil {
			return removed, err
		}
		if ok {
			removed++
		}
	}
	return removed, nil
}

// SweepAbandonedDocuments removes uploaded documents older than a day that
// nothing references: what a deleted payment, account or import left behind. Held
// documents wait for SweepHeldDocuments. now is in epoch milliseconds, the
// current time when left out.
func SweepAbandonedDocuments(ctx context.Context, now ...int64) (int, error) {
	at := db.Now()
	if len(now) > 0 {
		at = db.Instant(now[0])
	}
	cutoff := at.Add(-DocumentSweepAge)
	const abandoned = "source = 'upload' AND created_at < ? AND held_until IS NULL AND " + Unreferenced
	stale, err := db.All[struct {
		ID     string `db:"id"`
		UserID string `db:"user_id"`
	}](ctx, "SELECT id, user_id FROM documents WHERE "+abandoned+" ORDER BY created_at, id LIMIT ?", cutoff, heldBatch)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, d := range stale {
		ok, err := DeleteDocumentWhere(ctx, d.UserID, d.ID, abandoned, cutoff)
		if err != nil {
			return removed, err
		}
		if ok {
			removed++
		}
	}
	return removed, nil
}

// StartHeldDocumentSweep starts the hourly sweep of held documents.
func StartHeldDocumentSweep() (stop func()) {
	return jobs.Ticker{Name: "held document sweep", Every: sweepInterval, FirstAfter: firstRunDelay,
		Run: func(ctx context.Context) error {
			if _, err := SweepHeldDocuments(ctx); err != nil {
				return err
			}
			_, err := SweepAbandonedDocuments(ctx)
			return err
		}}.Start()
}
