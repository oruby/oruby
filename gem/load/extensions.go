package load

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/oruby/oruby"
	yaml "go.yaml.in/yaml/v3"
)

// Which implementation of a gem require loads when oruby has its own Go
// version of it and the bundle has the gem too.
//
// Where oruby loads C extensions (the cgo runtime, through gem/capi), a gem
// of the bundle whose C extension was built here is what loads: C
// extensions are faster than the Go versions. The Go version serves a gem
// the bundle does not have, every gem in the pure runtime, and the gems an
// app asks for in its oruby.yml, the file `oruby build` reads:
//
//	extensions:
//	  mode: c        # c (default) or auto: the bundle's C extensions; go: Go versions
//	  go: [openssl]  # these gems use oruby's Go version
//	  c: [psych]     # with mode go, these gems use their C extension
//
// Without a built C extension the older rule stays: a version of the gem
// newer than an embedded gem's (oruby.GemSpec) is what loads.

// bundleGemLibs are the Go gems that stand in for a library of another gem:
// when that gem of the bundle wins, require loads the library MRI has
var bundleGemLibs = map[string]struct{ gem, src string }{
	// MRI's lib/yaml.rb
	"yaml": {"psych", "require 'psych'\nYAML = Psych unless defined?(YAML)\n"},
}

// goGemFollows are the Go gems that work only with another Go gem: oruby's
// Net::HTTP does TLS with the Go openssl's objects. With the other gem from
// elsewhere (the openssl gem's C extension), require loads MRI's library of
// the feature (lib/oruby: net-http, net-protocol)
var goGemFollows = map[string]string{
	"net/http":     "openssl",
	"net/https":    "openssl",
	"net/protocol": "openssl",
}

// followsGoGem reports whether feature, a goGemFollows entry, is the Go
// gem: one of its Go gem's features is loaded, or the Go gem lib is, or lib
// is not loaded yet and the bundle's gem does not win (bundleWins)
func followsGoGem(mrb *oruby.MrbState, feature, lib string) bool {
	if mrb.GemGroupInitialized(feature) || mrb.GemGroupInitialized(lib) {
		return true
	}
	if mrb.ObjectClass().ConstDefinedAt(lib2const[lib]) {
		return false // loaded, not from Go
	}
	return !bundleWins(mrb, lib)
}

// lib2const names the module a goGemFollows library defines
var lib2const = map[string]string{"openssl": "OpenSSL"}

// extensionsConfig is the extensions section of the app's oruby.yml
type extensionsConfig struct {
	Mode string   `yaml:"mode"`
	Go   []string `yaml:"go"`
	C    []string `yaml:"c"`
}

var appExtensions = sync.OnceValue(func() extensionsConfig {
	if path := orubyConfigPath(); path != "" {
		if data, err := os.ReadFile(path); err == nil {
			return parseExtensionsConfig(data)
		}
	}
	return extensionsConfig{}
})

// parseExtensionsConfig reads the extensions section of oruby.yml's data;
// a file it cannot read changes nothing
func parseExtensionsConfig(data []byte) extensionsConfig {
	var doc struct {
		Extensions extensionsConfig `yaml:"extensions"`
	}
	_ = yaml.Unmarshal(data, &doc)
	return doc.Extensions
}

// orubyConfigPath is the oruby.yml next to the bundle's Gemfile, or the
// first one found going up from the current directory, up to the directory
// with a Gemfile
func orubyConfigPath() string {
	if gemfile := os.Getenv("BUNDLE_GEMFILE"); gemfile != "" {
		if p := filepath.Join(filepath.Dir(gemfile), "oruby.yml"); fileExists(p) {
			return p
		}
	}
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if p := filepath.Join(dir, "oruby.yml"); fileExists(p) {
			return p
		}
		parent := filepath.Dir(dir)
		if parent == dir || fileExists(filepath.Join(dir, "Gemfile")) {
			return ""
		}
		dir = parent
	}
}

func fileExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

// goVersionChosen reports whether oruby.yml asks for the Go version of gem
func goVersionChosen(gem string) bool {
	return appExtensions().goChosen(gem)
}

func (cfg extensionsConfig) goChosen(gem string) bool {
	if slices.Contains(cfg.Go, gem) {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(cfg.Mode), "go") && !slices.Contains(cfg.C, gem)
}

// builtExtensions caches gemHasBuiltExtension by gem directory
var builtExtensions sync.Map

// gemHasBuiltExtension reports whether the gem whose file is path was built
// from source here (no platform in its directory name, so not a prebuilt
// gem for MRI) and has a C extension in its lib directory
func gemHasBuiltExtension(path string) bool {
	slash := filepath.ToSlash(path)
	i := strings.LastIndex(slash, "/gems/")
	if i < 0 || oruby.IsOrbVirtualPath(path) {
		return false
	}
	dir, _, _ := strings.Cut(slash[i+len("/gems/"):], "/")
	if _, version, ok := oruby.GemDirVersion(slash); !ok || !strings.HasSuffix(dir, "-"+version) {
		return false
	}
	gemDir := filepath.FromSlash(slash[:i+len("/gems/")] + dir)
	if v, ok := builtExtensions.Load(gemDir); ok {
		return v.(bool)
	}
	found := false
	lib := filepath.Join(gemDir, "lib")
	_ = filepath.WalkDir(lib, func(p string, d fs.DirEntry, err error) error {
		if err != nil || found {
			return filepath.SkipDir
		}
		if d.IsDir() {
			if strings.Count(p[len(lib):], string(filepath.Separator)) > 3 {
				return filepath.SkipDir
			}
			return nil
		}
		if slices.Contains(dlexts, filepath.Ext(p)) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	builtExtensions.Store(gemDir, found)
	return found
}
