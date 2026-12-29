// Package parity replays recorded calls: what the server of release 0.10.0 did
// in its test suite. The same database, files, clock and arguments must still
// give the same result and leave the same rows, apart from what changed on
// purpose (since.go). The recording is parity/recording.db.gz and stays as it is.
//
// A package's test calls Run with its functions under their recorded names;
// pages and endpoints are replayed by RunRoutes.
package parity

import (
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	_ "github.com/OrellBuehler/kept/server/internal/model" // registers the tables
	"github.com/OrellBuehler/kept/server/internal/storage"
	"github.com/OrellBuehler/kept/server/internal/version"
	"github.com/OrellBuehler/kept/server/internal/web"
)

// Funcs maps recorded names ("ledger/accounts.createAccount") to Go functions.
// A function takes an optional context.Context and then the recorded arguments
// in order (decoded by their `json` names; missing trailing ones are zero), and
// returns a value, an error, both or nothing. Wrap a function whose signature differs.
type Funcs map[string]any

// Skip names recorded cases that are known not to apply, with the reason: a
// function ("ledger/logos.prepareLogo"), a test of the recorded suite ("dedupe >
// finds the pair"), the calls of a function in a test ("<function> @ <test>")
// or the second one of them ("<function> @ <test> #2").
type Skip map[string]string

// Unordered are functions that return a list in no promised order.
var Unordered = map[string]bool{}

func (s Skip) has(c recorded) bool {
	at := c.Name + " @ " + c.Test
	return s[c.Name] != "" || s[c.Test] != "" || s[at] != "" || s[fmt.Sprintf("%s #%d", at, c.nth)] != ""
}

type world struct {
	DB    map[string]string `json:"db"`
	Blobs map[string]string `json:"blobs"`
}

type recorded struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	File    string            `json:"file"`
	Test    string            `json:"test"`
	Now     float64           `json:"now"`
	Env     map[string]string `json:"env"`
	Actor   any               `json:"actor"`
	Args    []json.RawMessage `json:"args"`
	Before  *world            `json:"before"`
	After   *world            `json:"after"`
	Outcome map[string]any    `json:"outcome"`

	// Counts the calls of the function in its test.
	nth int
}

type table struct {
	Table   string   `json:"table"`
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
}

var corpus *sql.DB

func open(t testing.TB) {
	t.Helper()
	if corpus == nil {
		path, err := unpack(filepath.Join(moduleRoot(), "parity"))
		if err != nil {
			t.Fatal(err)
		}
		if corpus, err = sql.Open("sqlite", "file:"+path+"?mode=ro&immutable=1"); err != nil {
			t.Fatal(err)
		}
	}
	db.Strict = true
	setup(t)
}

// unpack returns the unpacked recording, which stays next to the packed one.
// Packages are tested side by side, so it appears under its name when complete.
func unpack(dir string) (path string, err error) {
	path = filepath.Join(dir, "recording.db")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	packed, err := os.Open(path + ".gz")
	if err != nil {
		return "", err
	}
	defer packed.Close()
	z, err := gzip.NewReader(packed)
	if err != nil {
		return "", err
	}
	out, err := os.CreateTemp(dir, "recording.db.*")
	if err != nil {
		return "", err
	}
	defer os.Remove(out.Name())
	_, err = io.Copy(out, z)
	if err := errors.Join(err, out.Close()); err != nil {
		return "", err
	}
	return path, os.Rename(out.Name(), path)
}

func moduleRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// recordedVersion is what the recorded server says it is.
const recordedVersion = "0.10.0"

var ready bool

func setup(t testing.TB) {
	if ready {
		return
	}
	time.Local = time.UTC
	version.Version = recordedVersion
	cfg := db.Config{Path: ":memory:", TransactionTimeoutMs: 60_000}
	if address := os.Getenv("KEPT_PARITY_POSTGRES"); address != "" {
		url, err := ownDatabase(address)
		if err != nil {
			t.Fatal(err)
		}
		cfg = db.Config{Postgres: true, URL: url, PoolMax: 4, Prepare: true}
	}
	d, err := db.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	db.Use(d)
	ready = true
}

