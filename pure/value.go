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

// Value is an mruby value (mrb_value) in the layout of MRB_NO_BOXING, which
// is what oruby's libmruby uses: a type tag beside a payload. Immediates
// (nil, false, true, Integer, Float, Symbol) live in n; heap objects in p,
// which points at a struct whose first field is RBasic.
//
// The zero Value is nil (MRB_TT_FALSE with a zero payload), as in mruby.
type Value struct {
	p  unsafe.Pointer
	n  uint64
	tt Type
}

// MrbValue is satisfied by Value and by the typed object pointers, for API
// compatibility with oruby's cgo package.
type MrbValue interface {
	Value() Value
}

func (v Value) Value() Value { return v }

// Type returns the type tag.
func (v Value) Type() Type { return v.tt }

// IsNil reports whether v is nil.
func (v Value) IsNil() bool { return v.tt == MrbTTFalse && v.n == 0 }

// IsFalse reports whether v is false (not nil).
func (v Value) IsFalse() bool { return v.tt == MrbTTFalse && v.n != 0 }

// Truthy reports Ruby truthiness: everything but nil and false.
func (v Value) Truthy() bool { return v.tt != MrbTTFalse }

// IsUndef reports whether v is the internal undef value.
func (v Value) IsUndef() bool { return v.tt == MrbTTUndef }

// Immediate reports whether v carries no heap object.
func (v Value) Immediate() bool { return v.tt <= MrbTTCptr }

// Int returns the Integer payload (0 for other types).
func (v Value) Int() int64 {
	if v.tt == MrbTTInteger {
		return int64(v.n)
	}
	return 0
}

// Float returns the Float payload, or an Integer converted to float64.
func (v Value) Float() float64 {
	switch v.tt {
	case MrbTTFloat:
		return math.Float64frombits(v.n)
	case MrbTTInteger:
		return float64(int64(v.n))
	}
	return 0
}

// Sym returns the Symbol payload.
func (v Value) Sym() MrbSym {
	if v.tt == MrbTTSymbol {
		return MrbSym(v.n)
	}
	return 0
}

// Ptr is the heap object, nil for immediates.
func (v Value) Ptr() unsafe.Pointer { return v.p }

func (v Value) basic() *RBasic {
	if v.tt <= MrbTTCptr {
		return nil
	}
	return (*RBasic)(v.p)
}

// Identical is object identity (mrb_obj_eq / equal?).
func (v Value) Identical(w Value) bool {
	if v.tt != w.tt {
		return false
	}
	if v.tt <= MrbTTCptr {
		return v.n == w.n && v.p == w.p
	}
	return v.p == w.p
}

var (
	nilValue   = Value{}
	falseValue = Value{tt: MrbTTFalse, n: 1}
	trueValue  = Value{tt: MrbTTTrue, n: 1}
	undefValue = Value{tt: MrbTTUndef}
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

func IntValue(i int64) Value { return Value{tt: MrbTTInteger, n: uint64(i)} }

func FloatValue(f float64) Value { return Value{tt: MrbTTFloat, n: math.Float64bits(f)} }

func SymbolValue(s MrbSym) Value { return Value{tt: MrbTTSymbol, n: uint64(s)} }

// CptrValue wraps a Go pointer as an opaque value (mrb_cptr_value).
func CptrValue(p unsafe.Pointer) Value { return Value{tt: MrbTTCptr, p: p} }

// objValue makes a Value of a heap object; o must point at a struct whose
// first field is RBasic.
func objValue(o *RBasic) Value {
	if o == nil {
		return nilValue
	}
	return Value{p: unsafe.Pointer(o), tt: o.tt}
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
	switch v.tt {
	case MrbTTClass, MrbTTModule, MrbTTSClass, MrbTTIClass:
		return v.class()
	}
	return nil
}

// String returns the bytes of a String value as a Go string ("" otherwise).
func (v Value) String() string {
	if v.tt == MrbTTString {
		return string(v.str().b)
	}
	return ""
}

// Bytes returns the bytes of a String value, aliasing its buffer.
func (v Value) Bytes() []byte {
	if v.tt == MrbTTString {
		return v.str().b
	}
	return nil
}

// Array returns the elements of an Array value, aliasing its buffer.
func (v Value) Array() []Value {
	if v.tt == MrbTTArray {
		return v.ary().a
	}
	return nil
}

// Proc returns the Proc of v, or nil.
func (v Value) Proc() *RProc {
	if v.tt == MrbTTProc {
		return v.proc()
	}
	return nil
}

func unsafePointer[T any](p *T) unsafe.Pointer { return unsafe.Pointer(p) }

func hexPtr(p unsafe.Pointer) string { return fmt.Sprintf("%016x", uintptr(p)) }
