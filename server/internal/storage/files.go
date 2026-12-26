package storage

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
)

const (
	tmpMarker = ".kept-tmp-"
	// A temporary file this old is the leftover of a crashed write.
	staleTempMs = 60 * 60 * 1000
)

// Files keeps blobs as files below one directory: key "a/b" is <root>/a/b.
// New files are owner-only. Symlinks below the root are not resolved, so
// nobody may create any.
type Files struct{ root string }

func NewFiles(root string) *Files { return &Files{root} }

func missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

func (f *Files) path(key string) (string, error) {
	if err := checkKey(key); err != nil {
		return "", err
	}
	return filepath.Join(f.root, filepath.FromSlash(key)), nil
}

func (f *Files) Put(_ context.Context, key string, data []byte, _ string) error {
	path, err := f.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + tmpMarker + db.ID()
	err = func() error {
		h, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, err = h.Write(data)
		if err := errors.Join(err, h.Close()); err != nil {
			return err
		}
		return os.Rename(tmp, path)
	}()
	if err != nil {
		if rm := os.Remove(tmp); rm != nil && !missing(rm) {
			// The write error is the one the caller needs; the leftover is swept at startup.
			log.Printf("could not remove temporary blob file: %s", errs.Describe(rm))
		}
	}
	return err
}

func (f *Files) Get(_ context.Context, key string) ([]byte, error) {
	path, err := f.path(key)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if missing(err) || errors.Is(err, syscall.EISDIR) {
		return nil, nil
	}
	if b == nil && err == nil {
		b = []byte{}
	}
	return b, err
}

func (f *Files) Has(_ context.Context, key string) (bool, error) {
	path, err := f.path(key)
	if err != nil {
		return false, err
	}
	s, err := os.Stat(path)
	if missing(err) {
		return false, nil
	}
	return err == nil && s.Mode().IsRegular(), err
}

func (f *Files) Delete(_ context.Context, key string) error {
	path, err := f.path(key)
	if err != nil {
		return err
	}
	// A directory at the key is not a blob and stays, empty or not.
	if s, err := os.Lstat(path); err == nil && s.IsDir() {
		return &fs.PathError{Op: "remove", Path: path, Err: syscall.EISDIR}
	}
	if err := os.Remove(path); err != nil && !missing(err) {
		return err
	}
	return nil
}

func (f *Files) List(_ context.Context, prefix string) ([]Info, error) {
	if err := checkPrefix(prefix); err != nil {
		return nil, err
	}
	return f.walk(prefix, false)
}

func (f *Files) walk(prefix string, temporary bool) ([]Info, error) {
	out := []Info{}
	dir := ""
	if i := strings.LastIndexByte(prefix, '/'); i >= 0 {
		dir = prefix[:i]
	}
	// The trailing separator follows a directory that is itself a symlink.
	start := filepath.Join(f.root, filepath.FromSlash(dir)) + string(filepath.Separator)
	err := filepath.WalkDir(start, func(path string, d fs.DirEntry, err error) error {
		if missing(err) {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(f.root, path)
		if err != nil {
			return err
		}
		key := filepath.ToSlash(rel)
		if d.IsDir() {
			if at := key + "/"; key != "." && !strings.HasPrefix(at, prefix) && !strings.HasPrefix(prefix, at) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasPrefix(key, prefix) || strings.Contains(d.Name(), tmpMarker) != temporary {
			return nil
		}
		s, err := d.Info()
		if missing(err) {
			return nil
		}
		if err != nil {
			return err
		}
		out = append(out, Info{key, s.Size(), s.ModTime().UnixMilli()})
		return nil
	})
	slices.SortFunc(out, func(a, b Info) int { return strings.Compare(a.Key, b.Key) })
	return out, err
}

// SweepStaleTemp removes the leftovers of crashed writes and returns how many.
// Startup housekeeping; a bucket has none.
func SweepStaleTemp() (int, error) {
	s, err := Get()
	if err != nil {
		return 0, err
	}
	f, ok := s.(*Files)
	if !ok {
		return 0, nil
	}
	list, err := f.walk("", true)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, i := range list {
		if clock.Now().Ms()-i.ModifiedAt < staleTempMs {
			continue
		}
		if err := os.Remove(filepath.Join(f.root, filepath.FromSlash(i.Key))); err != nil && !missing(err) {
			return n, err
		}
		n++
	}
	return n, nil
}
