package backup

import (
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	_ "github.com/OrellBuehler/kept/server/internal/model"
)

var ctx = context.Background()

func open(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(db.Config{Path: filepath.Join(t.TempDir(), "kept.db"), TransactionTimeoutMs: 60_000})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	db.Use(d)
	if _, err := db.Insert(ctx, "users", db.Values{"username": "alice", "password_hash": "x", "role": "member"}); err != nil {
		t.Fatal(err)
	}
	return d
}

func users(t *testing.T, path string) []string {
	t.Helper()
	copied, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer copied.Close()
	var check, name string
	if err := copied.QueryRow("PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
		t.Fatal(check, err)
	}
	if err := copied.QueryRow("SELECT username FROM users").Scan(&name); err != nil {
		t.Fatal(err)
	}
	return []string{name}
}

func freeze(t *testing.T, at string) {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, at)
	if err != nil {
		t.Fatal(err)
	}
	clock.Freeze(clock.Instant(parsed.UnixMilli()))
	t.Cleanup(clock.Unfreeze)
}

func touch(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestReadConfig(t *testing.T) {
	read := func(dir, keep string) (*Config, error) {
		return ReadConfig(func(k string) string { return map[string]string{"KEPT_BACKUP_DIR": dir, "KEPT_BACKUP_KEEP": keep}[k] })
	}
	if c, err := read("", ""); c != nil || err != nil {
		t.Fatal(c, err)
	}
	if c, err := read("/b", ""); err != nil || *c != (Config{"/b", 7}) {
		t.Fatal(c, err)
	}
	if c, err := read("/b", "30"); err != nil || c.Keep != 30 {
		t.Fatal(c, err)
	}
	for _, keep := range []string{"0", "-1", "abc", "1.5", "3651"} {
		if _, err := read("/b", keep); err == nil || !strings.HasPrefix(err.Error(), "Invalid backup configuration (KEPT_BACKUP_KEEP: ") {
			t.Error(keep, err)
		}
	}
}

func TestDownload(t *testing.T) {
	d := open(t)
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	freeze(t, "2026-01-02T03:04:05Z")
	download, err := CreateDownload(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	defer download.Content.Close()
	if download.FileName != "kept-backup-20260102-030405.db" || len(names(t, temp)) != 0 {
		t.Fatal(download.FileName, names(t, temp))
	}
	data, err := io.ReadAll(download.Content)
	if err != nil || int64(len(data)) != download.Size || !strings.HasPrefix(string(data), "SQLite format 3") {
		t.Fatal(err, len(data))
	}
	path := filepath.Join(temp, "copy.db")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := users(t, path); !slices.Equal(got, []string{"alice"}) {
		t.Fatal(got)
	}
	if err := Write(ctx, d, path); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatal(err)
	}
}

func TestListAndPrune(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "kept-backup-20260101-000000.db", "kept-backup-20260103-000000.db", "kept-backup-20260102-000000.db",
		"notes.txt", "kept-backup-20260104-000000.db.partial")
	files, err := List(dir)
	if err != nil || len(files) != 3 || files[0] != (File{"kept-backup-20260103-000000.db", 1, time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC).UnixMilli()}) {
		t.Fatal(files, err)
	}
	gone, err := Prune(dir, 2)
	if err != nil || !slices.Equal(gone, []string{"kept-backup-20260101-000000.db"}) {
		t.Fatal(gone, err)
	}
	if _, err := Prune(dir, 0); err != nil {
		t.Fatal(err)
	}
	if files, _ := List(dir); len(files) != 1 {
		t.Fatal(files)
	}
	if files, err := List(filepath.Join(dir, "missing")); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

func TestRunAndDue(t *testing.T) {
	d := open(t)
	config := Config{filepath.Join(t.TempDir(), "nested", "backups"), 2}
	due := func() bool {
		v, err := Due(config.Dir)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if !due() {
		t.Fatal("due without a backup")
	}
	var name string
	for _, day := range []string{"01", "02", "03"} {
		freeze(t, "2026-01-"+day+"T00:00:00Z")
		var err error
		if name, err = Run(ctx, d, config); err != nil {
			t.Fatal(err)
		}
	}
	if got := names(t, config.Dir); !slices.Equal(got, []string{"kept-backup-20260102-000000.db", "kept-backup-20260103-000000.db"}) {
		t.Fatal(got)
	}
	users(t, filepath.Join(config.Dir, name))
	freeze(t, "2026-01-03T23:00:00Z")
	if due() {
		t.Fatal("too early")
	}
	freeze(t, "2026-01-04T00:00:00Z")
	if !due() {
		t.Fatal("due after a day")
	}
	// A failed write keeps the old backups and leaves nothing behind.
	closed := open(t)
	_ = closed.Close()
	if _, err := Run(ctx, closed, config); err == nil || len(names(t, config.Dir)) != 2 {
		t.Fatal(err, names(t, config.Dir))
	}
}

func TestScheduler(t *testing.T) {
	open(t)
	defer func(a, b time.Duration) { checkEvery, firstCheck = a, b }(checkEvery, firstCheck)
	checkEvery, firstCheck = 10*time.Millisecond, 5*time.Millisecond
	dir := t.TempDir()
	t.Setenv("KEPT_BACKUP_DIR", dir)
	stop, err := Register()
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); len(names(t, dir)) == 0 && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
	}
	time.Sleep(60 * time.Millisecond)
	stop()
	bg.Drain(time.Second)
	if got := names(t, dir); len(got) != 1 || !filePattern.MatchString(got[0]) {
		t.Fatal(got)
	}
}
