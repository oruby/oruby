package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A pure bundle carries Prism's Ripper only for a project whose own code
// uses it; gems and generated directories do not count.
func TestProjectUsesRipper(t *testing.T) {
	write := func(root, rel, src string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plain := t.TempDir()
	write(plain, "app/a.rb", "class A; def ripper_like; end; end\n")
	write(plain, "vendor/bundle/x.rb", "Ripper.sexp(src)\n")
	write(plain, "node_modules/y.rb", "require 'ripper'\n")
	if projectUsesRipper(plain) {
		t.Fatal("plain project: want false")
	}
	for _, src := range []string{"tree = Ripper.sexp(@code)\n", "require \"ripper\"\n", "Ruby::Prism.parse(s)\n"} {
		uses := t.TempDir()
		write(uses, "app/services/lint.rb", src)
		if !projectUsesRipper(uses) {
			t.Fatalf("%q: want true", src)
		}
	}
}
