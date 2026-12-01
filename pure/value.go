// Value and type tags.
// Port of: include/mruby/value.h, include/mruby/boxing_no.h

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

// Value is an mruby value (mrb_value) in 16 bytes: {p, n}.
// Immediates (nil, false, true, undef, Integer, Float, Symbol) use sentinel
// pointers into a static RBasic table (immTags) with their payload in n;
// nil is the zero Value (p == nil, n == 0). Heap objects store their pointer
// in p (pointing at a struct whose first field is RBasic) and n == 0.
type Value struct {
	p unsafe.Pointer
	n uint64
}

var immTags = [MrbTTCptr]RBasic{
	MrbTTFalse:   {tt: MrbTTFalse},
	MrbTTTrue:    {tt: MrbTTTrue},
	MrbTTSymbol:  {tt: MrbTTSymbol},
	MrbTTUndef:   {tt: MrbTTUndef},
	MrbTTFree:    {tt: MrbTTFree},
	MrbTTFloat:   {tt: MrbTTFloat},
	MrbTTInteger: {tt: MrbTTInteger},
}

var (
	pFalse = unsafe.Pointer(&immTags[MrbTTFalse])
	pTrue  = unsafe.Pointer(&immTags[MrbTTTrue])
	pSym   = unsafe.Pointer(&immTags[MrbTTSymbol])
	pUndef = unsafe.Pointer(&immTags[MrbTTUndef])
	pFloat = unsafe.Pointer(&immTags[MrbTTFloat])
	pInt   = unsafe.Pointer(&immTags[MrbTTInteger])
)

type rCptr struct {
	RBasic
	ptr unsafe.Pointer
}

// MrbValue is satisfied by Value and by the typed object pointers, for API
// compatibility with oruby's cgo package.
type MrbValue interface {
	Value() Value
}

func (v Value) Value() Value { return v }

// Type returns the type tag.
func (v Value) Type() Type {
	if v.p == nil {
		return MrbTTFalse
	}
	return (*RBasic)(v.p).tt
}

// IsNil reports whether v is nil.
func (v Value) IsNil() bool { return v.p == nil }

// IsFalse reports whether v is false (not nil).
func (v Value) IsFalse() bool { return v.p == pFalse }

// IsTrue reports whether v is true.
func (v Value) IsTrue() bool { return v.p == pTrue }

// Truthy reports Ruby truthiness: everything but nil and false.
func (v Value) Truthy() bool { return v.p != nil && v.p != pFalse }

// IsUndef reports whether v is the internal undef value.
func (v Value) IsUndef() bool { return v.p == pUndef }

// IsInt reports whether v is an Integer.
func (v Value) IsInt() bool     { return v.p == pInt }
func (v Value) IsInteger() bool { return v.p == pInt || v.Type() == MrbTTBigInt }

// IsFloat reports whether v is a Float.
func (v Value) IsFloat() bool { return v.p == pFloat }

// IsSym reports whether v is a Symbol.
func (v Value) IsSym() bool { return v.p == pSym }

func (v Value) IsSymbol() bool { return v.p == pSym }
func (v Value) IsString() bool { return v.Type() == MrbTTString }
func (v Value) IsArray() bool  { return v.Type() == MrbTTArray }

// Freeze marks a heap value as frozen and returns it.
func (v Value) Freeze() Value {
	if b := v.basic(); b != nil {
		b.frozen = true
	}
	return v
}

// Immediate reports whether v carries no heap object.
func (v Value) Immediate() bool { return v.p == nil || (*RBasic)(v.p).tt <= MrbTTCptr }

// Int returns the Integer payload (0 for other types).
func (v Value) Int() int64 {
	if v.p == pInt {
		return int64(v.n)
	}
	return 0
}

// Float returns the Float payload, or an Integer converted to float64.
func (v Value) Float() float64 {
	switch v.p {
	case pFloat:
		return math.Float64frombits(v.n)
	case pInt:
		return float64(int64(v.n))
	}
	return 0
}

