// Package compat_test replays the requests of released apps (the list in
// src/lib/testing/fixtures/app-compat/requests.json, see the README there)
// against this server: each one has to succeed and answer what the app reads,
// and the server has to know every form field and query parameter the app
// sends. Each request runs on its own copy of the database the other server
// made for the same test, with the sessions it issued.
package compat_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/inbox"
	"github.com/OrellBuehler/kept/server/internal/investments"
	"github.com/OrellBuehler/kept/server/internal/notifications"
	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/storage"
	"github.com/OrellBuehler/kept/server/internal/web"

	_ "github.com/OrellBuehler/kept/server/internal/pages/accounts"
	_ "github.com/OrellBuehler/kept/server/internal/pages/auth"
	_ "github.com/OrellBuehler/kept/server/internal/pages/backup"
	_ "github.com/OrellBuehler/kept/server/internal/pages/bills"
	_ "github.com/OrellBuehler/kept/server/internal/pages/budgets"
	_ "github.com/OrellBuehler/kept/server/internal/pages/changes"
	_ "github.com/OrellBuehler/kept/server/internal/pages/home"
	_ "github.com/OrellBuehler/kept/server/internal/pages/imports"
	_ "github.com/OrellBuehler/kept/server/internal/pages/invest"
	_ "github.com/OrellBuehler/kept/server/internal/pages/paperless"
	_ "github.com/OrellBuehler/kept/server/internal/pages/planning"
	_ "github.com/OrellBuehler/kept/server/internal/pages/reports"
	_ "github.com/OrellBuehler/kept/server/internal/pages/settings"
	_ "github.com/OrellBuehler/kept/server/internal/pages/tokens"
)

const fixtures = "../../../src/lib/testing/fixtures"

type appRequest struct {
	App      string         `json:"app"`
	Request  string         `json:"request"`
	Body     map[string]any `json:"body,omitempty"`
	As       string         `json:"as,omitempty"`
	Answers  map[string]any `json:"answers,omitempty"`
	Type     string         `json:"type,omitempty"`
	Redirect string         `json:"redirect,omitempty"`
	Edits    *struct {
		Entity  string   `json:"entity"`
		Changes []string `json:"changes,omitempty"`
	} `json:"edits,omitempty"`
}

type dataset struct {
	Now      int64             `json:"now"`
	Database []byte            `json:"database"`
	Blobs    map[string][]byte `json:"blobs"`
	LastScan inbox.ScanSummary `json:"lastScan"`
	Names    map[string]string `json:"names"`
	Tokens   map[string]string `json:"tokens"`
	// Inbox is the watch folder after its scan, by path.
	Inbox map[string][]byte `json:"inbox"`
}

type noQuotes struct{}

func (noQuotes) History(context.Context, string, string, string) (investments.History, error) {
	return investments.History{Currency: "CHF"}, nil
}

func (noQuotes) Fx(context.Context, string, string, string, string) ([]investments.FxPoint, error) {
	return nil, nil
}

func (noQuotes) Search(context.Context, string) ([]investments.SecurityMatch, error) { return nil, nil }

type server struct {
	t    *testing.T
	data dataset
	// seeded is the database every request starts from, work the copy it runs on.
	seeded, work string
	handler      *web.Server
}

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// open makes the database at path the server's, with the dataset's files.
func (s *server) open(path string) (close func()) {
	d := must(db.Open(db.Config{Path: path, TransactionTimeoutMs: 60_000}))(s.t)
	db.Use(d)
	store := storage.NewMemory()
	for key, data := range s.data.Blobs {
		if err := store.Put(context.Background(), key, data, ""); err != nil {
			s.t.Fatal(err)
		}
	}
	storage.Use(store)
	return func() {
		bg.Drain(10 * time.Second)
		if err := d.Close(); err != nil {
			s.t.Error(err)
		}
	}
}

func userID(t *testing.T, username string) string {
	return must(db.Value[string](context.Background(), "SELECT id FROM users WHERE username = ?", username))(t)
}

func (s *server) call(method, target string, body any, as string) *httptest.ResponseRecorder {
	var sent io.Reader
	if method == http.MethodPost {
		if fields, ok := body.(map[string]any); body == nil || ok && fields == nil {
			body = map[string]any{}
		}
		sent = bytes.NewReader(must(json.Marshal(body))(s.t))
	}
	if as == "" {
		as = "alice"
	}
	r := httptest.NewRequest(method, "http://localhost/api/app/v1/"+target, sent)
	r.Header.Set("Authorization", "Bearer "+s.data.Tokens[as])
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	return w
}

