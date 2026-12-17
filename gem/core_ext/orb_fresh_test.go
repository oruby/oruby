package core_ext

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/oruby/oruby"
)

// The runtime trusts core_ext.orb for a source of the size it was compiled
// from (getCoreExtEntries); the hashes say whether it is the same source.
func TestCoreExtOrbFresh(t *testing.T) {
	orb, err := oruby.ParseOrb("<internal:core_ext.orb>", coreExtOrbBytes)
	if err != nil {
		t.Fatal(err)
	}
	manifest := coreExtManifest(orb)
	entries, err := fs.ReadDir(rubyFiles, "ruby")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".rb") {
			continue
		}
		data, err := rubyFiles.ReadFile("ruby/" + entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		if len(data) == 0 {
			continue
		}
		src, ok := manifest[entry.Name()]
		if !ok || src.sum != fmt.Sprintf("%x", sha256.Sum256(data)) {
			t.Errorf("core_ext.orb is stale for %s: run make (go run ./tools/genbytecode -core-ext)", entry.Name())
		}
	}
}
