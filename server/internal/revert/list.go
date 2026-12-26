// Package revert reads the change log and undoes its entries.
package revert

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

const (
	DefaultChangeLimit = 50
	MaxChangeLimit     = 200
	// ListArrayLimit is the longest list ListChanges shows; longer ones become their count.
	ListArrayLimit = 20
)

type ChangeFilters struct {
	ActorKind *string `json:"actorKind"`
	// TokenID is the api token or mcp connection that acted.
	TokenID    *string `json:"tokenId"`
	EntityType *string `json:"entityType"`
	EntityID   *string `json:"entityId"`
	// Before limits to entries older than this cursor (a NextCursor of an earlier page).
	Before *string `json:"before"`
	Limit  *int    `json:"limit"`
}

type ChangeActor struct {
	Kind    string  `json:"kind"`
	TokenID *string `json:"tokenId"`
	Label   *string `json:"label"`
}

// Entry is one row of the change log.
type Entry struct {
	ID string `json:"id"`
	// Seq is the insertion order, the listing key.
	Seq int64 `json:"seq"`
	// At is when the change was committed, epoch milliseconds.
	At         int64       `json:"at"`
	Actor      ChangeActor `json:"actor"`
	Action     string      `json:"action"`
	EntityType string      `json:"entityType"`
	EntityID   string      `json:"entityId"`
	Summary    *string     `json:"summary"`
	// Before is nil for creates; for updates the fields the change touched as
	// they were; for deletes the whole entity.
	Before *Snapshot `json:"before"`
	// After is nil for deletes.
	After             *Snapshot `json:"after"`
	RevertedAt        *int64    `json:"revertedAt"`
	RevertedByEntryID *string   `json:"revertedByEntryId"`
	// RevertOfEntryID is set on the entry a revert writes: the entry it undid.
	RevertOfEntryID *string `json:"revertOfEntryId"`
}

type ChangePage struct {
	Items []Entry `json:"items"`
	// NextCursor goes in as Before for the next (older) page; nil on the last page.
	NextCursor *string `json:"nextCursor"`
}

type row struct {
	ID                string      `db:"id"`
	Seq               int64       `db:"seq"`
	CreatedAt         db.Instant  `db:"created_at"`
	ActorKind         string      `db:"actor_kind"`
	ActorTokenID      *string     `db:"actor_token_id"`
	ActorLabel        *string     `db:"actor_label"`
	Action            string      `db:"action"`
	EntityType        string      `db:"entity_type"`
	EntityID          string      `db:"entity_id"`
	Summary           *string     `db:"summary"`
	Before            db.JSON     `db:"before"`
	After             db.JSON     `db:"after"`
	RevertedAt        *db.Instant `db:"reverted_at"`
	RevertedByEntryID *string     `db:"reverted_by_entry_id"`
	RevertOfEntryID   *string     `db:"revert_of_entry_id"`
}

// The snapshots are read as text: a decoded document would lose the order of its keys.
const selectChanges = `SELECT id, seq, created_at, actor_kind, actor_token_id, actor_label, action, entity_type, entity_id, summary,
	CAST("before" AS TEXT) AS "before", CAST("after" AS TEXT) AS "after", reverted_at, reverted_by_entry_id, revert_of_entry_id
	FROM change_log WHERE user_id = ?`

func snapshotFrom(j db.JSON) (*Snapshot, error) {
	if j == nil {
		return nil, nil
	}
	s := &Snapshot{}
	if err := s.UnmarshalJSON(j); err != nil {
		return nil, err
	}
	if s.members == nil {
		return nil, nil
	}
	return s, nil
}

func (r row) entry() (Entry, error) {
	e := Entry{
		ID: r.ID, Seq: r.Seq, At: r.CreatedAt.Ms(), Actor: ChangeActor{r.ActorKind, r.ActorTokenID, r.ActorLabel},
		Action: r.Action, EntityType: r.EntityType, EntityID: r.EntityID, Summary: r.Summary,
		RevertedByEntryID: r.RevertedByEntryID, RevertOfEntryID: r.RevertOfEntryID,
	}
	if r.RevertedAt != nil {
		e.RevertedAt = new(r.RevertedAt.Ms())
	}
	var err error
	if e.Before, err = snapshotFrom(r.Before); err != nil {
		return e, err
	}
	e.After, err = snapshotFrom(r.After)
	return e, err
}

