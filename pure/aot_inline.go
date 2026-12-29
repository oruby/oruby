// What compiled code does itself instead of calling the runtime: Integer
// arithmetic on tagged values and instance variables of self. Each function
// here fits Go's inlining budget (TestAotInlinable), which is why they are
// split the way they are.

package pure

import "math/bits"

// AotFixes reports that a and b are both Fixnums.
func AotFixes(a, b Value) bool { return a&b&1 != 0 }

// AotAddFix is a + b of two Fixnums as they are tagged; false when they are
// not, or the sum is none.
func AotAddFix(a, b Value) (Value, bool) {
	s := a + b - 1
	return s, a&b&1 != 0 && int64((a^s)&(b^1^s)) >= 0
}

// AotSubFix is a - b as AotAddFix.
func AotSubFix(a, b Value) (Value, bool) {
	s := a - b + 1
	return s, a&b&1 != 0 && int64((a^b)&(a^s)) >= 0
}

// AotMulFix is a * b as AotAddFix.
func AotMulFix(a, b Value) (Value, bool) {
	x, y := int64(a)>>1, int64(b-1)
	hi, lo := bits.Mul64(uint64(x), uint64(y))
	hi -= uint64(x>>63)&uint64(y) + uint64(y>>63)&uint64(x) // signed
	return Value(lo) | 1, a&b&1 != 0 && int64(hi) == int64(lo)>>63
}

// Fixnum compares as an int64 as it is tagged.
func (v Value) AotTagged() int64 { return int64(v) }

// aotFloPair reports two Floats stored in the value itself (flonums).
func aotFloPair(a, b Value) bool { return (a|b)&3 == 2 && a&b&2 != 0 }

// AotFloAdd, Sub, Mul and Div are the operators of two flonums; false sends
// the caller on (other operands, or Float's operator is redefined).
func (mrb *MrbState) AotFloAdd(a, b Value) (Value, bool) {
	if !aotFloPair(a, b) || mrb.bopRedefined {
		return 0, false
	}
	f := decodeFlonum(a) + decodeFlonum(b)
	if v, ok := encodeFlonum(f); ok {
		return v, true
	}
	return mrb.FloatValue(f), true
}

func (mrb *MrbState) AotFloSub(a, b Value) (Value, bool) {
	if !aotFloPair(a, b) || mrb.bopRedefined {
		return 0, false
	}
	f := decodeFlonum(a) - decodeFlonum(b)
	if v, ok := encodeFlonum(f); ok {
		return v, true
	}
	return mrb.FloatValue(f), true
}

func (mrb *MrbState) AotFloMul(a, b Value) (Value, bool) {
	if !aotFloPair(a, b) || mrb.bopRedefined {
		return 0, false
	}
	f := decodeFlonum(a) * decodeFlonum(b)
	if v, ok := encodeFlonum(f); ok {
		return v, true
	}
	return mrb.FloatValue(f), true
}

func (mrb *MrbState) AotFloDiv(a, b Value) (Value, bool) {
	if !aotFloPair(a, b) || mrb.bopRedefined {
		return 0, false
	}
	f := decodeFlonum(a) / decodeFlonum(b)
	if v, ok := encodeFlonum(f); ok {
		return v, true
	}
	return mrb.FloatValue(f), true
}

// aotNoObj is AotSelfObj of what is no plain object. No site's cache has its
// shape.
var aotNoObj = &RObject{}

// AotSelfObj is self for AotIV and AotIVPut, looked up once per method:
// objects do not move, and self lives as long as the method runs.
func (mrb *MrbState) AotSelfObj(self Value) *RObject {
	if self == 0 || self&0xff != Value(MrbTTObject)<<3 || uint16(self>>52) != mrb.stateID {
		return aotNoObj
	}
	return mrb.objAt(uint32(self >> 8))
}

// An instance variable's site has no method: serial and mid of its AotIC
// hold the shape it last saw and the variable's inline slot (aotIVFill).

// AotIV reads the variable of site ic when o has the shape the site last saw.
func (o *RObject) AotIV(ic *AotIC) (Value, bool) {
	return o.slots[ic.mid&(objInlineCap-1)], o.shapeID == ic.serial && ic.serial != 0 && o.extIdx == 0
}

// AotIVPut writes it; false for a heap value too, which needs the write barrier.
func (o *RObject) AotIVPut(ic *AotIC, v Value) bool {
	if o.shapeID != ic.serial || ic.serial == 0 || o.extIdx != 0 || o.frozen || v&7 == 0 {
		return false
	}
	o.slots[ic.mid&(objInlineCap-1)] = v
	return true
}

// aotIVFill makes ic answer AotIV and AotIVPut for objects like obj, from
// what the site's full cache learned.
func (mrb *MrbState) aotIVFill(ic *AotIC, obj Value, sym MrbSym) {
	o := mrb.AotSelfObj(obj)
	if c := &ic.ext.ivc; o.shapeID != 0 && c.shapeID == o.shapeID && c.name == sym && uint32(c.idx) < objInlineCap {
		ic.serial, ic.mid = o.shapeID, MrbSym(c.idx)
	}
}

// AotIVMiss is AotIVGetIC after AotIV said no.
func (mrb *MrbState) AotIVMiss(obj Value, sym MrbSym, ic *AotIC) Value {
	v := mrb.getIV(&ic.ensureExt().ivc, obj, sym)
	mrb.aotIVFill(ic, obj, sym)
	return v
}

// AotIVPutMiss is AotIVSetFastIC after AotIVPut said no.
func (mrb *MrbState) AotIVPutMiss(obj Value, sym MrbSym, v Value, ic *AotIC) bool {
	ok := mrb.AotIVSetFastIC(obj, sym, v, ic)
	if ok && ic.ext != nil {
		mrb.aotIVFill(ic, obj, sym)
	}
	return ok
}