// ownDatabase makes an empty database for this test binary next to the given
// one: packages are tested side by side.
func ownDatabase(address string) (string, error) {
	u, err := url.Parse(address)
	if err != nil {
		return "", err
	}
	admin, err := sql.Open("pgx", address)
	if err != nil {
		return "", err
	}
	defer admin.Close()
	dir, _ := os.Getwd()
	_, dir, _ = strings.Cut(dir, "/internal/")
	name := "kept_parity_" + strings.ReplaceAll(dir, "/", "_")
	if _, err := admin.Exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)"); err != nil {
		return "", err
	}
	if _, err := admin.Exec("CREATE DATABASE " + name); err != nil {
		return "", err
	}
	u.Path = "/" + name
	return u.String(), nil
}

func data(id string) (string, error) {
	var body string
	err := corpus.QueryRow("SELECT body FROM data WHERE id = ?", id).Scan(&body)
	return body, err
}

// Dataset decodes something the recording keeps under a name of its own.
func Dataset(t testing.TB, id string, out any) {
	t.Helper()
	open(t)
	body, err := data(id)
	if err == nil {
		err = json.Unmarshal([]byte(body), out)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func names(t testing.TB, pattern string) []string {
	rows, err := corpus.Query("SELECT DISTINCT name FROM cases WHERE name GLOB ? ORDER BY name", pattern)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		_ = rows.Scan(&n)
		out = append(out, n)
	}
	return out
}

func cases(t testing.TB, name string) []recorded {
	rows, err := corpus.Query("SELECT body FROM cases WHERE name = ? ORDER BY rowid", name)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []recorded
	calls := map[string]int{}
	for rows.Next() {
		var body string
		_ = rows.Scan(&body)
		var c recorded
		if err := json.Unmarshal([]byte(body), &c); err != nil {
			t.Fatal(err)
		}
		// The addresses of requests carry random ids.
		c.Name = name
		calls[c.Test]++
		c.nth = calls[c.Test]
		out = append(out, c)
	}
	return out
}

// Run replays the recorded calls of each function. The recorded functions
// under the prefixes of the given names that have no Go counterpart are listed
// in the log, so nothing is left out silently.
func Run(t *testing.T, funcs Funcs, skip Skip) {
	open(t)
	modules := map[string]bool{}
	for _, name := range jsonx.SortedKeys(funcs) {
		module, fn, _ := strings.Cut(name, ".")
		modules[module] = true
		f := funcs[name]
		t.Run(module+"/"+fn, func(t *testing.T) {
			list := cases(t, name)
			if len(list) == 0 {
				t.Fatalf("no recorded calls of %s", name)
			}
			replayAll(t, name, list, skip, func(c recorded, ctx context.Context) result { return call(c, ctx, f) })
		})
	}
	for _, m := range jsonx.SortedKeys(modules) {
		for _, n := range names(t, m+".*") {
			if _, ok := funcs[n]; !ok && skip[n] == "" {
				t.Logf("recorded but not replayed: %s", n)
			}
		}
	}
}

// RunRoutes replays the recorded calls of the registered pages and endpoints
// whose names match a pattern ("(app)/accounts*"), and full requests for
// "http:…" patterns ("http:* /api/external/v1/*").
func RunRoutes(t *testing.T, skip Skip, patterns ...string) {
	open(t)
	for _, p := range patterns {
		var found []string
		if strings.HasPrefix(p, "http:") {
			found = names(t, p)
		} else {
			for _, kind := range []string{"page:", "layout:", "endpoint:"} {
				found = append(found, names(t, kind+globEscape(p))...)
			}
		}
		if len(found) == 0 {
			t.Errorf("no recorded calls match %q", p)
		}
		for _, name := range found {
			t.Run(name, func(t *testing.T) {
				run := routeFor(name)
				if run == nil {
					t.Fatalf("%s is not registered", name)
				}
				replayAll(t, name, cases(t, name), skip, run)
			})
		}
	}
}

func globEscape(p string) string { return strings.ReplaceAll(p, "[", "[[]") }

func routeFor(name string) func(c recorded, ctx context.Context) result {
	kind, rest, _ := strings.Cut(name, ":")
	page := func(load func(e *web.Event) (any, error)) func(recorded, context.Context) result {
		return func(c recorded, ctx context.Context) result {
			e, err := eventOf(c.Args[0], ctx)
			if err != nil {
				return result{err: err}
			}
			v, err := load(e)
			return result{value: v, err: err, event: e, any: true}
		}
	}
	switch kind {
	case "layout":
		if web.Layout() == nil {
			return nil
		}
		return page(web.Layout())
	case "page":
		if route, action, ok := strings.Cut(rest, "?/"); ok {
			if p := web.Pages()[route]; p != nil && p.Actions[action] != nil {
				return page(p.Actions[action])
			}
			return nil
		}
		route := strings.TrimSuffix(rest, "#load")
		if p := web.Pages()[route]; p != nil && p.Load != nil {
			return page(p.Load)
		}
	case "endpoint":
		route, method, _ := strings.Cut(rest, "#")
		if p := web.Endpoints()[route]; p != nil && p.Methods[method] != nil {
			return page(func(e *web.Event) (any, error) {
				r, err := p.Methods[method](e)
				return r, err
			})
		}
	case "http":
		s := &web.Server{Config: web.Config{BodyLimit: -1}}
		return func(c recorded, ctx context.Context) result {
			e, err := eventOf(c.Args[0], ctx)
			if err != nil {
				return result{err: err}
			}
			return result{value: s.HandleSecured(e), any: true}
		}
	}
	return nil
}

type result struct {
	value any
	// any: a page's value, compared strictly (null is not "missing").
	any   bool
	err   error
	event *web.Event
}

const shown = 5

func replayAll(t *testing.T, name string, list []recorded, skip Skip, run func(c recorded, ctx context.Context) result) {
	only := os.Getenv("KEPT_PARITY_CASE")
	failed, ran := 0, 0
	for _, c := range list {
		if only != "" && c.ID != only && !strings.Contains(c.Test, only) {
			continue
		}
		if skip.has(c) {
			continue
		}
		ran++
		problems := replay(c, run)
		if len(problems) == 0 {
			continue
		}
		failed++
		if failed <= shown || only != "" {
			t.Errorf("case %s (call %d in its test)\n  %s > %s\n  %s", c.ID, c.nth, c.File, c.Test, strings.Join(problems, "\n  "))
			if only != "" {
				args, _ := json.MarshalIndent(c.Args, "    ", "  ")
				want, _ := json.MarshalIndent(c.Outcome, "    ", "  ")
				t.Logf("args: %s\noutcome: %s", args, want)
			}
		}
	}
	if failed > 0 {
		t.Errorf("%s: %d of %d recorded calls differ (KEPT_PARITY_CASE=<id or test> replays one)", name, failed, ran)
	}
}

var envNames = regexp.MustCompile(`^(KEPT_|ORIGIN$|ADDRESS_HEADER$)`)

func setEnv(want map[string]string) {
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if envNames.MatchString(k) && !strings.HasPrefix(k, "KEPT_PARITY") {
			if _, ok := want[k]; !ok {
				os.Unsetenv(k)
			}
		}
	}
	for k, v := range want {
		if envNames.MatchString(k) {
			os.Setenv(k, v)
		}
	}
	// The recorded server ran in development mode, which allows the public key.
	if os.Getenv("KEPT_SECRET_KEY") == "" {
		os.Setenv("KEPT_ALLOW_INSECURE_KEY", "true")
	}
}

