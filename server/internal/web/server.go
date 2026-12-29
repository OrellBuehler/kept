package web

import (
	"context"
	"errors"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/weburl"
)

// Config is how requests are read: the environment variables of the earlier server.
type Config struct {
	Origin         string
	AddressHeader  string
	ProtocolHeader string
	HostHeader     string
	PortHeader     string
	XFFDepth       int
	// BodyLimit in bytes, negative for none.
	BodyLimit int64
	// Idle is how long a connection may stay silent: between requests, and while
	// a body is on its way. Zero for the usual times, negative for no limit.
	Idle time.Duration
}

func ReadConfig() (Config, error) {
	c := Config{
		AddressHeader:  os.Getenv("ADDRESS_HEADER"),
		ProtocolHeader: os.Getenv("PROTOCOL_HEADER"),
		HostHeader:     os.Getenv("HOST_HEADER"),
		PortHeader:     os.Getenv("PORT_HEADER"),
		XFFDepth:       1,
		BodyLimit:      25 << 20,
	}
	bad := func(name, value, expected string) error {
		return errors.New("Invalid value for environment variable " + name + ": " + strconv.Quote(value) + " (expected " + expected + ")")
	}
	if v, ok := os.LookupEnv("ORIGIN"); ok {
		u, ok := weburl.Parse(v)
		if !ok || !u.IsHTTP() {
			return c, bad("ORIGIN", v, "an http:// or https:// URL, e.g. 'https://my.site'")
		}
		c.Origin = u.Origin()
	}
	if v, ok := os.LookupEnv("XFF_DEPTH"); ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return c, bad("XFF_DEPTH", v, "an integer at least 1")
		}
		c.XFFDepth = n
	}
	if v, ok := os.LookupEnv("BODY_SIZE_LIMIT"); ok {
		n, ok := parseBytes(v)
		if !ok {
			return c, bad("BODY_SIZE_LIMIT", v, "a non-negative number with an optional K, M, or G suffix, or Infinity")
		}
		c.BodyLimit = n
	}
	if v, ok := os.LookupEnv("CONNECTION_IDLE_TIMEOUT"); ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 255 {
			return c, bad("CONNECTION_IDLE_TIMEOUT", v, "a number of seconds between 0 and 255")
		}
		c.Idle = time.Duration(n) * time.Second
		if n == 0 {
			c.Idle = -1
		}
	}
	return c, nil
}

var bytesPattern = regexp.MustCompile(`(?i)^(\d+(?:\.\d*)?|\.\d+)([KMG])?$`)

func parseBytes(v string) (int64, bool) {
	if v == "Infinity" {
		return -1, true
	}
	m := bytesPattern.FindStringSubmatch(v)
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	n *= map[string]float64{"": 1, "K": 1 << 10, "M": 1 << 20, "G": 1 << 30}[strings.ToUpper(m[2])]
	return int64(n), n == float64(int64(n))
}

// Gate authenticates a token surface and calls next with the event it made.
type Gate func(e *Event, next func(e *Event) *Response) *Response

// Set by the packages that own these surfaces.
var (
	ExternalAPIGate Gate
	MCPGate         Gate
)

// Assets serves the built web app; see the static package.
type Assets interface {
	// Serve answers a request for a file; false when there is none.
	Serve(w http.ResponseWriter, r *http.Request) bool
	// Shell is the app's HTML page and its Content-Security-Policy.
	Shell() (html []byte, csp string)
}

type Server struct {
	Config Config
	Assets Assets

	inFlight atomic.Int64
}

const permissionsPolicy = "accelerometer=(), camera=(), geolocation=(), gyroscope=(), magnetometer=(), microphone=(), payment=(), usb=()"

// FallbackCSP covers everything that is not a page of the web app.
const FallbackCSP = "default-src 'none'; frame-ancestors 'none'"

