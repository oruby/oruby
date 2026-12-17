//go:build oruby_pure

package ed25519_test

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/goext/ed25519"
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
	v, err := mrb.EvalString(pureScript, "ed25519.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != pureWant {
		t.Fatalf("got  %s\nwant %s", got, pureWant)
	}
}

const pureScript = `require "ed25519"
sk = Ed25519::SigningKey.new("\x2a".b * 32)
sig = sk.sign("msg")
r = [sk.verify_key.to_bytes.unpack1("H*"), sig.unpack1("H*"), sig.encoding.to_s, sk.verify_key.verify(sig, "msg")]
r << (sk.verify_key.verify(sig, "msg!") rescue $!.class)
r << (Ed25519::SigningKey.new("short") rescue $!.class)
r.inspect
`

const pureWant = `["197f6b23e16c8532c6abc838facd5ea789be0c76b2920334039bfa8b3d368d61", "1b41982c47beafb01832b89129c66178cd44d4a2ffe2a61432af558e0718ac7be4778f71dceb2fee4aa5eb046be643358ccab174bf91e6772f0e229ca1c60d08", "ASCII-8BIT", true, Ed25519::VerifyError, ArgumentError]`
