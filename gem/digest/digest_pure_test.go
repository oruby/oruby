//go:build oruby_pure

package digest_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/gem/digest"
	oruby "github.com/oruby/oruby/rt"
)

func evalDigestPure(t *testing.T, code string) {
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

func TestDigestPure(t *testing.T) {
	evalDigestPure(t, `
require "digest"
raise "md5" unless Digest::MD5.hexdigest("abc") == "900150983cd24fb0d6963f7d28e17f72"
raise "sha1" unless Digest::SHA1.hexdigest("abc") == "a9993e364706816aba3e25717850c26c9cd0d89d"
raise "sha256" unless Digest::SHA256.hexdigest("abc") == "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
d = Digest::SHA256.new
d << "ab"
d2 = d.dup
d << "c"
d2 << "c"
raise "dup" unless d.hexdigest == d2.hexdigest
`)
}