// secure adds the global security headers; one an endpoint already set (such
// as a document's own policy, which allows same-origin framing) stays.
func secure(h http.Header, https bool) {
	for k, v := range map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "same-origin",
		"Permissions-Policy":      permissionsPolicy,
		"Content-Security-Policy": FallbackCSP,
	} {
		if h.Get(k) == "" {
			h.Set(k, v)
		}
	}
	if https {
		h.Set("Strict-Transport-Security", "max-age=31536000")
	}
}

// Busy is the number of requests being handled.
func (s *Server) Busy() int64 { return s.inFlight.Load() }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.Assets != nil && (r.Method == http.MethodGet || r.Method == http.MethodHead) && s.Assets.Serve(w, r) {
		return
	}
	s.inFlight.Add(1)
	defer s.inFlight.Add(-1)
	base, err := s.origin(r)
	if err != nil {
		log.Printf("could not determine the request's origin: %s", errs.Describe(err))
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	limit := s.Config.BodyLimit
	if limit < 0 {
		limit = math.MaxInt64 - 1
	}
	if r.ContentLength > limit {
		w.Header().Set("Connection", "close")
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	body := &io.LimitedReader{R: &patientReader{r.Body, http.NewResponseController(w), s.Config.Idle}, N: limit + 1}
	u := *r.URL
	b, _ := url.Parse(base)
	u.Scheme, u.Host = b.Scheme, b.Host
	warnIfProxied(r.Header)
	e := &Event{
		// A client that goes away does not stop a change half way.
		Ctx: context.WithoutCancel(r.Context()), URL: &u, Origin: base, Method: r.Method, Header: r.Header, unread: body,
		Cookies:        readCookies(r, u.Hostname() == "localhost" && u.Scheme == "http"),
		Address:        s.address(r),
		Params:         map[string]string{},
		ResponseHeader: http.Header{},
	}
	res := s.call(e, func() *Response { return s.HandleSecured(e) })
	// Many clients read an answer only once they have sent everything. An error
	// here changes nothing: the answer is already decided.
	_, _ = io.Copy(io.Discard, body)
	if err := res.write(w, r.Method == http.MethodHead); err != nil && r.Context().Err() == nil {
		log.Printf("sending the response failed: %s", errs.Describe(err))
	}
}

// publicBodyLimit is for requests without a session or a token. Anyone can
// send them, and a sign-in or an OAuth request is far smaller.
const publicBodyLimit = 64 << 10

// readBody fills the event's body right before its action or endpoint runs, so
// a request that is refused before that takes up no memory.
func readBody(e *Event) *Response {
	if e.unread == nil {
		return nil
	}
	limit := e.unread.N - 1
	if e.User == nil && e.Grant == nil {
		limit = min(limit, publicBodyLimit)
	}
	body, err := io.ReadAll(io.LimitReader(e.unread, limit+1))
	if err != nil {
		return NewResponse(http.StatusBadRequest, "", nil)
	}
	if int64(len(body)) > limit {
		return NewResponse(http.StatusRequestEntityTooLarge, "", nil)
	}
	e.Body = body
	return nil
}

// patientReader waits for the next part of a body, not for the whole of it: a
// slow upload is fine, one that stopped gives its connection back.
type patientReader struct {
	body    io.Reader
	control *http.ResponseController
	idle    time.Duration
}

func (p *patientReader) Read(b []byte) (int, error) {
	idle := p.idle
	if idle == 0 {
		idle = 30 * time.Second
	}
	if idle < 0 {
		return p.body.Read(b)
	}
	// A connection without deadlines (in tests) is read without one.
	if err := p.control.SetReadDeadline(time.Now().Add(idle)); err != nil {
		return p.body.Read(b)
	}
	n, err := p.body.Read(b)
	if err == nil || err == io.EOF {
		_ = p.control.SetReadDeadline(time.Time{})
	}
	return n, err
}

func (s *Server) origin(r *http.Request) (string, error) {
	if s.Config.Origin != "" {
		return s.Config.Origin, nil
	}
	header := func(name string) string {
		if name == "" {
			return ""
		}
		return r.Header.Get(name)
	}
	// TLS ends in front of this server unless the operator says otherwise.
	protocol := header(s.Config.ProtocolHeader)
	if protocol == "" {
		protocol = "https"
	}
	if p, err := url.PathUnescape(protocol); err == nil {
		protocol = strings.ToLower(p)
	}
	host := header(s.Config.HostHeader)
	if host == "" {
		host = r.Host
	}
	if protocol != "http" && protocol != "https" || host == "" {
		return "", errors.New("no usable origin")
	}
	if port := header(s.Config.PortHeader); port != "" && !regexp.MustCompile(`:\d*$`).MatchString(host) {
		if _, err := strconv.Atoi(port); err != nil {
			return "", err
		}
		host += ":" + port
	}
	u, ok := weburl.Parse(protocol + "://" + host)
	if !ok {
		return "", errors.New("no usable origin")
	}
	return u.Origin(), nil
}

func (s *Server) address(r *http.Request) string {
	if s.Config.AddressHeader == "" {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			return ""
		}
		return host
	}
	v := r.Header.Values(s.Config.AddressHeader)
	if len(v) == 0 {
		return ""
	}
	if strings.EqualFold(s.Config.AddressHeader, "x-forwarded-for") {
		all := strings.Split(strings.Join(v, ","), ",")
		if s.Config.XFFDepth > len(all) {
			return ""
		}
		return strings.TrimSpace(all[len(all)-s.Config.XFFDepth])
	}
	return strings.Join(v, ", ")
}

