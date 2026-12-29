package parity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/storage"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var resets []func()

// OnReset adds to what is forgotten before each case, for limiters kept above auth.
func OnReset(forget func()) { resets = append(resets, forget) }

func resetLimiters() {
	for _, l := range []*auth.Limiter{auth.LoginLimiter, auth.PasswordChangeLimiter, auth.SecondFactorLimiter, auth.TwoFactorManageLimiter,
		auth.PasskeyLoginLimiter, auth.PasskeyOptionsLimiter, auth.AppSignInLimiter, auth.SetupLimiter, auth.AdminActionLimiter,
		auth.APITokenConfirmLimiter, auth.CalendarLinkLimiter, web.AppAuthFailureLimiter} {
		l.Reset()
	}
	for _, forget := range resets {
		forget()
	}
}

const timeTolerance = 10_000

// recordedOn is when the recording was made, 29 December 2026.
const recordedOn = 1_798_511_400_000

var (
	uuid = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	// Values made at random, equal when both sides have one of the same kind.
	random = []*regexp.Regexp{
		regexp.MustCompile(`^[0-9a-f]{64}$`),
		regexp.MustCompile(`^\$argon2id\$`),
		regexp.MustCompile(`^v1\.[\w-]+\.[\w-]+$`),
		regexp.MustCompile(`^(kept_|kmcp_|kref_|kcode_)?[A-Za-z0-9_-]{22,90}$`),
		// The part of an API token that is shown to tell tokens apart.
		regexp.MustCompile(`^kept_[A-Za-z0-9_-]{6}$`),
		regexp.MustCompile(`^[a-z0-9]{4,5}(-[a-z0-9]{4,5}){1,5}$`),
		regexp.MustCompile(`^[A-Z2-7]{32,}$`),
		// Where an upload continues; its id is random.
		regexp.MustCompile(`^/import/[A-Za-z0-9_-]{32}$`),
		regexp.MustCompile(`^/import/[A-Za-z0-9_-]{32}/mapping$`),
	}
	// Random or clock values inside a longer text: a token, and what a payment file is told apart by.
	embedded = regexp.MustCompile(`[A-Za-z0-9_-]{43}|KEPT-[0-9a-f]{24}|E-[0-9a-f]{32}|<CreDtTm>[0-9T:-]{19}<`)
	// The random secret inside an authenticator enrolment address.
	enrolment = regexp.MustCompile(`^(otpauth://totp/.*[?&]secret=)[A-Z2-7]{32}`)
)

// naming replaces ids made during the run by names, in an order that is the
// same on both sides.
type naming struct {
	now   int64
	known map[string]bool
	names map[string]string
}

func newNaming(c recorded, before []table) *naming {
	recordedNow = c.Now
	n := &naming{now: int64(c.Now), known: map[string]bool{}, names: map[string]string{}}
	note := func(s string) {
		for _, id := range uuid.FindAllString(s, -1) {
			n.known[id] = true
		}
	}
	for _, t := range before {
		for _, r := range t.Rows {
			for _, v := range r {
				if s, ok := v.(string); ok {
					note(s)
					n.known[s] = true
				}
			}
		}
	}
	for _, a := range c.Args {
		note(string(a))
	}
	return n
}

func (n *naming) mask(s string) string {
	return uuid.ReplaceAllStringFunc(s, func(id string) string {
		if n.known[id] {
			return id
		}
		return "<new>"
	})
}

func (n *naming) name(s string) string {
	return uuid.ReplaceAllStringFunc(s, func(id string) string {
		if n.known[id] {
			return id
		}
		if n.names[id] == "" {
			n.names[id] = fmt.Sprintf("<new %d>", len(n.names)+1)
		}
		return n.names[id]
	})
}

// moment is an instant in epoch milliseconds.
type moment int64
type set []any

