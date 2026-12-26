// Package inbox imports the files of the watch folder: every user has a folder
// named after them, with a subfolder per account where the file cannot say
// which account it belongs to.
package inbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/importers"
	"github.com/OrellBuehler/kept/server/internal/imports"
	"github.com/OrellBuehler/kept/server/internal/jobs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
)

const (
	defaultIntervalSeconds = 60
	// A file modified less than this long ago is assumed to be still written.
	settle = 10 * time.Second
)

var reserved = []string{"processed", "failed", "review"}

var extensions = []string{".xml", ".csv", ".txt", ".xlsx", ".sta", ".mt940", ".940"}

// Config is the watch folder and how often it is scanned.
type Config struct {
	Dir             string `json:"dir"`
	IntervalSeconds int    `json:"intervalSeconds"`
}

// ReadConfig is nil unless KEPT_INBOX_DIR is set. Invalid values are an error.
func ReadConfig(getenv func(string) string) (*Config, error) {
	var problems []string
	dir := getenv("KEPT_INBOX_DIR")
	if dir != "" {
		if dir = js.Trim(dir); dir == "" {
			problems = append(problems, "KEPT_INBOX_DIR: Too small: expected string to have >=1 characters")
		}
	}
	interval := float64(defaultIntervalSeconds)
	if raw := getenv("KEPT_INBOX_INTERVAL"); raw != "" {
		n, err := 0.0, error(nil)
		if t := js.Trim(raw); t != "" {
			n, err = strconv.ParseFloat(t, 64)
		}
		problem := ""
		switch {
		case err != nil || math.IsNaN(n) || math.IsInf(n, 0):
			problem = "Invalid input: expected number, received NaN"
		case n != math.Trunc(n):
			problem = "Invalid input: expected int, received number"
		case n < 5:
			problem = "Too small: expected number to be >=5"
		case n > 86_400:
			problem = "Too big: expected number to be <=86400"
		}
		if problem != "" {
			problems = append(problems, "KEPT_INBOX_INTERVAL: "+problem)
		}
		interval = n
	}
	if len(problems) > 0 {
		return nil, errors.New("Invalid inbox configuration (" + strings.Join(problems, "; ") + ")")
	}
	if dir == "" {
		return nil, nil
	}
	return &Config{Dir: dir, IntervalSeconds: int(interval)}, nil
}

