//go:build oruby_pure

package stdlib

import (
	_ "embed"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
)

// Ruby's own FileUtils: the cgo build has it in lib/oruby and falls back to
// fileutils.go.
//
//go:embed ruby/mri/fileutils.rb
var fileutilsRuby []byte

func init() {
	rt.LazyGem("fileutils", func(mrb *rt.MrbState) interface{} {
		if _, err := rt.Require(mrb, "io/file"); err != nil {
			return err
		}
		return rb.LoadRubyE(mrb, "fileutils.rb", fileutilsRuby)
	})
}