// expected turns recorded JSON into comparable values.
func (n *naming) expected(v any) any {
	switch x := v.(type) {
	case json.Number:
		f, _ := x.Float64()
		return f
	case string:
		return n.name(x)
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = n.expected(x[i])
		}
		return out
	case map[string]any:
		if u, ok := x["$undefined"]; ok && u != nil {
			return nil
		}
		if d, ok := x["$date"].(float64); ok {
			return moment(d)
		}
		if b, ok := x["$bytes"].(string); ok && len(x) == 1 {
			return "bytes:" + b
		}
		if s, ok := x["$set"].([]any); ok {
			return set(n.expected(s).([]any))
		}
		if x["$number"] != nil {
			return nil
		}
		if s, ok := x["$bigint"].(string); ok {
			f, _ := strconv.ParseFloat(s, 64)
			return f
		}
		for _, k := range []string{"$url", "$query", "$regexp"} {
			if s, ok := x[k].(string); ok {
				return n.name(s)
			}
		}
		if e, ok := x["$error"]; ok {
			return map[string]any{"$error": e, "message": n.expected(x["message"]), "code": n.expected(x["code"])}
		}
		out := map[string]any{}
		if m, ok := x["$map"].([]any); ok {
			for _, e := range m {
				p := e.([]any)
				out[n.name(fmt.Sprint(p[0]))] = n.expected(p[1])
			}
			return out
		}
		for k, e := range x {
			if m, ok := e.(map[string]any); ok && m["$undefined"] != nil {
				continue
			}
			out[n.name(k)] = n.expected(e)
		}
		return out
	}
	return v
}

// actual does the same for a Go value.
func (n *naming) actual(v any) any { return n.tree(jsonx.Tree(v)) }

func (n *naming) tree(v any) any {
	switch x := v.(type) {
	case clock.Instant:
		return moment(x)
	case []byte:
		return "bytes:" + base64.StdEncoding.EncodeToString(x)
	case string:
		return n.name(x)
	case []any:
		for i := range x {
			x[i] = n.tree(x[i])
		}
	case map[string]any:
		out := make(map[string]any, len(x))
		for _, k := range jsonx.SortedKeys(x) {
			out[n.name(k)] = n.tree(x[k])
		}
		return out
	}
	return v
}

func show(v any) string {
	var s string
	switch x := v.(type) {
	case moment:
		s = "instant " + clock.Instant(x).ISO()
	case nil:
		s = "null"
	default:
		b, err := json.Marshal(v)
		s = string(b)
		if err != nil {
			s = fmt.Sprint(v)
		}
	}
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

// recordedNow is the clock of the case being compared (set by newNaming).
var recordedNow float64

// close2 also takes a time the database filled in: the recorded one is from the
// run that was recorded, ours from the real clock of this one.
func close2(a, b float64) bool {
	real := float64(time.Now().UnixMilli())
	// A seq is the clock in microseconds.
	if a > 1e15 && math.Abs(a-b) <= timeTolerance*1000 {
		return true
	}
	// OAuth counts in seconds.
	if math.Abs(a-recordedNow/1000) < 60 && math.Abs(a-b) <= 1+timeTolerance/1000 {
		return true
	}
	return a > 1e12 && (math.Abs(a-b) <= timeTolerance || math.Abs(a-recordedNow) < 60_000 && math.Abs(b-real) < 60_000)
}

func isoMoment(s string) (int64, bool) {
	if len(s) < 20 || s[4] != '-' {
		return 0, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	return t.UnixMilli(), err == nil
}

// same compares two scalars.
func same(want, got any) bool {
	switch w := want.(type) {
	case float64:
		if g, ok := got.(float64); ok {
			// Results of floating-point formulas may differ in the last digits.
			return w == g || close2(w, g) || math.Abs(w-g) <= 1e-12*math.Max(math.Abs(w), math.Abs(g))
		}
		if g, ok := got.(moment); ok {
			return close2(w, float64(g))
		}
	case moment:
		switch g := got.(type) {
		case moment:
			return w == g || close2(float64(w), float64(g))
		case float64:
			return close2(float64(w), g)
		}
	case string:
		g, ok := got.(string)
		if !ok {
			return false
		}
		if w == g {
			return true
		}
		if a, ok := isoMoment(w); ok {
			b, ok := isoMoment(g)
			return ok && close2(float64(a), float64(b))
		}
		for _, r := range random {
			if r.MatchString(w) && r.MatchString(g) {
				return true
			}
		}
		if enrolment.MatchString(w) && enrolment.MatchString(g) {
			return enrolment.ReplaceAllString(w, "$1") == enrolment.ReplaceAllString(g, "$1")
		}
		return embedded.MatchString(w) && embedded.ReplaceAllString(w, "<random>") == embedded.ReplaceAllString(g, "<random>")
	default:
		return want == got
	}
	return false
}

// differ lists the differences. Strict tells null from missing.
func differ(path string, want, got any, strict bool, out *[]string) {
	if len(*out) > 12 || changedField(path) {
		return
	}
	add := func(format string, a ...any) { *out = append(*out, path+": "+fmt.Sprintf(format, a...)) }
	switch w := want.(type) {
	case set:
		g, ok := got.([]any)
		if m, isMap := got.(map[string]any); isMap {
			// map[string]bool is Go's set.
			for k := range m {
				g = append(g, k)
			}
			ok = true
		}
		if !ok {
			add("want a set %s, got %s", show([]any(w)), show(got))
			return
		}
		a, b := make([]string, len(w)), make([]string, len(g))
		for i := range w {
			a[i] = show(w[i])
		}
		for i := range g {
			b[i] = show(g[i])
		}
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			add("want the set %v, got %v", a, b)
		}
	case []any:
		g, ok := got.([]any)
		if !ok {
			add("want %s, got %s", show(want), show(got))
			return
		}
		if len(w) != len(g) {
			add("want %d items, got %d: want %s, got %s", len(w), len(g), show(want), show(got))
			return
		}
		for i := range w {
			differ(fmt.Sprintf("%s[%d]", path, i), w[i], g[i], strict, out)
		}
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			add("want %s, got %s", show(want), show(got))
			return
		}
		for _, k := range jsonx.SortedKeys(w) {
			v, has := g[k]
			if !has && (strict || w[k] != nil) && !changedField(path+"."+k) {
				*out = append(*out, fmt.Sprintf("%s.%s: missing, want %s", path, k, show(w[k])))
				continue
			}
			differ(path+"."+k, w[k], v, strict, out)
		}
		for _, k := range jsonx.SortedKeys(g) {
			if _, has := w[k]; !has && (strict || g[k] != nil) && !changedField(path+"."+k) {
				*out = append(*out, fmt.Sprintf("%s.%s: not expected, got %s", path, k, show(g[k])))
			}
		}
	default:
		if !same(want, got) && !bothPDF(want, got) {
			add("want %s, got %s", show(want), show(got))
		}
	}
}

