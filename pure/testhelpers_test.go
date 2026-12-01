// The tests compile Ruby with the submodule's mrbc (built by `make`): the
// point of this package is to run what mruby's own compiler emits.

package pure

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const mrubyDir = "../mruby"

func mrbcPath(t *testing.T) string {
	t.Helper()
	p, _ := filepath.Abs(filepath.Join(mrubyDir, "build/host/bin/mrbc"))
	if _, err := os.Stat(p); err != nil {
		t.Skip("mrbc not built (run make)")
	}
	return p
}

// compile returns the .mrb image of src; debug adds the DBG section.
func compile(t *testing.T, src string, debug bool) []byte {
	t.Helper()
	dir := t.TempDir()
	rb := filepath.Join(dir, "t.rb")
	out := filepath.Join(dir, "t.mrb")
	if err := os.WriteFile(rb, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	args := []string{"-o", out}
	if debug {
		args = append(args, "-g")
	}
	args = append(args, rb)
	cmd := exec.Command(mrbcPath(t), args...)
	cmd.Dir = dir
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mrbc: %v\n%s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// run compiles src and runs it, returning what it printed.
func run(t *testing.T, src string) (string, error) {
	t.Helper()
	bin := compile(t, src, true)
	mrb := Open()
	defer mrb.Close()
	var out bytes.Buffer
	mrb.Stdout = &out
	_, err := mrb.LoadIrepBytes(bin)
	return out.String(), err
}
