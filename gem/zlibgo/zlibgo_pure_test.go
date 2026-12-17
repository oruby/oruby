//go:build oruby_pure

package zlibgo

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	oruby "github.com/oruby/oruby/rt"
)

func evalZlibGoPure(t *testing.T, code string) {
	t.Helper()
	mrbc, err := filepath.Abs("../../mruby/build/host/bin/mrbc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mrbc); err != nil {
		t.Skip("mrbc not built (run make)")
	}
	dir := t.TempDir()
	rb := filepath.Join(dir, "t.rb")
	out := filepath.Join(dir, "t.mrb")
	if err := os.WriteFile(rb, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command(mrbc, "-o", out, rb).CombinedOutput(); err != nil {
		t.Fatalf("mrbc: %v\n%s", err, b)
	}
	bin, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	if _, err := mrb.LoadIrepBytes(bin); err != nil {
		t.Fatalf("%v\ncode:\n%s", err, code)
	}
}

func TestZlibGoPure(t *testing.T) {
	evalZlibGoPure(t, `
require "zlibgo"
raise "crc32" unless ZlibGo.crc32("hello") == 907060870
raise "adler32" unless ZlibGo.adler32("hello") == 103547413
c = ZlibGo::Deflate.deflate("hello world" * 10)
raise "inflate" unless ZlibGo::Inflate.inflate(c) == ("hello world" * 10)
`)
}

func TestZlibGoReusedInflateReader(t *testing.T) {
	evalZlibGoPure(t, `
require "zlibgo"
one = "first stream" * 300
two = "second stream" * 600
compressed = ZlibGo.deflate(one)
other = ZlibGo.deflate(two)
stream = ZlibGo::Inflate.new
out = stream.inflate(compressed.byteslice(0, 5))
raise "interleaved inflate" unless ZlibGo.inflate(other) == two
out << stream.inflate(compressed.byteslice(5, compressed.bytesize) + "tail")
raise "partial inflate" unless out == one && stream.finished?
raise "trailing input" unless stream.total_in == compressed.bytesize && stream.finish == "tail"

damaged = compressed.dup
last = damaged.bytesize - 1
damaged.setbyte(last, damaged.getbyte(last) ^ 1)
begin
  ZlibGo.inflate(damaged)
  raise "expected a checksum error"
rescue ZlibGo::DataError
end
begin
  ZlibGo.inflate(compressed.byteslice(0, 1))
  raise "expected a truncated header error"
rescue ZlibGo::BufError
end
stream.reset
raise "state carried across readers" unless stream.inflate(other) == two
`)
}
