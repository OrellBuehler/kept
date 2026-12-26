// Package paperless is the optional Paperless-ngx integration: it imports bills
// from a user's Paperless server, writes their state back and uploads reports.
// The core does not know about it.
package paperless

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/safenet"
)

var messages = map[string]string{
	"invalid_url":      "Enter a valid http:// or https:// address without credentials.",
	"unauthorized":     "Paperless rejected the access token.",
	"forbidden":        "The Paperless user does not have permission for this request.",
	"not_found":        "Paperless could not find the requested item.",
	"bad_request":      "Paperless rejected the request.",
	"version":          "The Paperless API version is not supported. Kept needs Paperless-ngx 2.16 or newer.",
	"redirect":         "Paperless answered with a redirect. Check that the address uses the right scheme (https) and host.",
	"network":          "Paperless could not be reached.",
	"tls":              "The TLS certificate of Paperless could not be verified. Fix the certificate or allow insecure TLS for this connection.",
	"server":           "Paperless reported a server error.",
	"busy":             "Paperless is busy or timed out. Try again in a moment.",
	"invalid_response": "Paperless sent a response Kept could not understand.",
	"wrong_type":       "Paperless sent a file of an unexpected type.",
	"too_large":        "The file from Paperless is too large.",
	"token_unreadable": "The saved access token can no longer be read, probably because KEPT_SECRET_KEY changed. Enter the token again.",
	"blocked_address":  "This address is on a private network, which this server does not allow for your account. Ask an administrator.",
}

var extraMessages = map[string]string{
	"no_source":          "Choose where Kept should look for bills first.",
	"source_missing":     "The selected tag or saved view no longer exists in Paperless. Choose another one.",
	"source_unsupported": "The selected saved view uses filters Kept cannot apply. Choose another view or a tag.",
}

// Error is a failed Paperless call. Messages never contain response bodies or
// document content.
type Error struct {
	Code    string
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

func newError(code string, detail ...string) *Error {
	message := messages[code]
	if len(detail) > 0 && detail[0] != "" {
		message = strings.TrimSuffix(message, ".") + " (" + detail[0] + ")."
	}
	return &Error{Code: code, Message: message}
}

func statusError(code string, status int) *Error {
	e := newError(code)
	e.Status = status
	return e
}

func asError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}

func hasCode(err error, codes ...string) bool {
	e := asError(err)
	if e == nil {
		return false
	}
	for _, c := range codes {
		if e.Code == c {
			return true
		}
	}
	return false
}

// isTransient: failures worth retrying on a later run. Other 4xx responses and
// parse errors will not fix themselves.
func isTransient(err error) bool { return hasCode(err, "server", "busy", "network") }

// MessageForCode is a line for people for a stored or returned error code.
func MessageForCode(code string) string {
	if m, ok := extraMessages[code]; ok {
		return m
	}
	if m, ok := messages[code]; ok {
		return m
	}
	if rest, ok := strings.CutPrefix(code, "push_"); ok {
		return "Updating Paperless failed: " + MessageForCode(rest)
	}
	return "An unexpected error occurred."
}

// DescribeError is a line for people for any error of the integration.
func DescribeError(err error) string {
	if e := asError(err); e != nil {
		return e.Message
	}
	log.Printf("paperless: unexpected error %s", errorCode(err))
	return "An unexpected error occurred."
}

// errorCode is a short code for storage and logs.
func errorCode(err error) string {
	if e := asError(err); e != nil {
		return e.Code
	}
	if state := errs.SQLState(err); state != "" {
		return state
	}
	if e := errs.As(err); e != nil {
		return e.Code
	}
	return "Error"
}

// NormalizeBaseURL accepts http and https only, without credentials, query,
// fragment or trailing slash. A path prefix (reverse proxy sub-path) is kept.
//
// Private, loopback and LAN addresses are allowed on purpose: Kept and Paperless
// are self-hosted and usually sit on the same network. Redirects are never
// followed and the token is only sent to this base URL.
func NormalizeBaseURL(input string) (string, error) {
	u, err := safenet.ParseURL(strings.TrimSpace(input))
	if err != nil || u.Username != "" || u.Password != "" {
		return "", newError("invalid_url")
	}
	return u.Origin() + strings.TrimRight(u.Path, "/"), nil
}

