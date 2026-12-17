package rack

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAuthHTMLCacheHitFallbackAndInvalidation(t *testing.T) {
	secret := "test_secret_key_base_0123456789abcdef0123456789abcdef"
	minter, err := NewRailsSessionMinter(RailsSessionConfig{
		SecretKeyBase: secret,
		CookieName:    "_tal_session",
	})
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := NewRailsSignedCookieVerifier(RailsSignedCookieConfig{SecretKeyBase: secret})
	if err != nil {
		t.Fatal(err)
	}

	// Mint a real _tal_session cookie + extract its raw _csrf_token.
	setCookie, _, err := minter.Mint()
	if err != nil {
		t.Fatal(err)
	}
	talCookieVal := setCookie[len("_tal_session="):]
	if i := len(talCookieVal); i > 0 {
		for idx := 0; idx < len(talCookieVal); idx++ {
			if talCookieVal[idx] == ';' {
				talCookieVal = talCookieVal[:idx]
				break
			}
		}
	}

	// Sign a session_id=11 cookie.
	data := base64.StdEncoding.EncodeToString([]byte(`{"_rails":{"message":"MTE=","exp":null,"pur":"cookie.session_id"}}`))
	mac := hmac.New(sha1.New, verifier.key)
	_, _ = mac.Write([]byte(data))
	sidCookieVal := url.QueryEscape(data) + "--" + hex.EncodeToString(mac.Sum(nil))

	var rubyCalls atomic.Int32
	var version atomic.Value
	version.Store("v1")
	var validSession atomic.Bool
	validSession.Store(true)

	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rubyCalls.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<html><head><meta name="csrf-token" content="RUBY_TOKEN"></head><body><h1>User 1 ` + version.Load().(string) + `</h1><input name="authenticity_token" value="RUBY_TOKEN"></body></html>`))
	})

	cache := NewAuthHTMLCache(AuthHTMLCacheConfig{
		Fallback:       fallback,
		SessionMinter:  minter,
		SignedVerifier: verifier,
		AuthCheck: func(ctx context.Context, sessionID int64, r *http.Request) (string, string, bool) {
			if !validSession.Load() || sessionID != 11 {
				return "", "", false
			}
			return "u:1", version.Load().(string), true
		},
		TTL: 5 * time.Second,
	})
	cache.RegisterRoute("/benchorg/bench1")

	makeReq := func(method string) *http.Request {
		req := httptest.NewRequest(method, "/benchorg/bench1", nil)
		req.AddCookie(&http.Cookie{Name: "session_id", Value: sidCookieVal})
		req.AddCookie(&http.Cookie{Name: "_tal_session", Value: talCookieVal})
		return req
	}

	// 1. First GET populates via fallback.
	rec1 := httptest.NewRecorder()
	if !cache.Serve(rec1, makeReq(http.MethodGet)) {
		t.Fatal("expected Serve to handle first GET")
	}
	if rubyCalls.Load() != 1 {
		t.Fatalf("rubyCalls=%d, want 1", rubyCalls.Load())
	}

	// 2. Concurrent GETs hit cache and re-mask CSRF token without calling Ruby.
	var wg sync.WaitGroup
	tokens := make([]string, 8)
	reMeta := regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)"`)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			rec := httptest.NewRecorder()
			if !cache.Serve(rec, makeReq(http.MethodGet)) {
				t.Errorf("expected cache hit")
				return
			}
			if rec.Code != http.StatusOK {
				t.Errorf("status=%d, want 200", rec.Code)
			}
			m := reMeta.FindSubmatch(rec.Body.Bytes())
			if len(m) != 2 {
				t.Errorf("missing csrf-token meta")
				return
			}
			tokens[idx] = string(m[1])
			if tokens[idx] == "RUBY_TOKEN" {
				t.Errorf("expected re-masked token, got RUBY_TOKEN")
			}
		}(i)
	}
	wg.Wait()
	if rubyCalls.Load() != 1 {
		t.Fatalf("expected rubyCalls to stay 1 on cache hits, got %d", rubyCalls.Load())
	}
	if tokens[0] == tokens[1] {
		t.Fatalf("expected distinct per-request masked CSRF tokens, got identical %q", tokens[0])
	}

	// 3. Version bump triggers re-population from Ruby.
	version.Store("v2")
	rec2 := httptest.NewRecorder()
	if !cache.Serve(rec2, makeReq(http.MethodGet)) {
		t.Fatal("expected Serve to handle versioned miss")
	}
	if rubyCalls.Load() != 2 {
		t.Fatalf("rubyCalls=%d, want 2", rubyCalls.Load())
	}

	// 4. POST invalidates user cache and returns false for Ruby fallback.
	recPost := httptest.NewRecorder()
	if cache.Serve(recPost, makeReq(http.MethodPost)) {
		t.Fatal("expected POST to return false for Ruby fallback")
	}
	rec3 := httptest.NewRecorder()
	if !cache.Serve(rec3, makeReq(http.MethodGet)) {
		t.Fatal("expected Serve after POST invalidation")
	}
	if rubyCalls.Load() != 3 {
		t.Fatalf("rubyCalls=%d, want 3 after POST invalidation", rubyCalls.Load())
	}

	// 5. Revoked session falls back to Ruby (Serve returns false).
	validSession.Store(false)
	recRevoked := httptest.NewRecorder()
	if cache.Serve(recRevoked, makeReq(http.MethodGet)) {
		t.Fatal("expected revoked session to fall back to Ruby")
	}
}

