package web

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

var (
	sessionToken = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	bearer       = regexp.MustCompile(`(?i)^Bearer[ \t]+(\S+)$`)
	jsonType     = regexp.MustCompile(`(?i)^application/json\s*(;|$)`)
)

// AppAuthFailureLimiter counts bearers that cannot be a session token, per address.
var AppAuthFailureLimiter = auth.NewLimiter(auth.WindowMs, 20, 20, auth.Unlimited)

// BearerToken is the token of an `Authorization: Bearer` header, or "".
func BearerToken(e *Event) string {
	m := bearer.FindStringSubmatch(js.Trim(e.Header.Get("Authorization")))
	if m == nil {
		return ""
	}
	return m[1]
}

// NoStore keeps an answer out of caches.
func NoStore(r *Response) *Response { return r.Set("Cache-Control", "no-store") }

// Unauthorized is a 401 with its challenge ("" for the default one).
func Unauthorized(message, challenge string) *Response {
	if challenge == "" {
		challenge = `Bearer realm="kept"`
	}
	return Message(401, message).Set("WWW-Authenticate", challenge)
}

func TooManyRequests(retryAfterMs int64, message string) *Response {
	return Message(429, message).Set("Retry-After", js.Num(float64(max(1, (retryAfterMs+999)/1000))))
}

// AsJSONError makes sure an error answer of a token surface is JSON.
func AsJSONError(r *Response) *Response {
	if r.Status < 400 || strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		return r
	}
	text := "Request failed"
	switch {
	case r.Status >= 500:
		text = "An unexpected error occurred."
	case r.Status == 404:
		text = "Not found"
	case r.Status == 405:
		text = "Method not allowed"
	}
	out := Message(r.Status, text)
	if allow := r.Header.Get("Allow"); allow != "" {
		out.Set("Allow", allow)
	}
	return out
}

// appAPI is the API of the mobile apps: the session token travels as a bearer
// token, cookies are never read, and an API token is not a session.
func (s *Server) appAPI(e *Event) *Response {
	e.Cookies = NewCookies(nil)
	if auth.IsPublicAppAPIPath(e.URL.EscapedPath()) {
		return NoStore(AsJSONError(s.dispatch(e)))
	}
	token := BearerToken(e)
	if token == "" {
		return NoStore(Unauthorized("Sign in to continue.", ""))
	}
	if !sessionToken.MatchString(token) {
		key := auth.ClientKey(e.Address)
		if a := AppAuthFailureLimiter.Acquire(key, key); !a.Allowed {
			return NoStore(TooManyRequests(a.RetryAfterMs, "Too many rejected sessions, try again later."))
		}
		return NoStore(Unauthorized("The session token is not valid.", ""))
	}
	v, err := auth.ValidateSession(e.Ctx, token)
	if err != nil {
		return NoStore(s.unexpected(e, err))
	}
	if v == nil {
		return NoStore(Unauthorized("The session has ended. Sign in again.", ""))
	}
	e.User, e.Session = &v.User, &v.Session
	e.Ctx = audit.As(e.Ctx, audit.Actor{Kind: audit.App, UserID: v.User.ID})
	return NoStore(AsJSONError(s.dispatch(e)))
}

func init() {
	RegisterEndpoint(Endpoint{Route: "api/app/v1/pages/[...path]", Methods: map[string]Handler{"GET": appLoad, "POST": appAction}})
	RegisterEndpoint(Endpoint{Route: "api/app/v1/endpoints/[...path]", Methods: map[string]Handler{
		"GET":  func(e *Event) (*Response, error) { return appEndpoint(e, "GET") },
		"POST": func(e *Event) (*Response, error) { return appEndpoint(e, "POST") },
	}})
}

const actionParam = "_action"

// asPage makes the event of the web page an app request stands for.
func asPage(e *Event, route string, params map[string]string) *Event {
	u := *e.URL
	u.Path, u.RawPath = address(route, params), ""
	kept := []string{}
	for _, part := range strings.Split(u.RawQuery, "&") {
		if k, _, _ := strings.Cut(part, "="); part != "" && k != actionParam {
			kept = append(kept, part)
		}
	}
	u.RawQuery = strings.Join(kept, "&")
	p := *e
	p.URL, p.Route, p.Params, p.Cookies, p.form = &u, route, params, NewCookies(nil), nil
	p.ResponseHeader = map[string][]string{}
	return &p
}

