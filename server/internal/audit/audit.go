// Package audit writes the audit log: one entry per create, update and delete of
// user data and per event of a person's sign-in and keys, in the transaction
// that makes the change.
package audit

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// Kinds of actors.
const (
	Web = "web"
	App = "app"
	API = "api"
	MCP = "mcp"
	// Admin is an administrator acting on another person's sign-in.
	Admin  = "admin"
	System = "system"
)

var ActorKinds = []string{Web, App, API, MCP, Admin, System}

// Actor is who makes the change that is running. UserID is the signed-in user;
// an administrator or the system has none and the log takes the owner of the data.
type Actor struct {
	Kind   string `json:"kind"`
	UserID string `json:"userId"`
	// TokenID is the API token or MCP connection, when the caller has one.
	TokenID *string `json:"tokenId,omitempty"`
	// Label is a display snapshot of the token's name.
	Label *string `json:"label,omitempty"`
	// Session is the sign-in it acts in, see SessionRef.
	Session *string `json:"session,omitempty"`
}

// SessionRef names a session in the log: enough of its id to tell sign-ins
// apart. The id itself is the hash of a secret and stays out of it.
func SessionRef(sessionID string) string { return sessionID[:min(len(sessionID), 16)] }

// Origin is where a request came from. Kind is Web or App.
type Origin struct {
	Kind string
	// Address is an IP address, "" when unknown.
	Address string
	// Client is the User-Agent.
	Client string
}

type originKey struct{}

const maxClientLength = 300

// From returns ctx with the origin of everything done with it.
func From(ctx context.Context, o Origin) context.Context {
	// PostgreSQL refuses text that is not UTF-8, and a header can be anything.
	client := []rune(strings.TrimSpace(strings.ToValidUTF8(o.Client, "")))
	o.Client = string(client[:min(len(client), maxClientLength)])
	return context.WithValue(ctx, originKey{}, o)
}

// SignedIn is ctx with the owner of a session as the actor, on the web or in an
// app as the request came.
func SignedIn(ctx context.Context, userID, sessionID string) context.Context {
	a := Actor{Kind: Web, UserID: userID}
	if o, ok := ctx.Value(originKey{}).(Origin); ok && o.Kind != "" {
		a.Kind = o.Kind
	}
	if sessionID != "" {
		a.Session = new(SessionRef(sessionID))
	}
	return As(ctx, a)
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

// actorValues are the columns that say who acted.
func actorValues(ctx context.Context, userID string) db.Values {
	v := db.Values{"actor_kind": System, "actor_token_id": nil, "actor_label": nil, "actor_session": nil, "actor_address": nil, "actor_client": nil}
	a := Current(ctx)
	if a == nil {
		return v
	}
	own := a.UserID == userID
	if a.Kind != System && a.Kind != Admin && !own {
		// Acting for one user on another's data never happens; do not credit it to the first.
		log.Print("change recorded by an actor that does not own the data")
		return v
	}
	v["actor_kind"], v["actor_token_id"], v["actor_label"], v["actor_session"] = a.Kind, a.TokenID, a.Label, a.Session
	// Where an administrator is, is not the business of the account's owner.
	if o, ok := ctx.Value(originKey{}).(Origin); ok && own {
		if o.Address != "" {
			v["actor_address"] = o.Address
		}
		if o.Client != "" {
			v["actor_client"] = o.Client
		}
	}
	return v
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
	entity, _, _ := strings.Cut(e.Action, ".")
	// A split keeps other fields than the rest of its entity, in another order.
	fields := entity
	if e.Action == "transaction.split" {
		fields = e.Action
	}
	row := actorValues(ctx, e.UserID)
	maps.Copy(row, db.Values{
		"user_id": e.UserID, "action": e.Action, "entity_type": entity, "entity_id": e.EntityID, "summary": e.Summary,
		"before": snapshotJSON(fields, e.Before, e.Context), "after": snapshotJSON(fields, e.After, e.Context), "revert_of_entry_id": e.RevertOf,
	})
	return db.Insert(ctx, "change_log", row)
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
