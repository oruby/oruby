// Value and type tags.
// Port of: include/mruby/value.h, include/mruby/boxing_word.h

package pure

import (
	"fmt"
	"math"
	"unsafe"
)

// Type is a value's type tag (enum mrb_vtype). The order is mruby's and is
// checked against value.h by TestTypeOrderMatchesValueH.
type Type uint8

const (
	MrbTTFalse Type = iota
	MrbTTTrue
	MrbTTSymbol
	MrbTTUndef
	MrbTTFree
	MrbTTFloat
	MrbTTInteger
	MrbTTCptr
	MrbTTObject
	MrbTTClass
	MrbTTModule
	MrbTTSClass
	MrbTTHash
	MrbTTCData
	MrbTTException
	MrbTTIClass
	MrbTTProc
	MrbTTArray
	MrbTTString
	MrbTTRange
	MrbTTEnv
	MrbTTFiber
	MrbTTStruct
	MrbTTIStruct
	MrbTTBreak
	MrbTTComplex
	MrbTTRational
	MrbTTBigInt
	MrbTTBacktrace
	MrbTTSet
	MrbTTSVar
	MrbTTMaxDefine
)

// Value is an 8-byte pointer-free tagged mruby value:
//
//   - Fixnum (63-bit signed integer): v&1 == 1, payload int64(v) >> 1.
//   - Flonum (62-bit IEEE-754 float): v&3 == 2, exponent top3 in {3, 4}.
//   - Special immediates: v&7 == 4
//   - 0x00: nil
//   - 0x04: false
//   - 0x0c: true
//   - 0x14: undef
//   - 0x1c: Symbol (v&0xff == symTag, payload MrbSym(v>>8))
//   - 0x24: +0.0, 0x2c: -0.0, 0x34: +Inf, 0x3c: -Inf, 0x44: NaN
//   - Heap object handle: v != 0 && v&7 == 0
//   - bits 0..2:  000
//   - bits 3..7:  5-bit Type (MrbTT*)
//   - bits 8..39: 32-bit handle ID (>= 1)
//   - bits 52..63: 12-bit stateID (0 = global immortal table)
type Value uint64

const (
	fixnumMin = -(int64(1) << 62)
	fixnumMax = (int64(1) << 62) - 1

	nilValue     = Value(0x00)
	falseValue   = Value(0x04)
	trueValue    = Value(0x0c)
	undefValue   = Value(0x14)
	symTag       = Value(0x1c)
	posZeroValue = Value(0x24)
	negZeroValue = Value(0x2c)
	posInfValue  = Value(0x34)
	negInfValue  = Value(0x3c)
	nanValue     = Value(0x44)
)

type rCptr struct {
	RBasic
	ptr unsafe.Pointer
}

// RFloat is a boxed float64 for values outside the 62-bit Flonum range.
type RFloat struct {
	RBasic
	f float64
}

// MrbValue is satisfied by Value and by the typed object pointers, for API
// compatibility with oruby's cgo package.
type MrbValue interface {
	Value() Value
}

func (v Value) Value() Value { return v }

func fitsFixnum(i int64) bool { return (i<<1)>>1 == i }

func makeObjValue(stateID uint16, tt Type, id uint32) Value {
	return Value(uint64(stateID)<<52 | uint64(id)<<8 | uint64(tt&0x1f)<<3)
}

func encodeFlonum(f float64) (Value, bool) {
	bits := math.Float64bits(f)
	top3 := (bits >> 60) & 7
	if top3 != 3 && top3 != 4 {
		return 0, false
	}
	return Value((bits & (3 << 62)) | ((bits & ((1 << 60) - 1)) << 2) | 2), true
}

func decodeFlonum(v Value) float64 {
	var top uint64 = 3 << 60
	if uint64(v)&(1<<62) != 0 {
		top = 4 << 60
	}
	bits := (uint64(v) & (1 << 63)) | top | ((uint64(v) >> 2) & ((1 << 60) - 1))
	return math.Float64frombits(bits)
}

func encodeFloatImm(f float64) (Value, bool) {
	if math.IsNaN(f) {
		return nanValue, true
	}
	if f == 0 {
		if math.Signbit(f) {
			return negZeroValue, true
		}
		return posZeroValue, true
	}
	if math.IsInf(f, 0) {
		if f > 0 {
			return posInfValue, true
		}
		return negInfValue, true
	}
	return encodeFlonum(f)
}

