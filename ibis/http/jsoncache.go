package http

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type cachedPublicResponse struct {
	status       int
	contentType  string
	cacheControl string
	etag         string
	body         []byte
	expiresAt    time.Time
}

// PublicResponseCache is a bounded thread-safe in-memory HTTP response cache
// for GET/HEAD endpoints that emit Cache-Control: public, max-age=N.
type PublicResponseCache struct {
	mu         sync.RWMutex
	maxEntries int
	entries    map[string]cachedPublicResponse
}

// NewPublicResponseCache creates a PublicResponseCache bounded to maxEntries.
func NewPublicResponseCache(maxEntries int) *PublicResponseCache {
	if maxEntries <= 0 {
		maxEntries = 256
	}
	return &PublicResponseCache{
		maxEntries: maxEntries,
		entries:    make(map[string]cachedPublicResponse),
	}
}

func (c *PublicResponseCache) Serve(w http.ResponseWriter, r *http.Request, fallback http.Handler, maxAge time.Duration, started time.Time) {
	if c == nil || fallback == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) || r.Header.Get("Authorization") != "" {
		if fallback != nil {
			fallback.ServeHTTP(w, r)
		}
		return
	}
	key := strings.ToLower(stripPort(r.Host)) + "\x00" + r.URL.RequestURI()
	now := time.Now()

	c.mu.RLock()
	entry, ok := c.entries[key]
	c.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		h := w.Header()
		h.Set("Cache-Control", entry.cacheControl)
		h.Set("ETag", entry.etag)
		h.Set("X-Runtime", strconv.FormatFloat(time.Since(started).Seconds(), 'f', 6, 64))
		if traceNative {
			h.Set("X-Ibis-Native", "1")
		}
		if etagMatches(r.Header.Get("If-None-Match"), entry.etag) {
			Stats.NotModified.Add(1)
			RequestID()(SecurityHeaders()(func(w http.ResponseWriter, _ *http.Request, _ Params) error {
				w.WriteHeader(http.StatusNotModified)
				return nil
			}))(w, r, Params{})
			return
		}
		if entry.contentType != "" {
			h.Set("Content-Type", entry.contentType)
		}
		h.Set("Content-Length", strconv.Itoa(len(entry.body)))
		RequestID()(SecurityHeaders()(func(w http.ResponseWriter, r *http.Request, _ Params) error {
			w.WriteHeader(entry.status)
			if r.Method != http.MethodHead {
				_, _ = w.Write(entry.body)
			}
			return nil
		}))(w, r, Params{})
		return
	}

	rec := &publicResponseRecorder{header: make(http.Header), status: http.StatusOK}
	fallback.ServeHTTP(rec, r)
	for k, vals := range rec.header {
		w.Header()[k] = append([]string(nil), vals...)
	}
	w.WriteHeader(rec.status)
	if r.Method != http.MethodHead && len(rec.body) > 0 {
		_, _ = w.Write(rec.body)
	}

	if r.Method != http.MethodGet || rec.status != http.StatusOK {
		return
	}
	cc := rec.header.Get("Cache-Control")
	ttl, cacheable := parsePublicMaxAge(cc)
	if !cacheable || ttl <= 0 {
		return
	}
	if maxAge > 0 && ttl > maxAge {
		ttl = maxAge
	}
	etag := rec.header.Get("ETag")
	if etag == "" {
		digest := sha256.Sum256(rec.body)
		etag = `W/"` + hex.EncodeToString(digest[:16]) + `"`
	}
	bodyCopy := make([]byte, len(rec.body))
	copy(bodyCopy, rec.body)

	c.mu.Lock()
	if len(c.entries) >= c.maxEntries {
		for k := range c.entries {
			delete(c.entries, k)
			if len(c.entries) < c.maxEntries {
				break
			}
		}
	}
	c.entries[key] = cachedPublicResponse{
		status:       rec.status,
		contentType:  rec.header.Get("Content-Type"),
		cacheControl: cc,
		etag:         etag,
		body:         bodyCopy,
		expiresAt:    now.Add(ttl),
	}
	c.mu.Unlock()
}

func parsePublicMaxAge(cc string) (time.Duration, bool) {
	if cc == "" {
		return 0, false
	}
	hasPublic := false
	var maxAge time.Duration
	for _, part := range strings.Split(cc, ",") {
		p := strings.ToLower(strings.TrimSpace(part))
		if p == "public" {
			hasPublic = true
		} else if strings.HasPrefix(p, "max-age=") {
			if secs, err := strconv.Atoi(strings.TrimPrefix(p, "max-age=")); err == nil && secs > 0 {
				maxAge = time.Duration(secs) * time.Second
			}
		}
	}
	return maxAge, hasPublic && maxAge > 0
}

type publicResponseRecorder struct {
	header      http.Header
	body        []byte
	status      int
	wroteHeader bool
}

func (r *publicResponseRecorder) Header() http.Header { return r.header }

func (r *publicResponseRecorder) WriteHeader(statusCode int) {
	if r.wroteHeader {
		return
	}
	r.status = statusCode
	r.wroteHeader = true
}

func (r *publicResponseRecorder) Write(p []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	r.body = append(r.body, p...)
	return len(p), nil
}

