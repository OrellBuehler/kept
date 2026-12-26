// Package backup writes copies of the SQLite database: scheduled ones into a
// directory and one for an administrator to download.
package backup

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/jobs"
	"github.com/OrellBuehler/kept/server/internal/js"
)

const defaultKeep = 7

var filePattern = regexp.MustCompile(`^kept-backup-([0-9]{8}-[0-9]{6})\.db$`)

type Config struct {
	Dir  string `json:"dir"`
	Keep int    `json:"keep"`
}

// ReadConfig: scheduled backups are off (nil) unless KEPT_BACKUP_DIR is set.
// Invalid values are an error.
func ReadConfig(env func(string) string) (*Config, error) {
	var problems []string
	raw := env("KEPT_BACKUP_DIR")
	dir := js.Trim(raw)
	if raw != "" && dir == "" {
		problems = append(problems, "KEPT_BACKUP_DIR: Too small: expected string to have >=1 characters")
	}
	keep := defaultKeep
	if raw := env("KEPT_BACKUP_KEEP"); raw != "" {
		text := js.Trim(raw)
		n, err := strconv.ParseFloat(text, 64)
		if text == "" {
			n, err = 0, nil
		}
		switch {
		case err != nil || math.IsNaN(n):
			problems = append(problems, "KEPT_BACKUP_KEEP: Invalid input: expected number, received NaN")
		case math.IsInf(n, 0):
			problems = append(problems, "KEPT_BACKUP_KEEP: Invalid input: expected number, received number")
		case n != math.Trunc(n):
			problems = append(problems, "KEPT_BACKUP_KEEP: Invalid input: expected int, received number")
		case n < 1:
			problems = append(problems, "KEPT_BACKUP_KEEP: Too small: expected number to be >=1")
		case n > 3650:
			problems = append(problems, "KEPT_BACKUP_KEEP: Too big: expected number to be <=3650")
		default:
			keep = int(n)
		}
	}
	if len(problems) > 0 {
		return nil, errors.New("Invalid backup configuration (" + strings.Join(problems, "; ") + ")")
	}
	if dir == "" {
		return nil, nil
	}
	return &Config{dir, keep}, nil
}

// FileName is `kept-backup-YYYYMMDD-HHMMSS.db`, in UTC so names sort chronologically.
func FileName(at clock.Instant) string {
	return "kept-backup-" + at.Time().UTC().Format("20060102-150405") + ".db"
}

// Write puts a consistent, defragmented copy of the live database at path,
// which must not exist.
func Write(ctx context.Context, d *db.DB, path string) error {
	if db.InTx(ctx) {
		return errors.New("a backup cannot be written inside a transaction")
	}
	if _, err := os.Stat(path); err == nil {
		return errors.New("Backup target already exists")
	}
	_, err := d.Raw().ExecContext(ctx, "VACUUM INTO ?", path)
	return err
}

type Download struct {
	FileName string
	Size     int64
	// Content is the copy; the caller closes it.
	Content io.ReadCloser
}

// CreateDownload backs up into a private temporary directory, which is removed
// before this returns: the open file lives on until it is closed.
func CreateDownload(ctx context.Context, d *db.DB) (*Download, error) {
	dir, err := os.MkdirTemp("", "kept-backup-")
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			log.Printf("could not remove a temporary backup: %s", errs.Describe(err))
		}
	}()
	name := FileName(clock.Now())
	path := filepath.Join(dir, name)
	if err := Write(ctx, d, path); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return &Download{name, info.Size(), f}, nil
}

type File struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	// CreatedAt is the instant in the file name.
	CreatedAt int64 `json:"createdAt"`
}

// List returns the backups in dir, newest first. Unrelated files are ignored.
func List(dir string) ([]File, error) {
	out := []File{}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		m := filePattern.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		part := func(from, to int) int {
			n, _ := strconv.Atoi(m[1][from:to])
			return n
		}
		info, err := os.Stat(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		at := time.Date(part(0, 4), time.Month(part(4, 6)), part(6, 8), part(9, 11), part(11, 13), part(13, 15), 0, time.UTC)
		out = append(out, File{e.Name(), info.Size(), at.UnixMilli()})
	}
	slices.SortStableFunc(out, func(a, b File) int { return int(b.CreatedAt - a.CreatedAt) })
	return out, nil
}

// Prune deletes all but the newest keep backups (at least one stays) and
// returns the deleted names.
func Prune(dir string, keep int) ([]string, error) {
	files, err := List(dir)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, f := range files[min(max(keep, 1), len(files)):] {
		if err := os.Remove(filepath.Join(dir, f.Name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return names, err
		}
		names = append(names, f.Name)
	}
	return names, nil
}

// Run writes a backup into the directory, by way of a partial file so a crash
// never leaves a broken backup, then prunes. It returns the file's name.
func Run(ctx context.Context, d *db.DB, c Config) (string, error) {
	if err := os.MkdirAll(c.Dir, 0o777); err != nil {
		return "", err
	}
	name := FileName(clock.Now())
	partial := filepath.Join(c.Dir, name+".partial")
	if err := os.Remove(partial); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	err := Write(ctx, d, partial)
	if err == nil {
		err = os.Rename(partial, filepath.Join(c.Dir, name))
	}
	if err != nil {
		if rm := os.Remove(partial); rm != nil && !errors.Is(rm, fs.ErrNotExist) {
			log.Printf("could not remove a partial backup: %s", errs.Describe(rm))
		}
		return "", err
	}
	_, err = Prune(c.Dir, c.Keep)
	return name, err
}

// Due: the newest backup is a day old, or there is none.
func Due(dir string) (bool, error) {
	files, err := List(dir)
	if err != nil || len(files) == 0 {
		return err == nil, err
	}
	return clock.Now().Ms()-files[0].CreatedAt >= (24 * time.Hour).Milliseconds(), nil
}

var (
	checkEvery = time.Hour
	firstCheck = time.Minute
)

// schedule checks hourly and writes a backup when one is due.
func schedule(c Config) func() {
	return jobs.Ticker{Name: "backup", Every: checkEvery, FirstAfter: firstCheck, Run: func(ctx context.Context) error {
		due, err := Due(c.Dir)
		if err == nil && due {
			_, err = Run(ctx, db.Current(), c)
		}
		if err != nil {
			log.Printf("scheduled backup failed %s", errs.Describe(err))
		}
		return nil
	}}.Start()
}

// Register starts the daily backups when KEPT_BACKUP_DIR is set; the result
// stops them (a backup already running finishes). Called once at startup.
func Register() (stop func(), err error) {
	c, err := ReadConfig(os.Getenv)
	if err != nil || c == nil {
		return func() {}, err
	}
	if db.IsPostgres() {
		// Backups copy the SQLite file; PostgreSQL is backed up with pg_dump or snapshots.
		log.Print("KEPT_BACKUP_DIR is ignored with PostgreSQL: back the database up with pg_dump or a managed snapshot")
		return func() {}, nil
	}
	return schedule(*c), nil
}
