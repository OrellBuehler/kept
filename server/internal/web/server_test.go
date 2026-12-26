package web_test

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	_ "github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/web"
)

type app struct{}

func (app) Serve(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/_app/start.js" {
		return false
	}
	_, _ = w.Write([]byte("start"))
	return true
}
func (app) Shell() ([]byte, string) { return []byte("<html>shell</html>"), "script-src 'self'" }

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/things/[id]",
		Load: func(e *web.Event) (any, error) {
			switch e.Params["id"] {
			case "gone":
				return web.Error(404, "Thing not found")
			case "moved":
				return web.Redirect(303, "/things/new")
			case "broken":
				panic("a bug")
			}
			return jsonx.Object{{Key: "id", Value: e.Params["id"]}}, nil
		},
		Actions: map[string]web.Action{
			"save":   func(*web.Event) (any, error) { return web.Redirect(303, "/things/saved") },
			"refuse": func(*web.Event) (any, error) { return web.Fail(422, jsonx.Object{}) },
			"echo":   func(e *web.Event) (any, error) { return jsonx.Object{{Key: "size", Value: len(e.Body)}}, nil },
		},
	})
}

const site = "http://kept.test"

func setup(t *testing.T) (*web.Server, string) {
	t.Helper()
	d, err := db.Open(db.Config{Path: ":memory:", TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	db.Use(d)
	t.Cleanup(func() { d.Close() })
	u, err := auth.CreateFirstAdmin(ctx, auth.NewUser{Username: "alice", Password: "correct horse battery"})
	if err != nil {
		t.Fatal(err)
	}
	session, _, err := auth.CreateSession(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	return &web.Server{Config: web.Config{Origin: site, BodyLimit: 100}, Assets: app{}}, session
}

func TestRequests(t *testing.T) {
	s, session := setup(t)
	const form = "application/x-www-form-urlencoded"
	for _, c := range []struct {
		name, method, path string
		anonymous          bool
		body               string
		header             map[string]string
		status             int
		contains, location string
	}{
		{name: "a file of the app", method: "GET", path: "/_app/start.js", anonymous: true, status: 200, contains: "start"},
		{name: "a page is the app", method: "GET", path: "/things/1", status: 200, contains: "shell"},
		{name: "an unknown page is the app too", method: "GET", path: "/nothing", status: 404, contains: "shell"},
		{name: "a slash at the end", method: "GET", path: "/things/1/?a=b", status: 308, location: "/things/1?a=b"},
		{name: "signed out", method: "GET", path: "/things/1?a=b", anonymous: true, status: 303, location: "/login?redirectTo=%2Fthings%2F1%3Fa%3Db"},
		{name: "an unknown endpoint", method: "GET", path: "/api/nothing", status: 404, contains: "Not Found"},
		{name: "an endpoint, signed out", method: "GET", path: "/api/nothing", anonymous: true, status: 401, contains: "Authentication required"},

		{name: "page data", method: "GET", path: "/api/web/page/things/1", status: 200, contains: `"status":200`},
		{name: "page data, not found", method: "GET", path: "/api/web/page/things/gone", status: 200, contains: `"status":404`},
		{name: "page data, redirect", method: "GET", path: "/api/web/page/things/moved", status: 200, contains: `"location":"/things/new"`},
		{name: "page data, signed out", method: "GET", path: "/api/web/page/things/1", anonymous: true, status: 200, contains: `"location":"/login?redirectTo=%2Fthings%2F1"`},
		{name: "page data by post", method: "POST", path: "/api/web/page/things/1", header: map[string]string{"Origin": site}, status: 405},
		{name: "a bug", method: "GET", path: "/api/web/page/things/broken", status: 200, contains: `"status":500`},

		{name: "an action of the app", method: "POST", path: "/things/1?/save", header: map[string]string{"Origin": site, "Content-Type": form, "X-Sveltekit-Action": "true"}, status: 200, contains: `"location":"/things/saved"`},
		{name: "a plain form", method: "POST", path: "/things/1?/save", header: map[string]string{"Origin": site, "Content-Type": form}, status: 303, location: "/things/saved"},
		{name: "a plain form refused", method: "POST", path: "/things/1?/refuse", header: map[string]string{"Origin": site, "Content-Type": form}, status: 422, contains: "shell"},
		{name: "an unknown action", method: "POST", path: "/things/1?/nothing", header: map[string]string{"Origin": site, "Content-Type": form}, status: 404},
		{name: "a form of another site", method: "POST", path: "/things/1?/save", header: map[string]string{"Origin": "http://other.test", "Content-Type": form}, status: 403, contains: "Cross-site POST"},
		{name: "a DELETE of the token API passes the origin check", method: "DELETE", path: "/api/external/v1/links/1", status: 404, contains: "Not found"},
		{name: "a form without an origin", method: "POST", path: "/things/1?/save", header: map[string]string{"Content-Type": "text/plain"}, status: 403},
		{name: "a body at the limit", method: "POST", path: "/things/1?/echo", body: strings.Repeat("x", 100), header: map[string]string{"Origin": site, "X-Sveltekit-Action": "true"}, status: 200},
		{name: "a body over the limit", method: "POST", path: "/things/1?/echo", body: strings.Repeat("x", 101), header: map[string]string{"Origin": site}, status: 413},
		{name: "a method a page does not have", method: "PUT", path: "/things/1", header: map[string]string{"Origin": site}, status: 405},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(c.method, site+c.path, strings.NewReader(c.body))
			for k, v := range c.header {
				r.Header.Set(k, v)
			}
			if !c.anonymous {
				r.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: session})
			}
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != c.status || !strings.Contains(w.Body.String(), c.contains) || w.Header().Get("Location") != c.location {
				t.Errorf("%d %q to %q, want %d %q to %q", w.Code, w.Body, w.Header().Get("Location"), c.status, c.contains, c.location)
			}
		})
	}
}

