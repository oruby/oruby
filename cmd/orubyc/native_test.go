package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/compiler"
)

func TestIbisBundledExecutor(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	gemHome := filepath.Join(home, ".local", "share", "mise", "installs", "ruby", "4.0.10", "lib", "ruby", "gems", "4.0.0")
	if _, err := os.Stat(filepath.Join(gemHome, "gems", "concurrent-ruby-1.3.8", "lib")); err != nil {
		t.Skipf("concurrent-ruby 1.3.8 unavailable: %v", err)
	}
	t.Setenv("GEM_HOME", gemHome)
	t.Setenv("GEM_PATH", gemHome)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORUBY_SRC", root)
	compiler := filepath.Join(root, "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}

	dir := t.TempDir()
	for name, contents := range map[string]string{
		"oruby.yml":    "entrypoint: app.rb\ninclude: [app.rb]\n",
		"Gemfile":      "gem 'concurrent-ruby'\ngem 'pg'\n",
		"Gemfile.lock": "GEM\n  specs:\n    concurrent-ruby (1.3.8)\n    pg (1.7.0)\n\nDEPENDENCIES\n  concurrent-ruby\n  pg\n",
		"app.rb": `
require "bundler/setup"
require "concurrent"
gem "pg", "~> 1.1"
raise "wrong Go extension version" unless Gem.loaded_specs.fetch("pg").version.to_s == "1.5.9"
require "ipaddr"
range = IPAddr.new("192.0.2.0/24").to_range
raise "incorrect IP range" unless range.begin.to_s == "192.0.2.0" && range.end.to_s == "192.0.2.255"
results = Queue.new
pool = Concurrent::FixedThreadPool.new(2)
4.times do |i|
  raise "post rejected" unless pool.post(i) { |n| results << n * n }
end
got = 4.times.map { results.pop(timeout: 2) }
raise "incorrect results: #{got.inspect}" unless got.sort == [0, 1, 4, 9]
pool.shutdown
raise "shutdown timed out" unless pool.wait_for_termination(2)
raise "incorrect completion count" unless pool.completed_task_count == 4
puts "executor completed"
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	work := t.TempDir()
	project, bin := filepath.Join(work, "project"), filepath.Join(work, "app")
	if code := runBuildSubcommand(mrb, "oruby", []string{"--target=ibis", "--go-ext=pg", "-o", project, dir}); code != 0 {
		t.Fatalf("Ibis generation failed with code %d", code)
	}
	bundle, err := oruby.ReadOrbFile(filepath.Join(project, "main", "aot_bundle.orb"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := bundle.Lookup(".oruby/stdlib/rubygems/deprecate.rb"); !ok {
		t.Fatal("missing bundled RubyGems support")
	}
	if _, ok := bundle.Lookup("lib/rubygems/deprecate.rb"); ok {
		t.Fatal("bundled RubyGems support leaked into the Rails autoload root")
	}
	build := exec.Command("go", "build", "-tags", "oruby_pure", "-o", bin, "./main")
	build.Dir = project
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOWORK=off", "GOFLAGS=")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building Ibis: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	run := exec.CommandContext(ctx, bin)
	run.Dir = work
	run.Env = append(os.Environ(), "ORUBY_EVAL_COMPILER="+compiler)
	out, err := run.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "executor completed\n") {
		t.Fatalf("running bundled executor: %v\n%s", err, out)
	}
}

func TestShellSplit(t *testing.T) {
	got := shellSplit(`-I. -DRUBY_EXTCONF_H=\"extconf.h\" -DA='x y'  "-Ia b" -O2`)
	want := []string{"-I.", `-DRUBY_EXTCONF_H="extconf.h"`, "-DA=x y", "-Ia b", "-O2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestMakefileVars(t *testing.T) {
	dir := t.TempDir()
	mk := "srcdir = /src/ext\nVPATH = $(srcdir):$(srcdir)/lib\nTARGET = parser\nTARGET_NAME = parser\n" +
		"TARGET_ENTRY = Init_$(TARGET_NAME)\ntarget_prefix = /json/ext\nORIG_SRCS = a.c \\\n\tb.c\nSRCS = $(ORIG_SRCS) c.c\n" +
		"OBJS = $(SRCS:.c=.o)\n\nall:\n\t$(CC) -o x\n"
	p := filepath.Join(dir, "Makefile")
	if err := os.WriteFile(p, []byte(mk), 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := readMakefileVars(p)
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"$(TARGET_ENTRY)":  "Init_parser",
		"$(VPATH)":         "/src/ext:/src/ext/lib",
		"$(target_prefix)": "/json/ext",
		"$(UNKNOWN)x":      "x",
	} {
		if got := v.expand(in); got != want {
			t.Errorf("expand(%s) = %q, want %q", in, got, want)
		}
	}
	if got := strings.Fields(v.expand("$(SRCS)")); !reflect.DeepEqual(got, []string{"a.c", "b.c", "c.c"}) {
		t.Errorf("SRCS = %q", got)
	}
}

func TestGemExtensions(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "specifications"), 0o755)
	spec := "Gem::Specification.new do |s|\n  s.name = \"x\".freeze\n" +
		"  s.extensions = [\"ext/x/extconf.rb\".freeze, \"ext/y/Rakefile\".freeze]\nend\n"
	os.WriteFile(filepath.Join(root, "specifications", "x-1.0.gemspec"), []byte(spec), 0o644)
	got := gemExtensions(&resolvedGemDir{Name: "x", Version: "1.0", GemRoot: root})
	if !reflect.DeepEqual(got, []string{"ext/x/extconf.rb"}) {
		t.Fatalf("got %q", got)
	}
}

func TestWriteExtensionPackage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ext00_x")
	ext := &nativeExt{Gem: "x", Version: "1.0", Feature: "x/x", Init: "Init_x",
		Sources: []string{"/src/x.c", "/src/y.cc"}, CFlags: []string{"-I/inc dir"}, Defines: []string{`H="h.h"`, "HAVE_A"}, LDFlags: []string{"-lz"}}
	if err := writeExtensionPackage(ext, dir, "ext00_x"); err != nil {
		t.Fatal(err)
	}
	g, _ := os.ReadFile(filepath.Join(dir, "ext.go"))
	for _, want := range []string{"#cgo CFLAGS: -I${SRCDIR} '-I/inc dir' -DORUBY_CAPI_STATIC -w", "#cgo CXXFLAGS:", "#cgo LDFLAGS: -lz",
		"void Init_x(void);", `capi.GemExtension("x", "x/x", unsafe.Pointer(C.Init_x))`} {
		if !strings.Contains(string(g), want) {
			t.Errorf("ext.go lacks %q:\n%s", want, g)
		}
	}
	d, _ := os.ReadFile(filepath.Join(dir, "oruby_ext_defs.h"))
	if !strings.Contains(string(d), `#define H "h.h"`) || !strings.Contains(string(d), "#define HAVE_A 1") {
		t.Errorf("defines:\n%s", d)
	}
	if w, _ := os.ReadFile(filepath.Join(dir, "src01_y.cc")); !strings.Contains(string(w), `#include "/src/y.cc"`) {
		t.Errorf("wrapper: %s", w)
	}
}

