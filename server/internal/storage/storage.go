// Package storage keeps user files (documents of bills, pending imports), on
// disk or in an S3-compatible bucket. Nothing else may read or write them.
package storage

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/OrellBuehler/kept/server/internal/clock"
)

type Info struct {
	Key  string `json:"key"`
	Size int64  `json:"size"`
	// ModifiedAt in epoch milliseconds.
	ModifiedAt int64 `json:"modifiedAt"`
}

// Store holds blobs under keys such as "documents/<user>/<id>.pdf".
type Store interface {
	// Put stores data; contentType "" is application/octet-stream.
	Put(ctx context.Context, key string, data []byte, contentType string) error
	// Get returns nil when there is no blob.
	Get(ctx context.Context, key string) ([]byte, error)
	Has(ctx context.Context, key string) (bool, error)
	Delete(ctx context.Context, key string) error
	// List returns the blobs whose key starts with prefix, ordered by key.
	List(ctx context.Context, prefix string) ([]Info, error)
}

// checkKey rejects keys that could leave the store: absolute, empty or dot
// segments, backslashes, NUL.
func checkKey(key string) error {
	bad := func(s string) bool { return s == "" || s == "." || s == ".." }
	if strings.ContainsAny(key, "\\\x00") || slices.ContainsFunc(strings.Split(key, "/"), bad) {
		return errors.New("Invalid storage key")
	}
	return nil
}

// checkPrefix is checkKey for prefixes, which may end in a partial segment or a slash.
func checkPrefix(prefix string) error {
	if prefix == "" {
		return nil
	}
	return checkKey(strings.TrimSuffix(prefix, "/"))
}

var (
	mu      sync.Mutex
	current Store
)

// Get is the process-wide store, built from the environment on first use.
func Get() (Store, error) {
	mu.Lock()
	defer mu.Unlock()
	if current == nil {
		c, err := ReadConfig(os.LookupEnv)
		if err != nil {
			return nil, err
		}
		current = New(c)
	}
	return current, nil
}

// Use replaces the process-wide store; nil resets it. Tests only.
func Use(s Store) {
	mu.Lock()
	defer mu.Unlock()
	current = s
}

func New(c Config) Store {
	if c.S3 != nil {
		return newS3(*c.S3)
	}
	return &Files{root: c.Dir}
}

// Memory keeps blobs in the process, for tests.
type Memory struct {
	mu    sync.Mutex
	blobs map[string]memoryBlob
}
type memoryBlob struct {
	data []byte
	at   int64
}

func NewMemory() *Memory { return &Memory{blobs: map[string]memoryBlob{}} }

func (m *Memory) Put(_ context.Context, key string, data []byte, _ string) error {
	if err := checkKey(key); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.blobs[key] = memoryBlob{slices.Clone(data), clock.Now().Ms()}
	return nil
}

func (m *Memory) Get(_ context.Context, key string) ([]byte, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.blobs[key]
	if !ok {
		return nil, nil
	}
	return append([]byte{}, b.data...), nil
}

func (m *Memory) Has(_ context.Context, key string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.blobs[key]
	return ok, checkKey(key)
}

func (m *Memory) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.blobs, key)
	return checkKey(key)
}

func (m *Memory) List(_ context.Context, prefix string) ([]Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Info{}
	for k, b := range m.blobs {
		if strings.HasPrefix(k, prefix) {
			out = append(out, Info{k, int64(len(b.data)), b.at})
		}
	}
	slices.SortFunc(out, func(a, b Info) int { return strings.Compare(a.Key, b.Key) })
	return out, checkPrefix(prefix)
}
