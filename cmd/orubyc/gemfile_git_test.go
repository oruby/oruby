package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A git-sourced gem resolves to Bundler's checkout (bundler/gems/<repo>-<rev12>),
// a monorepo's gem to its subdirectory, not to an installed release.
func TestGitSourcedGemsResolveToCheckout(t *testing.T) {
	dir := t.TempDir()
	lock := filepath.Join(dir, "Gemfile.lock")
	if err := os.WriteFile(lock, []byte(`GIT
  remote: https://github.com/rails/rails.git
  revision: 439aad5ac9b0af1c24ef0aa0ff05b0d07c9da9a7
  branch: main
  specs:
    railties (8.2.0.alpha)
      actionpack (= 8.2.0.alpha)

GIT
  remote: https://github.com/rails/propshaft
  revision: dc979db89cd07c72ee4d11d415ae1cb4fd072623
  specs:
    propshaft (1.3.1)

GEM
  remote: https://rubygems.org/
  specs:
    rack (3.2.4)

`), 0o644); err != nil {
		t.Fatal(err)
	}
	specs, err := parseGemfileLock(lock)
	if err != nil {
		t.Fatal(err)
	}
	if g := specs["railties"]; g == nil || g.GitDir != "rails-439aad5ac9b0" || g.Version != "8.2.0.alpha" || len(g.Deps) != 1 {
		t.Fatalf("railties: %+v", g)
	}
	if g := specs["propshaft"]; g == nil || g.GitDir != "propshaft-dc979db89cd0" {
		t.Fatalf("propshaft: %+v", g)
	}
	if g := specs["rack"]; g == nil || g.GitDir != "" {
		t.Fatalf("rack: %+v", g)
	}

	root := filepath.Join(dir, "gemroot")
	for _, p := range []string{
		"gems/railties-8.1.4.1/lib",
		"bundler/gems/rails-439aad5ac9b0/railties/lib",
		"bundler/gems/propshaft-dc979db89cd0/lib",
	} {
		if err := os.MkdirAll(filepath.Join(root, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"bundler/gems/rails-439aad5ac9b0/railties/railties.gemspec", "bundler/gems/propshaft-dc979db89cd0/propshaft.gemspec"} {
		if err := os.WriteFile(filepath.Join(root, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	roots := []string{root}
	if g, ok := findGitGemDir("railties", "8.2.0.alpha", "rails-439aad5ac9b0", roots); !ok || g.Dir != filepath.Join(root, "bundler/gems/rails-439aad5ac9b0/railties") {
		t.Fatalf("railties dir: %+v", g)
	}
	if g, ok := findGitGemDir("propshaft", "1.3.1", "propshaft-dc979db89cd0", roots); !ok || g.Dir != filepath.Join(root, "bundler/gems/propshaft-dc979db89cd0") {
		t.Fatalf("propshaft dir: %+v", g)
	}
	if _, ok := findGitGemDir("railties", "8.2.0.alpha", "rails-000000000000", roots); ok {
		t.Fatal("found a checkout that is not there")
	}
}

// anyFileRequires finds a library's require in a gem directory, not in its
// tests, and not a mention in a comment or a longer feature name.
func TestAnyFileRequires(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, src string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a/lib/a.rb", "# require \"resolv\" is not needed\nrequire \"resolv/foo\"\n")
	write("a/test/a_test.rb", "require \"resolv\"\n")
	write("b/lib/b.rb", "require 'ipaddr'\n  require(\"resolv\")\n")
	if anyFileRequires([]string{filepath.Join(dir, "a")}, "resolv") {
		t.Fatal("found resolv in a comment, a longer feature or a test")
	}
	if !anyFileRequires([]string{filepath.Join(dir, "a"), filepath.Join(dir, "b")}, "resolv") {
		t.Fatal("missed require(\"resolv\")")
	}
}