// An embedded gem's (oruby.GemSpec) installed versions up to its own are
// left out of the build (the Go gem stands in for them, nothing to pack or
// compile); a newer one is packed and its extension built, as any gem's.
func TestEmbeddedGemVersionsInBuild(t *testing.T) {
	ev, ok := oruby.EmbeddedGemVersion("racc")
	if !ok {
		t.Skip("no embedded racc")
	}
	for _, c := range []struct {
		version string
		packed  bool
	}{{"1.0.0", false}, {ev, false}, {"99.0.0", true}} {
		root := t.TempDir()
		dir := filepath.Join(root, "gems", "racc-"+c.version)
		if err := os.MkdirAll(filepath.Join(dir, "lib"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "specifications"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GEM_PATH", root)
		t.Setenv("GEM_HOME", root)
		app := t.TempDir()
		if err := os.WriteFile(filepath.Join(app, "Gemfile"), []byte("gem 'racc'\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if c.version == "99.0.0" {
			// locked to the embedded version: what is installed besides does not count
			lock := "GEM\n  specs:\n    racc (" + ev + ")\n\nDEPENDENCIES\n  racc\n"
			if err := os.WriteFile(filepath.Join(app, "Gemfile.lock"), []byte(lock), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, gems, _ := resolveGemfileGems(filepath.Join(app, "Gemfile"), app, nil, false); len(gems) != 0 {
				t.Errorf("racc locked to %s: packed %v", ev, gems[0])
			}
			os.Remove(filepath.Join(app, "Gemfile.lock"))
		}
		_, gems, err := resolveGemfileGems(filepath.Join(app, "Gemfile"), app, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		packed := false
		for _, g := range gems {
			packed = packed || (g.Name == "racc" && g.Version == c.version)
		}
		if packed != c.packed {
			t.Errorf("racc %s (embedded %s): packed = %v, want %v", c.version, ev, packed, c.packed)
		}
	}
}

func TestExtPolicy(t *testing.T) {
	// Default mode is "c": no Go extensions unless explicitly requested
	pol, err := newExtPolicy(ExtensionsConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if pol.Mode != "c" {
		t.Fatalf("default mode = %q, want c", pol.Mode)
	}
	if _, ok := pol.wantsGo("pg"); ok {
		t.Fatal("mode=c should not select pg Go ext by default")
	}

	// Explicit Go override with alias
	pol, err = newExtPolicy(ExtensionsConfig{Mode: "c", Go: []string{"zstd", "oruby-vips"}})
	if err != nil {
		t.Fatal(err)
	}
	if sp, ok := pol.wantsGo("zstd-ruby"); !ok || sp.ImportPath != compiler.GoExtModule+"/zstd" {
		t.Fatalf("zstd-ruby: got (%+v, %v)", sp, ok)
	}
	if sp, ok := pol.wantsGo("ruby-vips"); !ok || sp.ImportPath != compiler.GoExtModule+"/oruby-vips" {
		t.Fatalf("ruby-vips: got (%+v, %v)", sp, ok)
	}
	if _, ok := pol.wantsGo("pg"); ok {
		t.Fatal("pg should remain C mode")
	}

	// Mode "go" with per-gem C override
	pol, err = newExtPolicy(ExtensionsConfig{Mode: "go", C: []string{"nokogiri", "zstd"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := pol.wantsGo("pg"); !ok {
		t.Fatal("mode=go should select pg")
	}
	if _, ok := pol.wantsGo("nokogiri"); ok {
		t.Fatal("extensions.c should keep nokogiri in C mode")
	}
	if _, ok := pol.wantsGo("zstd-ruby"); ok {
		t.Fatal("extensions.c alias zstd should keep zstd-ruby in C mode")
	}

	// Mode "auto": does not eagerly choose Go, but allows auto fallback unless forced C
	pol, err = newExtPolicy(ExtensionsConfig{Mode: "auto", C: []string{"pg"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := pol.wantsGo("msgpack"); ok {
		t.Fatal("mode=auto should try C first")
	}
	if _, ok := pol.canAutoFallback("msgpack"); !ok {
		t.Fatal("mode=auto should allow fallback for msgpack")
	}
	if _, ok := pol.canAutoFallback("pg"); ok {
		t.Fatal("mode=auto must respect extensions.c override for pg")
	}

	// Invalid mode and unknown extension name fail cleanly
	if _, err := newExtPolicy(ExtensionsConfig{Mode: "bogus"}); err == nil {
		t.Fatal("expected error for invalid mode")
	}
	if _, err := newExtPolicy(ExtensionsConfig{Go: []string{"nonexistent-gem-xyz"}}); err == nil {
		t.Fatal("expected error for unknown Go extension")
	}
}

func TestPureBigDecimalExtension(t *testing.T) {
	dir := t.TempDir()
	extDir := filepath.Join(dir, "ext", "bigdecimal")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extDir, "extconf.rb"), []byte("abort 'C extension must not be built'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pol, err := newExtPolicy(ExtensionsConfig{Mode: "go"})
	if err != nil {
		t.Fatal(err)
	}
	pol.Pure = true
	exts, goExts, errs := projectExtensionsWithPolicy("unused", []*resolvedGemDir{{Name: "bigdecimal", Version: "4.1.4", Dir: dir}}, t.TempDir(), pol, nil, false)
	if len(exts) != 0 || len(goExts) != 0 || len(errs) != 0 {
		t.Fatalf("pure BigDecimal should use built-in implementation: C=%v Go=%v errors=%v", exts, goExts, errs)
	}
}

func TestGoExtGemfileResolution(t *testing.T) {
	// Fake GEM_HOME with puma (ExtOnly) installed and pg NOT installed at all
	root := t.TempDir()
	pumaDir := filepath.Join(root, "gems", "puma-6.4.0")
	if err := os.MkdirAll(filepath.Join(pumaDir, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pumaDir, "lib", "puma.rb"), []byte("module Puma; end\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "specifications"), 0o755); err != nil {
		t.Fatal(err)
	}
	spec := "Gem::Specification.new do |s|\n  s.name = \"puma\"\n  s.version = \"6.4.0\"\n  s.extensions = [\"ext/puma_http11/extconf.rb\"]\nend\n"
	if err := os.WriteFile(filepath.Join(root, "specifications", "puma-6.4.0.gemspec"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GEM_PATH", root)
	t.Setenv("GEM_HOME", root)
	t.Setenv("HOME", t.TempDir())

	app := t.TempDir()
	if err := os.WriteFile(filepath.Join(app, "Gemfile"), []byte("gem 'pg'\ngem 'puma'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Gemfile.lock"), []byte("GEM\n  specs:\n    pg (1.5.9)\n    puma (6.4.0)\n\nDEPENDENCIES\n  pg\n  puma\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pol, err := newExtPolicy(ExtensionsConfig{Mode: "go"})
	if err != nil {
		t.Fatal(err)
	}
	_, resolved, goExts, err := resolveGemfileGemsWithPolicy(filepath.Join(app, "Gemfile"), app, nil, pol, false)
	if err != nil {
		t.Fatal(err)
	}
	// pg is non-ExtOnly -> not in resolved (even without being installed), but IS in goExts
	// puma is ExtOnly -> STILL in resolved (its Ruby lib/ must be packed) AND in goExts
	if len(resolved) != 1 || resolved[0].Name != "puma" {
		t.Fatalf("resolved = %+v, want only puma", resolved)
	}
	if len(goExts) != 2 || goExts[0].Gem != "pg" || goExts[1].Gem != "puma" {
		t.Fatalf("goExts = %+v, want [pg puma]", goExts)
	}
}

func TestOrbRejectsGoExtensions(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.rb"), []byte("puts 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	if code := runBuildSubcommand(mrb, "oruby", []string{"--target=orb", "--go-ext=fast_blank", dir}); code == 0 {
		t.Fatal("expected target=orb with --go-ext to fail")
	}
	if code := runBuildSubcommand(mrb, "oruby", []string{"--target=orb", "--ext-mode=go", dir}); code == 0 {
		t.Fatal("expected target=orb with --ext-mode=go to fail")
	}
}

func TestNativeTargetWithGoExts(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORUBY_SRC", root)
	oruby.SetInstallPrefix(root)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.rb"), []byte("require 'fast_blank'\nputs '   '.blank?\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The compiler groups projects with more than 40 Ruby files.
	libDir := filepath.Join(dir, "lib")
	if err := os.Mkdir(libDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 40 {
		path := filepath.Join(libDir, fmt.Sprintf("module_%d.rb", i))
		if err := os.WriteFile(path, []byte("nil\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	if code := runBuildSubcommand(mrb, "oruby", []string{"--target=native", "--no-gems", "--go-ext=fast_blank,zstd", dir}); code != 0 {
		t.Fatalf("oruby build --target=native failed with code %d", code)
	}
	goOut := filepath.Join(dir, "build", filepath.Base(dir)+"_go")
	modData, err := os.ReadFile(filepath.Join(goOut, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"replace github.com/oruby/oruby => " + root,
		"replace " + compiler.GoExtModule + " => " + filepath.Join(root, "goext"),
	} {
		if !strings.Contains(string(modData), want) {
			t.Errorf("generated go.mod missing %q:\n%s", want, modData)
		}
	}
	rtData, err := os.ReadFile(filepath.Join(goOut, "main", "aot_runtime.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"orubyapp/main/g000"`,
		`"` + compiler.GoExtModule + `/oruby-fast_blank"`,
		`"` + compiler.GoExtModule + `/zstd"`,
	} {
		if !strings.Contains(string(rtData), want) {
			t.Errorf("generated aot_runtime.go missing %q", want)
		}
	}
	if code := runBuildSubcommand(mrb, "oruby", []string{
		"--target=native", "--no-gems", "--go-ext=fast_blank,zstd", "--aot-scope=app", "--aot-vm=lib/module_0.rb", dir,
	}); code != 0 {
		t.Fatalf("selective native rebuild failed with code %d", code)
	}
	if _, err := os.Stat(filepath.Join(goOut, "main", "g000")); !os.IsNotExist(err) {
		t.Fatalf("old generated group still exists: %v", err)
	}
}

func TestBuildNativePure(t *testing.T) {
	dir := t.TempDir()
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
	if err := os.WriteFile(filepath.Join(dir, "app.rb"), []byte(`require_relative "lib/helper"
require "json"
require "digest"

msg = Helper.greet("orubyc")
puts JSON.generate({"msg" => msg, "sha" => Digest::SHA256.hexdigest(msg)})
`), 0o644); err != nil {
		t.Fatal(err)
	}

	mrb := oruby.MrbOpen()
	defer mrb.Close()

	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORUBY_SRC", root)

	if code := runBuildSubcommand(mrb, "oruby", []string{"--target=native", "--runtime=pure", "--no-gems", "-o", filepath.Join(dir, "app.orb"), dir}); code != 0 {
		t.Fatalf("oruby build --target=native --runtime=pure failed with code %d", code)
	}

	goOut := filepath.Join(dir, "app_go")
	bin := filepath.Join(dir, "pure_app")
	build := exec.Command("go", "build", "-tags", "oruby_pure", "-trimpath", "-o", bin, "./main")
	build.Dir = goOut
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=-mod=mod", "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("CGO_ENABLED=0 go build failed: %v\n%s", err, out)
	}

	out, err := exec.Command(bin).CombinedOutput()
	if err != nil {
		t.Fatalf("pure_app failed: %v\n%s", err, out)
	}
	want := `{"msg":"hello, orubyc","sha":"b3f6be79b48b6e9f6d49fd72a57b57373b985f21d2354abd45620ba721396079"}` + "\n"
	if string(out) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestBuildExePure(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.rb"), []byte(`require "json"
require "base64"

puts JSON.generate({"b64" => Base64.strict_encode64("pure-exe")})
`), 0o644); err != nil {
		t.Fatal(err)
	}

	mrb := oruby.MrbOpen()
	defer mrb.Close()

	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORUBY_SRC", root)

	orbOut := filepath.Join(dir, "app.orb")
	if code := runBuildSubcommand(mrb, "oruby", []string{"--target=exe", "--runtime=pure", "--no-gems", "-o", orbOut, dir}); code != 0 {
		t.Fatalf("oruby build --target=exe --runtime=pure failed with code %d", code)
	}

	exe := filepath.Join(dir, "app")
	out, err := exec.Command(exe).CombinedOutput()
	if err != nil {
		t.Fatalf("pure exe failed: %v\n%s", err, out)
	}
	want := `{"b64":"cHVyZS1leGU="}` + "\n"
	if string(out) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestBuildExePureWithGoExt(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.rb"), []byte(`require "bcrypt"

h = BCrypt::Password.create("secret123", cost: 4)
puts BCrypt::Password.new(h) == "secret123"
`), 0o644); err != nil {
		t.Fatal(err)
	}

	mrb := oruby.MrbOpen()
	defer mrb.Close()

	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORUBY_SRC", root)

	orbOut := filepath.Join(dir, "app.orb")
	if code := runBuildSubcommand(mrb, "oruby", []string{"--target=exe", "--runtime=pure", "--go-ext=bcrypt", "--no-gems", "-o", orbOut, dir}); code != 0 {
		t.Fatalf("oruby build --target=exe --runtime=pure --go-ext=bcrypt failed with code %d", code)
	}

	exe := filepath.Join(dir, "app")
	out, err := exec.Command(exe).CombinedOutput()
	if err != nil {
		t.Fatalf("pure exe with bcrypt failed: %v\n%s", err, out)
	}
	if string(out) != "true\n" {
		t.Fatalf("got:\n%s\nwant: true\n", out)
	}
}

// railsGemsBoot puts the installed gems of Rails 8.1.4.1 under RAILS_GEMS_DIR
// on the load path.
const railsGemsBoot = `module Nokogiri
  VERSION = "1.19.7"
  def self.uses_gumbo?; false; end
  module XML
    class Node; end
    class Document < Node; end
    class DocumentFragment < Node; end
    class Element < Node; end
    class Text < Node; end
    class CDATA < Text; end
    class Comment < Node; end
    module SAX
      class Document; end
    end
  end
  module HTML4
    class Document < XML::Document; end
    class DocumentFragment < XML::DocumentFragment; end
  end
  HTML = HTML4
end
$LOADED_FEATURES << "nokogiri.rb"
def (Kernel).require_with_nokogiri_stub(name); end

module Gem
  class Version
    include Comparable
    def initialize(v)
      @version = v.to_s
      @segments = @version.split(".").map(&:to_i)
    end
    def self.new(v); v.is_a?(self) ? v : super; end
    def to_s; @version; end
    def <=>(other)
      other = Version.new(other) unless other.is_a?(Version)
      @segments <=> other.instance_variable_get(:@segments)
    end
  end
  def self.path; []; end
  def self.dir; ""; end
  def self.default_dir; ""; end
  def self.loaded_specs; {}; end
end
def gem(*); true; end

gems_dir = ENV.fetch("RAILS_GEMS_DIR")
[
  "activesupport-8.1.4.1",
  "activemodel-8.1.4.1",
  "activerecord-8.1.4.1",
  "actionpack-8.1.4.1",
  "actionview-8.1.4.1",
  "railties-8.1.4.1",
  "rack-3.2.8",
  "rack-session-2.1.2",
  "rack-test-2.3.0",
  "rackup-2.3.1",
  "i18n-1.15.2",
  "tzinfo-2.0.6",
  "concurrent-ruby-1.3.8",
  "zeitwerk-2.8.3",
  "thor-1.5.0",
  "rake-13.4.2",
  "rails-html-sanitizer-1.7.2",
  "rails-dom-testing-2.3.0",
  "loofah-2.25.3",
  "crass-1.0.8",
].each do |g|
  lib = File.join(gems_dir, g, "lib")
  $LOAD_PATH << lib if File.directory?(lib)
end
`

func TestBuildPureRailsAPI(t *testing.T) {
	orubycBin, err := filepath.Abs(filepath.Join("..", "..", "bin", "orubyc"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(orubycBin); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	home, _ := os.UserHomeDir()
	gemsDir := filepath.Join(home, ".local", "share", "mise", "installs", "ruby", "4.0.10", "lib", "ruby", "gems", "4.0.0", "gems")
	if _, err := os.Stat(filepath.Join(gemsDir, "railties-8.1.4.1", "lib")); err != nil {
		t.Skipf("Rails 8.1 gems not found under %s", gemsDir)
	}

	dir := t.TempDir()
	writeSkeleton := func(rel, content string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeSkeleton("oruby.yml", `entrypoint: app.rb
include:
  - app.rb
`)
	writeSkeleton("config.ru", "# Rackup entrypoint\n")
	writeSkeleton("config/boot.rb", railsGemsBoot)
	writeSkeleton("config/application.rb", `require_relative "boot"
require "rails"
require "active_model/railtie"
require "active_record/railtie"
require "action_controller/railtie"

module DemoApi
  class Application < Rails::Application
    config.load_defaults 8.1
    config.root = File.expand_path("..", __dir__)
    config.api_only = true
    config.enable_reloading = false
    config.eager_load = false
    config.secret_key_base = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
    config.hosts.clear
    config.logger = Logger.new(nil)
    config.active_record.logger = nil
  end
end
`)
	writeSkeleton("config/environment.rb", `require_relative "application"
Rails.application.initialize!
`)
	writeSkeleton("config/routes.rb", `Rails.application.routes.draw do
  get "/health", to: "health#show"
  resources :posts, only: [:index, :show, :create]
end
`)
	writeSkeleton("config/database.yml", `default: &default
  adapter: sqlite3
  pool: 5
  timeout: 5000

production:
  <<: *default
  database: <%= ENV.fetch("RAILS_DB_PATH") %>
`)
	writeSkeleton("app/models/post.rb", `class Post < ActiveRecord::Base
end
`)
	writeSkeleton("app/controllers/health_controller.rb", `class HealthController < ActionController::API
  def show
    render json: { status: "ok", rails: Rails.version }
  end
end
`)
	writeSkeleton("app/controllers/posts_controller.rb", `class PostsController < ActionController::API
  def index
    if ENV["IBIS_JSON"] == "1"
      json = Post.with_connection { |c| c.raw_connection.oruby_query_typed_json("posts_list") }
      return render body: json, content_type: "application/json"
    end
    rows = Post.order(:id).map { |p| { id: p.id, title: p.title, body: p.body } }
    render json: rows
  end

  def create
    data = JSON.parse(request.body.read)
    p = Post.create!(title: data["title"], body: data["body"])
    render json: { id: p.id, title: p.title, body: p.body }, status: :created
  end
end
`)
	writeSkeleton("app.rb", `if !ENV["RAILS_ENV_FILE"].to_s.empty?
  require ENV["RAILS_ENV_FILE"]
else
  require_relative "config/environment"
end

ActiveRecord::Migration.verbose = false
ActiveRecord::Schema.define do
  create_table :posts, if_not_exists: true do |t|
    t.string :title, null: false
    t.text :body
    t.timestamps
  end
end

def call_rack(method, path, body = "")
  env = {
    "REQUEST_METHOD" => method,
    "PATH_INFO" => path,
    "SCRIPT_NAME" => "",
    "QUERY_STRING" => "",
    "SERVER_NAME" => "localhost",
    "SERVER_PORT" => "80",
    "rack.version" => [1, 3],
    "rack.url_scheme" => "http",
    "rack.input" => StringIO.new(body),
    "rack.errors" => $stderr,
  }
  env["CONTENT_TYPE"] = "application/json" unless body.empty?
  status, _hdr, res_body = Rails.application.call(env)
  chunks = +""
  res_body.each { |c| chunks << c }
  [status, chunks]
end

h_status, h_body = call_rack("GET", "/health")
c_status, c_body = call_rack("POST", "/posts", '{"title":"Packaged","body":"oruby build"}')
i_status, i_body = call_rack("GET", "/posts")

puts JSON.generate({
  health_status: h_status,
  health: JSON.parse(h_body),
  create_status: c_status,
  created: JSON.parse(c_body),
  index_status: i_status,
  posts: JSON.parse(i_body)
})
`)

	mrb := oruby.MrbOpen()
	defer mrb.Close()

	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORUBY_SRC", root)

	runRails := func(t *testing.T, exe, envFile, ibisJSON string) string {
		t.Helper()
		cmd := exec.Command(exe)
		cmd.Dir = t.TempDir()
		cmd.Env = append(os.Environ(),
			"RAILS_ENV=production",
			"RAILS_DB_PATH="+filepath.Join(t.TempDir(), "prod.sqlite3"),
			"RAILS_GEMS_DIR="+gemsDir,
			"RAILS_ENV_FILE="+envFile,
			"IBIS_JSON="+ibisJSON,
			"ORUBY_EVAL_COMPILER="+orubycBin,
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("packaged Rails API failed: %v\n%s", err, out)
		}
		text := string(out)
		for _, want := range []string{`"health_status":200`, `"rails":"8.1.4.1"`, `"create_status":201`, `"index_status":200`, `"title":"Packaged"`} {
			if !strings.Contains(text, want) {
				t.Fatalf("missing %q in output:\n%s", want, out)
			}
		}
		return text
	}

	orbOut := filepath.Join(dir, "demo_api.orb")
	exe := filepath.Join(dir, "demo_api")
	if code := runBuildSubcommand(mrb, "oruby", []string{"--target=exe", "--runtime=pure", "--go-ext=sqlite3", "--no-gems", "-o", orbOut, dir}); code != 0 {
		t.Fatalf("oruby build --target=exe --runtime=pure --go-ext=sqlite3 failed with code %d", code)
	}
	want := runRails(t, exe, filepath.Join(dir, "config", "environment.rb"), "")

	t.Run("ibis", func(t *testing.T) {
		writeSkeleton("oruby.yml", `entrypoint: app.rb
include:
  - app.rb
  - app
  - config
  - config.ru
`)
		projections, err := os.ReadFile(filepath.Join(root, "cmd", "orubyc", "testdata", "rails_projections.json"))
		if err != nil {
			t.Fatal(err)
		}
		writeSkeleton("projections.json", string(projections))
		project := filepath.Join(t.TempDir(), "generated")
		if code := runBuildSubcommand(mrb, "oruby", []string{"--target=ibis", "--ibis-projections=projections.json", "--no-gems", "-o", project, dir}); code != 0 {
			t.Fatalf("Ibis generation failed with code %d", code)
		}
		for _, name := range []string{"go.mod", "main/main.go", "main/ruby_app_m0.go", "main/aot_bundle.orb", "main/ibis_projections.go"} {
			if _, err := os.Stat(filepath.Join(project, name)); err != nil {
				t.Fatal(err)
			}
		}
		controllers, err := filepath.Glob(filepath.Join(project, "main", "ruby_posts_controller_m*.go"))
		if err != nil || len(controllers) != 1 {
			t.Fatalf("expected one generated PostsController source file, got %v (%v)", controllers, err)
		}
		bin := filepath.Join(t.TempDir(), "ibis")
		build := exec.Command("go", "build", "-tags", "oruby_pure", "-o", bin, "./main")
		build.Dir = project
		build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOWORK=off", "GOFLAGS=")
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("go build: %v\n%s", err, out)
		}
		if got := runRails(t, bin, "", "1"); got != want {
			t.Fatalf("Ibis output differs from pure exe\ngot:\n%s\nwant:\n%s", got, want)
		}
	})
}