// Type returns the type tag.
func (v Value) Type() Type {
	if v&1 != 0 {
		return MrbTTInteger
	}
	if v&7 == 0 {
		if v == 0 {
			return MrbTTFalse
		}
		return Type((v >> 3) & 0x1f)
	}
	if v&3 == 2 {
		return MrbTTFloat
	}
	if v&0xff == symTag {
		return MrbTTSymbol
	}
	switch v {
	case falseValue:
		return MrbTTFalse
	case trueValue:
		return MrbTTTrue
	case undefValue:
		return MrbTTUndef
	}
	return MrbTTFloat
}

// IsNil reports whether v is nil.
func (v Value) IsNil() bool { return v == 0 }

// IsFalse reports whether v is false (not nil).
func (v Value) IsFalse() bool { return v == falseValue }

// IsTrue reports whether v is true.
func (v Value) IsTrue() bool { return v == trueValue }

// Truthy reports Ruby truthiness: everything but nil and false.
func (v Value) Truthy() bool { return (v &^ falseValue) != 0 }

// IsUndef reports whether v is the internal undef value.
func (v Value) IsUndef() bool { return v == undefValue }

// IsInt reports whether v is a Fixnum Integer.
func (v Value) IsInt() bool     { return v&1 != 0 }
func (v Value) IsInteger() bool { return v&1 != 0 || (v != 0 && v&0xff == Value(MrbTTBigInt)<<3) }

// IsFloat reports whether v is a Float.
func (v Value) IsFloat() bool {
	return v&3 == 2 || (v&7 == 4 && v >= posZeroValue && v <= nanValue) || (v != 0 && v&0xff == Value(MrbTTFloat)<<3)
}

// IsSym reports whether v is a Symbol.
func (v Value) IsSym() bool { return v&0xff == symTag }

func (v Value) IsSymbol() bool { return v&0xff == symTag }
func (v Value) IsString() bool { return v != 0 && v&0xff == Value(MrbTTString)<<3 }
func (v Value) IsArray() bool  { return v != 0 && v&0xff == Value(MrbTTArray)<<3 }

// Freeze marks a heap value as frozen and returns it.
func (v Value) Freeze() Value {
	if b := v.basic(); b != nil {
		b.frozen = true
	}
	return v
}

// Immediate reports whether v carries no mutable heap object.
func (v Value) Immediate() bool {
	return v == 0 || v&7 != 0 || Type((v>>3)&0x1f) <= MrbTTCptr
}

// Int returns the Integer payload (0 for other types).
func (v Value) Int() int64 {
	if v&1 != 0 {
		return int64(v) >> 1
	}
	return 0
}

// Float returns the Float payload, or an Integer converted to float64.
func (v Value) Float() float64 {
	if v&3 == 2 {
		return decodeFlonum(v)
	}
	if v&1 != 0 {
		return float64(int64(v) >> 1)
	}
	switch v {
	case posZeroValue:
		return 0.0
	case negZeroValue:
		return math.Copysign(0.0, -1)
	case posInfValue:
		return math.Inf(1)
	case negInfValue:
		return math.Inf(-1)
	case nanValue:
		return math.NaN()
	}
	if v != 0 && v&0xff == Value(MrbTTFloat)<<3 {
		return v.rfloat().f
	}
	return 0
}

// Sym returns the Symbol payload.
func (v Value) Sym() MrbSym {
	if v&0xff == symTag {
		return MrbSym(v >> 8)
	}
	return 0
}

// objBasic resolves a heap handle (v != 0 && v&7 == 0) to its *RBasic.
func (v Value) objBasic() *RBasic {
	if v >= 1<<52 {
		id := uint32(v >> 8)
		if id&objSlabIDBit != 0 {
			slot := id &^ objSlabIDBit
			return &stateObjSlabs[v>>52][slot>>objSlabShift][slot&objSlabMask].RBasic
		}
		if id&strSlabIDBit != 0 {
			slot := id &^ strSlabIDBit
			return &stateStrSlabs[v>>52][slot>>strSlabShift][slot&strSlabMask].RBasic
		}
		if id&arySlabIDBit != 0 {
			slot := id &^ arySlabIDBit
			return &stateArySlabs[v>>52][slot>>arySlabShift][slot&arySlabMask].RBasic
		}
		if id&hashSlabIDBit != 0 {
			slot := id &^ hashSlabIDBit
			return &stateHashSlabs[v>>52][slot>>hashSlabShift][slot&hashSlabMask].RBasic
		}
		return stateObjs[v>>52][id]
	}
	return globalObj(v)
}

