//go:build !oruby_pure

package oruby_test

import (
	"testing"

	"github.com/oruby/oruby"
)

func TestMrbFuncV(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	k := mrb.DefineClass("FuncVT", mrb.ObjectClass())
	k.DefineMethodV("twice", func(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
		return mrb.FixnumValue(21 * 2)
	}, oruby.ArgsNone())
	k.DefineClassMethodV("cm", func(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
		return mrb.StrNew("cls")
	}, oruby.ArgsNone())
	k.DefineMethodV("boom", func(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
		return mrb.Raise(mrb.EArgumentError(), "boom")
	}, oruby.ArgsNone())
	k.DefineMethodV("panics", func(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
		panic("oops")
	}, oruby.ArgsNone())
	m := mrb.DefineModule("FuncVMod")
	m.DefineModuleFunctionV("mf", func(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
		return mrb.NilValue()
	}, oruby.ArgsNone())

	v, err := mrb.Eval(`[FuncVT.new.twice, FuncVT.cm, FuncVMod.mf,
	  (FuncVT.new.boom rescue $!.message), (FuncVT.new.panics rescue $!.message)]`)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.Inspect(v).String(); got != `[42, "cls", nil, "boom", "oops"]` {
		t.Fatalf("got %s", got)
	}
}

func BenchmarkFuncTvsV(b *testing.B) {
	for _, name := range []string{"T", "V"} {
		b.Run(name, func(b *testing.B) {
			mrb := oruby.MrbOpen()
			defer mrb.Close()
			if name == "T" {
				mrb.DefineGlobalFunction("gonoop", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue { return mrb.NilValue() }, 0)
			} else {
				mrb.ObjectClass().DefineMethodV("gonoop", func(mrb *oruby.MrbState, self oruby.Value) oruby.Value { return mrb.NilValue() }, 0)
			}
			p, err := mrb.Eval("proc { |n| i = 0; while i < n; gonoop; i += 1; end }")
			if err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			mrb.Funcall(p, mrb.Intern("call"), b.N)
		})
	}
}