// bounded replaces lists above ListArrayLimit items by their count, at any depth.
func bounded(v any) any {
	switch x := v.(type) {
	case []any:
		if len(x) > ListArrayLimit {
			return jsonx.Object{{Key: "count", Value: len(x)}, {Key: "truncated", Value: true}}
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = bounded(e)
		}
		return out
	case jsonx.Object:
		out := make(jsonx.Object, len(x))
		for i, m := range x {
			out[i] = jsonx.Member{Key: m.Key, Value: bounded(m.Value)}
		}
		return out
	}
	return v
}

func boundedSnapshot(s *Snapshot) *Snapshot {
	if s == nil {
		return nil
	}
	return &Snapshot{bounded(s.members).(jsonx.Object)}
}

var cursorPattern = regexp.MustCompile(`^[0-9]{1,16}:[0-9A-Za-z-]{1,64}$`)

func validFilters(f ChangeFilters) bool {
	if f.ActorKind != nil && !slices.Contains(audit.ActorKinds, *f.ActorKind) {
		return false
	}
	for _, id := range []*string{f.TokenID, f.EntityType, f.EntityID} {
		if id != nil && (*id == "" || js.Len(*id) > 100) {
			return false
		}
	}
	if f.Before != nil && !cursorPattern.MatchString(*f.Before) {
		return false
	}
	return f.Limit == nil || *f.Limit >= 1 && *f.Limit <= MaxChangeLimit
}

// ListChanges is the user's changes, newest first, Limit at a time. Long lists
// inside before and after are replaced by their count; GetChange has them whole.
func ListChanges(ctx context.Context, userID string, f ChangeFilters) (ChangePage, error) {
	page := ChangePage{Items: []Entry{}}
	if !validFilters(f) {
		return page, errs.New(errs.Invalid, "That filter or page cursor is not valid.")
	}
	limit := DefaultChangeLimit
	if f.Limit != nil {
		limit = *f.Limit
	}
	q, args := selectChanges, []any{userID}
	for _, c := range []struct {
		column string
		value  *string
	}{{"actor_kind", f.ActorKind}, {"actor_token_id", f.TokenID}, {"entity_type", f.EntityType}, {"entity_id", f.EntityID}} {
		if c.value != nil {
			q, args = q+" AND "+c.column+" = ?", append(args, *c.value)
		}
	}
	if f.Before != nil {
		seqText, id, _ := strings.Cut(*f.Before, ":")
		seq, err := strconv.ParseInt(seqText, 10, 64)
		if err != nil {
			return page, err
		}
		q, args = q+" AND (seq < ? OR (seq = ? AND id < ?))", append(args, seq, seq, id)
	}
	rows, err := db.All[row](ctx, q+" ORDER BY seq DESC, id DESC LIMIT ?", append(args, limit+1)...)
	if err != nil {
		return page, err
	}
	for _, r := range rows[:min(len(rows), limit)] {
		e, err := r.entry()
		if err != nil {
			return page, err
		}
		e.Before, e.After = boundedSnapshot(e.Before), boundedSnapshot(e.After)
		page.Items = append(page.Items, e)
	}
	if len(rows) > limit {
		last := page.Items[len(page.Items)-1]
		page.NextCursor = new(strconv.FormatInt(last.Seq, 10) + ":" + last.ID)
	}
	return page, nil
}

// GetChange is one entry with its lists whole, inside the caller's transaction if it has one.
func GetChange(ctx context.Context, userID, id string) (Entry, error) {
	r, err := db.First[row](ctx, selectChanges+" AND id = ? LIMIT 1", userID, id)
	if err != nil {
		return Entry{}, err
	}
	if r == nil {
		return Entry{}, errs.NotFound("Change")
	}
	return r.entry()
}