//go:noinline
func objBasicSlow(v Value) *RBasic {
	return v.objBasic()
}

func (mrb *MrbState) objBasic(v Value) *RBasic {
	if uint16(v>>52) == mrb.stateID {
		id := uint32(v >> 8)
		if id&objSlabIDBit != 0 {
			slot := id &^ objSlabIDBit
			return &mrb.objSlabs[slot>>objSlabShift][slot&objSlabMask].RBasic
		}
		if id&strSlabIDBit != 0 {
			slot := id &^ strSlabIDBit
			return &mrb.strSlabs[slot>>strSlabShift][slot&strSlabMask].RBasic
		}
		if id&arySlabIDBit != 0 {
			slot := id &^ arySlabIDBit
			return &mrb.arySlabs[slot>>arySlabShift][slot&arySlabMask].RBasic
		}
		if id&hashSlabIDBit != 0 {
			slot := id &^ hashSlabIDBit
			return &mrb.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask].RBasic
		}
		return mrb.objs[id]
	}
	return objBasicSlow(v)
}

func (mrb *MrbState) obj(v Value) *RObject {
	if uint16(v>>52) == mrb.stateID {
		id := uint32(v >> 8)
		if id&objSlabIDBit != 0 {
			slot := id &^ objSlabIDBit
			return &mrb.objSlabs[slot>>objSlabShift][slot&objSlabMask]
		}
	}
	return (*RObject)(unsafe.Pointer(objBasicSlow(v)))
}

func (mrb *MrbState) str(v Value) *RString {
	if uint16(v>>52) == mrb.stateID {
		id := uint32(v >> 8)
		if id&strSlabIDBit != 0 {
			slot := id &^ strSlabIDBit
			return &mrb.strSlabs[slot>>strSlabShift][slot&strSlabMask]
		}
	}
	return (*RString)(unsafe.Pointer(objBasicSlow(v)))
}

func (mrb *MrbState) ary(v Value) *RArray {
	if uint16(v>>52) == mrb.stateID {
		id := uint32(v >> 8)
		if id&arySlabIDBit != 0 {
			slot := id &^ arySlabIDBit
			return &mrb.arySlabs[slot>>arySlabShift][slot&arySlabMask]
		}
	}
	return (*RArray)(unsafe.Pointer(objBasicSlow(v)))
}

func (mrb *MrbState) hash(v Value) *RHash {
	if uint16(v>>52) == mrb.stateID {
		id := uint32(v >> 8)
		if id&hashSlabIDBit != 0 {
			slot := id &^ hashSlabIDBit
			return &mrb.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask]
		}
	}
	return (*RHash)(unsafe.Pointer(objBasicSlow(v)))
}

// Ptr is the heap object, nil for immediates.
func (v Value) Ptr() unsafe.Pointer {
	if v == 0 || v&7 != 0 {
		return nil
	}
	tt := Type((v >> 3) & 0x1f)
	if tt < MrbTTCptr {
		return nil
	}
	b := v.objBasic()
	if tt == MrbTTCptr {
		return (*rCptr)(unsafe.Pointer(b)).ptr
	}
	return unsafe.Pointer(b)
}

func (v Value) basic() *RBasic {
	if v == 0 || v&7 != 0 || (v>>3)&0x1f <= Value(MrbTTCptr) {
		return nil
	}
	return v.objBasic()
}

// Identical is object identity (mrb_obj_eq / equal?).
func (v Value) Identical(w Value) bool {
	if v == w {
		return true
	}
	if v != 0 && w != 0 && v&0xff == Value(MrbTTCptr)<<3 && w&0xff == Value(MrbTTCptr)<<3 {
		return (*rCptr)(unsafe.Pointer(v.objBasic())).ptr == (*rCptr)(unsafe.Pointer(w.objBasic())).ptr
	}
	return false
}

func NilValue() Value { return nilValue }

func FalseValue() Value { return falseValue }

func TrueValue() Value { return trueValue }

func UndefValue() Value { return undefValue }

func BoolValue(b bool) Value {
	if b {
		return trueValue
	}
	return falseValue
}

func IntValue(i int64) Value { return Value((uint64(i) << 1) | 1) }

func FloatValue(f float64) Value {
	if v, ok := encodeFloatImm(f); ok {
		return v
	}
	return globalFloatValue(f)
}

func SymbolValue(s MrbSym) Value { return Value(uint64(s)<<8) | symTag }

// CptrValue wraps a Go pointer as an opaque value (mrb_cptr_value).
func CptrValue(p unsafe.Pointer) Value {
	return globalCptrValue(p)
}