type cachedAuthJSONResponse struct {
	status      int
	contentType string
	etag        string
	body        []byte
	expiresAt   time.Time
}

var (
	authJSONCachesMu sync.Mutex
	authJSONCaches   []*AuthenticatedJSONCache
)

// AuthenticatedJSONCache is a bounded thread-safe cache for authenticated JSON
// responses validated on every request by a 1-RTT Postgres version key.
type AuthenticatedJSONCache struct {
	mu         sync.RWMutex
	maxEntries int
	entries    map[string]cachedAuthJSONResponse
}

// NewAuthenticatedJSONCache creates and registers an AuthenticatedJSONCache.
func NewAuthenticatedJSONCache(maxEntries int) *AuthenticatedJSONCache {
	if maxEntries <= 0 {
		maxEntries = 512
	}
	c := &AuthenticatedJSONCache{
		maxEntries: maxEntries,
		entries:    make(map[string]cachedAuthJSONResponse),
	}
	authJSONCachesMu.Lock()
	authJSONCaches = append(authJSONCaches, c)
	authJSONCachesMu.Unlock()
	return c
}

// Invalidate clears all cached entries in this cache.
func (c *AuthenticatedJSONCache) Invalidate() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.entries = make(map[string]cachedAuthJSONResponse)
	c.mu.Unlock()
}

// InvalidateAllAuthJSONCaches clears every registered AuthenticatedJSONCache.
func InvalidateAllAuthJSONCaches() {
	authJSONCachesMu.Lock()
	caches := append([]*AuthenticatedJSONCache(nil), authJSONCaches...)
	authJSONCachesMu.Unlock()
	for _, c := range caches {
		c.Invalidate()
	}
}

// Serve serves a cached authenticated JSON response when cacheKey matches a
// fresh entry, or falls back to Rails and caches the response on a 200 JSON miss.
func (c *AuthenticatedJSONCache) Serve(w http.ResponseWriter, r *http.Request, fallback http.Handler, cacheKey string, ttl time.Duration, started time.Time) {
	if c == nil || fallback == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) ||
		r.Header.Get("Authorization") != "" || r.Header.Get("X-HTTP-Method-Override") != "" ||
		r.Header.Get("Turbo-Frame") != "" {
		if fallback != nil {
			fallback.ServeHTTP(w, r)
		}
		return
	}
	// Rails derives request.format from Accept (and XHR), and an action may
	// branch on it, so responses for different formats never share an entry.
	cacheKey += "\x00" + r.Header.Get("Accept") + "\x00" + r.Header.Get("X-Requested-With")

	now := time.Now()
	c.mu.RLock()
	entry, ok := c.entries[cacheKey]
	c.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		h := w.Header()
		h.Set("Cache-Control", "private, no-cache")
		h.Set("ETag", entry.etag)
		h.Set("X-Runtime", strconv.FormatFloat(time.Since(started).Seconds(), 'f', 6, 64))
		if traceNative {
			h.Set("X-Ibis-Native", "1")
		}
		if etagMatches(r.Header.Get("If-None-Match"), entry.etag) {
			Stats.NotModified.Add(1)
			RequestID()(SecurityHeaders()(func(w http.ResponseWriter, _ *http.Request, _ Params) error {
				w.WriteHeader(http.StatusNotModified)
				return nil
			}))(w, r, Params{})
			return
		}
		if entry.contentType != "" {
			h.Set("Content-Type", entry.contentType)
		}
		h.Set("Content-Length", strconv.Itoa(len(entry.body)))
		RequestID()(SecurityHeaders()(func(w http.ResponseWriter, r *http.Request, _ Params) error {
			w.WriteHeader(entry.status)
			if r.Method != http.MethodHead {
				_, _ = w.Write(entry.body)
			}
			return nil
		}))(w, r, Params{})
		return
	}

	rec := &publicResponseRecorder{header: make(http.Header), status: http.StatusOK}
	fallback.ServeHTTP(rec, r)
	for k, vals := range rec.header {
		w.Header()[k] = append([]string(nil), vals...)
	}
	w.WriteHeader(rec.status)
	if r.Method != http.MethodHead && len(rec.body) > 0 {
		_, _ = w.Write(rec.body)
	}

	if r.Method != http.MethodGet || rec.status != http.StatusOK || ttl <= 0 {
		return
	}
	ct := strings.ToLower(rec.header.Get("Content-Type"))
	if !strings.HasPrefix(ct, "application/json") && !strings.HasPrefix(ct, "application/vnd.api+json") {
		return
	}
	etag := rec.header.Get("ETag")
	if etag == "" {
		digest := sha256.Sum256(rec.body)
		etag = `W/"` + hex.EncodeToString(digest[:16]) + `"`
	}
	bodyCopy := make([]byte, len(rec.body))
	copy(bodyCopy, rec.body)

	c.mu.Lock()
	if len(c.entries) >= c.maxEntries {
		for k := range c.entries {
			delete(c.entries, k)
			if len(c.entries) < c.maxEntries {
				break
			}
		}
	}
	c.entries[cacheKey] = cachedAuthJSONResponse{
		status:      rec.status,
		contentType: rec.header.Get("Content-Type"),
		etag:        etag,
		body:        bodyCopy,
		expiresAt:   now.Add(ttl),
	}
	c.mu.Unlock()
}
