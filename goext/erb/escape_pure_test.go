//go:build oruby_pure

package erb_test

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/goext/erb"
	"github.com/oruby/oruby/pure"
)

func TestHTMLEscapePure(t *testing.T) {
	orubyc, err := filepath.Abs(filepath.Join("..", "..", "bin", "orubyc"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	sub := pure.NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(sub)
	v, err := mrb.EvalString(escapeScript, "escape.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != escapeWant {
		t.Fatalf("got  %s\nwant %s", got, escapeWant)
	}
}
