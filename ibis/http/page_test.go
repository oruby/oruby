package http

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestPageSessionTokensAndReuse(t *testing.T) {
	codec, err := NewSessionCodec(SessionConfig{SecretKeyBase: strings.Repeat("a", 128), CookieName: "_blog_session"})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "http://example.test/entries/1", nil)
	cookie, page, err := codec.PageSession(r)
	if err != nil {
		t.Fatal(err)
	}
	for label, token := range map[string]string{"!real_csrf_token": page.Global(), "/entries/1#delete": page.Form("/entries/1", "DELETE")} {
		masked, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil || len(masked) != 64 {
			t.Fatalf("invalid masked token length: %d, %v", len(masked), err)
		}
		for i := range 32 {
			masked[i+32] ^= masked[i]
		}
		mac := hmac.New(sha256.New, page.raw[:])
		mac.Write([]byte(label))
		if !hmac.Equal(masked[32:], mac.Sum(nil)) {
			t.Fatal("wrong Rails CSRF token")
		}
	}
	r.Header.Set("Cookie", strings.SplitN(cookie, ";", 2)[0])
	newCookie, reused, err := codec.PageSession(r)
	if err != nil || newCookie != "" || reused.raw != page.raw {
		t.Fatalf("session not reused: %v", err)
	}
	r.Header.Set("Cookie", strings.SplitN(cookie, ";", 2)[0]+"; other=1")
	if _, _, err := codec.PageSession(r); err == nil {
		t.Fatal("unexpected cookie should fall back")
	}
	if newCookie, reused, err := codec.CompiledPageSession(r); err != nil || newCookie != "" || reused.raw != page.raw {
		t.Fatalf("compiled page should reuse the session with other cookies: %v", err)
	}
	if _, _, err := codec.CompiledPageSession(r, "member_id"); err == nil {
		t.Fatal("anonymous cookie should never satisfy a session guard")
	}
	r.Header.Set("Cookie", "_ga=GA1.1.1; "+strings.SplitN(cookie, ";", 2)[0]+"; _gid=x")
	if newCookie, reused, err := codec.PageSession(r); err != nil || newCookie != "" || reused.raw != page.raw {
		t.Fatalf("analytics cookies should be ignored: %v", err)
	}
	r.Header.Set("Cookie", "_ga=GA1.1.1")
	if newCookie, _, err := codec.PageSession(r); err != nil || newCookie == "" {
		t.Fatalf("analytics-only request should mint a session: %v", err)
	}
	r.Header.Set("Cookie", strings.SplitN(cookie, ";", 2)[0]+"; "+strings.SplitN(cookie, ";", 2)[0])
	if _, _, err := codec.PageSession(r); err == nil {
		t.Fatal("duplicate session cookie should fall back")
	}
	if _, _, err := codec.CompiledPageSession(r); err == nil {
		t.Fatal("duplicate session cookie must also fall back on compiled pages")
	}
	name, value, _ := strings.Cut(strings.SplitN(cookie, ";", 2)[0], "=")
	for _, header := range []string{name + `="` + value + `"`, "other=1;\t" + name + "=" + value, name + "=" + value + " ; other=1"} {
		r.Header.Set("Cookie", header)
		if _, _, err := codec.CompiledPageSession(r); err == nil {
			t.Fatal("cookie that Rack would parse differently must fall back")
		}
	}
	if _, err := codec.Decrypt("YQ==--Yg==--Yw=="); err == nil {
		t.Fatal("invalid nonce should be rejected")
	}
}

func TestNativeHTMLBrowserGuard(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "http://example.test/entries/1", nil)
	r.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36")
	r.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	if !AnonymousHTML(r, []string{"example.test"}, true) {
		t.Fatal("modern browser HTML navigation should be supported")
	}
	if AnonymousHTML(r, nil, false) {
		t.Fatal("unknown browser policy should fall back")
	}
	r.Header.Set("Turbo-Frame", "entries")
	if AnonymousHTML(r, nil, true) {
		t.Fatal("Turbo frame request should fall back")
	}
	r.Header.Del("Turbo-Frame")
	r.Header.Set("User-Agent", strings.Replace(r.UserAgent(), "130.0", "90.0", 1))
	if AnonymousHTML(r, nil, true) {
		t.Fatal("old browser should fall back")
	}
}

func TestExplicitJSONPage(t *testing.T) {
	router := NewRouter(nil)
	router.HandlePattern("/entries/:id.json", func(w http.ResponseWriter, r *http.Request, p Params) error {
		if p.Get("id") != "42" || !AnonymousJSON(r, nil, false) {
			return ErrFallback
		}
		WriteJSONPage(w, r, []byte(`{"id":42}`), time.Now())
		return nil
	}, SegmentConstraint{Param: "id", Pattern: regexp.MustCompile("^[0-9]+$")})
	req := httptest.NewRequest(http.MethodGet, "http://example.test/entries/42.json", nil)
	req.Header.Set("Accept", "application/json")
	w := httptest.NewRecorder()
	if !router.ServeFast(w, req) || w.Header().Get("Content-Type") != "application/json; charset=utf-8" ||
		w.Header().Get("Vary") != "" || w.Header().Get("Set-Cookie") != "" || w.Body.String() != `{"id":42}` {
		t.Fatalf("unexpected JSON response: %v %s", w.Header(), w.Body.String())
	}
	for _, path := range []string{"/entries/42", "/entries/42.html", "/entries/42.json?q=1", "/entries/abc.json"} {
		req := httptest.NewRequest(http.MethodGet, "http://example.test"+path, nil)
		if router.ServeFast(httptest.NewRecorder(), req) {
			t.Fatalf("unexpected native path %s", path)
		}
	}
}

func TestBrowserAuthenticationRequest(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "http://example.test/catalog/items", nil)
	r.Header.Set("Accept", "text/html")
	if !BrowserAuthenticationRequest(r) {
		t.Fatal("ordinary HTML request should be admitted")
	}
	for _, name := range []string{"Authorization", "X-HTTP-Authorization", "X_HTTP_AUTHORIZATION", "Redirect-X-HTTP-Authorization", "Content-Type", "X-Requested-With"} {
		r.Header.Set(name, "value")
		if BrowserAuthenticationRequest(r) {
			t.Fatalf("%s should use Rails", name)
		}
		r.Header.Del(name)
	}
	r.Header.Add("Accept", "application/json")
	if BrowserAuthenticationRequest(r) {
		t.Fatal("multiple Accept headers should use Rails")
	}
	r.Header.Set("Accept", "text/html")
	r.URL.Path = "/catalog/items.json"
	if BrowserAuthenticationRequest(r) {
		t.Fatal("explicit format should use Rails")
	}
}