// bothPDF: two PDF files are only compared by being PDF files, as answers are.
func bothPDF(want, got any) bool {
	const magic = "bytes:JVBERi" // "%PDF-" in base64
	w, _ := want.(string)
	g, _ := got.(string)
	return strings.HasPrefix(w, magic) && strings.HasPrefix(g, magic)
}

func compareOutcome(want, got *naming, o map[string]any, r result) []string {
	var out []string
	if r.err != nil && strings.HasPrefix(r.err.Error(), "harness:") {
		return []string{r.err.Error()}
	}
	var fail *web.Failure
	var redirect *web.RedirectTo
	var httpErr *web.HTTPError
	kind := "value"
	switch {
	case errors.As(r.err, &fail):
		kind = "fail"
	case errors.As(r.err, &redirect):
		kind = "redirect"
	case errors.As(r.err, &httpErr):
		kind = "httpError"
	case r.err != nil:
		kind = "throws"
	}
	got1 := func() string {
		switch kind {
		case "fail":
			return fmt.Sprintf("fail(%d) %s", fail.Status, show(got.actual(fail.Data)))
		case "redirect":
			return fmt.Sprintf("redirect(%d) %s", redirect.Status, redirect.Location)
		case "httpError":
			return fmt.Sprintf("error(%d) %s", httpErr.Status, httpErr.Message)
		case "throws":
			return "error " + describeErr(r.err)
		}
		return show(got.actual(r.value))
	}
	mismatch := func() []string {
		c := map[string]any{}
		for k, v := range o {
			if k != "cookies" {
				c[k] = v
			}
		}
		return append(out, "outcome: want "+show(c)+", got "+got1())
	}
	num := func(k string) int { f, _ := o[k].(float64); return int(f) }
	switch {
	case o["$response"] != nil:
		res, ok := r.value.(*web.Response)
		if !ok || res == nil {
			return mismatch()
		}
		out = append(out, compareResponse(want, got, o, res)...)
	case has(o, "value"):
		if kind != "value" {
			return mismatch()
		}
		differ("result", want.expected(o["value"]), got.actual(r.value), r.any, &out)
	case has(o, "fail"):
		if kind != "fail" || fail.Status != num("fail") {
			return mismatch()
		}
		differ("fail", want.expected(o["data"]), got.actual(fail.Data), true, &out)
	case has(o, "redirect"):
		to, _ := o["to"].(string)
		if kind != "redirect" || redirect.Status != num("redirect") || !same(want.name(to), got.name(redirect.Location)) {
			return mismatch()
		}
	case has(o, "httpError"):
		m, _ := o["message"].(string)
		if kind != "httpError" || httpErr.Status != num("httpError") || httpErr.Message != m {
			return mismatch()
		}
	case has(o, "throws"):
		e, _ := o["throws"].(map[string]any)
		if kind != "throws" {
			return mismatch()
		}
		code, _ := e["code"].(string)
		message, _ := e["message"].(string)
		name, _ := e["$error"].(string)
		mine := errs.As(r.err)
		expected := strings.HasSuffix(name, "Error") && slices.Contains([]string{"LedgerError", "AuthError", "RevertError", "RateLimitedError"}, name)
		if expected && (mine == nil || code != "" && mine.Code != code || got.name(mine.Message) != want.name(message)) {
			return mismatch()
		}
	}
	if c, ok := o["cookies"].(map[string]any); ok && r.event != nil {
		out = append(out, compareCookies(c, r.event)...)
	}
	return out
}

