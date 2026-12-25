//go:build !oruby_pure

package oruby

import (
	"strings"
	"testing"
)

// TestOrbSourceOfCompiledFile: reading a compiled .rb file of a bundle gives
// its source when the bundle keeps it (OrbSourcePrefix), with the source's
// size; the source tree is not listed; a file without one reads as before.
func TestOrbSourceOfCompiledFile(t *testing.T) {
	b := NewOrbBuilder(0)
	for _, e := range []struct {
		path string
		kind OrbEntryKind
		data string
	}{{"lib/a.rb", OrbKindMrb, "RITE-a"}, {OrbSourcePrefix + "lib/a.rb", OrbKindAsset, "puts :a\n"}, {"lib/b.rb", OrbKindMrb, "RITE-b"}} {
		if err := b.AddEntry(e.path, e.kind, 0, 0o644, []byte(e.data)); err != nil {
			t.Fatal(err)
		}
	}
	img, err := b.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	mrb := MrbOpen()
	defer mrb.Close()
	orb, err := mrb.MountOrbBytes("", img)
	if err != nil {
		t.Fatal(err)
	}
	root := orb.MountRoot
	if d, ok := mrb.OrbReadAsset(root + "/lib/a.rb"); !ok || string(d) != "puts :a\n" {
		t.Fatalf("a.rb reads %q, %v", d, ok)
	}
	if d, ok := mrb.OrbReadAsset(root + "/lib/b.rb"); !ok || string(d) != "RITE-b" {
		t.Fatalf("b.rb reads %q, %v", d, ok)
	}
	if fi, err := mrb.OrbStat(root + "/lib/a.rb"); err != nil || fi.Size() != int64(len("puts :a\n")) {
		t.Fatalf("a.rb stat %v, %v", fi, err)
	}
	ents, _ := mrb.OrbReadDir(root)
	for _, e := range ents {
		if e.Name() == strings.TrimSuffix(OrbSourcePrefix, "/") {
			t.Fatal("the source tree is listed")
		}
	}
}
