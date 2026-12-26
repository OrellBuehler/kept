package safenet

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

var loopback = []Address{{"127.0.0.1", 4}}

// named is the server's URL under a host name that does not resolve to it.
func named(t *testing.T, s *httptest.Server, path string) string {
	t.Helper()
	_, port, err := net.SplitHostPort(s.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	scheme, _, _ := strings.Cut(s.URL, ":")
	return scheme + "://docs.example.org:" + port + path
}

func request(t *testing.T, ctx context.Context, url string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader("payload"))
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func TestRebinding(t *testing.T) {
	calls := 0
	lookup := func(context.Context, string) ([]Address, error) {
		calls++
		if calls == 1 {
			return []Address{{"203.0.113.7", 4}}, nil
		}
		return loopback, nil
	}
	hits := 0
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	res, err := PinnedFetch(request(t, ctx, named(t, s, "/")), Options{Lookup: lookup})
	if err == nil {
		res.Body.Close()
		t.Fatal("reached something")
	}
	if calls != 1 || hits != 0 {
		t.Fatalf("lookups %d, hits %d", calls, hits)
	}
}

func TestRefusals(t *testing.T) {
	answer := func(a []Address, err error) Lookup {
		return func(context.Context, string) ([]Address, error) { return a, err }
	}
	for _, c := range []struct {
		url    string
		lookup Lookup
		code   string
	}{
		{"http://mixed.example.org/", answer([]Address{{"203.0.113.7", 4}, {"169.254.169.254", 4}}, nil), BlockedAddress},
		{"http://gone.example.org/", answer(nil, errors.New("ENOTFOUND")), DNSFailure},
		{"http://empty.example.org/", answer(nil, nil), BlockedAddress},
		{"http://[::ffff:127.0.0.1]:9/", nil, BlockedAddress},
		{"http://2130706433/", nil, BlockedAddress},
		{"http://0x7f.1/", nil, BlockedAddress},
		{"http://017700000001/", nil, BlockedAddress},
		{"http://127.1./", nil, BlockedAddress},
		{"http://%31%32%37.0.0.1/", nil, BlockedAddress},
		{"http://１２７。0。0。1/", nil, BlockedAddress},
		{"http://LocalHost:8/", nil, BlockedAddress},
		{"http://a.localhost/", nil, BlockedAddress},
	} {
		_, err := ResolvePublicAddresses(context.Background(), c.url, c.lookup)
		var refused *PrivateNetworkError
		if !errors.As(err, &refused) || refused.Code != c.code {
			t.Errorf("%s: %v", c.url, err)
		}
	}
}

func TestParseURL(t *testing.T) {
	for in, want := range map[string]string{
		" HTTPS://Example.ORG:443/a/../b/?q=1#f ": "https://example.org/b/?q=1",
		"http://bücher.example":                   "http://xn--bcher-kva.example/",
		`http:\\example.org\x y`:                  "http://example.org/x%20y",
		"http://[2001:DB8:0::7]:8080/x":           "http://[2001:db8::7]:8080/x",
	} {
		u, err := ParseURL(in)
		if err != nil || u.String() != want {
			t.Errorf("%q: %v %v", in, u, err)
		}
	}
	for _, in := range []string{"example.org", "http://", "http://a b/", "http://x:99999/", "http://1.2.3.999/", "http://[::1"} {
		if u, err := ParseURL(in); err == nil {
			t.Errorf("%q: %v", in, u)
		}
	}
}

func TestRequestPinned(t *testing.T) {
	var host, encoding, body string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		host, encoding, body = r.Host, r.Header.Get("Accept-Encoding"), string(b)
		if r.URL.Path == "/r" {
			http.Redirect(w, r, "http://127.0.0.1:1/", http.StatusFound)
		}
	}))
	defer s.Close()
	url := named(t, s, "/r")
	req := request(t, context.Background(), url)
	req.Header.Set("Accept-Encoding", "gzip")
	res, err := RequestPinned(req, loopback, false)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound || host != req.URL.Host || encoding != "identity" || body != "payload" {
		t.Fatalf("%d %q %q %q", res.StatusCode, host, encoding, body)
	}
	// The second address answers when the first does not.
	_, port, _ := net.SplitHostPort(req.URL.Host)
	if n, _ := strconv.Atoi(port); n > 0 {
		res, err = RequestPinned(request(t, context.Background(), url), []Address{{"::1", 6}, loopback[0]}, false)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
}

func TestTLS(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("secure")) }))
	defer s.Close()
	url := named(t, s, "/")
	if res, err := RequestPinned(request(t, context.Background(), url), loopback, false); err == nil {
		res.Body.Close()
		t.Fatal("accepted a certificate nobody signed")
	}
	res, err := RequestPinned(request(t, context.Background(), url), loopback, true)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if b, _ := io.ReadAll(res.Body); string(b) != "secure" {
		t.Fatalf("%q", b)
	}
}

func TestTimeoutWhileReading(t *testing.T) {
	release := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		<-release
	}))
	defer s.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	res, err := RequestPinned(request(t, ctx, named(t, s, "/")), loopback, false)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if _, err := io.ReadAll(res.Body); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