func has(m map[string]any, k string) bool { _, ok := m[k]; return ok }

func compareCookies(c map[string]any, e *web.Event) []string {
	var out []string
	changed, deleted := e.Cookies.Changed()
	wantSet := map[string]string{}
	list, _ := c["set"].([]any)
	for _, x := range list {
		m := x.(map[string]any)
		name, _ := m["name"].(string)
		value, _ := m["value"].(string)
		if old, ok := e.Cookies.Sent(name); !ok || old != value {
			wantSet[name] = value
		}
	}
	for k, v := range wantSet {
		if g, ok := changed[k]; !ok || !same(v, g) {
			out = append(out, fmt.Sprintf("cookie %s: want %q set, got %q", k, v, g))
		}
	}
	for k := range changed {
		if _, ok := wantSet[k]; !ok {
			out = append(out, "cookie "+k+": set, but not expected")
		}
	}
	gone, _ := c["deleted"].([]any)
	for _, x := range gone {
		if !slices.Contains(deleted, x.(string)) {
			out = append(out, fmt.Sprintf("cookie %s: want it deleted", x))
		}
	}
	return out
}

func compareResponse(want, got *naming, o map[string]any, r *web.Response) []string {
	var out []string
	status, _ := o["$response"].(float64)
	if int(status) != r.Status {
		out = append(out, fmt.Sprintf("status: want %d, got %d", int(status), r.Status))
	}
	headers, _ := o["headers"].(map[string]any)
	kind, _ := headers["content-type"].(string)
	var body []byte
	if r.Stream != nil {
		var b strings.Builder
		if err := r.Stream(&b); err != nil {
			out = append(out, "body: "+err.Error())
		}
		body = []byte(b.String())
	} else {
		body = r.Body
	}
	for _, k := range jsonx.SortedKeys(headers) {
		w, _ := headers[k].(string)
		g := r.Header.Get(k)
		switch k {
		case "content-length", "date", "x-sveltekit-page", "link", "etag":
			continue
		case "set-cookie":
			w, _, _ = strings.Cut(w, "=")
			g, _, _ = strings.Cut(g, "=")
		case "content-type":
			w, g = strings.ReplaceAll(strings.ToLower(w), "; ", ";"), strings.ReplaceAll(strings.ToLower(g), "; ", ";")
		case "content-security-policy":
			if strings.Contains(kind, "html") {
				continue
			}
		}
		if !same(want.name(w), got.name(g)) {
			out = append(out, fmt.Sprintf("header %s: want %q, got %q", k, w, g))
		}
	}
	text, isText := o["text"].(string)
	switch {
	case strings.Contains(kind, "html"):
	case isText && strings.Contains(kind, "json"):
		var w, g any
		if json.Unmarshal([]byte(text), &w) != nil {
			break
		}
		if err := json.Unmarshal(body, &g); err != nil {
			return append(out, fmt.Sprintf("body: not JSON: %.200s", body))
		}
		differ("body", want.expected(w), got.tree(g), true, &out)
	case isText:
		if !same(want.name(text), got.name(string(body))) {
			out = append(out, fmt.Sprintf("body: want %.400q, got %.400q", text, body))
		}
	default:
		s, _ := o["$bytes"].(string)
		b, _ := base64.StdEncoding.DecodeString(s)
		if strings.Contains(kind, "pdf") || strings.Contains(kind, "zip") {
			if len(body) < 5 || string(body[:4]) != string(b[:4]) {
				out = append(out, fmt.Sprintf("body: want a file starting %q, got %.20q", b[:4], body))
			}
		} else if string(b) != string(body) {
			out = append(out, fmt.Sprintf("body: %d bytes differ from the expected %d", len(body), len(b)))
		}
	}
	return out
}

