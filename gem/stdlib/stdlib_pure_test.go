//go:build oruby_pure

package stdlib_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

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
# a chdir: that is not there is MRI's Errno::ENOENT for the directory
[-> { Open3.capture3("true", chdir: "/nonexistent-open3") },
 -> { Open3.popen3("true", chdir: "/nonexistent-open3") }].each do |f|
  begin
    f.call
    raise "chdir did not raise"
  rescue Errno::ENOENT => e
    raise "chdir: #{e.message}" unless e.message == "No such file or directory - /nonexistent-open3"
  end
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
	// as in a compiled application, whose bundle is /@orb/0
	if _, err := mrb.MountOrbBytes("app", orbOf(map[string]string{"config.ru": "run App\n"}, []string{"config.ru"})); err != nil {
		t.Fatal(err)
	}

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

	// an existing file gets the present time; copies, moves and removals
	old := time.Unix(1000, 0)
	if err := os.Chtimes(realFile, old, old); err != nil {
		t.Fatal(err)
	}
	for _, call := range [][]string{
		{"touch", "sub/secret.txt"},
		{"cp", "sub/secret.txt", "sub/b.txt"},
		{"cp_r", "sub", "copy"},
		{"mv", "sub/b.txt", "moved.txt"},
		{"rm_rf", "copy/secret.txt"},
		{"rm_r", "sub/b.txt", ""},
	} {
		var args []pure.Value
		for _, p := range call[1:] {
			if p != "" {
				args = append(args, mrb.StrNew("/@orb/0/tmp/"+p))
			}
		}
		_, err := mrb.Funcall(fu, call[0], args...)
		if missing := call[len(call)-1] == ""; (err != nil) != missing {
			t.Fatalf("FileUtils.%v: %v", call, err)
		}
	}
	if fi, err := os.Stat(realFile); err != nil || time.Since(fi.ModTime()) > time.Minute {
		t.Fatalf("touch left the time %v, %v", fi, err)
	}
	for name, want := range map[string]bool{"copy/b.txt": true, "copy/secret.txt": false, "moved.txt": true, "sub/b.txt": false} {
		if _, err := os.Stat(filepath.Join(appRoot, "tmp", name)); (err == nil) != want {
			t.Fatalf("%s: %v, want it there: %v", name, err, want)
		}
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

// TestOptionParserPure parses the way Rake (`rails db:migrate`) does, with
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

// TestPathnameCorePure: Pathname needs no require (a core class in Ruby 4),
// and open-uri, drb, matrix and getoptlong load, and StringIO is the full one.
func TestPathnameCorePure(t *testing.T) {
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
raise "defined?" unless defined?(Pathname) == "constant"
raise "join" unless Pathname.new("/a").join("b").to_s == "/a/b"
require "open-uri"
raise "open-uri" unless URI.respond_to?(:open) && defined?(OpenURI::HTTPError)
require "drb"
raise "drb" unless defined?(DRb::DRbObject) && defined?(DRb::DRbUndumped)
require "matrix"
raise "matrix" unless Vector[3, 4].r == 5.0 && Matrix[[1, 2], [3, 4]].determinant == -2
require "getoptlong"
raise "getoptlong" unless defined?(GetoptLong::REQUIRED_ARGUMENT)
require "rbconfig"
raise "rubylibdir" unless RbConfig::CONFIG["rubylibdir"].end_with?("/lib/oruby/4.1.0") && RbConfig::CONFIG["sitelibdir"].is_a?(String)
require "stringio"
io = StringIO.new
io.puts "a"; io.printf("%d", 1)
raise "stringio" unless io.string == "a\n1" && StringIO.new("x\ny").each_line.to_a == ["x\n", "y"]
:ok
`, "pathname_core_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	if !v.IsSym() || mrb.Name(v.Sym()) != "ok" {
		t.Fatalf("got %v", v)
	}
}

// Timeout.timeout on pure: the block's value, a deadline ending sleep and an
// IO read, a given exception class and message, nesting, nil. MRI 4.1's.
func TestTimeoutPure(t *testing.T) {
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	v, err := mrb.EvalString(`require "timeout"
out = []
out << Timeout.timeout(1) { :done }
t = Time.now
out << (begin; Timeout.timeout(0.05) { sleep 2 }; rescue Timeout::Error => e; [e.class, e.message]; end)
out << (Time.now - t < 1)
out << (begin; Timeout.timeout(0.05, ArgumentError, "slow") { sleep 2 }; rescue ArgumentError => e; [e.class, e.message]; end)
out << (begin; Timeout.timeout(5) { Timeout.timeout(0.05) { sleep 2 } }; rescue Timeout::Error => e; e.message; end)
out << Timeout.timeout(0.05) { sleep 0.01; :short }
r, w = IO.pipe
out << (begin; Timeout.timeout(0.05) { r.read(1) }; rescue Timeout::Error => e; e.class; end)
out << Timeout.timeout(nil) { 1 }
out.inspect
`, "timeout_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	want := `[:done, [Timeout::Error, "execution expired"], true, [ArgumentError, "slow"], "execution expired", :short, Timeout::Error, 1]`
	if err != nil || v.String() != want {
		t.Fatalf("got %v, %v", v.String(), err)
	}
}

// An accessor that is not a method name is what MRI's Forwardable compiles
// it as: a constant path from Object (Faraday's :'Faraday::Utils') or an
// expression evaluated in the receiver.
func TestForwardableAccessorKindsPure(t *testing.T) {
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
require "forwardable"
module FwdUtil
  def self.escape(s) = "e:#{s}"
end
module FwdOuter
  class Enc
    extend Forwardable
    def_delegators :'FwdUtil', :escape
    def_delegator :'::FwdUtil', :escape, :esc2
    def_delegator :@items, :size
    def_delegator :items, :first
    def_delegator :'items.last', :to_s, :last_s
    attr_reader :items
    def initialize = @items = [1, 2, 3]
  end
end
module FwdSingle
  extend SingleForwardable
  def_delegator :'FwdUtil', :escape
end
e = FwdOuter::Enc.new
[e.escape("x"), e.esc2("y"), e.size, e.first, e.last_s, FwdSingle.escape("z")].inspect
`, "forwardable_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != `["e:x", "e:y", 3, 1, "3", "e:z"]` {
		t.Fatalf("forwardable returned %s", got)
	}
}