var warnedProxy atomic.Bool

func warnIfProxied(h http.Header) {
	if warnedProxy.Load() || os.Getenv("ADDRESS_HEADER") != "" {
		return
	}
	if h.Get("X-Forwarded-For") != "" || h.Get("X-Real-Ip") != "" || h.Get("Forwarded") != "" {
		if !warnedProxy.Swap(true) {
			log.Print("Requests carry proxy headers but ADDRESS_HEADER is not set; login rate limiting sees only the proxy address, so one client's failures can block others. Set ADDRESS_HEADER and XFF_DEPTH.")
		}
	}
}

// WarnIfAddressHeaderUnset logs once at startup.
func WarnIfAddressHeaderUnset() {
	if os.Getenv("ADDRESS_HEADER") == "" {
		log.Print("ADDRESS_HEADER is not set. If Kept runs behind a reverse proxy, all clients share the proxy address for login rate limiting; set ADDRESS_HEADER (e.g. X-Forwarded-For) and XFF_DEPTH.")
	}
}

var formTypes = []string{"application/x-www-form-urlencoded", "multipart/form-data", "text/plain", "application/x-sveltekit-formdata"}

// csrfRefusal refuses a form post from another origin. Only the endpoints that
// OAuth, MCP and token API clients call themselves are exempt; they read no cookie.
func csrfRefusal(e *Event) *Response {
	switch e.Method {
	case "POST", "PUT", "PATCH", "DELETE":
	default:
		return nil
	}
	if auth.IsCrossOriginPath(e.URL.EscapedPath()) {
		return nil
	}
	kind, _, _ := strings.Cut(e.Header.Get("Content-Type"), ";")
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "" && !slices.Contains(formTypes, kind) || e.Header.Get("Origin") == e.Origin {
		return nil
	}
	message := "Cross-site " + e.Method + " form submissions are forbidden"
	if e.Header.Get("Accept") == "application/json" {
		return Message(403, message)
	}
	return Text(403, message)
}

// HandleSecured is Handle with the global security headers.
func (s *Server) HandleSecured(e *Event) *Response {
	res := s.Handle(e)
	secure(res.Header, e.URL.Scheme == "https")
	return res
}

