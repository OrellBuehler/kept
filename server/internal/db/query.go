package db

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/OrellBuehler/kept/server/internal/clock"
)

type queryer interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
}

func conn(ctx context.Context, write bool) queryer {
	if f := frameOf(ctx); f != nil {
		return f.tx
	}
	d := Current()
	if write {
		return d.rw
	}
	return d.ro
}

// Strict makes a column without a field an error. Tests only.
var Strict bool

// expand writes each slice argument as a list, for IN (?), and numbers the
// placeholders for PostgreSQL. An empty slice becomes NULL, so `x IN (?)`
// matches nothing; guard a NOT IN yourself.
func expand(q string, args []any) (string, []any) {
	pg := IsPostgres()
	var b strings.Builder
	b.Grow(len(q) + 16)
	out := make([]any, 0, len(args))
	next := 0
	put := func(v any) {
		out = append(out, v)
		if pg {
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(len(out)))
		} else {
			b.WriteByte('?')
		}
	}
	quoted := byte(0)
	for i := 0; i < len(q); i++ {
		c := q[i]
		if quoted != 0 {
			if c == quoted {
				quoted = 0
			}
			b.WriteByte(c)
			continue
		}
		switch c {
		case '\'', '"':
			quoted = c
			b.WriteByte(c)
		case '?':
			if next >= len(args) {
				panic("db: more placeholders than arguments in: " + q)
			}
			arg := args[next]
			next++
			v := reflect.ValueOf(arg)
			_, isJSON := arg.(JSON)
			if v.IsValid() && v.Kind() == reflect.Slice && v.Type().Elem().Kind() != reflect.Uint8 && !isJSON {
				if v.Len() == 0 {
					b.WriteString("NULL")
				}
				for j := range v.Len() {
					if j > 0 {
						b.WriteByte(',')
					}
					put(v.Index(j).Interface())
				}
				continue
			}
			put(arg)
		default:
			b.WriteByte(c)
		}
	}
	if next != len(args) {
		panic(fmt.Sprintf("db: %d arguments for %d placeholders in: %s", len(args), next, q))
	}
	return b.String(), out
}

func writes(q string) bool {
	q = strings.TrimLeft(q, " \n\t(")
	word, _, _ := strings.Cut(q, " ")
	return !strings.EqualFold(word, "select") && !strings.EqualFold(word, "with")
}

type scanPlan struct {
	scalar bool
	fields map[string][]int
}

var plans sync.Map

func planFor(t reflect.Type) *scanPlan {
	if p, ok := plans.Load(t); ok {
		return p.(*scanPlan)
	}
	p := &scanPlan{}
	if t.Kind() != reflect.Struct || t == reflect.TypeFor[time.Time]() || reflect.PointerTo(t).Implements(reflect.TypeFor[sql.Scanner]()) {
		p.scalar = true
	} else {
		p.fields = map[string][]int{}
		var walk func(t reflect.Type, index []int)
		walk = func(t reflect.Type, index []int) {
			for i := range t.NumField() {
				f := t.Field(i)
				at := append(slices.Clone(index), i)
				if tag := f.Tag.Get("db"); tag != "" && tag != "-" {
					if old, ok := p.fields[tag]; !ok || len(at) < len(old) {
						p.fields[tag] = at
					}
				} else if f.Anonymous && f.Type.Kind() == reflect.Struct {
					walk(f.Type, at)
				}
			}
		}
		walk(t, nil)
	}
	plans.Store(t, p)
	return p
}