// StringIO#initialize returns self, as MRI's: Puma's IOBuffer is
// `def initialize; super.binmode; end`.
func TestStringIOInitializeReturnsSelfPure(t *testing.T) {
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
require "stringio"
class SIOBuffer < StringIO
  def initialize; super.binmode; end
end
b = SIOBuffer.new
b << "x"
[b.class, b.string].inspect
`, "stringio_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != `[SIOBuffer, "x"]` {
		t.Fatalf("got %s", got)
	}
}

// Dir.mktmpdir with a prefix (Ferrum's user data dir) makes the directory
// under Dir.tmpdir.
func TestMktmpdirPrefixPure(t *testing.T) {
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
require "tmpdir"
d = Dir.mktmpdir("ferrum_user_data_dir_")
ok = [File.directory?(d), File.basename(d).start_with?("ferrum_user_data_dir_"), File.dirname(d) == Dir.tmpdir]
Dir.rmdir(d)
inner = nil
Dir.mktmpdir { |x| inner = x; ok << File.directory?(x) }
(ok << File.exist?(inner)).inspect
`, "mktmpdir_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != `[true, true, true, true, false]` {
		t.Fatalf("got %s", got)
	}
}

// Ripper is Prism's Ripper translation over the Prism parser of the eval
// compiler's process (Kernel.__oruby_prism_*): the same s-expressions and
// tokens as MRI's (the Rails test application's ScriptLint).
func TestRipperPrismPure(t *testing.T) {
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	lib, _ := filepath.Abs(filepath.Join("..", "..", "lib", "oruby", "4.1.0"))
	for _, p := range []string{compiler, filepath.Join(lib, "ripper.rb")} {
		if _, err := os.Stat(p); err != nil {
			t.Skipf("needs make bin: %v", err)
		}
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	v, err := mrb.EvalString(`
$LOAD_PATH.unshift `+strconv.Quote(lib)+`
require "ripper"
code = "x = 1\n# c\nputs x if x > 0\nWF.step(:a) { |y| y * 2 }\n__END__\nraw\n"
out = +""
out << Ripper.sexp(code).inspect << "\n"
out << Ripper.lex(code).map { |(l, c), ev, tok, _| [l, c, ev, tok] }.inspect << "\n"
out << Ripper.sexp("def (").inspect << "\n"
out << [Ruby::Prism.parse_success?("1 +"), Ruby::Prism::StringQuery.local?("foo")].inspect << "\n"
`, "ripper_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	want := `[:program, [[:assign, [:var_field, [:@ident, "x", [1, 0]]], [:@int, "1", [1, 4]]], [:if_mod, [:binary, [:var_ref, [:@ident, "x", [3, 10]]], :>, [:@int, "0", [3, 14]]], [:command, [:@ident, "puts", [3, 0]], [:args_add_block, [[:var_ref, [:@ident, "x", [3, 5]]]], false]]], [:method_add_block, [:method_add_arg, [:call, [:var_ref, [:@const, "WF", [4, 0]]], [:@period, ".", [4, 2]], [:@ident, "step", [4, 3]]], [:arg_paren, [:args_add_block, [[:symbol_literal, [:symbol, [:@ident, "a", [4, 9]]]]], false]]], [:brace_block, [:block_var, [:params, [[:@ident, "y", [4, 15]]], nil, nil, nil, nil, nil, nil], false], [[:binary, [:var_ref, [:@ident, "y", [4, 18]]], :*, [:@int, "2", [4, 22]]]]]]]]
[[1, 0, :on_ident, "x"], [1, 1, :on_sp, " "], [1, 2, :on_op, "="], [1, 3, :on_sp, " "], [1, 4, :on_int, "1"], [1, 5, :on_nl, "\n"], [2, 0, :on_comment, "# c\n"], [3, 0, :on_ident, "puts"], [3, 4, :on_sp, " "], [3, 5, :on_ident, "x"], [3, 6, :on_sp, " "], [3, 7, :on_kw, "if"], [3, 9, :on_sp, " "], [3, 10, :on_ident, "x"], [3, 11, :on_sp, " "], [3, 12, :on_op, ">"], [3, 13, :on_sp, " "], [3, 14, :on_int, "0"], [3, 15, :on_nl, "\n"], [4, 0, :on_const, "WF"], [4, 2, :on_period, "."], [4, 3, :on_ident, "step"], [4, 7, :on_lparen, "("], [4, 8, :on_symbeg, ":"], [4, 9, :on_ident, "a"], [4, 10, :on_rparen, ")"], [4, 11, :on_sp, " "], [4, 12, :on_lbrace, "{"], [4, 13, :on_sp, " "], [4, 14, :on_op, "|"], [4, 15, :on_ident, "y"], [4, 16, :on_op, "|"], [4, 17, :on_sp, " "], [4, 18, :on_ident, "y"], [4, 19, :on_sp, " "], [4, 20, :on_op, "*"], [4, 21, :on_sp, " "], [4, 22, :on_int, "2"], [4, 23, :on_sp, " "], [4, 24, :on_rbrace, "}"], [4, 25, :on_nl, "\n"], [5, 0, :on___end__, "__END__\n"]]
nil
[false, true]
`
	if got := mrb.String(v); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Enumerable#grep's match is the caller's $~ in the block (Prism's Ripper
// translation: grep(/\Aon_/) { $'.to_sym }), through a Ruby #each too.
func TestEnumGrepBackrefPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb.SetEvalCompiler(c)
	out := &strings.Builder{}
	mrb.SetStdout(out)
	if _, err := mrb.EvalString(`p(%w[on_a foo on_bc].grep(/\Aon_(\w+)/) { $1 })
p(%w[on_a foo on_bc].grep(/\Aon_/) { $' })
def m; [:on_a, :foo].grep(/\Aon_/) { $'.to_sym }; end
p m
class E; include Enumerable; def each; yield "xa"; yield "yb"; end; end
p(E.new.grep(/x(.)/) { $1 })
p [1, "a", 2].grep(Integer), [1, "a", 2].grep_v(Integer) { |x| x * 2 }
p (1..10).grep(3..4)
"zz" =~ /(z)/
[1].grep(Integer) { }
p $1
`, "grep_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass()); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), `["a", "bc"]
["a", "bc"]
[:a]
["a"]
[1, 2]
["aa"]
[3, 4]
"z"
`; got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A match in code eval'd in a block's binding is that block's $~
// (amazing_print's Array#grep sets the caller block's $~ so).
func TestBindingEvalBackrefPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb.SetEvalCompiler(c)
	out := &strings.Builder{}
	mrb.SetStdout(out)
	if _, err := mrb.EvalString(`blk = proc { $' }
eval("%Q/on_abc/ =~ /\\Aon_/", blk.binding)
p blk.call
class Foo
  def on_x; end
  private :on_x
  p private_instance_methods(false)
end
def m
  b = proc { $1 }
  eval("'xy' =~ /x(y)/", b.binding)
  b.call
end
p m
`, "binding_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass()); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), `"abc"
[:on_x]
"y"
`; got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
