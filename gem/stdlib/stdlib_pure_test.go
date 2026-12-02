//go:build oruby_pure

package stdlib_test

import (
	"testing"

	_ "github.com/oruby/oruby/gem/stdlib"
	"github.com/oruby/oruby/pure"
)

func TestStdlibPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	for _, feat := range []string{
		"securerandom",
		"pathname",
		"fileutils",
		"delegate",
		"forwardable",
		"singleton",
		"tmpdir",
		"tempfile",
		"tsort",
		"timeout",
		"optparse",
		"benchmark",
		"cgi/escape",
		"stringio",
		"monitor",
		"rbconfig",
		"etc",
		"logger",
		"ipaddr",
		"erb",
		"ostruct",
		"socket",
		"process",
	} {
		if _, err := mrb.Require(feat); err != nil {
			t.Fatalf("require %q failed: %v", feat, err)
		}
	}

	sr, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("SecureRandom"))
	if err != nil {
		t.Fatalf("ConstGet SecureRandom: %v", err)
	}
	hexVal, err := mrb.Funcall(sr.Value(), "hex", pure.IntValue(8))
	if err != nil {
		t.Fatalf("SecureRandom.hex(8) failed: %v", err)
	}
	hex := hexVal.String()
	if len(hex) != 16 {
		t.Fatalf("SecureRandom.hex(8) len = %d, want 16 (%q)", len(hex), hex)
	}

	cgiMod, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("CGI"))
	if err != nil {
		t.Fatalf("ConstGet CGI: %v", err)
	}
	esc := mrb.Call(cgiMod, "escapeHTML", "<a>&b").String()
	if esc != "&lt;a&gt;&amp;b" {
		t.Fatalf("CGI.escapeHTML = %q", esc)
	}
}
