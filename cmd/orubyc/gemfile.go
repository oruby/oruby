package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/compiler"
)

// gemfileEntry represents a top-level gem statement in a Gemfile.
type gemfileEntry struct {
	Name       string
	Groups     []string
	Require    []string // nil = default ([name]), empty = require: false
	HasRequire bool     // true if require: option was explicitly specified
	// Platforms from platforms:/platform: or a platforms block (nil = all)
	Platforms []string
}

// orubyPlatform reports whether a Gemfile platforms list includes ORuby:
// generic :ruby does; MRI-specific ones (:mri, :windows, ...) do not, as
// such gems (debug, ...) are C extensions tied to MRI's internals.
func orubyPlatform(platforms []string) bool {
	if platforms == nil {
		return true
	}
	for _, p := range platforms {
		if p == "ruby" {
			return true
		}
	}
	return false
}

// lockedGemSpec represents a gem and its dependencies resolved in Gemfile.lock or GEM_PATH.
type lockedGemSpec struct {
	Name    string
	Version string
	Deps    []string
	// GitDir is Bundler's checkout of a git source (bundler/gems/<repo>-<rev12>)
	GitDir string
}

// orubyNativeGems lists gems that are either natively built into standalone ORuby
// (core/stdlib/C-API gems) or are MRI-specific C-extension tools that should not
// be packed from MRI's gem directory. Opt-in third-party Go extensions in goext/
// are handled per-build via ExtensionsConfig.
var orubyNativeGems = map[string]bool{
	"base64":          true,
	"bigdecimal":      true,
	"bindex":          true,
	"bootsnap":        true,
	"bundler":         true,
	"coverage":        true,
	"date":            true,
	"debug":           true,
	"debug_inspector": true,
	"digest":          true,
	"drb":             true,
	"erubi":           true,
	"etc":             true,
	"fcntl":           true,
	"ffi":             true,
	"fiddle":          true,
	"find":            true,
	"io-console":      true,
	"io-nonblock":     true,
	"io-wait":         true,
	"json":            true,
	"monitor":         true,
	"objspace":        true,
	"oj":              true,
	"openssl":         true,
	"pp":              true,
	"prettyprint":     true,
	"prism":           true,
	"psych":           true,
	"pty":             true,
	"racc":            true,
	"rbs":             true,
	"ripper":          true,
	"ruby2_keywords":  true,
	"securerandom":    true,
	"set":             true,
	"shellwords":      true,
	"socket":          true,
	"stringio":        true,
	"strscan":         true,
	"syslog":          true,
	"tempfile":        true,
	"thread":          true,
	"time":            true,
	"timeout":         true,
	"tmpdir":          true,
	"uri":             true,
	"yaml":            true,
	"zlib":            true,
}

// railsSubGems lists the component gems of the "rails" meta-gem.
var railsSubGems = []string{
	"activesupport",
	"activemodel",
	"activerecord",
	"activejob",
	"actionview",
	"actionpack",
	"actiondispatch",
	"actioncontroller",
	"actioncable",
	"actionmailer",
	"actionmailbox",
	"actiontext",
	"activestorage",
	"railties",
}

var (
	reGemLine          = regexp.MustCompile(`^\s*gem\s+["']([^"']+)["'](.*)$`)
	reGroupBlock       = regexp.MustCompile(`^\s*group\s+(.+?)\s+do\b`)
	reSymbolOrStr      = regexp.MustCompile(`:([a-zA-Z0-9_]+)|["']([^"']+)["']`)
	reRequireFalse     = regexp.MustCompile(`\brequire\s*:\s*false\b|:\s*require\s*=>\s*false\b`)
	reRequireStr       = regexp.MustCompile(`\brequire\s*:\s*["']([^"']+)["']|:\s*require\s*=>\s*["']([^"']+)["']`)
	reRequireArr       = regexp.MustCompile(`\brequire\s*:\s*\[([^\]]*)\]|:\s*require\s*=>\s*\[([^\]]*)\]`)
	rePlatformsInline  = regexp.MustCompile(`\bplatforms?\s*:\s*(%[iw]\[[^\]]*\]|\[[^\]]*\]|:[a-zA-Z0-9_]+)`)
	rePlatformsBlock   = regexp.MustCompile(`^\s*platforms?\s*\(?\s*(.+?)\s*\)?\s+do\b`)
	rePlatformWord     = regexp.MustCompile(`[a-zA-Z0-9_]+`)
	reGroupInline      = regexp.MustCompile(`\bgroup(?:s)?\s*:\s*(\[[^\]]+\]|:[a-zA-Z0-9_]+|["'][^"']+["'])`)
	reLockSpecHeader   = regexp.MustCompile(`^    ([a-zA-Z0-9_.-]+) \(([^)]+)\)$`)
	reLockSpecDep      = regexp.MustCompile(`^      ([a-zA-Z0-9_.-]+)(?: \(.*\))?$`)
	reGemspecDep       = regexp.MustCompile(`add_(?:runtime_)?dependency\(?[^"'<]*["'<]([a-zA-Z0-9_.-]+)["'>]`)
	reGemspecReqPaths  = regexp.MustCompile(`require_paths\s*=\s*\[([^\]]+)\]`)
	reGemspecPathToken = regexp.MustCompile(`["'<]([^"'>]+)["'>]`)
)

