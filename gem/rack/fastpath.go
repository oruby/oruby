package rack

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"strings"
	"sync"
)

// FastHandler handles an HTTP request natively in Go, returning true if it
// wrote the complete response or false to fall back to the Ruby Rack stack.
type FastHandler func(w http.ResponseWriter, r *http.Request) bool

// FastRouter dispatches GET/HEAD requests by exact path to registered
// FastHandlers, falling back to Ruby Rack on any miss or guard failure.
type FastRouter struct {
	routes map[string]FastHandler
}

// NewFastRouter creates an empty FastRouter.
func NewFastRouter() *FastRouter {
	return &FastRouter{routes: make(map[string]FastHandler)}
}

// Handle registers a FastHandler for an exact URL path.
func (fr *FastRouter) Handle(path string, h FastHandler) {
	if fr.routes == nil {
		fr.routes = make(map[string]FastHandler)
	}
	fr.routes[path] = h
}

// Serve implements FastHandler.
func (fr *FastRouter) Serve(w http.ResponseWriter, r *http.Request) bool {
	if fr == nil {
		return false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	h, ok := fr.routes[r.URL.Path]
	if !ok || h == nil {
		return false
	}
	return h(w, r)
}

var railsHealthBody = []byte("<!DOCTYPE html><html><body style=\"background-color: green\"></body></html>")

// RailsHealthHandler returns a FastHandler matching Rails 8's
// Rails::HealthController#show response, running an optional Go health check.
// If check returns a non-nil error, it falls back to Ruby Rack.
func RailsHealthHandler(check func(ctx context.Context) error) FastHandler {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) || r.URL.RawQuery != "" {
			return false
		}
		if check != nil {
			if err := check(r.Context()); err != nil {
				return false
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(railsHealthBody)
		}
		return true
	}
}

type htmlSegment struct {
	literal []byte
	isToken bool
}

type cachedHTMLPage struct {
	headers     http.Header
	segments    []htmlSegment
	hasToken    bool
	uncacheable bool
}

// GuardedHTMLCache caches public, cookie-free GET HTML responses captured from
// the Ruby Rack fallback and serves subsequent eligible requests directly in Go
// with fresh per-request masked CSRF tokens.
type GuardedHTMLCache struct {
	fallback http.Handler
	mu       sync.RWMutex
	pages    map[string]*cachedHTMLPage
	fillMu   sync.Mutex
}

// NewGuardedHTMLCache creates a GuardedHTMLCache backed by fallback.
func NewGuardedHTMLCache(fallback http.Handler) *GuardedHTMLCache {
	return &GuardedHTMLCache{
		fallback: fallback,
		pages:    make(map[string]*cachedHTMLPage),
	}
}

// Invalidate clears all cached pages so the next request re-populates from Ruby.
func (c *GuardedHTMLCache) Invalidate() {
	c.mu.Lock()
	clear(c.pages)
	c.mu.Unlock()
}

// Handler returns a FastHandler for a public route path. Requests with
// cookies, query strings, or non-GET methods fall back to Ruby Rack.
func (c *GuardedHTMLCache) Handler(path string) FastHandler {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodGet || r.URL.RawQuery != "" || r.Header.Get("Cookie") != "" {
			return false
		}
		c.mu.RLock()
		page := c.pages[path]
		c.mu.RUnlock()
		if page != nil {
			if page.uncacheable {
				return false
			}
			writeCachedHTMLPage(w, page)
			return true
		}
		if c.fallback == nil {
			return false
		}
		page = c.populate(path, w, r)
		return page != nil
	}
}

