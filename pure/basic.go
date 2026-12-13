// RBasic, the object header, and instance variables.
// Port of: include/mruby/object.h, src/variable.c (iv part; the table is in shape.go)

package pure

// RBasic is the header every heap object starts with (MRB_OBJECT_HEADER).
// Unlike mruby there is no gc color or next pointer: objects are ordinary Go
// allocations and the Go collector reclaims them. Every object can carry
// instance variables (mruby keeps those of non-RObject types in a side
// table, giv).
type RBasic struct {
	c      *RClass
	val    Value
	tt     Type
	frozen bool
	hasID  bool // object_id assigned (MrbState.objectIDs; in the padding)
	flags  uint32
	iv     *ivTable
}

// Class returns the object's class (the singleton class, if it has one).
func (b *RBasic) Class() *RClass { return b.c }

// Frozen reports the frozen flag.
func (b *RBasic) Frozen() bool { return b.frozen }

// ObjFrozen reports whether v is frozen (immediates are always frozen).
func ObjFrozen(v Value) bool {
	if v.Type() < MrbTTObject {
		return true
	}
	return v.basic().frozen
}

// ObjSetFrozen sets the frozen flag on a heap object.
func ObjSetFrozen(v Value, frozen bool) {
	if v.Type() >= MrbTTObject {
		v.basic().frozen = frozen
	}
}

// CheckFrozen returns a FrozenError if v is frozen.
func (mrb *MrbState) CheckFrozen(v Value) error {
	if b := v.basic(); b != nil && b.frozen {
		return mrb.errorf(mrb.frozenError, "can't modify frozen %s", mrb.ClassName(mrb.ClassOf(v)))
	}
	return nil
}

func (mrb *MrbState) ObjFreeze(v Value) Value {
	return v.Freeze()
}

func (mrb *MrbState) ivSetBasic(o *RBasic, k MrbSym, v Value) {
	if o.iv == nil {
		o.iv = &ivTable{}
	}
	o.iv.set(mrb, k, v)
	mrb.wb(o, v)
	if (o.tt == MrbTTClass || o.tt == MrbTTModule || o.tt == MrbTTSClass) && isConstName(mrb.Name(k)) {
		mrb.constSerial++
	}
	// the next instance of the class gets room for this many up front
	if o.tt == MrbTTObject && o.c != nil && len(o.iv.vals) > int(o.c.ivHint) {
		o.c.ivHint = uint16(len(o.iv.vals))
	}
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

func (mrb *MrbState) GetIV(v Value, name string) Value {
	return mrb.IVGet(v, mrb.Intern(name))
}

func (mrb *MrbState) SetIV(v Value, name string, x Value) error {
	return mrb.IVSet(v, mrb.Intern(name), x)
}

// IVForEach iterates over v's instance variables in insertion order.
func (mrb *MrbState) IVForEach(v Value, fn func(MrbSym, Value) bool) {
	b := v.basic()
	if b == nil || b.iv == nil || b.iv.shape == nil || b.iv.shape.n == 0 {
		return
	}
	n := b.iv.shape.n
	keys := make([]MrbSym, n)
	for s := b.iv.shape; s != nil && s.n > 0; s = s.parent {
		keys[s.n-1] = s.key
	}
	for i := 0; i < n && i < len(b.iv.vals); i++ {
		if !fn(keys[i], b.iv.vals[i]) {
			return
		}
	}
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
	if b.tt == MrbTTRange {
		switch mrb.Name(k) {
		case "begin":
			v.rng().beg = x
			return nil
		case "end":
			v.rng().end = x
			return nil
		case "excl":
			v.rng().excl = x.Truthy()
			return nil
		}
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

// isConstName reports whether a name is a constant's (starts uppercase).
func isConstName(s string) bool { return s != "" && s[0] >= 'A' && s[0] <= 'Z' }