var recordedTables = map[string]bool{}

func recordedTable(name string) bool {
	known, asked := recordedTables[name]
	if !asked {
		known = corpus.QueryRow("SELECT 1 FROM data WHERE body GLOB ? LIMIT 1", `{"table":"`+name+`"*`).Scan(new(int)) == nil
		recordedTables[name] = known
	}
	return known
}

func recordedColumn(expected []table, name, column string) bool {
	for _, t := range expected {
		if t.Table == name {
			return slices.Contains(t.Columns, column)
		}
	}
	return true
}

func compareWorlds(want, got *naming, expected, actual []table) []string {
	var out []string
	for _, side := range []struct {
		n      *naming
		tables []table
	}{{want, expected}, {got, actual}} {
		for ti := range side.tables {
			t := &side.tables[ti]
			t.Rows = slices.DeleteFunc(t.Rows, func(r []any) bool { return isNewRow(t.Table, t.Columns, r) })
			keys := make([]string, len(t.Rows))
			order := make([]int, len(t.Rows))
			cols := make([]db.Column, len(t.Columns))
			for j, name := range t.Columns {
				at := slices.IndexFunc(db.Columns(t.Table), func(c db.Column) bool { return c.Name == name })
				if at < 0 {
					return []string{fmt.Sprintf("table %s has no column %s any more", t.Table, name)}
				}
				cols[j] = db.Columns(t.Table)[at]
			}
			for i, r := range t.Rows {
				order[i] = i
				var b strings.Builder
				for j := range t.Columns {
					// A column the recording does not have cannot tell its rows apart.
					if cols[j].Name == "seq" || cols[j].Kind == db.Time || r[j] == nil || !recordedColumn(expected, t.Table, t.Columns[j]) {
						continue
					}
					s := fmt.Sprint(r[j])
					// A value from before the call is the same on both sides and tells rows apart.
					// Their order does not: PostgreSQL may put a new row before an older one.
					if !side.n.known[s] {
						for _, re := range random[:3] {
							// The hash of a file is not made up, and tells rows apart.
							if re.MatchString(s) && t.Columns[j] != "sha256" {
								s = "<random>"
							}
						}
						if t.Columns[j] == "id" && tokenID.MatchString(s) {
							s = "<random>"
						}
					}
					if cols[j].Kind == db.JSONKind {
						// Key order may differ.
						var v any
						if json.Unmarshal([]byte(s), &v) == nil {
							x, _ := json.Marshal(v)
							s = string(x)
						}
					}
					b.WriteString(t.Columns[j] + "=" + side.n.mask(s) + "\x00")
				}
				keys[i] = b.String()
			}
			slices.SortStableFunc(order, func(a, b int) int { return strings.Compare(keys[a], keys[b]) })
			rows := make([][]any, len(t.Rows))
			for i, at := range order {
				rows[i] = t.Rows[at]
			}
			t.Rows = rows
			// Name the rows' own ids first: they are what other rows point at.
			if at := slices.Index(t.Columns, "id"); at >= 0 {
				for _, r := range rows {
					if s, ok := r[at].(string); ok {
						side.n.name(s)
					}
				}
			}
		}
	}
	byName := func(ts []table) map[string]table {
		m := map[string]table{}
		for _, t := range ts {
			m[t.Table] = t
		}
		return m
	}
	w, g := byName(expected), byName(actual)
	for _, name := range jsonx.SortedKeys(db.Tables()) {
		a, b := w[name], g[name]
		if len(a.Rows) != len(b.Rows) {
			if len(a.Rows) == 0 && !recordedTable(name) {
				continue
			}
			out = append(out, fmt.Sprintf("table %s: want %d rows, got %d\n    want %s\n    got  %s", name, len(a.Rows), len(b.Rows), sample(want, a), sample(got, b)))
			continue
		}
		cols := db.Columns(name)
		for i := range a.Rows {
			for j, c := range cols {
				at := slices.Index(a.Columns, c.Name)
				if at < 0 {
					continue
				}
				x, y := a.Rows[i][at], b.Rows[i][j]
				if ok, wv, gv := sameCell(want, got, name, c, x, y); !ok {
					id := ""
					if at := slices.Index(b.Columns, "id"); at >= 0 {
						id = got.name(fmt.Sprint(b.Rows[i][at]))
					}
					if len(out) < 12 {
						out = append(out, fmt.Sprintf("table %s row %s .%s: want %s, got %s", name, id, c.Name, wv, gv))
					}
				}
			}
		}
	}
	return out
}