func (c *GuardedHTMLCache) populate(path string, w http.ResponseWriter, r *http.Request) *cachedHTMLPage {
	c.fillMu.Lock()
	defer c.fillMu.Unlock()

	c.mu.RLock()
	if page := c.pages[path]; page != nil {
		c.mu.RUnlock()
		if page.uncacheable {
			return nil
		}
		writeCachedHTMLPage(w, page)
		return page
	}
	c.mu.RUnlock()

	rec := newCaptureWriter()
	c.fallback.ServeHTTP(rec, r)

	// Copy captured response to the real ResponseWriter regardless of cacheability.
	for k, vals := range rec.header {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	status := rec.status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = w.Write(rec.body.Bytes())

	// Only cache clean 200 text/html responses without Set-Cookie.
	ct := strings.ToLower(rec.header.Get("Content-Type"))
	if status != http.StatusOK || rec.header.Get("Set-Cookie") != "" || !strings.Contains(ct, "text/html") {
		c.mu.Lock()
		c.pages[path] = &cachedHTMLPage{uncacheable: true}
		c.mu.Unlock()
		// Return non-nil sentinel so Handler returns true (response already written to w).
		return &cachedHTMLPage{uncacheable: true}
	}

	hdr := make(http.Header, len(rec.header))
	for k, vals := range rec.header {
		if strings.EqualFold(k, "Content-Length") || strings.EqualFold(k, "X-Request-Id") {
			continue
		}
		cp := make([]string, len(vals))
		copy(cp, vals)
		hdr[k] = cp
	}
	segs, hasTok := splitCSRFTokens(rec.body.Bytes())
	page := &cachedHTMLPage{
		headers:  hdr,
		segments: segs,
		hasToken: hasTok,
	}
	c.mu.Lock()
	c.pages[path] = page
	c.mu.Unlock()
	return page
}

func writeCachedHTMLPage(w http.ResponseWriter, page *cachedHTMLPage) {
	dst := w.Header()
	for k, vals := range page.headers {
		dst[k] = vals
	}
	w.WriteHeader(http.StatusOK)
	if !page.hasToken && len(page.segments) == 1 {
		_, _ = w.Write(page.segments[0].literal)
		return
	}
	var tok [88]byte
	fillMaskedCSRFToken(&tok)
	for _, seg := range page.segments {
		if seg.isToken {
			_, _ = w.Write(tok[:])
		} else if len(seg.literal) > 0 {
			_, _ = w.Write(seg.literal)
		}
	}
}

// fillMaskedCSRFToken writes an 88-byte URL-safe base64 (no padding) masked
// CSRF token matching Rails' 64-byte (32-byte pad + 32-byte XOR) token length.
func fillMaskedCSRFToken(dst *[88]byte) {
	var raw [64]byte
	_, _ = rand.Read(raw[:])
	base64.RawURLEncoding.Encode(dst[:], raw[:])
}

var (
	csrfMetaPrefix = []byte(`<meta name="csrf-token" content="`)
	csrfFormPrefix = []byte(`name="authenticity_token" value="`)
)

func splitCSRFTokens(body []byte) ([]htmlSegment, bool) {
	var segs []htmlSegment
	hasTok := false
	pos := 0
	for pos < len(body) {
		i1 := bytes.Index(body[pos:], csrfMetaPrefix)
		i2 := bytes.Index(body[pos:], csrfFormPrefix)
		idx := -1
		plen := 0
		if i1 >= 0 && (i2 < 0 || i1 <= i2) {
			idx = pos + i1
			plen = len(csrfMetaPrefix)
		} else if i2 >= 0 {
			idx = pos + i2
			plen = len(csrfFormPrefix)
		}
		if idx < 0 {
			break
		}
		valStart := idx + plen
		q := bytes.IndexByte(body[valStart:], '"')
		if q < 0 {
			break
		}
		if valStart > pos {
			segs = append(segs, htmlSegment{literal: append([]byte(nil), body[pos:valStart]...)})
		}
		segs = append(segs, htmlSegment{isToken: true})
		hasTok = true
		pos = valStart + q
	}
	if pos < len(body) {
		segs = append(segs, htmlSegment{literal: append([]byte(nil), body[pos:]...)})
	}
	return segs, hasTok
}

type captureWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func newCaptureWriter() *captureWriter {
	return &captureWriter{header: make(http.Header)}
}

func (cw *captureWriter) Header() http.Header { return cw.header }
func (cw *captureWriter) WriteHeader(code int) {
	if cw.status == 0 {
		cw.status = code
	}
}
func (cw *captureWriter) Write(p []byte) (int, error) {
	if cw.status == 0 {
		cw.status = http.StatusOK
	}
	return cw.body.Write(p)
}
