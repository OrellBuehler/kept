package revert

import (
	"cmp"
	"context"
	"log"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
)

// WhyNotRevertible is why an entry can never be undone, judged from the entry
// alone; nil when it can be tried. The state of the data decides the rest at
// revert time.
func WhyNotRevertible(e Entry) *string {
	if e.RevertOfEntryID != nil {
		return new("This entry is itself an undo. Make the change again by hand if you want it back.")
	}
	if e.RevertedAt != nil {
		return new("This change was undone already.")
	}
	h, ok := handlers[e.EntityType]
	if !ok {
		return new("Changes to this kind of data cannot be undone.")
	}
	if why := h.blocker(e); why != "" {
		return &why
	}
	return nil
}

// IsRevertible is whether to offer "revert" for this entry. The current data can still refuse it.
func IsRevertible(e Entry) bool { return WhyNotRevertible(e) == nil }

func refusal(e Entry, message string) error {
	if e.RevertedAt != nil {
		return refused(AlreadyReverted, message)
	}
	return refused(NotRevertible, message)
}

func loadEntry(ctx context.Context, userID, id string) (Entry, error) {
	e, err := GetChange(ctx, userID, id)
	if errs.Is(err, errs.NotFoundCode) {
		err = refused(NotFound, "That change was not found.")
	}
	return e, err
}

type Result struct {
	// Entry is the entry the revert wrote.
	Entry Entry `json:"entry"`
	// Reverted is the entry that was undone, now marked reverted.
	Reverted Entry `json:"reverted"`
	// Warnings are what could not be restored along with it (a deleted document, say).
	Warnings []string `json:"warnings"`
}

// Refusal is the error of a revert that was refused, or nil.
func Refusal(err error) *errs.Error {
	if e := errs.As(err); e != nil && e.Name == errorName {
		return e
	}
	return nil
}

// unchanged are the fields an update names only to say what it belongs to.
func unchanged(before, after audit.Snapshot) (out []string) {
	for k, v := range before {
		if x, both := after[k]; both && audit.Equal(v, x) {
			out = append(out, k)
		}
	}
	return out
}

// RevertChange undoes one entry of the user's change log: a create is deleted, a
// delete is recreated from before (same id), an update gets the earlier values
// of the fields it changed. It writes an entry of its own and marks this one
// reverted, all in one transaction under the lock of the data it touches. A
// refusal (see Refusal) has a message fit for display.
func RevertChange(ctx context.Context, userID, entryID string) (Result, error) {
	var out Result
	initial, err := loadEntry(ctx, userID, entryID)
	if err != nil {
		return out, err
	}
	if why := WhyNotRevertible(initial); why != nil {
		return out, refusal(initial, *why)
	}
	h := handlers[initial.EntityType]
	var inv inverse
	var warnings []string
	written, err := db.TxValue(ctx, h.lock(userID, initial), func(ctx context.Context) (string, error) {
		// Read again under the lock: another revert may have won meanwhile.
		entry, err := GetChange(ctx, userID, entryID)
		if err != nil {
			return "", err
		}
		if why := WhyNotRevertible(entry); why != nil {
			return "", refusal(entry, *why)
		}
		c := &revertCtx{Context: ctx, userID: userID, entry: entry, warnings: []string{}}
		if inv, err = h.revert(c); err != nil {
			return "", err
		}
		warnings = c.warnings
		written, err := audit.Record(ctx, audit.Entry{UserID: userID, Action: inv.action, EntityID: inv.entityID, Summary: inv.summary,
			Before: inv.before, After: inv.after, RevertOf: &entry.ID, Context: unchanged(inv.before, inv.after)})
		if err != nil {
			return "", err
		}
		marked, err := db.Update(ctx, "change_log", db.Values{"reverted_at": db.Now(), "reverted_by_entry_id": written},
			"user_id = ? AND id = ? AND reverted_at IS NULL", userID, entry.ID)
		if err == nil && marked == 0 {
			err = refused(AlreadyReverted, "This change was undone already.")
		}
		return written, err
	})
	if err != nil {
		// A validation of the shared code refused the inverse change.
		if errs.IsUniqueViolation(err) {
			return out, conflict("The data changed while undoing, try again.")
		}
		return out, asConflict(err)
	}
	if inv.postCommit != nil {
		// The revert is committed; leftovers are swept later.
		if err := inv.postCommit(ctx); err != nil {
			log.Printf("revert follow-up failed: %s", errs.Describe(err))
		}
	}
	out.Warnings = warnings
	if out.Entry, err = GetChange(ctx, userID, written); err != nil {
		return out, err
	}
	out.Reverted, err = GetChange(ctx, userID, entryID)
	return out, err
}

// Stopped is the entry a batch stopped at.
type Stopped struct {
	EntryID string
	Error   *errs.Error
}

type BatchResult struct {
	Results []Result
	// StoppedAt is the first entry that was refused; the ones after it were not tried.
	StoppedAt *Stopped
}

// RevertChanges reverts several entries, newest first (so a change made on top
// of another is undone before it), each in its own transaction. It stops at the
// first entry that is refused; what was reverted before stays reverted. Entries
// reverted already are skipped. Unknown ids are reported before anything changes.
func RevertChanges(ctx context.Context, userID string, entryIDs []string) (BatchResult, error) {
	out := BatchResult{Results: []Result{}}
	var entries []Entry
	seen := map[string]bool{}
	for _, id := range entryIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		e, err := loadEntry(ctx, userID, id)
		if refused := Refusal(err); refused != nil {
			out.StoppedAt = &Stopped{id, refused}
			return out, nil
		}
		if err != nil {
			return out, err
		}
		entries = append(entries, e)
	}
	slices.SortStableFunc(entries, func(a, b Entry) int { return cmp.Or(cmp.Compare(b.Seq, a.Seq), strings.Compare(b.ID, a.ID)) })
	for _, e := range entries {
		if e.RevertedAt != nil && e.RevertOfEntryID == nil {
			continue
		}
		result, err := RevertChange(ctx, userID, e.ID)
		if refused := Refusal(err); refused != nil {
			out.StoppedAt = &Stopped{e.ID, refused}
			return out, nil
		}
		if err != nil {
			return out, err
		}
		out.Results = append(out.Results, result)
	}
	return out, nil
}
