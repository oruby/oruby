package compiler

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/pure"
)

func TestCompiler_MultiFileBundle(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	// 1. Setup multi-file Ruby project
	srcDir, err := os.MkdirTemp("", "ruby_project_*")
	if err != nil {
		t.Fatalf("MkdirTemp error: %v", err)
	}
	defer os.RemoveAll(srcDir)

	if err := os.MkdirAll(filepath.Join(srcDir, "math"), 0755); err != nil {
		t.Fatalf("MkdirAll error: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(srcDir, "models"), 0755); err != nil {
		t.Fatalf("MkdirAll error: %v", err)
	}

	calcRuby := `
class MathCalc
  def multiply(a, b)
    a * b
  end
end
`
	if err := os.WriteFile(filepath.Join(srcDir, "math", "calc.rb"), []byte(calcRuby), 0644); err != nil {
		t.Fatalf("WriteFile calc.rb error: %v", err)
	}

	userRuby := `
class User
  def initialize(name)
    @name = name
  end
  def name
    @name
  end
end
`
	if err := os.WriteFile(filepath.Join(srcDir, "models", "user.rb"), []byte(userRuby), 0644); err != nil {
		t.Fatalf("WriteFile user.rb error: %v", err)
	}

	mainRuby := `
require_relative "math/calc"
require_relative "models/user"

c = MathCalc.new
u = User.new("Antigravity")
puts "#{u.name} calculated #{c.multiply(6, 7)}"
`
	entryFile := filepath.Join(srcDir, "main.rb")
	if err := os.WriteFile(entryFile, []byte(mainRuby), 0644); err != nil {
		t.Fatalf("WriteFile main.rb error: %v", err)
	}

	// 2. Precompile all required files into a single bundle
	comp := New(Options{
		PackageName: "main",
		Standalone:  true,
	})

	goSrc, err := comp.CompileBundle(mrb, entryFile, []string{srcDir})
	if err != nil {
		t.Fatalf("CompileBundle error: %v", err)
	}

	t.Logf("Generated Bundled Go Source:\n%s", goSrc)

	// 3. Build standalone Go binary in a separate clean directory
	buildDir, err := os.MkdirTemp("", "oruby_bundle_build_*")
	if err != nil {
		t.Fatalf("MkdirTemp error: %v", err)
	}
	defer os.RemoveAll(buildDir)

	if err := os.WriteFile(filepath.Join(buildDir, "main.go"), []byte(goSrc), 0644); err != nil {
		t.Fatalf("WriteFile main.go error: %v", err)
	}

	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd error: %v", err)
	}
	repoRoot := filepath.Dir(wd)

	goModContent := `module bundled_app

go 1.22

require github.com/oruby/oruby v0.0.0

replace github.com/oruby/oruby => ` + repoRoot + "\n"

	if err := os.WriteFile(filepath.Join(buildDir, "go.mod"), []byte(goModContent), 0644); err != nil {
		t.Fatalf("WriteFile go.mod error: %v", err)
	}

	tidyCmd := exec.Command("go", "mod", "tidy")
	tidyCmd.Dir = buildDir
	_ = tidyCmd.Run()

	binPath := filepath.Join(buildDir, "bundled_app")
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	buildCmd.Dir = buildDir
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build error: %v\nOutput: %s\nSource:\n%s", err, string(out), goSrc)
	}

	// 4. DELETE the source directory completely to guarantee binary is 100% self-contained!
	_ = os.RemoveAll(srcDir)

	// 5. Run the binary from an unrelated working directory
	runCmd := exec.Command(binPath)
	runCmd.Dir = os.TempDir()
	out, err := runCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run error: %v\nOutput: %s", err, string(out))
	}

	resultStr := strings.TrimSpace(string(out))
	t.Logf("Execution output: %s", resultStr)

	expected := "Antigravity calculated 42"
	if resultStr != expected {
		t.Errorf("Expected %q, got: %q", expected, resultStr)
	}
}

