package externalapi

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/web"
)

const (
	DefaultLimit = 50
	MaxLimit     = 200
	maxBodyChars = 10_000
)

// APIError is an expected failure with the status and message the client gets (`{ "message": … }`).
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return e.Message }

func apiError(status int, message string) error { return &APIError{status, message} }

func notFound(what string) error { return apiError(404, what+" not found.") }

// Request is what a handler of the external API gets.
type Request struct {
	*web.Event
	// Token is the credential as stored; Grant (on the event) is what it may do.
	Token auth.CredentialAuth
	// UserID owns the token: every query is scoped to it.
	UserID string
}

// endpoint wraps a handler: the gate has authenticated the request, this
// re-checks that a token is present (a handler never trusts a signed-in user),
// enforces the scope and answers every failure as `{ "message": … }`.
//
// redaction names the operation in the rules: a token that must not see some
// groups of fields gets them left out of the answer.
func endpoint(scope string, fn func(r *Request) (any, error), redaction string) web.Handler {
	return func(e *web.Event) (*web.Response, error) {
		token, ok := e.Ctx.Value(tokenKey{}).(auth.CredentialAuth)
		if !ok || e.Grant == nil {
			return web.Message(401, "A bearer token is required."), nil
		}
		if scope != "" && !e.Grant.HasScope(scope) {
			return web.Message(403, "This token lacks the "+scope+" permission."), nil
		}
		res, err := func() (*web.Response, error) {
			if err := RequireRule(apiRedactions, redaction, e.Grant.HiddenFields); err != nil {
				return nil, err
			}
			result, err := fn(&Request{e, token, token.UserID})
			if err != nil {
				return nil, err
			}
			if r, ok := result.(*web.Response); ok {
				return r, nil
			}
			result, err = Redact(apiRedactions, redaction, result, e.Grant.HiddenFields)
			if err != nil {
				return nil, err
			}
			return web.JSON(200, result), nil
		}()
		if err == nil {
			return res, nil
		}
		if status, message, ok := Refusal(err); ok {
			return web.Message(status, message), nil
		}
		return nil, err
	}
}

// Refusal is the status and text of an expected failure of an operation.
func Refusal(err error) (status int, message string, ok bool) {
	var api *APIError
	var h *web.HTTPError
	switch {
	case errors.As(err, &api):
		return api.Status, api.Message, true
	case errors.As(err, &h) && h.Status < 500:
		return h.Status, h.Message, true
	}
	if errs.IsForeignKeyViolation(err) {
		err = errs.ChangedMeanwhile()
	}
	e := errs.As(err)
	if e == nil {
		return 0, "", false
	}
	switch e.Name {
	case HiddenFieldName:
		return 403, e.Message, true
	case "AuthError", "RateLimitedError", "ChannelError", "UnsafeSvgError":
		return 0, "", false
	}
	switch e.Code {
	case errs.NotFoundCode:
		return 404, e.Message, true
	case errs.Conflict:
		return 409, e.Message, true
	}
	return 400, e.Message, true
}

// invalid is the first problem of a parsed query or body.
func invalid(p *form.Parser) error {
	if p.OK() {
		return nil
	}
	issue := p.Issues()[0]
	if issue.Path != "" {
		return apiError(400, "Invalid "+issue.Path+": "+issue.Message)
	}
	return apiError(400, "Invalid request: "+issue.Message)
}

// queryParser reads a query string: the first value of a repeated key counts,
// unknown keys are ignored.
func queryParser(u *url.URL) *form.Parser {
	first := map[string]any{}
	for name, values := range u.Query() {
		first[name] = values[0]
	}
	return form.ParseJSON(first)
}

var jsonType = regexp.MustCompile(`(?i)^application/json\s*(;|$)`)

// readBody is a JSON POST body. Bearer requests need no Origin check: no cookie
// authenticates them.
func readBody(e *web.Event) (any, error) {
	if !jsonType.MatchString(e.Header.Get("Content-Type")) {
		return nil, apiError(415, "Content-Type must be application/json.")
	}
	if declared, err := strconv.ParseFloat(e.Header.Get("Content-Length"), 64); err == nil && declared > maxBodyChars*4 {
		return nil, apiError(413, "Request body too large.")
	}
	text := strings.TrimPrefix(string(bytes.ToValidUTF8(e.Body, []byte("\uFFFD"))), "\uFEFF")
	if js.Len(text) > maxBodyChars {
		return nil, apiError(413, "Request body too large.")
	}
	var raw any
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, apiError(400, "Body is not valid JSON.")
	}
	return raw, nil
}

