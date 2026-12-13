package ofrep

import (
	"sync"
	"time"
)

// cacheKey identifies one cached answer. Two evaluations share an entry only
// when the flag, the endpoint and the namespace are all the same.
type cacheKey struct {
	flag      string
	endpoint  string
	namespace string
}

type cacheEntry struct {
	value   bool
	expires time.Time
}

// cache holds the latest answer for each key and remembers which keys have a
// refresh in flight, so that at most one request per key is outstanding.
//
// An expired entry is never dropped. It keeps being served until the refresh
// that lookup asked for replaces it.
type cache struct {
	now func() time.Time

	mu         sync.Mutex
	entries    map[cacheKey]cacheEntry
	refreshing map[cacheKey]struct{}
}

func newCache(now func() time.Time) *cache {
	return &cache{
		now:        now,
		entries:    map[cacheKey]cacheEntry{},
		refreshing: map[cacheKey]struct{}{},
	}
}

// lookup returns the cached value for key, which is false when there is none.
// refresh is true for exactly one caller when the entry is missing or expired
// and no refresh is running. That caller must call store when it is done, or
// the key is never refreshed again.
func (c *cache) lookup(key cacheKey) (value, refresh bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.entries[key]
	if ok && c.now().Before(entry.expires) {
		return entry.value, false
	}
	if _, running := c.refreshing[key]; running {
		return entry.value, false
	}
	c.refreshing[key] = struct{}{}
	return entry.value, true
}

// store records the answer for key, keeps it for ttl and marks the refresh as
// finished.
func (c *cache) store(key cacheKey, value bool, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.entries[key] = cacheEntry{value: value, expires: c.now().Add(ttl)}
	delete(c.refreshing, key)
}
