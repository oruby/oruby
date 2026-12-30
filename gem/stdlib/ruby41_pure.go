//go:build oruby_pure

package stdlib

import (
	"os"

	coreruby "github.com/oruby/oruby/gem/core_ext/ruby"
	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/pure"
)

// The core methods and classes new in Ruby 4.1 that are written in Ruby.
// IO::Buffer is an autoload.
func init() {
	pure.Gem("ruby41_core", func(mrb *pure.MrbState) any {
		if io := mrb.ClassGet("IO"); io != nil {
			mrb.SetAutoload(io, mrb.Intern("Buffer"), "io/buffer")
		}
		if err := rb.LoadRubyE(mrb, "50_ruby41.rb", coreruby.Ruby41); err != nil {
			return err
		}
		return nil
	})
	pure.LazyGem("io/buffer", func(mrb *pure.MrbState) any {
		buffer := mrb.DefineClassUnder(mrb.ClassGet("IO"), "Buffer", mrb.ObjectClass())
		mrb.ConstSet(buffer, mrb.Intern("PAGE_SIZE"), mrb.FixnumValue(int64(os.Getpagesize())))
		if err := rb.LoadRubyE(mrb, "32_io_buffer.rb", coreruby.IOBuffer); err != nil {
			return err
		}
		return nil
	})
}
