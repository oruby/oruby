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
	return mrb.registerObj(&r.RBasic)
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
