package storage_test

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/storage"
)

var ctx = context.Background()

func put(t *testing.T, s storage.Store, key, data string) {
	t.Helper()
	if err := s.Put(ctx, key, []byte(data), ""); err != nil {
		t.Fatalf("put %q: %v", key, err)
	}
}

func get(t *testing.T, s storage.Store, key string) []byte {
	t.Helper()
	b, err := s.Get(ctx, key)
	if err != nil {
		t.Fatalf("get %q: %v", key, err)
	}
	return b
}

func has(t *testing.T, s storage.Store, key string) bool {
	t.Helper()
	ok, err := s.Has(ctx, key)
	if err != nil {
		t.Fatalf("has %q: %v", key, err)
	}
	return ok
}

func list(t *testing.T, s storage.Store, prefix string) []storage.Info {
	t.Helper()
	out, err := s.List(ctx, prefix)
	if err != nil {
		t.Fatalf("list %q: %v", prefix, err)
	}
	return out
}

func keys(t *testing.T, s storage.Store, prefix string) string {
	t.Helper()
	out := []string{}
	for _, i := range list(t, s, prefix) {
		out = append(out, i.Key)
	}
	return strings.Join(out, " ")
}

// contract is the behaviour every Store has.
func contract(t *testing.T, make func(t *testing.T) storage.Store) {
	t.Run("reads back binary bytes", func(t *testing.T) {
		s := make(t)
		all := []byte{}
		for i := range 256 {
			all = append(all, byte(i))
		}
		if err := s.Put(ctx, "documents/u1/a", all, "application/pdf"); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(get(t, s, "documents/u1/a"), all) || !has(t, s, "documents/u1/a") {
			t.Fatal("differs")
		}
	})
	t.Run("missing", func(t *testing.T) {
		s := make(t)
		if get(t, s, "documents/u1/none") != nil || has(t, s, "documents/u1/none") {
			t.Fatal("found")
		}
		put(t, s, "documents/u1/a", "x")
		if get(t, s, "documents/u1/a/deeper") != nil || has(t, s, "documents/u1") {
			t.Fatal("found")
		}
	})
	t.Run("empty and overwritten", func(t *testing.T) {
		s := make(t)
		put(t, s, "k", "")
		if b := get(t, s, "k"); b == nil || len(b) != 0 || !has(t, s, "k") {
			t.Fatalf("%v", b)
		}
		put(t, s, "k", "one")
		put(t, s, "k", "two!")
		if string(get(t, s, "k")) != "two!" || list(t, s, "k")[0].Size != 4 {
			t.Fatal("not overwritten")
		}
	})
	t.Run("does not alias", func(t *testing.T) {
		s := make(t)
		in := []byte("abc")
		if err := s.Put(ctx, "k", in, ""); err != nil {
			t.Fatal(err)
		}
		in[0] = 0
		out := get(t, s, "k")
		out[1] = 0
		if string(get(t, s, "k")) != "abc" {
			t.Fatal("aliased")
		}
	})
	t.Run("deletes idempotently", func(t *testing.T) {
		s := make(t)
		put(t, s, "a/b", "x")
		put(t, s, "a/c", "x")
		for _, k := range []string{"a/b", "a/b", "never/existed"} {
			if err := s.Delete(ctx, k); err != nil {
				t.Fatal(err)
			}
		}
		if has(t, s, "a/b") || get(t, s, "a/b") != nil || keys(t, s, "a/") != "a/c" {
			t.Fatal("still there")
		}
	})
	t.Run("lists by prefix", func(t *testing.T) {
		s := make(t)
		before := time.Now().Add(-5 * time.Second).UnixMilli()
		put(t, s, "documents/u1/b", "12345")
		put(t, s, "documents/u1/a", "1")
		put(t, s, "documents/u2/a", "12")
		put(t, s, "pending/u1/x", "z")
		put(t, s, "documents-other/x", "z")
		for prefix, want := range map[string]string{
			"documents/":     "documents/u1/a documents/u1/b documents/u2/a",
			"documents/u1/":  "documents/u1/a documents/u1/b",
			"documents/u1/a": "documents/u1/a",
			"documents":      "documents-other/x documents/u1/a documents/u1/b documents/u2/a",
			"documents/u3/":  "",
		} {
			if got := keys(t, s, prefix); got != want {
				t.Errorf("%q: %q", prefix, got)
			}
		}
		if len(list(t, s, "")) != 5 {
			t.Error("not everything")
		}
		infos := list(t, s, "documents/u1/")
		if infos[0].Size != 1 || infos[1].Size != 5 {
			t.Errorf("%v", infos)
		}
		for _, i := range infos {
			if i.ModifiedAt <= before || i.ModifiedAt > time.Now().UnixMilli()+1000 {
				t.Errorf("modified at %d", i.ModifiedAt)
			}
		}
	})
	t.Run("sorts by UTF-8 bytes", func(t *testing.T) {
		s := make(t)
		for _, k := range []string{"n/\U0001F600", "n/\uFFFD", "n/a", "n/b c+d(1)!"} {
			put(t, s, k, "x")
		}
		if got := keys(t, s, "n/"); got != "n/a n/b c+d(1)! n/\uFFFD n/\U0001F600" {
			t.Errorf("%q", got)
		}
		if string(get(t, s, "n/b c+d(1)!")) != "x" {
			t.Error("lost")
		}
	})
	t.Run("rejects keys that could escape", func(t *testing.T) {
		s := make(t)
		for _, bad := range []string{"", "/abs", "../x", "a/../../x", "a/./b", "a//b", "a/", `a\b`, "a\x00b"} {
			err := s.Put(ctx, bad, []byte("x"), "")
			_, getErr := s.Get(ctx, bad)
			_, hasErr := s.Has(ctx, bad)
			if err == nil || err.Error() != "Invalid storage key" || getErr == nil || hasErr == nil || s.Delete(ctx, bad) == nil {
				t.Errorf("%q accepted", bad)
			}
		}
		if _, err := s.List(ctx, "../"); err == nil {
			t.Error("prefix accepted")
		}
	})
}