// arrange puts the server into the state the call was recorded in.
func arrange(c recorded) (ctx context.Context, before []table, store storage.Store, err error) {
	replayed = c.Name
	setEnv(c.Env)
	clock.Freeze(clock.Instant(int64(c.Now)))
	store = storage.NewMemory()
	storage.Use(store)
	resetLimiters()
	db.ResetSeq()
	ctx = context.Background()
	if a, ok := c.Actor.(map[string]any); ok {
		actor := audit.Actor{}
		actor.Kind, _ = a["kind"].(string)
		actor.UserID, _ = a["userId"].(string)
		if v, ok := a["tokenId"].(string); ok {
			actor.TokenID = &v
		}
		if v, ok := a["label"].(string); ok {
			actor.Label = &v
		}
		ctx = audit.As(ctx, actor)
	}
	if c.Before == nil {
		return ctx, nil, store, nil
	}
	if before, err = loadTables(c.Before.DB); err != nil {
		return nil, nil, nil, err
	}
	if err := fill(before); err != nil {
		return nil, nil, nil, fmt.Errorf("loading the database: %w", err)
	}
	for key, id := range c.Before.Blobs {
		b, err := blob(id)
		if err == nil {
			err = store.Put(ctx, key, b, "")
		}
		if err != nil {
			return nil, nil, nil, err
		}
	}
	return ctx, before, store, nil
}

