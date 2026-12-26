package dist

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func packed(s string) *fstest.MapFile {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte(s))
	_ = w.Close()
	return &fstest.MapFile{Data: b.Bytes()}
}

var script = strings.Repeat("console.log(1);", 20)

func testAssets(t *testing.T) *assets {
	t.Helper()
	a, err := load(fstest.MapFS{
		".gitkeep":                  {},
		"200.html.gz":               packed("<!doctype html>"),
		"build.json":                {Data: []byte(`{"version":"1.2.3","csp":"default-src 'self'"}`)},
		"sw.js.gz":                  packed(script),
		"_app/immutable/x.js.gz":    packed(script),
		"_app/immutable/font.woff2": {Data: []byte("font")},
		"site.webmanifest":          {Data: []byte("{}")},
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func get(a *assets, method, target string, header ...string) (*http.Response, string, bool) {
	r := httptest.NewRequest(method, target, nil)
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	served := a.Serve(w, r)
	res := w.Result()
	body, _ := io.ReadAll(res.Body)
	return res, string(body), served
}

func TestServe(t *testing.T) {
	a := testAssets(t)
	if html, csp := a.Shell(); string(html) != "<!doctype html>" || csp != "default-src 'self'" {
		t.Fatalf("shell %q %q", html, csp)
	}
	for _, target := range []string{"/", "/200.html", "/build.json", "/.gitkeep", "/sw.js.gz", "/accounts", "/_app/immutable/../sw.js"} {
		if _, _, served := get(a, "GET", target); served {
			t.Errorf("%s was served", target)
		}
	}

	res, body, _ := get(a, "GET", "/_app/immutable/x.js")
	if body != script || res.Header.Get("Content-Encoding") != "" || res.ContentLength != int64(len(script)) {
		t.Errorf("plain: %q %v", body, res.Header)
	}
	if res.Header.Get("Cache-Control") != "public,max-age=31536000,immutable" || res.Header.Get("Content-Type") != "text/javascript; charset=utf-8" || res.Header.Get("Vary") != "Accept-Encoding" {
		t.Errorf("headers %v", res.Header)
	}

	zres, zbody, _ := get(a, "GET", "/_app/immutable/x.js", "Accept-Encoding", "br, gzip")
	if zres.Header.Get("Content-Encoding") != "gzip" || zbody != string(a.files["_app/immutable/x.js"].data) {
		t.Errorf("gzip: %v", zres.Header)
	}
	if zres.Header.Get("ETag") == res.Header.Get("ETag") {
		t.Error("the two encodings share an ETag")
	}
	if res, _, _ := get(a, "GET", "/_app/immutable/x.js", "Accept-Encoding", "gzip;q=0, *"); res.Header.Get("Content-Encoding") != "" {
		t.Error("refused gzip was sent")
	}

	again, body, _ := get(a, "GET", "/_app/immutable/x.js", "If-None-Match", res.Header.Get("ETag"))
	if again.StatusCode != http.StatusNotModified || body != "" {
		t.Errorf("revalidation: %d", again.StatusCode)
	}

	head, body, _ := get(a, "HEAD", "/sw.js")
	if body != "" || head.ContentLength != int64(len(script)) || head.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("head: %q %v", body, head.Header)
	}

	manifest, _, _ := get(a, "GET", "/site.webmanifest")
	if manifest.Header.Get("Cache-Control") != "no-cache" || manifest.Header.Get("Content-Type") != "application/manifest+json" {
		t.Errorf("manifest %v", manifest.Header)
	}
}

func TestWithoutBuild(t *testing.T) {
	if _, err := load(fstest.MapFS{".gitkeep": {}}); err == nil {
		t.Fatal("an empty directory loaded")
	}
}

// Whatever is embedded right now, a build or the placeholder, has to load.
func TestEmbedded(t *testing.T) {
	a := Assets()
	if a == nil {
		t.Skip("no web app built")
	}
	if html, csp := a.Shell(); len(html) == 0 || !strings.Contains(csp, "sha256-") {
		t.Fatal("unusable shell")
	}
}
