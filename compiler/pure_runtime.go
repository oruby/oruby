package compiler

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/oruby/oruby"
)

// Code for the pure Go runtime (Options.Runtime = RuntimePure) is compiled
// from what mruby's own mrbc makes of the source, the bytecode the pure
// interpreter runs: not from oruby's source rewrites (prism.go), whose
// helpers (Kernel.__oruby_*) exist only in the cgo build.

// FindMrbc finds mrbc: explicit when set, $ORUBY_MRBC, the mruby build of an
// oruby source tree above the working directory or the executable, or PATH.
func FindMrbc(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	if p := os.Getenv("ORUBY_MRBC"); p != "" {
		return p, nil
	}
	var starts []string
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	if exe, err := os.Executable(); err == nil {
		starts = append(starts, filepath.Dir(exe))
	}
	if _, file, _, ok := runtime.Caller(0); ok && filepath.IsAbs(file) {
		starts = append(starts, filepath.Dir(file)) // the source tree this compiler was built from
	}
	for _, s := range starts {
		for dir := s; ; dir = filepath.Dir(dir) {
			p := filepath.Join(dir, "mruby", "build", "host", "bin", "mrbc")
			if _, err := os.Stat(p); err == nil {
				return p, nil
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	if p, err := exec.LookPath("mrbc"); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("runtime pure: mrbc not found (set Options.Mrbc or ORUBY_MRBC, or build mruby with make)")
}

// MrbcCompile compiles Ruby source file path with mrbc (FindMrbc when mrbc
// is empty), debug info included.
func MrbcCompile(mrbc, path string) ([]byte, error) {
	mrbc, err := FindMrbc(mrbc)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "oruby-mrbc-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "out.mrb")
	if b, err := exec.Command(mrbc, "-g", "-o", out, path).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("mrbc %s: %v\n%s", path, err, b)
	}
	return os.ReadFile(out)
}

// compilePureSource compiles Ruby source (in file path) for the pure runtime.
func (c *Compiler) compilePureSource(mrb *oruby.MrbState, path, src string) (string, error) {
	bc, err := MrbcCompile(c.opts.Mrbc, path)
	if err != nil {
		return "", err
	}
	irep, err := mrb.ReadIrep(bc)
	if err != nil {
		return "", fmt.Errorf("reading mrbc bytecode: %w", err)
	}
	return c.compileIrepWithRBS(mrb, irep, ExtractInlineRBS(src, path))
}

func (c *Compiler) pureRuntime() bool { return c.opts.Runtime == RuntimePure }

// errPureBundle is what bundling (require resolution) answers for the pure runtime.
var errPureBundle = fmt.Errorf("runtime pure: one file only (it has no require yet); compile without bundling")
