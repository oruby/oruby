package load

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/oruby/oruby"
)

func TestLoadStartsPrivateVisibilityScope(t *testing.T) {
	const source = `
      def loader_default_private = :private
      raise "visible during load" unless method(:loader_default_private).owner.private_method_defined?(:loader_default_private)

      def loader_named_public = :named
      public :loader_named_public
      public
      def loader_scope_public = :scope
      def loader_named_protected = :protected
      protected :loader_named_protected
      private
      def loader_explicit_private = :explicit
    `
	for _, mode := range []struct {
		name     string
		call     string
		wrapped  bool
		bytecode bool
	}{
		{name: "source load", call: "load"},
		{name: "source require", call: "require"},
		{name: "source wrapped load", call: "load", wrapped: true},
		{name: "bytecode load", call: "load", bytecode: true},
		{name: "bytecode require", call: "require", bytecode: true},
		{name: "bytecode wrapped load", call: "load", wrapped: true, bytecode: true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			mrb := openLoadTestState(t)
			filename := "visibility.rb"
			data := []byte(source)
			if mode.bytecode {
				context := mrb.MrbCcontextNew()
				defer context.Free()
				context.Filename(filename)
				parser, err := mrb.ParseString(source, context)
				if err != nil {
					t.Fatal(err)
				}
				defer parser.Free()
				proc, err := mrb.GenerateCode(parser)
				if err != nil {
					t.Fatal(err)
				}
				var buf bytes.Buffer
				if _, err := mrb.DumpIrep(proc.IRep(), oruby.DumpDebugInfo, &buf); err != nil {
					t.Fatal(err)
				}
				filename, data = "visibility.mrb", buf.Bytes()
			}
			path := filepath.Join(t.TempDir(), filename)
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			target := "Object"
			call := mode.call + "(" + strconv.Quote(path)
			prefix := ""
			if mode.wrapped {
				target = "LoaderVisibilityFixture"
				prefix = target + " = Module.new\n"
				call += ", " + target
			}
			v, err := mrb.Eval(prefix + "public\n" + call + ")\nowner = " + target + `
              def loader_caller_public = :caller
              owner.private_method_defined?(:loader_default_private) &&
                owner.private_method_defined?(:loader_explicit_private) &&
                owner.public_method_defined?(:loader_named_public) &&
                owner.public_method_defined?(:loader_scope_public) &&
                owner.protected_method_defined?(:loader_named_protected) &&
                Object.public_method_defined?(:loader_caller_public)
            `)
			if err != nil || !v.Bool() {
				t.Fatalf("loaded visibility = %v, %v; want true", v, err)
			}
		})
	}
}

func Test_fullName(t *testing.T) {
	//
}

func Test_require(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

}

func openLoadTestState(t *testing.T) *oruby.MrbState {
	t.Helper()
	mrb := oruby.MrbOpen()
	t.Cleanup(mrb.Close)
	if _, err := mrb.Resolve("load"); err != nil {
		t.Fatal(err)
	}
	return mrb
}