// parseGemfile parses a Gemfile to extract declared gems, their groups, and require options.
func parseGemfile(gemfilePath string) ([]gemfileEntry, error) {
	data, err := os.ReadFile(gemfilePath)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(data), "\n")

	var entries []gemfileEntry
	var groupStack [][]string
	// platformStack parallels groupStack: the platforms block each level is in
	var platformStack [][]string
	platformsOf := func(list string) []string {
		list = strings.TrimPrefix(strings.TrimPrefix(list, "%i"), "%w")
		return rePlatformWord.FindAllString(list, -1)
	}
	curPlatforms := func() []string {
		if len(platformStack) == 0 {
			return nil
		}
		return platformStack[len(platformStack)-1]
	}

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// Strip trailing comment
		if idx := strings.Index(line, " #"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}

		if m := reGroupBlock.FindStringSubmatch(line); m != nil {
			var grps []string
			for _, sm := range reSymbolOrStr.FindAllStringSubmatch(m[1], -1) {
				if sm[1] != "" {
					grps = append(grps, sm[1])
				} else if sm[2] != "" {
					grps = append(grps, sm[2])
				}
			}
			if len(grps) == 0 {
				grps = []string{"default"}
			}
			groupStack = append(groupStack, grps)
			platformStack = append(platformStack, curPlatforms())
			continue
		}

		if strings.HasSuffix(line, " do") || strings.Contains(line, " do |") {
			// Non-group block (e.g.platforms / source)
			plats := curPlatforms()
			if pm := rePlatformsBlock.FindStringSubmatch(line); pm != nil {
				plats = platformsOf(pm[1])
			}
			platformStack = append(platformStack, plats)
			if len(groupStack) > 0 {
				groupStack = append(groupStack, groupStack[len(groupStack)-1])
			} else {
				groupStack = append(groupStack, []string{"default"})
			}
			continue
		}

		if line == "end" {
			if len(groupStack) > 0 {
				groupStack = groupStack[:len(groupStack)-1]
			}
			if len(platformStack) > 0 {
				platformStack = platformStack[:len(platformStack)-1]
			}
			continue
		}

		m := reGemLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		name := m[1]
		rest := m[2]

		groups := []string{"default"}
		if len(groupStack) > 0 {
			groups = append([]string(nil), groupStack[len(groupStack)-1]...)
		}
		if gm := reGroupInline.FindStringSubmatch(rest); gm != nil {
			var inlineGrps []string
			for _, sm := range reSymbolOrStr.FindAllStringSubmatch(gm[1], -1) {
				if sm[1] != "" {
					inlineGrps = append(inlineGrps, sm[1])
				} else if sm[2] != "" {
					inlineGrps = append(inlineGrps, sm[2])
				}
			}
			if len(inlineGrps) > 0 {
				groups = inlineGrps
			}
		}

		entry := gemfileEntry{
			Name:      name,
			Groups:    groups,
			Platforms: curPlatforms(),
		}
		if pm := rePlatformsInline.FindStringSubmatch(rest); pm != nil {
			entry.Platforms = platformsOf(pm[1])
		}
		if reRequireFalse.MatchString(rest) {
			entry.HasRequire = true
			entry.Require = []string{}
		} else if rm := reRequireStr.FindStringSubmatch(rest); rm != nil {
			req := rm[1]
			if req == "" {
				req = rm[2]
			}
			entry.HasRequire = true
			entry.Require = []string{req}
		} else if am := reRequireArr.FindStringSubmatch(rest); am != nil {
			arrStr := am[1]
			if arrStr == "" {
				arrStr = am[2]
			}
			entry.HasRequire = true
			for _, sm := range reSymbolOrStr.FindAllStringSubmatch(arrStr, -1) {
				if sm[2] != "" {
					entry.Require = append(entry.Require, sm[2])
				}
			}
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// parseGemfileLock parses Gemfile.lock and returns a map of gem name -> lockedGemSpec.
func parseGemfileLock(lockPath string) (map[string]*lockedGemSpec, error) {
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return nil, err
	}
	specs := make(map[string]*lockedGemSpec)
	lines := strings.Split(string(data), "\n")
	inSpecs := false
	var current *lockedGemSpec
	// the current GIT section's checkout directory, "" in GEM and PATH
	var section, gitRemote, gitRevision string
	gitDir := func() string {
		if section != "GIT" || gitRemote == "" || len(gitRevision) < 12 {
			return ""
		}
		repo := strings.TrimSuffix(path.Base(strings.TrimRight(gitRemote, "/")), ".git")
		return repo + "-" + gitRevision[:12]
	}

	for _, rawLine := range lines {
		line := strings.TrimRight(rawLine, "\r")
		if len(line) > 0 && line[0] != ' ' {
			section, gitRemote, gitRevision = line, "", ""
		} else if v, ok := strings.CutPrefix(line, "  remote: "); ok {
			gitRemote = v
		} else if v, ok := strings.CutPrefix(line, "  revision: "); ok {
			gitRevision = v
		}
		if line == "  specs:" {
			inSpecs = true
			continue
		}
		if inSpecs && len(line) > 0 && !strings.HasPrefix(line, " ") {
			inSpecs = false
			current = nil
			continue
		}
		if !inSpecs {
			continue
		}
		if m := reLockSpecHeader.FindStringSubmatch(line); m != nil {
			name := m[1]
			ver := m[2]
			// Strip platform suffix from version if any (e.g. "1.19.1-arm64-darwin" -> "1.19.1")
			if dash := strings.IndexByte(ver, '-'); dash > 0 {
				ver = ver[:dash]
			}
			if existing, ok := specs[name]; ok {
				current = existing
			} else {
				current = &lockedGemSpec{Name: name, Version: ver, GitDir: gitDir()}
				specs[name] = current
			}
			continue
		}
		if current != nil {
			if m := reLockSpecDep.FindStringSubmatch(line); m != nil {
				depName := m[1]
				found := false
				for _, d := range current.Deps {
					if d == depName {
						found = true
						break
					}
				}
				if !found {
					current.Deps = append(current.Deps, depName)
				}
			}
		}
	}
	return specs, nil
}

// candidateGemRoots returns all gem root directories (each containing "gems/" and "specifications/")
// searched in priority order.
func candidateGemRoots(projectRoot string) []string {
	var roots []string
	seen := make(map[string]bool)
	addRoot := func(p string) {
		if p == "" {
			return
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			abs = p
		}
		if seen[abs] {
			return
		}
		if fi, err := os.Stat(filepath.Join(abs, "gems")); err == nil && fi.IsDir() {
			seen[abs] = true
			roots = append(roots, abs)
		}
	}

	// 1. projectRoot/vendor/bundle/ruby/*
	if projectRoot != "" {
		if matches, err := filepath.Glob(filepath.Join(projectRoot, "vendor", "bundle", "ruby", "*")); err == nil {
			for _, m := range matches {
				addRoot(m)
			}
		}
		if matches, err := filepath.Glob(filepath.Join(projectRoot, "vendor", "gems", "ruby", "*")); err == nil {
			for _, m := range matches {
				addRoot(m)
			}
		}
	}

	// 2. GEM_HOME and GEM_PATH environment variables
	if gh := os.Getenv("GEM_HOME"); gh != "" {
		addRoot(gh)
	}
	if gp := os.Getenv("GEM_PATH"); gp != "" {
		for _, p := range filepath.SplitList(gp) {
			addRoot(p)
		}
	}

	// 3. ORuby's own gem directories (~/.gem/oruby/4.1.0 and <prefix>/lib/oruby/gems/4.1.0)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		addRoot(filepath.Join(home, ".gem", "oruby", oruby.RubyVersion))
		if matches, err := filepath.Glob(filepath.Join(home, ".gem", "ruby", "*")); err == nil {
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			for _, m := range matches {
				addRoot(m)
			}
		}
		// 4. Local version managers (mise, rbenv, asdf, rvm)
		for _, pattern := range []string{
			filepath.Join(home, ".local", "share", "mise", "installs", "ruby", "*", "lib", "ruby", "gems", "*"),
			filepath.Join(home, ".rbenv", "versions", "*", "lib", "ruby", "gems", "*"),
			filepath.Join(home, ".asdf", "installs", "ruby", "*", "lib", "ruby", "gems", "*"),
			filepath.Join(home, ".rvm", "gems", "ruby-*"),
		} {
			if matches, err := filepath.Glob(pattern); err == nil {
				sort.Sort(sort.Reverse(sort.StringSlice(matches)))
				for _, m := range matches {
					addRoot(m)
				}
			}
		}
	}

	addRoot(filepath.Join(oruby.RubyLibPrefix(), "gems", oruby.RubyVersion))
	return roots
}

