//go:build oruby_pure

package bcrypt_pbkdf_test

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/goext/bcrypt_pbkdf"
	"github.com/oruby/oruby/pure"
)

// TestPure runs a script through the eval compiler (bin/orubyc) on the pure
// runtime. The expected value is MRI 4.1's result with the gem's own C
// extension.
func TestPure(t *testing.T) {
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
	v, err := mrb.EvalString(pureScript, "bcrypt_pbkdf.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != pureWant {
		t.Fatalf("got  %s\nwant %s", got, pureWant)
	}
}

const pureScript = `require "bcrypt_pbkdf"
r = [BCryptPbkdf.key("password", "salt", 32, 4).unpack1("H*"), BCryptPbkdf.key("pass2", "salt2", 12, 2).unpack("C*")]
r << BCryptPbkdf.key("x", "y", 8, 1).encoding.to_s << (BCryptPbkdf.key("x", "y", 0, 1) rescue $!.class)
k = ->(*a) { (BCryptPbkdf.key(*a) rescue $!.class) }
r << [k.("x", "y", 8, 0), k.("", "y", 8, 1), k.("x", "", 8, 1), k.("x", "y", 1025, 1), k.("x", "y", 1024, 1).bytesize]
r.inspect
`

const pureWant = `["5bbf0cc293587f1c3635555c27796598d47e579071bf427e9d8fbe842aba34d9", [214, 14, 48, 162, 131, 206, 121, 176, 50, 104, 231, 252], "ASCII-8BIT", nil, [nil, nil, nil, nil, 1024]]`
