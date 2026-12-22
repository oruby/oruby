//go:build oruby_pure

package vips_test

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/goext/oruby-vips"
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
	v, err := mrb.EvalString(pureScript, "vips.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != pureWant {
		t.Fatalf("got  %s\nwant %s", got, pureWant)
	}
}

const pureScript = `require "vips"
img = Vips::Image.black(4, 3)
r = [img.width, img.height, img.bands]
png = img.write_to_buffer(".png")
r << png.byteslice(1, 3)
back = Vips::Image.new_from_buffer(png, "")
r << back.width << back.height
small = Vips::Image.black(40, 20).thumbnail_image(10)
r << small.width << small.height
r << img.crop(1, 1, 2, 2).width
r << Vips.block("VipsForeignLoadOpenslide", true) << Vips.block_untrusted(true)
r.inspect
`

const pureWant = `[4, 3, 1, "PNG", 4, 3, 10, 5, 2, nil, nil]`
