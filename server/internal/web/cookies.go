package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/js"
)

// CookieOptions are SvelteKit's: Path is required, HttpOnly defaults to true,
// SameSite to Lax, and Secure to true except on http://localhost.
type CookieOptions struct {
	Path     string
	Expires  time.Time
	MaxAge   *int
	Insecure bool
	// Script lets the page's scripts read the cookie.
	Script   bool
	SameSite string
}

type cookie struct {
	name, value string
	options     CookieOptions
	deleted     bool
}

// Cookies are the request's cookies plus what this request changes.
type Cookies struct {
	in      map[string]string
	changed []cookie
	local   bool
}

func readCookies(r *http.Request, local bool) *Cookies {
	c := &Cookies{in: map[string]string{}, local: local}
	for _, part := range strings.Split(strings.Join(r.Header.Values("Cookie"), "; "), ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if _, dup := c.in[k]; !ok || dup {
			continue
		}
		v = strings.Trim(v, `"`)
		if d, err := url.PathUnescape(v); err == nil {
			v = d
		}
		c.in[k] = v
	}
	return c
}

// NewCookies makes a jar for tests.
func NewCookies(in map[string]string) *Cookies { return &Cookies{in: in} }

// Get is a cookie's value, as set by this request if it was.
func (c *Cookies) Get(name string) (string, bool) {
	for i := len(c.changed) - 1; i >= 0; i-- {
		if c.changed[i].name == name {
			return c.changed[i].value, !c.changed[i].deleted
		}
	}
	v, ok := c.in[name]
	return v, ok
}

func (c *Cookies) put(k cookie) {
	for i := range c.changed {
		if c.changed[i].name == k.name && c.changed[i].options.Path == k.options.Path {
			c.changed[i] = k
			return
		}
	}
	c.changed = append(c.changed, k)
}

func (c *Cookies) Set(name, value string, o CookieOptions) {
	c.put(cookie{name: name, value: value, options: o})
}

// Delete clears a cookie; give the path it was set with.
func (c *Cookies) Delete(name string, o CookieOptions) {
	zero := 0
	o.MaxAge = &zero
	c.put(cookie{name: name, options: o, deleted: true})
}

// Sent is a cookie as the request brought it. For tests.
func (c *Cookies) Sent(name string) (string, bool) { v, ok := c.in[name]; return v, ok }

// Changed lists the names set and deleted. For tests.
func (c *Cookies) Changed() (set map[string]string, deleted []string) {
	set = map[string]string{}
	for _, k := range c.changed {
		if k.deleted {
			deleted = append(deleted, k.name)
		} else {
			set[k.name] = k.value
		}
	}
	return set, deleted
}

func (c *Cookies) headers() []string {
	var out []string
	for _, k := range c.changed {
		var b strings.Builder
		b.WriteString(k.name + "=" + js.EncodeURIComponent(k.value))
		if k.options.MaxAge != nil {
			b.WriteString("; Max-Age=" + strconv.Itoa(*k.options.MaxAge))
		}
		b.WriteString("; Path=" + k.options.Path)
		if !k.options.Expires.IsZero() {
			b.WriteString("; Expires=" + k.options.Expires.UTC().Format(http.TimeFormat))
		}
		if !k.options.Script {
			b.WriteString("; HttpOnly")
		}
		if !k.options.Insecure && !c.local {
			b.WriteString("; Secure")
		}
		same := k.options.SameSite
		if same == "" {
			same = "Lax"
		}
		b.WriteString("; SameSite=" + same)
		out = append(out, b.String())
	}
	return out
}