// Handle answers a request that is not a file of the web app.
func (s *Server) Handle(e *Event) *Response {
	if r := csrfRefusal(e); r != nil && !NoOriginCheck {
		return r
	}
	path := e.URL.EscapedPath()
	from := audit.Origin{Kind: audit.Web, Address: auth.ClientAddress(e.Address), Client: e.Header.Get("User-Agent")}
	if auth.IsAppAPIPath(path) {
		from.Kind = audit.App
	}
	e.Ctx = audit.From(e.Ctx, from)
	switch {
	case auth.IsExternalAPIPath(path):
		return s.gated(ExternalAPIGate, e)
	case auth.IsMCPPath(path):
		return s.gated(MCPGate, e)
	case auth.IsAppAPIPath(path):
		return s.appAPI(e)
	}
	refuse := func(r *Response) *Response {
		for _, c := range e.Cookies.headers() {
			r.Header.Add("Set-Cookie", c)
		}
		return r
	}
	// The token in a calendar address is its only credential; cookies are not read.
	if auth.IsCalendarFeedPath(path) {
		return s.dispatch(e)
	}
	if token, ok := e.Cookies.Get(auth.SessionCookie); ok && token != "" {
		v, err := auth.ValidateSession(e.Ctx, token)
		switch {
		case err != nil:
			return s.unexpected(e, err)
		case v == nil:
			DeleteSessionCookie(e.Cookies)
		default:
			e.User, e.Session = &v.User, &v.Session
			if v.Refreshed {
				SetSessionCookie(e.Cookies, token, v.Session.ExpiresAt)
			}
		}
	}
	if e.User != nil {
		e.Ctx = audit.SignedIn(e.Ctx, e.User.ID, e.Session.ID)
		return s.dispatch(e)
	}
	// The data of a page is as public as the page.
	target := path
	if rest, ok := strings.CutPrefix(path, pageDataPrefix); ok {
		target = "/" + strings.TrimPrefix(rest, "/")
	}
	if auth.IsPublicPath(target) {
		return s.dispatch(e)
	}
	n, err := auth.CountUsers(e.Ctx)
	if err != nil {
		return s.unexpected(e, err)
	}
	to := "/setup"
	if n > 0 {
		if auth.IsAPIPath(target) {
			return refuse(Message(401, "Authentication required"))
		}
		page := target
		if e.URL.RawQuery != "" {
			page += "?" + e.URL.RawQuery
		}
		to = "/login?redirectTo=" + encodeComponent(page)
	}
	if target != path || e.Header.Get("X-Sveltekit-Action") == "true" {
		return refuse(actionResult(redirectResult(303, to)))
	}
	return refuse(NewResponse(303, "", nil).Set("Location", to))
}

func (s *Server) gated(g Gate, e *Event) *Response {
	if g == nil {
		return Message(404, "Not found")
	}
	return g(e, s.dispatch)
}

func (s *Server) unexpected(e *Event, err error) *Response {
	id := logUnexpected(e, err)
	if wantsJSON(e) {
		return JSON(500, jsonx.Object{{Key: "message", Value: unexpectedMessage}, {Key: "errorId", Value: id}})
	}
	return Text(500, unexpectedMessage)
}

const unexpectedMessage = "An unexpected error occurred."

// logUnexpected returns the id people see on the error page and find in the log.
func logUnexpected(e *Event, err error) string {
	id := db.ID()
	route := e.Route
	if route == "" {
		route = "none"
	}
	log.Printf("unhandled error %s status=500 route=%s %s", id, route, errs.Describe(err))
	return id
}

func wantsJSON(e *Event) bool {
	accept := e.Header.Get("Accept")
	return auth.IsAPIPath(e.URL.EscapedPath()) || accept == "*/*" || strings.Contains(accept, "application/json")
}

// failed turns an endpoint's error into its answer.
func (s *Server) failed(e *Event, err error) *Response {
	var h *HTTPError
	var r *RedirectTo
	switch {
	case errors.As(err, &r):
		return NewResponse(r.Status, "", nil).Set("Location", r.Location)
	case errors.As(err, &h):
		if h.Status >= 500 {
			return s.unexpected(e, err)
		}
		if wantsJSON(e) {
			return Message(h.Status, h.Message)
		}
		return Text(h.Status, h.Message)
	}
	return s.unexpected(e, err)
}

// call runs a handler; a panic becomes an unexpected error.
func (s *Server) call(e *Event, fn func() *Response) (res *Response) {
	defer func() {
		if p := recover(); p != nil {
			logPanic(e, p)
			res = s.unexpected(e, errors.New("panic"))
		}
	}()
	return fn()
}

