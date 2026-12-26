// Package dist serves the built web app out of the binary.
//
// `bun run build:spa` writes it to the directory dist/ beside this file. Only a
// placeholder of that directory is committed and it is embedded with `all:`, so
// the module builds and tests on a fresh clone without a build tag to remember;
// such a binary just has no web app and Assets returns nil.
//
// Files that shrink are stored gzipped only, as <name>.gz: they are sent as they
// are to clients that accept gzip and unpacked for the rest.
package dist

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/OrellBuehler/kept/server/internal/web"
)

//go:embed all:dist
var embedded embed.FS

const (
	shellName = "200.html"
	infoName  = "build.json"
	immutable = "_app/immutable/"
)

var contentTypes = map[string]string{
	".css":         "text/css; charset=utf-8",
	".html":        "text/html; charset=utf-8",
	".ico":         "image/x-icon",
	".jpg":         "image/jpeg",
	".js":          "text/javascript; charset=utf-8",
	".json":        "application/json",
	".png":         "image/png",
	".svg":         "image/svg+xml",
	".txt":         "text/plain; charset=utf-8",
	".wasm":        "application/wasm",
	".webmanifest": "application/manifest+json",
	".webp":        "image/webp",
	".woff":        "font/woff",
	".woff2":       "font/woff2",
}

type file struct {
	data    []byte
	gzipped bool
	etag    string
}

type assets struct {
	files map[string]file
	shell []byte

	csp, version string
}

// Assets is the embedded web app, nil when the binary was built without one.
func Assets() web.Assets {
	if a := built(); a != nil {
		return a
	}
	return nil
}

// Version of the embedded web app, "" without one.
func Version() string {
	if a := built(); a != nil {
		return a.version
	}
	return ""
}

var built = sync.OnceValue(func() *assets {
	sub, err := fs.Sub(embedded, "dist")
	if err == nil {
		var a *assets
		if a, err = load(sub); err == nil {
			return a
		}
	}
	if !errors.Is(err, fs.ErrNotExist) {
		log.Fatalf("the embedded web app is broken: %v", err)
	}
	return nil
})

func load(dir fs.FS) (*assets, error) {
	a := &assets{files: map[string]file{}}
	err := fs.WalkDir(dir, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || name == ".gitkeep" {
			return err
		}
		data, err := fs.ReadFile(dir, name)
		if err != nil {
			return err
		}
		f := file{data: data}
		name, f.gzipped = strings.CutSuffix(name, ".gz")
		sum := sha256.Sum256(data)
		f.etag = hex.EncodeToString(sum[:12])
		a.files[name] = f
		return nil
	})
	if err != nil {
		return nil, err
	}

	shell, ok := a.files[shellName]
	if !ok {
		return nil, fmt.Errorf("%s: %w", shellName, fs.ErrNotExist)
	}
	if a.shell, err = shell.plain(); err != nil {
		return nil, fmt.Errorf("%s: %w", shellName, err)
	}
	var info struct{ Version, CSP string }
	data, ok := a.files[infoName]
	if !ok {
		return nil, errors.New(infoName + " is missing")
	}
	raw, err := data.plain()
	if err == nil {
		err = json.Unmarshal(raw, &info)
	}
	if err != nil || info.CSP == "" || info.Version == "" {
		return nil, errors.New(infoName + " is incomplete")
	}
	a.csp, a.version = info.CSP, info.Version
	// The shell is a page, behind the server's routes, not a file to fetch.
	delete(a.files, shellName)
	delete(a.files, infoName)
	return a, nil
}

func (f file) plain() ([]byte, error) {
	if !f.gzipped {
		return f.data, nil
	}
	r, err := gzip.NewReader(bytes.NewReader(f.data))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

func (a *assets) Shell() ([]byte, string) { return a.shell, a.csp }

func (a *assets) Serve(w http.ResponseWriter, r *http.Request) bool {
	name, ok := strings.CutPrefix(r.URL.Path, "/")
	if !ok {
		return false
	}
	f, ok := a.files[name]
	if !ok {
		return false
	}
	h := w.Header()
	kind := contentTypes[path.Ext(name)]
	if kind == "" {
		kind = "application/octet-stream"
	}
	h.Set("Content-Type", kind)
	h.Set("X-Content-Type-Options", "nosniff")
	if strings.HasPrefix(name, immutable) {
		h.Set("Cache-Control", "public,max-age=31536000,immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}

	etag, length := f.etag, len(f.data)
	unpack := false
	if f.gzipped {
		h.Set("Vary", "Accept-Encoding")
		if acceptsGzip(r.Header.Get("Accept-Encoding")) {
			h.Set("Content-Encoding", "gzip")
			etag += "-gz"
		} else {
			// The last four bytes of a gzip stream are the unpacked size.
			unpack, length = true, int(binary.LittleEndian.Uint32(f.data[len(f.data)-4:]))
		}
	}
	etag = `"` + etag + `"`
	h.Set("ETag", etag)
	if matches(r.Header.Get("If-None-Match"), etag) {
		h.Del("Content-Encoding")
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	h.Set("Content-Length", strconv.Itoa(length))
	if r.Method == http.MethodHead {
		return true
	}
	var body io.Reader = bytes.NewReader(f.data)
	if unpack {
		zr, err := gzip.NewReader(body)
		if err != nil {
			log.Printf("unpacking %s failed: %v", name, err)
			w.WriteHeader(http.StatusInternalServerError)
			return true
		}
		body = zr
	}
	// A failure here is the client going away: there is nothing left to answer.
	_, _ = io.Copy(w, body)
	return true
}

func acceptsGzip(header string) bool {
	accepted := false
	for _, part := range strings.Split(header, ",") {
		coding, params, _ := strings.Cut(part, ";")
		coding = strings.ToLower(strings.TrimSpace(coding))
		if coding != "gzip" && coding != "*" {
			continue
		}
		q := 1.0
		if v, ok := strings.CutPrefix(strings.ReplaceAll(params, " ", ""), "q="); ok {
			q, _ = strconv.ParseFloat(v, 64)
		}
		if coding == "gzip" {
			return q > 0
		}
		accepted = q > 0
	}
	return accepted
}

func matches(header, etag string) bool {
	for _, part := range strings.Split(header, ",") {
		if v := strings.TrimPrefix(strings.TrimSpace(part), "W/"); v == etag || v == "*" {
			return true
		}
	}
	return false
}
