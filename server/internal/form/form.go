// Package form reads submitted forms and JSON bodies into Go values and
// collects the problems per field, with the same rules and texts as the web's
// schemas: every field is checked, a field stops at its first "hard" problem
// (missing, wrong type, not convertible), and object-level rules run after the
// fields.
package form

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/money"
)

// File is an uploaded file.
type File struct {
	Name string
	Type string
	Data []byte
}

// Entry is one submitted field: a text value or a file.
type Entry struct {
	Name  string
	Value string
	File  *File
}

// Form is a submitted form, in order.
type Form struct{ Entries []Entry }

// Get is the first text value of a field; "" and false when it was not sent.
func (f *Form) Get(name string) (string, bool) {
	for _, e := range f.Entries {
		if e.Name == name && e.File == nil {
			return e.Value, true
		}
	}
	return "", false
}

// Value is the first text value of a field, or "".
func (f *Form) Value(name string) string { v, _ := f.Get(name); return v }

// All lists every text value of a repeated field.
func (f *Form) All(name string) []string {
	out := []string{}
	for _, e := range f.Entries {
		if e.Name == name && e.File == nil {
			out = append(out, e.Value)
		}
	}
	return out
}

// Has reports whether a field, text or file, was sent.
func (f *Form) Has(name string) bool {
	return slices.ContainsFunc(f.Entries, func(e Entry) bool { return e.Name == name })
}

// File is the first upload of a field, or nil.
func (f *Form) File(name string) *File {
	for _, e := range f.Entries {
		if e.Name == name {
			return e.File
		}
	}
	return nil
}

func (f *Form) Files(name string) []*File {
	var out []*File
	for _, e := range f.Entries {
		if e.Name == name && e.File != nil {
			out = append(out, e.File)
		}
	}
	return out
}

func (f *Form) Add(name, value string) {
	f.Entries = append(f.Entries, Entry{Name: name, Value: value})
}

// last is what a flat view of the form holds: the last text value.
func (f *Form) last(name string) (any, bool) {
	for i := len(f.Entries) - 1; i >= 0; i-- {
		if e := f.Entries[i]; e.Name == name && e.File == nil {
			return e.Value, true
		}
	}
	return nil, false
}

// Values echoes submitted text for re-filling a form; a missing field is "".
// Never list a secret.
func (f *Form) Values(fields ...string) jsonx.Object {
	out := jsonx.Object{}
	for _, n := range fields {
		v, _ := f.last(n)
		s, _ := v.(string)
		out = append(out, jsonx.Member{Key: n, Value: s})
	}
	return out
}

// Errors are messages per field, in the order found; "form" holds those that
// belong to no field. In JSON an object of lists.
type Errors []FieldErrors
type FieldErrors struct {
	Field    string
	Messages []string
}

func (e Errors) JSONObject() jsonx.Object {
	out := make(jsonx.Object, 0, len(e))
	for _, f := range e {
		if f.Field != "form" {
			out = append(out, jsonx.Member{Key: f.Field, Value: f.Messages})
		}
	}
	for _, f := range e {
		if f.Field == "form" {
			out = append(out, jsonx.Member{Key: f.Field, Value: f.Messages})
		}
	}
	return out
}

// Error makes the error map with one message.
func Error(field, message string) Errors {
	if field == "" {
		field = "form"
	}
	return Errors{{field, []string{message}}}
}

func (e *Errors) Add(field, message string) {
	for i := range *e {
		if (*e)[i].Field == field {
			(*e)[i].Messages = append((*e)[i].Messages, message)
			return
		}
	}
	*e = append(*e, FieldErrors{field, []string{message}})
}

// Issue is one problem in the order it was found.
type Issue struct {
	Path    string
	Message string
}

// Parser reads fields and remembers what was wrong with them.
type Parser struct {
	get    func(name string) (any, bool)
	issues []Issue
	hard   bool
}

func Parse(f *Form) *Parser { return &Parser{get: f.last} }

// ParseJSON reads the members of a decoded JSON object (numbers as float64 or json.Number).
func ParseJSON(m map[string]any) *Parser {
	return &Parser{get: func(n string) (any, bool) { v, ok := m[n]; return v, ok }}
}

