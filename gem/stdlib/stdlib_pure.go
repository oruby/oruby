//go:build oruby_pure

package stdlib

import (
	"crypto/rand"
	"embed"
	"fmt"
	"io"
	"net"
	"net/url"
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

//go:embed ruby/*.rb ruby/drb/*.rb ruby/matrix/*.rb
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
		return mrb.Raise(mrb.EArgumentError(), "negative string size")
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

func init() {
	pure.Gem("arithmetic_sequence", func(mrb *pure.MrbState) any {
		return rb.LoadPrecompiled(mrb, "core_ext/23_step.rb")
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
			return nil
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
		cgi.DefineClassMethod("__escape", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			s, plus := mrb.GetArgs2()
			if plus.Truthy() {
				return mrb.StringValue(url.QueryEscape(s.String()))
			}
			return mrb.StringValue(url.PathEscape(s.String()))
		}, mrb.ArgsReq(2))
		cgi.DefineClassMethod("__unescape", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			s, plus := mrb.GetArgs2()
			if plus.Truthy() {
				out, err := url.QueryUnescape(s.String())
				if err != nil {
					return s
				}
				return mrb.StringValue(out)
			}
			out, err := url.PathUnescape(s.String())
			if err != nil {
				return s
			}
			return mrb.StringValue(out)
		}, mrb.ArgsReq(2))
		cgi.DefineClassMethod("__escape_html", cgiEscapeHTML, mrb.ArgsReq(1))
		cgi.DefineClassMethod("__unescape_html", cgiUnescapeHTML, mrb.ArgsReq(1))
		cgi.DefineClassMethod("__oruby_accept_charset", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			return mrb.StringValue("UTF-8")
		}, mrb.ArgsNone())
		loadPureRuby(mrb, "cgi_escape")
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
	pure.LazyGem("etc", func(mrb *pure.MrbState) any {
		etc := mrb.DefineModule("Etc")
		etc.DefineClassMethod("nprocessors", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			return pure.IntValue(int64(runtime.NumCPU()))
		}, mrb.ArgsNone())
		etc.DefineClassMethod("uname", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			h := mrb.HashNew()
			host, _ := os.Hostname()
			mrb.HashSet(h, pure.SymbolValue(mrb.Intern("sysname")), mrb.StringValue(runtime.GOOS))
			mrb.HashSet(h, pure.SymbolValue(mrb.Intern("nodename")), mrb.StringValue(host))
			mrb.HashSet(h, pure.SymbolValue(mrb.Intern("machine")), mrb.StringValue(runtime.GOARCH))
			return h
		}, mrb.ArgsNone())
		return etc
	})
	// partial stand-ins: an app bundle's logger and ostruct gems win
	pure.MarkFallbackGem("logger")
	pure.MarkFallbackGem("ostruct")
	// a bundle carrying Prism's Ripper translation (lib/oruby/4.1.0/ripper.rb) loads it
	pure.MarkFallbackGem("ripper")
	pure.LazyGem("logger", func(mrb *pure.MrbState) any {
		cls := mrb.DefineClass("Logger", mrb.ObjectClass())
		cls.Const("DEBUG", pure.IntValue(0))
		cls.Const("INFO", pure.IntValue(1))
		cls.Const("WARN", pure.IntValue(2))
		cls.Const("ERROR", pure.IntValue(3))
		cls.Const("FATAL", pure.IntValue(4))
		cls.Const("UNKNOWN", pure.IntValue(5))
		sev := mrb.DefineModuleUnder(cls, "Severity")
		sev.Const("DEBUG", pure.IntValue(0))
		sev.Const("INFO", pure.IntValue(1))
		sev.Const("WARN", pure.IntValue(2))
		sev.Const("ERROR", pure.IntValue(3))
		sev.Const("FATAL", pure.IntValue(4))
		sev.Const("UNKNOWN", pure.IntValue(5))
		mrb.IncludeModule(cls, sev)
		fmtCls := mrb.DefineClassUnder(cls, "Formatter", mrb.ObjectClass())
		fmtCls.DefineMethod("datetime_format", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@datetime_format")
		}, mrb.ArgsNone())
		fmtCls.DefineMethod("datetime_format=", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			v := mrb.GetArgsFirst()
			_ = mrb.SetIV(self, "@datetime_format", v)
			return v
		}, mrb.ArgsReq(1))
		fmtCls.DefineMethod("call", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			args := mrb.GetArgs()
			if len(args) >= 4 {
				return mrb.StringValue(mrb.String(args[3]) + "\n")
			}
			return mrb.StringValue("\n")
		}, mrb.ArgsAny())
		mrb.DefineClassUnder(cls, "LogDevice", mrb.ObjectClass())
		cls.DefineMethod("initialize", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			args := mrb.GetArgs()
			dev := pure.NilValue()
			if len(args) > 0 {
				dev = args[0]
			}
			_ = mrb.SetIV(self, "@dev", dev)
			_ = mrb.SetIV(self, "@level", pure.IntValue(0))
			return self
		}, mrb.ArgsAny())
		cls.DefineMethod("level", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@level")
		}, mrb.ArgsNone())
		cls.DefineMethod("level=", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			v := mrb.GetArgsFirst()
			_ = mrb.SetIV(self, "@level", v)
			return v
		}, mrb.ArgsReq(1))
		cls.DefineMethod("formatter", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@formatter")
		}, mrb.ArgsNone())
		cls.DefineMethod("formatter=", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			v := mrb.GetArgsFirst()
			_ = mrb.SetIV(self, "@formatter", v)
			return v
		}, mrb.ArgsReq(1))
		logAt := func(lvl int64) func(*pure.MrbState, pure.Value) pure.MrbValue {
			return func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
				cur := mrb.GetIV(self, "@level")
				if cur.IsInt() && lvl < cur.Int() {
					return pure.TrueValue()
				}
				dev := mrb.GetIV(self, "@dev")
				if dev.IsNil() {
					return pure.TrueValue()
				}
				var msg string
				if a := mrb.GetArgs(); len(a) > 0 && !a[0].IsNil() {
					msg = mrb.String(a[0])
				} else if blk := mrb.GetArgsBlock(); !blk.IsNil() {
					v, err := mrb.Yield(blk)
					if err != nil {
						return mrb.RaiseError(err)
					}
					msg = mrb.String(v)
				}
				if msg != "" && mrb.RespondTo(dev, mrb.Intern("write")) {
					_, _ = mrb.Funcall(dev, "write", mrb.StringValue(msg+"\n"))
				}
				return pure.TrueValue()
			}
		}
		cls.DefineMethod("debug", logAt(0), mrb.ArgsOpt(1))
		cls.DefineMethod("info", logAt(1), mrb.ArgsOpt(1))
		cls.DefineMethod("warn", logAt(2), mrb.ArgsOpt(1))
		cls.DefineMethod("error", logAt(3), mrb.ArgsOpt(1))
		cls.DefineMethod("fatal", logAt(4), mrb.ArgsOpt(1))
		cls.DefineMethod("debug?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return pure.BoolValue(mrb.GetIV(self, "@level").Int() <= 0)
		}, mrb.ArgsNone())
		cls.DefineMethod("info?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return pure.BoolValue(mrb.GetIV(self, "@level").Int() <= 1)
		}, mrb.ArgsNone())
		cls.DefineMethod("warn?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return pure.BoolValue(mrb.GetIV(self, "@level").Int() <= 2)
		}, mrb.ArgsNone())
		cls.DefineMethod("error?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return pure.BoolValue(mrb.GetIV(self, "@level").Int() <= 3)
		}, mrb.ArgsNone())
		cls.DefineMethod("fatal?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return pure.BoolValue(mrb.GetIV(self, "@level").Int() <= 4)
		}, mrb.ArgsNone())
		cls.DefineMethod("add", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			args := mrb.GetArgs()
			lvl := int64(5)
			if len(args) > 0 && args[0].IsInt() {
				lvl = args[0].Int()
			}
			cur := mrb.GetIV(self, "@level")
			if cur.IsInt() && lvl < cur.Int() {
				return pure.TrueValue()
			}
			return pure.TrueValue()
		}, mrb.ArgsAny())
		cls.DefineMethod("close", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue { return pure.NilValue() }, mrb.ArgsNone())
		return cls
	})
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
	pure.LazyGem("ostruct", func(mrb *pure.MrbState) any {
		cls := mrb.DefineClass("OpenStruct", mrb.ObjectClass())
		cls.DefineMethod("initialize", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			tbl := mrb.HashNew()
			if a := mrb.GetArgs(); len(a) > 0 && a[0].Type() == pure.MrbTTHash {
				tbl = mrb.Call(a[0], "dup").Value()
			}
			_ = mrb.SetIV(self, "@table", tbl)
			return self
		}, mrb.ArgsOpt(1))
		cls.DefineMethod("[]", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			tbl := mrb.GetIV(self, "@table")
			k := pure.SymbolValue(mrb.Intern(mrb.String(mrb.GetArgsFirst())))
			return mrb.HashGet(tbl, k)
		}, mrb.ArgsReq(1))
		cls.DefineMethod("[]=", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			tbl := mrb.GetIV(self, "@table")
			k, v := mrb.GetArgs2()
			sym := pure.SymbolValue(mrb.Intern(mrb.String(k)))
			mrb.HashSet(tbl, sym, v)
			return v
		}, mrb.ArgsReq(2))
		cls.DefineMethod("to_h", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@table")
		}, mrb.ArgsNone())
		cls.DefineMethod("method_missing", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			args := mrb.GetArgs()
			name := mrb.Name(args[0].Sym())
			tbl := mrb.GetIV(self, "@table")
			if strings.HasSuffix(name, "=") && len(args) == 2 {
				sym := pure.SymbolValue(mrb.Intern(strings.TrimSuffix(name, "=")))
				mrb.HashSet(tbl, sym, args[1])
				return args[1]
			}
			return mrb.HashGet(tbl, pure.SymbolValue(args[0].Sym()))
		}, mrb.ArgsAny())
		cls.DefineMethod("inspect", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.StringValue(fmt.Sprintf("#<OpenStruct %s>", mrb.Call(mrb.GetIV(self, "@table"), "inspect").String()))
		}, mrb.ArgsNone())
		return cls
	})
}
