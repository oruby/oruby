package http

import (
	"bytes"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type htmlSlotKind uint8

const (
	slotCSRFGlobal htmlSlotKind = iota + 1
	slotCSPNonce
	slotCSRFForm
)

type htmlSlot struct {
	kind       htmlSlotKind
	formAction string
	formMethod string
}

type cachedHTMLPage struct {
	chunks         [][]byte
	slots          []htmlSlot
	preloads       string
	cspHeaderName  string
	cspHeaderValue string
	expiresAt      time.Time
}

// AnonymousHTMLCache is a bounded thread-safe in-memory cache for anonymous
// HTML pages. Cached bodies are split around <meta name="csrf-token" ...> and
// <meta name="csp-nonce" ...> so each hit splices fresh per-request tokens.
type AnonymousHTMLCache struct {
	mu         sync.RWMutex
	maxEntries int
	entries    map[string]cachedHTMLPage
}

// NewAnonymousHTMLCache creates an AnonymousHTMLCache bounded to maxEntries.
func NewAnonymousHTMLCache(maxEntries int) *AnonymousHTMLCache {
	if maxEntries <= 0 {
		maxEntries = 256
	}
	return &AnonymousHTMLCache{
		maxEntries: maxEntries,
		entries:    make(map[string]cachedHTMLPage),
	}
}

var (
	htmlTokenMetaRx  = regexp.MustCompile(`<meta name="(csrf-token|csp-nonce)" content="([^"]*)"`)
	htmlTagNonceRx   = regexp.MustCompile(`<(?:script|style)\b[^>]*\bnonce="([^"]*)"`)
	htmlInputTagRx   = regexp.MustCompile(`<input\b[^>]*>`)
	htmlAttrNameRx   = regexp.MustCompile(`\bname="([^"]*)"`)
	htmlAttrValueRx  = regexp.MustCompile(`\bvalue="([^"]*)"`)
	htmlFormOpenRx   = regexp.MustCompile(`(?is)<form\b[^>]*>`)
	htmlFormCloseRx  = regexp.MustCompile(`(?is)</form>`)
	htmlAttrActionRx = regexp.MustCompile(`(?is)(?:^|\s)action="([^"]*)"`)
	htmlAttrMethodRx = regexp.MustCompile(`(?is)(?:^|\s)method="([^"]*)"`)
)

type tokenMatch struct {
	start, end int
	slot       htmlSlot
}

func splitHTMLTokens(body []byte) ([][]byte, []htmlSlotKind, bool) {
	if bytes.Contains(body, []byte(`name="authenticity_token"`)) {
		return nil, nil, false
	}
	matches := htmlTokenMetaRx.FindAllSubmatchIndex(body, -1)
	chunks := make([][]byte, 0, len(matches)+1)
	slots := make([]htmlSlotKind, 0, len(matches))
	cursor := 0
	for _, m := range matches {
		name := string(body[m[2]:m[3]])
		valStart, valEnd := m[4], m[5]
		chunk := make([]byte, valStart-cursor)
		copy(chunk, body[cursor:valStart])
		chunks = append(chunks, chunk)
		if name == "csp-nonce" {
			slots = append(slots, slotCSPNonce)
		} else {
			slots = append(slots, slotCSRFGlobal)
		}
		cursor = valEnd
	}
	tail := make([]byte, len(body)-cursor)
	copy(tail, body[cursor:])
	chunks = append(chunks, tail)
	return chunks, slots, true
}

func splitHTMLTokensWithForms(body []byte) ([][]byte, []htmlSlot, bool) {
	var matches []tokenMatch
	for _, m := range htmlTokenMetaRx.FindAllSubmatchIndex(body, -1) {
		name := string(body[m[2]:m[3]])
		kind := slotCSRFGlobal
		if name == "csp-nonce" {
			kind = slotCSPNonce
		}
		matches = append(matches, tokenMatch{start: m[4], end: m[5], slot: htmlSlot{kind: kind}})
	}
	for _, m := range htmlTagNonceRx.FindAllSubmatchIndex(body, -1) {
		matches = append(matches, tokenMatch{start: m[2], end: m[3], slot: htmlSlot{kind: slotCSPNonce}})
	}
	formOpens := htmlFormOpenRx.FindAllIndex(body, -1)
	formCloses := htmlFormCloseRx.FindAllIndex(body, -1)
	for _, im := range htmlInputTagRx.FindAllIndex(body, -1) {
		tag := body[im[0]:im[1]]
		nm := htmlAttrNameRx.FindSubmatch(tag)
		if nm == nil || string(nm[1]) != "authenticity_token" {
			continue
		}
		vm := htmlAttrValueRx.FindSubmatchIndex(tag)
		if vm == nil {
			return nil, nil, false
		}
		valStart, valEnd := im[0]+vm[2], im[0]+vm[3]
		formIdx := -1
		for i := len(formOpens) - 1; i >= 0; i-- {
			if formOpens[i][1] <= im[0] {
				formIdx = i
				break
			}
		}
		if formIdx < 0 {
			return nil, nil, false
		}
		formStart, formBodyStart := formOpens[formIdx][0], formOpens[formIdx][1]
		formEnd := len(body)
		for _, fc := range formCloses {
			if fc[0] >= formBodyStart {
				formEnd = fc[0]
				break
			}
		}
		if im[0] > formEnd {
			return nil, nil, false
		}
		openTag := body[formStart:formBodyStart]
		am := htmlAttrActionRx.FindSubmatch(openTag)
		if am == nil {
			return nil, nil, false
		}
		rawAction := html.UnescapeString(string(am[1]))
		parsed, err := url.Parse(rawAction)
		if err != nil || parsed.Path == "" || strings.HasPrefix(strings.ToLower(rawAction), "javascript:") {
			return nil, nil, false
		}
		formMethod := "post"
		if mm := htmlAttrMethodRx.FindSubmatch(openTag); mm != nil && len(mm[1]) > 0 {
			formMethod = strings.ToLower(string(mm[1]))
		}
		formSlice := body[formBodyStart:formEnd]
		for _, subIn := range htmlInputTagRx.FindAllIndex(formSlice, -1) {
			subTag := formSlice[subIn[0]:subIn[1]]
			subNm := htmlAttrNameRx.FindSubmatch(subTag)
			if subNm != nil && string(subNm[1]) == "_method" {
				if subVm := htmlAttrValueRx.FindSubmatch(subTag); subVm != nil && len(subVm[1]) > 0 {
					formMethod = strings.ToLower(string(subVm[1]))
					break
				}
			}
		}
		matches = append(matches, tokenMatch{
			start: valStart,
			end:   valEnd,
			slot: htmlSlot{
				kind:       slotCSRFForm,
				formAction: parsed.Path,
				formMethod: formMethod,
			},
		})
	}
	sort.Slice(matches, func(i, j int) bool {
		return matches[i].start < matches[j].start
	})
	chunks := make([][]byte, 0, len(matches)+1)
	slots := make([]htmlSlot, 0, len(matches))
	cursor := 0
	for _, m := range matches {
		if m.start < cursor {
			return nil, nil, false
		}
		chunk := make([]byte, m.start-cursor)
		copy(chunk, body[cursor:m.start])
		chunks = append(chunks, chunk)
		slots = append(slots, m.slot)
		cursor = m.end
	}
	tail := make([]byte, len(body)-cursor)
	copy(tail, body[cursor:])
	chunks = append(chunks, tail)
	return chunks, slots, true
}

func renderSplicedHTML(chunks [][]byte, slots []htmlSlot, tokens *PageTokens) []byte {
	var buf bytes.Buffer
	total := len(chunks[len(chunks)-1])
	for _, ch := range chunks[:len(chunks)-1] {
		total += len(ch) + 96
	}
	buf.Grow(total)
	for i, slot := range slots {
		buf.Write(chunks[i])
		switch slot.kind {
		case slotCSPNonce:
			buf.WriteString(tokens.CSPNonce())
		case slotCSRFForm:
			buf.WriteString(tokens.Form(slot.formAction, slot.formMethod))
		default:
			buf.WriteString(tokens.Global())
		}
	}
	buf.Write(chunks[len(chunks)-1])
	return buf.Bytes()
}

var (
	authHTMLCachesMu sync.Mutex
	authHTMLCaches   []*AuthenticatedHTMLCache
)

// AuthenticatedHTMLCache is a bounded thread-safe cache for authenticated HTML
// pages validated on every request by a 1-RTT Postgres version key.
type AuthenticatedHTMLCache struct {
	mu         sync.RWMutex
	maxEntries int
	entries    map[string]cachedHTMLPage
}

// NewAuthenticatedHTMLCache creates and registers an AuthenticatedHTMLCache.
func NewAuthenticatedHTMLCache(maxEntries int) *AuthenticatedHTMLCache {
	if maxEntries <= 0 {
		maxEntries = 512
	}
	c := &AuthenticatedHTMLCache{
		maxEntries: maxEntries,
		entries:    make(map[string]cachedHTMLPage),
	}
	authHTMLCachesMu.Lock()
	authHTMLCaches = append(authHTMLCaches, c)
	authHTMLCachesMu.Unlock()
	return c
}

// Invalidate clears all cached entries in this cache.
func (c *AuthenticatedHTMLCache) Invalidate() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.entries = make(map[string]cachedHTMLPage)
	c.mu.Unlock()
}