func TestSecurityHeaders(t *testing.T) {
	s, session := setup(t)
	for path, csp := range map[string]string{"/things/1": "script-src 'self'", "/api/nothing": web.FallbackCSP} {
		r := httptest.NewRequest("GET", site+path, nil)
		r.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: session})
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		for k, v := range map[string]string{"Content-Security-Policy": csp, "X-Content-Type-Options": "nosniff", "Referrer-Policy": "same-origin", "Strict-Transport-Security": ""} {
			if w.Header().Get(k) != v {
				t.Errorf("%s: %s is %q", path, k, w.Header().Get(k))
			}
		}
	}
	s.Config.Origin = "https://kept.test"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", site+"/login", nil))
	if w.Header().Get("Strict-Transport-Security") == "" {
		t.Error("HTTPS without HSTS")
	}
}

func TestAddressBehindProxies(t *testing.T) {
	var got string
	web.RegisterEndpoint(web.Endpoint{Route: "api/auth/address", Methods: map[string]web.Handler{
		"GET": func(e *web.Event) (*web.Response, error) { got = e.Address; return web.Text(200, ""), nil },
	}})
	s, session := setup(t)
	for _, c := range []struct {
		header, value string
		depth         int
		want          string
	}{
		{"", "", 1, "192.0.2.1"},
		{"X-Forwarded-For", "203.0.113.9, 198.51.100.2", 1, "198.51.100.2"},
		{"X-Forwarded-For", "203.0.113.9, 198.51.100.2", 2, "203.0.113.9"},
		{"X-Forwarded-For", "203.0.113.9", 2, ""},
		{"X-Real-Ip", "203.0.113.9", 1, "203.0.113.9"},
		// A line of the client's own before the proxy's: not an address, so not a key it can choose.
		{"X-Real-Ip", "203.0.113.9\n198.51.100.2", 1, "203.0.113.9, 198.51.100.2"},
	} {
		s.Config.AddressHeader, s.Config.XFFDepth = c.header, c.depth
		r := httptest.NewRequest("GET", site+"/api/auth/address", nil)
		r.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: session})
		if c.header != "" {
			r.Header[c.header] = strings.Split(c.value, "\n")
		}
		s.ServeHTTP(httptest.NewRecorder(), r)
		if got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

func TestStalledBody(t *testing.T) {
	s, _ := setup(t)
	s.Config.Idle = 200 * time.Millisecond
	server := httptest.NewServer(s)
	defer server.Close()
	send := func(parts int) string {
		c, err := net.Dial("tcp", server.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		_, _ = fmt.Fprintf(c, "POST /things/1?/echo HTTP/1.1\r\nHost: kept.test\r\nOrigin: %s\r\nContent-Length: 40\r\nConnection: close\r\n\r\n", site)
		for range parts {
			time.Sleep(100 * time.Millisecond)
			_, _ = c.Write([]byte("0123456789"))
		}
		answer, err := io.ReadAll(c)
		if err != nil {
			t.Fatal("the connection stays open: ", err)
		}
		return string(answer)
	}
	if got := send(1); !strings.HasPrefix(got, "HTTP/1.1 400") {
		t.Errorf("a body that stops: %q", got)
	}
	if got := send(4); !strings.HasPrefix(got, "HTTP/1.1 303") {
		t.Errorf("a slow body: %q", got)
	}
}

func TestConfig(t *testing.T) {
	for _, c := range []struct {
		name, value string
		ok          bool
	}{
		{"ORIGIN", "https://kept.test/", true}, {"ORIGIN", "kept.test", false},
		{"CONNECTION_IDLE_TIMEOUT", "60", true}, {"CONNECTION_IDLE_TIMEOUT", "300", false},
		{"XFF_DEPTH", "2", true}, {"XFF_DEPTH", "0", false},
		{"BODY_SIZE_LIMIT", "25M", true}, {"BODY_SIZE_LIMIT", "Infinity", true}, {"BODY_SIZE_LIMIT", "many", false},
	} {
		t.Run(c.name+"="+c.value, func(t *testing.T) {
			t.Setenv(c.name, c.value)
			if _, err := web.ReadConfig(); (err == nil) != c.ok {
				t.Error(err)
			}
		})
	}
}
