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
