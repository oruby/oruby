//go:build oruby_pure

package stdlib

import (
	"crypto/rand"
	"embed"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	_ "github.com/oruby/oruby/gem/base64"
	_ "github.com/oruby/oruby/gem/bigdecimal"
	_ "github.com/oruby/oruby/gem/date"
	_ "github.com/oruby/oruby/gem/digest"
	_ "github.com/oruby/oruby/gem/env"
	_ "github.com/oruby/oruby/gem/erubi"
	_ "github.com/oruby/oruby/gem/etc"
	rbio "github.com/oruby/oruby/gem/io"
	_ "github.com/oruby/oruby/gem/io/file"
	_ "github.com/oruby/oruby/gem/json"
	_ "github.com/oruby/oruby/gem/marshal"
	_ "github.com/oruby/oruby/gem/nethttp"
	_ "github.com/oruby/oruby/gem/process"
	_ "github.com/oruby/oruby/gem/racc"
	"github.com/oruby/oruby/gem/rb"
	_ "github.com/oruby/oruby/gem/regexp"
	_ "github.com/oruby/oruby/gem/regexp/full"
	_ "github.com/oruby/oruby/gem/socket"
	_ "github.com/oruby/oruby/gem/strscan"
	_ "github.com/oruby/oruby/gem/time"
	_ "github.com/oruby/oruby/gem/transcode"
	_ "github.com/oruby/oruby/gem/uri"
	_ "github.com/oruby/oruby/gem/yaml"
	_ "github.com/oruby/oruby/gem/zlibgo"
	"github.com/oruby/oruby/pure"
)

//go:embed ruby/*.rb ruby/drb/*.rb ruby/matrix/*.rb ruby/mri/*.rb
var rubyFSPure embed.FS

var benchmarkStartPure = time.Now()

func loadPureRuby(mrb *pure.MrbState, name string) {
	src, err := embeddedSource(rubyFSPure, name)
	if err != nil {
		panic(err)
	}
	rb.LoadRuby(mrb, name+".rb", src)
}