func sample(n *naming, t table) string {
	var parts []string
	for _, r := range t.Rows {
		var b strings.Builder
		for j, c := range t.Columns {
			if r[j] == nil || c == "created_at" || c == "updated_at" || c == "user_id" || c == "seq" {
				continue
			}
			fmt.Fprintf(&b, "%s=%v ", c, n.name(fmt.Sprint(r[j])))
		}
		parts = append(parts, "{"+strings.TrimSpace(b.String())+"}")
	}
	s := strings.Join(parts, " ")
	if len(s) > 1200 {
		s = s[:1200] + "…"
	}
	return s
}

func sameCell(want, got *naming, table string, c db.Column, x, y any) (bool, string, string) {
	a, b := cell(x), cell(y)
	if c.Kind == db.Time || c.Name == "seq" {
		f, ok1 := a.(float64)
		g, ok2 := b.(float64)
		if ok1 && ok2 {
			now, real := float64(want.now), float64(time.Now().UnixMilli())
			if c.Name == "seq" {
				// It never goes back: after a test that moves the clock back it continues from a later time.
				if f == g || f/1000 > now-60_000 && math.Abs(g/1000-now) < 60_000 {
					return true, "", ""
				}
				return false, show(a), show(b)
			}
			// The database fills created_at with the real time, not the frozen one.
			byDatabase := (c.Name == "created_at" || c.Name == "updated_at") && math.Abs(g-real) < 60_000 && math.Abs(f-recordedOn) < 86_400_000
			if close2(f, g) || f == g || math.Abs(f-now) < 60_000 && math.Abs(g-real) < 60_000 || byDatabase {
				return true, "", ""
			}
			return false, clock.Instant(int64(f)).ISO(), clock.Instant(int64(g)).ISO()
		}
	}
	if c.Kind == db.JSONKind {
		var wv, gv any
		s1, ok1 := a.(string)
		s2, ok2 := b.(string)
		if ok1 && ok2 && json.Unmarshal([]byte(s1), &wv) == nil && json.Unmarshal([]byte(s2), &gv) == nil {
			var d []string
			path := table + "." + c.Name
			differ(path, want.expected(wv), got.tree(gv), true, &d)
			if len(d) == 0 {
				// The change log is shown in the order of its fields.
				known := func(name string) bool { return changedField(path + "." + name) }
				if x, y := slices.DeleteFunc(fieldNames(s1), known), slices.DeleteFunc(fieldNames(s2), known); (c.Name == "before" || c.Name == "after") && !slices.Equal(x, y) {
					return false, "fields " + strings.Join(x, " "), "fields " + strings.Join(y, " ")
				}
				return true, "", ""
			}
			return false, show(wv) + " (" + strings.Join(d, "; ") + ")", show(gv)
		}
	}
	if s, ok := a.(string); ok {
		a = want.name(s)
	}
	if s, ok := b.(string); ok {
		b = got.name(s)
	}
	return same(a, b), show(a), show(b)
}

// fieldNames are the members of a JSON object as written, without lists keyed by id.
func fieldNames(text string) []string {
	d := json.NewDecoder(strings.NewReader(text))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var out []string
	for d.More() {
		k, err := d.Token()
		var skip json.RawMessage
		if err != nil || d.Decode(&skip) != nil {
			return nil
		}
		out = append(out, k.(string))
	}
	return out
}

