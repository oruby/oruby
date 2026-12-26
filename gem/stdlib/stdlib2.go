//go:build !oruby_pure

package stdlib

import (
	"math/big"

	"github.com/oruby/oruby"
)

// pure Ruby libraries (ruby/<name>.rb), loaded on require
var rubyLibs = map[string][]string{
	"delegate":    nil,
	"singleton":   nil,
	"forwardable": nil,
	"observer":    nil,
	"weakref":     {"delegate"},
	"prime":       {"singleton", "forwardable"},
	"getoptlong":  nil,
	"csv":         {"stringio"},
	"matrix":      nil,
	"open-uri":    {"uri", "stringio"},
	"optparse":    nil,
	"pathname":    nil,
	"tsort":       nil,
}

func init() {
	for name, deps := range rubyLibs {
		name, deps := name, deps
		oruby.LazyGem(name, func(mrb *oruby.MrbState) interface{} {
			for _, d := range deps {
				if _, err := mrb.Resolve(d); err != nil {
					return err
				}
			}
			if name == "open-uri" {
				return initOpenURI(mrb)
			}
			if name == "prime" {
				mrb.DefineClass("Prime", mrb.ObjectClass()).DefineClassMethod("__probably_prime", probablyPrime, mrb.ArgsReq(1))
			}
			load(mrb, name)
			return nil
		})
	}
	oruby.GemAlias("forwardable/impl", "forwardable")
	oruby.GemAlias("csv/table", "csv")
	oruby.GemAlias("csv/row", "csv")

	// Pathname is a core class in Ruby 4 (defined without require)
	oruby.Gem("pathname_core", func(mrb *oruby.MrbState) interface{} {
		for _, dep := range []string{"io", "io/file"} {
			mrb.Resolve(dep)
		}
		if _, err := mrb.Resolve("pathname"); err != nil {
			return err
		}
		return nil
	})

	oruby.LazyGem("open3", func(mrb *oruby.MrbState) interface{} {
		if _, err := mrb.Resolve("io"); err != nil {
			return err
		}
		mod := mrb.DefineModule("Open3")
		mod.DefineClassMethod("__spawn", open3Spawn, mrb.ArgsReq(4))
		mod.DefineClassMethod("__capture", open3Capture, mrb.ArgsReq(6))
		load(mrb, "open3")
		return nil
	})

	oruby.LazyGem("cgi/escape", func(mrb *oruby.MrbState) interface{} {
		cgi := mrb.DefineClass("CGI", mrb.ObjectClass())
		cgi.DefineClassMethod("__escape", cgiEscape, mrb.ArgsReq(2))
		cgi.DefineClassMethod("__unescape", cgiUnescape, mrb.ArgsReq(2))
		cgi.DefineClassMethod("__escape_html", cgiEscapeHTML, mrb.ArgsReq(1))
		cgi.DefineClassMethod("__unescape_html", cgiUnescapeHTML, mrb.ArgsReq(2))
		load(mrb, "cgi_escape")
		return nil
	})
	oruby.GemAlias("cgi/util", "cgi/escape")
	oruby.GemAlias("cgi", "cgi/escape")
}

func probablyPrime(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	v := mrb.GetArgsFirst()
	n, ok := new(big.Int).SetString(mrb.String(v), 10)
	if !ok {
		return oruby.False
	}
	return mrb.BoolValue(n.ProbablyPrime(20))
}
