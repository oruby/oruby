//go:build oruby_pure

package erubi

import (
	_ "embed"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
)

// Ruby's own ERB (lib/erb.rb), in one file: the cgo build has it in
// lib/oruby and falls back to erb.go.
//
//go:embed erb_mri.rb
var erbRuby []byte

func init() {
	rt.LazyGem("erb", func(mrb *rt.MrbState) interface{} {
		defineERBEscape(mrb, mrb.DefineClass("ERB", mrb.ObjectClass()))
		return rb.LoadRubyE(mrb, "erb_mri.rb", erbRuby)
	})
	for _, alias := range []string{"escape", "util", "compiler", "def_method", "version"} {
		rt.GemAlias("erb/"+alias, "erb")
	}
}

// initErubiERB: Erubi has no ERB, and pure's is Ruby's own.
func initErubiERB(*rt.MrbState) {}
