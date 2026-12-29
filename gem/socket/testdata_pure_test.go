//go:build oruby_pure

package socket_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// socketsProgram builds oruby-pure from this source
func socketsProgram(t *testing.T, bin string) string {
	if _, err := os.Stat(filepath.Join(bin, "oruby-evalc")); err != nil {
		t.Skip(err)
	}
	prog := filepath.Join(t.TempDir(), "oruby-pure")
	build := exec.Command("go", "build", "-tags", "oruby_pure", "-o", prog, "../../cmd/oruby-pure")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return prog
}
