package rack

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"strconv"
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
	bodyLen     int
	hasToken    bool
	mintSession bool
	uncacheable bool
}

var htmlBufPool = sync.Pool{
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, 32*1024))
	},
}

// GuardedHTMLCache caches public, cookie-free GET HTML responses captured from
// the Ruby Rack fallback and serves subsequent eligible requests directly in Go
// with fresh per-request masked CSRF tokens.
type GuardedHTMLCache struct {
	fallback http.Handler
	minter   *RailsSessionMinter
	mu       sync.RWMutex
	pages    map[string]*cachedHTMLPage
	fillMu   sync.Mutex
}

// SetSessionMinter enables minting Rails-compatible encrypted session cookies
// and matching masked CSRF tokens for cached pages that emit a session cookie.
func (c *GuardedHTMLCache) SetSessionMinter(m *RailsSessionMinter) {
	c.mu.Lock()
	c.minter = m
	c.mu.Unlock()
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
		minter := c.minter
		c.mu.RUnlock()
		if page != nil {
			if page.uncacheable || (page.mintSession && minter == nil) {
				return false
			}
			return writeCachedHTMLPage(w, page, minter)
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
	minter := c.minter
	if page := c.pages[path]; page != nil {
		c.mu.RUnlock()
		if page.uncacheable {
			return nil
		}
		if writeCachedHTMLPage(w, page, minter) {
			return page
		}
		return nil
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

	// Only cache clean 200 text/html responses (with either no Set-Cookie, or a
	// single session Set-Cookie when a RailsSessionMinter is configured).
	ct := strings.ToLower(rec.header.Get("Content-Type"))
	setCookies := rec.header.Values("Set-Cookie")
	mintSession := false
	if len(setCookies) == 1 && minter != nil && minter.ConfigureFromSetCookie(setCookies[0]) {
		mintSession = true
	} else if len(setCookies) > 0 {
		c.mu.Lock()
		c.pages[path] = &cachedHTMLPage{uncacheable: true}
		c.mu.Unlock()
		return &cachedHTMLPage{uncacheable: true}
	}
	if status != http.StatusOK || !strings.Contains(ct, "text/html") {
		c.mu.Lock()
		c.pages[path] = &cachedHTMLPage{uncacheable: true}
		c.mu.Unlock()
		// Return non-nil sentinel so Handler returns true (response already written to w).
		return &cachedHTMLPage{uncacheable: true}
	}

	hdr := make(http.Header, len(rec.header))
	for k, vals := range rec.header {
		if strings.EqualFold(k, "Content-Length") || strings.EqualFold(k, "X-Request-Id") || strings.EqualFold(k, "Set-Cookie") {
			continue
		}
		cp := make([]string, len(vals))
		copy(cp, vals)
		hdr[k] = cp
	}
	segs, hasTok := splitCSRFTokens(rec.body.Bytes())
	bodyLen := 0
	for _, seg := range segs {
		if seg.isToken {
			bodyLen += 88
		} else {
			bodyLen += len(seg.literal)
		}
	}
	page := &cachedHTMLPage{
		headers:     hdr,
		segments:    segs,
		bodyLen:     bodyLen,
		hasToken:    hasTok,
		mintSession: mintSession,
	}
	c.mu.Lock()
	c.pages[path] = page
	c.mu.Unlock()
	return page
}

func writeCachedHTMLPage(w http.ResponseWriter, page *cachedHTMLPage, minter *RailsSessionMinter) bool {
	var setCookie string
	var tokBytes []byte
	if page.mintSession {
		if minter == nil {
			return false
		}
		var masked string
		var err error
		setCookie, masked, err = minter.Mint()
		if err != nil {
			return false
		}
		tokBytes = []byte(masked)
	} else if page.hasToken {
		var tok [88]byte
		fillMaskedCSRFToken(&tok)
		tokBytes = tok[:]
	}

	dst := w.Header()
	for k, vals := range page.headers {
		dst[k] = vals
	}
	if setCookie != "" {
		dst.Set("Set-Cookie", setCookie)
	}
	if !page.hasToken && len(page.segments) == 1 {
		lit := page.segments[0].literal
		dst.Set("Content-Length", strconv.Itoa(len(lit)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(lit)
		return true
	}
	buf := htmlBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	if buf.Cap() < page.bodyLen {
		buf.Grow(page.bodyLen)
	}
	for _, seg := range page.segments {
		if seg.isToken {
			buf.Write(tokBytes)
		} else if len(seg.literal) > 0 {
			buf.Write(seg.literal)
		}
	}
	dst.Set("Content-Length", strconv.Itoa(buf.Len()))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
	if buf.Cap() <= 256*1024 {
		htmlBufPool.Put(buf)
	}
	return true
}

// fillMaskedCSRFToken writes an 88-byte URL-safe base64 (no padding) masked
// CSRF token matching Rails' 64-byte (32-byte pad + 32-byte XOR) token length.
func fillMaskedCSRFToken(dst *[88]byte) {
	var raw [64]byte
	_ = readCryptoRand(raw[:])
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