var (
	digits4  = regexp.MustCompile(`^\d{1,4}$`)
	datePart = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	// The calendar date is checked apart from the shape.
	timestampShape = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})T(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d+)?(?:Z|[+-](?:[01]\d|2[0-3]):[0-5]\d)$`)
)

// RealDate reports a YYYY-MM-DD that is a day of the calendar.
func RealDate(v string) bool {
	_, err := time.Parse(time.DateOnly, v)
	return datePart.MatchString(v) && err == nil
}

func dateParam(p *form.Parser, name string) *string {
	return p.Maybe(name).Match(datePart, "Use YYYY-MM-DD.").Refine(RealDate, "Not a real date.").Ptr()
}

// wholeParam is digits read as a number from 1 to max.
func wholeParam(p *form.Parser, name string, shape *regexp.Regexp, maximum int) *int {
	f := p.Maybe(name).Match(shape, "Use a whole number.").Then()
	s := f.Ptr()
	if s == nil || !shape.MatchString(*s) {
		return nil
	}
	n, _ := strconv.Atoi(*s)
	switch {
	case n < 1:
		p.Fail(name, "Must be at least 1.")
	case n > maximum:
		p.Fail(name, "Must be at most "+strconv.Itoa(maximum)+".")
	default:
		return &n
	}
	return nil
}

// Paging is `limit`, `cursor` and `updatedSince`, shared by every list.
type Paging struct {
	Limit        *int        `json:"limit"`
	Cursor       *string     `json:"cursor"`
	UpdatedSince *db.Instant `json:"updatedSince"`
}

func parsePaging(p *form.Parser) Paging {
	out := Paging{Limit: wholeParam(p, "limit", digits4, MaxLimit), Cursor: p.Maybe("cursor").Max(512).Ptr()}
	if s := p.Maybe("updatedSince").Ptr(); s != nil {
		m := timestampShape.FindStringSubmatch(*s)
		t, err := time.Parse(time.RFC3339Nano, *s)
		if m == nil || !RealDate(m[1]) || err != nil {
			p.Fail("updatedSince", "Use an ISO 8601 timestamp.")
		} else {
			at := db.Instant(t.UnixMilli())
			out.UpdatedSince = &at
		}
	}
	return out
}

func (q Paging) since(updatedAt db.Instant) bool {
	return q.UpdatedSince == nil || updatedAt >= *q.UpdatedSince
}

// Page is one page of a list.
type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

// Key orders a list: strings, numbers and nil, which sorts last.
type Key = []any

func compareValue(a, b any) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	x, aText := a.(string)
	y, bText := b.(string)
	if aText && bText {
		return cmp.Compare(x, y)
	}
	number := func(v any) float64 {
		if s, ok := v.(string); ok {
			n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
			if err != nil {
				return 0
			}
			return n
		}
		f, _ := v.(float64)
		if i, ok := v.(int64); ok {
			f = float64(i)
		}
		return f
	}
	return cmp.Compare(number(a), number(b))
}

func compareKeys(a, b Key) int {
	for i := range a {
		if c := compareValue(a[i], b[i]); c != 0 {
			return c
		}
	}
	return 0
}

func encodeCursor(key Key) *string {
	s := base64.RawURLEncoding.EncodeToString(jsonx.Marshal(key))
	return &s
}

var notBase64 = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// decodeCursor reads a cursor of so many parts, nil when there is none. A
// cursor is opaque to clients; a forged or foreign one is a 400, never a crash.
func decodeCursor(raw *string, length int) (Key, error) {
	if raw == nil {
		return nil, nil
	}
	clean := notBase64.ReplaceAllString(strings.NewReplacer("+", "-", "/", "_").Replace(*raw), "")
	if len(clean)%4 == 1 {
		clean = clean[:len(clean)-1]
	}
	decoded, err := base64.RawURLEncoding.DecodeString(clean)
	var value []any
	if err != nil || json.Unmarshal(decoded, &value) != nil || len(value) != length || slices.ContainsFunc(value, func(v any) bool {
		switch v.(type) {
		case nil, string, float64:
			return false
		}
		return true
	}) {
		return nil, apiError(400, "Invalid cursor.")
	}
	return value, nil
}

// PageInMemory sorts by key (ascending, nil last; the last part must be unique)
// and returns the page after the cursor. For lists that are small by nature or
// have to be filtered in code. limit is 0 for the default.
func PageInMemory[T any](items []T, key func(T) Key, keyLength, limit int, cursor *string) (Page[T], error) {
	if limit == 0 {
		limit = DefaultLimit
	}
	sorted := slices.Clone(items)
	slices.SortStableFunc(sorted, func(a, b T) int { return compareKeys(key(a), key(b)) })
	after, err := decodeCursor(cursor, keyLength)
	if err != nil {
		return Page[T]{}, err
	}
	if after != nil {
		sorted = slices.DeleteFunc(sorted, func(item T) bool { return compareKeys(key(item), after) <= 0 })
	}
	out := Page[T]{Items: sorted[:min(limit, len(sorted))]}
	if len(sorted) > limit {
		out.NextCursor = encodeCursor(key(out.Items[limit-1]))
	}
	return out, nil
}

func deref(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// optional is a key part that may be missing.
func optional(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}
