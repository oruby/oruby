// The Math module.
// Port of: mrbgems/mruby-math/src/math.c

package pure

import "math"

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
		x, ok := mathArgFloat(mrb, a[0])
		if !ok {
			return nilValue
		}
		if x < 0 {
			return mathDomainError(mrb, "log")
		}
		if len(a) == 1 {
			return FloatValue(math.Log(x))
		}
		base, ok := mathArgFloat(mrb, a[1])
		if !ok {
			return nilValue
		}
		if base < 0 {
			return mathDomainError(mrb, "log")
		}
		return FloatValue(math.Log(x) / math.Log(base))
	}, ArgsArg(1, 1))
	regDom1("log2", func(x float64) bool { return x < 0 }, math.Log2)
	regDom1("log10", func(x float64) bool { return x < 0 }, math.Log10)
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

func mathArgFloat(mrb *MrbState, v Value) (float64, bool) {
	switch v.Type() {
	case MrbTTFloat, MrbTTInteger, MrbTTBigInt:
		return numToF(v), true
	}
	f, err := mrb.convertType(v, MrbTTFloat, "Float", "to_f")
	if err != nil {
		mrb.RaiseError(err)
		return 0, false
	}
	return f.Float(), true
}

func mathDomainError(mrb *MrbState, fn string) Value {
	return mrb.Raisef(mrb.mathDomainError, "Numerical argument is out of domain - %s", fn)
}