func compileRubyFileToMrb(t *testing.T, mrb *oruby.MrbState, filename, rubySrc, outMrbPath string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(outMrbPath), 0755); err != nil {
		t.Fatal(err)
	}
	c := mrb.MrbCcontextNew()
	defer c.Free()
	c.Filename(filename)
	c.SetNoExec(true)
	val, err := c.LoadBytes([]byte(rubySrc))
	if err != nil {
		t.Fatalf("compile %s to irep: %v", filename, err)
	}
	var buf bytes.Buffer
	if st, err := mrb.DumpIrepBinary(mrb.RProc(val).IRep(), oruby.MrbDumpDebugInfo, &buf); err != nil || st != oruby.MrbDumpOK {
		t.Fatalf("dump %s: st=%d err=%v", filename, st, err)
	}
	if err := os.WriteFile(outMrbPath, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestCompiler_PrecompiledMrbBytecodeBundle(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	// 1. Create a project containing ONLY precompiled .mrb bytecode files (no .rb sources on disk)
	srcDir := t.TempDir()

	calcRuby := `
class MathCalc
  TAG = /calc_tag/
  def multiply(a, b)
    a * b
  end
end
`
	compileRubyFileToMrb(t, mrb, "math/calc.rb", calcRuby, filepath.Join(srcDir, "math", "calc.mrb"))

	userRuby := `
class User
  TAG = /user_tag/
  def initialize(name)
    @name = name
  end
  def name
    @name
  end
end
`
	compileRubyFileToMrb(t, mrb, "models/user.rb", userRuby, filepath.Join(srcDir, "models", "user.mrb"))

	pluginRuby := `
$plugin_loaded = "plugin_ok"
`
	pluginMrb := filepath.Join(srcDir, "plugins", "extra.mrb")
	compileRubyFileToMrb(t, mrb, "plugins/extra.rb", pluginRuby, pluginMrb)

	mainRuby := `
require_relative "math/calc"
require "models/user"
load "plugins/extra.rb"

c = MathCalc.new
u = User.new("BytecodeRails")
puts "#{u.name} calculated #{c.multiply(6, 7)} (#{$plugin_loaded}, #{MathCalc::TAG.source}, #{User::TAG.source})"
`
	entryMrb := filepath.Join(srcDir, "main.mrb")
	compileRubyFileToMrb(t, mrb, "main.rb", mainRuby, entryMrb)

	// 2. Transpile the precompiled .mrb bundle into Go source
	comp := New(Options{
		PackageName: "main",
		Standalone:  true,
	})

	goSrc, err := comp.CompileBundleWith(mrb, entryMrb, []string{pluginMrb}, []string{srcDir})
	if err != nil {
		t.Fatalf("CompileBundleWith(.mrb) error: %v", err)
	}
	if len(comp.Skipped) != 0 {
		t.Fatalf("unexpected skipped .mrb files: %v", comp.Skipped)
	}

	// 3. Build standalone native Go executable in a clean directory
	buildDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(buildDir, "main.go"), []byte(goSrc), 0644); err != nil {
		t.Fatal(err)
	}

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := filepath.Dir(wd)

	goModContent := "module mrb_bundled_app\n\ngo 1.27\n\nrequire github.com/oruby/oruby v0.0.0\n\nreplace github.com/oruby/oruby => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(buildDir, "go.mod"), []byte(goModContent), 0644); err != nil {
		t.Fatal(err)
	}

	binPath := filepath.Join(buildDir, "mrb_bundled_app")
	buildCmd := exec.Command("go", "build", "-mod=mod", "-o", binPath, ".")
	buildCmd.Dir = buildDir
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build error: %v\nOutput: %s\nSource:\n%s", err, string(out), goSrc)
	}

	// 4. Remove the .mrb directory so the native binary runs completely standalone
	_ = os.RemoveAll(srcDir)

	runCmd := exec.Command(binPath)
	runCmd.Dir = os.TempDir()
	out, err := runCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run error: %v\nOutput: %s", err, string(out))
	}

	resultStr := strings.TrimSpace(string(out))
	expected := "BytecodeRails calculated 42 (plugin_ok, calc_tag, user_tag)"
	if resultStr != expected {
		t.Fatalf("Expected %q, got %q", expected, resultStr)
	}
}

