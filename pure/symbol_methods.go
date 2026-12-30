// Ruby methods of Symbol.
// Port of: src/symbol.c, mrbgems/mruby-symbol-ext

package pure

import (
	"strings"
	"unicode/utf8"
)

func (mrb *MrbState) initSymbol() {
	sy := mrb.symbolClass
	// Comparable supplies ordering methods. Symbol equality and case
	// equality compare identity without dispatching to <=>.
	mrb.DefineMethodRaw(sy, mrb.sym.eq, Method{Func: objEqual, Aspec: ArgsReq(1), special: methodObjEqual})
	mrb.DefineMethodRaw(sy, mrb.sym.eqq, Method{Func: objEqual, Aspec: ArgsReq(1), special: methodObjEqual})
	// MRI 4.1: to_s, id2name and name all return the same frozen String
	mrb.DefineMethodRaw(sy, mrb.sym.toS, Method{Func: func(mrb *MrbState, self Value) Value { return mrb.symString(self.Sym()) }, Aspec: ArgsNone(), special: methodSymName})
	mrb.DefineMethodRaw(sy, mrb.Intern("name"), Method{Func: func(mrb *MrbState, self Value) Value { return mrb.symString(self.Sym()) }, Aspec: ArgsNone(), special: methodSymName})
	mrb.DefineMethodRaw(sy, mrb.Intern("id2name"), Method{Func: func(mrb *MrbState, self Value) Value { return mrb.symString(self.Sym()) }, Aspec: ArgsNone(), special: methodSymName})
	mrb.DefineMethodV(sy, "inspect", func(mrb *MrbState, self Value) Value {
		return mrb.StrNew(symInspect(mrb.Name(self.Sym())))
	}, ArgsNone())
	mrb.DefineMethodV(sy, "to_sym", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	mrb.DefineMethodV(sy, "to_proc", func(mrb *MrbState, self Value) Value {
		if mrb.hasRefinements {
			i := mrb.c.ci
			if !mrb.frameless() {
				i--
			}
			if i >= 0 {
				return mrb.symbolProcIn(mrb.c.cis[i].refinementScope(), self.Sym()).Value()
			}
		}
		return mrb.symbolProc(self.Sym()).Value()
	}, ArgsNone())
	mrb.DefineMethodV(sy, "length", func(mrb *MrbState, self Value) Value {
		return IntValue(int64(utf8.RuneCountInString(mrb.Name(self.Sym()))))
	}, ArgsNone())
	mrb.DefineMethodV(sy, "size", func(mrb *MrbState, self Value) Value {
		return IntValue(int64(utf8.RuneCountInString(mrb.Name(self.Sym()))))
	}, ArgsNone())
	mrb.DefineMethodV(sy, "empty?", func(mrb *MrbState, self Value) Value { return BoolValue(len(mrb.Name(self.Sym())) == 0) }, ArgsNone())
	mrb.DefineMethodV(sy, "start_with?", func(mrb *MrbState, self Value) Value {
		s := mrb.Name(self.Sym())
		for _, a := range mrb.GetArgs() {
			if strings.HasPrefix(s, a.String()) {
				return trueValue
			}
		}
		return falseValue
	}, ArgsAny())
	mrb.DefineMethodV(sy, "end_with?", func(mrb *MrbState, self Value) Value {
		s := mrb.Name(self.Sym())
		for _, a := range mrb.GetArgs() {
			if strings.HasSuffix(s, a.String()) {
				return trueValue
			}
		}
		return falseValue
	}, ArgsAny())
	mrb.DefineMethodRaw(sy, mrb.Intern("<=>"), Method{Func: func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if !o.IsSym() {
			return nilValue
		}
		return IntValue(int64(strings.Compare(mrb.Name(self.Sym()), mrb.Name(o.Sym()))))
	}, Aspec: ArgsReq(1), special: methodBuiltinCmp})
	symFwdStr := func(mid string) MrbFuncV {
		return func(mrb *MrbState, self Value) Value {
			var blk *RProc
			if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
				blk = b.proc()
			}
			v, err := mrb.FuncallArgv(mrb.StrNew(mrb.Name(self.Sym())), mrb.Intern(mid), mrb.GetArgs(), blk)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
	}
	mrb.DefineMethodV(sy, "=~", symFwdStr("=~"), ArgsReq(1))
	mrb.DefineMethodV(sy, "match", symFwdStr("match"), ArgsArg(1, 1))
	mrb.DefineMethodV(sy, "match?", symFwdStr("match?"), ArgsArg(1, 1))
	mrb.DefineMethodV(sy, "[]", symFwdStr("[]"), ArgsArg(1, 1))
	mrb.DefineMethodV(sy, "slice", symFwdStr("slice"), ArgsArg(1, 1))
	symCase := func(mid string) MrbFuncV {
		return func(mrb *MrbState, self Value) Value {
			v, err := mrb.FuncallArgv(mrb.StrNew(mrb.Name(self.Sym())), mrb.Intern(mid), mrb.GetArgs(), nil)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return SymbolValue(mrb.InternBytes(v.str().bytes()))
		}
	}
	mrb.DefineMethodV(sy, "downcase", symCase("downcase"), ArgsAny())
	mrb.DefineMethodV(sy, "upcase", symCase("upcase"), ArgsAny())
	mrb.DefineMethodV(sy, "capitalize", symCase("capitalize"), ArgsAny())
	mrb.DefineMethodV(sy, "swapcase", symCase("swapcase"), ArgsAny())
}
