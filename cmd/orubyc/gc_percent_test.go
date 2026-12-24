package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	yamllib "go.yaml.in/yaml/v3"
)

func TestGCPercentConfig(t *testing.T) {
	var cfg OrubyConfig
	if err := yamllib.Unmarshal([]byte("target: native\ncompiler:\n  gc_percent: 200\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Compiler.GCPercent != 200 {
		t.Fatalf("gc_percent = %d, want 200", cfg.Compiler.GCPercent)
	}
}

// The generated file sets the default GOGC, and the environment's wins.
func TestWriteGCPercentFile(t *testing.T) {
	dir := t.TempDir()
	if err := writeGCPercentFile(dir, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "zz_oruby_gc.go")); !os.IsNotExist(err) {
		t.Fatalf("a file was written without gc_percent (%v)", err)
	}
	if err := writeGCPercentFile(dir, 200); err != nil {
		t.Fatal(err)
	}
	main := "package main\n\nimport (\n\t\"fmt\"\n\t\"runtime/debug\"\n)\n\nfunc main() { fmt.Print(debug.SetGCPercent(100)) }\n"
	for name, src := range map[string]string{"main.go": main, "go.mod": "module gcpercent\n\ngo 1.21\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(dir, "prog.exe")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = dir
	build.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	for gogc, want := range map[string]string{"": "200", "50": "50"} {
		run := exec.Command(bin)
		for _, e := range os.Environ() {
			if !strings.HasPrefix(e, "GOGC=") {
				run.Env = append(run.Env, e)
			}
		}
		if gogc != "" {
			run.Env = append(run.Env, "GOGC="+gogc)
		}
		out, err := run.Output()
		if err != nil || string(out) != want {
			t.Errorf("GOGC=%q: got %q (%v), want %s", gogc, out, err, want)
		}
	}
}
