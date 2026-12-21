package view

import (
	"bytes"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type cacheEntry struct {
	data      []byte
	expiresAt int64 // unix nano; 0 means no expiration
}

// FragmentCache is a thread-safe, bounded in-process cache for compiled ERB fragments.
type FragmentCache struct {
	mu      sync.RWMutex
	maxSize int
	entries map[string]cacheEntry
	order   []string
	hits    atomic.Int64
	misses  atomic.Int64
}

// DefaultFragmentCache is the process-wide fragment cache used by generated Ibis views.
var DefaultFragmentCache = NewFragmentCache(4096)

// NewFragmentCache creates a bounded FragmentCache holding up to maxEntries items.
func NewFragmentCache(maxEntries int) *FragmentCache {
	if maxEntries <= 0 {
		maxEntries = 1024
	}
	return &FragmentCache{
		maxSize: maxEntries,
		entries: make(map[string]cacheEntry, min(maxEntries, 256)),
	}
}

// Get returns a cached fragment copy if present and unexpired.
func (c *FragmentCache) Get(key string) ([]byte, bool) {
	if c == nil || key == "" {
		return nil, false
	}
	now := time.Now().UnixNano()
	c.mu.RLock()
	entry, ok := c.entries[key]
	c.mu.RUnlock()
	if !ok {
		c.misses.Add(1)
		return nil, false
	}
	if entry.expiresAt > 0 && now >= entry.expiresAt {
		c.mu.Lock()
		if cur, still := c.entries[key]; still && cur.expiresAt > 0 && now >= cur.expiresAt {
			delete(c.entries, key)
		}
		c.mu.Unlock()
		c.misses.Add(1)
		return nil, false
	}
	c.hits.Add(1)
	return entry.data, true
}

// Set stores a copy of data under key with an optional TTL (0 means no expiry).
func (c *FragmentCache) Set(key string, data []byte, ttl time.Duration) {
	if c == nil || key == "" {
		return
	}
	var exp int64
	if ttl > 0 {
		exp = time.Now().Add(ttl).UnixNano()
	}
	cp := make([]byte, len(data))
	copy(cp, data)

	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; !exists {
		for len(c.entries) >= c.maxSize && len(c.order) > 0 {
			oldest := c.order[0]
			c.order = c.order[1:]
			delete(c.entries, oldest)
		}
		c.order = append(c.order, key)
	}
	c.entries[key] = cacheEntry{data: cp, expiresAt: exp}
}

// Clear removes all cached fragments.
func (c *FragmentCache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.entries = make(map[string]cacheEntry)
	c.order = nil
	c.mu.Unlock()
}

// Stats returns cumulative cache hits and misses.
func (c *FragmentCache) Stats() (hits, misses int64) {
	if c == nil {
		return 0, 0
	}
	return c.hits.Load(), c.misses.Load()
}

// CacheKey joins fragment key components with '/'.
func CacheKey(parts ...string) string {
	return strings.Join(parts, "/")
}

// RenderCached writes the cached fragment for key to w, or renders into a
// pooled buffer and stores the result on a miss.
func RenderCached(w *bytes.Buffer, key string, ttl time.Duration, render func(*bytes.Buffer)) {
	if data, ok := DefaultFragmentCache.Get(key); ok {
		w.Write(data)
		return
	}
	buf := AcquireBuffer()
	defer ReleaseBuffer(buf)
	render(buf)
	b := buf.Bytes()
	DefaultFragmentCache.Set(key, b, ttl)
	w.Write(b)
}

// RenderCachedErr is like RenderCached for fragments that may return an error
// (such as Ruby island calls). Errors are not cached.
func RenderCachedErr(w *bytes.Buffer, key string, ttl time.Duration, render func(*bytes.Buffer) error) error {
	if data, ok := DefaultFragmentCache.Get(key); ok {
		w.Write(data)
		return nil
	}
	buf := AcquireBuffer()
	defer ReleaseBuffer(buf)
	if err := render(buf); err != nil {
		return err
	}
	b := buf.Bytes()
	DefaultFragmentCache.Set(key, b, ttl)
	w.Write(b)
	return nil
}
