package web

import (
	"errors"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// pageDataPrefix is where the web app asks for a page's data:
// GET /api/web/page/<path>?<query> answers like a form action does, in the
// format SvelteKit's `deserialize` reads. "/api/web/layout" is the layout's.
const (
	pageDataPrefix = "/api/web/page"
	layoutPath     = "~layout"
)

func encodeComponent(s string) string { return js.EncodeURIComponent(s) }

// actionResult is SvelteKit's ActionResult: always sent with status 200, the
// real one inside.
func actionResult(r jsonx.Object) *Response {
	return JSON(200, r).Set("Cache-Control", "private, no-store")
}

func redirectResult(status int, to string) jsonx.Object {
	return jsonx.Object{{Key: "type", Value: "redirect"}, {Key: "status", Value: status}, {Key: "location", Value: to}}
}

func errorResult(status int, message string) jsonx.Object {
	return jsonx.Object{{Key: "type", Value: "error"}, {Key: "status", Value: status},
		{Key: "error", Value: jsonx.Object{{Key: "message", Value: message}}}}
}

func dataResult(kind string, status int, data any) jsonx.Object {
	r := jsonx.Object{{Key: "type", Value: kind}, {Key: "status", Value: status}}
	if data != nil {
		r = append(r, jsonx.Member{Key: "data", Value: jsonx.Devalue(data)})
	}
	return r
}

// outcome maps what a load or action returned to an ActionResult.
func (s *Server) outcome(e *Event, data any, err error) jsonx.Object {
	var f *Failure
	var r *RedirectTo
	var h *HTTPError
	switch {
	case err == nil:
		status := 200
		if data == nil {
			status = 204
		}
		return dataResult("success", status, data)
	case errors.As(err, &f):
		return dataResult("failure", f.Status, f.Data)
	case errors.As(err, &r):
		return redirectResult(r.Status, r.Location)
	case errors.As(err, &h) && h.Status < 500:
		return errorResult(h.Status, h.Message)
	}
	s.unexpected(e, err)
	return errorResult(500, "An unexpected error occurred.")
}

func (s *Server) pageData(e *Event, path string) *Response {
	if e.Method != "GET" && e.Method != "HEAD" {
		return Text(405, e.Method+" method not allowed").Set("Allow", "GET, HEAD")
	}
	path = "/" + strings.TrimPrefix(path, "/")
	u := *e.URL
	u.Path, u.RawPath = path, ""
	e.URL = &u
	load := layoutLoad
	if path != "/"+layoutPath {
		page, params := match(pages, path)
		if page == nil {
			return actionResult(errorResult(404, "Not Found"))
		}
		e.Route, e.Params, load = page.id, params, page.item.Load
	}
	if load == nil {
		return actionResult(dataResult("success", 200, jsonx.Object{}))
	}
	data, err := guarded(e, load)
	if data == nil && err == nil {
		data = jsonx.Object{}
	}
	return actionResult(s.outcome(e, data, err))
}

// guarded turns a panic into an unexpected error, which the app can show.
func guarded(e *Event, fn func(e *Event) (any, error)) (data any, err error) {
	defer func() {
		if p := recover(); p != nil {
			logPanic(e, p)
			err = errors.New("panic")
		}
	}()
	return fn(e)
}

// submit runs a form action: `POST <page>?/name`, from the app's scripts
// (which expect an ActionResult) or from a plain form (which only redirects).
func (s *Server) submit(e *Event, page *Page) *Response {
	name := "default"
	for _, part := range strings.Split(e.URL.RawQuery, "&") {
		if k, _, _ := strings.Cut(part, "="); strings.HasPrefix(k, "/") || strings.HasPrefix(k, "%2F") {
			name = strings.TrimPrefix(strings.TrimPrefix(k, "/"), "%2F")
			break
		}
	}
	scripted := e.Header.Get("X-Sveltekit-Action") == "true"
	run := page.Actions[name]
	var data any
	var err error
	if run == nil {
		err = NewError(404, "No action with name '"+name+"' found")
		if page.Actions == nil {
			err = NewError(405, "POST method not allowed. No form actions exist for this page")
		}
	} else {
		data, err = guarded(e, run)
	}
	if scripted {
		return actionResult(s.outcome(e, data, err))
	}
	var r *RedirectTo
	if errors.As(err, &r) {
		return NewResponse(r.Status, "", nil).Set("Location", r.Location)
	}
	status := 200
	var f *Failure
	if errors.As(err, &f) {
		status = f.Status
	} else if err != nil {
		return s.failed(e, err)
	}
	return s.shell(status)
}
