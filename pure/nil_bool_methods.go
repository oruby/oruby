// Ruby methods of NilClass, TrueClass and FalseClass.
// Port of: src/object.c

package pure

func (mrb *MrbState) initNilTrueFalse() {
	nc := mrb.nilClass
	mrb.DefineMethodV(nc, "to_s", func(mrb *MrbState, self Value) Value { return mrb.StrNew("") }, ArgsNone())
	mrb.DefineMethodV(nc, "inspect", func(mrb *MrbState, self Value) Value { return mrb.StrNew("nil") }, ArgsNone())
	mrb.DefineMethodV(nc, "to_a", func(mrb *MrbState, self Value) Value { return mrb.AryNew() }, ArgsNone())
	mrb.DefineMethodV(nc, "to_i", func(mrb *MrbState, self Value) Value { return IntValue(0) }, ArgsNone())
	mrb.DefineMethodV(nc, "to_f", func(mrb *MrbState, self Value) Value { return mrb.FloatValue(0) }, ArgsNone())
	mrb.DefineMethodV(nc, "to_h", func(mrb *MrbState, self Value) Value { return mrb.HashNew() }, ArgsNone())
	mrb.DefineMethodV(nc, "=~", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsReq(1))
	// to_r and rationalize: zero as Kernel#Rational makes it (no to_c: pure's
	// Complex is a bare class)
	zeroOf := func(fn string) MrbFuncV {
		return func(mrb *MrbState, self Value) Value {
			v, err := mrb.Funcall(mrb.topSelf, fn, IntValue(0))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
	}
	mrb.DefineMethodV(nc, "to_r", zeroOf("Rational"), ArgsNone())
	mrb.DefineMethodV(nc, "rationalize", zeroOf("Rational"), ArgsOpt(1))
	mrb.DefineMethodV(nc, "&", func(mrb *MrbState, self Value) Value { return falseValue }, ArgsReq(1))
	mrb.DefineMethodV(nc, "|", func(mrb *MrbState, self Value) Value { return BoolValue(mrb.GetArgsFirst().Truthy()) }, ArgsReq(1))
	mrb.DefineMethodV(nc, "^", func(mrb *MrbState, self Value) Value { return BoolValue(mrb.GetArgsFirst().Truthy()) }, ArgsReq(1))
	mrb.DefineMethodV(nc, "!~", func(mrb *MrbState, self Value) Value { return trueValue }, ArgsReq(1))
	tc := mrb.trueClass
	mrb.DefineMethodV(tc, "to_s", func(mrb *MrbState, self Value) Value { return mrb.StrNew("true") }, ArgsNone())
	mrb.DefineMethodV(tc, "inspect", func(mrb *MrbState, self Value) Value { return mrb.StrNew("true") }, ArgsNone())
	mrb.DefineMethodV(tc, "&", func(mrb *MrbState, self Value) Value { return BoolValue(mrb.GetArgsFirst().Truthy()) }, ArgsReq(1))
	mrb.DefineMethodV(tc, "|", func(mrb *MrbState, self Value) Value { return trueValue }, ArgsReq(1))
	mrb.DefineMethodV(tc, "^", func(mrb *MrbState, self Value) Value { return BoolValue(!mrb.GetArgsFirst().Truthy()) }, ArgsReq(1))
	fc := mrb.falseClass
	mrb.DefineMethodV(fc, "to_s", func(mrb *MrbState, self Value) Value { return mrb.StrNew("false") }, ArgsNone())
	mrb.DefineMethodV(fc, "inspect", func(mrb *MrbState, self Value) Value { return mrb.StrNew("false") }, ArgsNone())
	mrb.DefineMethodV(fc, "&", func(mrb *MrbState, self Value) Value { return falseValue }, ArgsReq(1))
	mrb.DefineMethodV(fc, "|", func(mrb *MrbState, self Value) Value { return BoolValue(mrb.GetArgsFirst().Truthy()) }, ArgsReq(1))
	mrb.DefineMethodV(fc, "^", func(mrb *MrbState, self Value) Value { return BoolValue(mrb.GetArgsFirst().Truthy()) }, ArgsReq(1))

}
