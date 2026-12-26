// RRange.
// Port of: src/range.c, include/mruby/range.h

package pure

// RRange is a Range (struct RRange).
type RRange struct {
	RBasic
	beg, end Value
	excl     bool
}

// RangeNew makes a Range (mrb_range_new).
func (mrb *MrbState) RangeNew(beg, end Value, excl bool) Value {
	r := &RRange{beg: beg, end: end, excl: excl}
	r.tt = MrbTTRange
	r.setClass(mrb.rangeClass)
	r.frozen = true // Range literals and Range.new; not a subclass's
	return mrb.registerObj(&r.RBasic)
}

// rangeCheck is range_init's test: ends that do not compare make no Range.
func (mrb *MrbState) rangeCheck(beg, end Value) error {
	if beg.IsInt() && end.IsInt() || beg.IsNil() || end.IsNil() ||
		beg.Type() == MrbTTString && end.Type() == MrbTTString {
		return nil
	}
	v, err := mrb.FuncallArgv(beg, mrb.sym.cmp, []Value{end}, nil)
	if err == nil && v.IsNil() {
		err = mrb.errorf(mrb.argumentError, "bad value for range")
	}
	return err
}

func (r *RRange) Begin() Value    { return r.beg }
func (r *RRange) End() Value      { return r.end }
func (r *RRange) Exclusive() bool { return r.excl }

func (mrb *MrbState) MrbRangePtr(v Value) (*RRange, error) {
	if v.Type() != MrbTTRange {
		return nil, ETypeError("not a Range")
	}
	return v.rng(), nil
}