type resolvedGemDir struct {
	Name         string
	Version      string
	Dir          string
	GemRoot      string
	RequirePaths []string
	// Git marks a git checkout: a subdirectory with its own gemspec is
	// another gem of the repository (rails's railties), packed on its own
	Git bool
}

// compareGemVersionStrings compares two dotted version strings (e.g. "8.1.4.1" vs "8.0.4").
func compareGemVersionStrings(a, b string) int {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var va, vb int
		var sa, sb string
		if i < len(pa) {
			sa = pa[i]
			va, _ = strconv.Atoi(sa)
		}
		if i < len(pb) {
			sb = pb[i]
			vb, _ = strconv.Atoi(sb)
		}
		if va != vb {
			if va > vb {
				return 1
			}
			return -1
		}
		if sa != sb {
			return strings.Compare(sa, sb)
		}
	}
	return 0
}

// findGemDir locates an installed gem directory across gemRoots.
// If exactVersion is installed, it is preferred; otherwise the highest installed version is chosen.
func findGemDir(name, exactVersion string, gemRoots []string) (*resolvedGemDir, bool) {
	if exactVersion != "" {
		for _, root := range gemRoots {
			cand := filepath.Join(root, "gems", name+"-"+exactVersion)
			if fi, err := os.Stat(cand); err == nil && fi.IsDir() {
				return &resolvedGemDir{Name: name, Version: exactVersion, Dir: cand, GemRoot: root}, true
			}
		}
	}

	var best *resolvedGemDir
	prefix := name + "-"
	for _, root := range gemRoots {
		gemsDir := filepath.Join(root, "gems")
		entries, err := os.ReadDir(gemsDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || !strings.HasPrefix(e.Name(), prefix) {
				continue
			}
			ver := strings.TrimPrefix(e.Name(), prefix)
			if ver == "" || ver[0] < '0' || ver[0] > '9' {
				continue
			}
			// Strip platform suffix if present
			cleanVer := ver
			if dash := strings.IndexByte(cleanVer, '-'); dash > 0 {
				cleanVer = cleanVer[:dash]
			}
			if best == nil || compareGemVersionStrings(cleanVer, best.Version) > 0 {
				best = &resolvedGemDir{
					Name:    name,
					Version: cleanVer,
					Dir:     filepath.Join(gemsDir, e.Name()),
					GemRoot: root,
				}
			}
		}
	}
	return best, best != nil
}

// findGitGemDir locates a git-sourced gem in Bundler's checkout gitDir
// (bundler/gems/<repo>-<rev12>) under gemRoots: the checkout itself, or the
// subdirectory holding <name>.gemspec (a monorepo such as rails).
func findGitGemDir(name, version, gitDir string, gemRoots []string) (*resolvedGemDir, bool) {
	for _, root := range gemRoots {
		base := filepath.Join(root, "bundler", "gems", gitDir)
		if fi, err := os.Stat(base); err != nil || !fi.IsDir() {
			continue
		}
		dirs := []string{base, filepath.Join(base, name)}
		if m, _ := filepath.Glob(filepath.Join(base, "*", name+".gemspec")); len(m) > 0 {
			dirs = append(dirs, filepath.Dir(m[0]))
		}
		for _, d := range dirs {
			if _, err := os.Stat(filepath.Join(d, name+".gemspec")); err == nil {
				return &resolvedGemDir{Name: name, Version: version, Dir: d, GemRoot: root, Git: true}, true
			}
		}
	}
	return nil, false
}

// readInstalledGemspecInfo parses runtime dependencies and require_paths from an installed .gemspec file.
func readInstalledGemspecInfo(g *resolvedGemDir) (deps []string, requirePaths []string) {
	requirePaths = []string{"lib"}
	specFile := filepath.Join(g.GemRoot, "specifications", filepath.Base(g.Dir)+".gemspec")
	data, err := os.ReadFile(specFile)
	if err != nil {
		defaultDir := filepath.Join(g.GemRoot, "specifications", "default")
		if matches, merr := filepath.Glob(filepath.Join(defaultDir, g.Name+"-*.gemspec")); merr == nil && len(matches) > 0 {
			data, err = os.ReadFile(matches[0])
		}
	}
	if err != nil {
		return nil, requirePaths
	}
	text := string(data)
	seen := make(map[string]bool)
	for _, m := range reGemspecDep.FindAllStringSubmatch(text, -1) {
		dep := m[1]
		if dep != "" && !seen[dep] {
			seen[dep] = true
			deps = append(deps, dep)
		}
	}
	if rm := reGemspecReqPaths.FindStringSubmatch(text); rm != nil {
		var rpaths []string
		for _, tm := range reGemspecPathToken.FindAllStringSubmatch(rm[1], -1) {
			if p := strings.TrimSpace(tm[1]); p != "" {
				rpaths = append(rpaths, p)
			}
		}
		if len(rpaths) > 0 {
			requirePaths = rpaths
		}
	}
	return deps, requirePaths
}

// pureStandInGems are gems standalone oruby embeds in full (its lib) but the
// pure runtime only has a partial stand-in for (pure.MarkFallbackGem): a pure
// build packs the bundle's copy, which require then prefers.
var pureStandInGems = map[string]bool{"logger": true, "ostruct": true}

