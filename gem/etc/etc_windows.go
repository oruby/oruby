//go:build !oruby_pure

// Package etc implements Ruby's etc library. On Windows, as MRI's: no
// passwd or group database (the lookups give nil), getlogin, nprocessors,
// uname from the OS version, and the system's directories.
package etc

import (
	_ "embed"
	"os"
	"path/filepath"
	"runtime"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/rb"
	"golang.org/x/sys/windows"
)

//go:embed etc.rb
var etcRb []byte

//go:embed etc_windows.rb
var etcWindowsRb []byte

func init() {
	oruby.LazyGem("etc", func(mrb *oruby.MrbState) interface{} {
		mod := mrb.DefineModule("Etc")
		def := func(name string, f oruby.MrbFuncT, aspec oruby.MrbAspec) { mod.DefineClassMethod(name, f, aspec) }
		none := func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue { return mrb.NilValue() }
		for _, name := range []string{"__getpwnam", "__getpwuid", "__getgrnam", "__getgrgid"} {
			def(name, none, mrb.ArgsReq(1))
		}
		for _, name := range []string{"__getpwent", "__getgrent", "setpwent", "endpwent", "setgrent", "endgrent"} {
			def(name, none, mrb.ArgsNone())
		}
		def("__getlogin", func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
			if u := os.Getenv("USERNAME"); u != "" {
				return mrb.StrNew(u)
			}
			return mrb.NilValue()
		}, mrb.ArgsNone())
		def("nprocessors", func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
			return mrb.FixnumValue(runtime.NumCPU())
		}, mrb.ArgsNone())
		def("uname", uname, mrb.ArgsNone())
		def("systmpdir", func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
			return mrb.StrNew(systmpdir())
		}, mrb.ArgsNone())
		def("__sysconfdir", func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
			// CSIDL_COMMON_APPDATA, as MRI's (the environment may not say)
			d, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
			if err != nil || d == "" {
				d = os.Getenv("ProgramData")
			}
			if d == "" {
				// no environment to resolve it from: the system drive's
				if w, werr := windows.GetWindowsDirectory(); werr == nil && w != "" {
					d = filepath.VolumeName(w) + `\ProgramData`
				}
			}
			if d == "" {
				return mrb.NilValue()
			}
			return mrb.StrNew(filepath.ToSlash(d))
		}, mrb.ArgsNone())
		rb.LoadRuby(mrb, "etc.rb", etcRb)
		rb.LoadRuby(mrb, "etc_windows.rb", etcWindowsRb)
		return nil
	})
}

// uname: Windows_NT and the OS version, as MRI's
func uname(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	v := windows.RtlGetVersion()
	host, _ := os.Hostname()
	machine := map[string]string{"amd64": "x86_64", "386": "i686", "arm64": "aarch64"}[runtime.GOARCH]
	if machine == "" {
		machine = runtime.GOARCH
	}
	h := mrb.HashNew()
	set := func(k, s string) { h.Set(mrb.SymbolValue(mrb.Intern(k)), mrb.StrNew(s)) }
	set("sysname", "Windows_NT")
	set("nodename", host)
	set("release", itoa(v.MajorVersion)+"."+itoa(v.MinorVersion)+"."+itoa(v.BuildNumber))
	set("version", "Windows")
	set("machine", machine)
	return h
}

func itoa(n uint32) string {
	if n == 0 {
		return "0"
	}
	var b [10]byte
	i := len(b)
	for ; n > 0; n /= 10 {
		i--
		b[i] = byte('0' + n%10)
	}
	return string(b[i:])
}

// systmpdir: the user's temporary directory, with Ruby's / separators: as
// MRI's rb_w32_system_tmpdir, Temp in the local application data folder
func systmpdir() string {
	if d, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0); err == nil && d != "" {
		return filepath.ToSlash(filepath.Join(d, "Temp"))
	}
	return filepath.ToSlash(os.TempDir())
}