// ClassifyFetchError turns a failed request into an Error.
func ClassifyFetchError(err error) *Error {
	if e := asError(err); e != nil {
		return e
	}
	var (
		verification *tls.CertificateVerificationError
		record       tls.RecordHeaderError
		alert        tls.AlertError
		authority    x509.UnknownAuthorityError
		hostname     x509.HostnameError
		invalid      x509.CertificateInvalidError
	)
	if errors.As(err, &verification) || errors.As(err, &record) || errors.As(err, &alert) ||
		errors.As(err, &authority) || errors.As(err, &hostname) || errors.As(err, &invalid) ||
		strings.HasPrefix(err.Error(), "tls: ") || strings.HasPrefix(err.Error(), "remote error: tls:") {
		return newError("tls")
	}
	var timeout net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || errors.As(err, &timeout) && timeout.Timeout() {
		return newError("network", "the request timed out")
	}
	return newError("network", "the connection failed")
}

const (
	defaultTimeout   = 15 * time.Second
	downloadTimeout  = 60 * time.Second
	maxDownloadBytes = 25 * 1024 * 1024
	maxJSONBytes     = 10 * 1024 * 1024
	maxPages         = 200
	firstVersion     = 9
	secondVersion    = 10
)

// ClientOptions configure a Client. Zero values mean the defaults.
type ClientOptions struct {
	BaseURL          string
	Token            string
	AllowInsecureTLS bool
	// APIVersion is the last negotiated one.
	APIVersion       *int64
	Timeout          time.Duration
	DownloadTimeout  time.Duration
	MaxDownloadBytes int64
	MaxJSONBytes     int64
	// PublicOnly refuses private destinations; the host is resolved once per
	// request and the connection goes to the checked addresses only.
	PublicOnly bool
	Lookup     safenet.Lookup
}

// Client is the one place for every call to Paperless: authentication,
// versioning, redirects, timeouts and size limits.
type Client struct {
	o             ClientOptions
	BaseURL       string
	APIVersion    int64
	ServerVersion *string
	MaxAPIVersion *int64
}

func NewClient(o ClientOptions) (*Client, error) {
	base, err := NormalizeBaseURL(o.BaseURL)
	if err != nil {
		return nil, err
	}
	c := &Client{o: o, BaseURL: base, APIVersion: firstVersion}
	if o.APIVersion != nil {
		c.APIVersion = *o.APIVersion
	}
	if c.o.Timeout == 0 {
		c.o.Timeout = defaultTimeout
	}
	if c.o.DownloadTimeout == 0 {
		c.o.DownloadTimeout = downloadTimeout
	}
	if c.o.MaxDownloadBytes == 0 {
		c.o.MaxDownloadBytes = maxDownloadBytes
	}
	if c.o.MaxJSONBytes == 0 {
		c.o.MaxJSONBytes = maxJSONBytes
	}
	return c, nil
}

// Query is a query string that keeps its order.
type Query [][2]string

// Encode writes the pairs as browsers do (application/x-www-form-urlencoded).
func (q Query) Encode() string {
	var b strings.Builder
	for i, p := range q {
		if i > 0 {
			b.WriteByte('&')
		}
		formEncode(&b, p[0])
		b.WriteByte('=')
		formEncode(&b, p[1])
	}
	return b.String()
}

func formEncode(b *strings.Builder, s string) {
	for _, c := range []byte(s) {
		switch {
		case c == ' ':
			b.WriteByte('+')
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '*' || c == '-' || c == '.' || c == '_':
			b.WriteByte(c)
		default:
			fmt.Fprintf(b, "%%%02X", c)
		}
	}
}