func writeAutoloadFile(t *testing.T, name, source string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAutoloadIsDeferredAndModuleScoped(t *testing.T) {
	mrb := openLoadTestState(t)
	alphaPath := writeAutoloadFile(t, "alpha.rb", `AutoloadAlpha::VALUE = "alpha"; $autoload_alpha_count = ($autoload_alpha_count || 0) + 1`)
	betaPath := writeAutoloadFile(t, "beta.rb", `AutoloadBeta::VALUE = "beta"; $autoload_beta_count = ($autoload_beta_count || 0) + 1`)
	globalPath := writeAutoloadFile(t, "global.rb", `TopAutoloadFixture = "global"; $autoload_global_count = ($autoload_global_count || 0) + 1`)
	setup := "module AutoloadAlpha; autoload(:VALUE, " + strconv.Quote(alphaPath) + "); end; " +
		"module AutoloadBeta; autoload(\"VALUE\", " + strconv.Quote(betaPath) + "); end; " +
		"autoload(:TopAutoloadFixture, " + strconv.Quote(globalPath) + ")"
	if _, err := mrb.Eval(setup); err != nil {
		t.Fatalf("register autoloads: %v", err)
	}
	for _, global := range []string{"$autoload_alpha_count", "$autoload_beta_count", "$autoload_global_count"} {
		got, err := mrb.Eval(global)
		if err != nil || !got.IsNil() {
			t.Fatalf("%s before lookup = %v, %v; want nil", global, got, err)
		}
	}
	for _, tc := range []struct {
		code string
		want string
	}{
		{"AutoloadAlpha.autoload?(:VALUE)", alphaPath},
		{`AutoloadBeta.autoload?("VALUE")`, betaPath},
	} {
		got, err := mrb.Eval(tc.code)
		if err != nil || mrb.String(got) != tc.want {
			t.Fatalf("%s = %q, %v; want %q", tc.code, mrb.String(got), err, tc.want)
		}
	}
	for _, tc := range []struct {
		code string
		want string
	}{
		{"AutoloadAlpha::VALUE", "alpha"},
		{"AutoloadBeta::VALUE", "beta"},
		{"AutoloadAlpha::VALUE", "alpha"},
		{"TopAutoloadFixture", "global"},
	} {
		got, err := mrb.Eval(tc.code)
		if err != nil || mrb.String(got) != tc.want {
			t.Fatalf("%s = %q, %v; want %q", tc.code, mrb.String(got), err, tc.want)
		}
	}
	for _, global := range []string{"$autoload_alpha_count", "$autoload_beta_count", "$autoload_global_count"} {
		got, err := mrb.Eval(global)
		if err != nil || got.Int() != 1 {
			t.Fatalf("%s after lookup = %v, %v; want 1", global, got, err)
		}
	}
	for _, code := range []string{"AutoloadAlpha.autoload?(:VALUE)", `AutoloadBeta.autoload?("VALUE")`} {
		got, err := mrb.Eval(code)
		if err != nil || !got.IsNil() {
			t.Fatalf("%s after loading = %v, %v; want nil", code, got, err)
		}
	}
}

func TestAutoloadFailureCanBeRetried(t *testing.T) {
	mrb := openLoadTestState(t)
	path := filepath.Join(t.TempDir(), "retry.rb")
	if err := os.WriteFile(path, []byte(`raise "autoload failed"`), 0600); err != nil {
		t.Fatal(err)
	}
	setup := "module RetryAutoload; autoload(:VALUE, " + strconv.Quote(path) + "); end"
	if _, err := mrb.Eval(setup); err != nil {
		t.Fatalf("register autoload: %v", err)
	}
	if _, err := mrb.Eval("RetryAutoload::VALUE"); err == nil {
		t.Fatal("first constant lookup should fail")
	}
	if got, err := mrb.Eval("RetryAutoload.autoload?(:VALUE)"); err != nil || got.IsNil() {
		t.Fatalf("autoload? after failed load = %v, %v; want retained path", got, err)
	}
	if err := os.WriteFile(path, []byte(`RetryAutoload::VALUE = 73`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := mrb.Eval("RetryAutoload::VALUE")
	if err != nil || got.Int() != 73 {
		t.Fatalf("retried constant lookup = %v, %v; want 73", got, err)
	}
}

func TestAutoloadMissingFileCanBeAddedAndRetried(t *testing.T) {
	mrb := openLoadTestState(t)
	path := filepath.Join(t.TempDir(), "later.rb")
	setup := "module MissingAutoload; autoload(\"VALUE\", " + strconv.Quote(path) + "); end"
	if _, err := mrb.Eval(setup); err != nil {
		t.Fatalf("register missing-file autoload: %v", err)
	}
	if _, err := mrb.Eval("MissingAutoload::VALUE"); err == nil {
		t.Fatal("lookup with missing file should fail")
	}
	if err := os.WriteFile(path, []byte(`MissingAutoload::VALUE = 91`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := mrb.Eval("MissingAutoload::VALUE")
	if err != nil || got.Int() != 91 {
		t.Fatalf("lookup after adding file = %v, %v; want 91", got, err)
	}
}

func TestAutoloadRecursiveLookupFailsAndCanBeRetried(t *testing.T) {
	mrb := openLoadTestState(t)
	path := writeAutoloadFile(t, "recursive.rb", `RecursiveAutoload::VALUE`)
	setup := "module RecursiveAutoload; autoload(:VALUE, " + strconv.Quote(path) + "); end"
	if _, err := mrb.Eval(setup); err != nil {
		t.Fatalf("register recursive autoload: %v", err)
	}
	if _, err := mrb.Eval("RecursiveAutoload::VALUE"); err == nil {
		t.Fatal("recursive lookup should fail instead of recursing indefinitely")
	}
	if err := os.WriteFile(path, []byte(`RecursiveAutoload::VALUE = 17`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := mrb.Eval("RecursiveAutoload::VALUE")
	if err != nil || got.Int() != 17 {
		t.Fatalf("lookup after recursive failure = %v, %v; want 17", got, err)
	}
}

// A file required through a symlinked directory and through its real path is
// one feature, as in MRI.
func TestRequireDedupesSymlinkedPaths(t *testing.T) {
	mrb := openLoadTestState(t)
	realDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(realDir, "once.rb"), []byte(`$once_count = ($once_count || 0) + 1`), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(realDir, link); err != nil {
		t.Fatal(err)
	}
	code := "require " + strconv.Quote(filepath.Join(link, "once")) + "\n" +
		"r = require " + strconv.Quote(filepath.Join(realDir, "once")) + "\n" +
		"[$once_count, r]"
	got, err := mrb.Eval(code)
	if err != nil {
		t.Fatal(err)
	}
	if s := mrb.String(mrb.Call(got, "inspect")); s != "[1, false]" {
		t.Fatalf("symlinked require = %s, want [1, false]", s)
	}
}

func compileTestRite(t *testing.T, mrb *oruby.MrbState, filename, source string) []byte {
	t.Helper()
	c := mrb.MrbCcontextNew()
	defer c.Free()
	c.Filename(filename)
	c.SetNoExec(true)
	val, err := c.LoadBytes([]byte(source))
	if err != nil {
		t.Fatalf("compile %s: %v", filename, err)
	}
	var buf bytes.Buffer
	if _, err := mrb.DumpIrep(mrb.RProc(val).IRep(), oruby.DumpDebugInfo, &buf); err != nil {
		t.Fatalf("dump %s: %v", filename, err)
	}
	return buf.Bytes()
}

func TestTransparentBytecodeAndMrbFallback(t *testing.T) {
	mrb := openLoadTestState(t)
	dir := t.TempDir()

	// 1. Only .mrb exists on disk, but code calls require(".../routes.rb"), load(".../routes.rb"), and autoload(:Val, ".../auto.rb")
	routesMrb := filepath.Join(dir, "routes.mrb")
	if err := os.WriteFile(routesMrb, compileTestRite(t, mrb, "routes.rb", `$routes_loaded = ($routes_loaded || 0) + 1`), 0600); err != nil {
		t.Fatal(err)
	}
	autoMrb := filepath.Join(dir, "auto.mrb")
	if err := os.WriteFile(autoMrb, compileTestRite(t, mrb, "auto.rb", `AutoConst = 99`), 0600); err != nil {
		t.Fatal(err)
	}

	// 2. A file keeps the .rb extension (plus a #! shebang) so Dir.glob("*.rb") sees it, while holding RITE bytecode
	riteInRb := filepath.Join(dir, "in_place.rb")
	shebangRite := append([]byte("#!/usr/bin/env oruby\n"), compileTestRite(t, mrb, "in_place.rb", `$inplace_val = 42`)...)
	if err := os.WriteFile(riteInRb, shebangRite, 0600); err != nil {
		t.Fatal(err)
	}

	routesRbArg := strconv.Quote(filepath.Join(dir, "routes.rb"))
	autoRbArg := strconv.Quote(filepath.Join(dir, "auto.rb"))
	riteInRbArg := strconv.Quote(riteInRb)

	code := `
	  r1 = require ` + routesRbArg + `
	  r2 = require ` + routesRbArg + `
	  l1 = load ` + routesRbArg + `
	  autoload(:AutoConst, ` + autoRbArg + `)
	  r3 = require ` + riteInRbArg + `
	  [r1, r2, l1, $routes_loaded, AutoConst, r3, $inplace_val]
	`
	got, err := mrb.Eval(code)
	if err != nil {
		t.Fatalf("Eval failed: %v", err)
	}
	want := "[true, false, true, 2, 99, true, 42]"
	if s := mrb.String(mrb.Call(got, "inspect")); s != want {
		t.Fatalf("got %s, want %s", s, want)
	}
}

func TestRequireAndLoadOrbBundle(t *testing.T) {
	mrb := openLoadTestState(t)
	dir := t.TempDir()

	// Build a multi-file .orb bundle with a lib/ directory on $LOAD_PATH,
	// a nested model using require_relative, and an entrypoint.
	b := oruby.NewOrbBuilder(oruby.OrbHdrDebugInfo)
	_ = b.AddDir("lib", true)
	_ = b.AddEntry("lib/orb_formatter.rb", oruby.OrbKindMrb, 0, 0644,
		compileTestRite(t, mrb, "lib/orb_formatter.rb", `module OrbFormatter; def self.tag(s) = "[#{s}]"; end`))
	_ = b.AddEntry("models/account.rb", oruby.OrbKindMrb, 0, 0644,
		compileTestRite(t, mrb, "models/account.rb", `
require "orb_formatter"
class OrbAccount
  def label = OrbFormatter.tag("acct")
  def source_file = __FILE__
end
$orb_account_location = caller_locations(0, 1).first
`))
	_ = b.AddEntry("boot.rb", oruby.OrbKindMrb, 0, 0644,
		compileTestRite(t, mrb, "boot.rb", `require_relative "models/account"; $orb_boot_count = ($orb_boot_count || 0) + 1; $orb_label = OrbAccount.new.label`))
	b.SetEntrypoint("boot.rb")

	orbPath := filepath.Join(dir, "app_bundle.orb")
	if err := b.WriteFile(orbPath); err != nil {
		t.Fatal(err)
	}

	orbArg := strconv.Quote(orbPath)
	code := `
	  r1 = require ` + orbArg + `
	  r2 = require ` + orbArg + `
	  r3 = require "orb_formatter"
	  l1 = load ` + orbArg + `
	  [r1, r2, r3, l1, $orb_boot_count, $orb_label, $orb_account_location.path,
	   $orb_account_location.absolute_path, OrbAccount.new.source_file]
	`
	got, err := mrb.Eval(code)
	if err != nil {
		t.Fatalf("Eval failed: %v", err)
	}
	want := `[true, false, false, true, 2, "[acct]", "/@orb/0/models/account.rb", "/@orb/0/models/account.rb", "/@orb/0/models/account.rb"]`
	if s := mrb.String(mrb.Call(got, "inspect")); s != want {
		t.Fatalf("got %s, want %s", s, want)
	}
}

func TestDiskBytecodeCache(t *testing.T) {
	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "cache")
	useDiskCache(t, cacheDir)

	scriptPath := filepath.Join(dir, "cached_mod.rb")
	if err := os.WriteFile(scriptPath, []byte("def cached_val; 42; end\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Cold load -> populates cache
	mrb1, err := oruby.New()
	if err != nil {
		t.Fatal(err)
	}
	v, err := mrb1.Eval(`require ` + strconv.Quote(scriptPath) + `; cached_val`)
	if err != nil {
		mrb1.Close()
		t.Fatalf("cold load failed: %v", err)
	}
	got1 := v.Int()
	mrb1.Close()
	if got1 != 42 {
		t.Fatalf("cold load got %d, want 42", got1)
	}

	var mrbCount int
	_ = filepath.WalkDir(cacheDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(d.Name(), ".mrb") {
			mrbCount++
		}
		return nil
	})
	if mrbCount == 0 {
		t.Fatalf("expected .mrb cache file in %s", cacheDir)
	}

	// 2. Warm load -> cache hit
	mrb2, err := oruby.New()
	if err != nil {
		t.Fatal(err)
	}
	v, err = mrb2.Eval(`require ` + strconv.Quote(scriptPath) + `; cached_val`)
	if err != nil {
		mrb2.Close()
		t.Fatalf("warm load failed: %v", err)
	}
	got2 := v.Int()
	mrb2.Close()
	if got2 != 42 {
		t.Fatalf("warm load got %d, want 42", got2)
	}

	// 3. Modified file + bumped mtime -> invalidates cache
	if err := os.WriteFile(scriptPath, []byte("def cached_val; 99; end\n"), 0644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(scriptPath, future, future); err != nil {
		t.Fatal(err)
	}
	mrb3, err := oruby.New()
	if err != nil {
		t.Fatal(err)
	}
	v, err = mrb3.Eval(`require ` + strconv.Quote(scriptPath) + `; cached_val`)
	if err != nil {
		mrb3.Close()
		t.Fatalf("modified load failed: %v", err)
	}
	got3 := v.Int()
	mrb3.Close()
	if got3 != 99 {
		t.Fatalf("modified load got %d, want 99", got3)
	}

	// 4. Syntax error -> raises SyntaxError without corrupting cache
	badPath := filepath.Join(dir, "broken.rb")
	if err := os.WriteFile(badPath, []byte("def broken(\n"), 0644); err != nil {
		t.Fatal(err)
	}
	mrb4, err := oruby.New()
	if err != nil {
		t.Fatal(err)
	}
	defer mrb4.Close()
	_, err = mrb4.Eval(`begin; require ` + strconv.Quote(badPath) + `; :no_err; rescue SyntaxError => e; e.class.name; end`)
	if err != nil {
		t.Fatalf("syntax error test failed: %v", err)
	}
	if err := os.WriteFile(badPath, []byte("def broken; :fixed; end\n"), 0644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(badPath, future, future)
	v, err = mrb4.Eval(`require ` + strconv.Quote(badPath) + `; broken`)
	if err != nil {
		t.Fatalf("fixed load failed: %v", err)
	}
	if mrb4.String(v) != "fixed" {
		t.Fatalf("fixed load got %q, want fixed", mrb4.String(v))
	}
}

// useDiskCache sets ORUBY_CACHE_DIR for the test (getDiskCache reads it
// once per process)
func useDiskCache(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("ORUBY_CACHE_DIR", dir)
	diskCacheOnce = sync.Once{}
	t.Cleanup(func() { diskCacheOnce = sync.Once{} })
}

func cacheEntries(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(d.Name(), ".mrb") && !strings.HasPrefix(d.Name(), ".tmp-") {
			n++
		}
		return nil
	})
	return n
}

func evalIn(t *testing.T, code string) string {
	t.Helper()
	mrb, err := oruby.New()
	if err != nil {
		t.Fatal(err)
	}
	defer mrb.Close()
	v, err := mrb.Eval(code)
	if err != nil {
		t.Fatalf("%s: %v", code, err)
	}
	return mrb.String(mrb.Call(v, "inspect"))
}

// An edit that keeps the file's size and mtime is still seen (the entry
// holds the source's hash), and replaces the file's one entry
func TestDiskBytecodeCacheContentKeyed(t *testing.T) {
	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "cache")
	useDiskCache(t, cacheDir)
	src := filepath.Join(dir, "same_size.rb")
	stamp := time.Now().Add(-time.Hour)
	write := func(code string) {
		if err := os.WriteFile(src, []byte(code), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(src, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	req := `require ` + strconv.Quote(src) + `; same_size`
	write("def same_size; 11; end\n")
	if got := evalIn(t, req); got != "11" {
		t.Fatalf("cold: %s", got)
	}
	if got := evalIn(t, req); got != "11" {
		t.Fatalf("warm: %s", got)
	}
	write("def same_size; 22; end\n")
	if got := evalIn(t, req); got != "22" {
		t.Fatalf("edited: %s", got)
	}
	if n := cacheEntries(t, cacheDir); n != 1 {
		t.Fatalf("%d cache entries, want 1", n)
	}
}

// alias $new $old in a file loaded as bytecode still applies to the files
// compiled after it
func TestDiskBytecodeCacheGvarAlias(t *testing.T) {
	dir := os.Getenv("ORUBY_TEST_CACHE_CHILD")
	if dir == "" {
		dir = t.TempDir()
	}
	useDiskCache(t, filepath.Join(dir, "cache"))
	a := filepath.Join(dir, "alias_a.rb")
	b := filepath.Join(dir, "alias_b.rb")
	if err := os.WriteFile(a, []byte("alias $oruby_cache_alias $oruby_cache_target\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("def alias_b; $oruby_cache_alias; end\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// a is cached by another process (one in this one would record the
	// alias as it compiles a), then loaded from the cache before b is
	// compiled
	if os.Getenv("ORUBY_TEST_CACHE_CHILD") != "" {
		evalIn(t, `require `+strconv.Quote(a))
		return
	}
	child := exec.Command(os.Args[0], "-test.run=^TestDiskBytecodeCacheGvarAlias$")
	child.Env = append(os.Environ(), "ORUBY_TEST_CACHE_CHILD="+dir)
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
	if n := cacheEntries(t, filepath.Join(dir, "cache")); n != 1 {
		t.Fatalf("%d cache entries after the child, want 1", n)
	}
	got := evalIn(t, `require `+strconv.Quote(a)+`; require `+strconv.Quote(b)+`; $oruby_cache_target = :t; alias_b`)
	if got != ":t" {
		t.Fatalf("alias_b = %s, want :t", got)
	}
}

func TestDiskBytecodeCacheOff(t *testing.T) {
	dir := t.TempDir()
	useDiskCache(t, "0")
	src := filepath.Join(dir, "off.rb")
	if err := os.WriteFile(src, []byte("def off_val; 1; end\n"), 0644); err != nil {
		t.Fatal(err)
	}
	evalIn(t, `require `+strconv.Quote(src))
	if getDiskCache().root != "" {
		t.Fatal("ORUBY_CACHE_DIR=0 left the cache on")
	}
}

// A require searches an installed gem's directory through its listing,
// and still finds a file added to it after it was listed
func TestStableDirIndex(t *testing.T) {
	root := t.TempDir()
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	for _, d := range []string{"specifications", "gems/idx-1.0/lib", "gems/other-2.1/lib"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	lib1, lib2 := filepath.Join(root, "gems/idx-1.0/lib"), filepath.Join(root, "gems/other-2.1/lib")
	if err := os.WriteFile(filepath.Join(lib2, "idx_one.rb"), []byte("$idx_one = 1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if !stableDirs.stableDir(lib1) || stableDirs.stableDir(root) {
		t.Fatal("stable: want the gem's lib directory only")
	}
	stableDirs.reset()
	mrb, err := oruby.New()
	if err != nil {
		t.Fatal(err)
	}
	defer mrb.Close()
	if _, err := mrb.Eval(`$LOAD_PATH.unshift(` + strconv.Quote(lib1) + `, ` + strconv.Quote(lib2) + `); require "idx_one"`); err != nil {
		t.Fatal(err)
	}
	if stableDirs.mayExist(filepath.Join(lib1, "idx_two.rb")) {
		t.Fatal("idx_two.rb listed before it exists")
	}
	if err := os.WriteFile(filepath.Join(lib1, "idx_two.rb"), []byte("$idx_two = 2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.Eval(`require "idx_two"; [$idx_one, $idx_two, $LOADED_FEATURES.count { _1.include?("idx_") }]`)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(mrb.Call(v, "inspect")); got != `[1, 2, 2]` {
		t.Fatalf("got %s", got)
	}
}

func TestGemDirName(t *testing.T) {
	for s, want := range map[string]bool{"rack-3.1.0": true, "net-http-0.6.0": true, "foo-bar": false, "lib": false, "x-1": true} {
		if gemDirName(s) != want {
			t.Errorf("gemDirName(%q) = %v", s, !want)
		}
	}
}

// An autoload for a Go gem's feature does not start again from the gem's
// own init when the feature is required directly (rubygems' net/http has
// autoload :OpenSSL, "openssl"; Bundler then requires "openssl")
func TestAutoloadOfGoGemRequiredDirectly(t *testing.T) {
	oruby.LazyGem("load_test_autoload_gem", func(mrb *oruby.MrbState) interface{} {
		mod := mrb.DefineModule("LoadTestAutoloadGem")
		mod.Const("VALUE", 41)
		return nil
	})
	mrb := openLoadTestState(t)
	got, err := mrb.Eval(`autoload :LoadTestAutoloadGem, "load_test_autoload_gem"
		[require("load_test_autoload_gem"), LoadTestAutoloadGem::VALUE, autoload?(:LoadTestAutoloadGem)].inspect`)
	if err != nil || mrb.String(got) != "[true, 41, nil]" {
		t.Fatalf("require of an autoloaded Go gem = %v, %v; want [true, 41, nil]", got, err)
	}
}
