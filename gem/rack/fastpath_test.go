package rack

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sync/atomic"
	"testing"
)

func TestFastRouterAndRailsHealthHandler(t *testing.T) {
	var checkCalls atomic.Int32
	var failCheck atomic.Bool

	fr := NewFastRouter()
	fr.Handle("/up", RailsHealthHandler(func(ctx context.Context) error {
		checkCalls.Add(1)
		if failCheck.Load() {
			return errors.New("db down")
		}
		return nil
	}))

	// 1. Healthy GET /up -> handled natively in Go.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/up", nil)
	if !fr.Serve(rec, req) {
		t.Fatal("expected /up GET to be handled")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != string(railsHealthBody) {
		t.Fatalf("body = %q, want %q", got, string(railsHealthBody))
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}

	// 2. Failing health check -> falls back to Ruby Rack (returns false).
	failCheck.Store(true)
	rec2 := httptest.NewRecorder()
	if fr.Serve(rec2, req) {
		t.Fatal("expected /up to fall back when health check fails")
	}

	// 3. POST /up or query string -> falls back.
	failCheck.Store(false)
	if fr.Serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/up", nil)) {
		t.Fatal("expected POST to fall back")
	}
	if fr.Serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/up?verbose=1", nil)) {
		t.Fatal("expected query string to fall back")
	}
	if checkCalls.Load() != 2 {
		t.Fatalf("checkCalls = %d, want 2", checkCalls.Load())
	}
}

func TestGuardedHTMLCacheAndFallback(t *testing.T) {
	var fallbackCalls atomic.Int32
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackCalls.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Request-Id", "req-123")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<html><head><meta name="csrf-token" content="OLD_META_TOKEN"></head><body><form><input type="hidden" name="authenticity_token" value="OLD_FORM_TOKEN" autocomplete="off"></form></body></html>`))
	})

	cache := NewGuardedHTMLCache(fallback)
	fr := NewFastRouter()
	fr.Handle("/en/about", cache.Handler("/en/about"))

	// 1. Cold cookie-free GET populates cache via fallback.
	rec1 := httptest.NewRecorder()
	if !fr.Serve(rec1, httptest.NewRequest(http.MethodGet, "/en/about", nil)) {
		t.Fatal("expected cold GET to be handled via populate")
	}
	if fallbackCalls.Load() != 1 {
		t.Fatalf("fallbackCalls = %d, want 1", fallbackCalls.Load())
	}

	// 2. Warm cookie-free GET serves from Go cache with fresh 88-char masked CSRF token.
	rec2 := httptest.NewRecorder()
	if !fr.Serve(rec2, httptest.NewRequest(http.MethodGet, "/en/about", nil)) {
		t.Fatal("expected warm GET to be handled from cache")
	}
	if fallbackCalls.Load() != 1 {
		t.Fatalf("expected no fallback call on warm hit, got %d", fallbackCalls.Load())
	}
	body2 := rec2.Body.String()
	metaRe := regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)"`)
	formRe := regexp.MustCompile(`name="authenticity_token" value="([^"]+)"`)
	m1 := metaRe.FindStringSubmatch(body2)
	f1 := formRe.FindStringSubmatch(body2)
	if len(m1) != 2 || len(m1[1]) != 88 {
		t.Fatalf("unexpected meta csrf token: %v", m1)
	}
	if len(f1) != 2 || f1[1] != m1[1] {
		t.Fatalf("expected form token to match meta token (%q), got %v", m1[1], f1)
	}

	// 3. Another warm GET gets a different token.
	rec3 := httptest.NewRecorder()
	if !fr.Serve(rec3, httptest.NewRequest(http.MethodGet, "/en/about", nil)) {
		t.Fatal("expected second warm GET to be handled")
	}
	m2 := metaRe.FindStringSubmatch(rec3.Body.String())
	if len(m2) != 2 || m2[1] == m1[1] {
		t.Fatalf("expected fresh token per request, got %q == %q", m2[1], m1[1])
	}

	// 4. Request with Cookie or query string falls back to Ruby Rack.
	reqCookie := httptest.NewRequest(http.MethodGet, "/en/about", nil)
	reqCookie.AddCookie(&http.Cookie{Name: "_session", Value: "abc"})
	if fr.Serve(httptest.NewRecorder(), reqCookie) {
		t.Fatal("expected request with Cookie to fall back")
	}
	if fr.Serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/en/about?x=1", nil)) {
		t.Fatal("expected request with query string to fall back")
	}

	// 5. Invalidate forces next GET to re-run fallback.
	cache.Invalidate()
	rec4 := httptest.NewRecorder()
	if !fr.Serve(rec4, httptest.NewRequest(http.MethodGet, "/en/about", nil)) {
		t.Fatal("expected post-invalidate GET to populate and serve")
	}
	if fallbackCalls.Load() != 2 {
		t.Fatalf("fallbackCalls = %d, want 2", fallbackCalls.Load())
	}
}

func TestServeStaticPropshaftImmutableHeaders(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "app-abc123.js"), []byte("console.log(1);"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "robots.txt"), []byte("User-agent: *\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	recAsset := httptest.NewRecorder()
	if !serveStaticOrHealth(recAsset, httptest.NewRequest(http.MethodGet, "/assets/app-abc123.js", nil), "", dir) {
		t.Fatal("expected /assets/app-abc123.js to be served")
	}
	if cc := recAsset.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Fatalf("asset Cache-Control = %q", cc)
	}

	recRobots := httptest.NewRecorder()
	if !serveStaticOrHealth(recRobots, httptest.NewRequest(http.MethodGet, "/robots.txt", nil), "", dir) {
		t.Fatal("expected /robots.txt to be served")
	}
	if cc := recRobots.Header().Get("Cache-Control"); cc != "" {
		t.Fatalf("robots.txt Cache-Control = %q, want empty", cc)
	}
}
