package compiler_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/compiler"
)

// The generated Go must not change between runs of the same source: Go would
// build unchanged code again. Blocks nested in blocks and lambdas take their
// method's name from the outer ones.
func TestGeneratedCodeIsDeterministic(t *testing.T) {
	var src strings.Builder
	for i := range 30 {
		n := string(rune('a'+i%26)) + strings.Repeat("x", i/26)
		src.WriteString("def m_" + n + "(a) = a.map { |x| ->(y) { [y].each { |z| -> { [z].map { |w| raise w.to_s if w == x } }.call } } }\n")
	}
	script := filepath.Join(t.TempDir(), "app.rb")
	if err := os.WriteFile(script, []byte(src.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, runtime := range []string{compiler.RuntimeCgo, compiler.RuntimePure} {
		var first string
		for run := range 6 {
			dir := t.TempDir()
			mrb := oruby.MrbOpen()
			c := compiler.New(compiler.Options{PackageName: "main", Standalone: true, ModulePath: "x", Runtime: runtime})
			_, err := c.CompilePackageDir(mrb, script, nil, nil, dir)
			mrb.Close()
			if err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
			for _, f := range files {
				b, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				out.Write(b)
			}
			if run == 0 {
				first = out.String()
			} else if out.String() != first {
				t.Fatalf("runtime %s: run %d generated different code", runtime, run+1)
			}
		}
		if len(first) == 0 {
			t.Fatal("no code generated")
		}
	}
}
