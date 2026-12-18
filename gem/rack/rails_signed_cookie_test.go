package rack

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"testing"
)

func TestRailsSignedCookieVerifierLiveCookie(t *testing.T) {
	secret := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	v, err := NewRailsSignedCookieVerifier(RailsSignedCookieConfig{SecretKeyBase: secret})
	if err != nil {
		t.Fatal(err)
	}

	// Real session_id cookie emitted by the Rails test application (Rails 8.1) for session id=11.
	liveCookie := "eyJfcmFpbHMiOnsibWVzc2FnZSI6Ik1URT0iLCJleHAiOiIyMDQ2LTEyLTA3VDEyOjI4OjAwLjAwMFoiLCJwdXIiOiJjb29raWUuc2Vzc2lvbl9pZCJ9fQ%3D%3D--5136a8cc147935ddd0d6a639029b29486ff8af1e"
	id, err := v.VerifyInt64(liveCookie, "session_id")
	if err != nil {
		t.Fatalf("VerifyInt64 failed: %v", err)
	}
	if id != 11 {
		t.Fatalf("got id=%d, want 11", id)
	}

	// Wrong purpose must fail.
	if _, err := v.VerifyInt64(liveCookie, "other_cookie"); err == nil {
		t.Fatal("expected purpose mismatch error")
	}

	// Tampered signature must fail.
	tampered := liveCookie[:len(liveCookie)-1] + "0"
	if _, err := v.VerifyInt64(tampered, "session_id"); err == nil {
		t.Fatal("expected signature mismatch error")
	}
}

func TestRailsSignedCookieVerifierSHA256AndExp(t *testing.T) {
	secret := "test_secret_key_base_0123456789abcdef"
	v, err := NewRailsSignedCookieVerifier(RailsSignedCookieConfig{SecretKeyBase: secret})
	if err != nil {
		t.Fatal(err)
	}

	sign := func(envJSON string) string {
		data := base64.StdEncoding.EncodeToString([]byte(envJSON))
		mac := hmac.New(sha256.New, v.key)
		_, _ = mac.Write([]byte(data))
		return url.QueryEscape(data) + "--" + hex.EncodeToString(mac.Sum(nil))
	}

	valid := sign(`{"_rails":{"message":"NDI=","exp":"2099-01-01T00:00:00Z","pur":"cookie.session_id"}}`)
	id, err := v.VerifyInt64(valid, "session_id")
	if err != nil || id != 42 {
		t.Fatalf("got id=%d err=%v, want 42, nil", id, err)
	}

	expired := sign(`{"_rails":{"message":"NDI=","exp":"2000-01-01T00:00:00Z","pur":"cookie.session_id"}}`)
	if _, err := v.VerifyInt64(expired, "session_id"); err == nil {
		t.Fatal("expected expired cookie error")
	}

	// Also verify SHA-1 signing works.
	data := base64.StdEncoding.EncodeToString([]byte(`{"_rails":{"message":"OTk=","exp":null,"pur":"cookie.session_id"}}`))
	mac1 := hmac.New(sha1.New, v.key)
	_, _ = mac1.Write([]byte(data))
	sha1Cookie := data + "--" + hex.EncodeToString(mac1.Sum(nil))
	id, err = v.VerifyInt64(sha1Cookie, "session_id")
	if err != nil || id != 99 {
		t.Fatalf("SHA-1 VerifyInt64 got id=%d err=%v, want 99, nil", id, err)
	}
}
