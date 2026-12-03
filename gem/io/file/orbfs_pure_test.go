//go:build oruby_pure

package file_test

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/gem/io"
	_ "github.com/oruby/oruby/gem/io/file"
	"github.com/oruby/oruby/pure"
)

// testOrb assembles a minimal .orb image of Ruby source entries (kind 2).
func testOrb(files map[string]string, order []string) []byte {
	var data, strs, index []byte
	type ent struct{ pathOff, dataOff, size uint64 }
	ents := make([]ent, len(order))
	for i, p := range order {
		ents[i] = ent{uint64(len(strs)), uint64(32 + len(data)), uint64(len(files[p]))}
		data = append(data, files[p]...)
		strs = append(strs, p...)
	}
	indexOff := uint64(32 + len(data))
	for i, p := range order {
		eb := make([]byte, 32)
		binary.LittleEndian.PutUint32(eb[0:4], uint32(ents[i].pathOff))
		binary.LittleEndian.PutUint16(eb[4:6], uint16(len(p)))
		eb[6] = 2
		binary.LittleEndian.PutUint64(eb[16:24], ents[i].dataOff)
		binary.LittleEndian.PutUint64(eb[24:32], ents[i].size)
		index = append(index, eb...)
	}
	hdr := make([]byte, 32)
	copy(hdr, "ORB\x00")
	binary.LittleEndian.PutUint32(hdr[8:12], uint32(len(order)))
	binary.LittleEndian.PutUint64(hdr[16:24], indexOff)
	binary.LittleEndian.PutUint64(hdr[24:32], indexOff+uint64(len(index)))
	out := append(hdr, data...)
	out = append(out, index...)
	return append(out, strs...)
}

// TestBundleAsFilesystem: code from a mounted bundle finds its gem's root
// as Rails::Engine.find_root_with_flag does (caller_locations,
// File.directory?, File.exist?, File.realpath), and __dir__, Dir.children,
// File.read, File.readlines and IO.foreach work on the bundle's virtual paths.
func TestBundleAsFilesystem(t *testing.T) {
	orubyc, _ := filepath.Abs(filepath.Join("..", "..", "..", "bin", "orubyc"))
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	files := map[string]string{
		"gems/g/lib/g.rb":         "1",
		"gems/g/lib/g/version.rb": "VERSION = 1",
		"gems/g/lib/g/railtie.rb": "1",
	}
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.MountOrbBytes("fs", testOrb(files, []string{"gems/g/lib/g.rb", "gems/g/lib/g/version.rb", "gems/g/lib/g/railtie.rb"})); err != nil {
		t.Fatal(err)
	}
	sub := pure.NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	mrb.SetEvalCompiler(sub)
	// evaluated under the name the bundle's railtie.rb was compiled with
	v, err := mrb.EvalString(`
loc = caller_locations(0, 1)[0]
from = File.dirname(loc.absolute_path || loc.path)
root_path = from
while root_path && File.directory?(root_path) && !File.exist?("#{root_path}/lib")
  parent = File.dirname(root_path)
  root_path = parent != root_path && parent
end
root = File.exist?("#{root_path}/lib") ? root_path : nil
[loc.path, from, root, File.realpath(root), __dir__, Dir.children(File.join(root, "lib")).sort,
 File.read(File.join(root, "lib/g/version.rb")), File.file?("#{root}/lib/g.rb"), File.directory?("#{root}/nope"),
 File.readlines(File.join(root, "lib/g/version.rb")), IO.foreach(File.join(root, "lib/g/version.rb")).to_a,
 (File.readlines(File.join(root, "lib/nope.rb")) rescue $!.class)].inspect
`, "gems/g/lib/g/railtie.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := `["gems/g/lib/g/railtie.rb", "/@orb/0/gems/g/lib/g", "/@orb/0/gems/g", "/@orb/0/gems/g", "/@orb/0/gems/g/lib/g", ["g", "g.rb"], "VERSION = 1", true, false, ["VERSION = 1"], ["VERSION = 1"], Errno::ENOENT]`
	if got := mrb.String(v); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
