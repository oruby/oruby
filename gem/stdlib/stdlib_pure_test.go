//go:build oruby_pure

package stdlib_test

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/gem/stdlib"
	"github.com/oruby/oruby/pure"
)

func TestOpen3Pure(t *testing.T) {
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	v, err := mrb.EvalString(`
require "open3"
out, err, status = Open3.capture3({ "OPEN3_TEST" => "value" }, "/bin/sh", "-c",
  'printf "%s" "$OPEN3_TEST"; printf diagnostic >&2; exit 7')
raise "capture" unless out == "value" && err == "diagnostic" && status.exitstatus == 7
out, status = Open3.capture2e("/bin/sh", "-c", "printf stdout; printf stderr >&2")
raise "merge" unless out == "stdoutstderr" && status.success?
Open3.popen3("/bin/sh", "-c", "cat; printf problem >&2; exit 4") do |input, output, errors, waiter|
  input.write("echo")
  input.close
  raise "pipes" unless output.read == "echo" && errors.read == "problem"
  raise "waiter" unless waiter.is_a?(Thread) && waiter.value.exitstatus == 4 &&
    waiter.value.pid == waiter.pid
end
true
`, "open3_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil || !v.IsTrue() {
		t.Fatalf("Open3: %v (%v)", v, err)
	}
}

func TestRationalArithmeticSequencePure(t *testing.T) {
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	v, err := mrb.EvalString(`
sequence = (0.0r..1.0r) % 0.1r
values = sequence.to_a
[sequence.class, values.length, values[1], values[-1]].inspect
`, "arithmetic_sequence_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != "[Enumerator::ArithmeticSequence, 11, (1/10), (1/1)]" {
		t.Fatalf("arithmetic sequence returned %s", got)
	}
}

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
	esc := mrb.Call(cgiMod, "escapeHTML", `<a>&b"'`).String()
	if esc != "&lt;a&gt;&amp;b&quot;&#39;" {
		t.Fatalf("CGI.escapeHTML = %q", esc)
	}
	// MRI's five named entities and numeric references only
	if u := mrb.Call(cgiMod, "unescapeHTML", "&quot;&#39;&#x41;&nbsp;").String(); u != `"'A&nbsp;` {
		t.Fatalf("CGI.unescapeHTML = %q", u)
	}
}

func TestFileUtilsPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("fileutils"); err != nil {
		t.Fatalf("require fileutils: %v", err)
	}

	fu := mrb.ModuleGet("FileUtils").Value()
	dir := filepath.Join(t.TempDir(), "nested", "dir")
	if _, err := mrb.Funcall(fu, "mkdir_p", mrb.StrNew(dir)); err != nil {
		t.Fatalf("FileUtils.mkdir_p: %v", err)
	}

	src := filepath.Join(dir, "a.txt")
	dst := filepath.Join(dir, "b.txt")
	if _, err := mrb.Funcall(fu, "touch", mrb.StrNew(src)); err != nil {
		t.Fatalf("FileUtils.touch: %v", err)
	}
	if _, err := mrb.Funcall(fu, "cp", mrb.StrNew(src), mrb.StrNew(dst)); err != nil {
		t.Fatalf("FileUtils.cp: %v", err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("stat %s: %v", src, err)
	}
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("stat %s: %v", dst, err)
	}

	parent := filepath.Dir(dir)
	if _, err := mrb.Funcall(fu, "rm_r", mrb.StrNew(parent)); err != nil {
		t.Fatalf("FileUtils.rm_r: %v", err)
	}
	if _, err := os.Stat(parent); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be removed, stat err = %v", parent, err)
	}
}

func TestFileUtilsOrbExternalPathPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("fileutils"); err != nil {
		t.Fatalf("require fileutils: %v", err)
	}
	appRoot := t.TempDir()
	mrb.SetOrbAppRoot(appRoot)

	fu := mrb.ModuleGet("FileUtils").Value()
	if _, err := mrb.Funcall(fu, "mkdir_p", mrb.StrNew("/@orb/0/tmp/sub")); err != nil {
		t.Fatalf("FileUtils.mkdir_p(/@orb/0/tmp/sub): %v", err)
	}
	if _, err := mrb.Funcall(fu, "touch", mrb.StrNew("/@orb/0/tmp/sub/secret.txt")); err != nil {
		t.Fatalf("FileUtils.touch(/@orb/0/tmp/sub/secret.txt): %v", err)
	}

	realFile := filepath.Join(appRoot, "tmp", "sub", "secret.txt")
	if _, err := os.Stat(realFile); err != nil {
		t.Fatalf("expected %s to exist on disk: %v", realFile, err)
	}
}

func TestSecureRandomBinaryAndFloatPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("securerandom"); err != nil {
		t.Fatal(err)
	}
	sr := mrb.ModuleGet("SecureRandom").Value()
	for _, method := range []string{"bytes", "random_bytes"} {
		for size := 0; size <= 64; size++ {
			s, err := mrb.Funcall(sr, method, pure.IntValue(int64(size)))
			if err != nil || !pure.StrBinary(s) || mrb.Call(s, "length").Int() != int64(size) {
				t.Fatalf("%s(%d) returned %q, %v", method, size, s.String(), err)
			}
		}
	}
	aboveHalf := false
	for range 64 {
		f, err := mrb.Funcall(sr, "random_number")
		if err != nil || !f.IsFloat() || f.Float() < 0 || f.Float() >= 1 {
			t.Fatalf("random_number = %v, %v", f, err)
		}
		aboveHalf = aboveHalf || f.Float() >= 0.5
	}
	if !aboveHalf {
		t.Fatal("random numbers stayed below 0.5")
	}
}

// TestOptionParserPure parses the way Rake (`ducien db:migrate`) does, with
// MRI's optparse.rb (gem/stdlib/ruby/optparse.rb)
func TestOptionParserPure(t *testing.T) {
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	if _, err := mrb.Require("optparse"); err != nil {
		t.Fatalf("require optparse: %v", err)
	}
	v, err := mrb.EvalString(`
opts = {}
p = OptionParser.new do |o|
  o.banner = "rake [-f rakefile] {options} targets..."
  o.on("--trace=[OUT]", "-t", "trace") { |v| opts[:trace] = v || true }
  o.on("-f", "--rakefile [FILENAME]", "file") { |v| opts[:file] = v }
  o.on("-j", "--jobs [NUMBER]", Integer, "jobs") { |v| opts[:jobs] = v }
  o.on("-I", "--libdir LIBDIR", "lib") { |v| (opts[:lib] ||= []) << v }
  o.on("-q", "--quiet") { opts[:quiet] = true }
  o.on_tail("-h", "--help") { opts[:help] = true }
end
rest = p.parse(%w[-f Rakefile --trace -j 4 -I lib db:migrate VERSION=1])
raise rest.inspect unless rest == %w[db:migrate VERSION=1]
raise opts.inspect unless opts == {file: "Rakefile", trace: true, jobs: 4, lib: ["lib"]}
begin
  p.parse(%w[--bogus])
  raise "no error"
rescue OptionParser::InvalidOption => e
  raise e.message unless e.message.include?("--bogus")
end
raise "help" unless p.help.include?("--rakefile")
true
`, "optparse_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil || !v.IsTrue() {
		t.Fatalf("OptionParser: %v (%v)", v, err)
	}
}
