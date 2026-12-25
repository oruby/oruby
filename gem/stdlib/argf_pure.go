//go:build oruby_pure

package stdlib

import (
	coreruby "github.com/oruby/oruby/gem/core_ext/ruby"
	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/pure"
)

// ARGF is an autoload: a program that does not name it, or call gets, does not
// load it.
func init() {
	pure.Gem("argf_core", func(mrb *pure.MrbState) any {
		mrb.SetAutoload(mrb.ObjectClass(), mrb.Intern("ARGF"), "argf")
		defineKernelReads(mrb)
		return nil
	})
	pure.LazyGem("argf", func(mrb *pure.MrbState) any {
		mrb.DefineClassMethodV(mrb.KernelModule(), "__oruby_gv_raw_set", func(mrb *pure.MrbState, _ pure.Value) pure.Value {
			name, v := mrb.GetArgs2()
			mrb.GVSet(name.Symbol(), v)
			return v
		}, mrb.ArgsReq(2))
		if err := rb.LoadRubyE(mrb, "12_argf.rb", coreruby.ARGF); err != nil {
			return err
		}
		// the source defines them as public methods: every object would
		// respond to gets; and four that Ruby's Kernel does not have
		defineKernelReads(mrb)
		for _, name := range []string{"getc", "getbyte", "readchar", "readbyte"} {
			if _, err := mrb.Funcall(mrb.KernelModule().Value(), "remove_method", mrb.SymbolValue(mrb.Intern(name))); err != nil {
				return err
			}
		}
		return nil
	})
}

// defineKernelReads defines the Kernel methods that read ARGF.
func defineKernelReads(mrb *pure.MrbState) {
	for _, name := range []string{"gets", "readline", "readlines"} {
		mid, setsLastLine := mrb.Intern(name), name == "gets" || name == "readline"
		mrb.DefineModuleFunctionV(mrb.KernelModule(), name, func(mrb *pure.MrbState, _ pure.Value) pure.Value {
			args, kw := append([]pure.Value(nil), mrb.GetArgs()...), mrb.KeywordArgsValue()
			if n := len(args); n > 0 && !kw.IsNil() && args[n-1] == kw {
				args = args[:n-1]
			}
			argf, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("ARGF"))
			if err != nil {
				return mrb.RaiseError(err).Value()
			}
			v, err := mrb.FuncallArgvKw(argf, mid, args, kw, nil)
			if err != nil {
				return mrb.RaiseError(err).Value()
			}
			if setsLastLine {
				mrb.GVSet(mrb.Intern("$_"), v)
			}
			return v
		}, mrb.ArgsAny())
	}
}