// pureStandIn reports whether gem name must be packed for a pure build
// although oruby embeds it.
func (p *extPolicy) pureStandIn(name string) bool {
	return p != nil && p.Pure && pureStandInGems[name]
}

// embeddedCovers reports whether oruby's embedded gem name stands in for
// version v of it (v "" when unknown): it does up to its own version.
func embeddedCovers(name, v string) bool {
	ev, embedded := oruby.EmbeddedGemVersion(name)
	return embedded && (v == "" || oruby.CompareGemVersions(ev, v) >= 0)
}

// shouldSkipGemForOrb reports whether gemName is provided natively by ORuby and should not be packed from RubyGems.
func shouldSkipGemForOrb(gemName string) bool {
	return orubyNativeGems[gemName]
}

// shouldSkipGemFile reports whether a file inside a gem directory should be excluded from the .orb bundle.
func shouldSkipGemFile(relPath string) bool {
	slash := filepath.ToSlash(relPath)
	parts := strings.Split(slash, "/")
	if len(parts) > 0 {
		top := parts[0]
		switch top {
		case "test", "tests", "spec", "specs", "benchmark", "benchmarks", "examples", "doc", "docs", "ext", ".git", ".github":
			return true
		}
	}
	ext := strings.ToLower(filepath.Ext(slash))
	switch ext {
	case ".c", ".h", ".cpp", ".hpp", ".o", ".so", ".bundle", ".dll", ".dylib", ".a", ".jar", ".java", ".rbs":
		return true
	}
	return false
}

// hasNativeMagic reports whether path begins with an ELF, Mach-O, or (when allowPE is true) Windows PE header.
func hasNativeMagic(path string, allowPE bool) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()

	var hdr [4]byte
	n, err := io.ReadFull(f, hdr[:])
	if err != nil || n < 4 {
		return false
	}

	// ELF: 0x7F 'E' 'L' 'F'
	if hdr[0] == 0x7f && hdr[1] == 'E' && hdr[2] == 'L' && hdr[3] == 'F' {
		return true
	}
	// Mach-O 32/64-bit & universal fat binaries
	switch {
	case hdr[0] == 0xfe && hdr[1] == 0xed && hdr[2] == 0xfa && (hdr[3] == 0xce || hdr[3] == 0xcf),
		(hdr[0] == 0xce || hdr[0] == 0xcf) && hdr[1] == 0xfa && hdr[2] == 0xed && hdr[3] == 0xfe,
		hdr[0] == 0xca && hdr[1] == 0xfe && hdr[2] == 0xba && hdr[3] == 0xbe,
		hdr[0] == 0xbe && hdr[1] == 0xba && hdr[2] == 0xfe && hdr[3] == 0xca:
		return true
	}
	// Windows PE executable / DLL
	if allowPE && hdr[0] == 'M' && hdr[1] == 'Z' {
		return true
	}
	return false
}

// isNativeSharedLibrary reports whether path is a runtime shared library
// (.so, .so.*, .dylib, or .dll) rather than an MRI C-extension .bundle or static archive.
func isNativeSharedLibrary(path string, info os.FileInfo) bool {
	if info == nil || info.IsDir() || info.Size() < 4 {
		return false
	}
	base := strings.ToLower(filepath.Base(path))
	ext := strings.ToLower(filepath.Ext(base))
	isSharedExt := ext == ".so" || ext == ".dylib" || ext == ".dll" || strings.Contains(base, ".so.")
	if !isSharedExt {
		return false
	}
	return hasNativeMagic(path, ext == ".dll")
}

// isNativeExecutableBinary reports whether path is a compiled native executable
// (ELF, Mach-O, or Windows PE .exe) rather than a Ruby script, shared library, or data file.
func isNativeExecutableBinary(path string, info os.FileInfo) bool {
	if info == nil || info.IsDir() || info.Size() < 4 {
		return false
	}
	base := strings.ToLower(filepath.Base(path))
	if strings.Contains(base, ".so.") {
		return false
	}
	ext := strings.ToLower(filepath.Ext(base))
	switch ext {
	case ".rb", ".rake", ".gemspec", ".yml", ".yaml", ".json", ".md", ".txt",
		".c", ".h", ".cpp", ".hpp", ".o", ".so", ".bundle", ".dll", ".dylib", ".a", ".jar", ".java", ".rbs":
		return false
	}
	return hasNativeMagic(path, ext == ".exe")
}

func gatherNativeArtifact(src, outDir, projectGuardDir string, mode os.FileMode) (string, bool, error) {
	if outDir == "" {
		return "", false, nil
	}
	dst := filepath.Join(outDir, filepath.Base(src))
	if filepath.Clean(outDir) == filepath.Clean(projectGuardDir) {
		if _, err := os.Stat(dst); err == nil {
			return "", false, nil
		}
	}
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return "", false, err
	}
	in, err := os.Open(src)
	if err != nil {
		return "", false, err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return "", false, err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return "", false, err
	}
	if err := out.Close(); err != nil {
		return "", false, err
	}
	return dst, true, nil
}