// objValue makes a Value of a registered heap object; o must point at a
// struct whose first field is RBasic.
func objValue(o *RBasic) Value {
	if o == nil {
		return nilValue
	}
	return o.val
}

func (v Value) obj() *RObject {
	if v >= 1<<52 {
		id := uint32(v >> 8)
		if id&objSlabIDBit != 0 {
			slot := id &^ objSlabIDBit
			return &stateObjSlabs[v>>52][slot>>objSlabShift][slot&objSlabMask]
		}
	}
	return (*RObject)(unsafe.Pointer(v.objBasic()))
}

func (v Value) class() *RClass { return (*RClass)(unsafe.Pointer(v.objBasic())) }

func (v Value) str() *RString {
	if v >= 1<<52 {
		id := uint32(v >> 8)
		if id&strSlabIDBit != 0 {
			slot := id &^ strSlabIDBit
			return &stateStrSlabs[v>>52][slot>>strSlabShift][slot&strSlabMask]
		}
	}
	return (*RString)(unsafe.Pointer(v.objBasic()))
}

func (v Value) ary() *RArray {
	if v >= 1<<52 {
		id := uint32(v >> 8)
		if id&arySlabIDBit != 0 {
			slot := id &^ arySlabIDBit
			return &stateArySlabs[v>>52][slot>>arySlabShift][slot&arySlabMask]
		}
	}
	return (*RArray)(unsafe.Pointer(v.objBasic()))
}

func (v Value) hash() *RHash {
	if v >= 1<<52 {
		id := uint32(v >> 8)
		if id&hashSlabIDBit != 0 {
			slot := id &^ hashSlabIDBit
			return &stateHashSlabs[v>>52][slot>>hashSlabShift][slot&hashSlabMask]
		}
	}
	return (*RHash)(unsafe.Pointer(v.objBasic()))
}

func (v Value) proc() *RProc { return (*RProc)(unsafe.Pointer(v.objBasic())) }

func (v Value) rng() *RRange { return (*RRange)(unsafe.Pointer(v.objBasic())) }

func (v Value) exc() *RException { return (*RException)(unsafe.Pointer(v.objBasic())) }

func (v Value) data() *RData { return (*RData)(unsafe.Pointer(v.objBasic())) }

func (v Value) brk() *RBreak { return (*RBreak)(unsafe.Pointer(v.objBasic())) }

func (v Value) bigint() *RBigint { return (*RBigint)(unsafe.Pointer(v.objBasic())) }

func (v Value) env() *REnv { return (*REnv)(unsafe.Pointer(v.objBasic())) }

func (v Value) fiber() *RFiber { return (*RFiber)(unsafe.Pointer(v.objBasic())) }

func (v Value) istruct() *RObject { return (*RObject)(unsafe.Pointer(v.objBasic())) }

func (v Value) rfloat() *RFloat { return (*RFloat)(unsafe.Pointer(v.objBasic())) }

// Class returns the class object of v if it is a class or module, else nil.
func (v Value) Class() *RClass {
	switch v.Type() {
	case MrbTTClass, MrbTTModule, MrbTTSClass, MrbTTIClass:
		return v.class()
	}
	return nil
}

// String returns the bytes of a String value as a Go string ("" otherwise).
func (v Value) String() string {
	if v.Type() == MrbTTString {
		return string(v.str().bytes())
	}
	return ""
}

// Bytes returns the bytes of a String value, aliasing its buffer.
func (v Value) Bytes() []byte {
	if v.Type() == MrbTTString {
		return v.str().bytes()
	}
	return nil
}

// Array returns the elements of an Array value, aliasing its buffer.
func (v Value) Array() []Value {
	if v.Type() == MrbTTArray {
		return v.ary().slice()
	}
	return nil
}

// Len returns the length of an Array, String, or Hash value.
func (v Value) Len() int {
	switch v.Type() {
	case MrbTTArray:
		return int(v.ary().alen)
	case MrbTTString:
		return int(v.str().slen)
	case MrbTTHash:
		return v.hash().size()
	}
	return 0
}

// Proc returns the Proc of v, or nil.
func (v Value) Proc() *RProc {
	if v.Type() == MrbTTProc {
		return v.proc()
	}
	return nil
}

func unsafePointer[T any](p *T) unsafe.Pointer { return unsafe.Pointer(p) }

func hexPtr(p unsafe.Pointer) string { return fmt.Sprintf("%016x", uintptr(p)) }
