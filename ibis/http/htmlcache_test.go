package http

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSplitHTMLTokensWithForms(t *testing.T) {
	body := []byte(`<html><head><meta name="csrf-token" content="OLD_GLOBAL"><meta name="csp-nonce" content="OLD_NONCE"><script nonce="OLD_NONCE">ok()</script></head><body>` +
		`<form action="/n/mark_all_read" method="post"><input type="hidden" name="authenticity_token" value="OLD_POST" /></form>` +
		`<form action="/n/42?from=list" method="post"><input type="hidden" name="_method" value="delete" /><input value="OLD_DEL" type="hidden" name="authenticity_token" /></form>` +
		`</body></html>`)
	chunks, slots, ok := splitHTMLTokensWithForms(body)
	if !ok {
		t.Fatal("expected splitHTMLTokensWithForms to succeed")
	}
	if len(slots) != 5 || len(chunks) != 6 {
		t.Fatalf("expected 5 slots and 6 chunks, got %d slots %d chunks", len(slots), len(chunks))
	}
	if slots[0].kind != slotCSRFGlobal || slots[1].kind != slotCSPNonce || slots[2].kind != slotCSPNonce {
		t.Fatalf("unexpected header slots: %+v", slots[:3])
	}
	if slots[3].kind != slotCSRFForm || slots[3].formAction != "/n/mark_all_read" || slots[3].formMethod != "post" {
		t.Fatalf("unexpected post form slot: %+v", slots[3])
	}
	if slots[4].kind != slotCSRFForm || slots[4].formAction != "/n/42" || slots[4].formMethod != "delete" {
		t.Fatalf("unexpected delete form slot: %+v", slots[4])
	}
}