func parseQuery(raw string) Query {
	decode := func(s string) string {
		s = strings.ReplaceAll(s, "+", " ")
		if v, err := url.PathUnescape(s); err == nil {
			return v
		}
		return s
	}
	out := Query{}
	for _, pair := range strings.Split(raw, "&") {
		if pair == "" {
			continue
		}
		k, v, _ := strings.Cut(pair, "=")
		out = append(out, [2]string{decode(k), decode(v)})
	}
	return out
}

// URL is `{base}/api/<path>/`, always with the trailing slash Paperless requires.
func (c *Client) URL(path string, q Query) string {
	out := c.BaseURL + "/api/" + strings.Trim(path, "/") + "/"
	if s := q.Encode(); s != "" {
		out += "?" + s
	}
	return out
}

// DocumentURL is the public address of a document in the web UI.
func (c *Client) DocumentURL(paperlessID int64) string {
	return documentURL(c.BaseURL, paperlessID)
}

func documentURL(base string, paperlessID int64) string {
	return base + "/documents/" + strconv.FormatInt(paperlessID, 10) + "/details"
}

type response struct {
	*http.Response
	cancel context.CancelFunc
}

func (r *response) discard() {
	_ = r.Body.Close()
	r.cancel()
}

func (c *Client) fetchOnce(ctx context.Context, method, address, accept, contentType string, body []byte, timeout time.Duration) (*response, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, reader)
	if err != nil {
		cancel()
		return nil, newError("invalid_url")
	}
	req.Header.Set("Authorization", "Token "+c.o.Token)
	req.Header.Set("Accept", accept)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	var res *http.Response
	if c.o.PublicOnly {
		res, err = safenet.PinnedFetch(req, safenet.Options{AllowInsecureTLS: c.o.AllowInsecureTLS, Lookup: c.o.Lookup})
	} else {
		res, err = safenet.Fetch(req, c.o.AllowInsecureTLS)
	}
	if err != nil {
		cancel()
		var private *safenet.PrivateNetworkError
		if errors.As(err, &private) {
			if private.Code == safenet.DNSFailure {
				return nil, newError("network")
			}
			return nil, newError("blocked_address")
		}
		return nil, ClassifyFetchError(err)
	}
	if v := res.Header.Get("X-Version"); v != "" {
		c.ServerVersion = &v
	}
	if v, err := strconv.ParseInt(res.Header.Get("X-Api-Version"), 10, 64); err == nil && v > 0 {
		c.MaxAPIVersion = &v
	}
	return &response{res, cancel}, nil
}

func checkStatus(res *response) error {
	status := res.StatusCode
	if status >= 200 && status < 300 {
		return nil
	}
	res.discard()
	switch {
	case status >= 300 && status < 400:
		return statusError("redirect", status)
	case status == 401:
		return statusError("unauthorized", status)
	case status == 403:
		return statusError("forbidden", status)
	case status == 404:
		return statusError("not_found", status)
	case status == 406:
		return statusError("version", status)
	case status == 400:
		return statusError("bad_request", status)
	case status == 408 || status == 429:
		return statusError("busy", status)
	case status >= 500:
		return statusError("server", status)
	}
	e := newError("invalid_response", fmt.Sprintf("status %d", status))
	e.Status = status
	return e
}

type request struct {
	method      string
	query       Query
	body        []byte
	contentType string
	timeout     time.Duration
}

// send makes a JSON API request; a 406 is retried once with the other API version.
func (c *Client) send(ctx context.Context, path string, r request) (*response, error) {
	address := c.URL(path, r.query)
	if r.method == "" {
		r.method = http.MethodGet
	}
	if r.timeout == 0 {
		r.timeout = c.o.Timeout
	}
	attempt := func(version int64) (*response, error) {
		return c.fetchOnce(ctx, r.method, address, fmt.Sprintf("application/json; version=%d", version), r.contentType, r.body, r.timeout)
	}
	res, err := attempt(c.APIVersion)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == 406 {
		res.discard()
		other := int64(firstVersion)
		if c.APIVersion == firstVersion {
			other = secondVersion
		}
		if res, err = attempt(other); err != nil {
			return nil, err
		}
		if res.StatusCode != 406 {
			c.APIVersion = other
		}
	}
	return res, checkStatus(res)
}