func cell(v any) any {
	switch x := v.(type) {
	case json.Number:
		f, _ := x.Float64()
		return f
	case int64:
		return float64(x)
	case []byte:
		return "bytes:" + base64.StdEncoding.EncodeToString(x)
	case map[string]any:
		s, _ := x["$bytes"].(string)
		return "bytes:" + s
	}
	return v
}

func compareBlobs(ctx context.Context, want, got *naming, expected map[string]string, store storage.Store) []string {
	var out []string
	list, _ := store.List(ctx, "")
	mine := map[string]string{}
	for _, i := range list {
		mine[got.name(i.Key)] = i.Key
	}
	seen := map[string]bool{}
	for _, k := range jsonx.SortedKeys(expected) {
		seen[want.name(k)] = true
	}
	for _, k := range jsonx.SortedKeys(expected) {
		name := want.name(k)
		key, ok := mine[name]
		if !ok {
			if other := randomTwin(ctx, name, expected[k], mine, seen, store); other != "" {
				seen[other] = true
				continue
			}
			out = append(out, "file "+name+": missing")
			continue
		}
		b, _ := store.Get(ctx, key)
		w, err := blob(expected[k])
		if err != nil {
			out = append(out, "harness: "+err.Error())
		} else if string(w) != string(b) {
			var x, y any
			if json.Unmarshal(w, &x) == nil && json.Unmarshal(b, &y) == nil {
				differ("file "+name, want.expected(x), got.tree(y), true, &out)
			} else {
				out = append(out, "file "+name+": the content differs")
			}
		}
	}
	for name := range mine {
		if !seen[name] {
			out = append(out, "file "+name+": not expected")
		}
	}
	return out
}

var (
	tokenKey = regexp.MustCompile(`^(.*/)[A-Za-z0-9_-]{32}$`)
	tokenID  = regexp.MustCompile(`^[A-Za-z0-9_-]{32}$`)
)

// randomTwin is an unexpected blob that stands for a missing one: both end in a
// random token, in the same folder, with the same content.
func randomTwin(ctx context.Context, name, id string, mine map[string]string, seen map[string]bool, store storage.Store) string {
	m := tokenKey.FindStringSubmatch(name)
	want, err := blob(id)
	if m == nil || err != nil {
		return ""
	}
	for _, other := range jsonx.SortedKeys(mine) {
		if o := tokenKey.FindStringSubmatch(other); o != nil && o[1] == m[1] && !seen[other] {
			if b, _ := store.Get(ctx, mine[other]); string(b) == string(want) {
				return other
			}
		}
	}
	return ""
}

type recordedEvent struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Params  map[string]string `json:"params"`
	Headers map[string]string `json:"headers"`
	Form    [][2]any          `json:"form"`
	Body    []byte            `json:"body"`
	Cookies map[string]string `json:"cookies"`
	IP      string            `json:"ip"`
	User    *auth.SessionUser `json:"user"`
	Session *auth.SessionInfo `json:"session"`
	Grant   *auth.Grant       `json:"grant"`
}

func eventOf(raw json.RawMessage, ctx context.Context) (*web.Event, error) {
	var r recordedEvent
	if err := decode(raw, &r); err != nil {
		return nil, fmt.Errorf("harness: event: %w", err)
	}
	u, err := url.Parse(r.URL)
	if err != nil {
		return nil, err
	}
	if u.Path == "" {
		u.Path = "/"
	}
	e := &web.Event{Ctx: ctx, URL: u, Origin: u.Scheme + "://" + u.Host, Params: r.Params, Method: r.Method, Header: map[string][]string{},
		Body: r.Body, Cookies: web.NewCookies(r.Cookies), User: r.User, Session: r.Session, Grant: r.Grant, Address: r.IP, ResponseHeader: map[string][]string{}}
	for k, v := range r.Headers {
		e.Header.Set(k, v)
	}
	if r.Form != nil {
		f := &form.Form{}
		for _, p := range r.Form {
			name := p[0].(string)
			switch v := p[1].(type) {
			case string:
				f.Add(name, v)
			case map[string]any:
				b, _ := base64.StdEncoding.DecodeString(fmt.Sprint(v["$bytes"]))
				f.Entries = append(f.Entries, form.Entry{Name: name, File: &form.File{Name: fmt.Sprint(v["name"]), Type: fmt.Sprint(v["type"]), Data: b}})
			}
		}
		e.SetForm(f)
	}
	return e, nil
}