// All runs a query and returns every row, scanned by column name into the `db`
// tags of T (embedded structs included), or into T itself when it is a scalar.
// A column T has no field for is skipped: a newer version may have added it.
func All[T any](ctx context.Context, q string, args ...any) ([]T, error) {
	text, list := expand(q, args)
	rows, err := conn(ctx, writes(q)).QueryContext(ctx, text, list...)
	if err != nil {
		return nil, fmt.Errorf("query failed: %w", err)
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	plan := planFor(reflect.TypeFor[T]())
	out := []T{}
	targets := make([]any, len(names))
	for rows.Next() {
		var row T
		if plan.scalar {
			targets[0] = &row
		} else {
			v := reflect.ValueOf(&row).Elem()
			for i, n := range names {
				index, ok := plan.fields[n]
				if !ok {
					if Strict {
						return nil, fmt.Errorf("db: %s has no field for column %q", v.Type(), n)
					}
					targets[i] = new(any)
					continue
				}
				targets[i] = v.FieldByIndex(index).Addr().Interface()
			}
		}
		if err := rows.Scan(targets...); err != nil {
			return nil, fmt.Errorf("scan failed: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// First returns the first row, or nil when there is none. Add LIMIT 1 to the query.
func First[T any](ctx context.Context, q string, args ...any) (*T, error) {
	rows, err := All[T](ctx, q, args...)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

// Value returns the single value of an aggregate query such as SELECT count(*).
func Value[T any](ctx context.Context, q string, args ...any) (T, error) {
	v, err := First[T](ctx, q, args...)
	if v == nil {
		var zero T
		return zero, err
	}
	return *v, err
}

// Exec runs a statement and returns the number of rows it changed.
func Exec(ctx context.Context, q string, args ...any) (int64, error) {
	text, list := expand(q, args)
	res, err := conn(ctx, true).ExecContext(ctx, text, list...)
	if err != nil {
		return 0, fmt.Errorf("statement failed: %w", err)
	}
	return res.RowsAffected()
}

// Cols lists T's columns qualified by a table alias: Cols[model.Bill]("b") is
// `b.id, b.user_id, …`; with an empty alias they are bare.
func Cols[T any](alias string) string {
	t := reflect.TypeFor[T]()
	if alias != "" {
		alias += "."
	}
	var out []string
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for i := range t.NumField() {
			f := t.Field(i)
			if tag := f.Tag.Get("db"); tag != "" && tag != "-" {
				out = append(out, alias+tag)
			} else if f.Anonymous && f.Type.Kind() == reflect.Struct {
				walk(f.Type)
			}
		}
	}
	walk(t)
	return strings.Join(out, ", ")
}

// Values maps column names to values.
type Values map[string]any

// ID makes a random UUID, the primary key of most tables.
func ID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// NewID makes the ids of inserted rows when it is set. Tests only.
var NewID func(table string) string

var lastSeq atomic.Int64

// NextSeq is the insertion-order key of `seq` columns: a microsecond clock,
// strictly increasing within the process.
func NextSeq() int64 {
	for {
		last := lastSeq.Load()
		next := max(int64(clock.Now())*1000, last+1)
		if lastSeq.CompareAndSwap(last, next) {
			return next
		}
	}
}

// ResetSeq forgets the last key, for tests that move the clock back.
func ResetSeq() { lastSeq.Store(0) }

func complete(table string, v Values) (Values, string) {
	out := make(Values, len(v)+2)
	for k, x := range v {
		out[k] = x
	}
	id := ""
	for _, c := range Columns(table) {
		_, given := out[c.Name]
		switch c.Gen {
		case GenID:
			if !given && NewID != nil {
				out[c.Name] = NewID(table)
			} else if !given {
				out[c.Name] = ID()
			}
		case GenSeq:
			if !given {
				out[c.Name] = NextSeq()
			}
		}
		if c.Name == "id" {
			id, _ = out["id"].(string)
		}
	}
	return out, id
}

func insertSQL(table string, rows []Values, suffix string) (string, []any) {
	names := make([]string, 0, len(rows[0]))
	for k := range rows[0] {
		names = append(names, k)
	}
	slices.Sort(names)
	known := Columns(table)
	for _, n := range names {
		if !slices.ContainsFunc(known, func(c Column) bool { return c.Name == n }) {
			panic("db: " + table + " has no column " + n)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, `INSERT INTO %s ("%s") VALUES `, table, strings.Join(names, `","`))
	args := make([]any, 0, len(rows)*len(names))
	for i, r := range rows {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString("(?" + strings.Repeat(",?", len(names)-1) + ")")
		for _, n := range names {
			args = append(args, r[n])
		}
	}
	if suffix != "" {
		b.WriteString(" " + suffix)
	}
	return b.String(), args
}

// Insert adds one row and returns its id. `id` and `seq` are made when left
// out, created_at and updated_at by the database.
func Insert(ctx context.Context, table string, v Values) (string, error) {
	full, id := complete(table, v)
	q, args := insertSQL(table, []Values{full}, "")
	_, err := Exec(ctx, q, args...)
	return id, err
}

// InsertRow adds one row and returns T's columns of it as stored.
func InsertRow[T any](ctx context.Context, table string, v Values) (*T, error) {
	full, _ := complete(table, v)
	q, args := insertSQL(table, []Values{full}, "RETURNING "+Cols[T](""))
	return First[T](ctx, q, args...)
}

// InsertOn adds one row with an ON CONFLICT clause and returns the number of
// rows written (0 when DO NOTHING applied).
func InsertOn(ctx context.Context, table string, v Values, conflict string) (int64, error) {
	full, _ := complete(table, v)
	q, args := insertSQL(table, []Values{full}, conflict)
	return Exec(ctx, q, args...)
}

const maxParams = 30_000

// InsertAll adds many rows, all with the same columns, in as few statements as
// the parameter limit allows.
func InsertAll(ctx context.Context, table string, rows []Values, suffix string) error {
	for i := range rows {
		rows[i], _ = complete(table, rows[i])
	}
	for len(rows) > 0 {
		n := min(len(rows), max(1, maxParams/len(rows[0])))
		q, args := insertSQL(table, rows[:n], suffix)
		if _, err := Exec(ctx, q, args...); err != nil {
			return err
		}
		rows = rows[n:]
	}
	return nil
}

func updateSQL(table string, set Values, where string, args []any) (string, []any) {
	names := make([]string, 0, len(set)+1)
	for k := range set {
		names = append(names, k)
	}
	if _, ok := set["updated_at"]; !ok {
		names = append(names, "updated_at")
	}
	slices.Sort(names)
	all := make([]any, 0, len(names)+len(args))
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = `"` + n + `" = ?`
		if v, ok := set[n]; ok {
			all = append(all, v)
		} else {
			all = append(all, clock.Now())
		}
	}
	return fmt.Sprintf("UPDATE %s SET %s WHERE %s", table, strings.Join(parts, ", "), where), append(all, args...)
}

// Update sets columns (and updated_at) on the rows matching where.
func Update(ctx context.Context, table string, set Values, where string, args ...any) (int64, error) {
	q, all := updateSQL(table, set, where, args)
	return Exec(ctx, q, all...)
}

// UpdateRows is Update returning T's columns of the changed rows, or their ids when T is string.
func UpdateRows[T any](ctx context.Context, table string, set Values, where string, args ...any) ([]T, error) {
	q, all := updateSQL(table, set, where, args)
	returning := "id"
	if reflect.TypeFor[T]().Kind() == reflect.Struct {
		returning = Cols[T]("")
	}
	return All[T](ctx, q+" RETURNING "+returning, all...)
}

func Delete(ctx context.Context, table, where string, args ...any) (int64, error) {
	return Exec(ctx, "DELETE FROM "+table+" WHERE "+where, args...)
}

// Chunks splits a list for IN clauses that could exceed the parameter limit.
func Chunks[T any](list []T, size int) [][]T {
	var out [][]T
	for len(list) > size {
		out = append(out, list[:size])
		list = list[size:]
	}
	if len(list) > 0 {
		out = append(out, list)
	}
	return out
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func EscapeLike(s string) string { return likeEscaper.Replace(s) }

// LikeContains is a case-insensitive "column contains text" condition with one
// argument: LikeContains("t.note") + the value of ContainsArg(text). Case
// folding is ASCII only on SQLite and Unicode on PostgreSQL.
func LikeContains(column string) string {
	return "lower(" + column + `) LIKE lower(?) ESCAPE '\'`
}

func ContainsArg(text string) string { return "%" + EscapeLike(text) + "%" }