// Visit calls visit with the recorded requests of an endpoint in a test, each on the data it was recorded with.
func Visit(t *testing.T, name, test string, visit func(e *web.Event)) {
	t.Helper()
	open(t)
	defer clock.Unfreeze()
	for _, c := range cases(t, name) {
		if c.Test != test {
			continue
		}
		ctx, _, _, err := arrange(c)
		if err != nil {
			t.Fatal(err)
		}
		e, err := eventOf(c.Args[0], ctx)
		if err != nil {
			t.Fatal(err)
		}
		visit(e)
	}
}

func replay(c recorded, run func(c recorded, ctx context.Context) result) (problems []string) {
	defer clock.Unfreeze()
	ctx, before, store, err := arrange(c)
	if err != nil {
		return []string{"harness: " + err.Error()}
	}
	db.NewID = recordedIDs(c)
	defer func() { db.NewID = nil }()
	res := func() (r result) {
		defer func() {
			p := recover()
			if err, ok := p.(error); ok && !strings.HasPrefix(err.Error(), "runtime error") {
				// A deliberate panic, such as an amount out of range.
				r = result{err: err}
			} else if p != nil {
				problems = append(problems, fmt.Sprintf("panic: %v\n%s", p, trimStack(debug.Stack())))
			}
		}()
		return run(c, ctx)
	}()
	if len(problems) > 0 {
		dirty = true
		return problems
	}
	bg.Drain(5 * time.Second)

	want, got := newNaming(c, before), newNaming(c, before)
	if c.After != nil {
		expected, err := loadTables(c.After.DB)
		if err != nil {
			return []string{"harness: " + err.Error()}
		}
		actual, err := dump()
		if err != nil {
			return []string{"harness: " + err.Error()}
		}
		problems = append(problems, compareWorlds(want, got, expected, actual)...)
		problems = append(problems, compareBlobs(ctx, want, got, c.After.Blobs, store)...)
	}
	if list, ok := c.Outcome["value"].([]any); ok && Unordered[c.Name] {
		c.Outcome["value"] = map[string]any{"$set": list}
	}
	return append(compareOutcome(want, got, c.Outcome, res), problems...)
}

// recordedIDs hands out the ids the recorded call gave its new rows, in the
// order it made them: rows that differ in nothing else are listed by id.
func recordedIDs(c recorded) func(table string) string {
	if c.Before == nil || c.After == nil {
		return nil
	}
	next := map[string][]string{}
	before := c.Before.DB
	for name, id := range c.After.DB {
		if before[name] == id {
			continue
		}
		known := map[any]bool{}
		for _, version := range []string{before[name], id} {
			if version == "" {
				continue
			}
			list, err := loadTables(map[string]string{name: version})
			if err != nil {
				return nil
			}
			at := slices.Index(list[0].Columns, "id")
			if at < 0 {
				break
			}
			for _, row := range list[0].Rows {
				if s, ok := row[at].(string); ok && !known[s] {
					known[s] = true
					if version == id {
						next[name] = append(next[name], s)
					}
				}
			}
		}
	}
	return func(table string) string {
		if len(next[table]) == 0 {
			return db.ID()
		}
		id := next[table][0]
		next[table] = next[table][1:]
		return id
	}
}

