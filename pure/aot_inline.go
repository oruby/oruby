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

// AotModFix is a % b as AotAddFix, for b > 0.
func AotModFix(a, b Value) (Value, bool) {
	x, y := int64(a)>>1, int64(b)>>1
	if a&b&1 == 0 || y <= 0 {
		return 0, false
	}
	m := x % y
	return Value(m+m>>63&y)<<1 | 1, true
}

// Fixnum compares as an int64 as it is tagged.
func (v Value) AotTagged() int64 { return int64(v) }

// aotFloPair reports two Floats stored in the value itself (flonums).
func aotFloPair(a, b Value) bool { return (a|b)&3 == 2 && a&b&2 != 0 }

// AotAddNum, Sub, Mul and Div are the operators of two Fixnums (not Div) or
// two flonums; false sends the caller on: other operands, a result that is no
// Fixnum, or an operator that is redefined.
func (mrb *MrbState) AotAddNum(a, b Value) (Value, bool) {
	if v, ok := AotAddFix(a, b); ok {
		return v, !mrb.bopInt
	}
	if !aotFloPair(a, b) || mrb.bopRedefined {
		return 0, false
	}
	f := decodeFlonum(a) + decodeFlonum(b)
	if v, ok := encodeFlonum(f); ok {
		return v, true
	}
	return mrb.FloatValue(f), true
}

func (mrb *MrbState) AotSubNum(a, b Value) (Value, bool) {
	if v, ok := AotSubFix(a, b); ok {
		return v, !mrb.bopInt
	}
	if !aotFloPair(a, b) || mrb.bopRedefined {
		return 0, false
	}
	f := decodeFlonum(a) - decodeFlonum(b)
	if v, ok := encodeFlonum(f); ok {
		return v, true
	}
	return mrb.FloatValue(f), true
}

func (mrb *MrbState) AotMulNum(a, b Value) (Value, bool) {
	if v, ok := AotMulFix(a, b); ok {
		return v, !mrb.bopInt
	}
	if !aotFloPair(a, b) || mrb.bopRedefined {
		return 0, false
	}
	f := decodeFlonum(a) * decodeFlonum(b)
	if v, ok := encodeFlonum(f); ok {
		return v, true
	}
	return mrb.FloatValue(f), true
}

func (mrb *MrbState) AotDivNum(a, b Value) (Value, bool) {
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
func (o *RObject) AotIV(mrb *MrbState, ic *AotIC) (Value, bool) {
	if o.shapeID != ic.serial || o.shapeID == 0 {
		return 0, false
	}
	if o.extIdx == 0 {
		return o.slots[ic.mid&(objInlineCap-1)], true
	}
	return mrb.objIVExt[o.extIdx][ic.mid], true
}

// AotIVPut writes it; false for a heap value too, which needs the write barrier.
func (o *RObject) AotIVPut(mrb *MrbState, ic *AotIC, v Value) bool {
	if o.shapeID != ic.serial || o.shapeID == 0 || o.frozen || v&7 == 0 {
		return false
	}
	if o.extIdx == 0 {
		o.slots[ic.mid&(objInlineCap-1)] = v
	} else {
		mrb.objIVExt[o.extIdx][ic.mid] = v
	}
	return true
}

// aotIVFill makes ic answer AotIV and AotIVPut for objects like obj, from
// what the site's full cache learned.
func (mrb *MrbState) aotIVFill(ic *AotIC, obj Value, sym MrbSym) {
	o := mrb.AotSelfObj(obj)
	if c := &ic.ext.ivc; o.shapeID != 0 && c.shapeID == o.shapeID && c.name == sym && c.idx >= 0 {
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

// aotNoAry is AotAry of what is no Array: it has no elements.
var aotNoAry = &RArray{}

// AotAry is v for At.
func (mrb *MrbState) AotAry(v Value) *RArray {
	if v&0xff != Value(MrbTTArray)<<3 || uint16(v>>52) != mrb.stateID {
		return aotNoAry
	}
	return mrb.aryAt(uint32(v >> 8))
}

// At is a[key] for a plain Array, the builtin [] and a Fixnum key inside it.
func (a *RArray) At(mrb *MrbState, key Value) (Value, bool) {
	i := uint64(key) >> 1
	if i >= uint64(a.alen) || key&1 == 0 || a.classID != mrb.aryArefID {
		return 0, false
	}
	if a.bufIdx == 0 {
		return a.inline[i&(aryInlineCap-1)], true
	}
	return mrb.aryBufs[a.bufIdx][i], true
}

// AotGetIdx is recv[key] of a plain Array or Hash whose [] is the builtin;
// false leaves it to a call.
func (mrb *MrbState) AotGetIdx(recv, key Value) (Value, bool) {
	switch recv & 0xff {
	case Value(MrbTTArray) << 3:
		if key&1 == 0 || !mrb.arefOK(AotIdxAryAref, &mrb.aryArefID, recv) {
			return 0, false
		}
		return aryEntry(recv.ary().slice(), int(key.Int())), true
	case Value(MrbTTHash) << 3:
		if !mrb.arefOK(AotIdxHashAref, &mrb.hashArefID, recv) {
			return 0, false
		}
		return mrb.AotHashGet(recv, key), true
	}
	return 0, false
}

// arefOK is AotIdxOK, which *id saves the lookup.
func (mrb *MrbState) arefOK(slot AotIdxSlot, id *uint32, recv Value) bool {
	cid := mrb.classIDInline(recv)
	if cid != 0 && cid == *id {
		return true
	}
	if !mrb.AotIdxOK(slot, recv) {
		return false
	}
	*id = cid
	return true
}

// AotAttr reads the attribute site ic is for when o has the class, unchanged,
// and the shape the site last saw (AotAttr0IC, which the caller goes on to).
func (o *RObject) AotAttr(mrb *MrbState, ic *AotIC) (Value, bool) {
	c := ic.cls
	if o.shapeID != ic.attrShape || o.shapeID == 0 || c == nil || o.classID != uint32(c.val>>8) || c.serial != ic.serial {
		return 0, false
	}
	if o.extIdx == 0 {
		return o.slots[ic.attrIdx&(objInlineCap-1)], true
	}
	return mrb.objIVExt[o.extIdx][ic.attrIdx], true
}
