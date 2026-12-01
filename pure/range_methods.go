// Ruby methods of Range.
// Port of: src/range.c, mrbgems/mruby-range-ext

package pure

func (mrb *MrbState) initRange() {
	rc := mrb.rangeClass
	mrb.DefineMethodV(rc, "first", func(mrb *MrbState, self Value) Value { return self.rng().beg }, ArgsNone())
	mrb.DefineMethodV(rc, "begin", func(mrb *MrbState, self Value) Value { return self.rng().beg }, ArgsNone())
	mrb.DefineMethodV(rc, "last", func(mrb *MrbState, self Value) Value { return self.rng().end }, ArgsNone())
	mrb.DefineMethodV(rc, "end", func(mrb *MrbState, self Value) Value { return self.rng().end }, ArgsNone())
	mrb.DefineMethodV(rc, "exclude_end?", func(mrb *MrbState, self Value) Value { return BoolValue(self.rng().excl) }, ArgsNone())
	mrb.DefineMethodV(rc, "each", func(mrb *MrbState, self Value) Value {
		r := self.rng()
		blk := mrb.GetArgsBlock()
		if r.beg.tt != MrbTTInteger || (r.end.tt != MrbTTInteger && !r.end.IsNil()) {
			return mrb.Raise(mrb.notImpError, "Range#each over non-Integer is not ported yet")
		}
		end := r.end.Int()
		if r.excl {
			end--
		}
		for i := r.beg.Int(); r.end.IsNil() || i <= end; i++ {
			if _, ok := mrb.yieldOrRaise(blk, IntValue(i)); !ok {
				return nilValue
			}
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(rc, "to_a", func(mrb *MrbState, self Value) Value {
		r := self.rng()
		end := r.end.Int()
		if r.excl {
			end--
		}
		var out []Value
		for i := r.beg.Int(); i <= end; i++ {
			out = append(out, IntValue(i))
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(rc, "include?", rangeInclude, ArgsReq(1))
	mrb.DefineMethodV(rc, "===", rangeInclude, ArgsReq(1))
	inspect := func(mrb *MrbState, self Value) Value {
		r := self.rng()
		dots := ".."
		if r.excl {
			dots = "..."
		}
		b, e := "", ""
		if !r.beg.IsNil() {
			b = mrb.inspectString(r.beg)
		}
		if !r.end.IsNil() {
			e = mrb.inspectString(r.end)
		}
		return mrb.StrNew(b + dots + e)
	}
	mrb.DefineMethodV(rc, "inspect", inspect, ArgsNone())
	mrb.DefineMethodV(rc, "to_s", inspect, ArgsNone())
}

func rangeInclude(mrb *MrbState, self Value) Value {
	r := self.rng()
	v := mrb.GetArgsFirst()
	lo, err := mrb.Funcall(r.beg, "<=", v)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if !lo.Truthy() {
		return falseValue
	}
	if r.end.IsNil() {
		return trueValue
	}
	op := "<="
	if r.excl {
		op = "<"
	}
	hi, err := mrb.Funcall(v, op, r.end)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return BoolValue(hi.Truthy())
}