func TestAuthenticatedHTMLCacheHitMissAndInvalidation(t *testing.T) {
	codec, err := NewSessionCodec(SessionConfig{
		SecretKeyBase: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		CookieName:    "_test_session",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, tokens, err := codec.MintPage()
	if err != nil {
		t.Fatal(err)
	}

	calls := 0
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><meta name="csrf-token" content="STALE"></head><body><form method="post" action="/n/mark_all_read"><input type="hidden" name="authenticity_token" value="STALE_FORM"></form><p>calls=` + string(rune('0'+calls)) + `</p></body></html>`))
	})

	cache := NewAuthenticatedHTMLCache(16)
	req := httptest.NewRequest(http.MethodGet, "/u/notifications", nil)
	req.Host = "example.test"
	req.Header.Set("Accept", "text/html")

	// 1. Miss -> calls fallback
	w1 := httptest.NewRecorder()
	cache.Serve(w1, req, "", tokens, fallback, "v1", 60*time.Second, time.Now())
	if calls != 1 || w1.Code != http.StatusOK {
		t.Fatalf("expected 1 fallback call and 200, got calls=%d code=%d", calls, w1.Code)
	}

	// 2. Hit with same version key -> splices fresh tokens without fallback
	w2 := httptest.NewRecorder()
	cache.Serve(w2, req, "", tokens, fallback, "v1", 60*time.Second, time.Now())
	if calls != 1 || w2.Code != http.StatusOK {
		t.Fatalf("expected cache hit (calls=1), got calls=%d code=%d", calls, w2.Code)
	}
	b2 := w2.Body.String()
	if strings.Contains(b2, "STALE") || strings.Contains(b2, "STALE_FORM") {
		t.Fatalf("expected fresh CSRF tokens spliced, got: %s", b2)
	}
	etag := w2.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag on cached response")
	}

	// 3. Second hit reuses cached template without fallback and splices fresh distinct tokens
	w3 := httptest.NewRecorder()
	cache.Serve(w3, req, "", tokens, fallback, "v1", 60*time.Second, time.Now())
	if w3.Code != http.StatusOK || calls != 1 {
		t.Fatalf("expected 200 without fallback, got code=%d calls=%d", w3.Code, calls)
	}
	if w3.Body.String() == b2 {
		t.Fatal("expected fresh per-request CSRF mask on second hit")
	}

	// 4. Version key change -> miss
	w4 := httptest.NewRecorder()
	cache.Serve(w4, req, "", tokens, fallback, "v2", 60*time.Second, time.Now())
	if calls != 2 {
		t.Fatalf("expected miss on version change (calls=2), got calls=%d", calls)
	}

	// 5. Global invalidation -> miss
	InvalidateAllAuthHTMLCaches()
	w5 := httptest.NewRecorder()
	cache.Serve(w5, req, "", tokens, fallback, "v2", 60*time.Second, time.Now())
	if calls != 3 {
		t.Fatalf("expected miss after InvalidateAllAuthHTMLCaches (calls=3), got calls=%d", calls)
	}
}

func TestLayoutShellCacheRender(t *testing.T) {
	codec, err := NewSessionCodec(SessionConfig{
		SecretKeyBase: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		CookieName:    "_test_session",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, tokens, err := codec.MintPage()
	if err != nil {
		t.Fatal(err)
	}

	raw := []byte(`<html><head><title>__IBIS_LAYOUT_TITLE__</title><meta name="csrf-token" content="X"></head><body><aside>__IBIS_LAYOUT_SIDEBAR__</aside><main>__IBIS_LAYOUT_BODY__</main></body></html>`)
	shell, ok := SplitLayoutShell(raw, 60*time.Second)
	if !ok {
		t.Fatal("expected SplitLayoutShell to succeed")
	}
	lc := NewLayoutShellCache(8)
	lc.Set("k1", shell)
	gotShell, ok := lc.Get("k1")
	if !ok {
		t.Fatal("expected LayoutShellCache hit")
	}
	var buf bytes.Buffer
	gotShell.Render(&buf, tokens, []byte("Notifications"), []byte("<nav>Menu</nav>"), []byte("<p>Body</p>"))
	out := buf.String()
	if !strings.Contains(out, "<title>Notifications</title>") || !strings.Contains(out, "<aside><nav>Menu</nav></aside>") || !strings.Contains(out, "<main><p>Body</p></main>") || strings.Contains(out, `content="X"`) {
		t.Fatalf("unexpected rendered layout: %s", out)
	}
}

func TestAuthenticatedHTMLCachePerFormCSRFVerification(t *testing.T) {
	codec, err := NewSessionCodec(SessionConfig{
		SecretKeyBase: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		CookieName:    "_test_session",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, tokens, err := codec.MintPage()
	if err != nil {
		t.Fatal(err)
	}

	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><meta name="csrf-token" content="OLD"></head><body>` +
			`<form method="post" action="/n/mark_all_read"><input type="hidden" name="authenticity_token" value="OLD1"></form>` +
			`<form method="post" action="/n/42"><input type="hidden" name="_method" value="delete"><input type="hidden" name="authenticity_token" value="OLD2"></form>` +
			`</body></html>`))
	})

	cache := NewAuthenticatedHTMLCache(8)
	req := httptest.NewRequest(http.MethodGet, "/n", nil)
	req.Host = "example.test"
	req.Header.Set("Accept", "text/html")

	// Prime cache
	cache.Serve(httptest.NewRecorder(), req, "", tokens, fallback, "v1", 60*time.Second, time.Now())

	// Hit cache with fresh tokens and verify both form CSRF tokens against VerifyCSRF
	w := httptest.NewRecorder()
	cache.Serve(w, req, "", tokens, fallback, "v1", 60*time.Second, time.Now())
	body := w.Body.String()
	matches := htmlInputTagRx.FindAllString(body, -1)
	var postTok, delTok string
	for _, tag := range matches {
		if nm := htmlAttrNameRx.FindStringSubmatch(tag); nm != nil && nm[1] == "authenticity_token" {
			if vm := htmlAttrValueRx.FindStringSubmatch(tag); vm != nil {
				if postTok == "" {
					postTok = vm[1]
				} else {
					delTok = vm[1]
				}
			}
		}
	}
	if !tokens.VerifyCSRF(postTok, "/n/mark_all_read", http.MethodPost) {
		t.Fatalf("spliced POST form CSRF token failed VerifyCSRF: %q", postTok)
	}
	if !tokens.VerifyCSRF(delTok, "/n/42", http.MethodDelete) {
		t.Fatalf("spliced DELETE form CSRF token failed VerifyCSRF: %q", delTok)
	}
}

