package pure

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildTestOrb assembles a minimal .orb image (header, payloads, index,
// strings) in the layout ParseOrb reads.
func buildTestOrb(entries []OrbEntry, payloads [][]byte) []byte {
	var data, strs []byte
	offs := make([]uint64, len(entries))
	for i, p := range payloads {
		if len(p) > 0 {
			offs[i] = uint64(orbHeaderSize + len(data))
			data = append(data, p...)
		}
	}
	indexOff := uint64(orbHeaderSize + len(data))
	index := make([]byte, len(entries)*orbEntrySize)
	for i, e := range entries {
		eb := index[i*orbEntrySize:]
		binary.LittleEndian.PutUint32(eb[0:4], uint32(len(strs)))
		binary.LittleEndian.PutUint16(eb[4:6], uint16(len(e.Path)))
		eb[6], eb[7] = e.Kind, e.Flags
		binary.LittleEndian.PutUint64(eb[16:24], offs[i])
		binary.LittleEndian.PutUint64(eb[24:32], uint64(len(payloads[i])))
		strs = append(strs, e.Path...)
	}
	hdr := make([]byte, orbHeaderSize)
	copy(hdr, "ORB\x00")
	binary.LittleEndian.PutUint32(hdr[8:12], uint32(len(entries)))
	binary.LittleEndian.PutUint64(hdr[16:24], indexOff)
	binary.LittleEndian.PutUint64(hdr[24:32], indexOff+uint64(len(index)))
	out := append(hdr, data...)
	out = append(out, index...)
	return append(out, strs...)
}

// TestMountOrbLoadPaths: mounting a bundle adds its virtual load paths to
// $LOAD_PATH, its lib first (the bundle's packed bundler/setup must win),
// and each bundle gets its own root (orb.go's MountOrb).
func TestMountOrbLoadPaths(t *testing.T) {
	img := buildTestOrb([]OrbEntry{
		{Path: "lib/bundler/setup.rb", Kind: 2},
		{Path: "vendor/gems/x/lib", Kind: orbKindDir, Flags: orbFlagLoadPath},
		{Path: "app/models/a.rb", Kind: 2},
	}, [][]byte{[]byte("1"), nil, []byte("2")})
	mrb := Open()
	defer mrb.Close()
	before := mrb.GVGet(mrb.Intern("$LOAD_PATH")).ary().slice()
	if _, err := mrb.MountOrbBytes("one", img); err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.MountOrbBytes("two", img); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, v := range mrb.GVGet(mrb.Intern("$LOAD_PATH")).ary().slice() {
		got = append(got, string(v.str().bytes()))
	}
	want := []string{"/@orb/1/lib", "/@orb/0/lib"}
	for range before {
		want = append(want, "")
	}
	want = append(want, "/@orb/0", "/@orb/0/vendor/gems/x/lib", "/@orb/1", "/@orb/1/vendor/gems/x/lib")
	for i, w := range want {
		if w != "" && (i >= len(got) || got[i] != w) {
			t.Fatalf("$LOAD_PATH = %s\nwant (\"\" = existing) %s", strings.Join(got, ", "), strings.Join(want, ", "))
		}
	}
	if len(got) != len(want) {
		t.Fatalf("$LOAD_PATH = %s, want %d entries", strings.Join(got, ", "), len(want))
	}
}

// TestRequireFromOrbLoadPaths: require finds a mounted bundle's file
// through its load path directories (the bundle's lib, a gem's flagged lib)
// and by virtual path, once; require_relative from code in the bundle
// resolves against the caller's directory there.
func TestRequireFromOrbLoadPaths(t *testing.T) {
	img := buildTestOrb([]OrbEntry{
		{Path: "lib/zz_a.rb", Kind: 2},
		{Path: "gems/g/lib", Kind: orbKindDir, Flags: orbFlagLoadPath},
		{Path: "gems/g/lib/zz_b.rb", Kind: 2},
		{Path: "app/zz_c.rb", Kind: 2},
		{Path: "app/zz_d.rb", Kind: 2},
		{Path: "lib/source_only.rb", Kind: orbKindRuby},
	}, [][]byte{[]byte("1"), nil, []byte("1"), []byte("1"), []byte("1"), []byte("$source_only_file = __FILE__")})
	mrb := Open()
	defer mrb.Close()
	orb, err := mrb.MountOrbBytes("t", img)
	if err != nil {
		t.Fatal(err)
	}
	runs := map[string]int{}
	for _, p := range []string{"lib/zz_a.rb", "gems/g/lib/zz_b.rb", "app/zz_c.rb", "app/zz_d.rb"} {
		orb.RegisterAotFunc(p, func(*MrbState) (Value, error) { runs[p]++; return nilValue, nil })
	}
	for _, name := range []string{"zz_a", "zz_b", "zz_a", "/@orb/0/app/zz_c"} {
		if _, err := mrb.Require(name); err != nil {
			t.Fatalf("require %s: %v", name, err)
		}
	}
	if runs["lib/zz_a.rb"] != 1 || runs["gems/g/lib/zz_b.rb"] != 1 || runs["app/zz_c.rb"] != 1 {
		t.Fatalf("runs = %v, want a, b and c once each", runs)
	}
	orubyc, _ := filepath.Abs(filepath.Join("..", "bin", "orubyc"))
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("require_relative part needs bin/orubyc: %v", err)
	}
	sub := NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	mrb.SetEvalCompiler(sub)
	if _, err := mrb.EvalString(`require_relative "zz_d"`, "/@orb/0/app/main.rb", 1, mrb.TopSelf(), nil); err != nil {
		t.Fatalf("require_relative: %v", err)
	}
	if runs["app/zz_d.rb"] != 1 {
		t.Fatalf("require_relative did not run app/zz_d.rb: %v", runs)
	}
	if loaded, err := mrb.Require("source_only"); err != nil || !loaded {
		t.Fatalf("require source-only ORB entry: %t, %v", loaded, err)
	}
	if got := mrb.GetGV("$source_only_file").String(); got != "/@orb/0/lib/source_only.rb" {
		t.Fatalf("source-only __FILE__ = %q", got)
	}
	if loaded, err := mrb.Require("source_only"); err != nil || loaded {
		t.Fatalf("repeat require of source-only ORB entry: %t, %v", loaded, err)
	}
}

