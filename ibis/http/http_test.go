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
	"time"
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

func TestHostPolicyAndCSP(t *testing.T) {
	policy := NewHostPolicy(
		[]string{"ducien.com", ".example.local"},
		[]string{`^(?:.*\.trycloudflare\.com)$`, `(?i)^(?:dev\.internal)$`},
		[]string{"10.0.0.0/8", "fd00::/8"},
		true,
	)
	for _, tc := range []struct {
		host string
		want bool
	}{
		{"ducien.com", true},
		{"DUCIEN.COM:3000", true},
		{"example.local", true},
		{"app.example.local", true},
		{"foo.trycloudflare.com", true},
		{"DEV.INTERNAL", true},
		{"10.1.2.3:8080", true},
		{"[fd00::1]:3000", true},
		{"unknown.test", false},
	} {
		req := httptest.NewRequest(http.MethodGet, "http://"+tc.host+"/", nil)
		if got := policy.Allows(req); got != tc.want {
			t.Errorf("HostPolicy.Allows(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}

	dynamicOnly := NewHostPolicy(nil, nil, nil, true)
	if dynamicOnly.Allows(httptest.NewRequest(http.MethodGet, "http://ducien.com/", nil)) {
		t.Fatal("dynamicOnly HostPolicy should return false so Rails handles it")
	}

	// Static CSP header
	rec := httptest.NewRecorder()
	WriteCSPHeader(rec, "Content-Security-Policy", "default-src 'self'", nil)
	if got := rec.Header().Get("Content-Security-Policy"); got != "default-src 'self'" {
		t.Fatalf("static CSP header = %q", got)
	}

	// Nonce CSP header (reuses single per-request nonce)
	tokens := &PageTokens{}
	n1 := tokens.CSPNonce()
	n2 := tokens.CSPNonce()
	if n1 == "" || n1 != n2 {
		t.Fatalf("expected stable non-empty nonce, got %q / %q", n1, n2)
	}
	recNonce := httptest.NewRecorder()
	WriteCSPHeader(recNonce, "Content-Security-Policy-Report-Only", "script-src 'self' 'nonce-__IBIS_CSP_NONCE__'", tokens)
	if got := recNonce.Header().Get("Content-Security-Policy-Report-Only"); got != "script-src 'self' 'nonce-"+n1+"'" {
		t.Fatalf("nonce CSP header = %q", got)
	}
}

func TestSegmentConstraintExcludeAndZeroAlloc(t *testing.T) {
	rt := NewRouter(nil)
	rt.HandlePattern("/:shortcode", func(w http.ResponseWriter, _ *http.Request, p Params) error {
		_, _ = w.Write([]byte("org:" + p.Get("shortcode")))
		return nil
	}, SegmentConstraint{
		Param:   "shortcode",
		Pattern: regexp.MustCompile(`^(?:[A-Za-z][A-Za-z0-9\-]{1,54}[A-Za-z0-9])$`),
		Exclude: regexp.MustCompile(`^(?:(?i)(privacy|terms|about|api))$`),
	})

	for _, rejected := range []string{"/privacy", "/PRIVACY", "/about", "/api", "/a"} {
		if rt.ServeFast(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, rejected, nil)) {
			t.Fatalf("expected %s to be rejected by Exclude/Pattern constraint", rejected)
		}
	}
	rec := httptest.NewRecorder()
	if !rt.ServeFast(rec, httptest.NewRequest(http.MethodGet, "/ducien-1", nil)) || rec.Body.String() != "org:ducien-1" {
		t.Fatalf("expected /ducien-1 to match, got %q", rec.Body.String())
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_, p, ok := rt.match("/ducien-1")
		if !ok || p.Get("shortcode") != "ducien-1" {
			t.Fatal("match failed")
		}
	}); allocs != 0 {
		t.Fatalf("exclude constraint match allocs = %v, want 0", allocs)
	}
}

func TestHasCookieAndPublicResponseCache(t *testing.T) {
	reqWith := httptest.NewRequest(http.MethodGet, "http://ducien.com/plans", nil)
	reqWith.Header.Set("Cookie", "prefs=1; session_id=abc123")
	if !HasCookie(reqWith, "session_id") || HasCookie(reqWith, "missing") {
		t.Fatalf("HasCookie unexpected result")
	}

	calls := 0
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path == "/fail" {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("down"))
			return
		}
		if r.URL.Path == "/private" {
			w.Header().Set("Cache-Control", "private, no-store")
			_, _ = w.Write([]byte("secret"))
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=60")
		_, _ = w.Write([]byte(`[{"code":"FREE"}]`))
	})

	cache := NewPublicResponseCache(16)
	// 1. Cache miss -> fallback executes
	rec1 := httptest.NewRecorder()
	r1 := httptest.NewRequest(http.MethodGet, "http://ducien.com/plans", nil)
	cache.Serve(rec1, r1, fallback, 60*time.Second, time.Now())
	if calls != 1 || rec1.Code != http.StatusOK || rec1.Body.String() != `[{"code":"FREE"}]` {
		t.Fatalf("miss failed: calls=%d code=%d body=%q", calls, rec1.Code, rec1.Body.String())
	}

	// 2. Cache hit -> fallback NOT called, ETag present
	rec2 := httptest.NewRecorder()
	r2 := httptest.NewRequest(http.MethodGet, "http://ducien.com/plans", nil)
	cache.Serve(rec2, r2, fallback, 60*time.Second, time.Now())
	etag := rec2.Header().Get("ETag")
	if calls != 1 || rec2.Code != http.StatusOK || etag == "" || rec2.Body.String() != `[{"code":"FREE"}]` {
		t.Fatalf("hit failed: calls=%d code=%d etag=%q", calls, rec2.Code, etag)
	}

	// 3. Conditional GET -> 304 Not Modified
	rec3 := httptest.NewRecorder()
	r3 := httptest.NewRequest(http.MethodGet, "http://ducien.com/plans", nil)
	r3.Header.Set("If-None-Match", etag)
	cache.Serve(rec3, r3, fallback, 60*time.Second, time.Now())
	if calls != 1 || rec3.Code != http.StatusNotModified || rec3.Body.Len() != 0 {
		t.Fatalf("304 failed: calls=%d code=%d len=%d", calls, rec3.Code, rec3.Body.Len())
	}

	// 4. HEAD on cached entry -> 200 with empty body
	recHead := httptest.NewRecorder()
	rHead := httptest.NewRequest(http.MethodHead, "http://ducien.com/plans", nil)
	cache.Serve(recHead, rHead, fallback, 60*time.Second, time.Now())
	if calls != 1 || recHead.Code != http.StatusOK || recHead.Body.Len() != 0 {
		t.Fatalf("HEAD failed: calls=%d code=%d len=%d", calls, recHead.Code, recHead.Body.Len())
	}

	// 5. Non-200 or private responses are not cached
	for _, p := range []string{"/fail", "/private"} {
		cache.Serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "http://ducien.com"+p, nil), fallback, 60*time.Second, time.Now())
		cache.Serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "http://ducien.com"+p, nil), fallback, 60*time.Second, time.Now())
	}
	if calls != 5 {
		t.Fatalf("expected uncacheable routes to hit fallback every time, calls=%d", calls)
	}
}

