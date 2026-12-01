// RArray.
// Port of: src/array.c, include/mruby/array.h

package pure

// RArray is an Array (struct RArray).
type RArray struct {
	RBasic
	a []Value
}

func (a *RArray) Value() Value { return objValue(&a.RBasic) }

// AryNew makes an empty Array (mrb_ary_new).
func (mrb *MrbState) AryNew() Value { return mrb.aryValue(nil) }

// AryNewFrom makes an Array of a copy of vals (mrb_ary_new_from_values).
func (mrb *MrbState) AryNewFrom(vals []Value) Value {
	return mrb.aryValue(append([]Value(nil), vals...))
}

func (mrb *MrbState) aryValue(a []Value) Value {
	r := &RArray{a: a}
	r.tt, r.c = MrbTTArray, mrb.arrayClass
	return r.Value()
}

// AryPush appends v (mrb_ary_push).
func (mrb *MrbState) AryPush(ary, v Value) {
	a := ary.ary()
	a.a = append(a.a, v)
}

func aryEntry(a []Value, i int) Value {
	if i < 0 {
		i += len(a)
	}
	if i < 0 || i >= len(a) {
		return nilValue
	}
	return a[i]
}

func (mrb *MrbState) arySet(a *RArray, i int, v Value) {
	if i >= len(a.a) {
		if i < cap(a.a) {
			n := len(a.a)
			a.a = a.a[:i+1]
			clear(a.a[n:i])
		} else {
			na := make([]Value, i+1, (i+1)*3/2+4)
			copy(na, a.a)
			a.a = na
		}
	}
	a.a[i] = v
}

// splat converts v for `*v` (OP_ARYSPLAT): an Array copy, the result of
// #to_a, or [v].
func (mrb *MrbState) splat(v Value) (Value, error) {
	if v.tt == MrbTTArray {
		return mrb.AryNewFrom(v.ary().a), nil
	}
	if v.IsNil() {
		return mrb.AryNew(), nil
	}
	if mrb.RespondTo(v, mrb.Intern("to_a")) {
		r, err := mrb.Funcall(v, "to_a")
		if err != nil {
			return nilValue, err
		}
		if r.tt == MrbTTArray {
			return mrb.AryNewFrom(r.ary().a), nil
		}
		if !r.IsNil() {
			return nilValue, mrb.errorf(mrb.typeError, "can't convert %s to Array", mrb.ClassName(mrb.ObjClass(v)))
		}
	}
	return mrb.AryNewFrom([]Value{v}), nil
}
