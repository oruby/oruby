//go:build oruby_pure

package erubi

import (
	"strings"
	"testing"

	"github.com/oruby/oruby/pure"
)

func TestErubiPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("erubi"); err != nil {
		t.Fatalf("require erubi: %v", err)
	}

	erubiMod, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("Erubi"))
	if err != nil {
		t.Fatalf("Erubi const: %v", err)
	}
	hRes, err := mrb.Funcall(erubiMod, "h", mrb.StrNew(`<a>"b"&'c'`))
	if err != nil || hRes.String() != `&lt;a&gt;&quot;b&quot;&amp;&#39;c&#39;` {
		t.Fatalf("Erubi.h = %v, %v", hRes, err)
	}

	engCls, err := mrb.ConstGet(erubiMod.Class(), mrb.Intern("Engine"))
	if err != nil {
		t.Fatalf("Erubi::Engine const: %v", err)
	}
	eng, err := mrb.Funcall(engCls, "new", mrb.StrNew("hi <%= name %>!"))
	if err != nil {
		t.Fatalf("Erubi::Engine.new: %v", err)
	}
	src, err := mrb.Funcall(eng, "src")
	if err != nil || !strings.Contains(src.String(), "hi ") || !strings.Contains(src.String(), "name") {
		t.Fatalf("Erubi::Engine#src = %v, %v", src, err)
	}
}