func TestLoadMountedAOTFile(t *testing.T) {
	const name = "config/routes.rb"
	mrb := Open()
	defer mrb.Close()
	orb, err := mrb.MountOrbBytes("routes", buildTestOrb(
		[]OrbEntry{{Path: name, Kind: orbKindMrb}},
		[][]byte{{0}},
	))
	if err != nil {
		t.Fatal(err)
	}
	runs := 0
	orb.RegisterAotFunc(name, func(*MrbState) (Value, error) {
		runs++
		return nilValue, nil
	})
	path := orb.MountRoot + "/" + name
	for range 2 {
		got, err := mrb.Funcall(mrb.TopSelf(), "load", mrb.StrNew(path))
		if err != nil || got != trueValue {
			t.Fatalf("load %s = %v, %v, want true", path, got, err)
		}
	}
	if runs != 2 {
		t.Fatalf("load ran %d times, want 2", runs)
	}
	if ok, err := mrb.Require(path); err != nil || !ok || runs != 3 {
		t.Fatalf("require after load = %v, %v, %d total runs, want true, nil, 3", ok, err, runs)
	}
}

// TestOrbFilesystem: OrbStat, OrbReadDir and OrbRelativePath see a mounted
// bundle as a directory tree, with the directories its entries imply.
func TestOrbFilesystem(t *testing.T) {
	img := buildTestOrb([]OrbEntry{
		{Path: "gems/g/lib/g.rb", Kind: orbKindRuby},
		{Path: "gems/g/lib/g/version.rb", Kind: orbKindRuby},
		{Path: "app/views/a.html.erb", Kind: 3},
	}, [][]byte{[]byte("12"), []byte("1"), []byte("abc")})
	mrb := Open()
	defer mrb.Close()
	if _, err := mrb.MountOrbBytes("fs", img); err != nil {
		t.Fatal(err)
	}
	for p, wantDir := range map[string]bool{"/@orb/0": true, "/@orb/0/gems/g": true, "/@orb/0/gems/g/lib/g": true, "/@orb/0/gems/g/lib/g.rb": false, "/@orb/0/app/views/a.html.erb": false} {
		fi, err := mrb.OrbStat(p)
		if err != nil || fi.IsDir() != wantDir {
			t.Fatalf("OrbStat(%s) = %v, %v; want dir=%v", p, fi, err, wantDir)
		}
	}
	if fi, _ := mrb.OrbStat("/@orb/0/gems/g/lib/g.rb"); fi.Size() != 2 {
		t.Fatalf("size %d", fi.Size())
	}
	if _, err := mrb.OrbStat("/@orb/0/gems/nope"); err == nil {
		t.Fatal("stat of a missing path must fail")
	}
	ents, err := mrb.OrbReadDir("/@orb/0/gems/g/lib")
	if err != nil || len(ents) != 2 || ents[0].Name() != "g" || !ents[0].IsDir() || ents[1].Name() != "g.rb" || ents[1].IsDir() {
		t.Fatalf("OrbReadDir = %v, %v", ents, err)
	}
	if _, err := mrb.OrbReadDir("/@orb/0/gems/g/lib/g.rb"); err == nil {
		t.Fatal("listing a file must fail")
	}
	if vp, ok := mrb.OrbRelativePath("gems/g/lib/g/version.rb"); !ok || vp != "/@orb/0/gems/g/lib/g/version.rb" {
		t.Fatalf("OrbRelativePath = %q, %v", vp, ok)
	}
	if got := mrb.orbSourcePath("gems/g/lib/g.rb"); got != "/@orb/0/gems/g/lib/g.rb" {
		t.Fatalf("orbSourcePath = %q", got)
	}
}