func (s *server) page(path, as string) map[string]any {
	res := s.call(http.MethodGet, "pages/"+path, nil, as)
	var body struct{ Data map[string]any }
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil || body.Data == nil {
		s.t.Fatalf("%s answered %.500s", path, res.Body.String())
	}
	return body.Data
}

// plain is a value of JSON as text, the way the list's ids are written.
func plain(v any) string {
	if f, ok := v.(float64); ok {
		return fmt.Sprintf("%.0f", f)
	}
	return fmt.Sprint(v)
}

// at follows `transactions.items.<id>`: a list is entered by an id (or another
// value) of its element.
func at(t *testing.T, data any, path string) map[string]any {
	for _, key := range strings.Split(path, ".") {
		var next any
		switch v := data.(type) {
		case []any:
			for _, item := range v {
				fields, _ := item.(map[string]any)
				for _, value := range fields {
					if plain(value) == key {
						next = item
					}
				}
			}
		case map[string]any:
			next = v[key]
		}
		if next == nil {
			t.Fatalf("%s is not on the page", path)
		}
		data = next
	}
	out, ok := data.(map[string]any)
	if !ok {
		t.Fatalf("%s is not an object", path)
	}
	return out
}

var placeholder = regexp.MustCompile(`<(\w+)>`)

// fill puts the dataset's values for `<name>` and the files for `file:<path>`.
func (s *server) fill(v any) any {
	switch v := v.(type) {
	case string:
		if file, ok := strings.CutPrefix(v, "file:"); ok {
			kind := "application/xml"
			if strings.HasSuffix(file, ".pdf") {
				kind = "application/pdf"
			}
			data := must(os.ReadFile(filepath.Join(fixtures, file)))(s.t)
			return map[string]any{"$file": map[string]any{"name": filepath.Base(file), "type": kind, "base64": base64.StdEncoding.EncodeToString(data)}}
		}
		return placeholder.ReplaceAllStringFunc(v, func(m string) string {
			value, ok := s.data.Names[m[1:len(m)-1]]
			if !ok {
				s.t.Fatalf("%s has no value", m)
			}
			return value
		})
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = s.fill(x)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, x := range v {
			out[s.fill(k).(string)] = s.fill(x)
		}
		return out
	}
	return v
}

// includes reports whether got has everything want names.
func includes(got, want any) bool {
	switch want := want.(type) {
	case map[string]any:
		fields, ok := got.(map[string]any)
		if !ok {
			return false
		}
		for k, w := range want {
			g, has := fields[k]
			if !has || !includes(g, w) {
				return false
			}
		}
		return true
	case []any:
		list, ok := got.([]any)
		return ok && len(list) == len(want) && !slices.ContainsFunc(index(len(want)), func(i int) bool { return !includes(list[i], want[i]) })
	}
	return reflect.DeepEqual(got, want)
}

