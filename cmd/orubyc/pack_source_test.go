package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/oruby/oruby"
)

// TestPackKeepsRubySource: a .rb file is packed compiled, and its source
// under oruby.OrbSourcePrefix, so reading the file in the bundle gives it.
func TestPackKeepsRubySource(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	src := "module X\n  V = 1\nend\n"
	path := filepath.Join(t.TempDir(), "x.rb")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	b := oruby.NewOrbBuilder(0)
	if err := packSingleFileIntoOrb(mrb, b, path, "lib/x.rb", &mrbcArgs{prog: "t"}); err != nil {
		t.Fatal(err)
	}
	img, err := b.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	orb, err := oruby.ParseOrb("t.orb", img)
	if err != nil {
		t.Fatal(err)
	}
	code, ok := orb.Lookup("lib/x.rb")
	if !ok || code.Kind != oruby.OrbKindMrb {
		t.Fatalf("lib/x.rb: %v %v", code, ok)
	}
	s, ok := orb.Lookup(oruby.OrbSourcePrefix + "lib/x.rb")
	if !ok || string(orb.EntryData(s)) != src {
		t.Fatalf("source entry: %v %v", s, ok)
	}
}

// TestPureBuildPacksStandInGems: a pure build packs the bundle's logger
// (pure has only a stand-in), a standalone build relies on oruby's embedded
// one; a gem pure provides fully stays embedded either way.
func TestPureBuildPacksStandInGems(t *testing.T) {
	if !embeddedCovers("logger", "1.7.0") {
		t.Skip("logger is not an embedded gem in this build")
	}
	if (&extPolicy{}).pureStandIn("logger") || !(&extPolicy{Pure: true}).pureStandIn("logger") {
		t.Fatal("logger: packed for pure builds only")
	}
	if (&extPolicy{Pure: true}).pureStandIn("json") {
		t.Fatal("json is embedded for pure builds too")
	}
	var none *extPolicy
	if none.pureStandIn("logger") {
		t.Fatal("no policy: standalone")
	}
}
