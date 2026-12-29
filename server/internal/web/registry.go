package web

import (
	"net/url"
	"strings"
)

// Load returns a page's data; Action handles one of its forms. The error is a
// Failure, RedirectTo or HTTPError made by Fail, Redirect and Error, or an
// unexpected one (a 500).
type Load func(e *Event) (any, error)
type Action func(e *Event) (any, error)

// Page is the server's part of a web page. Route is the file route, such as
// "(app)/accounts/[id]"; groups in parentheses are not part of the address.
type Page struct {
	Route string
	// App is the page's name in the mobile apps' API, "" when it has none. The
	// data and form fields of such a page are a contract with released apps:
	// change them additively only.
	App     string
	Load    Load
	Actions map[string]Action
}

// Handler answers an endpoint.
type Handler func(e *Event) (*Response, error)

// Endpoint is what a `+server.ts` was; Methods by name ("GET", "POST", …).
type Endpoint struct {
	Route string
	App   string
	// AppForm: the POST takes a form, which the apps send as JSON like an action's.
	AppForm bool
	Methods map[string]Handler
}

type route[T any] struct {
	id       string
	segments []string
	item     T
}

var (
	pages        []route[*Page]
	endpoints    []route[*Endpoint]
	appPages     []route[*Page]
	appEndpoints []route[*Endpoint]
	layoutLoad   Load
)

func splitRoute(id string) []string {
	out := []string{}
	for _, s := range strings.Split(id, "/") {
		if s != "" && !(strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")")) {
			out = append(out, s)
		}
	}
	return out
}

// RegisterPage and RegisterEndpoint are called from the init functions of the pages packages.
func RegisterPage(p Page) {
	pages = append(pages, route[*Page]{p.Route, splitRoute(p.Route), &p})
	if p.App != "" {
		appPages = append(appPages, route[*Page]{p.Route, splitRoute(p.App), &p})
	}
}

func RegisterEndpoint(e Endpoint) {
	endpoints = append(endpoints, route[*Endpoint]{e.Route, splitRoute(e.Route), &e})
	if e.App != "" {
		appEndpoints = append(appEndpoints, route[*Endpoint]{e.Route, splitRoute(e.App), &e})
	}
}

// RegisterLayout sets the load of the signed-in layout.
func RegisterLayout(l Load) { layoutLoad = l }

// Pages lists the registered pages by route. For tests.
func Pages() map[string]*Page {
	out := map[string]*Page{}
	for _, r := range pages {
		out[r.id] = r.item
	}
	return out
}

// AppPage is the page the mobile apps reach by a path. For tests.
func AppPage(path string) *Page {
	if r, _ := match(appPages, path); r != nil {
		return r.item
	}
	return nil
}

func Endpoints() map[string]*Endpoint {
	out := map[string]*Endpoint{}
	for _, r := range endpoints {
		out[r.id] = r.item
	}
	return out
}

func Layout() Load { return layoutLoad }

func isParam(s string) bool { return strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") }

// match finds the route of a path; a literal segment wins over a parameter
// ("bills/new" before "bills/[id]"), "[...rest]" takes what is left.
func match[T any](routes []route[T], path string) (*route[T], map[string]string) {
	// An empty segment ("bills//links") is one no parameter takes.
	var parts []string
	if inner := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/"); inner != "" {
		parts = strings.Split(inner, "/")
	}
	for i, s := range parts {
		if d, err := url.PathUnescape(s); err == nil {
			s = d
		}
		if s == "." || s == ".." || strings.ContainsRune(s, 0) {
			return nil, nil
		}
		parts[i] = s
	}
	var best *route[T]
	var bestParams map[string]string
	bestScore := -1
	for i := range routes {
		r := &routes[i]
		params := map[string]string{}
		score, ok := 0, true
		n := len(r.segments)
		rest := n > 0 && strings.HasPrefix(r.segments[n-1], "[...")
		if rest {
			if len(parts) < n-1 {
				continue
			}
			params[strings.TrimSuffix(strings.TrimPrefix(r.segments[n-1], "[..."), "]")] = strings.Join(parts[n-1:], "/")
			n--
		} else if len(parts) != n {
			continue
		}
		for j := range n {
			switch s := r.segments[j]; {
			case isParam(s) && parts[j] != "":
				params[s[1:len(s)-1]] = parts[j]
				score++
			case s == parts[j]:
				score += 100
			default:
				ok = false
			}
			if !ok {
				break
			}
		}
		if ok && score > bestScore {
			best, bestParams, bestScore = r, params, score
		}
	}
	return best, bestParams
}

// address builds a page's path from its route and parameters.
func address(route string, params map[string]string) string {
	out := ""
	for _, s := range splitRoute(route) {
		if isParam(s) {
			s = url.PathEscape(params[s[1:len(s)-1]])
		}
		out += "/" + s
	}
	if out == "" {
		return "/"
	}
	return out
}
