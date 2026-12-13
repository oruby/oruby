//go:build oruby_pure

package stdlib_test

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/oruby/oruby/pure"
)

// orbOf assembles a minimal .orb image of entries (kind 2), as
// gem/io/file's orbfs test does
func orbOf(files map[string]string, order []string) []byte {
	var data, strs, index []byte
	offs := make([][3]uint64, len(order))
	for i, p := range order {
		offs[i] = [3]uint64{uint64(len(strs)), uint64(32 + len(data)), uint64(len(files[p]))}
		data = append(data, files[p]...)
		strs = append(strs, p...)
	}
	indexOff := uint64(32 + len(data))
	for i, p := range order {
		eb := make([]byte, 32)
		binary.LittleEndian.PutUint32(eb[0:4], uint32(offs[i][0]))
		binary.LittleEndian.PutUint16(eb[4:6], uint16(len(p)))
		eb[6] = 2
		binary.LittleEndian.PutUint64(eb[16:24], offs[i][1])
		binary.LittleEndian.PutUint64(eb[24:32], offs[i][2])
		index = append(index, eb...)
	}
	hdr := make([]byte, 32)
	copy(hdr, "ORB\x00")
	binary.LittleEndian.PutUint32(hdr[8:12], uint32(len(order)))
	binary.LittleEndian.PutUint64(hdr[16:24], indexOff)
	binary.LittleEndian.PutUint64(hdr[24:32], indexOff+uint64(len(index)))
	out := append(append(hdr, data...), index...)
	return append(out, strs...)
}

// FileUtils.cp of a file embedded in the bundle (a Rails app's test fixture
// under its virtual Rails.root) writes its bytes; a missing one is ENOENT
func TestFileUtilsCopyFromBundlePure(t *testing.T) {
	compiler, _ := filepath.Abs("../../bin/orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.MountOrbBytes("app", orbOf(map[string]string{"test/fixtures/files/a.csv": "x,y\n1,2\n"}, []string{"test/fixtures/files/a.csv"})); err != nil {
		t.Fatal(err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb.SetEvalCompiler(c)
	dest := filepath.Join(t.TempDir(), "a.csv")
	src := `require "fileutils"
dest = ` + quote(dest) + `
FileUtils.cp("/@orb/0/test/fixtures/files/a.csv", dest)
FileUtils.copy_file("/@orb/0/test/fixtures/files/a.csv", dest + ".2")
[File.read(dest), File.read(dest + ".2"),
 (FileUtils.cp("/@orb/0/test/fixtures/files/nope.csv", dest) rescue $!.class)].inspect
`
	v, err := mrb.EvalString(src, "fu_orb_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if want := `["x,y\n1,2\n", "x,y\n1,2\n", Errno::ENOENT]`; err != nil || v.String() != want {
		t.Fatalf("got %v, %v, want %s", v.String(), err, want)
	}
}

func quote(s string) string {
	b := []byte{'"'}
	for _, c := range []byte(s) {
		if c == '"' || c == '\\' {
			b = append(b, '\\')
		}
		b = append(b, c)
	}
	return string(append(b, '"'))
}
