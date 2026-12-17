package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestGemfilePlatforms: Bundler.require in a bundle skips gems for other
// platforms (an MRI-only debug gem), as Bundler does on a non-MRI Ruby.
func TestGemfilePlatforms(t *testing.T) {
	dir := t.TempDir()
	gemfile := filepath.Join(dir, "Gemfile")
	src := `source "https://rubygems.org"
gem "rails"
group :development, :test do
  gem "debug", platforms: %i[ mri windows ], require: "debug/prelude"
  gem "factory_bot_rails"
end
gem "tzinfo-data", platforms: %i[ windows jruby ]
gem "anyruby", platforms: [:ruby, :jruby]
platforms :jruby do
  gem "jdbc"
end
gem "after"
`
	if err := os.WriteFile(gemfile, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := parseGemfile(gemfile)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, e := range entries {
		got[e.Name] = e.Platforms
	}
	want := map[string][]string{
		"rails": nil, "debug": {"mri", "windows"}, "factory_bot_rails": nil,
		"tzinfo-data": {"windows", "jruby"}, "anyruby": {"ruby", "jruby"}, "jdbc": {"jruby"}, "after": nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("platforms:\n got %v\nwant %v", got, want)
	}
	shim := string(generateBundlerSetupSource(entries))
	for _, name := range []string{"rails", "factory_bot_rails", "anyruby", "after"} {
		if !strings.Contains(shim, `name: "`+name+`"`) {
			t.Errorf("shim lacks %s", name)
		}
	}
	for _, name := range []string{"debug", "tzinfo-data", "jdbc"} {
		if strings.Contains(shim, `name: "`+name+`"`) {
			t.Errorf("shim requires %s, a gem for other platforms", name)
		}
	}
}
