package inbox

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/imports"
	"github.com/OrellBuehler/kept/server/internal/ledger"
)

const csvProfile = `{"amountMode":"single","dateFormat":"YYYY-MM-DD","decimalSeparator":".",` +
	`"columns":{"bookingDate":"Date","amount":"Amount","currency":"Currency","counterpartyName":"Counterparty","description":"Description"}}`

var now = time.Date(2025, 1, 15, 12, 0, 0, 0, time.UTC)

type env struct {
	t       *testing.T
	ctx     context.Context
	config  Config
	user    auth.SessionUser
	account *ledger.AccountView
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../../src/lib/testing/fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// statementIban is the example IBAN the statement fixtures are about.
func statementIban(t *testing.T) string {
	t.Helper()
	statements, err := imports.ParseStatementFile("camt053", fixture(t, "camt053/overlap-a.xml"))
	if err != nil {
		t.Fatal(err)
	}
	return *statements[0].AccountIban
}

func setup(t *testing.T) env {
	t.Helper()
	t.Setenv("KEPT_DATA_DIR", t.TempDir())
	t.Setenv("KEPT_STORAGE_DIR", t.TempDir())
	d, err := db.Open(db.Config{Path: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	db.Use(d)
	t.Cleanup(func() { bg.Drain(5 * time.Second); db.Use(nil); d.Close() })
	e := env{t: t, ctx: context.Background(), config: Config{Dir: t.TempDir(), IntervalSeconds: 60}}
	if e.user, err = auth.CreateUser(e.ctx, auth.NewUser{Username: "alice", Password: "correct horse battery", Role: "user"}, nil); err != nil {
		t.Fatal(err)
	}
	e.account = e.addAccount("Main", new(statementIban(t)))
	return e
}

func (e env) addAccount(name string, iban *string) *ledger.AccountView {
	e.t.Helper()
	a, err := ledger.CreateAccount(e.ctx, e.user.ID, ledger.AccountInput{Name: name, Type: "checking", Currency: "CHF", IBAN: iban})
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

func (e env) drop(folder, name string, data []byte, age ...time.Duration) string {
	e.t.Helper()
	dir := filepath.Join(e.config.Dir, "alice", folder)
	if err := os.MkdirAll(dir, 0o777); err != nil {
		e.t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o666); err != nil {
		e.t.Fatal(err)
	}
	at := now.Add(-time.Minute)
	if len(age) > 0 {
		at = now.Add(-age[0])
	}
	if err := os.Chtimes(path, at, at); err != nil {
		e.t.Fatal(err)
	}
	return path
}

func (e env) scan(want ScanSummary) {
	e.t.Helper()
	got, err := Scan(e.ctx, e.config, now.UnixMilli())
	if err != nil {
		e.t.Fatal(err)
	}
	want.At = now.UnixMilli()
	if *got != want {
		e.t.Fatalf("scan = %+v, want %+v", *got, want)
	}
}

func (e env) names(folder string) []string {
	entries, _ := os.ReadDir(filepath.Join(e.config.Dir, "alice", folder))
	var out []string
	for _, f := range entries {
		out = append(out, f.Name())
	}
	return out
}

func (e env) entries() []Entry {
	e.t.Helper()
	out, err := ListEntries(e.ctx, e.user.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e env) transactions(accountID string) int64 {
	e.t.Helper()
	n, err := db.Value[int64](e.ctx, "SELECT count(*) FROM transactions WHERE account_id = ?", accountID)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestReadConfig(t *testing.T) {
	read := func(vars map[string]string) (*Config, error) {
		return ReadConfig(func(k string) string { return vars[k] })
	}
	if c, err := read(nil); c != nil || err != nil {
		t.Fatal(c, err)
	}
	if c, err := read(map[string]string{"KEPT_INBOX_DIR": " /data/inbox "}); err != nil || *c != (Config{"/data/inbox", 60}) {
		t.Fatal(c, err)
	}
	for interval, message := range map[string]string{
		"1":     "Too small: expected number to be >=5",
		"90000": "Too big: expected number to be <=86400",
		"7.5":   "Invalid input: expected int, received number",
		"soon":  "Invalid input: expected number, received NaN",
	} {
		_, err := read(map[string]string{"KEPT_INBOX_DIR": "/x", "KEPT_INBOX_INTERVAL": interval})
		if err == nil || err.Error() != "Invalid inbox configuration (KEPT_INBOX_INTERVAL: "+message+")" {
			t.Fatal(interval, err)
		}
	}
	for _, name := range []string{"", ".", "..", "a/b", `a\b`} {
		if dir := (Config{Dir: "/x"}).UserDir(name); dir != "" {
			t.Fatal(name, dir)
		}
	}
}

func TestImportDuplicateAndOverlap(t *testing.T) {
	e := setup(t)
	e.drop("", "a.xml", fixture(t, "camt053/overlap-a.xml"))
	e.drop("", "x.xml.part", []byte("partial"))
	e.drop("", ".hidden.xml", []byte("hidden"))
	e.scan(ScanSummary{Imported: 1})
	first := e.transactions(e.account.ID)
	moved := e.names("processed")
	if first == 0 || len(moved) != 1 || !strings.HasPrefix(moved[0], "20250115-120000-") || !strings.HasSuffix(moved[0], "-a.xml") {
		t.Fatal(first, moved)
	}
	if got := e.entries(); got[0].Status != "imported" || *got[0].NewCount != first || *got[0].AccountName != "Main" {
		t.Fatalf("%+v", got[0])
	}
	e.drop("", "copy.xml", fixture(t, "camt053/overlap-a.xml"))
	e.scan(ScanSummary{Duplicate: 1})
	e.drop("", "b.xml", fixture(t, "camt053/overlap-b.xml"))
	e.scan(ScanSummary{Imported: 1})
	if got := e.entries(); len(got) != 2 || e.transactions(e.account.ID) != first+*got[0].NewCount || *got[0].DuplicateCount == 0 {
		t.Fatalf("%+v", got)
	}
}

func TestUnfinishedAndOversized(t *testing.T) {
	e := setup(t)
	path := e.drop("", "fresh.xml", fixture(t, "camt053/overlap-a.xml"), 9*time.Second)
	e.drop("", "empty.xml", nil)
	e.scan(ScanSummary{Skipped: 2})
	os.Remove(path)
	e.drop("", "huge.csv", make([]byte, imports.MaxUploadBytes+1))
	e.scan(ScanSummary{Skipped: 1, Failed: 1})
	if got := e.entries(); !strings.HasPrefix(*got[0].Reason, "The file is larger than ") {
		t.Fatal(*got[0].Reason)
	}
}

func TestFailures(t *testing.T) {
	e := setup(t)
	e.drop("", "a.csv", fixture(t, "csv/overlap-a.csv"))
	e.drop("nonexistent", "b.csv", fixture(t, "csv/overlap-b.csv"))
	e.scan(ScanSummary{Failed: 2})
	reasons := map[string]string{}
	for _, entry := range e.entries() {
		reasons[entry.FileName] = *entry.Reason
	}
	if !strings.HasPrefix(reasons["a.csv"], "Cannot tell which account") || !strings.HasPrefix(reasons["b.csv"], `No account matches the folder name "nonexistent".`) {
		t.Fatal(reasons)
	}
	var written int
	for _, name := range e.names("failed") {
		if strings.HasSuffix(name, ".reason.txt") {
			text, _ := os.ReadFile(filepath.Join(e.config.Dir, "alice", "failed", name))
			if !strings.HasSuffix(string(text), ".\n") {
				t.Fatal(string(text))
			}
			written++
		}
	}
	if written != 2 {
		t.Fatal(e.names("failed"))
	}
}

func TestUnknownStatementAccount(t *testing.T) {
	e := setup(t)
	if _, err := db.Exec(e.ctx, "UPDATE accounts SET iban = NULL"); err != nil {
		t.Fatal(err)
	}
	e.drop("", "stmt.xml", fixture(t, "camt053/overlap-a.xml"))
	e.scan(ScanSummary{Failed: 1})
	if got := e.entries(); !strings.HasPrefix(*got[0].Reason, "No account of yours has the statement's IBAN (") {
		t.Fatal(*got[0].Reason)
	}
}

func TestMappingReview(t *testing.T) {
	e := setup(t)
	e.drop("main", "export.csv", fixture(t, "csv/overlap-a.csv"))
	e.scan(ScanSummary{Review: 1})
	entry := e.entries()[0]
	if entry.Status != "review" || !strings.HasPrefix(*entry.Reason, "No column mapping") || len(e.names("review")) != 1 || e.transactions(e.account.ID) != 0 {
		t.Fatalf("%+v", entry)
	}
	// Dropped again while it waits: one copy stays in review.
	e.drop("Main", "again.csv", fixture(t, "csv/overlap-a.csv"))
	e.scan(ScanSummary{Review: 1})
	if len(e.names("review")) != 1 || len(e.entries()) != 1 {
		t.Fatal(e.names("review"), e.entries())
	}
	target, err := StartReview(e.ctx, e.config, e.user.ID, "alice", entry.ID)
	if err != nil || !strings.HasSuffix(target, "/mapping") {
		t.Fatal(target, err)
	}
	if _, err := StartReview(e.ctx, e.config, "someone-else", "alice", entry.ID); err == nil || err.Error() != "This file is no longer waiting for review." {
		t.Fatal(err)
	}

	if _, err := imports.SaveCsvProfile(e.ctx, e.user.ID, e.account.ID, "Simple", []byte(csvProfile)); err != nil {
		t.Fatal(err)
	}
	if _, err := imports.ConfirmImport(e.ctx, e.user.ID, strings.Split(target, "/")[2], imports.ConfirmOptions{}); err != nil {
		t.Fatal(err)
	}
	e.scan(ScanSummary{})
	if got := e.entries()[0]; got.Status != "imported" || got.Reason != nil || len(e.names("review")) != 0 || len(e.names("processed")) != 2 {
		t.Fatalf("%+v %v %v", got, e.names("review"), e.names("processed"))
	}
	if _, err := StartReview(e.ctx, e.config, e.user.ID, "alice", entry.ID); err == nil {
		t.Fatal("still reviewable")
	}
}

func TestProfileAndUndoneImport(t *testing.T) {
	e := setup(t)
	if _, err := imports.SaveCsvProfile(e.ctx, e.user.ID, e.account.ID, "Simple", []byte(csvProfile)); err != nil {
		t.Fatal(err)
	}
	e.drop("main", "export.csv", fixture(t, "csv/overlap-a.csv"))
	e.scan(ScanSummary{Imported: 1})
	id, err := db.Value[string](e.ctx, "SELECT id FROM imports")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := imports.UndoImport(e.ctx, e.user.ID, id, e.account.ID); err != nil {
		t.Fatal(err)
	}
	e.drop("main", "export.csv", fixture(t, "csv/overlap-a.csv"))
	e.scan(ScanSummary{Imported: 1})
}

func TestViewAndStart(t *testing.T) {
	e := setup(t)
	view, err := GetView(e.ctx, e.user.ID, "alice", nil)
	if err != nil || view.Enabled || view.Folder != nil || view.Entries == nil {
		t.Fatalf("%+v %v", view, err)
	}
	view, err = GetView(e.ctx, e.user.ID, "alice", &e.config)
	if err != nil || !view.Enabled || *view.Folder != filepath.Join(e.config.Dir, "alice") {
		t.Fatalf("%+v %v", view, err)
	}
	t.Setenv("KEPT_INBOX_DIR", e.config.Dir)
	t.Setenv("KEPT_INBOX_INTERVAL", "1")
	if _, err := Start(); err == nil {
		t.Fatal("invalid interval accepted")
	}
	t.Setenv("KEPT_INBOX_INTERVAL", "")
	stop, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	stop()
}