// generateBundlerSetupSource creates the virtual bundler/setup.rb and bundler.rb content
// for a self-contained .orb bundle so `require "bundler/setup"` and `Bundler.require(*Rails.groups)` work seamlessly.
func generateBundlerSetupSource(entries []gemfileEntry) []byte {
	var b strings.Builder
	b.WriteString(`# Auto-generated by orubyc for self-contained .orb bundle
module Bundler
  GEMFILE_ENTRIES = [
`)
	for _, e := range entries {
		if !orubyPlatform(e.Platforms) {
			continue // Bundler.require skips a gem for other platforms
		}
		var grps []string
		for _, g := range e.Groups {
			grps = append(grps, fmt.Sprintf("%q", g))
		}
		reqs := "nil"
		if e.HasRequire {
			var rlist []string
			for _, r := range e.Require {
				rlist = append(rlist, fmt.Sprintf("%q", r))
			}
			reqs = "[" + strings.Join(rlist, ", ") + "]"
		}
		b.WriteString(fmt.Sprintf("    { name: %q, groups: [%s], require: %s },\n",
			e.Name, strings.Join(grps, ", "), reqs))
	}
	b.WriteString(`  ].freeze

  def self.setup(*groups)
    self
  end

  def self.require(*groups)
    groups = [:default] if groups.empty?
    target_groups = groups.flatten.compact.map(&:to_s)
    target_groups << "default" unless target_groups.include?("default")

    GEMFILE_ENTRIES.each do |entry|
      next if (entry[:groups] & target_groups).empty?
      reqs = entry[:require]
      if reqs.nil?
        # as Bundler's: only a missing file of the gem's own name is not an
        # error (a LoadError from inside the gem is raised)
        begin
          Kernel.require(entry[:name])
        rescue LoadError => e
          raise if e.path && e.path != entry[:name]
          if entry[:name].include?("-")
            namespaced = entry[:name].tr("-", "/")
            begin
              Kernel.require(namespaced)
            rescue LoadError => e
              raise if e.path && e.path != namespaced
            end
          end
        end
      else
        reqs.each { |r| Kernel.require(r) }
      end
    end
  end

  def self.root
    if defined?(Rails) && Rails.respond_to?(:root) && Rails.root
      Rails.root
    else
      Pathname.new(Dir.pwd) rescue Dir.pwd
    end
  end

  def self.bundle_path
    root
  end

  def self.with_unbundled_env(&block)
    block.call if block
  end

  def self.with_original_env(&block)
    block.call if block
  end

  def self.OriginalEnv
    ENV.to_h
  end
end

unless defined?(::Gem)
  module ::Gem
    def self.path
      $LOAD_PATH.grep(/\/@orb\/\d+\/gems\//).map { |p| p.sub(/\/gems\/[^\/]+\/.*$/, "") }.uniq
    end

    def self.default_dir
      path.first || "/@orb/0"
    end

    # the bundled gems, as Bundler leaves them loaded on MRI
    def self.loaded_specs
      @loaded_specs ||= Specification.all.to_h { |s| [s.name, s] }
    end

    def self.try_activate(*args)
      false
    end

    # the files matching glob, with or without .rb, on the load path, which
    # holds every bundled gem's lib (RubyGems also searches installed gems):
    # how Minitest and others find their plugins (minitest/*_plugin.rb)
    def self.find_files(glob, check_load_path = true)
      pattern = glob.end_with?(".rb") ? glob : "#{glob}.rb"
      $LOAD_PATH.flat_map { |dir| Dir[File.join(dir.to_s, pattern)] }.uniq
    end

    def self.find_latest_files(glob, check_load_path = true)
      find_files(glob, check_load_path)
    end

    def self.location_of_caller(depth = 1)
      location = caller_locations(depth + 1, 1).first
      location ? [location.path, location.lineno] : [nil, 0]
    end

    # as RubyGems decides them (gems test these at load time)
    def self.win_platform?
      RUBY_PLATFORM.match?(/mswin|mingw|cygwin|bccwin|wince|emx/)
    end

    def self.java_platform?
      RUBY_PLATFORM == "java"
    end

    class LoadError < ::LoadError; end
    class ConflictError < LoadError; end
    class MissingSpecError < LoadError; end

    class Version
      include Comparable
      attr_reader :version

      def self.new(v)
        return v if v.is_a?(Version)
        super
      end

      # RubyGems': a Version as it is, else a new one, "0" for nil
      # (friendly_id compares ActiveRecord's with it)
      def self.create(v)
        return v if v.is_a?(Version)
        new(v.nil? ? "0" : v)
      end

      def prerelease?
        @version.match?(/[a-zA-Z]/)
      end

      def initialize(v)
        @version = v.to_s
        # split here once: version checks can run on every query
        @segments = @version.split(".").map { |s| s.match?(/\A\d+\z/) ? s.to_i : s }
      end

      def segments = @segments.dup

      def <=>(other)
        other = Version.new(other) unless other.is_a?(Version)
        return 0 if @version == other.version
        a = segments
        b = other.segments
        n = a.length > b.length ? a.length : b.length
        i = 0
        while i < n
          va = a[i] || 0
          vb = b[i] || 0
          cmp = (va <=> vb)
          return cmp if cmp && cmp != 0
          i += 1
        end
        0
      end

      def to_s
        @version
      end
    end

    def self.ruby_version
      Version.new(RUBY_VERSION)
    end

    # the gems of the bundle, from its load path (/@orb/<n>/gems/name-version/lib)
    class Specification
      attr_reader :name, :version, :full_gem_path

      def initialize(name, version, full_gem_path)
        @name, @version, @full_gem_path = name, version, full_gem_path
      end

      def gem_dir = @full_gem_path
      def full_name = "#{@name}-#{@version}"
      def require_paths = ["lib"]
      def full_require_paths = [File.join(@full_gem_path, "lib")]
      def metadata = {}
      def dependencies = []
      def runtime_dependencies = []

      def self.all
        @all ||= $LOAD_PATH.filter_map { |p| p =~ %r{\A(/@orb/\d+/gems/([^/]+))/lib\z} && [$1, $2] }.uniq.filter_map do |path, dir|
          m = dir.match(/\A(.+)-(\d[^-]*)\z/) or next
          new(m[1], Version.new(m[2]), path)
        end
      end

      def self.each(&block) = all.each(&block)

      def self.find_all_by_name(name, *reqs)
        req = Requirement.create(*reqs)
        all.select { |s| s.name == name && req.satisfied_by?(s.version) }
      end

      def self.find_by_name(name, *reqs)
        find_all_by_name(name, *reqs).max_by(&:version) or
          raise MissingSpecError, "Could not find '#{name}' (#{Requirement.create(*reqs)}) among #{all.size} total gem(s)"
      end
    end

    # version constraints as RubyGems reads them: "~> 1.2", ">= 1", "!= 2"
    class Requirement
      OPS = {
        "=" => ->(v, r) { v == r }, "!=" => ->(v, r) { v != r },
        ">" => ->(v, r) { v > r }, "<" => ->(v, r) { v < r },
        ">=" => ->(v, r) { v >= r }, "<=" => ->(v, r) { v <= r },
        "~>" => ->(v, r) { v >= r && v.release < r.bump }
      }.freeze

      attr_reader :requirements

      def self.create(*reqs)
        reqs = reqs.flatten.compact
        return reqs.first if reqs.size == 1 && reqs.first.is_a?(Requirement)
        new(*reqs)
      end

      def self.default
        new(">= 0")
      end

      def initialize(*reqs)
        reqs = reqs.flatten.compact
        reqs = [">= 0"] if reqs.empty?
        @requirements = reqs.map do |r|
          next [r.to_s =~ /\A\s*(=|!=|>=|<=|>|<|~>)/ ? $1 : "=", Version.new(r)] if r.is_a?(Version)
          s = r.to_s.strip
          op = s[/\A(=|!=|>=|<=|>|<|~>)/] || "="
          [op, Version.new(s.sub(/\A(=|!=|>=|<=|>|<|~>)\s*/, ""))]
        end
      end

      def satisfied_by?(version)
        version = Version.new(version) unless version.is_a?(Version)
        @requirements.all? { |op, rv| OPS.fetch(op).call(version, rv) }
      end
      alias === satisfied_by?
      alias =~ satisfied_by?

      def to_s
        @requirements.map { |op, v| "#{op} #{v}" }.join(", ")
      end
    end

    class Version
      # 1.2.3 of 1.2.3.pre
      def release
        Version.new(segments.take_while { |s| s.is_a?(Integer) }.join("."))
      end

      # the next version ~> allows below: 1.3 for 1.2.3, 2 for 1.2
      def bump
        s = segments.take_while { |x| x.is_a?(Integer) }
        s.pop if s.size > 1
        s[-1] += 1
        Version.new(s.join("."))
      end
    end
  end

  module Kernel
    def gem(name, *requirements)
      Gem::Specification.find_by_name(name, *requirements)
      false
    end
    module_function :gem
  end
end
`)
	return []byte(b.String())
}

