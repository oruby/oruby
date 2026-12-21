package http

import (
	"bytes"
	"sync"
	"time"
)

const (
	layoutMarkerTitle   = "__IBIS_LAYOUT_TITLE__"
	layoutMarkerSidebar = "__IBIS_LAYOUT_SIDEBAR__"
	layoutMarkerBody    = "__IBIS_LAYOUT_BODY__"
)

type layoutPartKind uint8

const (
	layoutPartLiteral layoutPartKind = iota
	layoutPartTitle
	layoutPartSidebar
	layoutPartBody
	layoutPartToken
)

type layoutPart struct {
	kind  layoutPartKind
	bytes []byte
	slot  htmlSlot
}

// LayoutShell is a pre-parsed Rails layout template split around title,
// sidebar, body, and per-request CSRF/CSP token slots.
type LayoutShell struct {
	parts     []layoutPart
	expiresAt time.Time
}

// SplitLayoutShell splits a rendered layout shell containing the standard
// title/sidebar/body markers and CSRF/CSP tokens into a reusable LayoutShell.
func SplitLayoutShell(raw []byte, ttl time.Duration) (*LayoutShell, bool) {
	chunks, slots, ok := splitHTMLTokensWithForms(raw)
	if !ok {
		return nil, false
	}
	markers := []struct {
		marker []byte
		kind   layoutPartKind
	}{
		{[]byte(layoutMarkerTitle), layoutPartTitle},
		{[]byte(layoutMarkerSidebar), layoutPartSidebar},
		{[]byte(layoutMarkerBody), layoutPartBody},
	}
	var parts []layoutPart
	appendChunk := func(chunk []byte) {
		rest := chunk
		for len(rest) > 0 {
			bestIdx := -1
			var bestMarker []byte
			var bestKind layoutPartKind
			for _, m := range markers {
				if idx := bytes.Index(rest, m.marker); idx >= 0 && (bestIdx < 0 || idx < bestIdx) {
					bestIdx = idx
					bestMarker = m.marker
					bestKind = m.kind
				}
			}
			if bestIdx < 0 {
				lit := make([]byte, len(rest))
				copy(lit, rest)
				parts = append(parts, layoutPart{kind: layoutPartLiteral, bytes: lit})
				break
			}
			if bestIdx > 0 {
				lit := make([]byte, bestIdx)
				copy(lit, rest[:bestIdx])
				parts = append(parts, layoutPart{kind: layoutPartLiteral, bytes: lit})
			}
			parts = append(parts, layoutPart{kind: bestKind})
			rest = rest[bestIdx+len(bestMarker):]
		}
	}
	for i, slot := range slots {
		appendChunk(chunks[i])
		parts = append(parts, layoutPart{kind: layoutPartToken, slot: slot})
	}
	appendChunk(chunks[len(chunks)-1])
	return &LayoutShell{
		parts:     parts,
		expiresAt: time.Now().Add(ttl),
	}, true
}

// Render splices title, sidebar, body, and fresh session tokens into w.
func (s *LayoutShell) Render(w *bytes.Buffer, tokens *PageTokens, title, sidebar, body []byte) {
	for _, p := range s.parts {
		switch p.kind {
		case layoutPartLiteral:
			w.Write(p.bytes)
		case layoutPartTitle:
			w.Write(title)
		case layoutPartSidebar:
			w.Write(sidebar)
		case layoutPartBody:
			w.Write(body)
		case layoutPartToken:
			switch p.slot.kind {
			case slotCSPNonce:
				w.WriteString(tokens.CSPNonce())
			case slotCSRFForm:
				w.WriteString(tokens.Form(p.slot.formAction, p.slot.formMethod))
			default:
				w.WriteString(tokens.Global())
			}
		}
	}
}

// LayoutShellCache is a bounded thread-safe cache of compiled LayoutShells.
type LayoutShellCache struct {
	mu         sync.RWMutex
	maxEntries int
	entries    map[string]*LayoutShell
}

// NewLayoutShellCache creates a LayoutShellCache bounded to maxEntries.
func NewLayoutShellCache(maxEntries int) *LayoutShellCache {
	if maxEntries <= 0 {
		maxEntries = 128
	}
	return &LayoutShellCache{
		maxEntries: maxEntries,
		entries:    make(map[string]*LayoutShell),
	}
}

// Get returns a non-expired LayoutShell for key, if present.
func (c *LayoutShellCache) Get(key string) (*LayoutShell, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.RLock()
	shell, ok := c.entries[key]
	c.mu.RUnlock()
	if !ok || time.Now().After(shell.expiresAt) {
		return nil, false
	}
	return shell, true
}

// Set stores shell under key, evicting an entry if maxEntries is reached.
func (c *LayoutShellCache) Set(key string, shell *LayoutShell) {
	if c == nil || shell == nil {
		return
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
	c.entries[key] = shell
	c.mu.Unlock()
}
