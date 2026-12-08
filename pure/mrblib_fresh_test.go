package pure

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

// The embedded mrblib.mrb and mrbgems.mrb are compiled from the mruby
// submodule by the go:generate lines in mrblib.go. Nothing regenerates them
// when the submodule moves, so a stale copy keeps an upstream fix out
// (Symbol#casecmp raised FrozenError until mrbgems.mrb was regenerated).
func TestEmbeddedMrblibFresh(t *testing.T) {
	src, err := os.ReadFile("mrblib.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?m)^//go:generate \S*mrbc -o (\S+\.mrb) (.+)$`)
	ms := re.FindAllSubmatch(src, -1)
	if len(ms) == 0 {
		t.Fatal("no go:generate mrbc lines in mrblib.go")
	}
	for _, m := range ms {
		name := string(m[1])
		out := filepath.Join(t.TempDir(), name)
		args := []string{"-o", out}
		for _, f := range bytes.Fields(m[2]) {
			args = append(args, string(f))
		}
		cmd := exec.Command(mrbcPath(t), args...)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("mrbc %s: %v\n%s", name, err, b)
		}
		want, _ := os.ReadFile(out)
		have, _ := os.ReadFile(name)
		if !bytes.Equal(want, have) {
			t.Errorf("pure/%s is stale against the mruby submodule: run `go generate ./pure`", name)
		}
	}
}
