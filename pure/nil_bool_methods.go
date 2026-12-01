// Ruby methods of NilClass, TrueClass and FalseClass.
// Port of: src/object.c

package pure

func (mrb *MrbState) initNilTrueFalse() {
	nc := mrb.nilClass
	mrb.DefineMethodV(nc, "to_s", func(mrb *MrbState, self Value) Value { return mrb.StrNew("") }, ArgsNone())
	mrb.DefineMethodV(nc, "inspect", func(mrb *MrbState, self Value) Value { return mrb.StrNew("nil") }, ArgsNone())
	mrb.DefineMethodV(nc, "to_a", func(mrb *MrbState, self Value) Value { return mrb.AryNew() }, ArgsNone())
	mrb.DefineMethodV(nc, "to_i", func(mrb *MrbState, self Value) Value { return IntValue(0) }, ArgsNone())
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
