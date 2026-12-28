// AOT-compiled programs on this runtime: the compiler (compiler/, -runtime pure)
// compiles every runTests program and the benchmark programs to Go; one binary,
// built with CGO_ENABLED=0, runs them.

package pure

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// aotBuildState is the binary of all compiled programs, built once per test
// run.
type aotBuildState struct {
	once sync.Once
	dir  string
	bin  string
	skip string // why the AOT tests cannot run here
	err  error
}

// aotBuild records source frames per call; aotLazyBuild recovers them from
// the Go stack (-lazy-frames).
var aotBuild, aotLazyBuild aotBuildState

func TestMain(m *testing.M) {
	code := m.Run()
	for _, b := range []*aotBuildState{&aotBuild, &aotLazyBuild} {
		if b.dir != "" {
			os.RemoveAll(b.dir)
		}
	}
	os.Exit(code)
}

// aotBinary compiles runTests and benchPrograms with the AOT compiler and
// builds them into one program: `bin NAME` runs program NAME, `bin -bench`
// times the benchmark programs compiled and interpreted.
func aotBinary(t *testing.T) string { return aotBinaryOf(t, &aotBuild, false) }

func aotBinaryOf(t *testing.T, b *aotBuildState, lazy bool) string {
	t.Helper()
	b.once.Do(func() {
		dir, err := os.MkdirTemp("", "pure-aot-*")
		if err != nil {
			b.err = err
			return
		}
		b.dir = dir
		b.bin, b.skip, b.err = buildAOT(t, dir, lazy)
	})
	if b.skip != "" {
		t.Skip(b.skip)
	}
	if b.err != nil {
		t.Fatal(b.err)
	}
	return b.bin
}

