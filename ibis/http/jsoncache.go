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
