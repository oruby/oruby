//go:build oruby_pure

package stdlib_test

import (
	"path/filepath"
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
	fileutils := mrb.ModuleGet("FileUtils").Value()
	commands, err := mrb.Funcall(fileutils, "commands")
	if err != nil {
		t.Fatal(err)
	}
	hasMkdir, err := mrb.Funcall(commands, "include?", mrb.StrNew("mkdir_p"))
	if err != nil || !hasMkdir.IsTrue() {
		t.Fatalf("FileUtils.commands should include mkdir_p: %v (%v)", hasMkdir, err)
	}
	// RbConfig::CONFIG names the running executable as RbConfig.ruby does
	// (rake's FileUtils::RUBY = File.join(bindir, ruby_install_name + EXEEXT))
	rc := mrb.ModuleGet("RbConfig")
	cfg, _ := mrb.ConstGet(rc, mrb.Intern("CONFIG"))
	get := func(k string) string { return mrb.String(mrb.HashGet(cfg, mrb.StrNew(k))) }
	ruby, err := mrb.Funcall(rc.Value(), "ruby")
	if err != nil {
		t.Fatal(err)
	}
	if got := filepath.Join(get("bindir"), get("ruby_install_name")+get("EXEEXT")); got != mrb.String(ruby) {
		t.Fatalf("bindir/ruby_install_name = %q, RbConfig.ruby = %q", got, mrb.String(ruby))
	}
	if get("ruby_version") != "4.1.0" || get("MAJOR") != "4" {
		t.Fatalf("ruby_version %q MAJOR %q", get("ruby_version"), get("MAJOR"))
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
