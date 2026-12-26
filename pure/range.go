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

// rangeSpan is where Range r starts in a sequence of n elements and how many
// it covers, which may reach past the end; ok is false when it starts before
// the first. Port of: range.c (rb_range_beg_len with err 1) of MRI 4.1.
func (mrb *MrbState) rangeSpan(v Value, n int64) (beg, length int64, ok bool, err error) {
	r := v.rng()
	bound := func(x Value, none int64) (int64, error) {
		if x.IsNil() {
			return none, nil
		}
		iv, err := mrb.convertType(x, MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return 0, err
		}
		if !iv.IsInt() {
			return 0, mrb.errorf(mrb.rangeError, "bignum too big to convert into 'long'")
		}
		return iv.Int(), nil
	}
	if beg, err = bound(r.beg, 0); err != nil {
		return 0, 0, false, err
	}
	end, err := bound(r.end, -1)
	if err != nil {
		return 0, 0, false, err
	}
	if beg < 0 {
		if beg += n; beg < 0 {
			return 0, 0, false, nil
		}
	}
	if end < 0 {
		end += n
	}
	if !r.excl || r.end.IsNil() {
		end++
	}
	return beg, max(end-beg, 0), true, nil
}
