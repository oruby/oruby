package rack

import (
	"bytes"
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// AuthCheckFunc validates an authenticated session ID (typically via a fast
// database lookup) and returns a stable user cache key, a freshness version
// token (e.g. user updated_at / org updated_at), and whether the request is
// authorized to use the Go authenticated read fast-path.
type AuthCheckFunc func(ctx context.Context, sessionID int64, r *http.Request) (userKey string, version string, ok bool)

// AuthHTMLCacheConfig configures AuthHTMLCache.
type AuthHTMLCacheConfig struct {
	Fallback          http.Handler
	SessionMinter     *RailsSessionMinter
	SignedVerifier    *RailsSignedCookieVerifier
	SessionCookieName string // defaults to "session_id"
	AuthCookieName    string // defaults to "_tal_session"
	AuthCheck         AuthCheckFunc
	TTL               time.Duration // optional max age; <= 0 relies on version & invalidation
}

type authCacheKey struct {
	path    string
	userKey string
	version string
	gen     uint64
}

type authCacheEntry struct {
	page      *cachedHTMLPage
	expiresAt time.Time
}

type authFlight struct {
	done chan struct{}
	res  *authCacheEntry
}

// AuthHTMLCache serves authenticated GET/HEAD HTML routes natively in Go after
// verifying the Rails signed session cookie, decrypting the Rails encrypted
// session cookie for CSRF token re-masking, and running a live AuthCheck
// (e.g., PostgreSQL session/user freshness query). Any write request
// invalidates the user's cached entries; any guard failure falls back to Ruby.
type AuthHTMLCache struct {
	cfg     AuthHTMLCacheConfig
	routes  map[string]bool
	mu      sync.RWMutex
	pages   map[authCacheKey]*authCacheEntry
	userGen map[string]uint64
	flights map[authCacheKey]*authFlight
}

// NewAuthHTMLCache creates an AuthHTMLCache with the given configuration.
func NewAuthHTMLCache(cfg AuthHTMLCacheConfig) *AuthHTMLCache {
	if cfg.SessionCookieName == "" {
		cfg.SessionCookieName = "session_id"
	}
	if cfg.AuthCookieName == "" {
		cfg.AuthCookieName = "_tal_session"
	}
	return &AuthHTMLCache{
		cfg:     cfg,
		routes:  make(map[string]bool),
		pages:   make(map[authCacheKey]*authCacheEntry),
		userGen: make(map[string]uint64),
		flights: make(map[authCacheKey]*authFlight),
	}
}

// RegisterRoute marks an exact URL path as eligible for authenticated Go
// fast-path caching.
func (c *AuthHTMLCache) RegisterRoute(path string) {
	c.mu.Lock()
	c.routes[path] = true
	c.mu.Unlock()
}

// InvalidateUser bumps the generation counter for userKey so all cached pages
// for that user are bypassed on the next read.
func (c *AuthHTMLCache) InvalidateUser(userKey string) {
	c.mu.Lock()
	c.userGen[userKey]++
	c.mu.Unlock()
}

// InvalidateAll clears all cached authenticated pages.
func (c *AuthHTMLCache) InvalidateAll() {
	c.mu.Lock()
	clear(c.pages)
	clear(c.userGen)
	c.mu.Unlock()
}

// Serve implements FastHandler for both PoolServer.SetFastHandler and
// FastRouter-style dispatch. For non-GET/HEAD requests it invalidates the
// authenticated user's cache and returns false so Ruby Rack handles the write.
func (c *AuthHTMLCache) Serve(w http.ResponseWriter, r *http.Request) bool {
	if c == nil || c.cfg.Fallback == nil || c.cfg.SessionMinter == nil || c.cfg.SignedVerifier == nil || c.cfg.AuthCheck == nil {
		return false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		c.invalidateFromRequest(r)
		return false
	}
	if r.URL.RawQuery != "" {
		return false
	}
	c.mu.RLock()
	registered := c.routes[r.URL.Path]
	c.mu.RUnlock()
	if !registered {
		return false
	}

	sidCookie, err := r.Cookie(c.cfg.SessionCookieName)
	if err != nil || sidCookie.Value == "" {
		return false
	}
	authCookie, err := r.Cookie(c.cfg.AuthCookieName)
	if err != nil || authCookie.Value == "" {
		return false
	}

	sessionID, err := c.cfg.SignedVerifier.VerifyInt64(sidCookie.Value, c.cfg.SessionCookieName)
	if err != nil {
		return false
	}

	sess, err := c.cfg.SessionMinter.Decrypt(authCookie.Value)
	if err != nil {
		return false
	}
	if hasNonEmptyFlash(sess) {
		return false
	}
	rawCSRF, _ := sess["_csrf_token"].(string)
	if rawCSRF == "" {
		return false
	}

	userKey, version, ok := c.cfg.AuthCheck(r.Context(), sessionID, r)
	if !ok || userKey == "" {
		return false
	}

	c.mu.RLock()
	gen := c.userGen[userKey]
	key := authCacheKey{path: r.URL.Path, userKey: userKey, version: version, gen: gen}
	entry := c.pages[key]
	c.mu.RUnlock()

	if entry != nil && (c.cfg.TTL <= 0 || time.Now().Before(entry.expiresAt)) {
		if entry.page.uncacheable {
			return false
		}
		if writeAuthCachedHTMLPage(w, r.Method, entry.page, c.cfg.SessionMinter, rawCSRF) {
			return true
		}
		return false
	}

	// Cache miss or expired: singleflight populate via Ruby Rack fallback.
	c.mu.Lock()
	// Re-check under write lock.
	gen = c.userGen[userKey]
	key = authCacheKey{path: r.URL.Path, userKey: userKey, version: version, gen: gen}
	if entry = c.pages[key]; entry != nil && (c.cfg.TTL <= 0 || time.Now().Before(entry.expiresAt)) {
		c.mu.Unlock()
		if entry.page.uncacheable {
			return false
		}
		return writeAuthCachedHTMLPage(w, r.Method, entry.page, c.cfg.SessionMinter, rawCSRF)
	}
	if fl, inFlight := c.flights[key]; inFlight {
		c.mu.Unlock()
		<-fl.done
		if fl.res != nil && !fl.res.page.uncacheable {
			return writeAuthCachedHTMLPage(w, r.Method, fl.res.page, c.cfg.SessionMinter, rawCSRF)
		}
		return false
	}
	fl := &authFlight{done: make(chan struct{})}
	c.flights[key] = fl
	c.mu.Unlock()

	populated := c.populateAndServe(w, r, key, rawCSRF)

	c.mu.Lock()
	fl.res = populated
	if populated != nil {
		c.pages[key] = populated
	}
	delete(c.flights, key)
	close(fl.done)
	c.mu.Unlock()

	return true
}

func (c *AuthHTMLCache) invalidateFromRequest(r *http.Request) {
	sidCookie, err := r.Cookie(c.cfg.SessionCookieName)
	if err != nil || sidCookie.Value == "" {
		return
	}
	sessionID, err := c.cfg.SignedVerifier.VerifyInt64(sidCookie.Value, c.cfg.SessionCookieName)
	if err != nil {
		return
	}
	userKey, _, ok := c.cfg.AuthCheck(r.Context(), sessionID, r)
	if ok && userKey != "" {
		c.InvalidateUser(userKey)
	}
}

func (c *AuthHTMLCache) populateAndServe(w http.ResponseWriter, r *http.Request, key authCacheKey, rawCSRF string) *authCacheEntry {
	cw := newCaptureWriter()
	c.cfg.Fallback.ServeHTTP(cw, r)
	status := cw.status
	if status == 0 {
		status = http.StatusOK
	}
	body := cw.body.Bytes()
	// Copy captured response to client immediately.
	dst := w.Header()
	for k, vals := range cw.header {
		dst[k] = append([]string(nil), vals...)
	}
	w.WriteHeader(status)
	if r.Method != http.MethodHead && len(body) > 0 {
		_, _ = w.Write(body)
	}

	if status != http.StatusOK || !c.isSafeSetCookies(cw.header.Values("Set-Cookie")) || len(body) == 0 {
		return nil
	}

	segs, hasTok := splitCSRFTokens(body)
	hdrs := make(http.Header, len(cw.header))
	for k, vals := range cw.header {
		lk := http.CanonicalHeaderKey(k)
		if lk == "Content-Length" || lk == "Set-Cookie" || lk == "Date" {
			continue
		}
		hdrs[k] = append([]string(nil), vals...)
	}
	var exp time.Time
	if c.cfg.TTL > 0 {
		exp = time.Now().Add(c.cfg.TTL)
	}
	return &authCacheEntry{
		page: &cachedHTMLPage{
			headers:  hdrs,
			segments: segs,
			bodyLen:  len(body),
			hasToken: hasTok,
		},
		expiresAt: exp,
	}
}

func (c *AuthHTMLCache) isSafeSetCookies(setCookies []string) bool {
	for _, sc := range setCookies {
		nv := sc
		if semi := strings.IndexByte(sc, ';'); semi >= 0 {
			nv = sc[:semi]
		}
		eq := strings.IndexByte(nv, '=')
		if eq <= 0 {
			return false
		}
		name := strings.TrimSpace(nv[:eq])
		val := strings.TrimSpace(nv[eq+1:])
		if name != c.cfg.AuthCookieName {
			return false
		}
		sess, err := c.cfg.SessionMinter.Decrypt(val)
		if err != nil || hasNonEmptyFlash(sess) {
			return false
		}
	}
	return true
}

func writeAuthCachedHTMLPage(w http.ResponseWriter, method string, page *cachedHTMLPage, minter *RailsSessionMinter, rawCSRF string) bool {
	var tokBytes []byte
	if page.hasToken {
		masked, err := minter.MaskCSRFToken(rawCSRF)
		if err != nil {
			return false
		}
		tokBytes = []byte(masked)
	}

	dst := w.Header()
	for k, vals := range page.headers {
		dst[k] = vals
	}
	if !page.hasToken && len(page.segments) == 1 {
		lit := page.segments[0].literal
		dst.Set("Content-Length", strconv.Itoa(len(lit)))
		w.WriteHeader(http.StatusOK)
		if method != http.MethodHead {
			_, _ = w.Write(lit)
		}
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
	if method != http.MethodHead {
		_, _ = w.Write(buf.Bytes())
	}
	if buf.Cap() <= 256*1024 {
		htmlBufPool.Put(buf)
	}
	return true
}

func hasNonEmptyFlash(sess map[string]any) bool {
	f, ok := sess["flash"]
	if !ok || f == nil {
		return false
	}
	switch v := f.(type) {
	case map[string]any:
		if len(v) == 0 {
			return false
		}
		// Rails ActionDispatch::Flash stores {"discard":[],"flashes":{...}}
		if flashes, ok := v["flashes"].(map[string]any); ok && len(flashes) == 0 {
			return false
		}
		return true
	case []any:
		return len(v) > 0
	case string:
		return v != ""
	default:
		return true
	}
}