func buildAOT(t *testing.T, dir string, lazy bool) (bin, skip string, err error) {
	root, err := filepath.Abs("..")
	if err != nil {
		return "", "", err
	}
	mrbc, err := filepath.Abs(filepath.Join(mrubyDir, "build/host/bin/mrbc"))
	if err != nil {
		return "", "", err
	}
	if _, err := os.Stat(mrbc); err != nil {
		return "", "mrbc not built (run make)", nil
	}
	// the compiler links libmruby through cgo; this package's test does not
	orc := filepath.Join(dir, "oruby-compiler")
	build := exec.Command("go", "build", "-o", orc, "./cmd/oruby-compiler")
	build.Dir = root
	build.Env = append(os.Environ(), "CGO_ENABLED=1")
	if out, err := build.CombinedOutput(); err != nil {
		return "", fmt.Sprintf("cannot build the AOT compiler (needs cgo and libmruby, `make`): %v\n%s", err, out), nil
	}
	mod := filepath.Join(dir, "mod")
	var progs []struct{ name, src, pkg string }
	for i, tc := range runTests {
		progs = append(progs, struct{ name, src, pkg string }{tc.name, tc.src, fmt.Sprintf("p%03d", i)})
	}
	for i, tc := range aotHelperTests {
		progs = append(progs, struct{ name, src, pkg string }{tc.name, tc.src, fmt.Sprintf("h%03d", i)})
	}
	for i, bp := range benchPrograms {
		progs = append(progs, struct{ name, src, pkg string }{"bench:" + bp.name, bp.src, fmt.Sprintf("b%03d", i)})
	}
	var imports, table, embeds strings.Builder
	for _, p := range progs {
		rb := filepath.Join(dir, p.pkg+".rb")
		if err := os.WriteFile(rb, []byte(p.src), 0o644); err != nil {
			return "", "", err
		}
		if err := os.MkdirAll(filepath.Join(mod, p.pkg), 0o755); err != nil {
			return "", "", err
		}
		frames := "-source-frames"
		if lazy {
			frames = "-lazy-frames"
		}
		gen := exec.Command(orc, "-runtime", "pure", frames, "-mrbc", mrbc, "-bundle=false", "-progress", "off",
			"-pkg", p.pkg, "-o", filepath.Join(mod, p.pkg, "gen.go"), rb)
		if out, err := gen.CombinedOutput(); err != nil {
			return "", "", fmt.Errorf("compiling %s: %v\n%s", p.name, err, out)
		}
		fmt.Fprintf(&imports, "\t%q\n", "aotprogs/"+p.pkg)
		fmt.Fprintf(&table, "\t%q: %s.Run,\n", p.name, p.pkg)
		if strings.HasPrefix(p.name, "bench:") {
			// the interpreted side of the benchmark runs mrbc's bytecode
			out := filepath.Join(mod, "main", p.pkg+".mrb")
			if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
				return "", "", err
			}
			if b, err := exec.Command(mrbc, "-o", out, rb).CombinedOutput(); err != nil {
				return "", "", fmt.Errorf("mrbc %s: %v\n%s", p.name, err, b)
			}
			fmt.Fprintf(&embeds, "//go:embed %s.mrb\nvar mrb_%s []byte\n\n", p.pkg, p.pkg)
			fmt.Fprintf(&table, "\t%q: nil,\n", "mrb:"+strings.TrimPrefix(p.name, "bench:"))
		}
	}
	var mrbTable strings.Builder
	for _, p := range progs {
		if strings.HasPrefix(p.name, "bench:") {
			fmt.Fprintf(&mrbTable, "\t%q: mrb_%s,\n", strings.TrimPrefix(p.name, "bench:"), p.pkg)
		}
	}
	main := strings.NewReplacer("IMPORTS", imports.String(), "TABLE", table.String(), "EMBEDS", embeds.String(),
		"MRBS", mrbTable.String()).Replace(aotMain)
	if err := os.WriteFile(filepath.Join(mod, "main", "main.go"), []byte(main), 0o644); err != nil {
		return "", "", err
	}
	gomod := "module aotprogs\n\ngo 1.27.0\n\nrequire github.com/oruby/oruby v0.0.0\n\nreplace github.com/oruby/oruby => " + root + "\n"
	if err := os.WriteFile(filepath.Join(mod, "go.mod"), []byte(gomod), 0o644); err != nil {
		return "", "", err
	}
	if sum, err := os.ReadFile(filepath.Join(root, "go.sum")); err == nil {
		_ = os.WriteFile(filepath.Join(mod, "go.sum"), sum, 0o644)
	}
	bin = filepath.Join(dir, "progs")
	gargs := []string{"build", "-trimpath", "-o", bin}
	if lazyCheck {
		// a -tags pure_lazycheck test run checks the compiled programs too
		gargs = append(gargs, "-tags", "pure_lazycheck")
	}
	gob := exec.Command("go", append(gargs, "./main")...)
	gob.Dir = mod
	gob.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=-mod=mod", "GOWORK=off")
	if out, err := gob.CombinedOutput(); err != nil {
		return "", "", fmt.Errorf("building the compiled programs without cgo: %v\n%s", err, out)
	}
	return bin, "", nil
}

const aotMain = `package main

import (
	_ "embed"
	"fmt"
	"os"
	"testing"

	"github.com/oruby/oruby/pure"
IMPORTS)

var progs = map[string]func(*pure.MrbState) (pure.Value, error){
TABLE}

EMBEDS
var mrbs = map[string][]byte{
MRBS}

func main() {
	if os.Args[1] == "-bench" {
		bench(os.Args[2:])
		return
	}
	mrb := pure.Open()
	mrb.Stdout = os.Stdout
	if _, err := progs[os.Args[1]](mrb); err != nil {
		fmt.Printf("error: %v\n", err)
		os.Exit(1)
	}
}

// bench prints, for each benchmark program, the time of a run interpreted
// and compiled (the same program, mrbc's bytecode and its Go code).
func bench(names []string) {
	for _, name := range names {
		interp := testing.Benchmark(func(b *testing.B) {
			mrb := pure.Open()
			lb, err := pure.ReadIrep(mrb.SymbolTable, mrbs[name])
			if err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				if _, err := mrb.RunIrep(lb.Irep); err != nil {
					b.Fatal(err)
				}
			}
		})
		run := progs["bench:"+name]
		aot := testing.Benchmark(func(b *testing.B) {
			mrb := pure.Open()
			for b.Loop() {
				if _, err := run(mrb); err != nil {
					b.Fatal(err)
				}
			}
		})
		fmt.Printf("%-13s interpreted %8.3f ms %6d allocs   compiled %8.3f ms %6d allocs   %5.1fx\n", name,
			float64(interp.NsPerOp())/1e6, interp.AllocsPerOp(), float64(aot.NsPerOp())/1e6, aot.AllocsPerOp(),
			float64(interp.NsPerOp())/float64(aot.NsPerOp()))
	}
}
`

