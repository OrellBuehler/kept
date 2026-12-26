package imports

import (
	"slices"
	"sync"
)

const maxCached = 4

var cache = struct {
	sync.Mutex
	values map[string]any
	order  []string
}{values: map[string]any{}}

// Cached is a tiny LRU for parsed pending files, so paging through a preview or
// typing in the mapping form does not parse a large file again each time. Only
// successful results are stored; callers must not modify them.
func Cached[T any](meta PendingMeta, variant string, compute func() (T, error)) (T, error) {
	key := meta.UserID + ":" + meta.ID + ":" + meta.Sha256 + ":" + variant
	cache.Lock()
	if hit, ok := cache.values[key]; ok {
		touch(key)
		cache.Unlock()
		return hit.(T), nil
	}
	cache.Unlock()
	value, err := compute()
	if err != nil {
		return value, err
	}
	cache.Lock()
	defer cache.Unlock()
	cache.values[key] = value
	touch(key)
	for len(cache.order) > maxCached {
		delete(cache.values, cache.order[0])
		cache.order = cache.order[1:]
	}
	return value, nil
}

func touch(key string) {
	cache.order = slices.DeleteFunc(cache.order, func(k string) bool { return k == key })
	cache.order = append(cache.order, key)
}

func ClearParseCache() {
	cache.Lock()
	defer cache.Unlock()
	clear(cache.values)
	cache.order = nil
}

func ParseCacheSize() int {
	cache.Lock()
	defer cache.Unlock()
	return len(cache.values)
}
