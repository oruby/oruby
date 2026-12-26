// The Math module.
// Port of: mrbgems/mruby-math/src/math.c

package pure

import (
	"math"
	"math/big"
)

func (mrb *MrbState) initMath() {
	mm := mrb.DefineModule("Math")
	mrb.mathDomainError = mrb.DefineClassUnder(mm, "DomainError", mrb.standardError)
	mrb.ConstSet(mm, mrb.Intern("PI"), FloatValue(math.Pi))
	mrb.ConstSet(mm, mrb.Intern("E"), FloatValue(math.E))

	reg1 := func(name string, fn func(float64) float64) {
		mrb.DefineModuleFunctionV(mm, name, func(mrb *MrbState, self Value) Value {
			x, ok := mathArgFloat(mrb, mrb.GetArgsFirst())
			if !ok {
				return nilValue
			}
			return FloatValue(fn(x))
		}, ArgsReq(1))
	}
	regDom1 := func(name string, bad func(float64) bool, fn func(float64) float64) {
		mrb.DefineModuleFunctionV(mm, name, func(mrb *MrbState, self Value) Value {
			x, ok := mathArgFloat(mrb, mrb.GetArgsFirst())
			if !ok {
				return nilValue
			}
			if bad(x) {
				return mathDomainError(mrb, name)
			}
			return FloatValue(fn(x))
		}, ArgsReq(1))
	}
	reg2 := func(name string, fn func(float64, float64) float64) {
		mrb.DefineModuleFunctionV(mm, name, func(mrb *MrbState, self Value) Value {
			a := mrb.GetArgs()
			x, ok := mathArgFloat(mrb, a[0])
			if !ok {
				return nilValue
			}
			y, ok := mathArgFloat(mrb, a[1])
			if !ok {
				return nilValue
			}
			return FloatValue(fn(x, y))
		}, ArgsReq(2))
	}

	reg1("sin", math.Sin)
	reg1("cos", math.Cos)
	reg1("tan", math.Tan)
	regDom1("asin", func(x float64) bool { return x < -1 || x > 1 }, math.Asin)
	regDom1("acos", func(x float64) bool { return x < -1 || x > 1 }, math.Acos)
	reg1("atan", math.Atan)
	reg2("atan2", math.Atan2)

	reg1("sinh", math.Sinh)
	reg1("cosh", math.Cosh)
	reg1("tanh", math.Tanh)
	reg1("asinh", math.Asinh)
	regDom1("acosh", func(x float64) bool { return x < 1 }, math.Acosh)
	regDom1("atanh", func(x float64) bool { return x < -1 || x > 1 }, math.Atanh)

	reg1("exp", math.Exp)
	reg1("expm1", math.Expm1)
	regDom1("log1p", func(x float64) bool { return x < -1 }, math.Log1p)
	mrb.DefineModuleFunctionV(mm, "log", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if len(a) == 1 {
			lv, ok := mathLogVal(mrb, a[0], "log", math.Log, math.Ln2)
			if !ok {
				return nilValue
			}
			return FloatValue(lv)
		}
		// by log2, as Ruby since 4.1: Math.log(1000, 10) is 3.0
		lv, ok := mathLogVal(mrb, a[0], "log", math.Log2, 1)
		if !ok {
			return nilValue
		}
		lb, ok := mathLogVal(mrb, a[1], "log", math.Log2, 1)
		if !ok {
			return nilValue
		}
		return FloatValue(lv / lb)
	}, ArgsArg(1, 1))
	mrb.DefineModuleFunctionV(mm, "log2", func(mrb *MrbState, self Value) Value {
		lv, ok := mathLogVal(mrb, mrb.GetArgsFirst(), "log2", math.Log2, 1)
		if !ok {
			return nilValue
		}
		return FloatValue(lv)
	}, ArgsReq(1))
	mrb.DefineModuleFunctionV(mm, "log10", func(mrb *MrbState, self Value) Value {
		lv, ok := mathLogVal(mrb, mrb.GetArgsFirst(), "log10", math.Log10, math.Ln2/math.Ln10)
		if !ok {
			return nilValue
		}
		return FloatValue(lv)
	}, ArgsReq(1))
	regDom1("sqrt", func(x float64) bool { return x < 0 }, math.Sqrt)
	reg1("cbrt", math.Cbrt)

	mrb.DefineModuleFunctionV(mm, "frexp", func(mrb *MrbState, self Value) Value {
		x, ok := mathArgFloat(mrb, mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		frac, exp := math.Frexp(x)
		return mrb.aryValue([]Value{FloatValue(frac), IntValue(int64(exp))})
	}, ArgsReq(1))
	mrb.DefineModuleFunctionV(mm, "ldexp", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		x, ok := mathArgFloat(mrb, a[0])
		if !ok {
			return nilValue
		}
		e, err := mrb.convertType(a[1], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			mrb.RaiseError(err)
			return nilValue
		}
		return FloatValue(math.Ldexp(x, int(e.Int())))
	}, ArgsReq(2))

	reg2("hypot", math.Hypot)
	reg1("erf", math.Erf)
	reg1("erfc", math.Erfc)
}

func mathLogVal(mrb *MrbState, v Value, name string, fn func(float64) float64, log2Scale float64) (float64, bool) {
	if v.Type() == MrbTTBigInt {
		b := v.bigint().b
		if b.Sign() < 0 {
			mathDomainError(mrb, name)
			return 0, false
		}
		if bl := b.BitLen(); bl > 1000 {
			shift := bl - 54
			mant := new(big.Int).Rsh(b, uint(shift))
			return fn(float64(mant.Uint64())) + float64(shift)*log2Scale, true
		}
	}
	x, ok := mathArgFloat(mrb, v)
	if !ok {
		return 0, false
	}
	if x < 0 {
		mathDomainError(mrb, name)
		return 0, false
	}
	return fn(x), true
}

func mathArgFloat(mrb *MrbState, v Value) (float64, bool) {
	switch v.Type() {
	case MrbTTFloat, MrbTTInteger, MrbTTBigInt:
		return numToF(v), true
	}
	if !mrb.ObjIsKindOf(v, mrb.numericClass) {
		mrb.Raisef(mrb.typeError, "can't convert %s into Float", mrb.typeNameForError(v))
		return 0, false
	}
	f, ok, err := mrb.CheckFuncall(v, mrb.Intern("to_f"))
	if err != nil {
		mrb.RaiseError(err)
		return 0, false
	}
	if !ok {
		mrb.Raisef(mrb.typeError, "can't convert %s into Float", mrb.ClassName(mrb.ObjClass(v)))
		return 0, false
	}
	if !f.IsFloat() {
		cname := mrb.ClassName(mrb.ObjClass(v))
		mrb.Raisef(mrb.typeError, "can't convert %s into Float (%s#to_f gives %s)",
			cname, cname, mrb.ClassName(mrb.ObjClass(f)))
		return 0, false
	}
	return f.Float(), true
}

func mathDomainError(mrb *MrbState, fn string) Value {
	return mrb.Raisef(mrb.mathDomainError, "Numerical argument is out of domain - %s", fn)
}