func TestAuthHTMLCacheSafeSetCookie(t *testing.T) {
	secret := "test_secret_key_base_0123456789abcdef0123456789abcdef"
	minter, err := NewRailsSessionMinter(RailsSessionConfig{
		SecretKeyBase: secret,
		CookieName:    "_tal_session",
	})
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := NewRailsSignedCookieVerifier(RailsSignedCookieConfig{SecretKeyBase: secret})
	if err != nil {
		t.Fatal(err)
	}

	setCookie, _, err := minter.Mint()
	if err != nil {
		t.Fatal(err)
	}
	talCookieVal := setCookie[len("_tal_session="):]
	for idx := 0; idx < len(talCookieVal); idx++ {
		if talCookieVal[idx] == ';' {
			talCookieVal = talCookieVal[:idx]
			break
		}
	}

	data := base64.StdEncoding.EncodeToString([]byte(`{"_rails":{"message":"MTE=","exp":null,"pur":"cookie.session_id"}}`))
	mac := hmac.New(sha1.New, verifier.key)
	_, _ = mac.Write([]byte(data))
	sidCookieVal := url.QueryEscape(data) + "--" + hex.EncodeToString(mac.Sum(nil))

	var rubyCalls atomic.Int32
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rubyCalls.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/safe-refresh" {
			sc, _, _ := minter.Mint()
			w.Header().Add("Set-Cookie", sc)
		} else {
			w.Header().Add("Set-Cookie", "session_id=other; path=/")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<html><head><meta name="csrf-token" content="RUBY_TOKEN"></head><body>OK</body></html>`))
	})

	cache := NewAuthHTMLCache(AuthHTMLCacheConfig{
		Fallback:       fallback,
		SessionMinter:  minter,
		SignedVerifier: verifier,
		AuthCheck: func(ctx context.Context, sessionID int64, r *http.Request) (string, string, bool) {
			return "u:1", "v1", true
		},
		TTL: 5 * time.Second,
	})
	cache.RegisterRoute("/safe-refresh")
	cache.RegisterRoute("/other-cookie")

	makeReq := func(path string) *http.Request {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: "session_id", Value: sidCookieVal})
		req.AddCookie(&http.Cookie{Name: "_tal_session", Value: talCookieVal})
		return req
	}

	// Flash-free _tal_session Set-Cookie refresh MUST be cached.
	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		if !cache.Serve(rec, makeReq("/safe-refresh")) {
			t.Fatalf("expected Serve to handle /safe-refresh #%d", i)
		}
	}
	if rubyCalls.Load() != 1 {
		t.Fatalf("expected /safe-refresh to be cached (rubyCalls=%d, want 1)", rubyCalls.Load())
	}

	// Non-auth Set-Cookie (e.g. session_id) MUST NOT be cached.
	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		if !cache.Serve(rec, makeReq("/other-cookie")) {
			t.Fatalf("expected Serve to handle /other-cookie #%d", i)
		}
	}
	if rubyCalls.Load() != 3 {
		t.Fatalf("expected /other-cookie not to be cached (rubyCalls=%d, want 3)", rubyCalls.Load())
	}
}
