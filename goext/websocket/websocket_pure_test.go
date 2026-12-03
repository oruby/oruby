//go:build oruby_pure

package websocket_test

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/goext/websocket"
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
	v, err := mrb.EvalString(pureScript, "websocket.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != pureWant {
		t.Fatalf("got  %s\nwant %s", got, pureWant)
	}
}

const pureScript = `require "websocket_mask"
mask = "\x37\xfa\x21\x3d".b
masked = WebSocket::Mask.mask("Hello".b, mask)
s = "unchanged"
[masked.unpack1("H*"), masked.encoding.to_s, WebSocket::Mask.mask(masked, mask), WebSocket::Mask.mask(s, nil).equal?(s), WebSocket::Mask.mask(("a" * 13).b, mask).unpack1("H*")].inspect
`

const pureWant = `["7f9f4d5158", "ASCII-8BIT", "Hello", true, "569b405c569b405c569b405c56"]`