func TestCompiler_OrbBundleToMultiFileGoPackage(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	compileRite := func(filename, rubySrc string) []byte {
		c := mrb.MrbCcontextNew()
		defer c.Free()
		c.Filename(filename)
		c.SetNoExec(true)
		val, err := c.LoadBytes([]byte(rubySrc))
		if err != nil {
			t.Fatalf("compile %s: %v", filename, err)
		}
		var buf bytes.Buffer
		if st, err := mrb.DumpIrepBinary(mrb.RProc(val).IRep(), oruby.MrbDumpDebugInfo, &buf); err != nil || st != oruby.MrbDumpOK {
			t.Fatalf("dump %s: st=%d err=%v", filename, st, err)
		}
		return buf.Bytes()
	}

	// 1. Build a single .orb archive containing multiple compiled .mrb modules + a static asset
	orbBuilder := oruby.NewOrbBuilder(oruby.OrbHdrDebugInfo)
	_ = orbBuilder.AddDir("lib", true)
	_ = orbBuilder.AddEntry("config/version.txt", oruby.OrbKindAsset, 0, 0644, []byte("v2.5"))
	_ = orbBuilder.AddDir("gems/monitor-0.0.1/lib", true)
	_ = orbBuilder.AddEntry("gems/monitor-0.0.1/lib/monitor.rb", oruby.OrbKindMrb, 0, 0644,
		compileRite("gems/monitor-0.0.1/lib/monitor.rb", `raise "the bundled monitor should not shadow the runtime monitor"`))
	_ = orbBuilder.AddEntry("lib/math_service.rb", oruby.OrbKindMrb, 0, 0644, compileRite("lib/math_service.rb", `
class MathService
  def compute(x, y)
    x * y + 2
  end
end
class InvoiceBase
  def self.inherited(subclass)
    $invoice_source = caller_locations(1, 1).first.path
  end
end
`))
	_ = orbBuilder.AddEntry("lib/lazy_tax.rb", oruby.OrbKindMrb, 0, 0644, compileRite("lib/lazy_tax.rb", `
module LazyTax
  def self.rate = "TAX10"
end
`))
	_ = orbBuilder.AddEntry("app/models/invoice.rb", oruby.OrbKindMrb, 0, 0644, compileRite("app/models/invoice.rb", `
require "math_service"
Object.autoload(:LazyTax, "lazy_tax")

class Invoice < InvoiceBase
  def total(a, b)
    ver = File.read(File.expand_path("../../config/version.txt", __dir__)).strip
    models = Dir.children(__dir__).join(",")
    "INV-#{MathService.new.compute(a, b)}-#{LazyTax.rate}-#{ver}-#{models}-#{__dir__}"
  end
end
`))
	_ = orbBuilder.AddEntry("main.rb", oruby.OrbKindMrb, 0, 0644, compileRite("main.rb", `
require "monitor"
require_relative "app/models/invoice"
puts Monitor.new.synchronize { Invoice.new.total(5, 8) }
puts $invoice_source
`))
	orbBuilder.SetEntrypoint("main.rb")

	orbDir := t.TempDir()
	orbPath := filepath.Join(orbDir, "application.orb")
	if err := orbBuilder.WriteFile(orbPath); err != nil {
		t.Fatal(err)
	}

	// 2. Transpile the .orb archive into a multi-file Go package directory
	pkgDir := t.TempDir()
	comp := New(Options{
		PackageName: "main",
		Standalone:  true,
	})
	written, err := comp.CompilePackageDir(mrb, orbPath, nil, nil, pkgDir)
	if err != nil {
		t.Fatalf("CompilePackageDir(.orb) error: %v", err)
	}
	// The runtime, archive, and one file per Ruby module, including the shadowed monitor.
	if len(written) != 7 {
		t.Fatalf("expected 7 generated files, got %d: %v", len(written), written)
	}

	// Ensure zero build-machine absolute paths (orbDir) leaked into generated Go files!
	for _, gf := range written {
		srcBytes, rerr := os.ReadFile(gf)
		if rerr != nil {
			t.Fatal(rerr)
		}
		if strings.Contains(string(srcBytes), orbDir) {
			t.Fatalf("build-machine path %q leaked into generated Go file %s", orbDir, gf)
		}
	}

	// 3. Compile the multi-file Go package into a native executable
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := filepath.Dir(wd)
	goModContent := "module orb_aot_app\n\ngo 1.27\n\nrequire github.com/oruby/oruby v0.0.0\n\nreplace github.com/oruby/oruby => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(pkgDir, "go.mod"), []byte(goModContent), 0644); err != nil {
		t.Fatal(err)
	}

	binPath := filepath.Join(pkgDir, "orb_aot_app")
	buildCmd := exec.Command("go", "build", "-mod=mod", "-o", binPath, ".")
	buildCmd.Dir = pkgDir
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build error: %v\nOutput: %s", err, string(out))
	}

	// 4. Delete the .orb archive and run the standalone native binary
	_ = os.RemoveAll(orbDir)

	runCmd := exec.Command(binPath)
	runCmd.Dir = os.TempDir()
	out, err := runCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run error: %v\nOutput: %s", err, string(out))
	}
	want := "INV-42-TAX10-v2.5-invoice.rb-/@orb/0/app/models\n/@orb/0/app/models/invoice.rb"
	if got := strings.TrimSpace(string(out)); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCompiler_OrbProjectOnlyPreservesVMFiles(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	work := t.TempDir()
	archive := filepath.Join(work, "project.orb")
	b := oruby.NewOrbBuilder(0)
	if err := b.AddDir("gems/demo-1/lib", true); err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]string{
		"run.rb":                  `require "demo"; require_relative "views"; puts [Demo::N + Views::N, __FILE__].join(":")`,
		"gems/demo-1/lib/demo.rb": `module Demo; N = 40; end`,
		"views.rb":                `module Views; N = 2; end`,
	} {
		if err := b.AddEntry(name, oruby.OrbKindRuby, 0, 0644, []byte(source)); err != nil {
			t.Fatal(err)
		}
	}
	b.SetEntrypoint("run.rb")
	if err := b.WriteFile(archive); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(work, "main")
	comp := New(Options{Standalone: true, OrbProjectOnly: true, OrbVMFiles: []string{"views.rb"}})
	files, err := comp.CompilePackageDir(mrb, archive, nil, nil, outDir)
	if err != nil || len(files) != 3 {
		t.Fatalf("expected one compiled module with runtime and archive, got %v, %v", files, err)
	}

	const gemPath = "gems/demo-1/lib/demo.rb"
	for _, tc := range []struct {
		name, path, vm, wantError string
	}{
		{"selected", gemPath, "views.rb", ""},
		{"missing", "gems/missing.rb", "", "is not a Ruby gem entry"},
		{"application", "views.rb", "", "is not a Ruby gem entry"},
		{"conflict", gemPath, gemPath, "also selected for the VM"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := Options{Standalone: true, OrbProjectOnly: true, OrbGemFiles: []string{tc.path}}
			if tc.vm != "" {
				opts.OrbVMFiles = []string{tc.vm}
			}
			files, err := New(opts).CompilePackageDir(mrb, archive, nil, nil, t.TempDir())
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("got %v, want %q", err, tc.wantError)
				}
			} else if err != nil || len(files) != 4 {
				t.Fatalf("expected application, selected gem, runtime and archive, got %v, %v", files, err)
			}
		})
	}

	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	mod := "module selective\n\ngo 1.27\n\nrequire github.com/oruby/oruby v0.0.0\n\nreplace github.com/oruby/oruby => " + root + "\n"
	if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte(mod), 0644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(work, "app")
	build := exec.Command("go", "build", "-mod=mod", "-o", bin, "./main")
	build.Dir = work
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	if err := os.Remove(archive); err != nil {
		t.Fatal(err)
	}
	run := exec.Command(bin)
	run.Dir = work
	got, err := run.CombinedOutput()
	if want := "42:/@orb/0/run.rb"; err != nil || strings.TrimSpace(string(got)) != want {
		t.Fatalf("run: got %q (%v), want %q", got, err, want)
	}
}

