// Package revert reads the change log and undoes its entries.
package revert

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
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
	TokenID *string `json:"tokenId"`
	// Session is the sign-in the change was made in, see audit.SessionRef.
	Session    *string `json:"session"`
	EntityType *string `json:"entityType"`
	EntityID   *string `json:"entityId"`
	// Security limits to security events, or to changes of data when false.
	Security *bool `json:"security"`
	// Op is what was done, one of audit.Ops.
	Op *string `json:"op"`
	// From and To are the first and last day, in the server's time zone.
	From *string `json:"from"`
	To   *string `json:"to"`
	// Query searches everything an entry shows, see finder.
	Query *string `json:"query"`
	// Before limits to entries older than this cursor (a NextCursor of an earlier page).
	Before *string `json:"before"`
	Limit  *int    `json:"limit"`
}

type ChangeActor struct {
	Kind    string  `json:"kind"`
	TokenID *string `json:"tokenId"`
	Label   *string `json:"label"`
	// Session, Address and Client say which sign-in, IP address and browser, app
	// or script it was; nil for entries of earlier versions.
	Session *string `json:"session"`
	Address *string `json:"address"`
	Client  *string `json:"client"`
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
	ActorSession      *string     `db:"actor_session"`
	ActorAddress      *string     `db:"actor_address"`
	ActorClient       *string     `db:"actor_client"`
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
const selectChanges = `SELECT id, seq, created_at, actor_kind, actor_token_id, actor_label, actor_session, actor_address, actor_client, action, entity_type, entity_id, summary,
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
		ID: r.ID, Seq: r.Seq, At: r.CreatedAt.Ms(), Actor: ChangeActor{r.ActorKind, r.ActorTokenID, r.ActorLabel, r.ActorSession, r.ActorAddress, r.ActorClient},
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
	for _, text := range []*string{f.TokenID, f.Session, f.EntityType, f.EntityID, f.Query} {
		if text != nil && (*text == "" || js.Len(*text) > 100) {
			return false
		}
	}
	for _, day := range []*string{f.From, f.To} {
		if day != nil && !form.IsDate(*day) {
			return false
		}
	}
	if f.Op != nil && !slices.Contains(audit.Ops, *f.Op) {
		return false
	}
	if f.Before != nil && !cursorPattern.MatchString(*f.Before) {
		return false
	}
	return f.Limit == nil || *f.Limit >= 1 && *f.Limit <= MaxChangeLimit
}

// startOf is the first moment of a day in the server's time zone.
func startOf(date string) db.Instant {
	y, m, d := dates.Parse(date).Date()
	return db.Instant(time.Date(y, m, d, 0, 0, 0, 0, time.Local).UnixMilli())
}

func conditions(f ChangeFilters) (sql string, args []any) {
	add := func(condition string, values ...any) {
		sql, args = sql+" AND "+condition, append(args, values...)
	}
	for _, c := range []struct {
		column string
		value  *string
	}{{"actor_kind", f.ActorKind}, {"actor_token_id", f.TokenID}, {"actor_session", f.Session}, {"entity_type", f.EntityType}, {"entity_id", f.EntityID}} {
		if c.value != nil {
			add(c.column+" = ?", *c.value)
		}
	}
	if f.Security != nil {
		in := "IN"
		if !*f.Security {
			in = "NOT IN"
		}
		add("entity_type "+in+" (?)", audit.SecurityTypes)
	}
	if f.Op != nil {
		var names []string
		for _, a := range audit.Actions {
			if a.Op == *f.Op {
				names = append(names, a.Name)
			}
		}
		add("action IN (?)", names)
	}
	if f.From != nil {
		add("created_at >= ?", startOf(*f.From))
	}
	if f.To != nil {
		add("created_at < ?", startOf(dates.AddDays(*f.To, 1)))
	}
	return sql, args
}

// searchBatch is how many entries a search reads at a time.
const searchBatch = 500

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
	batch := limit + 1
	var find *finder
	if f.Query != nil {
		var err error
		if find, err = newFinder(ctx, userID, *f.Query); err != nil {
			return page, err
		}
		batch = searchBatch
	}
	where, args := conditions(f)
	args = append([]any{userID}, args...)
	older, at := "", []any(nil)
	after := func(seq int64, id string) { older, at = " AND (seq < ? OR (seq = ? AND id < ?))", []any{seq, seq, id} }
	if f.Before != nil {
		seqText, id, _ := strings.Cut(*f.Before, ":")
		seq, err := strconv.ParseInt(seqText, 10, 64)
		if err != nil {
			return page, err
		}
		after(seq, id)
	}
	for {
		rows, err := db.All[row](ctx, selectChanges+where+older+" ORDER BY seq DESC, id DESC LIMIT ?", append(slices.Concat(args, at), batch)...)
		if err != nil {
			return page, err
		}
		for _, r := range rows {
			if find != nil && !find.mayMatch(r) {
				continue
			}
			e, err := r.entry()
			if err != nil {
				return page, err
			}
			if find != nil && !find.matches(e) {
				continue
			}
			if len(page.Items) == limit {
				last := page.Items[limit-1]
				page.NextCursor = new(strconv.FormatInt(last.Seq, 10) + ":" + last.ID)
				return page, nil
			}
			e.Before, e.After = boundedSnapshot(e.Before), boundedSnapshot(e.After)
			page.Items = append(page.Items, e)
		}
		if len(rows) < batch {
			return page, nil
		}
		after(rows[batch-1].Seq, rows[batch-1].ID)
	}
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