// ParseQuery reads query parameters, the last of a repeated one.
func ParseQuery(q url.Values) *Parser {
	return &Parser{get: func(n string) (any, bool) {
		v := q[n]
		if len(v) == 0 {
			return nil, false
		}
		return v[len(v)-1], true
	}}
}

// OK: no problem so far. What the web writes as an object-level `.transform()`
// runs only when this holds.
func (p *Parser) OK() bool { return len(p.issues) == 0 }

// Refinable: nothing was missing or of the wrong type. What the web writes as
// an object-level `.refine()`/`.superRefine()`/`.check()` runs when this holds,
// even when a length or pattern rule has failed.
func (p *Parser) Refinable() bool { return !p.hard }

// Fail adds a problem; field "" means the form as a whole.
func (p *Parser) Fail(field, message string) {
	p.issues = append(p.issues, Issue{field, message})
}

// Abort is Fail for a problem after which no object-level rule may run.
func (p *Parser) Abort(field, message string) {
	p.Fail(field, message)
	p.hard = true
}

func (p *Parser) Issues() []Issue { return p.issues }

// Failed: the field has a problem already.
func (p *Parser) Failed(field string) bool {
	return slices.ContainsFunc(p.issues, func(i Issue) bool { return i.Path == field })
}

// Errors groups the problems by field; nil when there are none.
func (p *Parser) Errors() Errors {
	var out Errors
	for _, i := range p.issues {
		f := i.Path
		if f == "" {
			f = "form"
		}
		f, _, _ = strings.Cut(f, ".")
		out.Add(f, i.Message)
	}
	return out
}

func (p *Parser) Has(name string) bool { _, ok := p.get(name); return ok }

// Raw is the value as sent: string, float64, bool, []any, map[string]any or nil.
func (p *Parser) Raw(name string) (any, bool) { return p.get(name) }

func typeName(v any, ok bool) string {
	if !ok {
		return "undefined"
	}
	switch t := v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "boolean"
	case float64:
		if math.IsNaN(t) {
			return "NaN"
		}
		return "number"
	case json.Number, int, int64:
		return "number"
	case []any, []string:
		return "array"
	}
	return "object"
}

// Expected is the text for a value of the wrong type.
func Expected(want string, v any, ok bool) string {
	return "Invalid input: expected " + want + ", received " + typeName(v, ok)
}

// Field is one text field being checked. Checks after a hard problem, or on an
// absent optional value, do nothing.
type Field struct {
	p      *Parser
	name   string
	v      string
	absent bool
	dead   bool
	issues int
}

func (f *Field) skip() bool { return f.absent || f.dead }

func (f *Field) fail(message string) { f.issues++; f.p.Fail(f.name, message) }
func (f *Field) abort(message string) {
	f.issues++
	f.dead = true
	f.p.Abort(f.name, message)
}

func (p *Parser) text(name string, v any, ok bool) *Field {
	f := &Field{p: p, name: name}
	s, isText := v.(string)
	if !isText {
		f.abort(Expected("string", v, ok))
	}
	f.v = s
	return f
}

// Str is a required text field (`z.string()`).
func (p *Parser) Str(name string) *Field {
	v, ok := p.get(name)
	return p.text(name, v, ok)
}

// Opt is a text field where missing or blank means "none" (`optionalOf`).
func (p *Parser) Opt(name string) *Field {
	v, ok := p.get(name)
	if s, isText := v.(string); !ok || v == nil || isText && js.Trim(s) == "" {
		return &Field{p: p, name: name, absent: true}
	}
	return p.text(name, v, ok)
}

// Maybe is a text field that may be missing (`z.string()….optional()`); blank is a value.
func (p *Parser) Maybe(name string) *Field {
	v, ok := p.get(name)
	if !ok {
		return &Field{p: p, name: name, absent: true}
	}
	return p.text(name, v, ok)
}

