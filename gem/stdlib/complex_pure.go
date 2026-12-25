//go:build oruby_pure

package stdlib

import (
	_ "embed"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/pure"
)

//go:embed ruby/oruby_complex.rb
var complexRb []byte

// Complex is loaded by its first use: the constant, Kernel#Complex (a literal
// 2i calls it too), Numeric#to_c and #i, String#to_c or nil.to_c.
func init() {
	pure.Gem("complex_core", func(mrb *pure.MrbState) any {
		oc := mrb.ObjectClass()
		if _, err := mrb.Funcall(oc.Value(), "remove_const", mrb.SymbolValue(mrb.Intern("Complex"))); err != nil {
			return err // the core's bare class
		}
		mrb.SetAutoload(oc, mrb.Intern("Complex"), "oruby_complex")
		// each of these is replaced when the source loads
		load := func(name string) func(*pure.MrbState, pure.Value) pure.Value {
			return func(mrb *pure.MrbState, self pure.Value) pure.Value {
				args, kw := append([]pure.Value(nil), mrb.GetArgs()...), mrb.KeywordArgsValue()
				if n := len(args); n > 0 && !kw.IsNil() && args[n-1] == kw {
					args = args[:n-1]
				}
				if _, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("Complex")); err != nil {
					return mrb.RaiseError(err).Value()
				}
				v, err := mrb.FuncallArgvKw(self, mrb.Intern(name), args, kw, nil)
				if err != nil {
					return mrb.RaiseError(err).Value()
				}
				return v
			}
		}
		mrb.DefineModuleFunctionV(mrb.KernelModule(), "Complex", load("Complex"), mrb.ArgsAny())
		for _, class := range []string{"Numeric", "String", "NilClass"} {
			mrb.DefineMethodV(mrb.ClassGet(class), "to_c", load("to_c"), mrb.ArgsNone())
		}
		mrb.DefineMethodV(mrb.ClassGet("Numeric"), "i", load("i"), mrb.ArgsNone())
		return nil
	})
	pure.LazyGem("oruby_complex", func(mrb *pure.MrbState) any {
		mrb.DefineClass("Complex", mrb.ClassGet("Numeric"))
		return rb.LoadRubyE(mrb, "oruby_complex.rb", complexRb)
	})
}
