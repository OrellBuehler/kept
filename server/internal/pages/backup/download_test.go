package backup

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/db"
	_ "github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func TestDownloadFlow(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(db.Config{Path: filepath.Join(t.TempDir(), "kept.db"), TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	db.Use(d)
	const password = "correct horse battery staple"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	id, err := db.Insert(ctx, "users", db.Values{"username": "alice", "password_hash": hash, "role": "admin"})
	if err != nil {
		t.Fatal(err)
	}
	admin, err := db.Value[string](ctx, "SELECT id FROM users")
	if err != nil {
		t.Fatal(err, id)
	}
	event := func(target string) *web.Event {
		u, err := url.Parse(target)
		if err != nil {
			t.Fatal(err)
		}
		return &web.Event{
			Ctx: ctx, URL: u, Method: "POST",
			Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}},
			Body:   []byte(url.Values{"adminPassword": {password}}.Encode()),
			User:   &auth.SessionUser{ID: admin, Username: "alice", Role: "admin"},
		}
	}

	answer, err := download(event("http://kept.test/admin/backup"))
	if err != nil {
		t.Fatal(err)
	}
	data, ok := answer.(web.M)
	if !ok {
		t.Fatalf("%#v", answer)
	}
	link := "http://kept.test" + data["downloadUrl"].(string)

	if res, err := head(event(link)); err != nil || res.Status != 405 || res.Header.Get("Allow") != "GET" {
		t.Fatal(res, err)
	}
	// The link still works.
	res, err := get(event(link))
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	if err := res.Stream(&body); err != nil {
		t.Fatal(err)
	}
	if res.Status != 200 || res.Header.Get("Content-Length") != strconv.Itoa(body.Len()) ||
		!strings.HasPrefix(body.String(), "SQLite format 3") ||
		!strings.HasPrefix(res.Header.Get("Content-Disposition"), `attachment; filename="kept-backup-`) {
		t.Fatal(res.Status, res.Header, body.Len())
	}
	if _, err := get(event(link)); err == nil {
		t.Fatal("the link works once")
	}
}
