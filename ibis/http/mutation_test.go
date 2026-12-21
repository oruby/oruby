package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestVerifyCSRFAndParseMutationForm(t *testing.T) {
	codec, err := NewSessionCodec(SessionConfig{SecretKeyBase: strings.Repeat("a", 128), CookieName: "_blog_session"})
	if err != nil {
		t.Fatal(err)
	}
	cookie, page, err := codec.MintPage()
	if err != nil {
		t.Fatal(err)
	}

	// Both per-form and global CSRF tokens verify.
	formTok := page.Form("/articles", "POST")
	globalTok := page.Global()
	if !page.VerifyCSRF(formTok, "/articles", "POST") {
		t.Fatal("expected per-form CSRF token to verify")
	}
	if !page.VerifyCSRF(globalTok, "/articles", "POST") {
		t.Fatal("expected global CSRF token to verify")
	}
	if page.VerifyCSRF(formTok, "/comments", "POST") {
		t.Fatal("per-form token for /articles must not verify for /comments")
	}
	if page.VerifyCSRF("bad-token", "/articles", "POST") {
		t.Fatal("invalid token must fail")
	}

	// ParseMutationForm parses valid form and rejects turbo-stream / wrong host.
	body := "authenticity_token=" + formTok + "&article%5Btitle%5D=Hello"
	req := httptest.NewRequest(http.MethodPost, "http://example.test/articles", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", strings.SplitN(cookie, ";", 2)[0])
	form, tok, ok := ParseMutationForm(req, []string{"example.test"})
	if !ok || tok != formTok || form.Get("article[title]") != "Hello" {
		t.Fatalf("ParseMutationForm failed: ok=%v tok=%q form=%v", ok, tok, form)
	}

	reqTurbo := httptest.NewRequest(http.MethodPost, "http://example.test/articles", strings.NewReader(body))
	reqTurbo.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqTurbo.Header.Set("Accept", "text/vnd.turbo-stream.html, text/html")
	if _, _, ok := ParseMutationForm(reqTurbo, []string{"example.test"}); ok {
		t.Fatal("turbo-stream request should fall back")
	}

	reqHost := httptest.NewRequest(http.MethodPost, "http://other.test/articles", strings.NewReader(body))
	reqHost.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if _, _, ok := ParseMutationForm(reqHost, []string{"example.test"}); ok {
		t.Fatal("unlisted host should fall back")
	}
}

func TestValidateStringAndWriteMutationRedirect(t *testing.T) {
	if !ValidateString("Hello", true, 3, 10, nil) {
		t.Fatal("expected valid string")
	}
	if ValidateString("   ", true, 0, 0, nil) {
		t.Fatal("blank string should fail presence")
	}
	if ValidateString("ab", false, 3, 10, nil) {
		t.Fatal("short string should fail minLen")
	}
	if ValidateString("abcdefghijk", false, 3, 10, nil) {
		t.Fatal("long string should fail maxLen")
	}
	if !ValidateString("draft", true, 0, 0, []string{"draft", "published"}) || ValidateString("archived", true, 0, 0, []string{"draft", "published"}) {
		t.Fatal("inclusion check failed")
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "http://example.test/articles", nil)
	WriteMutationRedirect(rec, req, "/articles/42", http.StatusSeeOther, time.Now())
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/articles/42" || rec.Header().Get("X-Request-Id") == "" {
		t.Fatalf("unexpected redirect response: %d %v", rec.Code, rec.Header())
	}
}