func trimStack(b []byte) string {
	lines := strings.Split(string(b), "\n")
	keep := []string{}
	for _, l := range lines {
		if strings.Contains(l, "/server/internal/") && !strings.Contains(l, "/parity/") {
			keep = append(keep, "    "+strings.TrimSpace(l))
		}
	}
	return strings.Join(keep[:min(len(keep), 12)], "\n")
}

func blob(id string) ([]byte, error) {
	body, err := data(id)
	if err != nil {
		return nil, err
	}
	var s string
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(s)
}

func loadTables(ids map[string]string) ([]table, error) {
	out := make([]table, 0, len(ids))
	for _, name := range jsonx.SortedKeys(ids) {
		body, err := data(ids[name])
		if err != nil {
			return nil, err
		}
		var t table
		d := json.NewDecoder(strings.NewReader(body))
		d.UseNumber()
		if err := d.Decode(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

var filled = map[string]bool{}

// dirty: the last run may have left a transaction open; start over.
var dirty bool

func fill(tables []table) error {
	d := db.Current().Raw()
	ctx := context.Background()
	c, err := d.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	pg := db.IsPostgres()
	exec := func(q string, args ...any) error { _, err := c.ExecContext(ctx, q, args...); return err }
	if pg {
		if err := exec("SET session_replication_role = replica"); err != nil {
			return err
		}
		defer func() { _ = exec("SET session_replication_role = origin") }()
	} else {
		if err := exec("PRAGMA foreign_keys = OFF"); err != nil {
			return err
		}
		defer func() { _ = exec("PRAGMA foreign_keys = ON") }()
	}
	if err := exec("BEGIN"); err != nil {
		return err
	}
	for _, name := range jsonx.SortedKeys(db.Tables()) {
		if err := exec("DELETE FROM " + name); err != nil {
			return err
		}
	}
	for _, t := range tables {
		cols := db.Columns(t.Table)
		kinds := make([]db.Kind, len(t.Columns))
		for i, n := range t.Columns {
			at := slices.IndexFunc(cols, func(c db.Column) bool { return c.Name == n })
			if at < 0 {
				return fmt.Errorf("%s.%s is unknown", t.Table, n)
			}
			kinds[i] = cols[at].Kind
		}
		marks := make([]string, len(t.Columns))
		for i := range marks {
			marks[i] = "?"
			if pg {
				marks[i] = fmt.Sprintf("$%d", i+1)
			}
		}
		q := fmt.Sprintf(`INSERT INTO %s ("%s") VALUES (%s)`, t.Table, strings.Join(t.Columns, `","`), strings.Join(marks, ","))
		for _, row := range t.Rows {
			args := make([]any, len(row))
			for i, v := range row {
				args[i] = stored(v, kinds[i], pg)
			}
			if err := exec(q, args...); err != nil {
				return fmt.Errorf("%s: %w", t.Table, err)
			}
		}
	}
	return exec("COMMIT")
}

func stored(v any, k db.Kind, pg bool) any {
	switch x := v.(type) {
	case json.Number:
		n, err := x.Int64()
		if err != nil {
			f, _ := x.Float64()
			return f
		}
		switch {
		case k == db.Bool && pg:
			return n != 0
		case k == db.Time && pg:
			return time.UnixMilli(n).UTC()
		}
		return n
	case map[string]any:
		s, _ := x["$bytes"].(string)
		b, _ := base64.StdEncoding.DecodeString(s)
		return b
	}
	return v
}

func dump() ([]table, error) {
	var out []table
	for _, name := range jsonx.SortedKeys(db.Tables()) {
		cols := db.Columns(name)
		t := table{Table: name}
		for _, c := range cols {
			t.Columns = append(t.Columns, c.Name)
		}
		order := " ORDER BY rowid"
		if db.IsPostgres() {
			order = " ORDER BY ctid"
		}
		rows, err := db.Current().Raw().Query(`SELECT "` + strings.Join(t.Columns, `","`) + `" FROM ` + name + order)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			row := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range row {
				ptrs[i] = &row[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return nil, err
			}
			for i, c := range cols {
				switch v := row[i].(type) {
				case time.Time:
					row[i] = v.UnixMilli()
				case bool:
					row[i] = int64(0)
					if v {
						row[i] = int64(1)
					}
				case []byte:
					if c.Kind != db.Bytes {
						row[i] = string(v)
					}
				}
				if c.Kind == db.JSONKind && row[i] != nil {
					if _, isText := row[i].(string); !isText {
						row[i] = jsonx.MarshalString(row[i])
					}
				}
			}
			t.Rows = append(t.Rows, row)
		}
		err = errors.Join(rows.Err(), rows.Close())
		if err != nil {
			return nil, err
		}
		if len(t.Rows) > 0 {
			out = append(out, t)
		}
	}
	return out, nil
}

func call(c recorded, ctx context.Context, fn any) (r result) {
	f := reflect.ValueOf(fn)
	t := f.Type()
	in := []reflect.Value{}
	args := c.Args
	for i := range t.NumIn() {
		p := t.In(i)
		if i == 0 && p == reflect.TypeFor[context.Context]() {
			in = append(in, reflect.ValueOf(ctx))
			continue
		}
		if t.IsVariadic() && i == t.NumIn()-1 {
			for _, a := range args {
				v := reflect.New(p.Elem())
				if err := decode(a, v.Interface()); err != nil {
					return result{err: fmt.Errorf("harness: argument %d: %w", i, err)}
				}
				in = append(in, v.Elem())
			}
			args = nil
			break
		}
		v := reflect.New(p)
		if len(args) > 0 {
			if p == reflect.TypeFor[*web.Event]() {
				e, err := eventOf(args[0], ctx)
				if err != nil {
					return result{err: err}
				}
				v.Elem().Set(reflect.ValueOf(e))
				r.event = e
			} else if p == reflect.TypeFor[url.Values]() {
				var q string
				if err := decode(args[0], &q); err != nil {
					return result{err: fmt.Errorf("harness: argument %d (%s): %w", i, p, err)}
				}
				values, _ := url.ParseQuery(q)
				v.Elem().Set(reflect.ValueOf(values))
			} else if err := decode(args[0], v.Interface()); err != nil {
				return result{err: fmt.Errorf("harness: argument %d (%s): %w", i, p, err)}
			}
			args = args[1:]
		}
		in = append(in, v.Elem())
	}
	out := f.Call(in)
	if n := len(out); n > 0 && t.Out(n-1) == reflect.TypeFor[error]() {
		if !out[n-1].IsNil() {
			r.err = out[n-1].Interface().(error)
		}
		out = out[:n-1]
	}
	if len(out) > 0 {
		r.value = out[0].Interface()
	}
	return r
}

// decode reads a recorded argument into a Go value by its json names.
func decode(raw json.RawMessage, dst any) error {
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return err
	}
	b, err := json.Marshal(untag(v))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

func untag(v any) any {
	switch x := v.(type) {
	case []any:
		for i := range x {
			x[i] = untag(x[i])
		}
		return x
	case map[string]any:
		switch {
		case x["$undefined"] != nil:
			return nil
		case x["$date"] != nil:
			return x["$date"]
		case x["$bytes"] != nil && len(x) == 1:
			return x["$bytes"]
		case x["$set"] != nil:
			return untag(x["$set"])
		case x["$url"] != nil:
			return x["$url"]
		case x["$query"] != nil:
			return x["$query"]
		case x["$bigint"] != nil:
			return json.Number(x["$bigint"].(string))
		case x["$number"] != nil:
			return nil
		case x["$regexp"] != nil:
			return x["$regexp"]
		case x["$map"] != nil:
			out := map[string]any{}
			for _, e := range x["$map"].([]any) {
				pair := e.([]any)
				out[fmt.Sprint(untag(pair[0]))] = untag(pair[1])
			}
			return out
		}
		out := make(map[string]any, len(x))
		for k, e := range x {
			if m, ok := e.(map[string]any); ok && m["$undefined"] != nil {
				continue
			}
			out[k] = untag(e)
		}
		return out
	}
	return v
}

func describeErr(err error) string {
	if e := errs.As(err); e != nil {
		return fmt.Sprintf("%s [%s] %s", e.Name, e.Code, e.Message)
	}
	return fmt.Sprintf("%T: %v", err, err)
}
