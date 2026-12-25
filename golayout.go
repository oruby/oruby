//go:build !oruby_pure

package oruby

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

// RubyVersion is the MRI version ORuby targets (RUBY_VERSION).
const RubyVersion = "4.1.0"

// RubyArch is the architecture name of RbConfig::CONFIG["arch"] and
// RUBY_PLATFORM, MRI-style (x86_64-linux, aarch64-linux, arm64-darwin,
// x64-mingw-ucrt).
func RubyArch() string {
	cpu := runtime.GOARCH
	switch cpu {
	case "amd64":
		cpu = "x86_64"
	case "386":
		cpu = "i386"
	case "arm64":
		if runtime.GOOS != "darwin" {
			cpu = "aarch64" // uname -m; Apple's is arm64
		}
	}
	if runtime.GOOS == "windows" {
		// MRI's MinGW-UCRT build: x64-mingw-ucrt, aarch64-mingw-ucrt
		if cpu == "x86_64" {
			cpu = "x64"
		}
		return cpu + "-mingw-ucrt"
	}
	return cpu + "-" + runtime.GOOS
}

// InstallPrefix is the directory ORuby is installed in, found from the
// executable as MRI's layout puts it: <prefix>/bin/oruby, with the Ruby
// libraries under <prefix>/lib/oruby/<version>.
func InstallPrefix() string {
	if installPrefix != "" {
		return installPrefix
	}
	defaultPrefixOnce.Do(func() {
		exe, err := os.Executable()
		if err != nil {
			defaultInstallPrefix = "/usr/local"
			return
		}
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		// C:/oruby on Windows, as MRI's paths (the identity on Unix)
		defaultInstallPrefix = filepath.ToSlash(filepath.Dir(filepath.Dir(exe)))
	})
	return defaultInstallPrefix
}

var (
	installPrefix        string
	defaultPrefixOnce    sync.Once
	defaultInstallPrefix string

	stdlibOrbMu     sync.Mutex
	stdlibOrbDir    string
	stdlibOrbLoaded bool
	stdlibOrbFile   *OrbFile
)

// StdlibOrb returns the parsed rubygems.orb archive for the current
// RubyLibPrefix()/RubyVersion directory, or nil if absent/invalid.
func StdlibOrb() *OrbFile {
	libDir := filepath.Join(RubyLibPrefix(), RubyVersion)
	stdlibOrbMu.Lock()
	defer stdlibOrbMu.Unlock()
	if stdlibOrbLoaded && stdlibOrbDir == libDir {
		return stdlibOrbFile
	}
	stdlibOrbDir = libDir
	stdlibOrbLoaded = true
	stdlibOrbFile = nil
	stdlibOrbFile = openStdlibOrb(filepath.Join(libDir, "rubygems.orb"))
	return stdlibOrbFile
}

var (
	stdlibExtraMu     sync.Mutex
	stdlibExtraDir    string
	stdlibExtraLoaded bool
	stdlibExtraFile   *OrbFile
)

// StdlibExtraOrb returns the parsed stdlib.orb archive for the current
// RubyLibPrefix()/RubyVersion directory, or nil if absent/invalid.
func StdlibExtraOrb() *OrbFile {
	libDir := filepath.Join(RubyLibPrefix(), RubyVersion)
	stdlibExtraMu.Lock()
	defer stdlibExtraMu.Unlock()
	if stdlibExtraLoaded && stdlibExtraDir == libDir {
		return stdlibExtraFile
	}
	stdlibExtraDir = libDir
	stdlibExtraLoaded = true
	stdlibExtraFile = nil
	stdlibExtraFile = openStdlibOrb(filepath.Join(libDir, "stdlib.orb"))
	return stdlibExtraFile
}

// openStdlibOrb parses one of the stdlib archives, memory-mapped where the
// platform can: its pages are the file's, shared with every process that
// runs ORuby, not a copy on the heap. It stays mapped for the life of the
// process (the archive is shared by every state); a rebuilt archive is a
// new file (OrbBuilder.WriteFile renames), so the mapping keeps its data.
func openStdlibOrb(path string) *OrbFile {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < int64(OrbHeaderSize) || int64(int(info.Size())) != info.Size() {
		return nil
	}
	if data, release, err := mapOrbFile(file, int(info.Size())); err == nil && release != nil {
		orb, err := ParseOrb(path, data)
		if err != nil {
			release()
			return nil
		}
		return orb
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return nil
	}
	orb, err := ParseOrb(path, data)
	if err != nil {
		return nil
	}
	return orb
}

// SetInstallPrefix names the directory ORuby is installed in, for an
// executable that is not under it: a project's own bin/oruby, built with
// its C extensions (`oruby build --target=dev`), uses the libraries of the
// ORuby that built it.
func SetInstallPrefix(prefix string) { installPrefix = prefix }

// RubyLibPrefix is RbConfig::CONFIG["rubylibprefix"]: <prefix>/lib/oruby.
func RubyLibPrefix() string {
	return filepath.ToSlash(filepath.Join(InstallPrefix(), "lib", "oruby"))
}

// DefaultLoadPath is the $LOAD_PATH MRI starts with: the site and vendor
// directories, then the Ruby library directory, each with its arch dir.
func DefaultLoadPath() []string {
	lib := RubyLibPrefix()
	arch := RubyArch()
	site := filepath.Join(lib, "site_ruby")
	vendor := filepath.Join(lib, "vendor_ruby")
	dirs := []string{
		filepath.Join(site, RubyVersion),
		filepath.Join(site, RubyVersion, arch),
		site,
		filepath.Join(vendor, RubyVersion),
		filepath.Join(vendor, RubyVersion, arch),
		vendor,
		filepath.Join(lib, RubyVersion),
		filepath.Join(lib, RubyVersion, arch),
	}
	for i, d := range dirs {
		dirs[i] = filepath.ToSlash(d)
	}
	return dirs
}