// readCapped reads a body, failing with too_large once it exceeds max bytes.
func readCapped(res *response, max int64) ([]byte, error) {
	defer res.discard()
	if res.ContentLength > max {
		return nil, newError("too_large")
	}
	if res.StatusCode == http.StatusNoContent || res.StatusCode == http.StatusResetContent {
		return nil, newError("invalid_response", "empty body")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil {
		return nil, ClassifyFetchError(err)
	}
	if int64(len(data)) > max {
		return nil, newError("too_large")
	}
	return data, nil
}

func (c *Client) json(ctx context.Context, path string, r request) (any, error) {
	res, err := c.send(ctx, path, r)
	if err != nil {
		return nil, err
	}
	body, err := readCapped(res, c.o.MaxJSONBytes)
	if err != nil {
		return nil, err
	}
	var v any
	if json.Unmarshal(bytes.TrimPrefix(body, []byte("\ufeff")), &v) != nil {
		return nil, newError("invalid_response", "not JSON")
	}
	return v, nil
}

// fetch requests JSON and checks its shape.
func fetch[T any](ctx context.Context, c *Client, path string, r request, read func(*shape, value) T) (T, error) {
	var zero T
	data, err := c.json(ctx, path, r)
	if err != nil {
		return zero, err
	}
	s := &shape{}
	out := read(s, value{v: data, present: true})
	if s.bad {
		if s.at != "" {
			return zero, newError("invalid_response", "unexpected shape at "+s.at)
		}
		return zero, newError("invalid_response", "unexpected shape")
	}
	return out, nil
}

// pages walks a paginated list. `next` URLs are never followed as given (a proxy
// may have put the wrong host in them): only their query string is reused
// against the configured base URL.
func pages[T any](ctx context.Context, c *Client, path string, q Query, item func(*shape, value) T, each func([]T) error) error {
	current := q
	for range maxPages {
		page, err := fetch(ctx, c, path, request{query: current}, func(s *shape, v value) listPage[T] {
			return readPage(s, v, item)
		})
		if err != nil {
			return err
		}
		if err := each(page.results); err != nil {
			return err
		}
		if page.next == "" {
			return nil
		}
		base, err := url.Parse(c.BaseURL)
		if err != nil {
			return newError("invalid_response", "bad next link")
		}
		next, err := base.Parse(strings.TrimSpace(page.next))
		if err != nil {
			return newError("invalid_response", "bad next link")
		}
		nextQuery := parseQuery(next.RawQuery)
		if nextQuery.Encode() == current.Encode() {
			return newError("invalid_response", "pagination does not advance")
		}
		current = nextQuery
	}
	return newError("invalid_response", "too many pages")
}

func collect[T any](ctx context.Context, c *Client, path string, q Query, item func(*shape, value) T) ([]T, error) {
	out := []T{}
	err := pages(ctx, c, path, q, item, func(page []T) error {
		out = append(out, page...)
		return nil
	})
	return out, err
}

// Download fetches a file with a size cap and a content type check.
func (c *Client) Download(ctx context.Context, path string, q Query, expectType ...string) ([]byte, error) {
	want := "application/pdf"
	if len(expectType) > 0 {
		want = expectType[0]
	}
	res, err := c.fetchOnce(ctx, http.MethodGet, c.URL(path, q), "*/*", "", nil, c.o.DownloadTimeout)
	if err != nil {
		return nil, err
	}
	if err := checkStatus(res); err != nil {
		return nil, err
	}
	kind, _, _ := strings.Cut(res.Header.Get("Content-Type"), ";")
	if strings.ToLower(strings.TrimSpace(kind)) != want {
		res.discard()
		return nil, newError("wrong_type")
	}
	return readCapped(res, c.o.MaxDownloadBytes)
}
