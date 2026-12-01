//go:build oruby_pure

package uri_test

import (
	"testing"

	_ "github.com/oruby/oruby/gem/regexp"
	_ "github.com/oruby/oruby/gem/uri"
	"github.com/oruby/oruby/pure"
)

func TestURIPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("uri"); err != nil {
		t.Fatalf("require uri: %v", err)
	}

	uriMod, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("URI"))
	if err != nil {
		t.Fatalf("URI const: %v", err)
	}

	u, err := mrb.Funcall(uriMod, "parse", mrb.StrNew("https://user:pass@example.com:8443/a/b?k=v&x=1#top"))
	if err != nil {
		t.Fatalf("URI.parse: %v", err)
	}

	checkStr := func(method, want string) {
		t.Helper()
		v, err := mrb.Funcall(u, method)
		if err != nil {
			t.Fatalf("u.%s: %v", method, err)
		}
		if v.String() != want {
			t.Fatalf("u.%s = %q, want %q", method, v.String(), want)
		}
	}
	checkStr("scheme", "https")
	checkStr("userinfo", "user:pass")
	checkStr("host", "example.com")
	checkStr("path", "/a/b")
	checkStr("query", "k=v&x=1")
	checkStr("fragment", "top")

	portV, err := mrb.Funcall(u, "port")
	if err != nil || portV.Int() != 8443 {
		t.Fatalf("u.port = %v, %v; want 8443", portV, err)
	}

	enc, err := mrb.Funcall(uriMod, "encode_www_form_component", mrb.StrNew("hello world+1"))
	if err != nil || enc.String() != "hello+world%2B1" {
		t.Fatalf("encode_www_form_component = %v, %v", enc, err)
	}
	dec, err := mrb.Funcall(uriMod, "decode_www_form_component", enc)
	if err != nil || dec.String() != "hello world+1" {
		t.Fatalf("decode_www_form_component = %v, %v", dec, err)
	}

	joined, err := mrb.Funcall(uriMod, "join", mrb.StrNew("https://example.com/a/b"), mrb.StrNew("../c?q=1"))
	if err != nil {
		t.Fatalf("URI.join: %v", err)
	}
	js, err := mrb.Funcall(joined, "to_s")
	if err != nil || js.String() != "https://example.com/c?q=1" {
		t.Fatalf("URI.join.to_s = %v, %v", js, err)
	}
}