// Sym returns the Symbol payload.
func (v Value) Sym() MrbSym {
	if v.p == pSym {
		return MrbSym(v.n)
	}
	return 0
}

// Ptr is the heap object, nil for immediates.
func (v Value) Ptr() unsafe.Pointer {
	if v.p == nil {
		return nil
	}
	b := (*RBasic)(v.p)
	if b.tt < MrbTTCptr {
		return nil
	}
	if b.tt == MrbTTCptr {
		return (*rCptr)(v.p).ptr
	}
	return v.p
}

func (v Value) basic() *RBasic {
	if v.p == nil {
		return nil
	}
	b := (*RBasic)(v.p)
	if b.tt <= MrbTTCptr {
		return nil
	}
	return b
}

// Identical is object identity (mrb_obj_eq / equal?).
func (v Value) Identical(w Value) bool {
	if v == w {
		return true
	}
	if v.p != nil && w.p != nil && (*RBasic)(v.p).tt == MrbTTCptr && (*RBasic)(w.p).tt == MrbTTCptr {
		return (*rCptr)(v.p).ptr == (*rCptr)(w.p).ptr
	}
	return false
}

var (
	nilValue   = Value{}
	falseValue = Value{p: pFalse, n: 1}
	trueValue  = Value{p: pTrue, n: 1}
	undefValue = Value{p: pUndef}
)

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

func IntValue(i int64) Value { return Value{p: pInt, n: uint64(i)} }

func FloatValue(f float64) Value { return Value{p: pFloat, n: math.Float64bits(f)} }

func SymbolValue(s MrbSym) Value { return Value{p: pSym, n: uint64(s)} }

// CptrValue wraps a Go pointer as an opaque value (mrb_cptr_value).
func CptrValue(p unsafe.Pointer) Value {
	return Value{p: unsafe.Pointer(&rCptr{RBasic: RBasic{tt: MrbTTCptr}, ptr: p})}
}

// objValue makes a Value of a heap object; o must point at a struct whose
// first field is RBasic.
func objValue(o *RBasic) Value {
	if o == nil {
		return nilValue
	}
	return Value{p: unsafe.Pointer(o)}
}

func (v Value) obj() *RObject { return (*RObject)(v.p) }

func (v Value) class() *RClass { return (*RClass)(v.p) }

func (v Value) str() *RString { return (*RString)(v.p) }

func (v Value) ary() *RArray { return (*RArray)(v.p) }

func (v Value) hash() *RHash { return (*RHash)(v.p) }

func (v Value) proc() *RProc { return (*RProc)(v.p) }

func (v Value) rng() *RRange { return (*RRange)(v.p) }

func (v Value) exc() *RException { return (*RException)(v.p) }

func (v Value) data() *RData { return (*RData)(v.p) }

func (v Value) brk() *RBreak { return (*RBreak)(v.p) }

func (v Value) bigint() *RBigint { return (*RBigint)(v.p) }

func (v Value) env() *REnv { return (*REnv)(v.p) }

func (v Value) fiber() *RFiber { return (*RFiber)(v.p) }

func (v Value) istruct() *RObject { return (*RObject)(v.p) }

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
		return string(v.str().b)
	}
	return ""
}

// Bytes returns the bytes of a String value, aliasing its buffer.
func (v Value) Bytes() []byte {
	if v.Type() == MrbTTString {
		return v.str().b
	}
	return nil
}

// Array returns the elements of an Array value, aliasing its buffer.
func (v Value) Array() []Value {
	if v.Type() == MrbTTArray {
		return v.ary().a
	}
	return nil
}

// Len returns the length of an Array, String, or Hash value.
func (v Value) Len() int {
	switch v.Type() {
	case MrbTTArray:
		return len(v.ary().a)
	case MrbTTString:
		return len(v.str().b)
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
