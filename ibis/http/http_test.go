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
