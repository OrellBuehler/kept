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
	referenced    = "EXISTS (SELECT 1 FROM bills WHERE bills.document_id = documents.id)"
	heldBatch     = 200
	sweepInterval = time.Hour
	firstRunDelay = 10 * time.Minute
)

// SweepHeldDocuments removes the held documents whose time is up and that no
// bill references. A document a bill references again (reverted delete, or the
// same file uploaded since) is never deleted: the reference check is part of the
// delete statement, and its hold is lifted. Returns how many were removed. now
// is in epoch milliseconds, the current time when left out.
func SweepHeldDocuments(ctx context.Context, now ...int64) (int, error) {
	at := db.Now()
	if len(now) > 0 {
		at = db.Instant(now[0])
	}
	if _, err := db.Update(ctx, "documents", db.Values{"held_until": nil}, "held_until <= ? AND "+referenced, at); err != nil {
		return 0, err
	}
	stale, err := db.All[struct {
		ID     string `db:"id"`
		UserID string `db:"user_id"`
	}](ctx, "SELECT id, user_id FROM documents WHERE held_until <= ? AND source = 'upload' AND NOT "+referenced+
		" ORDER BY held_until, id LIMIT ?", at, heldBatch)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, d := range stale {
		ok, err := DeleteDocumentWhere(ctx, d.UserID, d.ID, "held_until <= ? AND source = 'upload' AND NOT "+referenced, at)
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
			_, err := SweepHeldDocuments(ctx)
			return err
		}}.Start()
}
