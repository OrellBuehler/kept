package revert

import (
	"context"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/locks"
)

// Reasons a revert is refused.
const (
	NotFound        = "not_found"
	AlreadyReverted = "already_reverted"
	NotRevertible   = "not_revertible"
	ConflictReason  = "conflict"
)

var reasonCodes = map[string]string{NotFound: errs.NotFoundCode, AlreadyReverted: errs.Conflict, NotRevertible: errs.Invalid, ConflictReason: errs.Conflict}

const errorName = "RevertError"

// refused is a revert that was refused; message is written for the person looking at the log.
func refused(reason, message string) *errs.Error {
	return &errs.Error{Name: errorName, Reason: reason, Code: reasonCodes[reason], Message: message}
}

func conflict(message string) error { return refused(ConflictReason, message) }

// revertCtx is what a handler works with inside the revert transaction.
type revertCtx struct {
	context.Context
	userID string
	entry  Entry
	// warnings is what could not be restored along with the entry.
	warnings []string
}

// inverse is the change a revert makes, as the entry it writes.
type inverse struct {
	action   string
	entityID string
	summary  *string
	before   audit.Snapshot
	after    audit.Snapshot
	// postCommit is work that must follow the commit (file removal); a failure never fails the revert.
	postCommit func(ctx context.Context) error
}

// handler undoes one kind of entity. It checks that the data still looks the way
// the entry left it, performs the inverse change (never writing the change log
// itself) and returns the entry the revert should write.
type handler struct {
	// lock is the one key the revert transaction takes.
	lock func(userID string, e Entry) string
	// blocker is why an entry can never be reverted, judged from the entry alone; "" if it can be tried.
	blocker func(e Entry) string
	revert  func(c *revertCtx) (inverse, error)
}

func lockedBy(key func(userID string) string) func(string, Entry) string {
	return func(userID string, _ Entry) string { return key(userID) }
}

func savedOf(s *Snapshot, what string) (*Snapshot, error) {
	if s == nil {
		return nil, refused(NotRevertible, "This entry has no saved "+what+", so it cannot be undone.")
	}
	return s, nil
}

func bothSnapshots(e Entry) (before, after *Snapshot, err error) {
	if before, err = savedOf(e.Before, "state"); err != nil {
		return nil, nil, err
	}
	after, err = savedOf(e.After, "state")
	return before, after, err
}

// assertUnchanged refuses when any of expected's fields differs from current. It
// names the fields, never their values.
func assertUnchanged(current audit.Snapshot, expected *Snapshot, what string) error {
	var changed []string
	for _, k := range expected.keys() {
		if !equal(current[k], expected.Get(k)) {
			changed = append(changed, k)
		}
	}
	if len(changed) > 0 {
		return conflict(what + " was changed after this entry (" + strings.Join(changed, ", ") + "). Not undone, so that later changes are not lost.")
	}
	return nil
}

// asConflict turns the refusal of a shared validation into a refused revert.
func asConflict(err error) error {
	if e := errs.As(err); e != nil && e.Name != errorName {
		return conflict(e.Message)
	}
	return err
}

// state is an entity as a revert finds it now.
type state struct {
	id string
	// fields is what the entry's after is compared with.
	fields audit.Snapshot
	// deleted is what a delete entry keeps.
	deleted audit.Snapshot
	summary *string
}

type entity struct {
	// what is "The trade", for refusals.
	what string
	// find is nil when the entity does not exist.
	find   func(c *revertCtx) (*state, error)
	remove func(c *revertCtx, current *state) error
	// update sets values, the earlier values of the changed fields.
	update func(c *revertCtx, current *state, values *Snapshot) (*state, error)
	// restore recreates what a delete entry saved, under its old id.
	restore func(c *revertCtx, saved *Snapshot) (*state, error)
	// action is the action the revert writes, for an entity with more verbs than
	// create, update and delete; "" for the usual one.
	action func(op string, fields audit.Snapshot) string
}

// handler is the revert of an entity that stands on its own, under the ledger lock.
func (s entity) handler() handler {
	return handler{
		lock:    lockedBy(locks.Ledger),
		blocker: func(Entry) string { return "" },
		revert: func(c *revertCtx) (inverse, error) {
			e := c.entry
			action := func(op string, fields audit.Snapshot) string {
				if s.action != nil {
					if a := s.action(op, audit.Object(fields)); a != "" {
						return a
					}
				}
				kind, _, _ := strings.Cut(e.Action, ".")
				return kind + "." + op
			}
			out := inverse{entityID: e.EntityID}
			op := audit.OpOf(e.Action)
			if op == audit.Delete {
				saved, err := savedOf(e.Before, "state")
				if err != nil {
					return out, err
				}
				current, err := s.find(c)
				if err != nil {
					return out, err
				}
				if current != nil {
					return out, conflict(s.what + " exists again already.")
				}
				restored, err := s.restore(c, saved)
				if err != nil {
					return out, err
				}
				out.action, out.summary, out.after = action(audit.Create, restored.fields), restored.summary, restored.fields
				return out, nil
			}
			after, err := savedOf(e.After, "state")
			if err != nil {
				return out, err
			}
			current, err := s.find(c)
			if err != nil {
				return out, err
			}
			if current == nil {
				return out, conflict(s.what + " no longer exists.")
			}
			if err := assertUnchanged(current.fields, after, s.what); err != nil {
				return out, err
			}
			if op == audit.Create {
				if err := s.remove(c, current); err != nil {
					return out, err
				}
				out.action, out.summary, out.before = action(audit.Delete, current.fields), current.summary, current.deleted
				return out, nil
			}
			before, err := savedOf(e.Before, "state")
			if err != nil {
				return out, err
			}
			updated, err := s.update(c, current, before)
			if err != nil {
				return out, err
			}
			out.action, out.summary, out.before, out.after = action(audit.Update, before.values()), updated.summary, after.values(), before.values()
			return out, nil
		},
	}
}

// present are the columns of the fields a snapshot has; a field it lacks is left alone.
func present(s *Snapshot, columns map[string]string) db.Values {
	out := db.Values{}
	for field, column := range columns {
		if v, ok := s.lookup(field); ok {
			out[column] = v
		}
	}
	return out
}

func exists(ctx context.Context, table, userID, id string) (bool, error) {
	found, err := db.First[string](ctx, "SELECT id FROM "+table+" WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	return found != nil, err
}

func count(ctx context.Context, table, column, userID, id string) (int64, error) {
	return db.Value[int64](ctx, "SELECT count(*) FROM "+table+" WHERE user_id = ? AND "+column+" = ?", userID, id)
}

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return itoa(n) + " " + one + "s"
}

// asSnapshot reads values back the way a stored snapshot reads them.
func asSnapshot(v any) (*Snapshot, error) { return into[*Snapshot](v) }

// keep carries the creation time and order of a deleted row over to its restore.
func keep(v db.Values, saved *Snapshot, fields ...string) {
	for _, f := range fields {
		if n, ok := saved.Get(f).(int64); ok {
			if f == "createdAt" {
				v["created_at"] = db.Instant(n)
			} else {
				v[f] = n
			}
		}
	}
}
