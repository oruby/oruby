package http

import (
	"bytes"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

type htmlSlotKind uint8

const (
	slotCSRFGlobal htmlSlotKind = iota + 1
	slotCSPNonce
)

type htmlSlot struct {
	kind htmlSlotKind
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
	htmlTokenMetaRx = regexp.MustCompile(`<meta name="(csrf-token|csp-nonce)" content="([^"]*)"`)
)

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
