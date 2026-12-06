// Ruby methods of Range.
// Port of: src/range.c, mrbgems/mruby-range-ext

package pure

import "math"

func (mrb *MrbState) initRange() {
	rc := mrb.rangeClass
	mrb.DefineClassMethodV(rc, "new", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		excl := len(a) > 2 && a[2].Truthy()
		return mrb.RangeNew(a[0], a[1], excl)
	}, ArgsArg(2, 1))
	mrb.DefineMethodV(rc, "initialize", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if self.Type() == MrbTTRange {
			r := self.rng()
			r.beg = a[0]
			r.end = a[1]
			r.excl = len(a) > 2 && a[2].Truthy()
		}
		return self
	}, ArgsArg(2, 1))
	mrb.DefineMethodV(rc, "first", func(mrb *MrbState, self Value) Value { return self.rng().beg }, ArgsNone())
	mrb.DefineMethodV(rc, "begin", func(mrb *MrbState, self Value) Value { return self.rng().beg }, ArgsNone())
	mrb.DefineMethodV(rc, "last", func(mrb *MrbState, self Value) Value { return self.rng().end }, ArgsNone())
	mrb.DefineMethodV(rc, "end", func(mrb *MrbState, self Value) Value { return self.rng().end }, ArgsNone())
	mrb.DefineMethodV(rc, "exclude_end?", func(mrb *MrbState, self Value) Value { return BoolValue(self.rng().excl) }, ArgsNone())
	rangeEq := func(mrb *MrbState, self Value) Value {
		other := mrb.GetArgsFirst()
		if other.Type() != MrbTTRange {
			return FalseValue()
		}
		a, b := self.rng(), other.rng()
		if a.excl != b.excl {
			return FalseValue()
		}
		eq1, err := mrb.Funcall(a.beg, "==", b.beg)
		if err != nil || !eq1.Truthy() {
			return FalseValue()
		}
		eq2, err := mrb.Funcall(a.end, "==", b.end)
		if err != nil || !eq2.Truthy() {
			return FalseValue()
		}
		return TrueValue()
	}
	mrb.DefineMethodV(rc, "==", rangeEq, ArgsReq(1))
	mrb.DefineMethodV(rc, "eql?", rangeEq, ArgsReq(1))
	mrb.DefineMethodV(rc, "each", func(mrb *MrbState, self Value) Value {
		r := self.rng()
		blk := mrb.iterBlock()
		if r.beg.Type() == MrbTTString && (r.end.IsNil() || r.end.Type() == MrbTTString) {
			cur := r.beg.String()
			end := ""
			if !r.end.IsNil() {
				end = r.end.String()
			}
			for {
				if !r.end.IsNil() {
					if len(cur) > len(end) {
						break
					}
					if len(cur) == len(end) {
						if r.excl && cur >= end {
							break
						}
						if !r.excl && cur > end {
							break
						}
					}
				}
				if _, ok := mrb.yieldOrRaise(blk, mrb.StrNew(cur)); !ok {
					return nilValue
				}
				if !r.end.IsNil() && cur == end {
					break
				}
				if len(cur) == 1 && cur[0] < 0xff {
					cur = string([]byte{cur[0] + 1})
				} else {
					v, err := mrb.Funcall(mrb.StrNew(cur), "succ")
					if err != nil {
						return mrb.RaiseError(err)
					}
					cur = v.String()
				}
			}
			return self
		}
		if !r.beg.IsInt() || (!r.end.IsInt() && !r.end.IsNil()) {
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
	mrb.DefineMethodV(rc, "include?", rangeInclude, ArgsReq(1))
	mrb.DefineMethodV(rc, "member?", rangeInclude, ArgsReq(1))
	mrb.DefineMethodV(rc, "cover?", rangeInclude, ArgsReq(1))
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
	mrb.DefineMethodV(rc, "__num_to_a", rangeNumToA, ArgsNone())
}

func rangeNumToA(mrb *MrbState, self Value) Value {
	r := self.rng()
	beg, end, excl := r.beg, r.end, r.excl
	if end.IsNil() {
		return mrb.Raise(mrb.rangeError, "cannot convert endless range to an array")
	}
	if beg.IsInt() {
		if end.IsFloat() {
			var f float64
			if excl {
				f = math.Ceil(end.Float())
			} else {
				f = math.Floor(end.Float())
			}
			const top = -float64(math.MinInt64)
			if f < float64(math.MinInt64) {
				return mrb.AryNew()
			}
			if excl && f == top {
				end = mrb.IntValue(math.MaxInt64)
				excl = false
			} else if f < top {
				end = mrb.IntValue(int64(f))
			} else {
				return mrb.Raise(mrb.rangeError, "integer range too long")
			}
		}
		if end.IsInt() {
			a, b := beg.Int(), end.Int()
			if a > b {
				return mrb.AryNew()
			}
			diff, ok := intAddSub(OpSUB, b, a)
			if !ok {
				return mrb.Raise(mrb.rangeError, "integer range too long")
			}
			if !excl {
				if diff == math.MaxInt64 {
					return mrb.Raise(mrb.rangeError, "integer range too long")
				}
				diff++
			}
			out := make([]Value, diff)
			for i := int64(0); i < diff; i++ {
				out[i] = IntValue(a + i)
			}
			return mrb.aryValue(out)
		}
	}
	return nilValue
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
