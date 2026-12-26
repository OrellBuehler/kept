// Package jsonx writes values the way the web app and the mobile apps expect
// them from JavaScript: a nil slice is [], a nil pointer is null, and a nil
// field tagged `omitempty` is left out ("undefined"). An empty string, zero or
// false is never left out.
package jsonx

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/OrellBuehler/kept/server/internal/clock"
)

// Set is a JavaScript Set of strings; in JSON a sorted list.
type Set map[string]struct{}

func NewSet(items ...string) Set {
	s := make(Set, len(items))
	for _, i := range items {
		s[i] = struct{}{}
	}
	return s
}
func (s Set) Has(k string) bool { _, ok := s[k]; return ok }
func (s Set) Add(k string)      { s[k] = struct{}{} }
func (s Set) Sorted() []string {
	out := make([]string, 0, len(s))
	for k := range s {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Object is an ordered JSON object built at run time.
type Object []Member
type Member struct {
	Key   string
	Value any
}

// Map is an object with keys made at run time, kept in the order they were
// added, as a JavaScript object keeps them.
type Map[V any] struct {
	keys   []string
	values map[string]V
}

func (m *Map[V]) Set(key string, v V) {
	if m.values == nil {
		m.values = map[string]V{}
	}
	if _, ok := m.values[key]; !ok {
		m.keys = append(m.keys, key)
	}
	m.values[key] = v
}
func (m *Map[V]) Get(key string) (V, bool) { v, ok := m.values[key]; return v, ok }
func (m *Map[V]) Keys() []string           { return m.keys }
func (m *Map[V]) Len() int                 { return len(m.keys) }
func (m Map[V]) JSONObject() Object {
	out := make(Object, 0, len(m.keys))
	for _, k := range m.keys {
		out = append(out, Member{k, m.values[k]})
	}
	return out
}

type field struct {
	name  string
	index []int
	omit  bool
}

var fieldCache sync.Map

func fieldsOf(t reflect.Type) []field {
	if f, ok := fieldCache.Load(t); ok {
		return f.([]field)
	}
	var out []field
	var walk func(t reflect.Type, index []int)
	walk = func(t reflect.Type, index []int) {
		for i := range t.NumField() {
			f := t.Field(i)
			at := append(slices.Clone(index), i)
			tag := f.Tag.Get("json")
			name, opts, _ := strings.Cut(tag, ",")
			if name == "-" {
				continue
			}
			if f.Anonymous && name == "" {
				ft := f.Type
				if ft.Kind() == reflect.Pointer {
					ft = ft.Elem()
				}
				if ft.Kind() == reflect.Struct {
					walk(ft, at)
					continue
				}
			}
			if !f.IsExported() {
				continue
			}
			if name == "" {
				name = f.Name
			}
			out = append(out, field{name, at, strings.Contains(opts, "omitempty")})
		}
	}
	walk(t, nil)
	// The shallowest field wins, as in Go and as a later spread does in JavaScript.
	best := map[string]int{}
	for i, f := range out {
		if j, ok := best[f.name]; !ok || len(f.index) < len(out[j].index) {
			best[f.name] = i
		}
	}
	kept := out[:0:0]
	for i, f := range out {
		if best[f.name] == i {
			kept = append(kept, f)
		}
	}
	fieldCache.Store(t, kept)
	return kept
}

type visitor interface {
	null()
	boolean(bool)
	integer(int64)
	float(float64)
	str(string)
	instant(clock.Instant)
	bytes([]byte)
	raw(json.RawMessage)
	list(n int, each func(i int))
	object(members []member)
}
type member struct {
	key  string
	emit func()
}

type rawJSON interface{ RawJSON() []byte }
type objecter interface{ JSONObject() Object }

func visit(v reflect.Value, out visitor) {
	if !v.IsValid() {
		out.null()
		return
	}
	if v.CanInterface() {
		switch x := v.Interface().(type) {
		case clock.Instant:
			out.instant(x)
			return
		case Set:
			s := x.Sorted()
			out.list(len(s), func(i int) { out.str(s[i]) })
			return
		case json.RawMessage:
			if x == nil {
				out.null()
			} else {
				out.raw(x)
			}
			return
		case rawJSON:
			if v.Kind() != reflect.Pointer || !v.IsNil() {
				if b := x.RawJSON(); b == nil {
					out.null()
				} else {
					out.raw(b)
				}
				return
			}
		case []byte:
			if x == nil {
				out.null()
			} else {
				out.bytes(x)
			}
			return
		case Object:
			members := make([]member, 0, len(x))
			for _, m := range x {
				members = append(members, member{m.Key, func() { visit(reflect.ValueOf(m.Value), out) }})
			}
			out.object(members)
			return
		case objecter:
			if v.Kind() != reflect.Pointer || !v.IsNil() {
				visit(reflect.ValueOf(x.JSONObject()), out)
				return
			}
		}
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			out.null()
			return
		}
		visit(v.Elem(), out)
	case reflect.Bool:
		out.boolean(v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		out.integer(v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		out.integer(int64(v.Uint()))
	case reflect.Float32, reflect.Float64:
		out.float(v.Float())
	case reflect.String:
		out.str(v.String())
	case reflect.Slice, reflect.Array:
		out.list(v.Len(), func(i int) { visit(v.Index(i), out) })
	case reflect.Map:
		keys := v.MapKeys()
		members := make([]member, 0, len(keys))
		for _, k := range keys {
			members = append(members, member{fmt.Sprint(k.Interface()), func() { visit(v.MapIndex(k), out) }})
		}
		slices.SortFunc(members, func(a, b member) int { return strings.Compare(a.key, b.key) })
		out.object(members)
	case reflect.Struct:
		fields := fieldsOf(v.Type())
		members := make([]member, 0, len(fields))
		for _, f := range fields {
			fv, err := v.FieldByIndexErr(f.index)
			if err != nil {
				continue // a nil embedded pointer adds nothing
			}
			if f.omit && isNil(fv) {
				continue
			}
			members = append(members, member{f.name, func() { visit(fv, out) }})
		}
		out.object(members)
	default:
		panic("jsonx: cannot encode " + v.Type().String())
	}
}

func isNil(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map:
		return v.IsNil()
	}
	return false
}

// ---- JSON -----------------------------------------------------------------

type writer struct{ b []byte }

func (w *writer) null()                   { w.b = append(w.b, "null"...) }
func (w *writer) boolean(v bool)          { w.b = strconv.AppendBool(w.b, v) }
func (w *writer) integer(v int64)         { w.b = strconv.AppendInt(w.b, v, 10) }
func (w *writer) float(v float64)         { w.b = append(w.b, Number(v)...) }
func (w *writer) str(v string)            { w.b = AppendString(w.b, v) }
func (w *writer) instant(v clock.Instant) { w.str(v.ISO()) }
func (w *writer) bytes(v []byte)          { w.str(base64.StdEncoding.EncodeToString(v)) }
func (w *writer) raw(v json.RawMessage)   { w.b = append(w.b, v...) }
func (w *writer) list(n int, each func(int)) {
	w.b = append(w.b, '[')
	for i := range n {
		if i > 0 {
			w.b = append(w.b, ',')
		}
		each(i)
	}
	w.b = append(w.b, ']')
}
func (w *writer) object(members []member) {
	w.b = append(w.b, '{')
	for i, m := range members {
		if i > 0 {
			w.b = append(w.b, ',')
		}
		w.str(m.key)
		w.b = append(w.b, ':')
		m.emit()
	}
	w.b = append(w.b, '}')
}

// Number formats a float as JavaScript does; NaN and infinities become null.
func Number(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "null"
	}
	if v == math.Trunc(v) && math.Abs(v) < 1e21 {
		if v == 0 {
			return "0"
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	if a := math.Abs(v); a >= 1e-6 && a < 1e21 {
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	s := strconv.FormatFloat(v, 'e', -1, 64)
	s = strings.Replace(s, "e-0", "e-", 1)
	return strings.Replace(s, "e+0", "e+", 1)
}

const hex = "0123456789abcdef"

// AppendString appends s as a JSON string, escaping only what JSON.stringify does.
func AppendString(b []byte, s string) []byte {
	b = append(b, '"')
	start := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if c >= 0x20 && c != '"' && c != '\\' {
				i++
				continue
			}
			b = append(b, s[start:i]...)
			switch c {
			case '"', '\\':
				b = append(b, '\\', c)
			case '\n':
				b = append(b, '\\', 'n')
			case '\r':
				b = append(b, '\\', 'r')
			case '\t':
				b = append(b, '\\', 't')
			case '\b':
				b = append(b, '\\', 'b')
			case '\f':
				b = append(b, '\\', 'f')
			default:
				b = append(b, '\\', 'u', '0', '0', hex[c>>4], hex[c&15])
			}
			i++
			start = i
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			b = append(b, s[start:i]...)
			b = append(b, "\ufffd"...)
			i++
			start = i
			continue
		}
		i += n
	}
	b = append(b, s[start:]...)
	return append(b, '"')
}

// Marshal writes v as JSON.
func Marshal(v any) []byte {
	w := &writer{b: make([]byte, 0, 1024)}
	visit(reflect.ValueOf(v), w)
	return w.b
}

func MarshalString(v any) string { return string(Marshal(v)) }

// ---- devalue ----------------------------------------------------------------

// Devalue writes v in the format of the devalue package, which keeps dates
// apart from strings; the web app reads page data and action results with it.
func Devalue(v any) string {
	d := &devaluer{strings: map[string]int{}, ints: map[int64]int{}}
	root := d.add(func() { visit(reflect.ValueOf(v), d) })
	_ = root
	return "[" + strings.Join(d.out, ",") + "]"
}

type devaluer struct {
	out     []string
	last    int
	strings map[string]int
	ints    map[int64]int
}

// add encodes one value and returns its index; the visitor stores it in d.last.
func (d *devaluer) add(emit func()) int {
	emit()
	return d.last
}
func (d *devaluer) push(s string) int {
	d.out = append(d.out, s)
	d.last = len(d.out) - 1
	return d.last
}
func (d *devaluer) null()          { d.push("null") }
func (d *devaluer) boolean(v bool) { d.push(strconv.FormatBool(v)) }
func (d *devaluer) integer(v int64) {
	if i, ok := d.ints[v]; ok {
		d.last = i
		return
	}
	d.ints[v] = d.push(strconv.FormatInt(v, 10))
}
func (d *devaluer) float(v float64) { d.push(Number(v)) }
func (d *devaluer) str(v string) {
	if i, ok := d.strings[v]; ok {
		d.last = i
		return
	}
	d.strings[v] = d.push(string(AppendString(nil, v)))
}
func (d *devaluer) instant(v clock.Instant) { d.push(`["Date","` + v.ISO() + `"]`) }
func (d *devaluer) bytes(v []byte) {
	d.push(`["Uint8Array","` + base64.StdEncoding.EncodeToString(v) + `"]`)
}
func (d *devaluer) raw(v json.RawMessage) {
	dec := json.NewDecoder(strings.NewReader(string(v)))
	dec.UseNumber()
	var x any
	if err := dec.Decode(&x); err != nil {
		d.null()
		return
	}
	d.any(x)
}
func (d *devaluer) any(x any) {
	switch t := x.(type) {
	case nil:
		d.null()
	case bool:
		d.boolean(t)
	case string:
		d.str(t)
	case json.Number:
		d.push(t.String())
	case []any:
		d.list(len(t), func(i int) { d.any(t[i]) })
	case map[string]any:
		members := make([]member, 0, len(t))
		for k, e := range t {
			members = append(members, member{k, func() { d.any(e) }})
		}
		slices.SortFunc(members, func(a, b member) int { return strings.Compare(a.key, b.key) })
		d.object(members)
	}
}
func (d *devaluer) list(n int, each func(int)) {
	at := d.push("")
	parts := make([]string, n)
	for i := range n {
		parts[i] = strconv.Itoa(d.add(func() { each(i) }))
	}
	d.out[at] = "[" + strings.Join(parts, ",") + "]"
	d.last = at
}
func (d *devaluer) object(members []member) {
	at := d.push("")
	parts := make([]string, len(members))
	for i, m := range members {
		parts[i] = string(AppendString(nil, m.key)) + ":" + strconv.Itoa(d.add(m.emit))
	}
	d.out[at] = "{" + strings.Join(parts, ",") + "}"
	d.last = at
}

// ---- plain tree ---------------------------------------------------------------

// Tree turns v into maps, slices and scalars; instants and bytes stay as they
// are. Used to compare results in tests.
func Tree(v any) any {
	t := &tree{}
	visit(reflect.ValueOf(v), t)
	return t.last
}

type tree struct{ last any }

func (t *tree) null()                   { t.last = nil }
func (t *tree) boolean(v bool)          { t.last = v }
func (t *tree) integer(v int64)         { t.last = float64(v) }
func (t *tree) float(v float64)         { t.last = v }
func (t *tree) str(v string)            { t.last = v }
func (t *tree) instant(v clock.Instant) { t.last = v }
func (t *tree) bytes(v []byte)          { t.last = v }
func (t *tree) raw(v json.RawMessage) {
	t.last = nil
	_ = json.Unmarshal(v, &t.last)
}
func (t *tree) list(n int, each func(int)) {
	out := make([]any, n)
	for i := range n {
		each(i)
		out[i] = t.last
	}
	t.last = out
}
func (t *tree) object(members []member) {
	out := make(map[string]any, len(members))
	for _, m := range members {
		m.emit()
		out[m.key] = t.last
	}
	t.last = out
}

// Plain is Tree with instants as epoch milliseconds and whole numbers as int64:
// the values a change-log snapshot holds.
func Plain(v any) any { return plain(Tree(v)) }

func plain(v any) any {
	switch t := v.(type) {
	case clock.Instant:
		return int64(t)
	case float64:
		if t == math.Trunc(t) && math.Abs(t) <= 1<<53 {
			return int64(t)
		}
	case []any:
		for i := range t {
			t[i] = plain(t[i])
		}
	case map[string]any:
		for k := range t {
			t[k] = plain(t[k])
		}
	}
	return v
}

// SortedKeys lists a map's keys in order.
func SortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Get is a member's value, nil when missing.
func (o Object) Get(key string) any {
	for _, m := range o {
		if m.Key == key {
			return m.Value
		}
	}
	return nil
}

// Ordered is Tree with objects as Object, in the order they would be written.
func Ordered(v any) any {
	t := &orderedTree{}
	visit(reflect.ValueOf(v), t)
	return t.last
}

type orderedTree struct{ tree }

func (t *orderedTree) list(n int, each func(int)) {
	out := make([]any, n)
	for i := range n {
		each(i)
		out[i] = t.last
	}
	t.last = out
}
func (t *orderedTree) object(members []member) {
	out := make(Object, 0, len(members))
	for _, m := range members {
		m.emit()
		out = append(out, Member{m.key, t.last})
	}
	t.last = out
}