// Nullish is Maybe that also takes a JSON null as missing.
func (p *Parser) Nullish(name string) *Field {
	if v, _ := p.get(name); v == nil {
		return &Field{p: p, name: name, absent: true}
	}
	return p.Str(name)
}

// Text checks a value that is not a field of its own, such as a list item or a query value.
func (p *Parser) Text(path, value string) *Field { return &Field{p: p, name: path, v: value} }

// Default replaces a missing value (`.default("…")`).
func (f *Field) Default(v string) *Field {
	if f.absent {
		f.absent, f.v = false, v
	}
	return f
}

// Checkbox is true for "on", "true" and "1".
func (p *Parser) Checkbox(name string) bool {
	v, _ := p.get(name)
	s, _ := v.(string)
	return s == "on" || s == "true" || s == "1"
}

func (f *Field) Trim() *Field { f.v = js.Trim(f.v); return f }

// Upper and Lower are `.toUpperCase()`/`.toLowerCase()` of the schema.
func (f *Field) Upper() *Field { f.v = js.Upper(f.v); return f }
func (f *Field) Lower() *Field { f.v = js.Lower(f.v); return f }

// Then marks a `.transform()` or `.pipe()`: nothing after it runs when the
// field has a problem already.
func (f *Field) Then() *Field {
	if f.issues > 0 {
		f.dead = true
	}
	return f
}

// Map changes the value (`.transform(fn)`).
func (f *Field) Map(fn func(string) string) *Field {
	if f.Then(); !f.skip() {
		f.v = fn(f.v)
	}
	return f
}

func text(message []string, fallback string) string {
	if len(message) > 0 {
		return message[0]
	}
	return fallback
}

func (f *Field) Min(n int, message ...string) *Field {
	if !f.skip() && js.Len(f.v) < n {
		f.fail(text(message, fmt.Sprintf("Too small: expected string to have >=%d characters", n)))
	}
	return f
}

func (f *Field) Max(n int, message ...string) *Field {
	if !f.skip() && js.Len(f.v) > n {
		f.fail(text(message, fmt.Sprintf("Too big: expected string to have <=%d characters", n)))
	}
	return f
}

func (f *Field) Match(re *regexp.Regexp, message string) *Field {
	if !f.skip() && !re.MatchString(f.v) {
		f.fail(message)
	}
	return f
}

// Refine is `.refine(fn, message)`.
func (f *Field) Refine(ok func(string) bool, message string) *Field {
	if !f.skip() && !ok(f.v) {
		f.fail(message)
	}
	return f
}

// OneOf is `z.enum(options, message)`.
func (f *Field) OneOf(options []string, message ...string) *Field {
	if f.dead && !f.p.lastIsType(f.name) || f.absent {
		return f
	}
	if f.dead || !slices.Contains(options, f.v) {
		m := text(message, InvalidOption(options))
		if f.dead {
			// An enum reports a missing value with its own text.
			f.p.issues[len(f.p.issues)-1].Message = m
			return f
		}
		f.abort(m)
	}
	return f
}

func (p *Parser) lastIsType(name string) bool {
	if len(p.issues) == 0 {
		return false
	}
	last := p.issues[len(p.issues)-1]
	return last.Path == name && strings.HasPrefix(last.Message, "Invalid input: expected string")
}

// InvalidOption is the default text of a value outside a list.
func InvalidOption(options []string) string {
	q := make([]string, len(options))
	for i, o := range options {
		q[i] = `"` + o + `"`
	}
	if len(q) == 1 {
		return "Invalid input: expected " + q[0]
	}
	return "Invalid option: expected one of " + strings.Join(q, "|")
}

// Convert parses the text in a last step; a non-empty problem text is hard.
func Convert[T any](f *Field, fn func(string) (T, string)) T {
	var zero T
	if f.Then(); f.skip() {
		return zero
	}
	v, problem := fn(f.v)
	if problem != "" {
		f.abort(problem)
		return zero
	}
	return v
}

// ConvertPtr is Convert for an optional field: nil when absent or wrong.
func ConvertPtr[T any](f *Field, fn func(string) (T, string)) *T {
	v := Convert(f, fn)
	if f.skip() {
		return nil
	}
	return &v
}

