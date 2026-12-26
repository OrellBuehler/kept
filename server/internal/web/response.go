package web

import (
	"io"
	"net/http"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// M is an ordered-by-key JSON object for small answers; prefer a struct with
// `json` tags where the shape is fixed.
type M = map[string]any

// Response is what an endpoint answers. Header names are canonicalised by Set.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
	// Stream writes a large body instead of Body.
	Stream func(w io.Writer) error
}

func NewResponse(status int, contentType string, body []byte) *Response {
	r := &Response{Status: status, Header: http.Header{}, Body: body}
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	return r
}

func (r *Response) Set(name, value string) *Response { r.Header.Set(name, value); return r }

// JSON is SvelteKit's json(): the body with its length.
func JSON(status int, v any) *Response {
	b := jsonx.Marshal(v)
	return NewResponse(status, "application/json", b).Set("Content-Length", strconv.Itoa(len(b)))
}

// Message is an error answer `{ "message": … }`.
func Message(status int, message string) *Response {
	return JSON(status, jsonx.Object{{Key: "message", Value: message}})
}

func Text(status int, text string) *Response { return NewResponse(status, "text/plain", []byte(text)) }

func (r *Response) write(w http.ResponseWriter, head bool) error {
	h := w.Header()
	for k, v := range r.Header {
		h[k] = v
	}
	w.WriteHeader(r.Status)
	if head {
		return nil
	}
	if r.Stream != nil {
		return r.Stream(w)
	}
	_, err := w.Write(r.Body)
	return err
}

// Failure is a refused form: the action's fail(status, data).
type Failure struct {
	Status int
	Data   any
}

func (f *Failure) Error() string { return "form refused" }

// Fail refuses a form: `return web.Fail(400, web.M{…})`.
func Fail(status int, data any) (any, error) { return nil, &Failure{status, data} }

// RedirectTo sends the browser elsewhere.
type RedirectTo struct {
	Status   int
	Location string
}

func (r *RedirectTo) Error() string { return "redirect" }

// Redirect ends a load or action with a redirect: `return web.Redirect(303, "/login")`.
func Redirect(status int, location string) (any, error) { return nil, &RedirectTo{status, location} }

// HTTPError ends a load, action or endpoint with a status and a message for people.
type HTTPError struct {
	Status  int
	Message string
}

func (e *HTTPError) Error() string { return e.Message }

// Error is `error(status, message)` of a load or action.
func Error(status int, message string) (any, error) { return nil, &HTTPError{status, message} }

// NewError is Error for functions with another result type.
func NewError(status int, message string) error { return &HTTPError{status, message} }

// LedgerFailure maps an operation's error to the outcome of a form action: 404
// for ids that do not exist for this user, otherwise a 400 failure keyed by
// form field. Anything unexpected stays an error.
func LedgerFailure(action string, err error, values any) (any, error) {
	if errs.IsForeignKeyViolation(err) {
		err = errs.ChangedMeanwhile()
	}
	e := errs.As(err)
	if e == nil || e.Name == "AuthError" || e.Name == "RateLimitedError" {
		return nil, err
	}
	if e.Code == errs.NotFoundCode {
		return Error(404, e.Message)
	}
	field := e.Field
	if field == "" {
		field = "form"
	}
	if values == nil {
		values = M{}
	}
	return Fail(400, jsonx.Object{
		{Key: "action", Value: action},
		{Key: "errors", Value: jsonx.Object{{Key: field, Value: []string{e.Message}}}},
		{Key: "values", Value: values},
	})
}

// OrNotFound turns a "not found" of a load into a 404 page.
func OrNotFound(err error) error {
	if e := errs.As(err); e != nil && e.Code == errs.NotFoundCode {
		return NewError(404, e.Message)
	}
	return err
}