// TestOrbBytecodeRunsUnderVirtualPath: bundle bytecode compiled under a
// relative name reports its virtual path in __FILE__, caller_locations'
// path and __dir__, as a required file's full path in MRI (Zeitwerk's
// for_gem reads caller_locations(1, 1).first.path).
func TestOrbBytecodeRunsUnderVirtualPath(t *testing.T) {
	orubyc, _ := filepath.Abs(filepath.Join("..", "bin", "orubyc"))
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("needs bin/orubyc: %v", err)
	}
	sub := NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	const name = "gems/g/lib/g/where.rb"
	rite, err := sub.Compile(`$where = [__FILE__, caller_locations(0, 1)[0].path, __dir__]`, name, 1)
	if err != nil {
		t.Fatal(err)
	}
	mrb := Open()
	defer mrb.Close()
	if _, err := mrb.MountOrbBytes("v", buildTestOrb([]OrbEntry{{Path: name, Kind: orbKindMrb}}, [][]byte{rite})); err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.Require("/@orb/0/" + name); err != nil {
		t.Fatal(err)
	}
	got, _ := mrb.Inspect(mrb.GVGet(mrb.Intern("$where")))
	want := `["/@orb/0/gems/g/lib/g/where.rb", "/@orb/0/gems/g/lib/g/where.rb", "/@orb/0/gems/g/lib/g"]`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// TestRaiseErrorKeepsException: re-raising an error from compiled code
// (AotError) or a wrapped Ruby error raises the exception itself, not a
// RuntimeError with its message as text.
func TestRaiseErrorKeepsException(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	exc := mrb.newExc(mrb.nameError, "uninitialized constant X")
	for _, err := range []error{
		&AotError{mrb: mrb, Exc: exc},
		fmt.Errorf("loading: %w", &RubyError{mrb: mrb, exc: exc.basic()}),
	} {
		mrb.exc = nil
		mrb.RaiseError(err)
		if mrb.exc != exc.basic() {
			t.Fatalf("%T: raised %v, want the NameError itself", err, mrb.takeError())
		}
	}
	mrb.exc = nil
}

