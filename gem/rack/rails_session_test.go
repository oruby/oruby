package rack

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRailsSessionMinterRoundTripAndCSRFUnmask(t *testing.T) {
	secret := strings.Repeat("0123456789abcdef", 8)
	minter, err := NewRailsSessionMinter(RailsSessionConfig{
		SecretKeyBase: secret,
		CookieName:    "_tal_session",
	})
	if err != nil {
		t.Fatal(err)
	}

	setCookie, maskedCSRF, err := minter.Mint()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(setCookie, "_tal_session=") || !strings.Contains(setCookie, "httponly") {
		t.Fatalf("unexpected Set-Cookie: %q", setCookie)
	}
	cookieVal := strings.TrimPrefix(strings.Split(setCookie, ";")[0], "_tal_session=")

	sess, err := minter.Decrypt(cookieVal)
	if err != nil {
		t.Fatal(err)
	}
	sid, _ := sess["session_id"].(string)
	rawCSRFStr, _ := sess["_csrf_token"].(string)
	if len(sid) != 32 || len(rawCSRFStr) != 43 {
		t.Fatalf("unexpected session fields: sid=%q csrf=%q", sid, rawCSRFStr)
	}

	// Unmask maskedCSRF (88-char standard base64 -> 32-byte pad + 32-byte xored)
	// and verify pad ^ xored == decoded rawCSRF.
	maskedRaw, err := base64.StdEncoding.DecodeString(maskedCSRF)
	if err != nil || len(maskedRaw) != 64 {
		t.Fatalf("unexpected maskedCSRF decode: len=%d err=%v", len(maskedRaw), err)
	}
	rawCSRF, err := base64.RawURLEncoding.DecodeString(rawCSRFStr)
	if err != nil || len(rawCSRF) != 32 {
		t.Fatalf("unexpected rawCSRF decode: len=%d err=%v", len(rawCSRF), err)
	}
	for i := 0; i < 32; i++ {
		if got := maskedRaw[i] ^ maskedRaw[32+i]; got != rawCSRF[i] {
			t.Fatalf("CSRF unmask mismatch at byte %d: got %02x, want %02x", i, got, rawCSRF[i])
		}
	}
}

func TestGuardedHTMLCacheWithRailsSessionMinter(t *testing.T) {
	secret := strings.Repeat("0123456789abcdef", 8)
	minter, err := NewRailsSessionMinter(RailsSessionConfig{
		SecretKeyBase: secret,
	})
	if err != nil {
		t.Fatal(err)
	}

	var fallbackCalls atomic.Int32
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackCalls.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Set-Cookie", "_tal_session=placeholder; path=/; httponly; samesite=lax")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<html><head><meta name="csrf-token" content="RUBY_TOK"></head><body><form><input type="hidden" name="authenticity_token" value="RUBY_TOK"></form></body></html>`))
	})

	cache := NewGuardedHTMLCache(fallback)
	cache.SetSessionMinter(minter)
	h := cache.Handler("/en/privacy")

	// 1. Cold request populates cache and learns cookie name "_tal_session".
	rec1 := httptest.NewRecorder()
	if !h(rec1, httptest.NewRequest(http.MethodGet, "/en/privacy", nil)) {
		t.Fatal("expected cold request to be handled")
	}
	if fallbackCalls.Load() != 1 {
		t.Fatalf("fallbackCalls = %d, want 1", fallbackCalls.Load())
	}

	// 2. Warm request serves from Go with a freshly minted Set-Cookie and matching CSRF token.
	rec2 := httptest.NewRecorder()
	if !h(rec2, httptest.NewRequest(http.MethodGet, "/en/privacy", nil)) {
		t.Fatal("expected warm request to be handled")
	}
	if fallbackCalls.Load() != 1 {
		t.Fatalf("expected warm hit not to call fallback, got %d", fallbackCalls.Load())
	}
	sc := rec2.Header().Get("Set-Cookie")
	if !strings.HasPrefix(sc, "_tal_session=") {
		t.Fatalf("expected minted _tal_session Set-Cookie, got %q", sc)
	}
	cookieVal := strings.TrimPrefix(strings.Split(sc, ";")[0], "_tal_session=")
	sess, err := minter.Decrypt(cookieVal)
	if err != nil {
		t.Fatalf("Decrypt minted cookie failed: %v", err)
	}
	m := regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)"`).FindStringSubmatch(rec2.Body.String())
	if len(m) != 2 {
		t.Fatalf("missing csrf meta tag in %q", rec2.Body.String())
	}
	maskedRaw, _ := base64.StdEncoding.DecodeString(m[1])
	rawCSRF, _ := base64.RawURLEncoding.DecodeString(sess["_csrf_token"].(string))
	for i := 0; i < 32; i++ {
		if maskedRaw[i]^maskedRaw[32+i] != rawCSRF[i] {
			t.Fatalf("warm HTML CSRF token does not match minted cookie at byte %d", i)
		}
	}
}

func BenchmarkRailsSessionMint(b *testing.B) {
	minter, err := NewRailsSessionMinter(RailsSessionConfig{
		SecretKeyBase: strings.Repeat("0123456789abcdef", 8),
		CookieName:    "_tal_session",
	})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, _, err := minter.Mint(); err != nil {
			b.Fatal(err)
		}
	}
}