func appLoad(e *Event) (*Response, error) {
	if _, err := e.RequireUser(); err != nil {
		return nil, err
	}
	page, params := match(appPages, e.Params["path"])
	if page == nil {
		return nil, NewError(404, "Not found")
	}
	if page.item.Load == nil {
		return JSON(200, M{"data": M{}}), nil
	}
	data, err := page.item.Load(asPage(e, page.id, params))
	var r *RedirectTo
	if errors.As(err, &r) {
		return JSON(200, M{"redirect": r.Location}), nil
	}
	if err != nil {
		return nil, err
	}
	if data == nil {
		data = M{}
	}
	return JSON(200, M{"data": data}), nil
}

const (
	maxActionBody = 40_000_000
	maxFormKeys   = 200
	maxListItems  = 1000
)

// readAppForm reads a form sent as JSON: a string or list of strings per
// field, a file as {"$file": {name, type, base64}}, null for "not sent".
func readAppForm(e *Event) (*form.Form, *Response) {
	f := &form.Form{}
	if e.Header.Get("Content-Length") == "0" || len(e.Body) == 0 && e.Header.Get("Content-Type") == "" {
		return f, nil
	}
	if !jsonType.MatchString(e.Header.Get("Content-Type")) {
		return nil, Message(415, "Content-Type must be application/json.")
	}
	if len(e.Body) > maxActionBody {
		return nil, Message(413, "Request body too large.")
	}
	if js.Trim(string(e.Body)) == "" {
		return f, nil
	}
	var raw any
	if err := json.Unmarshal(e.Body, &raw); err != nil {
		return nil, Message(400, "Body is not valid JSON.")
	}
	shape := Message(400, "The body must be an object of strings, string lists and files.")
	fields, ok := raw.(map[string]any)
	if !ok {
		return nil, shape
	}
	tooMany := len(fields) > maxFormKeys
	// The order of the fields does not matter to any page; keep it stable.
	for _, k := range jsonx.SortedKeys(fields) {
		if js.Len(k) > 100 {
			return nil, shape
		}
		switch v := fields[k].(type) {
		case nil:
		case string:
			f.Add(k, v)
		case []any:
			tooMany = tooMany || len(v) > maxListItems
			for _, x := range v {
				s, ok := x.(string)
				if !ok {
					return nil, shape
				}
				f.Add(k, s)
			}
		case map[string]any:
			m, _ := v["$file"].(map[string]any)
			name, _ := m["name"].(string)
			kind, hasKind := m["type"].(string)
			data, isText := m["base64"].(string)
			if _, sent := m["type"]; sent && !hasKind {
				return nil, shape
			}
			if !hasKind {
				kind = "application/octet-stream"
			}
			b, err := decodeBase64(data)
			if !isText || err != nil || name == "" || js.Len(name) > 255 || js.Len(kind) > 100 {
				return nil, shape
			}
			f.Entries = append(f.Entries, form.Entry{Name: k, File: &form.File{Name: name, Type: kind, Data: b}})
		default:
			return nil, shape
		}
	}
	if tooMany {
		return nil, Message(400, "The form has too many fields or values.")
	}
	return f, nil
}

// firstError is the text an app shows for a refused form.
func firstError(data any) string {
	tree, _ := jsonx.Ordered(data).(jsonx.Object)
	errs, _ := tree.Get("errors").(jsonx.Object)
	first := func(v any) string {
		if l, ok := v.([]any); ok && len(l) > 0 {
			s, _ := l[0].(string)
			return s
		}
		return ""
	}
	if s := first(errs.Get("form")); s != "" {
		return s
	}
	for _, m := range errs {
		if s := first(m.Value); s != "" {
			return s
		}
	}
	return "The request could not be completed."
}