// InvalidateAllAuthHTMLCaches clears every registered AuthenticatedHTMLCache
// and AuthenticatedJSONCache.
func InvalidateAllAuthHTMLCaches() {
	authHTMLCachesMu.Lock()
	caches := append([]*AuthenticatedHTMLCache(nil), authHTMLCaches...)
	authHTMLCachesMu.Unlock()
	for _, c := range caches {
		c.Invalidate()
	}
	InvalidateAllAuthJSONCaches()
}

// Serve serves a cached authenticated HTML response when cacheKey matches a
// fresh entry, splicing per-session CSRF/CSP/form tokens, or falls back to
// Rails and caches the response on a 200 HTML miss.
func (c *AuthenticatedHTMLCache) Serve(w http.ResponseWriter, r *http.Request, cookie string, tokens *PageTokens, fallback http.Handler, cacheKey string, ttl time.Duration, started time.Time) {
	if c == nil || tokens == nil || fallback == nil ||
		(r.Method != http.MethodGet && r.Method != http.MethodHead) ||
		!acceptsHTML(r.Header.Get("Accept")) {
		if fallback != nil {
			fallback.ServeHTTP(w, r)
		}
		return
	}
	for _, name := range []string{"Authorization", "Turbo-Frame", "X-Requested-With", "X-HTTP-Method-Override"} {
		if r.Header.Get(name) != "" {
			fallback.ServeHTTP(w, r)
			return
		}
	}

	now := time.Now()
	c.mu.RLock()
	entry, ok := c.entries[cacheKey]
	c.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		body := renderSplicedHTML(entry.chunks, entry.slots, tokens)
		w.Header().Set("Cache-Control", "private, no-cache")
		if entry.cspHeaderName != "" {
			WriteCSPHeader(w, entry.cspHeaderName, entry.cspHeaderValue, tokens)
		}
		WritePage(w, r, cookie, entry.preloads, body, started)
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
	if !strings.HasPrefix(ct, "text/html") {
		return
	}
	chunks, slots, ok := splitHTMLTokensWithForms(rec.body)
	if !ok {
		return
	}
	var cspName, cspVal string
	if v := rec.header.Get("Content-Security-Policy"); v != "" {
		cspName, cspVal = "Content-Security-Policy", v
	} else if v := rec.header.Get("Content-Security-Policy-Report-Only"); v != "" {
		cspName, cspVal = "Content-Security-Policy-Report-Only", v
	}

	c.mu.Lock()
	if len(c.entries) >= c.maxEntries {
		for k := range c.entries {
			delete(c.entries, k)
			if len(c.entries) < c.maxEntries {
				break
			}
		}
	}
	c.entries[cacheKey] = cachedHTMLPage{
		chunks:         chunks,
		slots:          slots,
		preloads:       rec.header.Get("Link"),
		cspHeaderName:  cspName,
		cspHeaderValue: cspVal,
		expiresAt:      now.Add(ttl),
	}
	c.mu.Unlock()
}