func s3Store(t *testing.T, c storage.S3Config) (storage.Store, *fakeS3) {
	t.Helper()
	fake := newFakeS3()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	c.Bucket, c.Region, c.Endpoint = fakeBucket, "us-east-1", server.URL
	if c.AccessKeyID == "" {
		c.AccessKeyID, c.SecretAccessKey = fakeKey, fakeSecret
	}
	return storage.New(storage.Config{S3: &c}), fake
}

func TestContract(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		contract(t, func(*testing.T) storage.Store { return storage.NewMemory() })
	})
	t.Run("files", func(t *testing.T) {
		contract(t, func(t *testing.T) storage.Store { return storage.NewFiles(t.TempDir()) })
	})
	t.Run("s3", func(t *testing.T) {
		contract(t, func(t *testing.T) storage.Store {
			s, _ := s3Store(t, storage.S3Config{})
			return s
		})
	})
	t.Run("s3 with a prefix", func(t *testing.T) {
		contract(t, func(t *testing.T) storage.Store {
			s, _ := s3Store(t, storage.S3Config{Prefix: "kept/prod"})
			return s
		})
	})
}

func TestS3Layout(t *testing.T) {
	s, fake := s3Store(t, storage.S3Config{Prefix: "kept/prod"})
	put(t, s, "documents/u1/a", "x")
	if fake.types["kept/prod/documents/u1/a"] != "application/octet-stream" {
		t.Fatalf("%v", fake.types)
	}
	if err := s.Put(ctx, "documents/u1/b", nil, "application/pdf"); err != nil || fake.types["kept/prod/documents/u1/b"] != "application/pdf" {
		t.Fatal(err, fake.types)
	}
	fake.objects["kept/prod/documents/folder/"] = nil
	fake.objects["elsewhere/x"] = nil
	if got := keys(t, s, ""); got != "documents/u1/a documents/u1/b" {
		t.Fatal(got)
	}
}

func TestS3Pages(t *testing.T) {
	s, fake := s3Store(t, storage.S3Config{})
	for i := range 2100 {
		fake.objects["many/"+string([]byte{byte('a' + i/676), byte('a' + i/26%26), byte('a' + i%26)})] = []byte("x")
	}
	if n := len(list(t, s, "many/")); n != 2100 || fake.pages != 3 {
		t.Fatalf("%d keys in %d pages", n, fake.pages)
	}
}