// UserDir is a user's folder, or "" when the username is not a safe single path segment.
func (c Config) UserDir(username string) string {
	if username == "" || username == "." || username == ".." || strings.ContainsAny(username, `/\`) {
		return ""
	}
	return filepath.Join(c.Dir, username)
}

// ScanSummary counts what one scan did with the files.
type ScanSummary struct {
	At        int64 `json:"at"`
	Imported  int   `json:"imported"`
	Review    int   `json:"review"`
	Failed    int   `json:"failed"`
	Duplicate int   `json:"duplicate"`
	Skipped   int   `json:"skipped"`
}

func (s *ScanSummary) count(outcome string) {
	switch outcome {
	case "imported":
		s.Imported++
	case "review":
		s.Review++
	case "failed":
		s.Failed++
	case "duplicate":
		s.Duplicate++
	default:
		s.Skipped++
	}
}

// rejected is a file that cannot be imported, with a reason that is safe to show.
type rejected string

func (r rejected) Error() string { return string(r) }

type candidate struct {
	path, name string
	// Account chosen by the subfolder the file was found in.
	account *ledger.AccountView
	// problem is set when the subfolder matches no (or several) accounts.
	problem string
	// The file's entry waits for review for another account and stays as it is.
	keepEntry bool
}

func (c candidate) accountID() *string {
	if c.account == nil {
		return nil
	}
	return &c.account.ID
}

type scan struct {
	userID, userDir string
	accounts        []ledger.AccountView
	now             int64
}

func (s scan) move(folder string, c candidate, sha string) (string, error) {
	dir := filepath.Join(s.userDir, folder)
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return "", err
	}
	target := time.UnixMilli(s.now).UTC().Format("20060102-150405") + "-" + sha[:8] + "-" + c.name
	return target, os.Rename(c.path, filepath.Join(dir, target))
}

func matchAccount(list []ledger.AccountView, folder string) (*ledger.AccountView, error) {
	wanted, wantedIban := js.Lower(js.Trim(folder)), iban.Normalize(folder)
	var matches []ledger.AccountView
	for _, a := range list {
		if js.Lower(js.Trim(a.Name)) == wanted || a.IBAN != nil && iban.Normalize(*a.IBAN) == wantedIban {
			matches = append(matches, a)
		}
	}
	switch len(matches) {
	case 1:
		return &matches[0], nil
	case 0:
		return nil, rejected(`No account matches the folder name "` + folder + `". Name the folder after an account or its IBAN.`)
	}
	return nil, rejected(`The folder name "` + folder + `" matches more than one account.`)
}

func accountForStatement(format string, data []byte, list []ledger.AccountView) (*ledger.AccountView, error) {
	statements, err := imports.ParseStatementFile(format, data)
	if err != nil {
		return nil, err
	}
	matched := imports.MatchStatementAccounts(statements, list)
	if len(matched) == 1 {
		return &matched[0], nil
	}
	if len(matched) > 1 {
		return nil, rejected("The file contains statements for several of your accounts. Put one account per file.")
	}
	seen, names := jsonx.Set{}, []string{}
	for _, s := range statements {
		name := "unknown"
		key := ""
		if s.AccountIban != nil {
			key = "=" + *s.AccountIban
			if *s.AccountIban != "" {
				name = iban.Mask(*s.AccountIban)
			}
		}
		if !seen.Has(key) {
			seen.Add(key)
			names = append(names, name)
		}
	}
	return nil, rejected("No account of yours has the statement's IBAN (" + strings.Join(names, ", ") + "). Add the IBAN to the account or put the file in the account's folder.")
}

// userError reports whether err says what is wrong with a file, in words for people.
func userError(err error) bool {
	var reason rejected
	var format *importers.FormatError
	expected := errs.As(err)
	return errors.As(err, &reason) || errors.As(err, &format) ||
		expected != nil && expected.Name != "AuthError" && expected.Name != "RateLimitedError"
}

// namesAccount reports whether a statement in the file names the account by its IBAN.
func namesAccount(data []byte, account *ledger.AccountView) (bool, error) {
	if account.IBAN == nil || *account.IBAN == "" {
		return false, nil
	}
	wanted := iban.Normalize(*account.IBAN)
	format, err := imports.DetectFormat(data)
	var statements []importers.NormalizedStatement
	if err == nil && imports.IsStatementFormat(format) {
		statements, err = imports.ParseStatementFile(format, data)
	}
	// The import itself reports what is wrong with the file.
	if err != nil && !userError(err) {
		return false, err
	}
	return err == nil && slices.ContainsFunc(statements, func(s importers.NormalizedStatement) bool {
		return s.AccountIban != nil && iban.Normalize(*s.AccountIban) == wanted
	}), nil
}

func (s scan) candidates() ([]candidate, error) {
	var out []candidate
	var folders []string
	read := func(dir string, account *ledger.AccountView, problem string) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			name := e.Name()
			switch {
			case strings.HasPrefix(name, "."):
			case e.IsDir() && dir == s.userDir && !slices.Contains(reserved, name):
				folders = append(folders, name)
			case e.Type().IsRegular() && slices.Contains(extensions, strings.ToLower(filepath.Ext(name))):
				out = append(out, candidate{path: filepath.Join(dir, name), name: name, account: account, problem: problem})
			}
		}
		return nil
	}
	if err := read(s.userDir, nil, ""); err != nil {
		return nil, err
	}
	for _, folder := range folders {
		account, err := matchAccount(s.accounts, folder)
		problem := ""
		if err != nil {
			problem = err.Error()
		}
		if err := read(filepath.Join(s.userDir, folder), account, problem); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// entry is what is known about a file besides its name and hash.
type entry struct {
	status         string
	reason         *string
	accountID      *string
	importID       *string
	newCount       *int
	duplicateCount *int
	reviewFile     *string
}

// save is one upsert on the unique (user, sha256) index, so concurrent writers
// cannot duplicate an entry.
func (s scan) save(ctx context.Context, c candidate, sha string, e entry) error {
	if c.keepEntry {
		return nil
	}
	now := db.Now()
	_, err := db.InsertOn(ctx, "inbox_files", db.Values{
		"user_id": s.userID, "sha256": sha, "file_name": c.name, "status": e.status, "reason": e.reason,
		"account_id": e.accountID, "import_id": e.importID, "new_count": e.newCount, "duplicate_count": e.duplicateCount,
		"review_file": e.reviewFile, "created_at": now, "updated_at": now,
	}, "ON CONFLICT (user_id, sha256) DO UPDATE SET file_name = excluded.file_name, status = excluded.status, reason = excluded.reason,"+
		" account_id = excluded.account_id, import_id = excluded.import_id, new_count = excluded.new_count,"+
		" duplicate_count = excluded.duplicate_count, review_file = excluded.review_file, updated_at = excluded.updated_at")
	return err
}

// findImport is an import of this file into the account, or into any account
// when it is nil.
func findImport(ctx context.Context, userID, sha string, accountID *string) (*string, error) {
	q, args := "SELECT id FROM imports WHERE user_id = ? AND file_sha256 = ?", []any{userID, sha}
	if accountID != nil {
		q, args = q+" AND account_id = ?", append(args, *accountID)
	}
	return db.First[string](ctx, q+" ORDER BY created_at, id LIMIT 1", args...)
}

// dropPending removes the pending upload; a confirmed import has already done so.
func dropPending(ctx context.Context, userID, pendingID string) {
	// The row is gone either way; a leftover blob is reclaimed by the orphan sweep.
	if err := imports.DeletePending(ctx, userID, pendingID); err != nil && !errs.Is(err, errs.NotFoundCode) {
		log.Printf("inbox pending cleanup failed %s", errs.Describe(err))
	}
}

func (s scan) importFile(ctx context.Context, c candidate, data []byte, sha string) (string, error) {
	if c.problem != "" {
		return "", rejected(c.problem)
	}
	format, err := imports.DetectFormat(data)
	if err != nil {
		return "", err
	}
	account := c.account
	if account == nil {
		if !imports.IsStatementFormat(format) {
			return "", rejected("Cannot tell which account this file belongs to. Put CSV and Excel files in a folder named after the account.")
		}
		if account, err = accountForStatement(format, data, s.accounts); err != nil {
			return "", err
		}
	}

	started, err := imports.StartUpload(ctx, s.userID, account.ID, &form.File{Name: c.name, Data: data})
	if err != nil {
		return "", err
	}
	pending := started.Meta.ID
	defer dropPending(ctx, s.userID, pending)
	preview, err := imports.BuildPreview(ctx, s.userID, pending, imports.PreviewOptions{})
	if err != nil {
		return "", err
	}
	review := func(reason string) (string, error) {
		// Without an entry nobody could open it; it waits for the other review.
		if c.keepEntry {
			return "skipped", nil
		}
		reviewFile, err := s.move("review", c, sha)
		if err != nil {
			return "", err
		}
		return "review", s.save(ctx, c, sha, entry{status: "review", reason: &reason, accountID: &account.ID, reviewFile: &reviewFile})
	}
	if len(preview.Errors) == 1 && preview.Errors[0] == imports.MappingRequired {
		return review("No column mapping is saved for this account yet. Review the file to map its columns.")
	}
	if len(preview.Errors) > 0 {
		return "", rejected(strings.Join(preview.Errors, " "))
	}
	if preview.AlreadyImportedAt != nil {
		if _, err := s.move("processed", c, sha); err != nil {
			return "", err
		}
		return "duplicate", s.save(ctx, c, sha, entry{status: "duplicate",
			reason: new("This exact file was already imported into the account."), accountID: &account.ID})
	}
	warnings := append([]string{}, preview.Warnings...)
	for _, w := range preview.BalanceWarnings {
		warnings = append(warnings, imports.BalanceWarningText(w))
	}
	if len(warnings) > 0 {
		return review(strings.Join(warnings, " "))
	}

	result, err := imports.ConfirmImport(ctx, s.userID, pending, imports.ConfirmOptions{})
	if err != nil {
		return "", err
	}
	bills.AutoMatchQuietly(ctx, s.userID)
	if _, err := s.move("processed", c, sha); err != nil {
		return "", err
	}
	return "imported", s.save(ctx, c, sha, entry{status: "imported", accountID: &account.ID, importID: &result.ImportID,
		newCount: &result.NewCount, duplicateCount: &result.DuplicateCount})
}

func (s scan) importOrFail(ctx context.Context, c candidate, data []byte, sha string) (string, error) {
	outcome, err := s.importFile(ctx, c, data, sha)
	switch {
	case err == nil:
		return outcome, nil
	// Transient: leave the file where it is so the next scan retries it.
	case errors.Is(err, imports.ErrPreviewStale):
		return "skipped", nil
	case userError(err):
		return s.fail(ctx, c, sha, err.Error())
	}
	log.Printf("inbox: unexpected error while importing a file: %s", errs.Describe(err))
	return s.fail(ctx, c, sha, "Unexpected error while importing; see the server log.")
}

func (s scan) fail(ctx context.Context, c candidate, sha, reason string) (string, error) {
	if err := s.save(ctx, c, sha, entry{status: "failed", reason: &reason, accountID: c.accountID()}); err != nil {
		return "", err
	}
	moved, err := s.move("failed", c, sha)
	if err != nil {
		return "", err
	}
	return "failed", os.WriteFile(filepath.Join(s.userDir, "failed", moved+".reason.txt"), []byte(reason+"\n"), 0o666)
}

type knownFile struct {
	Status     string  `db:"status"`
	ReviewFile *string `db:"review_file"`
	AccountID  *string `db:"account_id"`
}

func findEntry(ctx context.Context, userID, sha string) (*knownFile, error) {
	return db.First[knownFile](ctx, "SELECT status, review_file, account_id FROM inbox_files WHERE user_id = ? AND sha256 = ? LIMIT 1", userID, sha)
}

func modifiedMs(i fs.FileInfo) float64 { return float64(i.ModTime().UnixNano()) / 1e6 }

func (s scan) process(ctx context.Context, c candidate) (string, error) {
	before, err := os.Stat(c.path)
	if err != nil {
		return "", err
	}
	if float64(s.now)-modifiedMs(before) < float64(settle.Milliseconds()) || before.Size() == 0 {
		return "skipped", nil
	}
	if before.Size() > imports.MaxUploadBytes {
		// Hashing a huge file is pointless; identify it by name and size.
		sum := sha256.Sum256([]byte(c.name + ":" + strconv.FormatInt(before.Size(), 10)))
		return s.fail(ctx, c, hex.EncodeToString(sum[:]), "The file is larger than "+strconv.Itoa(imports.MaxUploadBytes/1024/1024)+" MB.")
	}
	data, err := os.ReadFile(c.path)
	if err != nil {
		return "", err
	}
	after, err := os.Stat(c.path)
	if err != nil {
		return "", err
	}
	if after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return "skipped", nil
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])

	known, err := findEntry(ctx, s.userID, sha)
	if err != nil {
		return "", err
	}
	// One file can cover several accounts: when it names the account whose folder
	// it is in, "already imported" is asked for that account, else for any.
	// A file whose import was undone (or went with its account) is imported
	// again, and so is one dropped again while an earlier copy waits for review.
	own := false
	if known != nil && c.account != nil {
		if own, err = namesAccount(data, c.account); err != nil {
			return "", err
		}
	}
	if known != nil && known.Status != "failed" && c.problem == "" {
		var accountID *string
		if own {
			accountID = &c.account.ID
		}
		imported, err := findImport(ctx, s.userID, sha, accountID)
		if err != nil {
			return "", err
		}
		if imported != nil {
			_, err := s.move("processed", c, sha)
			return "duplicate", err
		}
	}

	// The inbox has one entry per file. While it waits for review for one account,
	// a copy for another account it names may be imported but not replace the entry.
	c.keepEntry = (own || c.problem != "") && known != nil && known.Status == "review" &&
		!samePointer(known.AccountID, c.accountID()) && s.canStillReview(known)

	outcome, err := s.importOrFail(ctx, c, data, sha)
	if err == nil && outcome != "skipped" && known != nil && known.Status == "review" && known.ReviewFile != nil && *known.ReviewFile != "" {
		err = s.retireStaleReviewCopy(ctx, sha, *known.ReviewFile)
	}
	return outcome, err
}

func samePointer(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s scan) canStillReview(e *knownFile) bool {
	return e.ReviewFile != nil &&
		slices.ContainsFunc(s.accounts, func(a ledger.AccountView) bool { return e.AccountID != nil && a.ID == *e.AccountID }) &&
		exists(filepath.Join(s.userDir, "review", filepath.Base(*e.ReviewFile)))
}

// retireStaleReviewCopy moves the earlier copy in review/ to processed/ unless
// the new outcome still points at it.
func (s scan) retireStaleReviewCopy(ctx context.Context, sha, reviewFile string) error {
	current, err := findEntry(ctx, s.userID, sha)
	if err != nil || current != nil && current.ReviewFile != nil && *current.ReviewFile == reviewFile {
		return err
	}
	return s.reviewToProcessed(reviewFile)
}

func (s scan) reviewToProcessed(reviewFile string) error {
	from := filepath.Join(s.userDir, "review", reviewFile)
	if !exists(from) {
		return nil
	}
	to := filepath.Join(s.userDir, "processed", reviewFile)
	// The name carries the hash, so a file already there holds the same bytes.
	if exists(to) {
		return os.Remove(from)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o777); err != nil {
		return err
	}
	return os.Rename(from, to)
}

// reconcileReviews moves files that waited for review and have since been
// imported to processed/.
func (s scan) reconcileReviews(ctx context.Context) error {
	rows, err := db.All[struct {
		ID         string  `db:"id"`
		Sha256     string  `db:"sha256"`
		AccountID  *string `db:"account_id"`
		ReviewFile *string `db:"review_file"`
	}](ctx, "SELECT id, sha256, account_id, review_file FROM inbox_files WHERE user_id = ? AND status = 'review' ORDER BY created_at, id", s.userID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		imported, err := findImport(ctx, s.userID, row.Sha256, row.AccountID)
		if err != nil {
			return err
		}
		if imported == nil {
			continue
		}
		if row.ReviewFile != nil && *row.ReviewFile != "" {
			if err := s.reviewToProcessed(*row.ReviewFile); err != nil {
				return err
			}
		}
		// Only a row still in review is promoted: a scan that meanwhile recorded a
		// newer outcome for the file keeps it.
		_, err = db.Update(ctx, "inbox_files", db.Values{"status": "imported", "import_id": *imported, "reason": nil, "review_file": nil},
			"id = ? AND user_id = ? AND status = 'review'", row.ID, s.userID)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s scan) user(ctx context.Context, summary *ScanSummary) error {
	if err := os.MkdirAll(s.userDir, 0o777); err != nil {
		return err
	}
	if err := s.reconcileReviews(ctx); err != nil {
		return err
	}
	list, err := ledger.ListAccounts(ctx, s.userID, "")
	if err != nil {
		return err
	}
	s.accounts = slices.DeleteFunc(list, func(a ledger.AccountView) bool { return a.Archived })
	files, err := s.candidates()
	if err != nil {
		return err
	}
	for _, c := range files {
		outcome, err := s.process(ctx, c)
		if err != nil {
			log.Printf("inbox: could not handle a file: %s", describe(err))
			continue
		}
		summary.count(outcome)
	}
	return nil
}

// describe leaves the path, and so the file's name, out of the log.
func describe(err error) string {
	var path *fs.PathError
	var link *os.LinkError
	switch {
	case errors.As(err, &path):
		return path.Op + ": " + path.Err.Error()
	case errors.As(err, &link):
		return link.Op + ": " + link.Err.Error()
	}
	return errs.Describe(err)
}

// Scan goes through every user's folder once. A single bad file or user is
// logged and does not stop the others. now is in epoch milliseconds, the current
// time when left out.
func Scan(ctx context.Context, config Config, now ...int64) (*ScanSummary, error) {
	at := db.Now().Ms()
	if len(now) > 0 {
		at = now[0]
	}
	summary := &ScanSummary{At: at}
	users, err := db.All[struct {
		ID       string `db:"id"`
		Username string `db:"username"`
	}](ctx, "SELECT id, username FROM users ORDER BY created_at, id")
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		dir := config.UserDir(u.Username)
		if dir == "" {
			continue
		}
		if err := (scan{userID: u.ID, userDir: dir, now: at}).user(ctx, summary); err != nil {
			log.Printf("inbox: could not scan a user folder: %s", describe(err))
		}
	}
	return summary, nil
}

// Entry is a file the watch folder has dealt with.
type Entry struct {
	ID             string  `json:"id" db:"id"`
	FileName       string  `json:"fileName" db:"file_name"`
	Status         string  `json:"status" db:"status"`
	Reason         *string `json:"reason" db:"reason"`
	AccountName    *string `json:"accountName" db:"account_name"`
	NewCount       *int64  `json:"newCount" db:"new_count"`
	DuplicateCount *int64  `json:"duplicateCount" db:"duplicate_count"`
	UpdatedAt      int64   `json:"updatedAt" db:"updated_at"`
}

// ListEntries is the latest files of a user, 10 unless a limit is given.
func ListEntries(ctx context.Context, userID string, limit ...int) ([]Entry, error) {
	n := 10
	if len(limit) > 0 {
		n = limit[0]
	}
	rows, err := db.All[struct {
		ID             string     `db:"id"`
		FileName       string     `db:"file_name"`
		Status         string     `db:"status"`
		Reason         *string    `db:"reason"`
		AccountName    *string    `db:"account_name"`
		NewCount       *int64     `db:"new_count"`
		DuplicateCount *int64     `db:"duplicate_count"`
		UpdatedAt      db.Instant `db:"updated_at"`
	}](ctx, "SELECT f.id, f.file_name, f.status, f.reason, a.name AS account_name, f.new_count, f.duplicate_count, f.updated_at"+
		" FROM inbox_files f LEFT JOIN accounts a ON a.id = f.account_id WHERE f.user_id = ? ORDER BY f.updated_at DESC, f.id LIMIT ?", userID, n)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, len(rows))
	for i, r := range rows {
		out[i] = Entry{r.ID, r.FileName, r.Status, r.Reason, r.AccountName, r.NewCount, r.DuplicateCount, r.UpdatedAt.Ms()}
	}
	return out, nil
}

// StartReview turns a file waiting in review/ into a regular pending upload and
// returns where the user continues (preview, or the mapping page without a
// profile).
func StartReview(ctx context.Context, config Config, userID, username, entryID string) (string, error) {
	row, err := db.First[struct {
		knownFile
		FileName string `db:"file_name"`
	}](ctx, "SELECT file_name, status, review_file, account_id FROM inbox_files WHERE user_id = ? AND id = ? LIMIT 1", userID, entryID)
	if err != nil {
		return "", err
	}
	dir := config.UserDir(username)
	if row == nil || row.Status != "review" || row.ReviewFile == nil || *row.ReviewFile == "" || row.AccountID == nil || dir == "" {
		return "", errs.New(errs.NotFoundCode, "This file is no longer waiting for review.")
	}
	data, err := os.ReadFile(filepath.Join(dir, "review", filepath.Base(*row.ReviewFile)))
	if errors.Is(err, fs.ErrNotExist) {
		return "", errs.New(errs.NotFoundCode, "The file is no longer in the review folder.")
	}
	if err != nil {
		return "", err
	}
	started, err := imports.StartUpload(ctx, userID, *row.AccountID, &form.File{Name: row.FileName, Data: data})
	if err != nil {
		return "", err
	}
	if started.NeedsMapping {
		return "/import/" + started.Meta.ID + "/mapping", nil
	}
	return "/import/" + started.Meta.ID, nil
}

var lastScan atomic.Pointer[ScanSummary]

// SetLastScan remembers what the upload page shows as the latest scan.
func SetLastScan(s *ScanSummary) { lastScan.Store(s) }

// View is what the upload page shows of the watch folder.
type View struct {
	Enabled  bool         `json:"enabled"`
	Folder   *string      `json:"folder"`
	LastScan *ScanSummary `json:"lastScan"`
	Entries  []Entry      `json:"entries"`
}

// GetView is the watch folder of one user; config is nil when it is off.
func GetView(ctx context.Context, userID, username string, config *Config) (View, error) {
	view := View{Enabled: config != nil, LastScan: lastScan.Load(), Entries: []Entry{}}
	if config == nil {
		return view, nil
	}
	if dir := config.UserDir(username); dir != "" {
		view.Folder = &dir
	}
	var err error
	view.Entries, err = ListEntries(ctx, userID)
	return view, err
}

// Start scans the watch folder in intervals when KEPT_INBOX_DIR is set; without
// it, stop does nothing. With several instances on one PostgreSQL only one scans
// at a time, so the folder has to be shared by all of them. An invalid
// configuration is an error.
func Start() (stop func(), err error) {
	config, err := ReadConfig(os.Getenv)
	if err != nil || config == nil {
		return func() {}, err
	}
	return jobs.Ticker{
		Name: "inbox scan", Every: time.Duration(config.IntervalSeconds) * time.Second, FirstAfter: 5 * time.Second,
		Run: func(ctx context.Context) error {
			summary, err := Scan(ctx, *config)
			if err == nil {
				SetLastScan(summary)
			}
			return err
		},
	}.Start(), nil
}
