// RBasic, the object header, and instance variables.
// Port of: include/mruby/object.h, src/variable.c (iv part)

package pure

// RBasic is the header every heap object starts with (MRB_OBJECT_HEADER).
// Unlike mruby there is no gc color or next pointer: objects are ordinary Go
// allocations and the Go collector reclaims them. Every object can carry
// instance variables (mruby keeps those of non-RObject types in a side
// table, giv).
type RBasic struct {
	c      *RClass
	tt     Type
	frozen bool
	flags  uint32
	iv     *ivTable
}

// Class returns the object's class (the singleton class, if it has one).
func (b *RBasic) Class() *RClass { return b.c }

// Frozen reports the frozen flag.
func (b *RBasic) Frozen() bool { return b.frozen }

// ivTable is an object's instance variables (and, for a class, its
// constants and class variables), in insertion order.
type ivTable struct {
	keys []MrbSym
	vals []Value
}

func (t *ivTable) get(k MrbSym) (Value, bool) {
	if t == nil {
		return nilValue, false
	}
	for i, x := range t.keys {
		if x == k {
			return t.vals[i], true
		}
	}
	return nilValue, false
}

func (t *ivTable) set(k MrbSym, v Value) {
	for i, x := range t.keys {
		if x == k {
			t.vals[i] = v
			return
		}
	}
	t.keys = append(t.keys, k)
	t.vals = append(t.vals, v)
}

func (t *ivTable) del(k MrbSym) (Value, bool) {
	if t == nil {
		return nilValue, false
	}
	for i, x := range t.keys {
		if x == k {
			v := t.vals[i]
			t.keys = append(t.keys[:i], t.keys[i+1:]...)
			t.vals = append(t.vals[:i], t.vals[i+1:]...)
			return v, true
		}
	}
	return nilValue, false
}

func (mrb *MrbState) ivSetBasic(o *RBasic, k MrbSym, v Value) {
	if o.iv == nil {
		o.iv = &ivTable{}
	}
	o.iv.set(k, v)
}

// IVGet reads an instance variable (mrb_iv_get); nil when unset or v is
// an immediate.
func (mrb *MrbState) IVGet(v Value, k MrbSym) Value {
	b := v.basic()
	if b == nil {
		return nilValue
	}
	x, _ := b.iv.get(k)
	return x
}

// IVSet writes an instance variable (mrb_iv_set).
func (mrb *MrbState) IVSet(v Value, k MrbSym, x Value) error {
	b := v.basic()
	if b == nil {
		return mrb.errorf(mrb.argumentError, "can't set instance variable on %s", mrb.inspectString(v))
	}
	if b.frozen {
		return mrb.frozenErr(v)
	}
	mrb.ivSetBasic(b, k, x)
	return nil
}

// IVDefined reports whether k is set on v.
func (mrb *MrbState) IVDefined(v Value, k MrbSym) bool {
	b := v.basic()
	if b == nil {
		return false
	}
	_, ok := b.iv.get(k)
	return ok
}
