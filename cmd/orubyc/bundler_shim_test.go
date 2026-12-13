package main

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/oruby/oruby"
)

// TestBundlerShimGemPlatform: the Gem stand-in of a self-contained bundle
// (no RubyGems) answers the platform predicates as RubyGems does here.
func TestBundlerShimGemPlatform(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	if _, err := mrb.Eval(string(generateBundlerSetupSource(nil))); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.Eval(`[Gem.win_platform?, Gem.java_platform?, Gem::Version.new("1.10") > Gem::Version.new("1.9")].inspect`)
	if err != nil || mrb.String(v) != "[false, false, true]" {
		t.Fatalf("got %v, %v", mrb.String(v), err)
	}
}

// TestBundlerShimGemRequirement: the stand-in's Gem::Requirement answers as
// RubyGems on MRI 4.1 (oauth2 checks an optional gem's version with one).
func TestBundlerShimGemRequirement(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	if _, err := mrb.Eval(string(generateBundlerSetupSource(nil))); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.Eval(`r = Gem::Requirement.new("~> 0.2", ">= 0.2.2")
v = ->(s) { Gem::Version.new(s) }
[[r.satisfied_by?(v.("0.2.1")), r.satisfied_by?(v.("0.2.2")), r.satisfied_by?(v.("0.9")), r.satisfied_by?(v.("1.0")), r.to_s],
 [Gem::Requirement.new("~> 1.2.3").satisfied_by?(v.("1.2.9")), Gem::Requirement.new("~> 1.2.3").satisfied_by?(v.("1.3")), Gem::Requirement.new("< 4.8.0") === v.("4.7.9"), Gem::Requirement.create(">= 1").satisfied_by?(v.("1")), Gem::Requirement.new("!= 2").satisfied_by?(v.("2")), Gem::Requirement.new("2").satisfied_by?(v.("2.0")), Gem::Requirement.new.to_s, Gem::Requirement.create(nil).satisfied_by?(v.("0.1"))]].inspect`)
	want := `[[false, true, true, false, "~> 0.2, >= 0.2.2"], [true, false, true, true, false, true, ">= 0", true]]`
	if err != nil || mrb.String(v) != want {
		t.Fatalf("got  %v, %v\nwant %s", mrb.String(v), err, want)
	}
}

// TestBundlerShimGemSpecification: the stand-in's Gem::Specification lists
// the bundle's gems from its load path; find_by_name honors requirements and
// raises Gem::MissingSpecError for a gem not bundled.
func TestBundlerShimGemSpecification(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	if _, err := mrb.Eval(string(generateBundlerSetupSource(nil))); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.Eval(`$LOAD_PATH.unshift("/@orb/0/gems/oauth2-2.1.0/lib", "/@orb/0/gems/rack-3.2.8/lib", "/@orb/0/lib")
s = Gem::Specification.find_by_name("oauth2", "~> 2.0")
missing = ->(*a) { begin; Gem::Specification.find_by_name(*a); :found; rescue Gem::MissingSpecError => e; e.class; end }
[s.name, s.version.to_s, s.full_gem_path, Gem::Specification.all.map(&:name).sort,
 missing.("oauth2", "~> 3.0"), missing.("auth-sanitizer"),
 Gem.loaded_specs["rack"].version.to_s, gem("rack", "~> 3.2"),
 (begin; gem("rack", "< 3"); rescue Gem::MissingSpecError => e; e.class; end)].inspect`)
	want := `["oauth2", "2.1.0", "/@orb/0/gems/oauth2-2.1.0", ["oauth2", "rack"], Gem::MissingSpecError, Gem::MissingSpecError, "3.2.8", false, Gem::MissingSpecError]`
	if err != nil || mrb.String(v) != want {
		t.Fatalf("got  %v, %v\nwant %s", mrb.String(v), err, want)
	}
}

// TestBundlerShimGemFindFiles: Gem.find_files searches the load path, as
// Minitest finds its plugins in a bundle.
func TestBundlerShimGemFindFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "minitest"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"minitest/a_plugin.rb", "minitest/b_plugin.rb", "minitest/other.rb"} {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	if _, err := mrb.Eval(string(generateBundlerSetupSource(nil))); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.Eval(`$LOAD_PATH.unshift(` + strconv.Quote(dir) + `)
Gem.find_files("minitest/*_plugin").map { |f| File.basename(f) }.sort.inspect`)
	if err != nil || mrb.String(v) != `["a_plugin.rb", "b_plugin.rb"]` {
		t.Fatalf("got %v, %v", mrb.String(v), err)
	}
}

// Gem::Version.create and #prerelease? as RubyGems' on MRI 4.1 (friendly_id
// calls create)
func TestBundlerShimGemVersionCreate(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	if _, err := mrb.Eval(string(generateBundlerSetupSource(nil))); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.Eval(`v = Gem::Version.new("8.1.4.1"); [Gem::Version.create(v).equal?(v), Gem::Version.create(nil).to_s, Gem::Version.create("8.1") < v, Gem::Version.create("8.1").class, Gem::Version.new("1.0.pre").prerelease?, v.prerelease?].inspect`)
	if err != nil || mrb.String(v) != `[true, "0", true, Gem::Version, true, false]` {
		t.Fatalf("got %v, %v", mrb.String(v), err)
	}
}
