package safenet

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"slices"
	"syscall"
	"time"
)

type Options struct {
	// Lookup replaces the system resolver.
	Lookup Lookup
	// AllowInsecureTLS skips certificate verification; for self-signed
	// certificates on a trusted network only.
	AllowInsecureTLS bool
}

// PinnedFetch sends a request to a user-supplied URL that must not reach a
// private network. The host is resolved exactly once, every answer is checked
// and the connection is made to those addresses only, so a DNS server that
// changes its answer between check and connect (DNS rebinding) gains nothing.
// The URL keeps its host name, so the Host header, the TLS server name and the
// certificate check still use it. Redirects are never followed. Time limits come
// from the request's context, which also bounds reading the body. Refused and
// unresolvable hosts are a *PrivateNetworkError.
func PinnedFetch(req *http.Request, o Options) (*http.Response, error) {
	if s := req.URL.Scheme; s != "http" && s != "https" {
		return nil, ErrScheme
	}
	addresses, err := ResolvePublicAddresses(req.Context(), req.URL.String(), o.Lookup)
	if err != nil {
		return nil, err
	}
	return RequestPinned(req, addresses, o.AllowInsecureTLS)
}

// RequestPinned sends the request to the given addresses only, whatever the
// URL's host name resolves to.
func RequestPinned(req *http.Request, addresses []Address, insecureTLS bool) (*http.Response, error) {
	allowed := make([]net.IP, 0, len(addresses))
	for _, a := range addresses {
		if ip := net.ParseIP(a.Address); ip != nil {
			allowed = append(allowed, ip)
		}
	}
	dialer := &net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		// Checked again on the socket itself: nothing else is ever connected.
		ip := net.ParseIP(host)
		if !slices.ContainsFunc(allowed, ip.Equal) {
			return &PrivateNetworkError{Code: BlockedAddress}
		}
		return nil
	}}
	transport := newTransport(insecureTLS)
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		last := errors.New("no address to connect to")
		for i, a := range addresses {
			// Time is shared out, so a dead first address does not use it all up.
			attempt, cancel := ctx, context.CancelFunc(func() {})
			if deadline, ok := ctx.Deadline(); ok && i < len(addresses)-1 {
				attempt, cancel = context.WithTimeout(ctx, max(time.Until(deadline)/time.Duration(len(addresses)-i), time.Second))
			}
			conn, err := dialer.DialContext(attempt, network, net.JoinHostPort(a.Address, port))
			cancel()
			if err == nil {
				return conn, nil
			}
			last = err
		}
		return nil, last
	}
	return send(req, transport)
}

// Fetch is for destinations that may be private: the usual resolver and proxy,
// and still no redirects. Check the URL with AssertHostAllowed where it must be.
func Fetch(req *http.Request, insecureTLS bool) (*http.Response, error) {
	transport := newTransport(insecureTLS)
	transport.Proxy = http.ProxyFromEnvironment
	return send(req, transport)
}

func newTransport(insecureTLS bool) *http.Transport {
	t := &http.Transport{DisableKeepAlives: true, DisableCompression: true, ForceAttemptHTTP2: false}
	if insecureTLS {
		t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true} //nolint:gosec // opted into per connection
	}
	return t
}

// send makes one round trip: a redirect is the answer, never followed. The
// error may name the address: callers must not log or show it.
func send(req *http.Request, transport *http.Transport) (*http.Response, error) {
	req = req.Clone(req.Context())
	// Nothing is decompressed here, so never ask for a compressed body.
	req.Header.Set("Accept-Encoding", "identity")
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "")
	}
	return transport.RoundTrip(req)
}