// TestOrbSourceOfCompiledFile: reading a compiled .rb file of a bundle gives
// its source when the bundle keeps it (.orb-source/), and its size is the
// source's; the source tree is not listed. A file without one reads as its
// payload.
func TestOrbSourceOfCompiledFile(t *testing.T) {
	img := buildTestOrb([]OrbEntry{
		{Path: "lib/a.rb", Kind: orbKindMrb},
		{Path: OrbSourcePrefix + "lib/a.rb", Kind: 3},
		{Path: "lib/b.rb", Kind: orbKindMrb},
	}, [][]byte{[]byte("RITE-a"), []byte("puts :a\n"), []byte("RITE-b")})
	mrb := Open()
	defer mrb.Close()
	if _, err := mrb.MountOrbBytes("src", img); err != nil {
		t.Fatal(err)
	}
	if d, ok := mrb.OrbReadAsset("/@orb/0/lib/a.rb"); !ok || string(d) != "puts :a\n" {
		t.Fatalf("a.rb reads %q, %v", d, ok)
	}
	if d, ok := mrb.OrbReadAsset("/@orb/0/lib/b.rb"); !ok || string(d) != "RITE-b" {
		t.Fatalf("b.rb reads %q, %v", d, ok)
	}
	if fi, err := mrb.OrbStat("/@orb/0/lib/a.rb"); err != nil || fi.Size() != int64(len("puts :a\n")) {
		t.Fatalf("a.rb stat %v, %v", fi, err)
	}
	ents, _ := mrb.OrbReadDir("/@orb/0")
	for _, e := range ents {
		if e.Name() == strings.TrimSuffix(OrbSourcePrefix, "/") {
			t.Fatal("the source tree is listed")
		}
	}
}

// TestFallbackGemPrefersBundle: a Go gem marked as a fallback (a stand-in
// for a Ruby library) gives way to a mounted bundle's library of that name;
// without one, require runs the Go gem.
func TestFallbackGemPrefersBundle(t *testing.T) {
	goRuns := 0
	LazyGem("zz_fb_lib", func(*MrbState) interface{} { goRuns++; return nil })
	MarkFallbackGem("zz_fb_lib")
	img := buildTestOrb([]OrbEntry{
		{Path: "gems/zz-1.0/lib", Kind: orbKindDir, Flags: orbFlagLoadPath},
		{Path: "gems/zz-1.0/lib/zz_fb_lib.rb", Kind: orbKindRuby},
	}, [][]byte{nil, []byte("1")})
	mrb := Open()
	defer mrb.Close()
	orb, err := mrb.MountOrbBytes("fb", img)
	if err != nil {
		t.Fatal(err)
	}
	bundleRuns := 0
	orb.RegisterAotFunc("gems/zz-1.0/lib/zz_fb_lib.rb", func(*MrbState) (Value, error) { bundleRuns++; return nilValue, nil })
	if _, err := mrb.Funcall(mrb.TopSelf(), "require", mrb.StrNew("zz_fb_lib")); err != nil {
		t.Fatal(err)
	}
	if bundleRuns != 1 || goRuns != 0 {
		t.Fatalf("with a bundle: bundle %d, Go %d runs", bundleRuns, goRuns)
	}
	plain := Open()
	defer plain.Close()
	if _, err := plain.Funcall(plain.TopSelf(), "require", plain.StrNew("zz_fb_lib")); err != nil {
		t.Fatal(err)
	}
	if goRuns != 1 {
		t.Fatalf("without a bundle: Go %d runs", goRuns)
	}
}

func TestOrbExternalPath(t *testing.T) {
	img := buildTestOrb([]OrbEntry{
		{Path: "app/models/user.rb", Kind: orbKindRuby},
		{Path: "public/embedded.txt", Kind: orbKindRuby},
	}, [][]byte{[]byte("class User; end\n"), []byte("embedded\n")})

	mrb := Open()
	defer mrb.Close()
	if _, err := mrb.MountOrbBytes("ext", img); err != nil {
		t.Fatal(err)
	}
	appRoot := t.TempDir()
	mrb.SetOrbAppRoot(appRoot)

	for _, rel := range []string{"tmp/local_secret.txt", "log/production.log", "public/index.html", "storage/db.sqlite3"} {
		vp := "/@orb/0/" + rel
		got, ok := mrb.OrbExternalPath(vp)
		want := filepath.Join(appRoot, filepath.FromSlash(rel))
		if !ok || got != want {
			t.Fatalf("OrbExternalPath(%q) = (%q, %v); want (%q, true)", vp, got, ok, want)
		}
	}

	if got, ok := mrb.OrbExternalPath("/@orb/0/app/models/user.rb"); ok {
		t.Fatalf("OrbExternalPath(app/models/user.rb) = (%q, true); want false", got)
	}
	if got, ok := mrb.OrbExternalPath("/@orb/0/public/embedded.txt"); ok {
		t.Fatalf("OrbExternalPath(public/embedded.txt) = (%q, true); want false when present in orb", got)
	}
}