func (c *AnonymousHTMLCache) Serve(w http.ResponseWriter, r *http.Request, codec *SessionCodec, fallback http.Handler, ttl time.Duration, started time.Time) {
	if c == nil || codec == nil || fallback == nil ||
		(r.Method != http.MethodGet && r.Method != http.MethodHead) ||
		!acceptsHTML(r.Header.Get("Accept")) {
		if fallback != nil {
			fallback.ServeHTTP(w, r)
		}
		return
	}
	for _, name := range []string{"Authorization", "Turbo-Frame", "X-Requested-With", "X-HTTP-Method-Override"} {
		if r.Header.Get(name) != "" {
			fallback.ServeHTTP(w, r)
			return
		}
	}
	cookie, tokens, err := codec.PageSession(r)
	if err != nil {
		fallback.ServeHTTP(w, r)
		return
	}

	key := strings.ToLower(stripPort(r.Host)) + "\x00" + r.URL.RequestURI()
	now := time.Now()

	c.mu.RLock()
	entry, ok := c.entries[key]
	c.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		var buf bytes.Buffer
		total := len(entry.chunks[len(entry.chunks)-1])
		for _, ch := range entry.chunks[:len(entry.chunks)-1] {
			total += len(ch) + 96
		}
		buf.Grow(total)
		for i, slot := range entry.slots {
			buf.Write(entry.chunks[i])
			switch slot.kind {
			case slotCSPNonce:
				buf.WriteString(tokens.CSPNonce())
			default:
				buf.WriteString(tokens.Global())
			}
		}
		buf.Write(entry.chunks[len(entry.chunks)-1])
		if entry.cspHeaderName != "" {
			WriteCSPHeader(w, entry.cspHeaderName, entry.cspHeaderValue, tokens)
		}
		WritePage(w, r, cookie, entry.preloads, buf.Bytes(), started)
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
	if !strings.HasPrefix(ct, "text/html") {
		return
	}
	rawSlots, ok := []htmlSlot(nil), false
	chunks, kindSlots, ok := splitHTMLTokens(rec.body)
	if !ok {
		return
	}
	rawSlots = make([]htmlSlot, len(kindSlots))
	for i, k := range kindSlots {
		rawSlots[i] = htmlSlot{kind: k}
	}
	var cspName, cspVal string
	if v := rec.header.Get("Content-Security-Policy"); v != "" {
		cspName, cspVal = "Content-Security-Policy", v
	} else if v := rec.header.Get("Content-Security-Policy-Report-Only"); v != "" {
		cspName, cspVal = "Content-Security-Policy-Report-Only", v
	}

	c.mu.Lock()
	if len(c.entries) >= c.maxEntries {
		for k := range c.entries {
			delete(c.entries, k)
			if len(c.entries) < c.maxEntries {
				break
			}
		}
	}
	c.entries[key] = cachedHTMLPage{
		chunks:         chunks,
		slots:          rawSlots,
		preloads:       rec.header.Get("Link"),
		cspHeaderName:  cspName,
		cspHeaderValue: cspVal,
		expiresAt:      now.Add(ttl),
	}
	c.mu.Unlock()
}