func TestAnonymousHTMLCacheAndWardenSalt(t *testing.T) {
	codec, err := NewSessionCodec(SessionConfig{
		SecretKeyBase: strings.Repeat("b", 64),
		CookieName:    "_app_session",
	})
	if err != nil {
		t.Fatal(err)
	}

	calls := 0
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path == "/form" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<meta name="csrf-token" content="ORIG"><form><input type="hidden" name="authenticity_token" value="FORM"></form>`))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Link", `</app.css>; rel=preload; as=style; nopush`)
		_, _ = w.Write([]byte(`<html><head><meta name="csrf-token" content="ORIG-CSRF" /></head><body>Privacy</body></html>`))
	})

	cache := NewAnonymousHTMLCache(16)
	// 1. Miss delegates to fallback and caches
	rec1 := httptest.NewRecorder()
	r1 := httptest.NewRequest(http.MethodGet, "http://ducien.com/en/privacy", nil)
	cache.Serve(rec1, r1, codec, fallback, 60*time.Second, time.Now())
	if calls != 1 || rec1.Code != http.StatusOK || !strings.Contains(rec1.Body.String(), "ORIG-CSRF") {
		t.Fatalf("miss failed: calls=%d code=%d body=%q", calls, rec1.Code, rec1.Body.String())
	}

	// 2. Hit splices fresh CSRF token without calling fallback
	rec2 := httptest.NewRecorder()
	r2 := httptest.NewRequest(http.MethodGet, "http://ducien.com/en/privacy", nil)
	cache.Serve(rec2, r2, codec, fallback, 60*time.Second, time.Now())
	body2 := rec2.Body.String()
	etag2 := rec2.Header().Get("ETag")
	if calls != 1 || rec2.Code != http.StatusOK || strings.Contains(body2, "ORIG-CSRF") || !strings.Contains(body2, "<body>Privacy</body>") || etag2 == "" {
		t.Fatalf("hit failed: calls=%d code=%d etag=%q body=%q", calls, rec2.Code, etag2, body2)
	}

	// 3. Static HTML without CSRF meta tag -> 304 Not Modified on If-None-Match
	staticFB := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body>Static</body></html>`))
	})
	cache.Serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "http://ducien.com/static", nil), codec, staticFB, 60*time.Second, time.Now())
	recS := httptest.NewRecorder()
	cache.Serve(recS, httptest.NewRequest(http.MethodGet, "http://ducien.com/static", nil), codec, staticFB, 60*time.Second, time.Now())
	rec3 := httptest.NewRecorder()
	r3 := httptest.NewRequest(http.MethodGet, "http://ducien.com/static", nil)
	r3.Header.Set("If-None-Match", recS.Header().Get("ETag"))
	cache.Serve(rec3, r3, codec, staticFB, 60*time.Second, time.Now())
	if rec3.Code != http.StatusNotModified {
		t.Fatalf("304 failed: code=%d", rec3.Code)
	}

	// 4. HEAD -> 200 with empty body
	recHead := httptest.NewRecorder()
	rHead := httptest.NewRequest(http.MethodHead, "http://ducien.com/en/privacy", nil)
	cache.Serve(recHead, rHead, codec, fallback, 60*time.Second, time.Now())
	if calls != 1 || recHead.Code != http.StatusOK || recHead.Body.Len() != 0 {
		t.Fatalf("HEAD failed: calls=%d code=%d len=%d", calls, recHead.Code, recHead.Body.Len())
	}

	// 5. HTML containing authenticity_token is NOT cached
	cache.Serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "http://ducien.com/form", nil), codec, fallback, 60*time.Second, time.Now())
	cache.Serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "http://ducien.com/form", nil), codec, fallback, 60*time.Second, time.Now())
	if calls != 3 {
		t.Fatalf("expected /form not to be cached, calls=%d", calls)
	}

	// 6. Authenticated/extra cookie bypasses cache
	rAuth := httptest.NewRequest(http.MethodGet, "http://ducien.com/en/privacy", nil)
	rAuth.Header.Set("Cookie", "_app_session=invalid-or-logged-in")
	cache.Serve(httptest.NewRecorder(), rAuth, codec, fallback, 60*time.Second, time.Now())
	if calls != 4 {
		t.Fatalf("expected authenticated cookie to bypass cache, calls=%d", calls)
	}

	// 7. VerifyWardenSalt
	enc := "$2a$12$R9h/cIPz0gi.URNNX3kh2OPST9/PgBkqquzi.Ss7KIUgO2t0jWMUW"
	if !VerifyWardenSalt(enc, enc[:29]) || VerifyWardenSalt(enc, "$2a$12$wrongwrongwrongwrongwr") {
		t.Fatal("VerifyWardenSalt check failed")
	}
}

func TestBuildInfoEndpoint(t *testing.T) {
	oldPath, oldInfo := InfoPath, Info
	defer func() { InfoPath, Info = oldPath, oldInfo }()

	InfoPath = "/__ibis_info"
	SetBuildInfo(BuildInfo{
		IbisVersion:   "0.1.0-dev",
		SchemaVersion: 1,
		RailsVersion:  "8.1.4.1",
		Environment:   "production",
		NativeRoutes:  6,
		TotalRoutes:   830,
	})
	rt := NewRouter(nil)
	rec := httptest.NewRecorder()
	if !rt.ServeFast(rec, httptest.NewRequest(http.MethodGet, "/__ibis_info", nil)) {
		t.Fatal("expected ServeFast to handle /__ibis_info")
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"schema_version":1`) || !strings.Contains(rec.Body.String(), `"native_routes":6`) {
		t.Fatalf("unexpected /__ibis_info response: %d %q", rec.Code, rec.Body.String())
	}
}