// packGemfileGems resolves all gems from Gemfile / Gemfile.lock and packs their files into builder.
func packGemfileGems(
	mrb *oruby.MrbState,
	builder *oruby.OrbBuilder,
	gemfilePath string,
	projectRoot string,
	args *mrbcArgs,
	packFileWithVirtual func(inPath, vpath string) error,
) error {
	return packGemfileGemsWithGroups(mrb, builder, gemfilePath, projectRoot, nil, args, packFileWithVirtual)
}

func entryMatchesGroups(entry gemfileEntry, allowedGroups map[string]bool) bool {
	if len(allowedGroups) == 0 {
		return true
	}
	for _, g := range entry.Groups {
		if allowedGroups[g] {
			return true
		}
	}
	return false
}

// resolveGemfileGems finds the gems of the Gemfile's groups, with their
// dependencies (Gemfile.lock, installed gemspecs), on disk: the Gemfile's
// entries and the gems found, sorted by name. Gems ORuby provides itself
// (orubyNativeGems) are left out.
func resolveGemfileGems(gemfilePath, projectRoot string, groups []string, verbose bool) ([]gemfileEntry, []*resolvedGemDir, error) {
	entries, resolved, _, err := resolveGemfileGemsWithPolicy(gemfilePath, projectRoot, groups, nil, verbose)
	return entries, resolved, err
}

// resolveGemfileGemsWithPolicy is resolveGemfileGems with an optional
// extPolicy: gems resolved to a non-ExtOnly Go extension are recorded in
// goExts and skipped from disk packing (working even when not installed in
// GEM_HOME); ExtOnly Go extensions (puma, websocket-driver) are recorded in
// goExts while their Ruby files are still resolved and packed.
func resolveGemfileGemsWithPolicy(gemfilePath, projectRoot string, groups []string, pol *extPolicy, verbose bool) ([]gemfileEntry, []*resolvedGemDir, []compiler.GoExtSpec, error) {
	allEntries, err := parseGemfile(gemfilePath)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("parsing %s: %w", gemfilePath, err)
	}

	allowedGroups := make(map[string]bool)
	for _, g := range groups {
		g = strings.TrimSpace(g)
		if g != "" {
			allowedGroups[g] = true
		}
	}

	var entries []gemfileEntry
	for _, e := range allEntries {
		if entryMatchesGroups(e, allowedGroups) {
			entries = append(entries, e)
		}
	}

	lockPath := gemfilePath + ".lock"
	lockedSpecs, _ := parseGemfileLock(lockPath)

	gemRoots := candidateGemRoots(projectRoot)

	// Breadth-first traversal of required gems and their dependencies
	var queue []string
	queued := make(map[string]bool)
	enqueue := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || queued[name] {
			return
		}
		queued[name] = true
		queue = append(queue, name)
	}

	for _, e := range entries {
		enqueue(e.Name)
		if e.Name == "rails" {
			for _, sub := range railsSubGems {
				enqueue(sub)
			}
		}
	}

	var resolved []*resolvedGemDir
	goMap := make(map[string]compiler.GoExtSpec)
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]

		if name == "rails" {
			for _, sub := range railsSubGems {
				enqueue(sub)
			}
		}

		var lockedVer, lockedGit string
		if spec, ok := lockedSpecs[name]; ok && spec != nil {
			lockedVer, lockedGit = spec.Version, spec.GitDir
			for _, dep := range spec.Deps {
				enqueue(dep)
			}
		}

		// Opt-in Go extension selected by extensions policy
		if sp, useGo := pol.wantsGo(name); useGo {
			goMap[sp.Gem] = sp
			if !sp.ExtOnly {
				continue
			}
		}

		// an embedded gem (oruby.GemSpec) stands in for its versions up to
		// its own: the locked one, else the one installed; a newer one is
		// packed and built as a gem
		if _, embedded := oruby.EmbeddedGemVersion(name); embedded && !pol.pureStandIn(name) {
			v := lockedVer
			if v == "" {
				if gd, ok := findGemDir(name, "", gemRoots); ok {
					v = gd.Version
				}
			}
			if embeddedCovers(name, v) {
				continue
			}
		} else if shouldSkipGemForOrb(name) {
			continue
		}

		var gemDir *resolvedGemDir
		ok := false
		if lockedGit != "" {
			gemDir, ok = findGitGemDir(name, lockedVer, lockedGit, gemRoots)
		}
		if !ok {
			gemDir, ok = findGemDir(name, lockedVer, gemRoots)
		}
		if !ok {
			if verbose {
				fmt.Fprintf(os.Stderr, "orubyc: note: gem %q not found on disk (may be built-in or unused)\n", name)
			}
			continue
		}

		// Also enqueue any dependencies from the installed .gemspec (important if Gemfile.lock had a different version or was absent)
		deps, reqPaths := readInstalledGemspecInfo(gemDir)
		gemDir.RequirePaths = reqPaths
		for _, dep := range deps {
			enqueue(dep)
		}

		resolved = append(resolved, gemDir)
	}

	// Sort resolved gems deterministically by name
	sort.Slice(resolved, func(i, j int) bool {
		return resolved[i].Name < resolved[j].Name
	})
	goExts := make([]compiler.GoExtSpec, 0, len(goMap))
	for _, sp := range goMap {
		goExts = append(goExts, sp)
	}
	sort.Slice(goExts, func(i, j int) bool {
		return goExts[i].Gem < goExts[j].Gem
	})
	return entries, resolved, goExts, nil
}

