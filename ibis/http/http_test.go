package http

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestRouterExactPatternAndFallback(t *testing.T) {
	fallbackCalled := false
	rt := NewRouter(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackCalled = true
		w.WriteHeader(http.StatusAccepted)
	}))
	rt.Use(RequestID(), SecurityHeaders(), HostAuth([]string{"example.test"}))

	rt.HandleExact("/up", func(w http.ResponseWriter, r *http.Request, _ Params) error {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
		return nil
	})
	rt.HandlePattern("/:locale/privacy", func(w http.ResponseWriter, r *http.Request, p Params) error {
		if r.URL.Query().Get("fallback") == "1" {
			return ErrFallback
		}
		_, _ = w.Write([]byte("locale=" + p.Get("locale")))
		return nil
	}, SegmentConstraint{Param: "locale", Pattern: regexp.MustCompile(`^(en|sr)$`)})

	// 1. Exact route match
	req := httptest.NewRequest(http.MethodGet, "http://example.test/up", nil)
	rec := httptest.NewRecorder()
	rt.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "OK" {
		t.Fatalf("unexpected /up response: %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Request-Id") == "" || rec.Header().Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Fatalf("missing middleware headers: %v", rec.Header())
	}

	// 2. Pattern route match
	req = httptest.NewRequest(http.MethodGet, "http://example.test:8080/en/privacy", nil)
	rec = httptest.NewRecorder()
	rt.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "locale=en" {
		t.Fatalf("unexpected /en/privacy response: %d %q", rec.Code, rec.Body.String())
	}

	// 3. Constraint miss -> fallback
	fallbackCalled = false
	req = httptest.NewRequest(http.MethodGet, "http://example.test/fr/privacy", nil)
	rec = httptest.NewRecorder()
	rt.ServeHTTP(rec, req)
	if !fallbackCalled || rec.Code != http.StatusAccepted {
		t.Fatalf("expected fallback for /fr/privacy: called=%v code=%d", fallbackCalled, rec.Code)
	}

	// 4. Unknown host -> fallback
	fallbackCalled = false
	req = httptest.NewRequest(http.MethodGet, "http://custom.example.org/up", nil)
	rec = httptest.NewRecorder()
	rt.ServeHTTP(rec, req)
	if !fallbackCalled || rec.Code != http.StatusAccepted {
		t.Fatalf("expected fallback for custom host: called=%v code=%d", fallbackCalled, rec.Code)
	}

	// 5. Explicit ErrFallback -> fallback
	fallbackCalled = false
	req = httptest.NewRequest(http.MethodGet, "http://example.test/en/privacy?fallback=1", nil)
	rec = httptest.NewRecorder()
	rt.ServeHTTP(rec, req)
	if !fallbackCalled || rec.Code != http.StatusAccepted {
		t.Fatalf("expected fallback on ErrFallback: called=%v code=%d", fallbackCalled, rec.Code)
	}
}

func TestRouterDeclarationOrderPerVerbAndZeroAlloc(t *testing.T) {
	// Pattern registered BEFORE exact: pattern must win (Rails Journey precedence).
	r1 := NewRouter(nil)
	r1.HandlePattern("/:slug", func(w http.ResponseWriter, _ *http.Request, p Params) error {
		_, _ = w.Write([]byte("slug:" + p.Get("slug")))
		return nil
	})
	r1.HandleExact("/about", func(w http.ResponseWriter, _ *http.Request, _ Params) error {
		_, _ = w.Write([]byte("exact-about"))
		return nil
	})
	rec1 := httptest.NewRecorder()
	if !r1.ServeFast(rec1, httptest.NewRequest(http.MethodGet, "/about", nil)) || rec1.Body.String() != "slug:about" {
		t.Fatalf("pattern-first precedence failed: %q", rec1.Body.String())
	}

	// Exact registered BEFORE pattern: exact must win in O(1).
	r2 := NewRouter(nil)
	r2.HandleExact("/about", func(w http.ResponseWriter, _ *http.Request, _ Params) error {
		_, _ = w.Write([]byte("exact-about"))
		return nil
	})
	r2.HandlePattern("/:slug", func(w http.ResponseWriter, _ *http.Request, p Params) error {
		_, _ = w.Write([]byte("slug:" + p.Get("slug")))
		return nil
	})
	rec2 := httptest.NewRecorder()
	if !r2.ServeFast(rec2, httptest.NewRequest(http.MethodGet, "/about", nil)) || rec2.Body.String() != "exact-about" {
		t.Fatalf("exact-first precedence failed: %q", rec2.Body.String())
	}

	// Multi-verb dispatch & unregistered method counter.
	r2.Handle(http.MethodPost, "/articles/:id/comments", func(w http.ResponseWriter, _ *http.Request, p Params) error {
		_, _ = w.Write([]byte("post:" + p.Get("id")))
		return nil
	})
	recPost := httptest.NewRecorder()
	if !r2.ServeFast(recPost, httptest.NewRequest(http.MethodPost, "/articles/7/comments", nil)) || recPost.Body.String() != "post:7" {
		t.Fatalf("POST dispatch failed: %q", recPost.Body.String())
	}
	beforeMethod := Stats.Method.Load()
	if r2.ServeFast(httptest.NewRecorder(), httptest.NewRequest(http.MethodDelete, "/articles/7/comments", nil)) {
		t.Fatal("unregistered DELETE should fall back")
	}
	if Stats.Method.Load() != beforeMethod+1 {
		t.Fatal("expected Stats.Method increment for unregistered DELETE")
	}

	// Zero allocations on match (both exact and parameterized).
	if allocs := testing.AllocsPerRun(100, func() {
		_, _, ok := r2.match("/about")
		if !ok {
			t.Fatal("exact match failed")
		}
	}); allocs != 0 {
		t.Fatalf("exact match allocs = %v, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_, p, ok := r2.match("/hello")
		if !ok || p.Get("slug") != "hello" {
			t.Fatal("pattern match failed")
		}
	}); allocs != 0 {
		t.Fatalf("pattern match allocs = %v, want 0", allocs)
	}
}

