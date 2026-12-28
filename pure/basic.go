// RBasic, the object header, and instance variables.
// Port of: include/mruby/object.h, src/variable.c (iv part; the table is in shape.go)

package pure

import "unsafe"

// RBasic is the header every heap object starts with (MRB_OBJECT_HEADER).
// Unlike mruby there is no gc color or next pointer: objects are ordinary Go
// allocations and the Go collector reclaims them. RObject and RClass embed
// their own ivTable; non-RObject/RClass types store rare ivars in
// MrbState.genericIVs keyed by handle id (guarded by hasGenericIV).
type RBasic struct {
	val          Value
	classID      uint32
	flags        uint32
	tt           Type
	frozen       bool
	hasID        bool   // object_id assigned (MrbState.objectIDs; in the padding)
	hasGenericIV bool   // has entry in MrbState.genericIVs (non-RObject/RClass)
	ivLen        uint16 // live ivar count for RObject (in tail padding; sizeof(RBasic) stays 24)
}

func classIDOf(c *RClass) uint32 {
	if c == nil {
		return 0
	}
	return uint32(c.val >> 8)
}

func (b *RBasic) setClass(c *RClass) {
	b.classID = classIDOf(c)
}

func (mrb *MrbState) basicClass(b *RBasic) *RClass {
	if b == nil || b.classID == 0 {
		return nil
	}
	if int(b.classID) < len(mrb.objs) {
		if cb := mrb.objs[b.classID]; cb != nil {
			return (*RClass)(unsafe.Pointer(cb))
		}
	}
	return nil
}

// Class returns the object's class (the singleton class, if it has one).
func (b *RBasic) Class() *RClass {
	if b == nil || b.classID == 0 {
		return nil
	}
	sid := uint16(b.val >> 52)
	if sid == 0 {
		return nil
	}
	objs := stateObjs[sid]
	if int(b.classID) < len(objs) {
		if cb := objs[b.classID]; cb != nil {
			return (*RClass)(unsafe.Pointer(cb))
		}
	}
	return nil
}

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
	b := v.basic()
	if b == nil {
		return nil
	}
	if b.frozen {
		return mrb.frozenErr(v)
	}
	// the singleton class of a frozen object is frozen with it
	if b.tt == MrbTTSClass {
		if o := v.class().attached.basic(); o != nil && o.frozen {
			return mrb.frozenErr(v.class().attached)
		}
	}
	return nil
}

func (mrb *MrbState) ObjFreeze(v Value) Value {
	return v.Freeze()
}

func (mrb *MrbState) basicIV(b *RBasic) ivTable {
	if b == nil {
		return ivTable{}
	}
	switch b.tt {
	case MrbTTObject:
		o := (*RObject)(unsafe.Pointer(b))
		if o.shapeID == 0 {
			return ivTable{}
		}
		return ivTable{shape: shapeByID(o.shapeID), vals: mrb.objVals(o)}
	case MrbTTClass, MrbTTModule, MrbTTSClass, MrbTTIClass:
		if t := (*RClass)(unsafe.Pointer(b)).iv; t != nil {
			return *t
		}
		return ivTable{}
	}
	if !b.hasGenericIV || mrb.genericIVs == nil {
		return ivTable{}
	}
	if t := mrb.genericIVs[uint32(b.val>>8)]; t != nil {
		return *t
	}
	return ivTable{}
}

func (mrb *MrbState) basicIVDel(b *RBasic, k MrbSym) (Value, bool) {
	if b == nil {
		return nilValue, false
	}
	switch b.tt {
	case MrbTTObject:
		return mrb.objIVDel((*RObject)(unsafe.Pointer(b)), k)
	case MrbTTClass, MrbTTModule, MrbTTSClass, MrbTTIClass:
		return (*RClass)(unsafe.Pointer(b)).iv.del(mrb, k)
	}
	if !b.hasGenericIV || mrb.genericIVs == nil {
		return nilValue, false
	}
	return mrb.genericIVs[uint32(b.val>>8)].del(mrb, k)
}

func (mrb *MrbState) ensureBasicIV(b *RBasic) *ivTable {
	switch b.tt {
	case MrbTTClass, MrbTTModule, MrbTTSClass, MrbTTIClass:
		c := (*RClass)(unsafe.Pointer(b))
		if c.iv == nil {
			c.iv = &ivTable{}
		}
		return c.iv
	}
	if mrb.genericIVs == nil {
		mrb.genericIVs = make(map[uint32]*ivTable)
	}
	id := uint32(b.val >> 8)
	t := mrb.genericIVs[id]
	if t == nil {
		t = &ivTable{}
		mrb.genericIVs[id] = t
		b.hasGenericIV = true
	}
	return t
}

func (mrb *MrbState) setBasicIV(b *RBasic, t *ivTable) {
	switch b.tt {
	case MrbTTObject:
		mrb.objIVCopyFrom((*RObject)(unsafe.Pointer(b)), t)
	case MrbTTClass, MrbTTModule, MrbTTSClass, MrbTTIClass:
		(*RClass)(unsafe.Pointer(b)).iv = t
	default:
		id := uint32(b.val >> 8)
		if t == nil {
			if b.hasGenericIV && mrb.genericIVs != nil {
				delete(mrb.genericIVs, id)
				b.hasGenericIV = false
			}
			return
		}
		if mrb.genericIVs == nil {
			mrb.genericIVs = make(map[uint32]*ivTable)
		}
		mrb.genericIVs[id] = t
		b.hasGenericIV = true
	}
}

func (mrb *MrbState) ivSetBasic(o *RBasic, k MrbSym, v Value) {
	if o.tt == MrbTTObject {
		ro := (*RObject)(unsafe.Pointer(o))
		mrb.objIVSet(ro, k, v)
		mrb.wb(o, v)
		if cls := mrb.basicClass(o); cls != nil && ro.ivLen > cls.ivHint {
			cls.ivHint = ro.ivLen
		}
		return
	}
	t := mrb.ensureBasicIV(o)
	t.set(mrb, k, v)
	mrb.wb(o, v)
	if (o.tt == MrbTTClass || o.tt == MrbTTModule || o.tt == MrbTTSClass) && isConstName(mrb.Name(k)) {
		mrb.constSerial++
	}
}

// IVGet reads an instance variable (mrb_iv_get); nil when unset or v is
// an immediate.
func (mrb *MrbState) IVGet(v Value, k MrbSym) Value {
	b := v.basic()
	if b == nil {
		return nilValue
	}
	t := mrb.basicIV(b)
	x, _ := t.get(k)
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
	t := mrb.basicIV(b)
	if t.shape == nil || t.shape.n == 0 {
		return
	}
	n := t.shape.n
	keys := make([]MrbSym, n)
	for s := t.shape; s != nil && s.n > 0; s = s.parent {
		keys[s.n-1] = s.key
	}
	for i := 0; i < n && i < len(t.vals); i++ {
		if !fn(keys[i], t.vals[i]) {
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
	t := mrb.basicIV(b)
	_, ok := t.get(k)
	return ok
}

// isConstName reports whether a name is a constant's (starts uppercase).
func isConstName(s string) bool { return s != "" && s[0] >= 'A' && s[0] <= 'Z' }
