package imports_test

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/inbox"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/web"

	_ "github.com/OrellBuehler/kept/server/internal/pages/imports"
)

func TestReviewInbox(t *testing.T) {
	ctx := context.Background()
	t.Setenv("KEPT_DATA_DIR", t.TempDir())
	t.Setenv("KEPT_STORAGE_DIR", t.TempDir())
	d, err := db.Open(db.Config{Path: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	db.Use(d)
	t.Cleanup(func() { bg.Drain(5 * time.Second); db.Use(nil); d.Close() })
	user, err := auth.CreateUser(ctx, auth.NewUser{Username: "alice", Password: "correct horse battery", Role: "user"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.CreateAccount(ctx, user.ID, ledger.AccountInput{Name: "Main", Type: "checking", Currency: "CHF"}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	folder := filepath.Join(dir, "alice", "Main")
	if err := os.MkdirAll(folder, 0o777); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../../../src/lib/testing/fixtures/csv/overlap-a.csv")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "export.csv")
	if err := os.WriteFile(path, data, 0o666); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := inbox.Scan(ctx, inbox.Config{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	entries, err := inbox.ListEntries(ctx, user.ID)
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}

	review := func(entryID string) (any, error) {
		e := &web.Event{Ctx: ctx, User: &user, URL: &url.URL{Path: "/import"}, Method: "POST"}
		f := &form.Form{}
		f.Add("entryId", entryID)
		e.SetForm(f)
		return web.Pages()["(app)/import"].Actions["reviewInbox"](e)
	}

	failed := func(err error, status int) {
		t.Helper()
		var failure *web.Failure
		if !errors.As(err, &failure) || failure.Status != status {
			t.Fatalf("%v", err)
		}
	}

	t.Setenv("KEPT_INBOX_DIR", "")
	_, err = review(entries[0].ID)
	failed(err, 400)

	t.Setenv("KEPT_INBOX_DIR", dir)
	_, err = review(entries[0].ID)
	var redirect *web.RedirectTo
	if !errors.As(err, &redirect) || redirect.Status != 303 || !strings.HasPrefix(redirect.Location, "/import/") || !strings.HasSuffix(redirect.Location, "/mapping") {
		t.Fatal(err)
	}

	_, err = review("missing")
	var missing *web.HTTPError
	if !errors.As(err, &missing) || missing.Status != 404 {
		t.Fatal(err)
	}
}