// Get is the value; "" when absent or wrong.
func (f *Field) Get() string {
	if f.skip() {
		return ""
	}
	return f.v
}

// Ptr is the value, or nil when absent.
func (f *Field) Ptr() *string {
	if f.skip() {
		return nil
	}
	v := f.v
	return &v
}

// OK: the field has a value and no problem.
func (f *Field) OK() bool { return !f.skip() && f.issues == 0 }

// Int reads a whole number whose pattern was checked before, then its range.
// Bounds use the same text.
func (f *Field) Int(lo, hi int64, message string) *int64 {
	if f.Then(); f.skip() {
		return nil
	}
	n, err := strconv.ParseInt(f.v, 10, 64)
	if err != nil || n < lo || n > hi {
		f.fail(message)
	}
	return &n
}

// Date is a real date as YYYY-MM-DD, trimmed.
func (f *Field) Date() *Field { return f.Trim().Refine(IsDate, "Enter a date as YYYY-MM-DD.") }

var datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func IsDate(v string) bool {
	if !datePattern.MatchString(v) {
		return false
	}
	_, err := time.Parse(time.DateOnly, v)
	return err == nil && v >= "0100"
}

const (
	BadAmount  = "Enter a valid amount, e.g. 12.50."
	WideAmount = "Amount has too many decimal places or is too large."
)

// ParseMoney reads an amount in a currency; the second result is the problem.
func ParseMoney(value, currency string) (int64, string) {
	v, err := money.Parse(value, money.Exponent(currency))
	switch {
	case err == nil:
		return v, ""
	case strings.HasPrefix(err.Error(), money.ErrSyntax.Error()):
		return 0, BadAmount
	}
	return 0, WideAmount
}

// Amount reads an amount in a currency (`amountField`).
func (f *Field) Amount(currency string, nonZero bool) int64 {
	return Convert(f, func(s string) (int64, string) {
		v, problem := ParseMoney(s, currency)
		if problem == "" && nonZero && v == 0 {
			problem = "Amount must not be zero."
		}
		return v, problem
	})
}

// ---- JSON values --------------------------------------------------------------

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

// Integer is a required whole number of a JSON body (`z.number().int()` or `z.int()`), with bounds.
func (p *Parser) Integer(name string, lo, hi int64, message ...string) int64 {
	v, ok := p.get(name)
	n, isNumber := number(v)
	switch {
	case !isNumber:
		p.Abort(name, Expected("number", v, ok))
	case n != math.Trunc(n):
		p.Abort(name, "Invalid input: expected int, received number")
	case n < float64(lo):
		p.Fail(name, text(message, fmt.Sprintf("Too small: expected number to be >=%d", lo)))
	case n > float64(hi):
		p.Fail(name, text(message, fmt.Sprintf("Too big: expected number to be <=%d", hi)))
	default:
		return int64(n)
	}
	return 0
}

// MaybeInteger is Integer for a member that may be missing or null.
func (p *Parser) MaybeInteger(name string, lo, hi int64, message ...string) *int64 {
	if v, _ := p.get(name); v == nil {
		return nil
	}
	n := p.Integer(name, lo, hi, message...)
	return &n
}

// Bool is a member that may be missing.
func (p *Parser) Bool(name string, fallback bool) bool {
	v, ok := p.get(name)
	if !ok {
		return fallback
	}
	b, isBool := v.(bool)
	if !isBool {
		p.Abort(name, Expected("boolean", v, ok))
	}
	return b
}

// Strings is a list of texts; nil when missing.
func (p *Parser) Strings(name string) []string {
	v, ok := p.get(name)
	if !ok {
		return nil
	}
	list, isList := v.([]any)
	if !isList {
		if s, already := v.([]string); already {
			return s
		}
		p.Abort(name, Expected("array", v, ok))
		return nil
	}
	out := make([]string, 0, len(list))
	for i, x := range list {
		s, isText := x.(string)
		if !isText {
			p.Abort(name+"."+strconv.Itoa(i), Expected("string", x, true))
			continue
		}
		out = append(out, s)
	}
	return out
}