func TestSessionCodecAndSignedCookie(t *testing.T) {
	secret := strings.Repeat("a", 64)
	codec, err := NewSessionCodec(SessionConfig{
		SecretKeyBase: secret,
		CookieName:    "_blog_session",
	})
	if err != nil {
		t.Fatalf("NewSessionCodec: %v", err)
	}
	setCookie, masked, err := codec.Mint()
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	if len(masked) != 88 {
		t.Fatalf("expected 88-byte masked CSRF, got %d", len(masked))
	}
	nv := strings.SplitN(setCookie, ";", 2)[0]
	val := strings.TrimPrefix(nv, "_blog_session=")
	sess, err := codec.Decrypt(val)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if sess["session_id"] == "" || sess["_csrf_token"] == "" {
		t.Fatalf("missing session fields: %+v", sess)
	}

	// Signed cookie verification
	verifier, err := NewSignedCookieVerifier(SignedCookieConfig{SecretKeyBase: secret})
	if err != nil {
		t.Fatalf("NewSignedCookieVerifier: %v", err)
	}
	inner := base64.StdEncoding.EncodeToString([]byte("42"))
	env := `{"_rails":{"message":"` + inner + `","exp":null,"pur":"cookie.session_id"}}`
	data := base64.StdEncoding.EncodeToString([]byte(env))
	mac := hmac.New(sha256.New, verifier.key)
	_, _ = mac.Write([]byte(data))
	signed := data + "--" + hex.EncodeToString(mac.Sum(nil))

	gotID, err := verifier.VerifyInt64(signed, "session_id")
	if err != nil {
		t.Fatalf("VerifyInt64: %v", err)
	}
	if gotID != 42 {
		t.Fatalf("gotID = %d, want 42", gotID)
	}
}

// Strict generated authentication admits only the Rails cookie purpose,
// configured digest, positive integer identity and unambiguous request syntax.
func TestSignedRequestInteger(t *testing.T) {
	verifier, err := NewSignedCookieVerifier(SignedCookieConfig{SecretKeyBase: strings.Repeat("a", 64)})
	if err != nil {
		t.Fatal(err)
	}
	sign := func(message, purpose, expiry string) string {
		envelope := `{"_rails":{"message":"` + base64.StdEncoding.EncodeToString([]byte(message)) + `","exp":` + expiry + `,"pur":"` + purpose + `"}}`
		data := base64.StdEncoding.EncodeToString([]byte(envelope))
		mac := hmac.New(sha256.New, verifier.key)
		_, _ = mac.Write([]byte(data))
		return data + "--" + hex.EncodeToString(mac.Sum(nil))
	}
	valid := sign("42", "cookie.login_ticket", "null")
	for _, tc := range []struct {
		name, header, digest string
		ok                   bool
	}{
		{"valid", "preferences=compact; login_ticket=" + valid, "SHA256", true},
		{"wrong digest", "login_ticket=" + valid, "SHA1", false},
		{"duplicate", "login_ticket=" + valid + "; login_ticket=" + valid, "SHA256", false},
		{"quoted", `login_ticket="` + valid + `"`, "SHA256", false},
		{"wrong purpose", "login_ticket=" + sign("42", "cookie.other", "null"), "SHA256", false},
		{"missing purpose", "login_ticket=" + sign("42", "", "null"), "SHA256", false},
		{"expired", "login_ticket=" + sign("42", "cookie.login_ticket", `"2000-01-01T00:00:00Z"`), "SHA256", false},
		{"negative", "login_ticket=" + sign("-42", "cookie.login_ticket", "null"), "SHA256", false},
		{"string", "login_ticket=" + sign(`"42"`, "cookie.login_ticket", "null"), "SHA256", false},
		{"tampered", "login_ticket=" + valid[:len(valid)-1] + "g", "SHA256", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.Header.Set("Cookie", tc.header)
			id, err := verifier.RequestInteger(r, "login_ticket", tc.digest)
			if tc.ok && (err != nil || id != 42) || !tc.ok && err == nil {
				t.Fatalf("RequestInteger = %d, %v", id, err)
			}
		})
	}
}