func appAction(e *Event) (*Response, error) {
	if _, err := e.RequireUser(); err != nil {
		return nil, err
	}
	page, params := match(appPages, e.Params["path"])
	if page == nil {
		return nil, NewError(404, "Not found")
	}
	name := "default"
	if q := e.URL.Query(); q.Has(actionParam) {
		name = q.Get(actionParam)
	}
	run := page.item.Actions[name]
	if run == nil {
		return Message(404, "Unknown action."), nil
	}
	f, refused := readAppForm(e)
	if refused != nil {
		return refused, nil
	}
	p := asPage(e, page.id, params)
	p.form = f
	data, err := run(p)
	var fail *Failure
	var r *RedirectTo
	switch {
	case errors.As(err, &fail):
		return JSON(fail.Status, jsonx.Object{{Key: "ok", Value: false}, {Key: "message", Value: firstError(fail.Data)}, {Key: "data", Value: fail.Data}}), nil
	case errors.As(err, &r):
		return JSON(200, jsonx.Object{{Key: "ok", Value: true}, {Key: "data", Value: M{}}, {Key: "redirect", Value: r.Location}}), nil
	case err != nil:
		return nil, err
	}
	if data == nil {
		data = M{}
	}
	return JSON(200, jsonx.Object{{Key: "ok", Value: true}, {Key: "data", Value: data}}), nil
}

// appEndpoint passes an endpoint through: documents, reports, logos and the JSON previews.
func appEndpoint(e *Event, method string) (*Response, error) {
	if _, err := e.RequireUser(); err != nil {
		return nil, err
	}
	r, params := match(appEndpoints, e.Params["path"])
	if r == nil {
		return nil, NewError(404, "Not found")
	}
	h := r.item.Methods[method]
	if h == nil {
		return Message(405, "Method not allowed"), nil
	}
	p := asPage(e, r.id, params)
	p.Header = e.Header.Clone()
	p.Header.Del("Authorization")
	p.Header.Del("Cookie")
	// The handlers accept JSON from their own origin only; a bearer request has none to forge.
	p.Header.Set("Origin", e.Origin)
	if r.item.AppForm && method == "POST" {
		f, refused := readAppForm(e)
		if refused != nil {
			return refused, nil
		}
		p.form = f
		p.Header.Del("Content-Length")
		p.Header.Set("Content-Type", "multipart/form-data")
	}
	return h(p)
}

// ReadAppBody reads a small JSON body of the app API; the response is the
// refusal to send instead. A bearer request needs no Origin check.
func ReadAppBody(e *Event) (map[string]any, *Response) {
	if !jsonType.MatchString(e.Header.Get("Content-Type")) {
		return nil, Message(415, "Content-Type must be application/json.")
	}
	declared, _ := strconv.ParseInt(e.Header.Get("Content-Length"), 10, 64)
	if declared > 10_000 || len(e.Body) > 40_000 || js.Len(string(e.Body)) > 10_000 {
		return nil, Message(413, "Request body too large.")
	}
	var v any
	if err := json.Unmarshal(e.Body, &v); err != nil {
		return nil, Message(400, "Body is not valid JSON.")
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, Message(400, form.Expected("object", v, true))
	}
	return m, nil
}

// ReadJSON reads a JSON POST of the web app, at most limit characters: content
// type and origin are checked here because the form-post check does not cover JSON.
func ReadJSON(e *Event, limit int) (any, error) {
	if e.Header.Get("Origin") != e.Origin {
		return nil, NewError(403, "Cross-origin request rejected")
	}
	if !jsonType.MatchString(e.Header.Get("Content-Type")) {
		return nil, NewError(415, "Content-Type must be application/json")
	}
	if js.Len(string(e.Body)) > limit {
		return nil, NewError(413, "Request body too large")
	}
	var v any
	if err := json.Unmarshal(e.Body, &v); err != nil {
		return nil, NewError(400, "Body is not valid JSON")
	}
	return v, nil
}

// ReadJSONBody is ReadJSON for an object of up to 50 000 characters.
func ReadJSONBody(e *Event) (map[string]any, error) {
	v, err := ReadJSON(e, 50_000)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, NewError(400, "Invalid request")
	}
	return m, nil
}
