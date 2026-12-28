// Package web serves the pages' data and actions, the JSON endpoints and the
// built web app, with the same routes, answers and rules as the SvelteKit
// server it replaces.
package web

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/form"
)

// Event is one request to a load, an action or an endpoint. Ctx carries the
// change-log actor and is not cancelled when the client goes away.
type Event struct {
	Ctx context.Context
	// URL is the page's own address, with the public origin.
	URL    *url.URL
	Origin string
	Route  string
	Params map[string]string
	Method string
	Header http.Header
	// Body is the raw request body, there when an action or endpoint runs.
	Body []byte
	// unread is where the server reads it from.
	unread  *io.LimitedReader
	Cookies *Cookies
	// User and Session of a signed-in person; nil for token requests.
	User    *auth.SessionUser
	Session *auth.SessionInfo
	// Grant of a token request.
	Grant *auth.Grant
	// Address is the client's address, "" when it cannot be determined.
	Address string
	// ResponseHeader collects headers for the answer (setHeaders).
	ResponseHeader http.Header

	form *form.Form
}

// Query is a query parameter's first value, "" when missing.
func (e *Event) Query(name string) string { return e.URL.Query().Get(name) }

// RequireUser is the signed-in user, or a 401.
func (e *Event) RequireUser() (*auth.SessionUser, error) {
	if e.User == nil {
		return nil, NewError(401, "Authentication required")
	}
	return e.User, nil
}

func (e *Event) RequireAdmin() (*auth.SessionUser, error) {
	u, err := e.RequireUser()
	if err == nil && u.Role != auth.RoleAdmin {
		return nil, NewError(403, "Administrator access required")
	}
	return u, err
}

// Form reads the submitted form once.
func (e *Event) Form() (*form.Form, error) {
	if e.form != nil {
		return e.form, nil
	}
	f, err := readForm(e.Header.Get("Content-Type"), e.Body)
	if err != nil {
		return nil, err
	}
	e.form = f
	return f, nil
}

// SetForm replaces the form, for the app API and tests.
func (e *Event) SetForm(f *form.Form) { e.form = f }

func readForm(contentType string, body []byte) (*form.Form, error) {
	f := &form.Form{}
	kind, params, err := mime.ParseMediaType(contentType)
	if err != nil && len(body) == 0 {
		return f, nil
	}
	switch kind {
	case "application/x-www-form-urlencoded":
		for _, pair := range strings.Split(string(body), "&") {
			if pair == "" {
				continue
			}
			k, v, _ := strings.Cut(pair, "=")
			k, err1 := url.QueryUnescape(k)
			v, err2 := url.QueryUnescape(v)
			if err1 != nil || err2 != nil {
				return nil, NewError(400, "Bad Request")
			}
			f.Add(k, v)
		}
		return f, nil
	case "multipart/form-data":
		r := multipart.NewReader(bytes.NewReader(body), params["boundary"])
		for {
			part, err := r.NextRawPart()
			if errors.Is(err, io.EOF) {
				return f, nil
			}
			if err != nil {
				return nil, NewError(400, "Bad Request")
			}
			data, err := io.ReadAll(part)
			if err != nil {
				return nil, NewError(400, "Bad Request")
			}
			_, attrs, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
			if err != nil {
				return nil, NewError(400, "Bad Request")
			}
			entry := form.Entry{Name: attrs["name"]}
			if name, isFile := attrs["filename"]; isFile {
				kind := part.Header.Get("Content-Type")
				if kind == "" {
					kind = "application/octet-stream"
				}
				entry.File = &form.File{Name: name, Type: kind, Data: data}
			} else {
				entry.Value = string(data)
			}
			f.Entries = append(f.Entries, entry)
		}
	}
	return nil, NewError(415, "Unsupported Media Type")
}

func decodeBase64(s string) ([]byte, error) { return base64.StdEncoding.DecodeString(s) }
