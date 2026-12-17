//go:build oruby_pure

package nio4r_test

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/goext/nio4r"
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
	v, err := mrb.EvalString(pureScript, "nio4r.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != pureWant {
		t.Fatalf("got  %s\nwant %s", got, pureWant)
	}
}

const pureScript = `require "nio"
bb = NIO::ByteBuffer.new(8)
bb << "abc"
r = [bb.position, bb.limit, bb.capacity, bb.remaining]
bb.flip
r << bb.get(3) << bb.position << bb.remaining
r << ((NIO::ByteBuffer.new(2) << "abc") rescue $!.class)
sel = NIO::Selector.new
r << sel.select(0) << sel.empty?
r.inspect
`

const pureWant = `[3, 8, 8, 5, "abc", 3, 0, NIO::ByteBuffer::OverflowError, nil, true]`
