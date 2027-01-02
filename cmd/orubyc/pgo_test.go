package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	yamllib "go.yaml.in/yaml/v3"
)

// A program built with pgo: record writes a profile that go build takes as
// main/default.pgo.
func TestPGORecordAndUse(t *testing.T) {
	var cfg OrubyConfig
	if err := yamllib.Unmarshal([]byte("target: ibis\ncompiler:\n  pgo: cpu.pprof\n"), &cfg); err != nil || cfg.Compiler.PGO != "cpu.pprof" {
		t.Fatalf("pgo = %q, %v", cfg.Compiler.PGO, err)
	}
	dir := t.TempDir()
	if err := writePGOFile(dir, ""); err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatalf("files without pgo: %v", files)
	}
	if err := writePGOFile(dir, pgoRecord); err != nil {
		t.Fatal(err)
	}
	main := "package main\n\nimport (\n\t\"fmt\"\n\t\"time\"\n)\n\nfunc main() {\n\tn := 0\n\tfor t := time.Now(); time.Since(t) < 1300*time.Millisecond; {\n\t\tn++\n\t}\n\tfmt.Print(n > 0)\n}\n"
	for name, src := range map[string]string{"main.go": main, "go.mod": "module pgo\n\ngo 1.21\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(env []string, args ...string) string {
		t.Helper()
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		cmd.Env = append(append(os.Environ(), "GOWORK=off"), env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	profile := filepath.Join(t.TempDir(), "cpu.pprof")
	run([]string{"ORUBY_CPU_PROFILE=" + profile, "ORUBY_CPU_PROFILE_SECONDS=1"}, "run", ".")
	if err := writePGOFile(dir, profile); err != nil {
		t.Fatal(err)
	}
	run(nil, "build", "-o", "prog", ".")
	if info := run(nil, "version", "-m", "prog"); !bytes.Contains([]byte(info), []byte("default.pgo")) {
		t.Errorf("not built with the profile:\n%s", info)
	}
}
