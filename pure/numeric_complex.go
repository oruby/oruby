// Numeric's side of the complex-number protocol: a real number as a Complex
// with no imaginary part (abs2, arg, conj, real, imag, rect, polar, real?).
// Complex#i and #to_c need a Complex class and are not here.
// Port of: complex.c (numeric_abs2, numeric_arg, numeric_rect, numeric_polar,
// float_arg, ...) of MRI 4.1.

package pure

import (
	"math"
)

func (mrb *MrbState) initNumericComplex() {
	nc := mrb.numericClass
	self := func(mrb *MrbState, self Value) Value { return self }
	zero := func(mrb *MrbState, self Value) Value { return IntValue(0) }
	abs2 := func(mrb *MrbState, self Value) Value {
		v, err := mrb.Funcall(self, "*", self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	// numeric_arg: 0 unless negative, else pi; float_arg: NaN is itself, and
	// the sign bit decides (-0.0.arg is pi)
	arg := func(mrb *MrbState, self Value) (Value, error) {
		if self.Type() == MrbTTFloat {
			f := self.Float()
			switch {
			case math.IsNaN(f):
				return self, nil
			case math.Signbit(f):
				return FloatValue(math.Pi), nil
			}
			return IntValue(0), nil
		}
		neg, err := mrb.Funcall(self, "negative?")
		if err != nil {
			return nilValue, err
		}
		if neg.Truthy() {
			return FloatValue(math.Pi), nil
		}
		return IntValue(0), nil
	}
	argM := func(mrb *MrbState, self Value) Value {
		v, err := arg(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	rect := func(mrb *MrbState, self Value) Value {
		return mrb.aryValue([]Value{self, IntValue(0)})
	}
	polar := func(mrb *MrbState, self Value) Value {
		abs, err := mrb.Funcall(self, "abs")
		if err != nil {
			return mrb.RaiseError(err)
		}
		a, err := arg(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.aryValue([]Value{abs, a})
	}
	for _, name := range []string{"conj", "conjugate", "real"} {
		mrb.DefineMethodV(nc, name, self, ArgsNone())
	}
	for _, name := range []string{"imag", "imaginary"} {
		mrb.DefineMethodV(nc, name, zero, ArgsNone())
	}
	for _, name := range []string{"arg", "angle", "phase"} {
		mrb.DefineMethodV(nc, name, argM, ArgsNone())
	}
	for _, name := range []string{"rect", "rectangular"} {
		mrb.DefineMethodV(nc, name, rect, ArgsNone())
	}
	mrb.DefineMethodV(nc, "abs2", abs2, ArgsNone())
	mrb.DefineMethodV(nc, "polar", polar, ArgsNone())
	mrb.DefineMethodV(nc, "real?", func(mrb *MrbState, self Value) Value { return TrueValue() }, ArgsNone())
}