func TestAuthenticatedJSONCache(t *testing.T) {
	calls := 0
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"ok":true,"n":` + string(rune('0'+calls)) + `}`))
	})

	cache := NewAuthenticatedJSONCache(16)
	req := httptest.NewRequest(http.MethodGet, "/w/mobile/home", nil)

	// 1. Miss -> fallback
	w1 := httptest.NewRecorder()
	cache.Serve(w1, req, fallback, "k1", 60*time.Second, time.Now())
	if w1.Code != 200 || calls != 1 || !strings.Contains(w1.Body.String(), `"n":1`) {
		t.Fatalf("unexpected miss response: code=%d calls=%d body=%q", w1.Code, calls, w1.Body.String())
	}

	// 2. Hit -> cached
	w2 := httptest.NewRecorder()
	cache.Serve(w2, req, fallback, "k1", 60*time.Second, time.Now())
	if w2.Code != 200 || calls != 1 || !strings.Contains(w2.Body.String(), `"n":1`) {
		t.Fatalf("unexpected hit response: code=%d calls=%d body=%q", w2.Code, calls, w2.Body.String())
	}
	etag := w2.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag on cached JSON hit")
	}

	// 3. 304 Not Modified on If-None-Match
	reqINM := httptest.NewRequest(http.MethodGet, "/w/mobile/home", nil)
	reqINM.Header.Set("If-None-Match", etag)
	w3 := httptest.NewRecorder()
	cache.Serve(w3, reqINM, fallback, "k1", 60*time.Second, time.Now())
	if w3.Code != http.StatusNotModified || calls != 1 {
		t.Fatalf("expected 304 Not Modified without fallback, got code=%d calls=%d", w3.Code, calls)
	}

	// 4. Authorization header bypasses cache
	reqAuth := httptest.NewRequest(http.MethodGet, "/w/mobile/home", nil)
	reqAuth.Header.Set("Authorization", "Bearer jwt-token")
	w4 := httptest.NewRecorder()
	cache.Serve(w4, reqAuth, fallback, "k1", 60*time.Second, time.Now())
	if calls != 2 {
		t.Fatalf("expected Authorization header to bypass cache, calls=%d", calls)
	}

	// 5. InvalidateAllAuthHTMLCaches clears JSON caches too
	InvalidateAllAuthHTMLCaches()
	w5 := httptest.NewRecorder()
	cache.Serve(w5, req, fallback, "k1", 60*time.Second, time.Now())
	if calls != 3 {
		t.Fatalf("expected miss after InvalidateAllAuthHTMLCaches, calls=%d", calls)
	}
}

func TestAuthenticatedJSONCacheSeparatesFormats(t *testing.T) {
	calls := 0
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if strings.Contains(r.Header.Get("Accept"), "json") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<p>html</p>`))
	})
	cache := NewAuthenticatedJSONCache(16)
	serve := func(accept string) string {
		req := httptest.NewRequest(http.MethodGet, "/acme/p1/tickets/tasks", nil)
		req.Header.Set("Accept", accept)
		w := httptest.NewRecorder()
		cache.Serve(w, req, fallback, "k", time.Minute, time.Now())
		return w.Body.String()
	}
	serve("application/json")
	if body := serve("text/html"); body != `<p>html</p>` {
		t.Fatalf("HTML request got cached JSON: %q", body)
	}
	if body := serve("application/json"); body != `{"ok":true}` || calls != 2 {
		t.Fatalf("JSON hit = %q, calls = %d", body, calls)
	}
}
