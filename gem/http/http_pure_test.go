//go:build oruby_pure

package http

import (
	"testing"

	_ "github.com/oruby/oruby/gem/regexp"
	"github.com/oruby/oruby/pure"
)

func TestHTTPPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("http"); err != nil {
		t.Fatalf("require http: %v", err)
	}

	httpMod, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("HTTP"))
	if err != nil {
		t.Fatalf("HTTP const: %v", err)
	}
	srvCls, err := mrb.ConstGet(httpMod.Class(), mrb.Intern("Server"))
	if err != nil {
		t.Fatalf("HTTP::Server const: %v", err)
	}
	srv, err := mrb.Funcall(srvCls, "new", mrb.StrNew("127.0.0.1:0"))
	if err != nil || srv.IsNil() {
		t.Fatalf("HTTP::Server.new = %v, %v", srv, err)
	}
}