func index(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// sources is the server's code, to look up the names of query parameters in.
func sources(t *testing.T) string {
	var out strings.Builder
	err := filepath.WalkDir("..", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		data, err := os.ReadFile(path)
		out.Write(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestReleasedRequests(t *testing.T) {
	requests := readRequests(t)
	if len(requests) < 175 {
		t.Fatalf("%d requests", len(requests))
	}
	code := sources(t)

	dir := t.TempDir()
	s := &server{t: t, seeded: filepath.Join(dir, "seeded.db"), work: filepath.Join(dir, "work.db"),
		handler: &web.Server{Config: web.Config{BodyLimit: -1}}}
	parity.Dataset(t, "app-requests", &s.data)
	before := db.Current()
	t.Cleanup(func() { db.Use(before) })
	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })
	clock.Freeze(clock.Instant(s.data.Now))
	t.Cleanup(clock.Unfreeze)
	t.Setenv("KEPT_ALLOW_INSECURE_KEY", "true")
	t.Setenv("KEPT_ALLOW_PRIVATE_NETWORK", "true")
	inboxDir := filepath.Join(dir, "inbox")
	t.Setenv("KEPT_INBOX_DIR", inboxDir)

	// Where the test message of a notification channel goes.
	receiver := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(receiver.Close)
	investments.SetQuoteProvider(noQuotes{})
	t.Cleanup(func() { investments.SetQuoteProvider(nil) })
	t.Cleanup(func() { inbox.SetLastScan(nil) })

	if err := os.WriteFile(s.seeded, s.data.Database, 0o600); err != nil {
		t.Fatal(err)
	}
	closeSeeded := s.open(s.seeded)
	if err := db.Current().Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Values for the fields that came after the dataset: a form that does not know them has to keep them.
	if _, err := db.Exec(context.Background(), "UPDATE pension_profiles SET canton = 'BE', married = ?", true); err != nil {
		t.Fatal(err)
	}
	// A form of a released app must not lose what a newer one entered.
	cancelRentSoon(context.Background(), t, userID(t, "alice"))
	if _, err := db.Update(context.Background(), "notification_settings", db.Values{"cancel_by_days": 30}, "user_id = ?", userID(t, "alice")); err != nil {
		t.Fatal(err)
	}
	closeSeeded()
	seeded := must(os.ReadFile(s.seeded))(t)

	for _, r := range requests {
		fields := make([]string, 0, len(r.Body))
		for k := range r.Body {
			fields = append(fields, k)
		}
		slices.Sort(fields)
		t.Run(r.App+" "+r.Request+" "+strings.Join(fields, " "), func(t *testing.T) {
			s.t = t
			for _, leftover := range []string{s.work + "-wal", s.work + "-shm"} {
				_ = os.Remove(leftover)
			}
			if err := os.WriteFile(s.work, seeded, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(inboxDir); err != nil {
				t.Fatal(err)
			}
			for name, data := range s.data.Inbox {
				file := filepath.Join(inboxDir, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			inbox.SetLastScan(&s.data.LastScan)
			t.Cleanup(s.open(s.work))
			s.replay(t, r, code, receiver.URL)
		})
	}
}

func (s *server) replay(t *testing.T, r appRequest, code, receiver string) {
	method, target, _ := strings.Cut(s.fill(r.Request).(string), " ")
	path, _, _ := strings.Cut(strings.TrimPrefix(target, "pages/"), "?")
	var entity string
	var before map[string]any
	if r.Edits != nil {
		entity = s.fill(r.Edits.Entity).(string)
		before = at(t, s.page(path, r.As), entity)
	}
	var sent map[string]any
	if r.Body != nil {
		sent = s.fill(r.Body).(map[string]any)
	}
	// The webhook of the dataset is a public address; a test message must not leave the machine.
	if strings.Contains(target, "_action=testChannel") {
		_, err := notifications.SaveChannel(context.Background(), userID(t, "alice"), "webhook",
			notifications.ChannelConfig{URL: receiver}, notifications.SaveChannelOptions{})
		if err != nil {
			t.Fatal(err)
		}
	}

	res := s.call(method, target, sent, r.As)

	parsed := must(url.Parse(target))(t)
	given := slices.Collect(maps.Keys(parsed.Query()))
	if method == http.MethodPost && strings.HasPrefix(target, "pages/") {
		given = slices.AppendSeq(given, maps.Keys(sent))
	}
	for _, name := range given {
		if !strings.Contains(name, ":") && !strings.Contains(code, `"`+name+`"`) {
			t.Errorf("the server no longer reads %s", name)
		}
	}

	kind := res.Header().Get("Content-Type")
	if r.Type != "" {
		if res.Code != 200 || !strings.Contains(kind, r.Type) || res.Body.Len() == 0 {
			t.Fatalf("status %d, %s, %d bytes: %.500s", res.Code, kind, res.Body.Len(), res.Body.String())
		}
		return
	}
	text := res.Body.String()
	if res.Code != 200 {
		t.Fatalf("status %d: %.500s", res.Code, text)
	}
	var body map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatalf("%v: %.200s", err, text)
	}
	if method == http.MethodGet && strings.HasPrefix(target, "pages/") {
		if _, ok := body["data"]; !ok || len(body) != 1 {
			t.Fatalf("not a page: %.200s", text)
		}
	}
	if method == http.MethodPost && strings.HasPrefix(target, "pages/") && body["ok"] != true {
		t.Fatalf("refused: %.500s", text)
	}
	if r.Redirect != "" {
		start := s.fill(r.Redirect).(string)
		if to, _ := body["redirect"].(string); !strings.HasPrefix(to, start) {
			t.Errorf("redirect %q, want %q...", to, start)
		}
	}
	if r.Answers != nil {
		var got any = body
		if strings.HasPrefix(target, "pages/") {
			got = body["data"]
		}
		if want := s.fill(r.Answers); !includes(got, want) {
			t.Errorf("want %v in %.800s", want, text)
		}
	}
	if r.Edits != nil {
		after := at(t, s.page(path, r.As), entity)
		changed := []string{}
		for key, v := range after {
			if old, had := before[key]; key != "updatedAt" && (!had || !reflect.DeepEqual(v, old)) {
				changed = append(changed, key)
			}
		}
		want := slices.Clone(r.Edits.Changes)
		slices.Sort(want)
		slices.Sort(changed)
		if !slices.Equal(changed, want) {
			t.Errorf("changed %v, want %v", changed, want)
		}
	}
}