func TestS3VirtualHosted(t *testing.T) {
	fake := newFakeS3()
	server := httptest.NewServer(fake)
	defer server.Close()
	// The bucket's host name does not resolve; send it to the fake.
	transport := http.DefaultTransport.(*http.Transport)
	dial := transport.DialContext
	transport.DialContext = func(c context.Context, network, _ string) (net.Conn, error) {
		return dial(c, network, server.Listener.Addr().String())
	}
	defer func() { transport.DialContext = dial; transport.CloseIdleConnections() }()
	s := storage.New(storage.Config{S3: &storage.S3Config{Bucket: fakeBucket, Region: "us-east-1", Endpoint: "http://s3.invalid",
		AccessKeyID: fakeKey, SecretAccessKey: fakeSecret, VirtualHosted: true}})
	put(t, s, "a/b", "x")
	if string(get(t, s, "a/b")) != "x" || keys(t, s, "") != "a/b" || fake.objects["a/b"] == nil {
		t.Fatal("not under the key alone")
	}
}

func TestS3Errors(t *testing.T) {
	s, fake := s3Store(t, storage.S3Config{})
	fake.fail, fake.status = "AccessDenied", 403
	_, getErr := s.Get(ctx, "documents/u1/secret-name")
	_, hasErr := s.Has(ctx, "k")
	_, listErr := s.List(ctx, "")
	for _, err := range []error{getErr, hasErr, listErr, s.Delete(ctx, "k"), s.Put(ctx, "documents/u1/secret-name", nil, "")} {
		if err == nil || !strings.HasPrefix(err.Error(), "S3 ") {
			t.Fatalf("%v", err)
		}
		for _, needle := range []string{fakeSecret, fakeKey, "secret-name", "127.0.0.1", fakeBucket} {
			if strings.Contains(err.Error(), needle) {
				t.Errorf("%v names %s", err, needle)
			}
		}
	}
	if getErr.Error() != "S3 get failed (AccessDenied)" {
		t.Error(getErr)
	}
	wrong, _ := s3Store(t, storage.S3Config{AccessKeyID: fakeKey, SecretAccessKey: "other"})
	if err := wrong.Put(ctx, "k", nil, ""); err == nil || err.Error() != "S3 put failed (SignatureDoesNotMatch)" {
		t.Fatal(err)
	}
}

// Files written before stay where they are, also below a data directory that is a link.
func TestFilesLayout(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "data")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(real, "documents", "u1"), 0o700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(real, "documents", "u1", "id1")
	if err := os.WriteFile(old, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(old, at, at); err != nil {
		t.Fatal(err)
	}
	s := storage.NewFiles(link)
	want := []storage.Info{{Key: "documents/u1/id1", Size: 1, ModifiedAt: at.UnixMilli()}}
	for _, prefix := range []string{"", "documents/", "documents/u1/"} {
		if got := list(t, s, prefix); !slices.Equal(got, want) {
			t.Errorf("%q: %v", prefix, got)
		}
	}
	put(t, s, "documents/u2/id2", "y")
	for path, mode := range map[string]os.FileMode{"documents/u2/id2": 0o600, "documents/u2": 0o700} {
		if info, err := os.Stat(filepath.Join(real, path)); err != nil || info.Mode().Perm() != mode {
			t.Error(path, info, err)
		}
	}
	// In-flight writes are not listed, and a failed write leaves none behind.
	if err := os.WriteFile(filepath.Join(real, "documents/u2/id2.kept-tmp-1"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := keys(t, s, "documents/u2/"); got != "documents/u2/id2" {
		t.Error(got)
	}
	if err := s.Put(ctx, "documents/u1", []byte("z"), ""); err == nil {
		t.Fatal("wrote over a directory")
	}
	if entries, _ := os.ReadDir(filepath.Join(real, "documents")); len(entries) != 2 {
		t.Errorf("%v", entries)
	}
	if s.Delete(ctx, "documents/u1") == nil || !has(t, s, "documents/u1/id1") {
		t.Error("deleted a directory")
	}
	if got := list(t, storage.NewFiles(filepath.Join(real, "nope")), ""); len(got) != 0 {
		t.Error(got)
	}
}

func TestSweepStaleTemp(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-2 * time.Hour)
	for name, stale := range map[string]bool{"a/keep": false, "a/keep.kept-tmp-1": true, "a/deep/x.kept-tmp-2": true, "a/fresh.kept-tmp-3": false, "a/old-file": true} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if stale {
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	defer storage.Use(nil)
	storage.Use(storage.NewFiles(dir))
	if n, err := storage.SweepStaleTemp(); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a/old-file")); err != nil {
		t.Fatal(err)
	}
	storage.Use(storage.NewMemory())
	if n, err := storage.SweepStaleTemp(); n != 0 || err != nil {
		t.Fatal(n, err)
	}
}