// logPanic says where, never the value: it can hold data of the user.
func logPanic(e *Event, p any) {
	log.Printf("panic in %s: %T\n%s", e.Route, p, debug.Stack())
}

func (s *Server) dispatch(e *Event) *Response {
	res := s.call(e, func() *Response { return s.route(e) })
	for k, v := range e.ResponseHeader {
		if len(res.Header[k]) == 0 {
			res.Header[k] = v
		}
	}
	for _, c := range e.Cookies.headers() {
		res.Header.Add("Set-Cookie", c)
	}
	return res
}

func (s *Server) route(e *Event) *Response {
	path := e.URL.EscapedPath()
	// Pages have no slash at the end; a redirect for them, as before.
	if short := strings.TrimRight(path, "/"); short != path && short != "" && !strings.HasPrefix(path, "//") && (e.Method == "GET" || e.Method == "HEAD") {
		if page, _ := match(pages, short); page != nil {
			to := short
			if e.URL.RawQuery != "" {
				to += "?" + e.URL.RawQuery
			}
			return NewResponse(308, "", nil).Set("Location", to)
		}
	}
	if strings.HasPrefix(path, pageDataPrefix) {
		return s.pageData(e, strings.TrimPrefix(path, pageDataPrefix))
	}
	if r, params := match(endpoints, path); r != nil {
		e.Route, e.Params = r.id, params
		return s.endpoint(e, r.item.Methods)
	}
	page, params := match(pages, path)
	if page != nil {
		e.Route, e.Params = page.id, params
		if e.Method == "POST" {
			return s.submit(e, page.item)
		}
	}
	if e.Method != "GET" && e.Method != "HEAD" {
		if page != nil {
			return Text(405, e.Method+" method not allowed").Set("Allow", "GET, HEAD, OPTIONS, POST")
		}
		return s.failed(e, &HTTPError{404, "Not Found"})
	}
	if auth.IsAPIPath(path) || s.Assets == nil {
		return s.failed(e, &HTTPError{404, "Not Found"})
	}
	if page == nil {
		return s.shell(404)
	}
	return s.shell(200)
}

// shell answers with the web app, which then asks for the data of its page.
func (s *Server) shell(status int) *Response {
	if s.Assets == nil {
		return Text(status, "")
	}
	html, csp := s.Assets.Shell()
	return NewResponse(status, "text/html", html).Set("Content-Security-Policy", csp).Set("Cache-Control", "no-cache")
}

func (s *Server) endpoint(e *Event, methods map[string]Handler) *Response {
	h := methods[e.Method]
	if h == nil && e.Method == "HEAD" {
		h = methods["GET"]
	}
	if h == nil {
		allow := []string{}
		for _, m := range []string{"GET", "POST", "PATCH", "PUT", "DELETE", "OPTIONS"} {
			if methods[m] != nil {
				allow = append(allow, m)
			}
		}
		if methods["GET"] != nil || methods["HEAD"] != nil {
			allow = append(allow, "HEAD")
		}
		return Text(405, e.Method+" method not allowed").Set("Allow", strings.Join(allow, ", "))
	}
	if refused := readBody(e); refused != nil {
		return refused
	}
	res, err := h(e)
	if err != nil {
		return s.failed(e, err)
	}
	return res
}

// SetSessionCookie signs the browser in.
func SetSessionCookie(c *Cookies, token string, expires db.Instant) {
	c.Set(auth.SessionCookie, token, CookieOptions{Path: "/", Expires: expires.Time(), Insecure: auth.CookiesInsecure()})
}

func DeleteSessionCookie(c *Cookies) {
	c.Delete(auth.SessionCookie, CookieOptions{Path: "/", Insecure: auth.CookiesInsecure()})
}

// Wait gives running requests up to a time to finish.
func (s *Server) Wait(limit time.Duration) bool {
	for end := time.Now().Add(limit); s.Busy() > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			return false
		}
	}
	return true
}