func packGemfileGemsWithGroups(
	mrb *oruby.MrbState,
	builder *oruby.OrbBuilder,
	gemfilePath string,
	projectRoot string,
	groups []string,
	args *mrbcArgs,
	packFileWithVirtual func(inPath, vpath string) error,
) error {
	_, err := packGemfileGemsWithPolicy(mrb, builder, gemfilePath, projectRoot, groups, nil, args, packFileWithVirtual)
	return err
}

func packGemfileGemsWithPolicy(
	mrb *oruby.MrbState,
	builder *oruby.OrbBuilder,
	gemfilePath string,
	projectRoot string,
	groups []string,
	pol *extPolicy,
	args *mrbcArgs,
	packFileWithVirtual func(inPath, vpath string) error,
) ([]*resolvedGemDir, error) {
	entries, resolved, goExts, err := resolveGemfileGemsWithPolicy(gemfilePath, projectRoot, groups, pol, args != nil && args.verbose)
	if err != nil {
		return nil, err
	}

	var binOutDir, libOutDir string
	if args != nil && args.orbfile != "" {
		outDir := filepath.Dir(args.orbfile)
		binOutDir = filepath.Join(outDir, "bin")
		libOutDir = filepath.Join(outDir, "lib")
	}
	projectBinDir := filepath.Join(projectRoot, "bin")
	projectLibDir := filepath.Join(projectRoot, "lib")

	for _, spec := range goExts {
		if !spec.ExtOnly && spec.Version != "" {
			// The Go replacement has no Ruby lib tree to pack. Its
			// version still participates in Bundler's gem activation.
			if err := builder.AddDir("gems/"+spec.Gem+"-"+spec.Version+"/lib", true); err != nil {
				return nil, err
			}
		}
	}

	for _, g := range resolved {
		gemVirtBase := "gems/" + g.Name + "-" + g.Version
		reqPaths := g.RequirePaths
		if len(reqPaths) == 0 {
			reqPaths = []string{"lib"}
		}
		for _, rp := range reqPaths {
			gemLibPath := filepath.Join(g.Dir, filepath.FromSlash(rp))
			if fi, err := os.Stat(gemLibPath); err == nil && fi.IsDir() {
				_ = builder.AddDir(oruby.NormalizeOrbPath(gemVirtBase+"/"+rp), true)
			}
		}

		err := filepath.WalkDir(g.Dir, func(p string, d os.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			rel, rerr := filepath.Rel(g.Dir, p)
			if rerr != nil {
				return rerr
			}
			if rel == "." {
				return nil
			}
			if d.IsDir() {
				if shouldSkipGemFile(rel) {
					return filepath.SkipDir
				}
				if g.Git {
					if m, _ := filepath.Glob(filepath.Join(p, "*.gemspec")); len(m) > 0 {
						return filepath.SkipDir
					}
				}
				return nil
			}
			if info, iErr := d.Info(); iErr == nil {
				if isNativeSharedLibrary(p, info) {
					if dst, copied, gErr := gatherNativeArtifact(p, libOutDir, projectLibDir, 0755); gErr != nil {
						return fmt.Errorf("copying gem shared library %s: %w", p, gErr)
					} else if copied {
						args.gatheredLibs++
						if args.verbose {
							fmt.Fprintf(os.Stderr, "orubyc: gathered library %s -> %s\n", p, dst)
						}
					}
					return nil
				}
				if isNativeExecutableBinary(p, info) {
					// Native executables cannot be exec()'d from inside .orb; gather them into <outDir>/bin/ instead.
					if dst, copied, gErr := gatherNativeArtifact(p, binOutDir, projectBinDir, 0755); gErr != nil {
						return fmt.Errorf("copying gem binary %s: %w", p, gErr)
					} else if copied {
						args.gatheredBins++
						if args.verbose {
							fmt.Fprintf(os.Stderr, "orubyc: gathered binary %s -> %s\n", p, dst)
						}
					}
					return nil
				}
			}
			if shouldSkipGemFile(rel) {
				return nil
			}
			vpath := oruby.NormalizeOrbPath(gemVirtBase + "/" + filepath.ToSlash(rel))
			if err := packFileWithVirtual(p, vpath); err != nil {
				// If an optional file inside a third-party gem fails to compile, store it as raw Ruby source fallback
				if strings.HasSuffix(strings.ToLower(p), ".rb") {
					if raw, rErr := os.ReadFile(p); rErr == nil {
						return builder.AddEntry(vpath, oruby.OrbKindRuby, 0, 0644, raw)
					}
				}
				return err
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("packing gem %s-%s: %w", g.Name, g.Version, err)
		}
	}

	if err := builder.AddDir("lib", true); err != nil {
		return nil, err
	}
	// Rails can eager load the project's lib directory with Zeitwerk.
	// Keep generated runtime support files outside that application namespace.
	const supportDir = oruby.OrbSupportDir
	if err := builder.AddDir(supportDir, true); err != nil {
		return nil, err
	}
	bundlerSrc := generateBundlerSetupSource(entries)
	packVirtualRuby := func(feature string, src []byte) error {
		vpath := supportDir + "/" + feature
		ai := mrb.GCArenaSave()
		defer mrb.GCArenaRestore(ai)
		procVal, err := compileInputToProc(mrb, vpath, src, args)
		if err != nil || procVal.IsNil() {
			return builder.AddEntry(vpath, oruby.OrbKindRuby, 0, 0644, src)
		}
		var buf bytes.Buffer
		st, dumpErr := mrb.DumpIrepBinary(mrb.RProc(procVal).IRep(), args.flags, &buf)
		if st != oruby.MrbDumpOK || dumpErr != nil {
			return builder.AddEntry(vpath, oruby.OrbKindRuby, 0, 0644, src)
		}
		return builder.AddEntry(vpath, oruby.OrbKindMrb, 0, 0644, buf.Bytes())
	}

	if pol != nil && pol.Pure {
		root, err := orubySourceRoot()
		if err != nil {
			return nil, err
		}
		stdlib := filepath.Join(root, "lib", "oruby", oruby.RubyVersion)
		packStdlibFeature := func(feature string) error {
			source, err := os.ReadFile(filepath.Join(stdlib, feature))
			if err != nil {
				return err
			}
			return packVirtualRuby(filepath.ToSlash(feature), source)
		}
		for _, feature := range []string{"rubygems/deprecate.rb", "shellwords.rb", "did_you_mean.rb", "ipaddr.rb"} {
			if err := packStdlibFeature(feature); err != nil {
				return nil, err
			}
		}
		// libraries pure has no Go stand-in for, packed when the project or
		// a gem of the bundle requires them
		dirs := []string{projectRoot}
		for _, g := range resolved {
			dirs = append(dirs, g.Dir)
		}
		for _, lib := range optionalStdlib {
			if anyFileRequires(dirs, lib) {
				if err := packStdlibFeature(lib + ".rb"); err != nil {
					return nil, err
				}
			}
		}
		if err := filepath.WalkDir(filepath.Join(stdlib, "did_you_mean"), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(p) != ".rb" {
				return err
			}
			feature, err := filepath.Rel(stdlib, p)
			if err != nil {
				return err
			}
			return packStdlibFeature(feature)
		}); err != nil {
			return nil, err
		}
		// Ripper: Prism's Ripper translation and the Ruby::Prism library it
		// runs on (the parser is the eval compiler process's), for a project
		// whose code uses them; others stay without the 1.4 MB of bytecode.
		// It stays bytecode in an AOT build (vmSupportFiles): compiled to
		// Go, the cold parser library would add some 28 MB to the binary.
		vmSupportFiles = nil
		// a gem may need Prism too (Rails 8.2's ActionView::RenderParser
		// requires "prism", the shim over Ruby::Prism)
		if projectUsesRipper(projectRoot) || anyFileRequires(dirs[1:], "prism") {
			for _, feature := range []string{"ripper.rb", "ruby/prism.rb", "prism.rb"} {
				if _, err := os.Stat(filepath.Join(stdlib, feature)); err != nil {
					return nil, fmt.Errorf("the project uses Ripper, but %s is not generated (run make bin in %s)", feature, root)
				}
				if err := packStdlibFeature(feature); err != nil {
					return nil, err
				}
				vmSupportFiles = append(vmSupportFiles, supportDir+"/"+feature)
			}
			if err := filepath.WalkDir(filepath.Join(stdlib, "ruby", "prism"), func(p string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() || filepath.Ext(p) != ".rb" {
					return err
				}
				feature, err := filepath.Rel(stdlib, p)
				if err != nil {
					return err
				}
				vmSupportFiles = append(vmSupportFiles, supportDir+"/"+filepath.ToSlash(feature))
				return packStdlibFeature(feature)
			}); err != nil {
				return nil, err
			}
		}
		bundlerSrc = append(bundlerSrc, []byte("\nrequire \"rubygems/deprecate\" unless defined?(Gem::Deprecate)\n")...)
	} else {
		bundlerSrc = append(bundlerSrc, []byte(`
unless defined?(Gem::Deprecate)
  begin
    require "rubygems/deprecate"
  rescue LoadError
    # A standalone ORB may be used without the installed RubyGems libraries.
  end
end
`)...)
	}

	if err := packVirtualRuby("rubygems.rb", []byte("require \"bundler/setup\" unless defined?(Gem::Specification)\n")); err != nil {
		return nil, err
	}
	if err := packVirtualRuby("bundler/setup.rb", bundlerSrc); err != nil {
		return nil, err
	}
	if err := packVirtualRuby("bundler.rb", bundlerSrc); err != nil {
		return nil, err
	}
	if err := packVirtualRuby("bootsnap/setup.rb", []byte("# bootsnap no-op inside .orb bundle\n")); err != nil {
		return nil, err
	}
	return resolved, nil
}

// vmSupportFiles are the bundle's support files that an AOT build loads
// through the VM, as --aot-vm files (set while packing a pure bundle).
var vmSupportFiles []string

// rubyUsesRipper matches Ruby code that uses Ripper or Ruby::Prism.
// optionalStdlib are lib/oruby libraries a pure bundle packs only when
// required (anyFileRequires): resolv is surfguard's (Campfire).
var optionalStdlib = []string{"resolv"}

// anyFileRequires reports whether a .rb file under dirs (skipping the
// project's tmp, log, node_modules and the like) requires feature.
func anyFileRequires(dirs []string, feature string) bool {
	re := regexp.MustCompile(`(?m)^\s*require\s*\(?\s*["']` + regexp.QuoteMeta(feature) + `["']`)
	skip := map[string]bool{".git": true, "node_modules": true, "tmp": true, "log": true,
		"storage": true, "public": true, "coverage": true, "test": true, "spec": true}
	for _, root := range dirs {
		if root == "" {
			continue
		}
		found := false
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if p != root && (skip[d.Name()] || strings.HasPrefix(d.Name(), ".") || d.Name() == "vendor" && filepath.Dir(p) == root) {
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Ext(p) != ".rb" {
				return nil
			}
			if src, err := os.ReadFile(p); err == nil && re.Match(src) {
				found = true
				return filepath.SkipAll
			}
			return nil
		})
		if found {
			return true
		}
	}
	return false
}

var rubyUsesRipper = regexp.MustCompile(`\bRipper\b|\bRuby::Prism\b|require\s*\(?\s*["'](ripper|ruby/prism)["']`)

// projectUsesRipper reports whether a Ruby file of the project (its own
// code, not its gems or generated directories) uses Ripper or Ruby::Prism.
func projectUsesRipper(root string) bool {
	if root == "" {
		return false
	}
	skip := map[string]bool{".git": true, "node_modules": true, "vendor": true, "tmp": true, "log": true,
		"storage": true, "public": true, "coverage": true}
	found := false
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || found {
			return filepath.SkipDir
		}
		if d.IsDir() {
			if p != root && (skip[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if ext := filepath.Ext(p); ext != ".rb" && ext != ".rake" {
			return nil
		}
		if src, err := os.ReadFile(p); err == nil && rubyUsesRipper.Match(src) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}
