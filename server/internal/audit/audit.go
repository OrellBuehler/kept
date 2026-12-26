// Package audit writes and reads the change log: one entry per create, update
// and delete of user data, in the transaction that makes the change.
package audit

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// Kinds of actors.
const (
	Web    = "web"
	App    = "app"
	API    = "api"
	MCP    = "mcp"
	System = "system"
)

var ActorKinds = []string{Web, App, API, MCP, System}

// Actor is who makes the change that is running. UserID is the signed-in user;
// a system actor has none and the log takes the owner of the data.
type Actor struct {
	Kind   string `json:"kind"`
	UserID string `json:"userId"`
	// TokenID is the API token or MCP connection, when the caller has one.
	TokenID *string `json:"tokenId,omitempty"`
	// Label is a display snapshot of the token's name.
	Label *string `json:"label,omitempty"`
}

type actorKey struct{}

// As returns ctx with the actor of everything done with it.
func As(ctx context.Context, a Actor) context.Context { return context.WithValue(ctx, actorKey{}, &a) }

// AsSystem is As for background work.
func AsSystem(ctx context.Context, label string) context.Context {
	a := Actor{Kind: System}
	if label != "" {
		a.Label = &label
	}
	return As(ctx, a)
}

// Current is the actor of the running request or job, or nil.
func Current(ctx context.Context) *Actor { a, _ := ctx.Value(actorKey{}).(*Actor); return a }

// Snapshot is a JSON object of values: minor units, YYYY-MM-DD strings, epoch
// milliseconds (int64, never an Instant), booleans, ids. Anything missing is nil.
type Snapshot = map[string]any

func actorFor(ctx context.Context, userID string) (kind string, token, label *string) {
	a := Current(ctx)
	if a == nil {
		return System, nil, nil
	}
	if a.Kind != System && a.UserID != userID {
		// Acting for one user on another's data never happens; do not credit it to the first.
		log.Print("change recorded by an actor that does not own the data")
		return System, nil, nil
	}
	return a.Kind, a.TokenID, a.Label
}

// MaxRevertibleIDs is how many ids of affected rows an entry keeps. Past it only
// the count is kept and the entry cannot be reverted.
const MaxRevertibleIDs = 10_000

// Entry is one change to record.
type Entry struct {
	// UserID is the owner of the data.
	UserID   string
	Action   string
	EntityID string
	// Summary is a short label such as a creditor name. Never an amount.
	Summary *string
	Before  Snapshot
	After   Snapshot
	// RevertOf is set by a revert: the entry it undoes.
	RevertOf *string

	// Context are the fields an update names although they did not change; they go last.
	Context []string
}

// Record writes one entry in the open transaction and returns its id. Never put
// secrets in Before or After. An update passes only the fields it touched (see RecordUpdate).
func Record(ctx context.Context, e Entry) (string, error) {
	if !db.InTx(ctx) {
		return "", errors.New("audit.Record must run inside a transaction: the entry has to commit or roll back with the change")
	}
	if _, ok := ops[e.Action]; !ok {
		return "", fmt.Errorf("audit: unknown action %q", e.Action)
	}
	kind, token, label := actorFor(ctx, e.UserID)
	entity, _, _ := strings.Cut(e.Action, ".")
	// A split keeps other fields than the rest of its entity, in another order.
	fields := entity
	if e.Action == "transaction.split" {
		fields = e.Action
	}
	return db.Insert(ctx, "change_log", db.Values{
		"user_id": e.UserID, "actor_kind": kind, "actor_token_id": token, "actor_label": label,
		"action": e.Action, "entity_type": entity, "entity_id": e.EntityID, "summary": e.Summary,
		"before": snapshotJSON(fields, e.Before, e.Context), "after": snapshotJSON(fields, e.After, e.Context), "revert_of_entry_id": e.RevertOf,
	})
}

func snapshotJSON(entity string, s Snapshot, context []string) db.JSON {
	if s == nil {
		return nil
	}
	fields, last := jsonx.Object{}, jsonx.Object{}
	for _, m := range ordered(entity, s).(jsonx.Object) {
		if slices.Contains(context, m.Key) {
			last = append(last, m)
		} else {
			fields = append(fields, m)
		}
	}
	return db.JSON(jsonx.Marshal(append(fields, last...)))
}

// Equal compares two snapshot values as they are stored.
func Equal(a, b any) bool { return string(jsonx.Marshal(a)) == string(jsonx.Marshal(b)) }

// Diff holds the fields of after that differ from before; ok is false when none do.
func Diff(before, after Snapshot) (b, a Snapshot, ok bool) {
	b, a = Snapshot{}, Snapshot{}
	for k, v := range after {
		if !Equal(before[k], v) {
			b[k], a[k] = before[k], v
		}
	}
	return b, a, len(a) > 0
}

// RecordUpdate records an update from the full snapshot before to the full
// snapshot after as the fields that changed, and nothing when none did. keep
// names fields both sides hold even when equal.
func RecordUpdate(ctx context.Context, e Entry, before, after Snapshot, keep ...string) error {
	b, a, ok := Diff(before, after)
	if !ok {
		return nil
	}
	for _, k := range keep {
		if _, changed := a[k]; !changed {
			b[k], a[k] = before[k], after[k]
			e.Context = append(e.Context, k)
		}
	}
	e.Before, e.After = b, a
	_, err := Record(ctx, e)
	return err
}

// Pick takes fields out of a row (a struct or map) by their JSON names.
func Pick(row any, keys ...string) Snapshot {
	all := Object(row)
	out := make(Snapshot, len(keys))
	for _, k := range keys {
		out[k] = all[k]
	}
	return out
}

// Object is a value's JSON members, with instants as epoch milliseconds.
func Object(row any) Snapshot {
	tree, _ := jsonx.Plain(row).(map[string]any)
	return tree
}