func secureBytesPure(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	size := mrb.GetArgsFirst()
	if !size.IsInteger() {
		var err error
		size, err = mrb.Funcall(mrb.KernelModule().Value(), "__implicit", size, mrb.ClassGet("Integer").Value())
		if err != nil {
			return mrb.RaiseError(err)
		}
	}
	if !size.IsInt() {
		return mrb.Raise(mrb.ERangeError(), "string size too big")
	}
	n := size.Int()
	if n < 0 {
		return mrb.Raise(mrb.EArgumentError(), "negative string size (or size too big)")
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.StrNewBinaryOwned(buf)
}

// secureIntegerPure samples the bound directly from random bytes.
func secureIntegerPure(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	n := pure.IntegerBig(mrb.GetArgsFirst())
	if n == nil || n.Sign() <= 0 {
		return mrb.Raise(mrb.EArgumentError(), "invalid random bound")
	}
	value, err := rand.Int(rand.Reader, n)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.IntValueBig(value)
}

// defineCgiFast answers CGI.escape, escapeURIComponent and escapeHTML of a
// String without their Ruby code (cgi_escape.rb).
func defineCgiFast(mrb *pure.MrbState, esc *pure.RClass) {
	def := func(name string, conv func(s string) []byte) {
		mrb.DefineFastMethod(esc, name, pure.ArgsReq(1), func(mrb *pure.MrbState, _ pure.Value, args []pure.Value) (pure.Value, bool) {
			if len(args) != 1 || args[0].Type() != pure.MrbTTString {
				return pure.NilValue(), false
			}
			return mrb.StrNewLike(args[0], conv(args[0].String())), true
		})
	}
	def("escape", func(s string) []byte { return appendCgiEscape(nil, s, true) })
	def("escapeURIComponent", func(s string) []byte { return appendCgiEscape(nil, s, false) })
	def("escapeHTML", func(s string) []byte { return []byte(htmlEscaper.Replace(s)) })
}

func init() {
	pure.Gem("arithmetic_sequence", func(mrb *pure.MrbState) any {
		return rb.LoadPrecompiled(mrb, "core_ext/23_step.rb")
	})
	pure.LazyGem("fcntl", func(mrb *pure.MrbState) any {
		mod := mrb.DefineModule("Fcntl")
		for name, v := range fcntlConstants() {
			mod.Const(name, v)
		}
		mod.Const("VERSION", "1.1.0")
		return nil
	})
	pure.LazyGem("open3", func(mrb *pure.MrbState) any {
		if _, err := mrb.Require("io"); err != nil {
			return err
		}
		mod := mrb.DefineModule("Open3")
		mod.DefineClassMethod("__spawn", open3Spawn, mrb.ArgsReq(4))
		mod.DefineClassMethod("__capture", open3Capture, mrb.ArgsReq(6))
		loadPureRuby(mrb, "open3")
		return nil
	})
	// Rails can enter Concurrent::Map recursively on the same fiber.
	pure.LazyGem("concurrent/collection/map/synchronized_map_backend", func(mrb *pure.MrbState) any {
		const name = "concurrent_sync_map.rb"
		src, err := rubyFSPure.ReadFile("ruby/" + name)
		if err != nil {
			return err
		}
		if err := rb.LoadRubyE(mrb, name, src); err != nil {
			return err
		}
		mod := mrb.ClassGet("Concurrent")
		mrb.DefineConcurrentMapFast(mrb.ClassGetUnder(mrb.ClassGetUnder(mod, "Collection"), "SynchronizedMapBackend"))
		return nil
	})
	for _, name := range []string{
		"fiber", "enumerator", "rational", "continuation",
		"thread.rb", "io/nonblock", "io/wait", "English", "mutex_m",
	} {
		pure.LazyGem(name, func(*pure.MrbState) any { return nil })
	}
	pure.LazyGem("ripper", func(mrb *pure.MrbState) any {
		rc := mrb.DefineClass("Ripper", mrb.ObjectClass())
		rc.Const("PARSER_EVENTS", mrb.AryNew())
		rc.Const("SCANNER_EVENTS", mrb.AryNew())
		rc.Const("EVENTS", mrb.AryNew())
		mrb.DefineClassUnder(rc, "Filter", mrb.ObjectClass())
		mrb.DefineClassUnder(rc, "SexpBuilder", rc)
		mrb.DefineClassUnder(rc, "SexpBuilderPP", rc)
		return rc
	})
	initIOConsoleSize := func(mrb *pure.MrbState) any {
		ioCls := mrb.ClassGet("IO")
		if ioCls != nil {
			ioCls.DefineClassMethod("console_size", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
				return mrb.AryNewFromValues(pure.IntValue(25), pure.IntValue(80))
			}, pure.ArgsNone())
			ioCls.DefineClassMethod("default_console_size", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
				return mrb.AryNewFromValues(pure.IntValue(25), pure.IntValue(80))
			}, pure.ArgsNone())
			ioCls.DefineClassMethod("console", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
				return pure.NilValue()
			}, pure.ArgsOpt(1))
		}
		return nil
	}
	pure.LazyGem("io/console/size", initIOConsoleSize)
	pure.LazyGem("io/console", initIOConsoleSize)

	for _, name := range []string{
		"delegate", "forwardable", "singleton", "tsort", "timeout",
		"optparse", "abbrev", "observer", "pp", "prettyprint", "prime",
		"weakref", "csv",
	} {
		n := name
		pure.LazyGem(n, func(mrb *pure.MrbState) any {
			loadPureRuby(mrb, n)
			switch n {
			case "delegate":
				mrb.DefineDelegateFast(mrb.ClassGet("Delegator"))
			case "forwardable":
				mrb.DefineForwardableFast(mrb.ClassGet("Forwardable"))
			}
			return nil
		})
	}

	// Ruby's own, as the cgo build has them in lib/oruby
	for _, name := range []string{"logger", "ostruct", "shellwords"} {
		pure.LazyGem(name, func(mrb *pure.MrbState) any {
			src, err := rubyFSPure.ReadFile("ruby/mri/" + name + ".rb")
			if err != nil {
				return err
			}
			return rb.LoadRubyE(mrb, name+".rb", src)
		})
	}

	// drb and matrix: files under ruby/drb and ruby/matrix are features
	pure.LazyGem("drb", func(mrb *pure.MrbState) any {
		loadPureRuby(mrb, "drb")
		return nil
	})
	for _, feature := range embeddedDirFeatures(rubyFSPure) {
		pure.LazyGem(feature, func(mrb *pure.MrbState) any {
			loadPureRuby(mrb, feature)
			return nil
		})
	}
	// StringIO: the Ruby one of the cgo build (MRI's is C: loaded as
	// <internal:> code, its gets sets the caller's $_), not gem/io's
	rbio.StringIOSource = func(mrb *pure.MrbState) {
		src, err := rubyFSPure.ReadFile("ruby/stringio.rb")
		if err != nil {
			panic(err)
		}
		rb.LoadRuby(mrb, "<internal:stringio>", src)
		mrb.DefineStringIOWrite()
		mrb.DefineStringIOHelpers()
	}
	// pure-Ruby libraries the cgo build lists in stdlib2.go
	for _, name := range []string{"matrix", "getoptlong"} {
		pure.LazyGem(name, func(mrb *pure.MrbState) any {
			loadPureRuby(mrb, name)
			return nil
		})
	}
	// open-uri: MRI 4.1's lib/open-uri.rb, unchanged (ruby/open-uri-mri.rb),
	// on net/http, as the cgo build
	pure.LazyGem("open-uri", func(mrb *pure.MrbState) any {
		loadPureRuby(mrb, "open-uri-mri")
		return nil
	})
	pure.LazyGem("random/formatter", func(mrb *pure.MrbState) any {
		loadPureRuby(mrb, "formatter")
		return nil
	})
	pure.LazyGem("securerandom", func(mrb *pure.MrbState) any {
		_, _ = mrb.Require("random/formatter")
		mod := mrb.DefineModule("SecureRandom")
		mod.DefineClassMethod("gen_random", secureBytesPure, mrb.ArgsReq(1))
		mod.DefineClassMethod("bytes", secureBytesPure, mrb.ArgsReq(1))
		loadPureRuby(mrb, "securerandom")
		singleton, err := mrb.SingletonClass(mod.Value())
		if err != nil {
			return err
		}
		singleton.DefineMethod("__random_int", secureIntegerPure, mrb.ArgsReq(1))
		_, err = mrb.Funcall(singleton.Value(), "private", mrb.SymbolValue(mrb.Intern("__random_int")))
		return err
	})
	pure.LazyGem("benchmark", func(mrb *pure.MrbState) any {
		mod := mrb.DefineModule("Benchmark")
		mod.DefineClassMethod("__clock", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			return mrb.FloatValue(time.Since(benchmarkStartPure).Seconds())
		}, mrb.ArgsNone())
		loadPureRuby(mrb, "benchmark")
		return nil
	})
	pure.LazyGem("tmpdir", func(mrb *pure.MrbState) any {
		_, _ = mrb.Require("io/file")
		dir := mrb.ClassGet("Dir")
		dir.DefineClassMethod("__mkdtemp", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			// __mkdtemp(dir, pattern), as tmpdir.rb and the cgo build call it
			parent, pattern := mrb.GetArgs2()
			p, err := os.MkdirTemp(parent.String(), pattern.String())
			if err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.StringValue(p)
		}, mrb.ArgsReq(2))
		dir.DefineClassMethod("__systmpdir", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			return mrb.StringValue(strings.TrimSuffix(os.TempDir(), "/"))
		}, mrb.ArgsNone())
		loadPureRuby(mrb, "tmpdir")
		return nil
	})
	pure.LazyGem("tempfile", func(mrb *pure.MrbState) any {
		_, _ = mrb.Require("io/file")
		_, _ = mrb.Require("tmpdir")
		return nil
	})
	pure.LazyGem("find", func(mrb *pure.MrbState) any {
		_, _ = mrb.Require("io/file")
		mod := mrb.DefineModule("Find")
		mod.DefineClassMethod("__children", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			entries, err := os.ReadDir(mrb.GetArgsFirst().String())
			if err != nil {
				return mrb.AryNew()
			}
			out := make([]pure.Value, 0, len(entries))
			for _, e := range entries {
				out = append(out, mrb.StringValue(e.Name()))
			}
			return mrb.AryNewFromValues(out...)
		}, mrb.ArgsReq(1))
		loadPureRuby(mrb, "find")
		return nil
	})
	pure.LazyGem("cgi/escape", func(mrb *pure.MrbState) any {
		cgi := mrb.DefineClass("CGI", mrb.ObjectClass())
		cgi.DefineClassMethod("__escape", cgiEscape, mrb.ArgsReq(2))
		cgi.DefineClassMethod("__unescape", cgiUnescape, mrb.ArgsReq(2))
		cgi.DefineClassMethod("__escape_html", cgiEscapeHTML, mrb.ArgsReq(1))
		cgi.DefineClassMethod("__unescape_html", cgiUnescapeHTML, mrb.ArgsReq(2))
		cgi.DefineClassMethod("__oruby_accept_charset", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			return mrb.StringValue("UTF-8")
		}, mrb.ArgsNone())
		loadPureRuby(mrb, "cgi_escape")
		defineCgiFast(mrb, mrb.ClassGetUnder(cgi, "Escape"))
		return nil
	})
	pure.GemAlias("cgi/util", "cgi/escape")
	pure.GemAlias("cgi", "cgi/escape")
	pure.LazyGem("zlib", func(mrb *pure.MrbState) any {
		_, err := mrb.Require("zlibgo")
		if err != nil {
			return err
		}
		if zg := mrb.ClassGet("ZlibGo"); zg != nil && !mrb.ClassDefined("Zlib") {
			mrb.DefineGlobalConst("Zlib", zg.Value())
		}
		return nil
	})
	// Pathname is a core class in Ruby 4 (defined without require): an
	// autoload, so a program that does not use it does not load it
	pure.Gem("pathname_core", func(mrb *pure.MrbState) any {
		mrb.SetAutoload(mrb.ObjectClass(), mrb.Intern("Pathname"), "pathname")
		return nil
	})
	pure.Gem("transcode_core", func(mrb *pure.MrbState) any {
		mrb.SetAutoload(mrb.EncodingClass(), mrb.Intern("Converter"), "transcode")
		return nil
	})
	pure.LazyGem("pathname", func(mrb *pure.MrbState) any {
		_, _ = mrb.Require("io/file")
		loadPureRuby(mrb, "pathname")
		mrb.DefinePathnameFast(mrb.ClassGet("Pathname"))
		return nil
	})
	pure.LazyGem("rbconfig", func(mrb *pure.MrbState) any {
		rc := mrb.DefineModule("RbConfig")
		cfg := mrb.HashNew()
		mrb.HashSet(cfg, mrb.StringValue("host_os"), mrb.StringValue(runtime.GOOS))
		mrb.HashSet(cfg, mrb.StringValue("host_cpu"), mrb.StringValue(runtime.GOARCH))
		mrb.HashSet(cfg, mrb.StringValue("target_os"), mrb.StringValue(runtime.GOOS))
		mrb.HashSet(cfg, mrb.StringValue("EXEEXT"), mrb.StringValue(""))
		mrb.HashSet(cfg, mrb.StringValue("DLEXT"), mrb.StringValue("bundle"))
		mrb.HashSet(cfg, mrb.StringValue("RUBY_SO_NAME"), mrb.StringValue("oruby"))
		// RbConfig.ruby is the running executable, so bindir and
		// ruby_install_name name it too (File.join(bindir, ruby_install_name
		// + EXEEXT), as rake's FileUtils::RUBY builds it)
		exe, _ := os.Executable()
		for k, v := range map[string]string{
			"bindir":            filepath.Dir(exe),
			"ruby_install_name": filepath.Base(exe),
			"RUBY_INSTALL_NAME": filepath.Base(exe),
			"RUBY_BASE_NAME":    "oruby",
			"ruby_version":      "4.1.0",
			"MAJOR":             "4",
			"MINOR":             "1",
			"TEENY":             "0",
			"PATCHLEVEL":        "-1",
			"arch":              runtime.GOARCH + "-" + runtime.GOOS,
		} {
			mrb.HashSet(cfg, mrb.StringValue(k), mrb.StringValue(v))
		}
		// the install layout's directories, as the cgo build has them
		// (<prefix>/bin/oruby, <prefix>/lib/oruby/<ruby_version>): Rails'
		// backtrace cleaner silences frames under rubylibdir
		prefix := filepath.Dir(filepath.Dir(exe))
		ver, arch := "4.1.0", runtime.GOARCH+"-"+runtime.GOOS
		libPrefix := prefix + "/lib/oruby"
		site, vendor := libPrefix+"/site_ruby", libPrefix+"/vendor_ruby"
		for k, v := range map[string]string{
			"prefix":        prefix,
			"exec_prefix":   prefix,
			"libdir":        prefix + "/lib",
			"datadir":       prefix + "/share",
			"sysconfdir":    prefix + "/etc",
			"rubylibprefix": libPrefix,
			"rubylibdir":    libPrefix + "/" + ver,
			"rubyarchdir":   libPrefix + "/" + ver + "/" + arch,
			"archdir":       libPrefix + "/" + ver + "/" + arch,
			"sitedir":       site,
			"sitelibdir":    site + "/" + ver,
			"sitearchdir":   site + "/" + ver + "/" + arch,
			"vendordir":     vendor,
			"vendorlibdir":  vendor + "/" + ver,
			"vendorarchdir": vendor + "/" + ver + "/" + arch,
		} {
			mrb.HashSet(cfg, mrb.StringValue(k), mrb.StringValue(v))
		}
		rc.Const("CONFIG", cfg)
		rc.DefineClassMethod("ruby", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			exe, _ := os.Executable()
			return mrb.StringValue(exe)
		}, mrb.ArgsNone())
		return rc
	})
	// an app bundle's logger and ostruct gems win
	pure.MarkFallbackGem("logger")
	pure.MarkFallbackGem("ostruct")
	// a bundle carrying Prism's Ripper translation (lib/oruby/4.1.0/ripper.rb) loads it
	pure.MarkFallbackGem("ripper")
	pure.MarkFallbackGem("ipaddr")
	pure.LazyGem("ipaddr", func(mrb *pure.MrbState) any {
		cls := mrb.DefineClass("IPAddr", mrb.ObjectClass())
		cls.DefineMethod("initialize", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := mrb.GetArgsFirst().String()
			_, ipNet, err := net.ParseCIDR(s)
			if err != nil {
				ip := net.ParseIP(s)
				if ip == nil {
					return mrb.Raise(mrb.EArgumentError(), "invalid address: "+s)
				}
				bits := 128
				if ip.To4() != nil {
					bits = 32
				}
				ipNet = &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)}
			}
			_ = mrb.SetIV(self, "@cidr", mrb.StringValue(ipNet.String()))
			_ = mrb.SetIV(self, "@ip", mrb.StringValue(ipNet.IP.String()))
			return self
		}, mrb.ArgsArg(1, 1))
		cls.DefineMethod("include?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			_, ipNet, err := net.ParseCIDR(mrb.GetIV(self, "@cidr").String())
			if err != nil {
				return pure.FalseValue()
			}
			arg := mrb.GetArgsFirst()
			var s string
			if arg.Type() == pure.MrbTTString {
				s = arg.String()
			} else {
				s = mrb.GetIV(arg, "@ip").String()
			}
			ip := net.ParseIP(s)
			if ip == nil {
				return pure.FalseValue()
			}
			return pure.BoolValue(ipNet.Contains(ip))
		}, mrb.ArgsReq(1))
		cls.DefineMethod("to_s", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@ip")
		}, mrb.ArgsNone())
		return cls
	})
}
