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
	r.tt, r.c = MrbTTRange, mrb.rangeClass
	return objValue(&r.RBasic)
}