// TestAOTPrograms runs every runTests program compiled by the AOT compiler
// for this runtime: each must print what the interpreter does (checked
// against MRI by TestExpectationsMatchMRI). -short skips it (it builds the
// compiler with cgo, then the programs).
func TestAOTPrograms(t *testing.T) {
	if testing.Short() {
		t.Skip("-short: the AOT build takes a while")
	}
	runAOTPrograms(t, aotBinary(t))
}

// TestAOTProgramsLazyFrames runs them compiled with lazy source frames,
// recovered from the Go stack when read: the same output.
func TestAOTProgramsLazyFrames(t *testing.T) {
	if testing.Short() {
		t.Skip("-short: the AOT build takes a while")
	}
	runAOTPrograms(t, aotBinaryOf(t, &aotLazyBuild, true))
}

func runAOTPrograms(t *testing.T, bin string) {
	for _, tc := range append(slices.Clone(runTests), aotHelperTests...) {
		t.Run(tc.name, func(t *testing.T) {
			out, err := exec.Command(bin, tc.name).CombinedOutput()
			if err != nil {
				t.Fatalf("compiled program failed: %v\n%s", err, out)
			}
			if string(out) != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", out, tc.want)
			}
		})
	}
}

// TestAOTBenchmarks prints the benchmark programs' times interpreted and
// compiled (PURE_AOT_BENCH=1; a measurement, not a check).
func TestAOTBenchmarks(t *testing.T) {
	if os.Getenv("PURE_AOT_BENCH") == "" {
		t.Skip("set PURE_AOT_BENCH=1 to time the benchmark programs compiled")
	}
	bin := aotBinary(t)
	args := []string{"-bench"}
	for _, bp := range benchPrograms {
		args = append(args, bp.name)
	}
	out, err := exec.Command(bin, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Logf("\n%s", out)
}

func TestAOTBundle(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping AOT bundle test in -short mode")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	mrbc, err := filepath.Abs(filepath.Join(mrubyDir, "build/host/bin/mrbc"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mrbc); err != nil {
		t.Skip("mrbc not built (run make)")
	}

	dir := t.TempDir()
	orc := filepath.Join(dir, "oruby-compiler")
	buildOrc := exec.Command("go", "build", "-o", orc, "./cmd/oruby-compiler")
	buildOrc.Dir = root
	buildOrc.Env = append(os.Environ(), "CGO_ENABLED=1")
	if out, err := buildOrc.CombinedOutput(); err != nil {
		t.Skipf("cannot build oruby-compiler (needs cgo and libmruby, `make`): %v\n%s", err, out)
	}

	if err := os.MkdirAll(filepath.Join(dir, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "lib", "helper.rb"), []byte(`module Helper
  def self.greet(name)
    "hello, #{name}"
  end
end
`), 0o644); err != nil {
		t.Fatal(err)
	}
	mainRB := filepath.Join(dir, "main.rb")
	if err := os.WriteFile(mainRB, []byte(`require_relative "lib/helper"
require "json"
require "base64"
require "digest"

msg = Helper.greet("pure")
payload = JSON.generate({
  "msg" => msg,
  "b64" => Base64.strict_encode64(msg),
  "sha" => Digest::SHA256.hexdigest(msg)
})
parsed = JSON.parse(payload)
puts "#{parsed["msg"]}|#{parsed["b64"]}|#{parsed["sha"]}"
`), 0o644); err != nil {
		t.Fatal(err)
	}

	appDir := filepath.Join(dir, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gen := exec.Command(orc, "-runtime", "pure", "-bundle", "-mrbc", mrbc, "-progress", "off",
		"-pkg", "app", "-o", filepath.Join(appDir, "gen.go"), mainRB)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("oruby-compiler failed: %v\n%s", err, out)
	}

	mainDir := filepath.Join(dir, "main")
	if err := os.MkdirAll(mainDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mainGo := `package main

import (
	"fmt"
	"os"

	"aotbundle/app"
	_ "github.com/oruby/oruby/gem/base64"
	_ "github.com/oruby/oruby/gem/digest"
	_ "github.com/oruby/oruby/gem/json"
	"github.com/oruby/oruby/pure"
)

func main() {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := app.Run(mrb); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
`
	if err := os.WriteFile(filepath.Join(mainDir, "main.go"), []byte(mainGo), 0o644); err != nil {
		t.Fatal(err)
	}
	goMod := fmt.Sprintf("module aotbundle\n\ngo 1.24.0\n\nrequire github.com/oruby/oruby v0.0.0\n\nreplace github.com/oruby/oruby => %s\n", root)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}

	bin := filepath.Join(dir, "bundlebin")
	buildBin := exec.Command("go", "build", "-tags", "oruby_pure", "-trimpath", "-o", bin, "./main")
	buildBin.Dir = dir
	buildBin.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=-mod=mod", "GOWORK=off")
	if out, err := buildBin.CombinedOutput(); err != nil {
		t.Fatalf("go build bundlebin failed: %v\n%s", err, out)
	}

	out, err := exec.Command(bin).CombinedOutput()
	if err != nil {
		t.Fatalf("bundlebin failed: %v\n%s", err, out)
	}
	want := "hello, pure|aGVsbG8sIHB1cmU=|0d4b1a635008a282d8d3458845c56906b90916fc7d1b2cb609d6bf73e8005fba\n"
	if string(out) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

// TestAOTCompiledEvals: a string eval recorded with oruby-compiler -evals
// runs compiled (pure.AotSetCompiledEvals): the binary has no eval compiler,
// so the class_eval only works through the compiled unit. It defines into
// the target class (a bare private applies inside the eval), sees the
// caller's lexical constants, and returns its value; output is MRI's.
func TestAOTCompiledEvals(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping AOT eval test in -short mode")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	mrbc, err := filepath.Abs(filepath.Join(mrubyDir, "build/host/bin/mrbc"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mrbc); err != nil {
		t.Skip("mrbc not built (run make)")
	}
	dir := t.TempDir()
	orc := filepath.Join(dir, "oruby-compiler")
	buildOrc := exec.Command("go", "build", "-o", orc, "./cmd/oruby-compiler")
	buildOrc.Dir = root
	buildOrc.Env = append(os.Environ(), "CGO_ENABLED=1")
	if out, err := buildOrc.CombinedOutput(); err != nil {
		t.Skipf("cannot build oruby-compiler (needs cgo and libmruby, `make`): %v\n%s", err, out)
	}
	src := "def hi = [:hi, CX]\nprivate\ndef sec = :s\ndef self.cm = :cm\nCONST_E = 1\n:ret"
	mainRB := filepath.Join(dir, "main.rb")
	if err := os.WriteFile(mainRB, []byte(`class E; end
SRC = "def hi = [:hi, CX]\nprivate\ndef sec = :s\ndef self.cm = :cm\nCONST_E = 1\n:ret"
module Outer
  CX = :outer_const
  R = E.class_eval(SRC, "e.rb", -1)
end
p Outer::R, E.new.hi, E.private_method_defined?(:sec), E.cm, E::CONST_E, E.public_method_defined?(:hi)
module TemplateView; end
TEMPLATE = "def _app_views_home_html_erb___222_333(local_assigns, output_buffer, &_); output_buffer << local_assigns[:name]; end"
name = TemplateView.module_eval(TEMPLATE, "/app/views/home.html.erb", 0)
view = Object.new.extend(TemplateView)
p name, view.__send__(name, {name: "template"}, +"")
p view.respond_to?(:__oruby_erb_template__)
p view.method(name).source_location
begin
  TemplateView.module_eval(TEMPLATE.sub("local_assigns[:name]", ":changed"), "/app/views/home.html.erb", 0)
  raise "changed template reused the compiled body"
rescue RuntimeError => error
  raise unless error.message.include?("requires an EvalCompiler")
end
module TemplateView
  def _app_views_home_html_erb___222_333(*) = :redefined
end
p view.__send__(name, {name: "template"}, +"")
GSRC = "def gm = [:gm, CX]"
module Outer
  def self.gen(klass, name) = klass.class_eval(GSRC, "g.rb", 7)
end
Outer.gen(E, :unused)
p E.new.gm
E.class_eval("def ln = __LINE__", "l.rb", 20)
print E.new.ln, " "
E.class_eval("def ln = __LINE__", "l.rb", 30)
p E.new.ln
`), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, _ := json.Marshal(map[string]any{"src": src, "file": "e.rb", "line": 1})
	template := "def _app_views_home_html_erb__123_456(local_assigns, output_buffer, &_); output_buffer << local_assigns[:name]; end"
	view, _ := json.Marshal(map[string]any{"src": template, "file": "/app/views/home.html.erb", "line": 0, "erb": true})
	duplicate, _ := json.Marshal(map[string]any{"src": strings.Replace(template, "__123_456", "___123_789", 1), "file": "/app/views/home.html.erb", "line": 0, "erb": true})
	ev = append(append(ev, '\n'), view...)
	ev = append(append(ev, '\n'), duplicate...)
	// recorded from a frame with locals (name, klass) that it does not use
	gev, _ := json.Marshal(map[string]any{"src": "def gm = [:gm, CX]", "file": "g.rb", "line": 9})
	ev = append(append(ev, '\n'), gev...)
	// the line counts only for a source that says __LINE__
	for _, line := range []int{20, 30} {
		lev, _ := json.Marshal(map[string]any{"src": "def ln = __LINE__", "file": "l.rb", "line": line})
		ev = append(append(ev, '\n'), lev...)
	}
	evals := filepath.Join(dir, "evals.jsonl")
	if err := os.WriteFile(evals, append(ev, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	appDir := filepath.Join(dir, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gen := exec.Command(orc, "-runtime", "pure", "-mrbc", mrbc, "-progress", "off", "-pkg", "app",
		"-evals", evals, "-o", filepath.Join(appDir, "gen.go"), mainRB)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("oruby-compiler: %v\n%s", err, out)
	}
	mainDir := filepath.Join(dir, "main")
	if err := os.MkdirAll(mainDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mainGo := `package main

import (
	"fmt"
	"os"

	"aotevals/app"
	"github.com/oruby/oruby/pure"
)

func main() {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := app.Run(mrb); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
`
	if err := os.WriteFile(filepath.Join(mainDir, "main.go"), []byte(mainGo), 0o644); err != nil {
		t.Fatal(err)
	}
	goMod := fmt.Sprintf("module aotevals\n\ngo 1.24.0\n\nrequire github.com/oruby/oruby v0.0.0\n\nreplace github.com/oruby/oruby => %s\n", root)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "evalbin")
	b := exec.Command("go", "build", "-tags", "oruby_pure", "-trimpath", "-o", bin, "./main")
	b.Dir = dir
	b.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=-mod=mod", "GOWORK=off")
	if out, err := b.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	run := exec.Command(bin)
	run.Env = append(os.Environ(), "ORUBY_EVAL_COMPILER=")
	out, err := run.CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	want := ":ret\n[:hi, :outer_const]\ntrue\n:cm\n1\ntrue\n:_app_views_home_html_erb___222_333\n\"template\"\nfalse\n[\"/app/views/home.html.erb\", 1]\n:redefined\n[:gm, :outer_const]\n20 30\n"
	if string(out) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestPureAOTFramelessAndIntrinsics(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles and runs a pure AOT binary")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	mrbc, err := filepath.Abs(filepath.Join(mrubyDir, "build/host/bin/mrbc"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mrbc); err != nil {
		t.Skip("mrbc not built (run make)")
	}
	dir := t.TempDir()
	orc := filepath.Join(dir, "oruby-compiler")
	build := exec.Command("go", "build", "-o", orc, "./cmd/oruby-compiler")
	build.Dir = root
	build.Env = append(os.Environ(), "CGO_ENABLED=1")
	if out, err := build.CombinedOutput(); err != nil {
		t.Skipf("cannot build oruby-compiler: %v\n%s", err, out)
	}
	mainRB := filepath.Join(dir, "app.rb")
	src := `
class AotTarget
  def initialize(x, y = 10)
    @v = x + y
  end
  def val; @v; end
  def m0; 11; end
  def m1(x); x + 1; end
  def m2(x, y); x + y; end
  def mopt(x, y = 5); x * 10 + y; end
  def mblk(x); yield(x) + 1; end
  def mboom; raise "aot_boom"; end
  def call_opt; [mopt(2), mopt(2, 3), m0, m1(4), m2(3, 4)]; end
end

def check_intrinsics
  s = +"hello"
  raise "to_s" unless s.to_s.equal?(s)
  raise "is_a" unless s.is_a?(String) && !s.is_a?(Integer)
  raise "kind_of" unless s.kind_of?(Object) && !s.kind_of?(Array)
  raise "case_eq" unless (String === s) && !(Integer === s)
  h = { a: 1, "b" => 2 }
  raise "fetch1" unless h.fetch(:a) == 1 && h.fetch("b") == 2
  raise "fetch2" unless h.fetch(:missing, 99) == 99
  raised_key = begin; h.fetch(:missing); false; rescue KeyError; true; end
  raise "fetch_err" unless raised_key
  raise "delete" unless h.delete(:a) == 1 && h.delete(:a).nil? && !h.key?(:a)
  s.setbyte(0, 72)
  s.setbyte(-1, 79)
  raise "setbyte" unless s == "HellO"
  raised_idx = begin; s.setbyte(99, 65); false; rescue IndexError; true; end
  raise "setbyte_err" unless raised_idx
  sym = :foo_bar
  raise "sym_name" unless sym.name == "foo_bar" && sym.name.frozen?
  raise "sym_to_sym" unless sym.to_sym.equal?(sym)
  :intrinsics_ok
end

def check_monkey_patch
  c = Class.new(String) { def to_s; "sub"; end; def is_a?(k); k == Integer; end }
  sub = c.new("x")
  raise "sub_to_s" unless sub.to_s == "sub"
  raise "sub_is_a" unless sub.is_a?(Integer) && !sub.is_a?(String)
  :monkey_ok
end

p AotTarget.new(3).val
p AotTarget.new(3, 4).val
p AotTarget.new(1).call_opt
p check_intrinsics
p check_monkey_patch
`
	if err := os.WriteFile(mainRB, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	appDir := filepath.Join(dir, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gen := exec.Command(orc, "-runtime", "pure", "-mrbc", mrbc, "-bundle=false", "-progress", "off", "-pkg", "app",
		"-o", filepath.Join(appDir, "gen.go"), mainRB)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("oruby-compiler: %v\n%s", err, out)
	}
	mainDir := filepath.Join(dir, "main")
	if err := os.MkdirAll(mainDir, 0o755); err != nil {
		t.Fatal(err)
	}
	vmRB := filepath.Join(dir, "vm.rb")
	vmSrc := `
t = AotTarget.new(7)
r0 = t.m0
r1 = t.m1(9)
r2 = t.m2(4, 5)
ropt = t.mopt(3)
rblk = t.mblk(8) { |x| x * 2 }
rboom = begin
  t.mboom
  :no
rescue RuntimeError => e
  e.message
end
p [t.val, r0, r1, r2, ropt, rblk, rboom]
`
	if err := os.WriteFile(vmRB, []byte(vmSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	vmMRB := filepath.Join(mainDir, "vm.mrb")
	if out, err := exec.Command(mrbc, "-o", vmMRB, vmRB).CombinedOutput(); err != nil {
		t.Fatalf("mrbc: %v\n%s", err, out)
	}
	mainGo := `package main

import (
	_ "embed"
	"fmt"
	"os"

	"aotframeless/app"
	"github.com/oruby/oruby/pure"
)

//go:embed vm.mrb
var vmBytecode []byte

func main() {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := app.Run(mrb); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	// Exercise VM -> AOT frameless invokers from interpreted bytecode.
	loaded, err := pure.ReadIrep(mrb, vmBytecode)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if _, err := mrb.RunIrep(loaded.Irep); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
`
	if err := os.WriteFile(filepath.Join(mainDir, "main.go"), []byte(mainGo), 0o644); err != nil {
		t.Fatal(err)
	}
	goMod := fmt.Sprintf("module aotframeless\n\ngo 1.24.0\n\nrequire github.com/oruby/oruby v0.0.0\n\nreplace github.com/oruby/oruby => %s\n", root)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "testbin")
	b := exec.Command("go", "build", "-tags", "oruby_pure", "-trimpath", "-o", bin, "./main")
	b.Dir = dir
	b.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=-mod=mod", "GOWORK=off")
	if out, err := b.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	out, err := exec.Command(bin).CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	want := "13\n7\n[25, 23, 11, 5, 7]\n:intrinsics_ok\n:monkey_ok\n[17, 11, 10, 9, 35, 17, \"aot_boom\"]\n"
	if string(out) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}
