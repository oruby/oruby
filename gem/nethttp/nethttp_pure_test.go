//go:build oruby_pure

package nethttp_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	_ "github.com/oruby/oruby/gem/io"
	_ "github.com/oruby/oruby/gem/nethttp"
	_ "github.com/oruby/oruby/gem/uri"
	"github.com/oruby/oruby/pure"
)

func TestOpenSSLPure(t *testing.T) {
	mrb := pure.Open()
	if _, err := mrb.Require("openssl"); err != nil {
		t.Fatalf("require openssl: %v", err)
	}

	ossl := mrb.ModuleGet("OpenSSL")
	digestCls, _ := mrb.ConstGet(ossl, mrb.Intern("Digest"))
	hmacCls, _ := mrb.ConstGet(ossl, mrb.Intern("HMAC"))
	randMod, _ := mrb.ConstGet(ossl, mrb.Intern("Random"))
	cipherCls, _ := mrb.ConstGet(ossl, mrb.Intern("Cipher"))
	kdfMod, _ := mrb.ConstGet(ossl, mrb.Intern("KDF"))
	pkeyMod, _ := mrb.ConstGet(ossl, mrb.Intern("PKey"))
	rsaCls, _ := mrb.ConstGet(pkeyMod.Class(), mrb.Intern("RSA"))

	// Digest::SHA256
	hex, err := mrb.Funcall(digestCls, "hexdigest", mrb.StrNew("SHA256"), mrb.StrNew("abc"))
	if err != nil {
		t.Fatalf("Digest.hexdigest: %v", err)
	}
	wantHex := "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if hex.String() != wantHex {
		t.Fatalf("Digest got %q, want %q", hex.String(), wantHex)
	}

	// HMAC.hexdigest
	hHex, err := mrb.Funcall(hmacCls, "hexdigest", mrb.StrNew("SHA256"), mrb.StrNew("key"), mrb.StrNew("msg"))
	if err != nil || len(hHex.String()) != 64 {
		t.Fatalf("HMAC.hexdigest: %v %v", hHex.String(), err)
	}

	// Random.random_bytes
	rb, err := mrb.Funcall(randMod, "random_bytes", pure.IntValue(16))
	if err != nil || len(rb.Bytes()) != 16 {
		t.Fatalf("Random.random_bytes: %d %v", len(rb.Bytes()), err)
	}

	// Cipher AES-256-CBC round-trip
	enc, err := mrb.Funcall(cipherCls, "new", mrb.StrNew("aes-256-cbc"))
	if err != nil {
		t.Fatalf("Cipher.new: %v", err)
	}
	_, _ = mrb.Funcall(enc, "encrypt")
	key, _ := mrb.Funcall(enc, "random_key")
	iv, _ := mrb.Funcall(enc, "random_iv")
	c1, _ := mrb.Funcall(enc, "update", mrb.StrNew("secret payload"))
	c2, _ := mrb.Funcall(enc, "final")
	ct := append(append([]byte(nil), c1.Bytes()...), c2.Bytes()...)

	dec, _ := mrb.Funcall(cipherCls, "new", mrb.StrNew("aes-256-cbc"))
	_, _ = mrb.Funcall(dec, "decrypt")
	_, _ = mrb.Funcall(dec, "key=", key)
	_, _ = mrb.Funcall(dec, "iv=", iv)
	p1, _ := mrb.Funcall(dec, "update", mrb.StrNewBytes(ct))
	p2, _ := mrb.Funcall(dec, "final")
	pt := string(append(append([]byte(nil), p1.Bytes()...), p2.Bytes()...))
	if pt != "secret payload" {
		t.Fatalf("Cipher round-trip got %q, want %q", pt, "secret payload")
	}

	// KDF.pbkdf2_hmac
	opts := mrb.HashNew()
	mrb.HashSet(opts, mrb.SymbolValue(mrb.Intern("salt")), mrb.StrNew("salty"))
	mrb.HashSet(opts, mrb.SymbolValue(mrb.Intern("iterations")), pure.IntValue(1000))
	mrb.HashSet(opts, mrb.SymbolValue(mrb.Intern("length")), pure.IntValue(32))
	mrb.HashSet(opts, mrb.SymbolValue(mrb.Intern("hash")), mrb.StrNew("sha256"))
	dk, err := mrb.Funcall(kdfMod, "pbkdf2_hmac", mrb.StrNew("password"), opts)
	if err != nil || len(dk.Bytes()) != 32 {
		t.Fatalf("KDF.pbkdf2_hmac: len=%d err=%v", len(dk.Bytes()), err)
	}

	// PKey::RSA sign / verify
	rsa, err := mrb.Funcall(rsaCls, "new", pure.IntValue(2048))
	if err != nil {
		t.Fatalf("RSA.new: %v", err)
	}
	sig, err := mrb.Funcall(rsa, "sign", mrb.StrNew("SHA256"), mrb.StrNew("hello"))
	if err != nil {
		t.Fatalf("RSA#sign: %v", err)
	}
	okV, err := mrb.Funcall(rsa, "verify", mrb.StrNew("SHA256"), sig, mrb.StrNew("hello"))
	if err != nil || !okV.Bool() {
		t.Fatalf("RSA#verify: ok=%v err=%v", okV.Bool(), err)
	}
}

func TestNetHTTPPure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "hello from httptest")
	}))
	defer srv.Close()

	mrb := pure.Open()
	if _, err := mrb.Require("net/http"); err != nil {
		if !pure.GemExists("socket") {
			t.Skip("gem/socket not ported to pure yet")
		}
		t.Fatalf("require net/http: %v", err)
	}
	uriMod := mrb.ModuleGet("URI").Value()
	u, err := mrb.Funcall(uriMod, "parse", mrb.StrNew(srv.URL))
	if err != nil {
		t.Fatalf("URI.parse: %v", err)
	}
	netMod := mrb.ModuleGet("Net")
	httpCls, _ := mrb.ConstGet(netMod, mrb.Intern("HTTP"))
	body, err := mrb.Funcall(httpCls, "get", u)
	if err != nil {
		t.Fatalf("Net::HTTP.get: %v", err)
	}
	if body.String() != "hello from httptest" {
		t.Fatalf("Net::HTTP.get got %q", body.String())
	}
}