func TestEmbeddedVirtualOrbPreservesRubySource(t *testing.T) {
	builder := oruby.NewOrbBuilder(0)
	locale := "gems/demo-1/lib/locale/en.rb"
	source := []byte("{en: {hello: 'Hello'}}\n")
	if err := builder.AddEntry(locale, oruby.OrbKindRuby, 0, 0644, source); err != nil {
		t.Fatal(err)
	}
	data, err := builder.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	archive, err := oruby.ParseOrb("input", data)
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := buildEmbeddedVirtualOrb([]*ModuleUnit{{RelPath: locale, SourceOrb: archive}})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := oruby.ParseOrb("embedded", embedded)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := bundle.Lookup(locale)
	if !ok || string(bundle.EntryData(entry)) != string(source) {
		t.Fatal("the compiled entry lost its readable Ruby source")
	}
}

func TestBoundedOrbAOTPreservesOversizedBytecode(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	work := t.TempDir()
	builder := oruby.NewOrbBuilder(0)
	var large []byte
	for name, source := range map[string]string{
		"app.rb":   "require_relative 'large'; require_relative 'small'; puts answer + 2",
		"large.rb": "def answer\n n = 0\n" + strings.Repeat(" n += 1\n", orbAOTMaxCodeBytes/2) + "\n 40\nend",
		"small.rb": "true",
	} {
		compiler := NewDependencyResolver(mrb, nil)
		irep, err := compiler.compileSource(source, name, 0)
		if err != nil {
			t.Fatal(err)
		}
		var payload bytes.Buffer
		if _, err := mrb.DumpIrep(irep, oruby.DumpDebugInfo, &payload); err != nil {
			t.Fatal(err)
		}
		if name == "large.rb" {
			large = payload.Bytes()
			codeBytes := orbAOTCodeBytes(irep, orbAOTMaxCodeBytes)
			if codeBytes <= orbAOTMaxCodeBytes || len(large) > orbAOTMaxPayloadBytes {
				t.Fatalf("fixture must exercise the nested code budget, got code %d and payload %d bytes", codeBytes, len(large))
			}
		}
		if err := builder.AddEntry(name, oruby.OrbKindMrb, 0, 0o644, payload.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	builder.SetEntrypoint("app.rb")
	archive := filepath.Join(work, "app.orb")
	if err := builder.WriteFile(archive); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(work, "main")
	comp := New(Options{Runtime: RuntimePure, BoundedOrbAOT: true, GroupSize: -1})
	if _, err := comp.CompilePackageDir(mrb, archive, nil, nil, out); err != nil {
		t.Fatal(err)
	}
	embedded, err := oruby.ReadOrbFile(filepath.Join(out, "aot_bundle.orb"))
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := embedded.Lookup("large.rb")
	if !ok || !bytes.Equal(embedded.EntryData(entry), large) {
		t.Fatal("embedded archive lost the oversized method's bytecode")
	}
	entry, ok = embedded.Lookup("small.rb")
	if !ok || !bytes.Equal(embedded.EntryData(entry), []byte{0}) {
		t.Fatal("small Ruby file should still be compiled to Go")
	}

	image, err := os.ReadFile(filepath.Join(out, "aot_bundle.orb"))
	if err != nil {
		t.Fatal(err)
	}
	vm := pure.Open()
	defer vm.Close()
	if _, err := vm.MountOrbBytes("bounded", image); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.Require("/@orb/0/large.rb"); err != nil {
		t.Fatal(err)
	}
	if got, err := vm.Funcall(vm.TopSelf(), "answer"); err != nil || got.Int() != 40 {
		t.Fatalf("oversized bytecode returned %v, %v", got, err)
	}
}

func TestPureAOTOrbCallerLocations(t *testing.T) {
	// eager: each frame records its lines; lazy: they come from the Go stack
	// and line tables; method: the method's first line (bridge.rb runs in
	// the VM, its line exact)
	for _, mode := range []struct {
		name         string
		lazy, method bool
		lines        [3]int
	}{
		{"eager", false, false, [3]int{2, 2, 2}},
		{"lazy", true, false, [3]int{2, 2, 2}},
		{"method", true, true, [3]int{1, 2, 1}},
	} {
		t.Run(mode.name, func(t *testing.T) { testPureAOTOrbCallerLocations(t, mode.lazy, mode.method, mode.lines) })
	}
}

func testPureAOTOrbCallerLocations(t *testing.T, lazy, method bool, lines [3]int) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	work := t.TempDir()
	bundle := oruby.NewOrbBuilder(oruby.OrbHdrDebugInfo)
	resolver := NewDependencyResolver(mrb, nil)
	for name, source := range map[string]string{
		"app.rb":    "require_relative 'loader'\nrequire_relative 'bridge'\nrequire_relative 'vmb'\nrequire_relative 'feature'\n",
		"loader.rb": "def locate\n  caller_locations(0, 3).map { |loc| [loc.path, loc.lineno] }\nend\n",
		"bridge.rb": "def bridge\n  locate\nend\n",
		"vmb.rb":    "class VmB\n  B = binding\n  def x = 1\nend\nVM_PATH = __FILE__\n",
		"feature.rb": `raise __FILE__ unless __FILE__ == "/@orb/0/feature.rb"
actual = bridge
expected = [["/@orb/0/loader.rb", LOADER], ["/@orb/0/bridge.rb", BRIDGE], ["/@orb/0/feature.rb", FEATURE]]
raise actual.inspect unless actual == expected
# vmb.rb runs as bytecode with compiled methods (AotRunVMMethods): its
# __FILE__ is the bundle path too, the key of the string evals recorded at boot
raise VM_PATH unless VM_PATH == "/@orb/0/vmb.rb" && VmB.new.x == 1
`,
	} {
		source = strings.NewReplacer("LOADER", strconv.Itoa(lines[0]), "BRIDGE", strconv.Itoa(lines[1]), "FEATURE", strconv.Itoa(lines[2])).Replace(source)
		irep, err := resolver.compileSource(source, name, 0)
		if err != nil {
			t.Fatal(err)
		}
		var code bytes.Buffer
		if _, err := mrb.DumpIrep(irep, oruby.DumpDebugInfo, &code); err != nil {
			t.Fatal(err)
		}
		if err := bundle.AddEntry(name, oruby.OrbKindMrb, 0, 0o644, code.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	bundle.SetEntrypoint("app.rb")
	orb := filepath.Join(work, "app.orb")
	if err := bundle.WriteFile(orb); err != nil {
		t.Fatal(err)
	}
	comp := New(Options{Runtime: RuntimePure, Standalone: true, PureSourceFrames: true,
		LazySourceFrames: lazy, MethodFrames: method,
		GroupSize: 1, ModulePath: "sourceframes/main", OrbVMFiles: []string{"bridge.rb"}})
	if _, err := comp.CompilePackageDir(mrb, orb, nil, nil, filepath.Join(work, "main")); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	mod := "module sourceframes\n\ngo 1.27\n\nrequire github.com/oruby/oruby v0.0.0\n\nreplace github.com/oruby/oruby => " + root + "\n"
	if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	// (oruby_pure: a program with VM files links the Go JSON gem)
	run := exec.Command("go", "run", "-p", "1", "-mod=mod", "-tags", "oruby_pure", "./main")
	run.Dir = work
	run.Env = append(os.Environ(), "CGO_ENABLED=0", "GOWORK=off")
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("mixed AOT/VM caller locations: %v\n%s", err, out)
	}
}
