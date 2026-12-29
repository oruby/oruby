// Primitives for compiled code: values, core-method guards, AotOp, variables, Array/Hash/String fast paths.
// Port of: none (oruby's goaot.go and goaot_fast.go over this runtime; the ops follow src/vm.c)

package pure

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
	"unsafe"
)

// --- values --------------------------------------------------------------------

// AotInt is the payload of an Integer.
func AotInt(v Value) int64 { return v.Int() }

// AotFixnum makes an Integer.
func AotFixnum(n int64) Value {
	if fitsFixnum(n) {
		return IntValue(n)
	}
	return globalBigValue(n)
}

// AotFloat is the payload of a Float.
func AotFloat(v Value) float64 { return v.Float() }

// AotF64 converts IEEE 754 bits (exact float literals).
func AotF64(bits uint64) float64 { return math.Float64frombits(bits) }

// AotFloatValue makes a Float.
func (mrb *MrbState) AotFloatValue(f float64) Value { return mrb.FloatValue(f) }

// AotIntValue makes an Integer.
func (mrb *MrbState) AotIntValue(n int64) Value {
	if v := Value(n) << 1; int64(v)>>1 == n { // fitsFixnum
		return v | 1
	}
	return mrb.IntValue(n)
}

// AotIsNil reports nil.
func (v Value) AotIsNil() bool { return v == 0 }

// Float64 is the payload of a Float (an Integer converted).
func (v Value) Float64() float64 { return v.Float() }

// Bool is Ruby truthiness.
func (v Value) Bool() bool { return v.Truthy() }

// Int64 is the payload of an Integer.
func (v Value) Int64() int64 { return v.Int() }

// Symbol is the payload of a Symbol.
func (v Value) Symbol() MrbSym { return v.Sym() }

// Pointer is the address of a heap object (0 for immediates).
func (v Value) Pointer() uintptr { return uintptr(v.Ptr()) }

// IsHash reports a Hash.
func (v Value) IsHash() bool { return v.Type() == MrbTTHash }

// NilValue & co. as methods, the cgo package's spelling.
func (mrb *MrbState) NilValue() Value        { return nilValue }
func (mrb *MrbState) TrueValue() Value       { return trueValue }
func (mrb *MrbState) FalseValue() Value      { return falseValue }
func (mrb *MrbState) BoolValue(b bool) Value { return BoolValue(b) }
func (mrb *MrbState) FixnumValue(n int64) Value {
	if fitsFixnum(n) {
		return IntValue(n)
	}
	return mrb.bigValue(big.NewInt(n))
}
func (mrb *MrbState) IntValue(n int64) Value {
	if fitsFixnum(n) {
		return IntValue(n)
	}
	return mrb.bigValue(big.NewInt(n))
}
func (mrb *MrbState) FloatValue(f float64) Value {
	if v, ok := encodeFloatImm(f); ok {
		return v
	}
	rf := &RFloat{RBasic: RBasic{tt: MrbTTFloat, classID: classIDOf(mrb.floatClass), frozen: true}, f: f}
	return mrb.registerObj(&rf.RBasic)
}
func (mrb *MrbState) SymbolValue(s MrbSym) Value { return SymbolValue(s) }

// AotSym makes a Symbol.
func (mrb *MrbState) AotSym(sym MrbSym) Value { return SymbolValue(sym) }

// AotBigInt makes an Integer from a bigint literal (digits in |base|; a
// negative base is a negative number).
func (mrb *MrbState) AotBigInt(digits string, base int8) Value {
	b := int(base)
	neg := b < 0
	if neg {
		b = -b
	}
	z, ok := new(big.Int).SetString(digits, b)
	if !ok {
		return nilValue
	}
	if neg {
		z.Neg(z)
	}
	return mrb.bigValue(z)
}

// --- core method guards --------------------------------------------------------------

// AotCoreID names a builtin method compiled code runs inline while it is the
// method in force.
type AotCoreID int

const (
	AotCoreAryEach AotCoreID = iota
	AotCoreAryLen
	AotCoreArySize
	AotCoreAryEmpty
	AotCoreAryFirst
	AotCoreAryLast
	AotCoreAryIdx
	AotCoreAryMap
	AotCoreAryCollect
	AotCoreArySelect
	AotCoreAryEachWithIndex
	AotCoreArySum
	AotCoreAryInject
	AotCoreAryReduce
	AotCoreIntTimes
	AotCoreIntUpto
	AotCoreIntDownto
	AotCoreIntStep
	AotCoreRangeEach
	AotCoreStrBytesize
	AotCoreStrLen
	AotCoreStrSize
	AotCoreStrEmpty
	AotCoreStrGetbyte
	AotCoreStrOrd
	AotCoreStrStartWith
	AotCoreStrEndWith
	AotCoreStrInclude
	AotCoreStrNeq
	AotCoreStrConcat
	AotCoreStrStrip
	AotCoreStrDowncase
	AotCoreStrUpcase
	AotCoreStrGsub
	AotCoreStrSplit
	AotCoreTrueNot
	AotCoreFalseNot
	AotCoreNilNot
	AotCoreObjNilP
	AotCoreNilNilP
	AotCoreTrueNilP
	AotCoreFalseNilP
	AotCoreHashSize
	AotCoreHashLength
	AotCoreHashEmpty
	AotCoreHashKeyP
	AotCoreHashHasKeyP
	AotCoreMathSqrt
	AotCoreMathSin
	AotCoreMathCos
	AotCoreMathTan
	AotCoreMathLog
	AotCoreMathLog2
	AotCoreMathLog10
	AotCoreMathExp
	AotCoreMathHypot
	AotCoreAryNew
	AotCoreAryInit
	AotCoreAryPush
	AotCoreIntToS
	AotCoreStrPlus
	AotCoreHashNew
	AotCoreHashInit
	AotCoreProcCall
	AotCoreStrAdd
	AotCoreStrEq
	AotCoreStrToS
	AotCoreStrSetbyte
	AotCoreObjIsA
	AotCoreObjKindOf
	AotCoreModCaseEq
	AotCoreHashFetch
	AotCoreHashDelete
	AotCoreSymName
	AotCoreSymToSym
	AotCoreObjNot
	aotCoreCount
)

// AotIdxSlot names an indexing builtin (Array#[] & co.) compiled code runs
// inline for an exact instance of its core class.
type AotIdxSlot int

const (
	AotIdxAryAref AotIdxSlot = iota
	AotIdxHashAref
	AotIdxStrAref
	AotIdxAryAset
	AotIdxHashAset
	AotIdxStrAset
	AotIdxStrAdd
	AotIdxStrEq
	aotIdxCount
)

// aotCoreSlot is a builtin as it was when compiled code started: the
// receiver class it is for, the method's Go function and owner, and the
// class serial at which it was last confirmed to be the method in force.
type aotCoreSlot struct {
	cls    *RClass
	recv   Value // the receiver itself, for a module function (Math.sqrt, Array.new)
	mid    MrbSym
	fn     unsafe.Pointer
	owner  *RClass
	serial uint32
	// seen is the class serial was confirmed for: methodsChanged gives a
	// class and all classes under it one serial, so a serial alone would
	// vouch for a subclass that redefines the method
	seen *RClass
}

// methodIdentity identifies a method body: its Go function or its Proc.
func methodIdentity(m Method) unsafe.Pointer {
	if m.Func != nil {
		return *(*unsafe.Pointer)(unsafe.Pointer(&m.Func))
	}
	return unsafe.Pointer(m.Proc)
}

func (mrb *MrbState) aotCoreReg(s *aotCoreSlot, cls *RClass, name string) {
	if cls == nil {
		return
	}
	mid := mrb.Intern(name)
	m, owner := mrb.FindMethod(cls, mid)
	if !m.Defined() || m.aot != nil {
		return
	}
	*s = aotCoreSlot{cls: cls, mid: mid, fn: methodIdentity(m), owner: owner, serial: cls.serial, seen: cls}
}

func (mrb *MrbState) aotInitCore() {
	st := mrb.aot
	reg := func(id AotCoreID, cls *RClass, name string) { mrb.aotCoreReg(&st.core[id], cls, name) }
	ac, sc, hc, ic := mrb.arrayClass, mrb.stringClass, mrb.hashClass, mrb.integerClass
	for _, x := range []struct {
		id   AotCoreID
		cls  *RClass
		name string
	}{
		{AotCoreAryEach, ac, "each"}, {AotCoreAryLen, ac, "length"}, {AotCoreArySize, ac, "size"},
		{AotCoreAryEmpty, ac, "empty?"}, {AotCoreAryFirst, ac, "first"}, {AotCoreAryLast, ac, "last"},
		{AotCoreAryIdx, ac, "[]"}, {AotCoreAryMap, ac, "map"}, {AotCoreAryCollect, ac, "collect"},
		{AotCoreArySelect, ac, "select"}, {AotCoreAryEachWithIndex, ac, "each_with_index"},
		{AotCoreArySum, ac, "sum"}, {AotCoreAryInject, ac, "inject"}, {AotCoreAryReduce, ac, "reduce"},
		{AotCoreAryInit, ac, "initialize"}, {AotCoreAryPush, ac, "push"},
		{AotCoreIntTimes, ic, "times"}, {AotCoreIntUpto, ic, "upto"}, {AotCoreIntDownto, ic, "downto"},
		{AotCoreIntStep, ic, "step"}, {AotCoreIntToS, ic, "to_s"}, {AotCoreRangeEach, mrb.rangeClass, "each"},
		{AotCoreStrBytesize, sc, "bytesize"}, {AotCoreStrLen, sc, "length"}, {AotCoreStrSize, sc, "size"},
		{AotCoreStrEmpty, sc, "empty?"}, {AotCoreStrGetbyte, sc, "getbyte"}, {AotCoreStrOrd, sc, "ord"},
		{AotCoreStrStartWith, sc, "start_with?"}, {AotCoreStrEndWith, sc, "end_with?"},
		{AotCoreStrInclude, sc, "include?"}, {AotCoreStrNeq, sc, "!="}, {AotCoreStrConcat, sc, "<<"},
		{AotCoreStrStrip, sc, "strip"}, {AotCoreStrDowncase, sc, "downcase"}, {AotCoreStrUpcase, sc, "upcase"},
		{AotCoreStrGsub, sc, "gsub"}, {AotCoreStrSplit, sc, "split"}, {AotCoreStrPlus, sc, "+@"},
		{AotCoreStrAdd, sc, "+"}, {AotCoreStrEq, sc, "=="},
		{AotCoreStrToS, sc, "to_s"}, {AotCoreStrSetbyte, sc, "setbyte"},
		{AotCoreTrueNot, mrb.trueClass, "!"}, {AotCoreFalseNot, mrb.falseClass, "!"}, {AotCoreNilNot, mrb.nilClass, "!"},
		{AotCoreObjNilP, mrb.objectClass, "nil?"}, {AotCoreNilNilP, mrb.nilClass, "nil?"},
		{AotCoreTrueNilP, mrb.trueClass, "nil?"}, {AotCoreFalseNilP, mrb.falseClass, "nil?"},
		{AotCoreObjIsA, mrb.objectClass, "is_a?"}, {AotCoreObjKindOf, mrb.objectClass, "kind_of?"},
		{AotCoreModCaseEq, mrb.moduleClass, "==="},
		{AotCoreHashSize, hc, "size"}, {AotCoreHashLength, hc, "length"}, {AotCoreHashEmpty, hc, "empty?"},
		{AotCoreHashKeyP, hc, "key?"}, {AotCoreHashHasKeyP, hc, "has_key?"}, {AotCoreHashInit, hc, "initialize"},
		{AotCoreHashFetch, hc, "fetch"}, {AotCoreHashDelete, hc, "delete"},
		{AotCoreSymName, mrb.symbolClass, "name"}, {AotCoreSymToSym, mrb.symbolClass, "to_sym"},
		{AotCoreObjNot, mrb.objectClass, "!"},
		{AotCoreProcCall, mrb.procClass, "call"},
	} {
		reg(x.id, x.cls, x.name)
	}
	// module functions: the slot is for that receiver (Math, Array, Hash) and
	// its singleton class
	modFn := func(id AotCoreID, recv *RClass, name string) {
		if recv == nil {
			return
		}
		cls := mrb.ClassOf(recv.Value())
		mrb.aotCoreReg(&st.core[id], cls, name)
		st.core[id].recv = recv.Value()
	}
	modFn(AotCoreAryNew, ac, "new")
	modFn(AotCoreHashNew, hc, "new")
	if mv := mrb.constGetOpt(mrb.objectClass, mrb.Intern("Math")); mv.Type() == MrbTTModule {
		m := mv.class()
		for _, x := range []struct {
			id   AotCoreID
			name string
		}{{AotCoreMathSqrt, "sqrt"}, {AotCoreMathSin, "sin"}, {AotCoreMathCos, "cos"}, {AotCoreMathTan, "tan"},
			{AotCoreMathLog, "log"}, {AotCoreMathLog2, "log2"}, {AotCoreMathLog10, "log10"},
			{AotCoreMathExp, "exp"}, {AotCoreMathHypot, "hypot"}} {
			modFn(x.id, m, x.name)
		}
	}
	idx := func(s AotIdxSlot, cls *RClass, name string) { mrb.aotCoreReg(&st.idx[s], cls, name) }
	idx(AotIdxAryAref, ac, "[]")
	idx(AotIdxHashAref, hc, "[]")
	idx(AotIdxStrAref, sc, "[]")
	idx(AotIdxAryAset, ac, "[]=")
	idx(AotIdxHashAset, hc, "[]=")
	idx(AotIdxStrAset, sc, "[]=")
	idx(AotIdxStrAdd, sc, "+")
	idx(AotIdxStrEq, sc, "==")
}

// inForce reports whether the slot's builtin is still what a lookup of its
// name from cls (its class, or a subclass's lookup start) finds.
func (mrb *MrbState) inForce(s *aotCoreSlot, cls *RClass) bool {
	if cls == s.seen && cls.serial == s.serial {
		return true
	}
	m, owner := mrb.FindMethod(cls, s.mid)
	if !m.Defined() || owner != s.owner || methodIdentity(m) != s.fn {
		return false
	}
	s.serial, s.seen = cls.serial, cls
	return true
}

// AotCoreOK reports whether calling core method id on recv runs the builtin:
// recv is an exact instance of its class (or the very module, for Math.sqrt
// and the like) and nothing redefined it.
func (mrb *MrbState) AotCoreOK(id AotCoreID, recv Value) bool {
	st := mrb.aot
	if st == nil || uint(id) >= uint(aotCoreCount) {
		return false
	}
	s := &st.core[id]
	if s.cls == nil {
		return false
	}
	if s.recv != 0 && recv != s.recv {
		return false
	}
	if mrb.ClassOf(recv) != s.cls {
		return false
	}
	return mrb.inForce(s, s.cls)
}

// AotCoreClassOK reports whether core method id is still the builtin.
func (mrb *MrbState) AotCoreClassOK(id AotCoreID) bool {
	st := mrb.aot
	if st == nil || uint(id) >= uint(aotCoreCount) {
		return false
	}
	s := &st.core[id]
	return s.cls != nil && mrb.inForce(s, s.cls)
}

// AotIdxOK reports whether recv is an exact instance of the slot's core class
// and its builtin is the method in force.
func (mrb *MrbState) AotIdxOK(slot AotIdxSlot, recv Value) bool {
	if recv.Immediate() || mrb.aot == nil {
		return false
	}
	s := &mrb.aot.idx[slot]
	if s.cls == nil {
		return false
	}
	var cid uint32
	if recv.Type() == MrbTTHash {
		cid = mrb.hashAt(uint32(recv >> 8)).classID
	} else if recv.Type() == MrbTTArray {
		cid = mrb.aryAt(uint32(recv >> 8)).classID
	} else {
		cid = mrb.classIDInline(recv)
	}
	return cid == classIDOf(s.cls) && mrb.inForce(s, s.cls)
}

// AotIdxArmed reports whether the slot's builtin is still the method in force.
func (mrb *MrbState) AotIdxArmed(slot AotIdxSlot) bool {
	if mrb.aot == nil {
		return false
	}
	s := &mrb.aot.idx[slot]
	return s.cls != nil && mrb.inForce(s, s.cls)
}

// AotIntrinsicID names a Go-extension method (goext/) that compiled code
// calls directly with cgo. This runtime calls it by name: every intrinsic
// fast path falls back to a call.
type AotIntrinsicID int

const (
	AotIntrinsicFastBlank AotIntrinsicID = iota
	AotIntrinsicFastBlankAs
	AotIntrinsicEscapeHTML
	AotIntrinsicEscapeURL
	AotIntrinsicXXH32
	AotIntrinsicXXH64
	AotIntrinsicZstdCompress
	AotIntrinsicZstdDecompress
	AotIntrinsicBrotliDeflate
	AotIntrinsicBrotliInflate
	AotIntrinsicOjStrictLoad
	AotIntrinsicOjDump
)

// AotIntrinsicOK reports whether a Go-extension intrinsic applies (never here).
func (mrb *MrbState) AotIntrinsicOK(id AotIntrinsicID, recv Value) bool { return false }

// The registrations of a Go gem's intrinsics (goaot.go) do nothing here.
func (mrb *MrbState) AotRegisterInstanceIntrinsic(AotIntrinsicID, *RClass, MrbSym) {}
func (mrb *MrbState) AotRegisterModuleIntrinsic(AotIntrinsicID, *RClass, MrbSym)   {}
func (mrb *MrbState) AotSetIntrinsicFlag(AotIntrinsicID, bool)                     {}

// AotIntrinsicFlag reads an intrinsic's runtime flag.
func (mrb *MrbState) AotIntrinsicFlag(id AotIntrinsicID) bool { return false }

// AotIsA is Kernel#is_a? while it is the builtin.
func (mrb *MrbState) AotIsA(recv, mod Value) (Value, bool) {
	st := mrb.aot
	if st == nil {
		return nilValue, false
	}
	s := &st.core[AotCoreObjIsA]
	if s.cls == nil || !mrb.inForce(s, mrb.ClassOf(recv)) {
		return nilValue, false
	}
	c := mod.Class()
	if c == nil {
		return nilValue, false
	}
	return BoolValue(mrb.IsKindOf(recv, c)), true
}

// AotRescueP is the class test of a rescue clause.
func (mrb *MrbState) AotRescueP(exc, mod Value) (Value, bool) {
	if mod.Type() != MrbTTClass && mod.Type() != MrbTTModule {
		return nilValue, false
	}
	if m, _ := mrb.FindMethod(mrb.ClassOf(mod), mrb.sym.eqq); m.rubyCode() {
		return nilValue, false // AotOpRescueP calls it
	}
	return BoolValue(exc.Type() != MrbTTBreak && mrb.IsKindOf(exc, mod.class())), true
}

// AotNilP is nil? while it is the builtin.
func (mrb *MrbState) AotNilP(recv Value) (Value, bool) {
	st := mrb.aot
	if st == nil {
		return nilValue, false
	}
	var s *aotCoreSlot
	switch {
	case recv.IsNil():
		s = &st.core[AotCoreNilNilP]
	case recv.IsTrue():
		s = &st.core[AotCoreTrueNilP]
	case recv.Type() == MrbTTFalse:
		s = &st.core[AotCoreFalseNilP]
	default:
		s = &st.core[AotCoreObjNilP]
	}
	if s.cls == nil || !mrb.inForce(s, mrb.ClassOf(recv)) {
		return nilValue, false
	}
	return BoolValue(recv.IsNil()), true
}

// --- AotOp: primitive operations that can raise ---------------------------------------

// AotOp codes.
const (
	AotOpConstGet = iota + 1
	AotOpConstSet
	AotOpCVGet
	AotOpCVSet
	AotOpIVSet
	AotOpDefineClass
	AotOpDefineModule
	AotOpSingletonClass
	AotOpAryCat
	AotOpAryPush
	AotOpArySplat
	AotOpArySet
	AotOpHashSet
	AotOpHashGet
	AotOpHashCat
	AotOpStrCat
	AotOpRangeNew
	AotOpIntern
	AotOpAlias
	AotOpUndef
	AotOpToProc
	AotOpRescueP
	AotOpGVSet
	AotOpArgnumError
	AotOpRaise
	AotOpYield
	AotOpMethodAdded
	AotOpNoMatch
	AotOpLocalJump
	AotOpHashDup
	AotOpKArg
	AotOpKeyEnd
	AotOpEnsureAry
	AotOpEnsureHash
	AotOpEnsureStr
	AotOpNoBlockError
	AotOpConstGetVM
)

// AotOp performs a primitive operation; an exception is left pending.
func (mrb *MrbState) AotOp(op int, a, b, c Value, sym MrbSym) Value {
	v, err := mrb.aotOp(op, a, b, c, sym)
	if err != nil {
		mrb.exc = mrb.errExc(err)
		return nilValue
	}
	return v
}

func (mrb *MrbState) aotClassArg(v Value) (*RClass, error) {
	if c := v.Class(); c != nil {
		return c, nil
	}
	return nil, mrb.errorf(mrb.typeError, "%s is not a class/module", mrb.inspectString(v))
}

func (mrb *MrbState) aotOp(op int, a, b, c Value, sym MrbSym) (Value, error) {
	switch op {
	case AotOpConstGet:
		k, err := mrb.aotClassArg(a)
		if err != nil {
			return nilValue, err
		}
		return mrb.ConstGet(k, sym)
	case AotOpConstGetVM:
		k, err := mrb.aotClassArg(a)
		if err != nil {
			return nilValue, err
		}
		if v := mrb.constGetOpt(k, sym); !v.IsUndef() {
			return v, nil
		}
		if v, ok := mrb.objectClass.iv.get(sym); ok {
			return v, nil
		}
		return mrb.constMissing(k, sym)
	case AotOpConstSet:
		k, err := mrb.aotClassArg(a)
		if err != nil {
			return nilValue, err
		}
		mrb.ConstSet(k, sym, b)
		return b, nil
	case AotOpCVGet:
		k, err := mrb.aotClassArg(a)
		if err != nil {
			return nilValue, err
		}
		return mrb.aotCVGet(k, sym)
	case AotOpCVSet:
		k, err := mrb.aotClassArg(a)
		if err != nil {
			return nilValue, err
		}
		mrb.aotCVSet(k, sym, b)
		return b, nil
	case AotOpIVSet:
		return b, mrb.IVSet(a, sym, b)
	case AotOpDefineClass:
		k, err := mrb.defineClassVM(a, b, sym)
		if err != nil {
			return nilValue, err
		}
		return k.Value(), nil
	case AotOpDefineModule:
		k, err := mrb.defineModuleVM(a, sym)
		if err != nil {
			return nilValue, err
		}
		return k.Value(), nil
	case AotOpSingletonClass:
		k, err := mrb.SingletonClass(a)
		if err != nil {
			return nilValue, err
		}
		return k.Value(), nil
	case AotOpAryCat:
		if a.IsNil() {
			if allocStatEnabled {
				aryStatTag = "catNew"
			}
			return mrb.splat(b)
		}
		// an Array's elements go in directly: no copy of it first
		splat := b
		if b.Type() != MrbTTArray {
			if allocStatEnabled {
				aryStatTag = "catTmp"
			}
			var err error
			if splat, err = mrb.splat(b); err != nil {
				return nilValue, err
			}
		}
		if a.Type() != MrbTTArray {
			return nilValue, mrb.errorf(mrb.typeError, "expected Array")
		}
		if a.basic().frozen {
			return nilValue, mrb.frozenErr(a)
		}
		mrb.aryPushSlice(mrb.ary(a), mrb.arySlice(mrb.ary(splat)))
		return a, nil
	case AotOpAryPush:
		if a.Type() != MrbTTArray {
			return nilValue, mrb.errorf(mrb.typeError, "expected Array")
		}
		if a.basic().frozen {
			return nilValue, mrb.frozenErr(a)
		}
		mrb.aryPushVal(mrb.ary(a), b)
		return a, nil
	case AotOpArySplat:
		return mrb.splat(a)
	case AotOpArySet:
		if a.Type() != MrbTTArray {
			return nilValue, mrb.errorf(mrb.typeError, "expected Array")
		}
		if a.basic().frozen {
			return nilValue, mrb.frozenErr(a)
		}
		ary := a.ary()
		i := int(c.Int())
		if i < 0 {
			i += len(ary.slice())
			if i < 0 {
				return nilValue, mrb.aryIndexTooSmall(c.Int(), len(ary.slice()))
			}
		}
		mrb.arySet(ary, i, b)
		return b, nil
	case AotOpHashSet:
		if a.Type() != MrbTTHash {
			return nilValue, mrb.errorf(mrb.typeError, "expected Hash")
		}
		if a.basic().frozen {
			return nilValue, mrb.frozenErr(a)
		}
		if h := a.hash(); h.iter > 0 {
			if err := h.addErr(mrb, b); err != nil {
				return nilValue, err
			}
		}
		a.hash().set(mrb, b, c)
		if mrb.exc != nil {
			err := mrb.rubyError(mrb.exc)
			mrb.exc = nil
			return nilValue, err
		}
		return c, nil
	case AotOpHashGet:
		return mrb.aotHashGet(a, b)
	case AotOpHashCat:
		if b.IsNil() {
			return a, nil
		}
		if a.Type() != MrbTTHash {
			return nilValue, mrb.errorf(mrb.typeError, "expected Hash")
		}
		src := b
		if src.Type() != MrbTTHash {
			v, err := mrb.convertType(src, MrbTTHash, "Hash", "to_hash")
			if err != nil {
				return nilValue, err
			}
			src = v
		}
		a.hash().splat(mrb, src.hash())
		return a, nil
	case AotOpStrCat:
		if a.Type() != MrbTTString {
			return nilValue, mrb.errorf(mrb.typeError, "expected String")
		}
		if err := mrb.strCatValue(a.str(), b); err != nil {
			return nilValue, err
		}
		return a, nil
	case AotOpRangeNew:
		if err := mrb.rangeCheck(a, b); err != nil {
			return nilValue, err
		}
		return mrb.RangeNew(a, b, c.Truthy()), nil
	case AotOpIntern:
		if a.Type() != MrbTTString {
			return nilValue, mrb.errorf(mrb.typeError, "expected String")
		}
		return SymbolValue(mrb.InternBytes(a.Bytes())), nil
	case AotOpAlias:
		k, err := mrb.aotClassArg(a)
		if err != nil {
			return nilValue, err
		}
		if err := mrb.AliasMethod(k, sym, b.Sym()); err != nil {
			return nilValue, err
		}
		mrb.noteRedefinition(k, sym)
		return nilValue, nil
	case AotOpUndef:
		k, err := mrb.aotClassArg(a)
		if err != nil {
			return nilValue, err
		}
		mrb.UndefMethod(k, sym)
		mrb.noteRedefinition(k, sym)
		return nilValue, nil
	case AotOpToProc:
		if a.IsNil() || a.Type() == MrbTTProc {
			return a, nil
		}
		return mrb.toProc(a)
	case AotOpRescueP:
		if b.Type() != MrbTTClass && b.Type() != MrbTTModule && b.Type() != MrbTTSClass {
			return nilValue, mrb.errorf(mrb.typeError, "class or module required for rescue clause")
		}
		if a.Type() == MrbTTBreak {
			return falseValue, nil
		}
		ok, err := mrb.rescueMatch(a, b)
		return BoolValue(ok), err
	case AotOpGVSet:
		return a, mrb.gvAssign(sym, a)
	case AotOpArgnumError:
		return nilValue, mrb.argnumErrorRange(int(a.Int()), int(b.Int()), int(c.Int()))
	case AotOpRaise:
		if a.IsNil() {
			mrb.exc = nil
		} else {
			mrb.exc = a.basic()
		}
		return nilValue, nil
	case AotOpYield:
		v, err := mrb.AotYield(a, b.Array())
		if err != nil {
			e := mrb.exc
			mrb.exc = nil
			return nilValue, mrb.rubyError(e)
		}
		return v, nil
	case AotOpMethodAdded:
		return nilValue, nil
	case AotOpNoMatch:
		return nilValue, mrb.errorf(mrb.errClass("NoMatchingPatternError", mrb.standardError), "pattern not matched")
	case AotOpLocalJump:
		return nilValue, mrb.errorf(mrb.localJumpError, "%s", a.String())
	case AotOpHashDup:
		if a.Type() != MrbTTHash {
			return nilValue, mrb.errorf(mrb.typeError, "expected Hash")
		}
		return mrb.hashDup(a), nil
	case AotOpKArg:
		k := SymbolValue(sym)
		if a.Type() == MrbTTHash {
			if v, ok := a.hash().delete(mrb, k); ok {
				return mrb.takenOut(v), nil
			}
		}
		return nilValue, mrb.errorf(mrb.argumentError, "missing keyword: %s", mrb.inspectString(k))
	case AotOpKeyEnd:
		if a.Type() == MrbTTHash && a.hash().size() > 0 {
			h := a.hash()
			msg := "unknown keyword: "
			if h.size() > 1 {
				msg = "unknown keywords: "
			}
			first := true
			h.each(func(k, _ Value) bool {
				if !first {
					msg += ", "
				}
				first = false
				msg += mrb.inspectString(k)
				return true
			})
			return nilValue, mrb.errorf(mrb.argumentError, "%s", msg)
		}
		return nilValue, nil
	case AotOpEnsureAry:
		if a.Type() != MrbTTArray {
			return nilValue, mrb.errorf(mrb.typeError, "%s cannot be converted to Array", mrb.ClassName(mrb.ObjClass(a)))
		}
		return a, nil
	case AotOpEnsureHash:
		if a.Type() != MrbTTHash {
			return nilValue, mrb.errorf(mrb.typeError, "%s cannot be converted to Hash", mrb.ClassName(mrb.ObjClass(a)))
		}
		return a, nil
	case AotOpEnsureStr:
		if a.Type() != MrbTTString {
			return nilValue, mrb.errorf(mrb.typeError, "%s cannot be converted to String", mrb.ClassName(mrb.ObjClass(a)))
		}
		return a, nil
	case AotOpNoBlockError:
		return nilValue, mrb.errorf(mrb.argumentError, "no block accepted")
	}
	return nilValue, nil
}

// --- constants and class variables ------------------------------------------------

const aotConstCacheSize = 256

// aotConstEntry caches a constant lookup from a lexical scope, valid while
// constSerial is unchanged (a constant set or a module included moves it).
type aotConstEntry struct {
	cref   *AotCref
	sym    MrbSym
	serial uint32
	val    Value
}

func aotConstHash(cref *AotCref, sym MrbSym) int {
	x := uint32(uintptr(unsafe.Pointer(cref))>>4) ^ uint32(sym)*0x9e3779b1
	x ^= x >> 15
	return int(x & (aotConstCacheSize - 1))
}

// aotConstLookup resolves a bare constant from scope cref: the lexical
// classes innermost first, then the ancestry of the innermost, then Object
// (mrb_vm_const_get, as vmConstGet does from a frame). An autoload pending
// in a lexical class or an ancestor is required on the way, as there; err
// is what that require raised.
// aotCrefClass is the innermost class of a compiled lexical scope, the one
// a missing constant is reported in (Object at the top level).
func (mrb *MrbState) aotCrefClass(cref *AotCref) *RClass {
	for c := cref; c != nil; c = c.Up {
		if tc := c.Class.Class(); tc != nil {
			return tc
		}
	}
	return mrb.objectClass
}

func (mrb *MrbState) aotConstLookup(cref *AotCref, sym MrbSym) (Value, bool, error) {
	var base *RClass
	for c := cref; c != nil; c = c.Up {
		tc := c.Class.Class()
		if tc == nil {
			continue
		}
		if base == nil {
			base = tc
			if tc.tt == MrbTTSClass {
				tc.constScope = true
			}
		}
		if tc == mrb.objectClass {
			break
		}
		if v, ok := tc.iv.get(sym); ok {
			return v, true, nil
		}
		if err := mrb.triggerAutoload(tc, sym); err != nil {
			return nilValue, false, err
		}
		if v, ok := tc.iv.get(sym); ok {
			return v, true, nil
		}
	}
	if base == nil {
		base = mrb.objectClass
	}
	v, err := mrb.constGetOptErr(base, sym)
	if err != nil {
		return nilValue, false, err
	}
	if !v.IsUndef() {
		return v, true, nil
	}
	if v, ok := mrb.objectClass.iv.get(sym); ok {
		return v, true, nil
	}
	return nilValue, false, nil
}

// AotConstGet looks a constant up from cx's lexical scope (pending NameError
// when missing).
func (mrb *MrbState) AotConstGet(cx *AotCtx, sym MrbSym) Value {
	var cref *AotCref
	if cx != nil {
		cref = cx.Cref
	}
	st := mrb.aot
	e := &st.consts[aotConstHash(cref, sym)]
	if e.cref == cref && e.sym == sym && e.serial == mrb.constSerial {
		return e.val
	}
	v, ok, err := mrb.aotConstLookup(cref, sym)
	if err != nil {
		mrb.exc = mrb.errExc(err)
		return nilValue
	}
	if !ok {
		// const_missing's answer is not cached: it runs for each read
		v, err := mrb.constMissing(mrb.aotCrefClass(cref), sym)
		if err != nil {
			mrb.exc = mrb.errExc(err)
		}
		return v
	}
	mrb.pinNursery(v)
	for cr := cref; cr != nil; cr = cr.Up {
		mrb.pinNursery(cr.Class)
	}
	*e = aotConstEntry{cref: cref, sym: sym, serial: mrb.constSerial, val: v}
	return v
}

// aotScopedConst caches Base::Name for one site: the base class and the
// constant serial it was read at.
type aotScopedConst struct {
	base   *RClass
	sym    MrbSym
	serial uint32
	val    Value
}

// AotScopedConstGetIC is Base::Name (OpGETMCNST) behind the site's cache.
// A singleton-class base is not cached: extending its object need not
// move the constant serial.
func (mrb *MrbState) AotScopedConstGetIC(base Value, sym MrbSym, ic *AotIC) Value {
	k := base.Class()
	if k != nil && ic.ext != nil {
		if mc := &ic.ext.mc; mc.base == k && mc.sym == sym && mc.serial == mrb.constSerial {
			return mc.val
		}
	}
	if k == nil {
		return mrb.AotOp(AotOpConstGet, base, nilValue, nilValue, sym)
	}
	v, err := mrb.constGetOptErr(k, sym)
	if err != nil {
		mrb.exc = mrb.errExc(err)
		return nilValue
	}
	if v.IsUndef() {
		// const_missing's answer is not cached: it runs for each read
		v, err = mrb.constMissing(k, sym)
		if err != nil {
			mrb.exc = mrb.errExc(err)
		}
		return v
	}
	if k.tt != MrbTTSClass {
		mrb.pinNursery(v)
		mrb.pinNursery(k.val)
		ic.ensureExt().mc = aotScopedConst{base: k, sym: sym, serial: mrb.constSerial, val: v}
	}
	return v
}

// AotConstGetIC looks a constant up using a per-call-site inline cache.
func (mrb *MrbState) AotConstGetIC(cx *AotCtx, sym MrbSym, ic *AotIC) Value {
	var cref *AotCref
	if cx != nil {
		cref = cx.Cref
	}
	if ic.ext != nil && ic.ext.cc.serial == mrb.constSerial && ic.ext.cc.cref == cref && ic.ext.cc.sym == sym {
		return ic.ext.cc.val
	}
	v := mrb.AotConstGet(cx, sym)
	if mrb.exc == nil {
		mrb.pinNursery(v)
		for cr := cref; cr != nil; cr = cr.Up {
			mrb.pinNursery(cr.Class)
		}
		ic.ensureExt().cc = aotConstEntry{cref: cref, sym: sym, serial: mrb.constSerial, val: v}
	}
	return v
}

// AotConstPeek reads a constant without raising.
func (mrb *MrbState) AotConstPeek(cx *AotCtx, sym MrbSym) (Value, bool) {
	var cref *AotCref
	if cx != nil {
		cref = cx.Cref
	}
	v, ok, err := mrb.aotConstLookup(cref, sym)
	if err != nil {
		mrb.exc = mrb.errExc(err)
		return nilValue, false
	}
	return v, ok
}

// AotConstSet sets a constant in the innermost lexical class.
func (mrb *MrbState) AotConstSet(cx *AotCtx, sym MrbSym, v Value) {
	mrb.ConstSet(mrb.AotCrefClass(cx).class(), sym, v)
}

// AotCoreConstOK reports whether constant sym is the receiver of core slot
// id and its builtin is in force (Math.sqrt and the like).
func (mrb *MrbState) AotCoreConstOK(cx *AotCtx, sym MrbSym, id AotCoreID) bool {
	v, ok := mrb.AotConstPeek(cx, sym)
	return ok && mrb.AotCoreOK(id, v)
}

// AotConstMethodOK reports whether constant clsSym's method mid is the
// compiled method at slot.
func (mrb *MrbState) AotConstMethodOK(cx *AotCtx, clsSym, mid MrbSym, slot int) bool {
	v, ok := mrb.AotConstPeek(cx, clsSym)
	return ok && mrb.AotCompiledMethodOK(v, mid, slot)
}

// aotCVBase is the class whose class variables code in scope cx uses.
func (mrb *MrbState) aotCVBase(cx *AotCtx) *RClass {
	c := mrb.AotCrefClass(cx).Class()
	for c != nil && (c.tt == MrbTTSClass || c.tt == MrbTTIClass) {
		if c.tt == MrbTTSClass {
			if ac := c.attached.Class(); ac != nil {
				c = ac
				continue
			}
		}
		c = c.super
	}
	if c == nil {
		c = mrb.objectClass
	}
	return c
}

func (mrb *MrbState) aotCVGet(c *RClass, k MrbSym) (Value, error) {
	for x := c; x != nil; x = x.super {
		if v, ok := x.iv.get(k); ok {
			return v, nil
		}
	}
	return nilValue, mrb.errorf(mrb.nameError, "uninitialized class variable %s in %s", mrb.Name(k), mrb.ClassName(c))
}

func (mrb *MrbState) aotCVSet(c *RClass, k MrbSym, v Value) {
	for x := c; x != nil; x = x.super {
		if _, ok := x.iv.get(k); ok {
			x.iv.set(mrb, k, v)
			return
		}
	}
	mrb.ivSetBasic(&c.RBasic, k, v)
}

// AotCVGet reads a class variable (pending NameError when missing).
func (mrb *MrbState) AotCVGet(cx *AotCtx, self Value, sym MrbSym) Value {
	v, err := mrb.aotCVGet(mrb.aotCVBase(cx), sym)
	if err != nil {
		mrb.exc = mrb.errExc(err)
	}
	return v
}

// AotCVSet sets a class variable.
func (mrb *MrbState) AotCVSet(cx *AotCtx, self Value, sym MrbSym, v Value) {
	mrb.aotCVSet(mrb.aotCVBase(cx), sym, v)
}

// AotGVGet reads a global variable.
func (mrb *MrbState) AotGVGet(sym MrbSym) Value { return mrb.GVGet(sym) }

// --- defined? ------------------------------------------------------------------------

func (mrb *MrbState) aotDefinedStr(ok bool, s string) Value {
	if ok {
		return mrb.StrNew(s)
	}
	return nilValue
}

// AotDefinedConst is defined?(Const) in cx's scope.
func (mrb *MrbState) AotDefinedConst(cx *AotCtx, sym Value) Value {
	if !sym.IsSym() {
		return nilValue
	}
	_, ok := mrb.AotConstPeek(cx, sym.Sym())
	return mrb.aotDefinedStr(ok, "constant")
}

// AotDefinedConstPath is defined?(A::B::C); start is the value of the
// expression before the first ::, nil when the path starts with a bare name.
func (mrb *MrbState) AotDefinedConstPath(cx *AotCtx, start, path Value) Value {
	names := path.Array()
	if len(names) == 0 || !names[0].IsSym() {
		return nilValue
	}
	outer := start
	i := 0
	if start.IsNil() {
		v, ok := mrb.AotConstPeek(cx, names[0].Sym())
		if !ok {
			return nilValue
		}
		outer, i = v, 1
	}
	for ; i < len(names); i++ {
		c := outer.Class()
		if c == nil || !names[i].IsSym() {
			return nilValue
		}
		// the last name counts while its autoload is pending (not loaded),
		// as the interpreter's kernelDefinedConstPath
		if i == len(names)-1 {
			if mrb.constHolder(c, names[i].Sym(), true) == nil {
				return nilValue
			}
			break
		}
		v := mrb.constGetOpt(c, names[i].Sym())
		if v.IsUndef() {
			return nilValue
		}
		outer = v
	}
	return mrb.aotDefinedStr(true, "constant")
}

// AotDefinedCVar is defined?(@@var).
func (mrb *MrbState) AotDefinedCVar(cx *AotCtx, self, sym Value) Value {
	if !sym.IsSym() {
		return nilValue
	}
	_, err := mrb.aotCVGet(mrb.aotCVBase(cx), sym.Sym())
	return mrb.aotDefinedStr(err == nil, "class variable")
}

// AotDefinedSuper is defined?(super).
func (mrb *MrbState) AotDefinedSuper(cx *AotCtx) Value {
	if cx == nil {
		return nilValue
	}
	return mrb.definedSuper((*RClass)(cx.Super), cx.Mid)
}

func (mrb *MrbState) definedSuper(owner *RClass, mid MrbSym) Value {
	if owner == nil || owner.super == nil || mid == 0 {
		return nilValue
	}
	m, _ := mrb.FindMethod(owner.super, mid)
	return mrb.aotDefinedStr(m.Defined(), "super")
}

// AotDefinedYield is defined?(yield).
func (mrb *MrbState) AotDefinedYield(blk Value) Value {
	return mrb.aotDefinedStr(!blk.IsNil(), "yield")
}

// --- instance variables ----------------------------------------------------------

// AotIVGet reads an instance variable.
func (mrb *MrbState) AotIVGet(obj Value, sym MrbSym) Value { return mrb.IVGet(obj, sym) }

// AotIVGetIC reads an instance variable through the site's cache.
func (mrb *MrbState) AotIVGetIC(obj Value, sym MrbSym, ic *AotIC) Value {
	if v, ok := mrb.AotSelfObj(obj).AotIV(mrb, ic); ok {
		return v
	}
	return mrb.AotIVMiss(obj, sym, ic)
}

// AotIVGetShaped reads an instance variable of a plain object.
func (mrb *MrbState) AotIVGetShaped(obj Value, sym MrbSym) (Value, bool) {
	if obj.Type() != MrbTTObject {
		return nilValue, false
	}
	v, _ := mrb.objIVGet(obj, sym)
	return v, true
}

// AotIVSetFastIC writes an instance variable of an unfrozen plain object
// through the site's cache; false sends the caller to AotOpIVSet.
func (mrb *MrbState) AotIVSetFastIC(obj Value, sym MrbSym, val Value, ic *AotIC) bool {
	if opStatEnabled {
		opStatPaths[pathIVSetIC]++
	}
	// setIV's hits, with one look at the object. A new variable that needs
	// more room than the object has goes to setIV, which also notes the
	// class's new size (ivHint)
	if x := ic.ext; x != nil && obj != 0 && obj&0xff == Value(MrbTTObject)<<3 && uint16(obj>>52) == mrb.stateID {
		o := mrb.objAt(uint32(obj >> 8))
		c := &x.ivc
		if !o.frozen && c.name == sym {
			sid := o.shapeID
			if sid == c.shapeID && sid != 0 {
				mrb.objSetSlot(o, int(c.idx), val)
				if val&7 == 0 && val != 0 {
					mrb.wb(&o.RBasic, val)
				}
				return true
			}
			if sid == c.fromID && c.toID != 0 {
				if o.extIdx == 0 {
					if int(o.ivLen) < objInlineCap {
						o.slots[o.ivLen] = val
						o.ivLen++
						o.shapeID = c.toID
						if val&7 == 0 && val != 0 {
							mrb.wb(&o.RBasic, val)
						}
						return true
					}
				} else if buf := mrb.objIVExt[o.extIdx]; int(o.ivLen) < cap(buf) {
					buf = buf[:o.ivLen+1]
					buf[o.ivLen] = val
					mrb.objIVExt[o.extIdx] = buf
					o.ivLen++
					o.shapeID = c.toID
					if val&7 == 0 && val != 0 {
						mrb.wb(&o.RBasic, val)
					}
					return true
				}
			}
		}
	}
	if obj.Type() != MrbTTObject || mrb.obj(obj).frozen {
		return false
	}
	return mrb.setIV(&ic.ensureExt().ivc, obj, sym, val) == nil
}

// AotIVSetImmediate writes an instance variable of an unfrozen plain object.
func (mrb *MrbState) AotIVSetImmediate(obj Value, sym MrbSym, val Value) bool {
	if obj.Type() != MrbTTObject || obj.obj().frozen {
		return false
	}
	mrb.ivSetBasic(obj.basic(), sym, val)
	return true
}

// AotIVSetFast is AotIVSetImmediate.
func (mrb *MrbState) AotIVSetFast(obj Value, sym MrbSym, val Value) bool {
	return mrb.AotIVSetImmediate(obj, sym, val)
}

// AotShapedBase returns a plain object's variable table and shape, for typed
// code that reads instance variables by slot.
func (mrb *MrbState) AotShapedBase(obj Value) (unsafe.Pointer, unsafe.Pointer, bool) {
	if obj.Type() != MrbTTObject {
		return nil, nil, false
	}
	o := mrb.obj(obj)
	vals := mrb.objVals(o)
	return unsafe.Pointer(unsafe.SliceData(vals)), unsafe.Pointer(shapeByID(o.shapeID)), true
}

// AotShapedBaseMutable is AotShapedBase for an unfrozen object.
func (mrb *MrbState) AotShapedBaseMutable(obj Value) (unsafe.Pointer, unsafe.Pointer, bool) {
	if obj.Type() != MrbTTObject || mrb.obj(obj).frozen {
		return nil, nil, false
	}
	return mrb.AotShapedBase(obj)
}

// AotShapedSlot is the slot of sym in a shape, or -1.
func (mrb *MrbState) AotShapedSlot(shapePtr unsafe.Pointer, sym MrbSym) int {
	return (*shape)(shapePtr).slot(sym)
}

// AotShapedRead reads slot idx of a variable table.
func (mrb *MrbState) AotShapedRead(valsPtr unsafe.Pointer, idx int) Value {
	return *(*Value)(unsafe.Add(valsPtr, uintptr(idx)*unsafe.Sizeof(Value(0))))
}

// AotShapedWriteUnchecked writes slot idx of a variable table.
func (mrb *MrbState) AotShapedWriteUnchecked(valsPtr unsafe.Pointer, idx int, v Value) {
	*(*Value)(unsafe.Add(valsPtr, uintptr(idx)*unsafe.Sizeof(Value(0)))) = v
}

// AotShapedWriteImm writes slot idx of obj's variable table.
func (mrb *MrbState) AotShapedWriteImm(obj Value, valsPtr unsafe.Pointer, idx int, v Value) bool {
	*(*Value)(unsafe.Add(valsPtr, uintptr(idx)*unsafe.Sizeof(Value(0)))) = v
	return true
}

// --- Arrays ------------------------------------------------------------------------

// AotAryNew makes an Array of a copy of vals.
func (mrb *MrbState) AotAryNew(vals ...Value) Value { return mrb.AryNewFrom(vals) }

// AotAryNewCapa makes an empty Array with room for n elements.
func (mrb *MrbState) AotAryNewCapa(n int) Value { return mrb.AryNewCapa(n) }

// AotAryLen is the length of an Array (0 for anything else).
func (mrb *MrbState) AotAryLen(ary Value) int {
	if ary.Type() != MrbTTArray {
		return 0
	}
	return len(ary.ary().slice())
}

// AotAryRef is ary[i] (nil out of range).
func (mrb *MrbState) AotAryRef(ary Value, i int) Value {
	if ary.Type() != MrbTTArray {
		return nilValue
	}
	return aryEntry(ary.ary().slice(), i)
}

// AotAryRefRaw is ary[i] and whether i was in range.
func (mrb *MrbState) AotAryRefRaw(ary Value, i int) (Value, bool) {
	if ary.Type() != MrbTTArray {
		return nilValue, false
	}
	a := ary.ary().slice()
	if i < 0 {
		i += len(a)
	}
	if i < 0 || i >= len(a) {
		return nilValue, false
	}
	return a[i], true
}

// AotAryValues returns a copy of the elements (a splat), or [ary].
func (mrb *MrbState) AotAryValues(ary Value) []Value {
	if ary.Type() != MrbTTArray {
		return []Value{ary}
	}
	return append([]Value(nil), ary.ary().slice()...)
}

// AotAryPushFast appends v (FrozenError pending for a frozen Array).
func (mrb *MrbState) AotAryPushFast(ary, v Value) {
	if ary.Type() != MrbTTArray {
		mrb.Raise(mrb.typeError, "expected Array")
		return
	}
	if ary.basic().frozen {
		mrb.exc = mrb.errExc(mrb.frozenErr(ary))
		return
	}
	mrb.aryPushVal(mrb.ary(ary), v)
}

func (mrb *MrbState) aotPlainAry(ary Value, mutable bool) *RArray {
	if ary.Type() != MrbTTArray || ary.basic().classID != classIDOf(mrb.arrayClass) || mutable && ary.basic().frozen {
		return nil
	}
	return mrb.ary(ary)
}

// AotAryCapaSlice returns the elements of a plain unfrozen Array over its
// whole capacity (AotArySetLen sets the length after filling).
func (mrb *MrbState) AotAryCapaSlice(ary Value) ([]Value, bool) {
	a := mrb.aotPlainAry(ary, true)
	if a == nil {
		return nil, false
	}
	if a.bufIdx == 0 {
		return a.inline[:], true
	}
	buf := mrb.aryBufs[a.bufIdx]
	return buf[:cap(buf)], true
}

// aotReserveMax bounds one reservation (elements): a loop that raises early
// must not have allocated room for a billion pushes.
const aotReserveMax = 1 << 20

// AotAryReserve makes room for n more elements in a plain unfrozen Array
// that a compiled loop is about to push onto n times, so the pushes do not
// reallocate (codegen.go emitPushReserve). It changes nothing visible.
func (mrb *MrbState) AotAryReserve(ary Value, n int64) {
	a := mrb.aotPlainAry(ary, true)
	if a == nil || n <= 0 {
		return
	}
	mrb.aryReserve(a, int(min(n, aotReserveMax)))
}

// AotArySetLen sets the length of an Array (n <= capacity).
func (mrb *MrbState) AotArySetLen(ary Value, n int) {
	a := mrb.ary(ary)
	if a.bufIdx == 0 {
		a.alen = uint32(n)
		mrb.wbSlice(&a.RBasic, a.inline[:n])
		return
	}
	buf := mrb.aryBufs[a.bufIdx][:n]
	mrb.aryBufs[a.bufIdx] = buf
	a.alen = uint32(n)
	mrb.wbSlice(&a.RBasic, buf)
}

// AotArySlice returns the elements of a plain Array (read only).
func (mrb *MrbState) AotArySlice(ary Value) ([]Value, bool) {
	a := mrb.aotPlainAry(ary, false)
	if a == nil {
		return nil, false
	}
	return a.slice(), true
}

// AotArySliceMutable returns the elements of a plain unfrozen Array.
func (mrb *MrbState) AotArySliceMutable(ary Value) ([]Value, bool) {
	a := mrb.aotPlainAry(ary, true)
	if a == nil {
		return nil, false
	}
	return a.slice(), true
}

// AotIsPlainArray reports an instance of Array itself.
func (mrb *MrbState) AotIsPlainArray(v Value) bool {
	return v.Type() == MrbTTArray && v.basic().classID == classIDOf(mrb.arrayClass)
}

// AotIsPlainHash reports an instance of Hash itself.
func (mrb *MrbState) AotIsPlainHash(v Value) bool {
	return v.Type() == MrbTTHash && v.basic().classID == classIDOf(mrb.hashClass)
}

// AotAryFromInt64s makes an Array of Integers.
func (mrb *MrbState) AotAryFromInt64s(xs []int64) Value {
	vals := make([]Value, len(xs))
	for i, x := range xs {
		vals[i] = mrb.IntValue(x)
	}
	return mrb.aryValue(vals)
}

// AotAryFromBools makes an Array of true/false.
func (mrb *MrbState) AotAryFromBools(xs []bool) Value {
	vals := make([]Value, len(xs))
	for i, x := range xs {
		vals[i] = BoolValue(x)
	}
	return mrb.aryValue(vals)
}

// AotAryFromFloat64s makes an Array of Floats.
func (mrb *MrbState) AotAryFromFloat64s(xs []float64) Value {
	vals := make([]Value, len(xs))
	for i, x := range xs {
		vals[i] = mrb.FloatValue(x)
	}
	return mrb.aryValue(vals)
}

// --- Hashes ------------------------------------------------------------------------

// AotHashSize is the number of entries of a Hash.
func (mrb *MrbState) AotHashSize(h Value) int {
	if h.Type() != MrbTTHash {
		return 0
	}
	return h.hash().size()
}

// aotHashGet is Hash#[]: the value, else the default (proc).
func (mrb *MrbState) aotHashGet(hv, key Value) (Value, error) {
	if hv.Type() != MrbTTHash {
		return nilValue, mrb.errorf(mrb.typeError, "expected Hash")
	}
	h := hv.hash()
	if v, ok := h.get(mrb, key); ok {
		return v, nil
	}
	if mrb.exc != nil {
		err := mrb.rubyError(mrb.exc)
		mrb.exc = nil
		return nilValue, err
	}
	if h.defProcID != 0 {
		return mrb.Yield(h.defProcVal(mrb), hv, key)
	}
	return h.ifnone, nil
}

// AotHashGet is Hash#[] after compiled code checked it is the builtin.
func (mrb *MrbState) AotHashGet(hash, key Value) Value {
	if hash.Type() == MrbTTHash {
		h := mrb.hashAt(uint32(hash >> 8))
		if key.IsSym() && h.kind == hashSyms && h.ixIdx == 0 {
			ents := mrb.hashEntries(h)
			for i := range ents {
				if ents[i].k == key {
					return ents[i].v
				}
			}
			if h.defProcID == 0 {
				return h.ifnone
			}
		}
	}
	v, err := mrb.aotHashGet(hash, key)
	if err != nil {
		mrb.exc = mrb.errExc(err)
		return nilValue
	}
	return v
}

// AotHash0 makes an empty Hash without allocating a variadic slice.
func (mrb *MrbState) AotHash0() Value {
	return newHash(mrb).Value()
}

// AotHash1 makes a 1-entry Hash without allocating a variadic slice.
func (mrb *MrbState) AotHash1(k1, v1 Value) Value {
	h := newHash(mrb)
	if k1.IsSym() {
		h.inlineEnts[0] = hashEntry{k: k1, v: v1}
		h.elen = 1
		h.nlive = 1
		h.kind = hashSyms
		if mrb.nurseryStart != 0 {
			mrb.wb(&h.RBasic, v1)
		}
		return h.Value()
	}
	h.set(mrb, k1, v1)
	if mrb.exc != nil {
		return nilValue
	}
	return h.Value()
}

// AotHash2 makes a 2-entry Hash without allocating a variadic slice.
func (mrb *MrbState) AotHash2(k1, v1, k2, v2 Value) Value {
	h := newHash(mrb)
	if k1.IsSym() && k2.IsSym() && k1 != k2 {
		h.inlineEnts[0] = hashEntry{k: k1, v: v1}
		h.inlineEnts[1] = hashEntry{k: k2, v: v2}
		h.elen = 2
		h.nlive = 2
		h.kind = hashSyms
		if mrb.nurseryStart != 0 {
			mrb.wb(&h.RBasic, v1)
			mrb.wb(&h.RBasic, v2)
		}
		return h.Value()
	}
	h.set(mrb, k1, v1)
	if mrb.exc != nil {
		return nilValue
	}
	h.set(mrb, k2, v2)
	if mrb.exc != nil {
		return nilValue
	}
	return h.Value()
}

// AotHash3 makes a 3-entry Hash without allocating a variadic slice.
func (mrb *MrbState) AotHash3(k1, v1, k2, v2, k3, v3 Value) Value {
	h := newHash(mrb)
	if k1.IsSym() && k2.IsSym() && k3.IsSym() && k1 != k2 && k1 != k3 && k2 != k3 {
		h.inlineEnts[0] = hashEntry{k: k1, v: v1}
		h.inlineEnts[1] = hashEntry{k: k2, v: v2}
		h.inlineEnts[2] = hashEntry{k: k3, v: v3}
		h.elen = 3
		h.nlive = 3
		h.kind = hashSyms
		if mrb.nurseryStart != 0 {
			mrb.wb(&h.RBasic, v1)
			mrb.wb(&h.RBasic, v2)
			mrb.wb(&h.RBasic, v3)
		}
		return h.Value()
	}
	h.set(mrb, k1, v1)
	if mrb.exc != nil {
		return nilValue
	}
	h.set(mrb, k2, v2)
	if mrb.exc != nil {
		return nilValue
	}
	h.set(mrb, k3, v3)
	if mrb.exc != nil {
		return nilValue
	}
	return h.Value()
}

// AotHash4 makes a 4-entry Hash without allocating a variadic slice.
func (mrb *MrbState) AotHash4(k1, v1, k2, v2, k3, v3, k4, v4 Value) Value {
	h := newHash(mrb)
	if k1.IsSym() && k2.IsSym() && k3.IsSym() && k4.IsSym() &&
		k1 != k2 && k1 != k3 && k1 != k4 && k2 != k3 && k2 != k4 && k3 != k4 {
		h.inlineEnts[0] = hashEntry{k: k1, v: v1}
		h.inlineEnts[1] = hashEntry{k: k2, v: v2}
		h.inlineEnts[2] = hashEntry{k: k3, v: v3}
		h.inlineEnts[3] = hashEntry{k: k4, v: v4}
		h.elen = 4
		h.nlive = 4
		h.kind = hashSyms
		if mrb.nurseryStart != 0 {
			mrb.wb(&h.RBasic, v1)
			mrb.wb(&h.RBasic, v2)
			mrb.wb(&h.RBasic, v3)
			mrb.wb(&h.RBasic, v4)
		}
		return h.Value()
	}
	h.set(mrb, k1, v1)
	if mrb.exc != nil {
		return nilValue
	}
	h.set(mrb, k2, v2)
	if mrb.exc != nil {
		return nilValue
	}
	h.set(mrb, k3, v3)
	if mrb.exc != nil {
		return nilValue
	}
	h.set(mrb, k4, v4)
	if mrb.exc != nil {
		return nilValue
	}
	return h.Value()
}

// AotHashSet stores val under key.
func (mrb *MrbState) AotHashSet(hash, key, val Value) Value {
	return mrb.AotOp(AotOpHashSet, hash, key, val, 0)
}

// AotKwHash makes a Hash from key/value pairs.
func (mrb *MrbState) AotKwHash(kv ...Value) Value {
	h := newHashCap(mrb, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		h.set(mrb, kv[i], kv[i+1])
		if mrb.exc != nil {
			return nilValue
		}
	}
	return h.Value()
}

// AotKArgN is OP_KARG in a compiled method without **rest: the value of
// keyword sym, read without taking it out, so the caller's Hash is neither
// copied nor changed (AotEnter); n counts the keywords taken (AotKwExtra).
func (mrb *MrbState) AotKArgN(kdict Value, sym MrbSym, n int) (Value, int) {
	k := SymbolValue(sym)
	if kdict.Type() == MrbTTHash {
		if v, ok := kdict.hash().get(mrb, k); ok {
			return v, n + 1
		}
	}
	mrb.exc = mrb.errExc(mrb.errorf(mrb.argumentError, "missing keyword: %s", mrb.inspectString(k)))
	return nilValue, n
}

// AotKwExtra is OP_KEYEND for AotKArgN: whether kdict has keys beyond the
// n the method took (then AotUnknownKw raises).
func (mrb *MrbState) AotKwExtra(kdict Value, n int) bool {
	return kdict.Type() == MrbTTHash && kdict.hash().size() > n
}

// AotUnknownKw raises the ArgumentError naming the keys of kdict that are
// not among the method's keywords.
func (mrb *MrbState) AotUnknownKw(kdict Value, declared []MrbSym) {
	var unknown []string
	kdict.hash().each(func(k, _ Value) bool {
		if !k.IsSym() || !slices.Contains(declared, k.Sym()) {
			unknown = append(unknown, mrb.inspectString(k))
		}
		return true
	})
	mrb.raiseUnknownKeywords(unknown)
}

// AotHashAdd adds key/value pairs to a Hash in order.
func (mrb *MrbState) AotHashAdd(hash Value, kv []Value) {
	if hash.Type() != MrbTTHash {
		mrb.Raise(mrb.typeError, "expected Hash")
		return
	}
	h := hash.hash()
	if h.hasDefault() {
		h.ifnone, h.defProcID = nilValue, 0 // of a `**h` before
	}
	for i := 0; i+1 < len(kv) && mrb.exc == nil; i += 2 {
		h.set(mrb, kv[i], kv[i+1])
	}
}

// AotKeyP implements OP_KEY_P.
func (mrb *MrbState) AotKeyP(kdict Value, sym MrbSym) Value {
	if kdict.Type() != MrbTTHash {
		return falseValue
	}
	_, ok := kdict.hash().get(mrb, SymbolValue(sym))
	return BoolValue(ok)
}

// AotHashKeyPFast is Hash#key? for keys whose hashing runs no Ruby code.
func (mrb *MrbState) AotHashKeyPFast(h, key Value) (bool, bool) {
	if h.Type() != MrbTTHash {
		return false, false
	}
	switch key.Type() {
	case MrbTTSymbol, MrbTTInteger, MrbTTString, MrbTTTrue, MrbTTFalse:
	default:
		return false, false
	}
	_, ok := h.hash().get(mrb, key)
	return ok, true
}

// AotHashFromLocal makes a Hash of a compiled method's Go-owned local hash.
func (mrb *MrbState) AotHashFromLocal(keys []int64, skeys []string, symKeys bool, vi []int64, vf []float64, floatVals, hasDef bool, defI int64, defF float64) Value {
	n := len(keys) + len(skeys)
	h := newHashCap(mrb, n)
	for i := 0; i < n; i++ {
		var kv, vv Value
		switch {
		case len(skeys) > 0:
			kv = mrb.StrNew(skeys[i])
			kv.basic().frozen = true
		case symKeys:
			kv = SymbolValue(MrbSym(keys[i]))
		default:
			kv = mrb.IntValue(keys[i])
		}
		if floatVals {
			vv = mrb.FloatValue(vf[i])
		} else {
			vv = mrb.IntValue(vi[i])
		}
		h.set(mrb, kv, vv)
	}
	if hasDef {
		if floatVals {
			h.ifnone = mrb.FloatValue(defF)
		} else {
			h.ifnone = mrb.IntValue(defI)
		}
	}
	return h.Value()
}

// --- Ranges ------------------------------------------------------------------------

// AotRangeIntBounds returns the bounds of a plain Range of Integers.
func (mrb *MrbState) AotRangeIntBounds(v Value) (beg, end int64, excl, ok bool) {
	if v.Type() != MrbTTRange || v.basic().classID != classIDOf(mrb.rangeClass) {
		return 0, 0, false, false
	}
	r := v.rng()
	if !r.beg.IsInt() || !r.end.IsInt() {
		return 0, 0, false, false
	}
	return r.beg.Int(), r.end.Int(), r.excl, true
}

// --- Strings -----------------------------------------------------------------------

// AotStringBytes returns the bytes of a String (read only, not to be kept).
func (mrb *MrbState) AotStringBytes(v Value) ([]byte, bool) {
	if v.Type() != MrbTTString {
		return nil, false
	}
	return v.str().bytes(), true
}

// AotStrNew makes a String.
func (mrb *MrbState) AotStrNew(s string) Value { return mrb.StrNew(s) }

// StrNewStatic makes a String of a literal.
func (mrb *MrbState) StrNewStatic(s string) Value { return mrb.StrNew(s) }

// AotStrDup copies a String (a literal is a new String each time).
func (mrb *MrbState) AotStrDup(s Value) Value {
	if s.Type() != MrbTTString {
		return s
	}
	return mrb.StrNewBytes(s.str().bytes())
}

// AotFStringLiteral is a frozen literal ("lit".-@) in compiled code: the
// state's frozen String for proto's bytes while String#-@ is the builtin
// (as the interpreter's opFString), otherwise a copy of proto sent -@.
func (mrb *MrbState) AotFStringLiteral(self, proto Value, uminus MrbSym) (Value, error) {
	if proto.Type() == MrbTTString {
		rs := proto.str()
		e := &mrb.fstrLit[(uintptr(unsafe.Pointer(rs))>>4)&(uintptr(len(mrb.fstrLit))-1)]
		if e.proto == rs && mrb.strUminusOK() {
			return e.v, nil
		}
		if v, ok := mrb.fstringLiteral(rs.bytes()); ok {
			*e = fstrLitEntry{proto: rs, v: v}
			return v, nil
		}
	}
	return mrb.AotCall0(self, mrb.AotStrDup(proto), uminus, false)
}

type fstrLitEntry struct {
	proto *RString
	v     Value
}

// AotChillString does nothing: this runtime has no chilled strings, and the
// compiler no longer emits it (a compiled app does not chill literals). Kept
// for code generated before that (bench/pure_http/app/gen.go).
func (mrb *MrbState) AotChillString(s Value) {}

// AotBytesBinary makes a String of b.
func (mrb *MrbState) AotBytesBinary(b []byte) Value { return mrb.StrNewBytes(b) }

// AotIsPlainStr reports an instance of String itself.
func (mrb *MrbState) AotIsPlainStr(v Value) bool {
	return v.Type() == MrbTTString && v.basic().classID == classIDOf(mrb.stringClass)
}

// AotAppendInt appends the decimal digits of n to b.
func AotAppendInt(b []byte, n int64) []byte { return strconv.AppendInt(b, n, 10) }

// AotLocalStrSize is String#size of a local String's bytes; false when they
// are not valid UTF-8.
func AotLocalStrSize(b []byte) (int64, bool) {
	for _, c := range b {
		if c >= 0x80 {
			if !utf8.Valid(b) {
				return 0, false
			}
			return int64(utf8.RuneCount(b)), true
		}
	}
	return int64(len(b)), true
}

// AotStrFromLocal makes a String of a local String's bytes.
func (mrb *MrbState) AotStrFromLocal(b []byte, ascii bool) Value { return mrb.StrNewBytes(b) }

// AotIntToS is Integer#to_s of an Integer payload.
func (mrb *MrbState) AotIntToS(n int64) Value { return mrb.StrNew(strconv.FormatInt(n, 10)) }

// AotStrLen is String#length for binary or valid UTF-8 strings.
func (mrb *MrbState) AotStrLen(s Value) (int64, bool) {
	b, ok := mrb.AotStringBytes(s)
	if !ok {
		return 0, false
	}
	if StrBinary(s) || strASCII(s.str()) {
		return int64(len(b)), true
	}
	return AotLocalStrSize(b)
}

// AotStrGetbyte is String#getbyte: (byte, isInt, ok).
func (mrb *MrbState) AotStrGetbyte(s Value, idx int64) (int64, bool, bool) {
	b, ok := mrb.AotStringBytes(s)
	if !ok {
		return 0, false, false
	}
	n := int64(len(b))
	if idx < 0 {
		idx += n
	}
	if idx < 0 || idx >= n {
		return 0, false, true
	}
	return int64(b[idx]), true, true
}

// AotStrOrd is String#ord for a non-empty valid string.
func (mrb *MrbState) AotStrOrd(s Value) (int64, bool) {
	b, ok := mrb.AotStringBytes(s)
	if !ok || len(b) == 0 {
		return 0, false
	}
	r, sz := utf8.DecodeRune(b)
	if r == utf8.RuneError && sz <= 1 {
		return 0, false
	}
	return int64(r), true
}

func (mrb *MrbState) aotTwoStrs(a, b Value) ([]byte, []byte, bool) {
	if a.Type() != MrbTTString || b.Type() != MrbTTString {
		return nil, nil, false
	}
	return a.str().bytes(), b.str().bytes(), true
}

// AotStrStartWith is String#start_with?(prefix).
func (mrb *MrbState) AotStrStartWith(s, prefix Value) (bool, bool) {
	x, y, ok := mrb.aotTwoStrs(s, prefix)
	return ok && bytes.HasPrefix(x, y), ok
}

// AotStrEndWith is String#end_with?(suffix).
func (mrb *MrbState) AotStrEndWith(s, suffix Value) (bool, bool) {
	x, y, ok := mrb.aotTwoStrs(s, suffix)
	return ok && bytes.HasSuffix(x, y), ok
}

// AotStrInclude is String#include?(sub).
func (mrb *MrbState) AotStrInclude(s, sub Value) (bool, bool) {
	x, y, ok := mrb.aotTwoStrs(s, sub)
	return ok && bytes.Contains(x, y), ok
}

// AotStrEq is String#== of two plain Strings while it is the builtin.
func (mrb *MrbState) AotStrEq(a, b Value) (bool, bool) {
	if !mrb.AotIdxOK(AotIdxStrEq, a) || b.Type() != MrbTTString || b.basic().classID != classIDOf(mrb.stringClass) {
		return false, false
	}
	return strEqual(a.str(), b.str()), true
}

// AotStrConcatInPlace appends src to dst (String#<<) when dst is an unfrozen
// String and src a String of the same encoding.
func (mrb *MrbState) AotStrConcatInPlace(dst, src Value) bool {
	if dst.Type() != MrbTTString || src.Type() != MrbTTString || dst.basic().frozen {
		return false
	}
	d, o := mrb.str(dst), mrb.str(src)
	// differing encodings take String#<<'s rules
	if (d.flags^o.flags)&strEncodingMask != 0 {
		return false
	}
	mrb.strAppendBytes(d, mrb.strBytes(o))
	return true
}

// AotStrASCIIOp is strip (0), downcase (1) or upcase (2) of an ASCII String.
func (mrb *MrbState) AotStrASCIIOp(s Value, op int) (Value, bool) {
	b, ok := mrb.AotStringBytes(s)
	if !ok {
		return nilValue, false
	}
	for _, c := range b {
		if c >= 0x80 {
			return nilValue, false
		}
	}
	switch op {
	case 0:
		return mrb.StrNewBytes(bytes.Trim(b, " \t\n\v\f\r\x00")), true
	case 1:
		return mrb.strValue(bytes.ToLower(b)), true
	case 2:
		return mrb.strValue(bytes.ToUpper(b)), true
	}
	return nilValue, false
}

// AotStrGsubPlain is gsub(String, String) without backslash escapes.
func (mrb *MrbState) AotStrGsubPlain(s, pat, rep Value) (Value, bool) {
	if s.Type() != MrbTTString || pat.Type() != MrbTTString || rep.Type() != MrbTTString {
		return nilValue, false
	}
	pb, rb := pat.str().bytes(), rep.str().bytes()
	if len(pb) == 0 || bytes.IndexByte(rb, '\\') >= 0 {
		return nilValue, false
	}
	return mrb.strValue(bytes.ReplaceAll(s.str().bytes(), pb, rb)), true
}

// AotStrSplitPlain is split(String) by a separator other than " " and "".
func (mrb *MrbState) AotStrSplitPlain(s, sep Value) (Value, bool) {
	if s.Type() != MrbTTString || sep.Type() != MrbTTString {
		return nilValue, false
	}
	sb := sep.str().bytes()
	if len(sb) == 0 || len(sb) == 1 && sb[0] == ' ' {
		return nilValue, false
	}
	b := s.str().bytes()
	if len(b) == 0 {
		return mrb.AryNew(), true
	}
	parts := bytes.Split(b, sb)
	for len(parts) > 0 && len(parts[len(parts)-1]) == 0 {
		parts = parts[:len(parts)-1]
	}
	vals := make([]Value, len(parts))
	for i, p := range parts {
		vals[i] = mrb.StrNewBytes(p)
	}
	return mrb.aryValue(vals), true
}

// AotDigestSHA256Hex computes Digest::SHA256.hexdigest(str) directly in Go when
// recv is the unmodified Digest::SHA256 class and arg is a String.
func (mrb *MrbState) AotDigestSHA256Hex(recv, arg Value) (Value, bool) {
	if recv.Type() != MrbTTClass || arg.Type() != MrbTTString {
		return nilValue, false
	}
	c := recv.Class()
	if c == nil || mrb.ClassName(c) != "Digest::SHA256" {
		return nilValue, false
	}
	// Fall back if Digest::SHA256's own singleton class overrides hexdigest or
	// if the Digest::Class hexdigest method isn't present.
	if sc := mrb.basicClass(&c.RBasic); sc != nil && sc.tt == MrbTTSClass {
		if _, ok := sc.mt.get(mrb.Intern("hexdigest")); ok {
			return nilValue, false
		}
	}
	if !mrb.RespondTo(recv, mrb.Intern("hexdigest")) {
		return nilValue, false
	}
	sum := sha256.Sum256(arg.str().bytes())
	var dst [64]byte
	hex.Encode(dst[:], sum[:])
	return mrb.StrNewBytes(dst[:]), true
}

func (mrb *MrbState) aotBase64Unmodified(recv Value, name string) bool {
	if recv.Type() != MrbTTModule {
		return false
	}
	c := recv.Class()
	if c == nil || mrb.ClassName(c) != "Base64" {
		return false
	}
	m, _ := mrb.FindMethod(mrb.ClassOf(recv), mrb.Intern(name))
	return !m.isUndef() && m.Func != nil
}

// AotBase64StrictEncode computes Base64.strict_encode64(str) directly in Go.
func (mrb *MrbState) AotBase64StrictEncode(recv, arg Value) (Value, bool) {
	if arg.Type() != MrbTTString || !mrb.aotBase64Unmodified(recv, "strict_encode64") {
		return nilValue, false
	}
	src := arg.str().bytes()
	dst := make([]byte, base64.StdEncoding.EncodedLen(len(src)))
	base64.StdEncoding.Encode(dst, src)
	return mrb.strValue(dst), true
}

// AotBase64StrictDecode computes Base64.strict_decode64(str) directly in Go.
func (mrb *MrbState) AotBase64StrictDecode(recv, arg Value) (Value, bool) {
	if arg.Type() != MrbTTString || !mrb.aotBase64Unmodified(recv, "strict_decode64") {
		return nilValue, false
	}
	src := arg.str().bytes()
	dst := make([]byte, base64.StdEncoding.DecodedLen(len(src)))
	n, err := base64.StdEncoding.Strict().Decode(dst, src)
	if err != nil {
		return nilValue, false
	}
	return mrb.strValue(dst[:n]), true
}

func (mrb *MrbState) aotCoreSiteOK(id AotCoreID, cls *RClass, ic *AotIC) bool {
	st := mrb.aot
	if st == nil || uint(id) >= uint(aotCoreCount) {
		return false
	}
	s := &st.core[id]
	if s.cls == nil {
		return false
	}
	if cls == s.seen && cls.serial == s.serial {
		return true
	}
	if ic != nil {
		e := mrb.aotLookupIC(ic, cls, s.mid)
		return e.m.Defined() && e.owner == s.owner && methodIdentity(e.m) == s.fn
	}
	return mrb.inForce(s, cls)
}

// AotStrToS returns recv when recv is an exact String and String#to_s is builtin.
func (mrb *MrbState) AotStrToS(recv Value) (Value, bool) {
	if recv.Type() != MrbTTString || recv.basic().classID != classIDOf(mrb.stringClass) || !mrb.AotCoreClassOK(AotCoreStrToS) {
		return 0, false
	}
	return recv, true
}

// AotNot is `!recv` at a site with inline cache ic: true, false and nil
// inline while their builtin #! is in force, any other receiver through the
// site (a builtin BasicObject#! is answered there without a call).
func (mrb *MrbState) AotNot(self, recv Value, sym MrbSym, ic *AotIC) (Value, error) {
	switch recv.Type() {
	case MrbTTTrue:
		if mrb.AotCoreClassOK(AotCoreTrueNot) {
			return falseValue, nil
		}
	case MrbTTFalse:
		if recv.IsNil() && mrb.AotCoreClassOK(AotCoreNilNot) || !recv.IsNil() && mrb.AotCoreClassOK(AotCoreFalseNot) {
			return trueValue, nil
		}
	default:
		// any other object is truthy: false while its class's #! is still
		// BasicObject's
		if mrb.aotCoreSiteOK(AotCoreObjNot, mrb.ClassOf(recv), ic) {
			return falseValue, nil
		}
	}
	return mrb.AotCall0IC(self, recv, sym, false, ic)
}

// kindSite is a site's last class check: whether objects of class cls are a
// kind of mod, as of cls's serial. For Module#=== modCls is mod's own class,
// whose === was the builtin at serial mser.
type kindSite struct {
	mod, cls, modCls *RClass
	serial, mser     uint32
	is               bool
}

// icModule is the class or module v is, nil for anything else.
func icModule(mrb *MrbState, v Value) *RClass {
	if t := Type((v >> 3) & 0x1f); v&7 != 0 || v == 0 || t != MrbTTClass && t != MrbTTModule || uint16(v>>52) != mrb.stateID {
		return nil
	}
	return (*RClass)(unsafe.Pointer(mrb.objs[uint32(v>>8)]))
}

// AotIsASite evaluates recv.is_a?(mod) (slot names is_a? or kind_of?) while
// the builtin is in force for recv's class.
func (mrb *MrbState) AotIsASite(recv, mod Value, slot AotCoreID, ic *AotIC) (Value, bool) {
	cls, m := icHeapClass(mrb, recv), icModule(mrb, mod)
	if cls == nil {
		cls = mrb.ClassOf(recv)
	}
	if m == nil {
		return 0, false
	}
	if x := ic.ext; x != nil && x.kind.cls == cls && x.kind.mod == m && x.kind.serial == cls.serial {
		return BoolValue(x.kind.is), true
	}
	if !mrb.aotCoreSiteOK(slot, cls, ic) {
		return 0, false
	}
	is := mrb.kindOf(cls, m)
	ic.ensureExt().kind = kindSite{mod: m, cls: cls, serial: cls.serial, is: is}
	return BoolValue(is), true
}

// AotModCaseEq evaluates mod === arg while mod's === is Module's.
func (mrb *MrbState) AotModCaseEq(mod, arg Value, ic *AotIC) (Value, bool) {
	m := icModule(mrb, mod)
	if m == nil {
		return 0, false
	}
	cls := icHeapClass(mrb, arg)
	if cls == nil {
		cls = mrb.ClassOf(arg)
	}
	k := &ic.ensureExt().kind
	if k.mod != m || k.modCls != icHeapClass(mrb, mod) || k.modCls == nil || k.mser != k.modCls.serial {
		mc := mrb.ClassOf(mod)
		if !mrb.aotCoreSiteOK(AotCoreModCaseEq, mc, ic) {
			return 0, false
		}
		*k = kindSite{mod: m, modCls: mc, mser: mc.serial}
	}
	if k.cls != cls || k.serial != cls.serial {
		k.cls, k.serial, k.is = cls, cls.serial, mrb.kindOf(cls, m)
	}
	return BoolValue(k.is), true
}

// AotCaseEqIC is the test of a case/when clause, pattern === arg.
func (mrb *MrbState) AotCaseEqIC(self, pattern Value, mid MrbSym, arg Value, ic *AotIC) (Value, error) {
	if t := Type((pattern >> 3) & 0x1f); pattern&7 == 0 && (t == MrbTTClass || t == MrbTTModule) {
		if v, ok := mrb.AotModCaseEq(pattern, arg, ic); ok {
			return v, nil
		}
	}
	return mrb.AotCall1IC(self, pattern, mid, arg, true, ic)
}

// AotHashFetch1 evaluates Hash#fetch(key) when key is present in an exact Hash.
func (mrb *MrbState) AotHashFetch1(recv, key Value) (Value, bool) {
	if recv.Type() != MrbTTHash || recv.basic().classID != classIDOf(mrb.hashClass) || !mrb.AotCoreClassOK(AotCoreHashFetch) {
		return 0, false
	}
	h := recv.hash()
	if h.kind == hashMixed || !isPrimitiveMapKey(key, mrb.stringClass) {
		return 0, false
	}
	if v, ok := h.get(mrb, key); ok {
		return v, true
	}
	return 0, false
}

// AotHashFetch2 evaluates Hash#fetch(key, default) on an exact Hash.
func (mrb *MrbState) AotHashFetch2(recv, key, def Value) (Value, bool) {
	if recv.Type() != MrbTTHash || recv.basic().classID != classIDOf(mrb.hashClass) || !mrb.AotCoreClassOK(AotCoreHashFetch) {
		return 0, false
	}
	h := recv.hash()
	if h.kind == hashMixed || !isPrimitiveMapKey(key, mrb.stringClass) {
		return 0, false
	}
	if v, ok := h.get(mrb, key); ok {
		return v, true
	}
	return def, true
}

// AotHashDelete evaluates Hash#delete(key) on a mutable exact Hash.
func (mrb *MrbState) AotHashDelete(recv, key Value) (Value, bool) {
	if recv.Type() != MrbTTHash || recv.basic().classID != classIDOf(mrb.hashClass) || recv.basic().frozen || !mrb.AotCoreClassOK(AotCoreHashDelete) {
		return 0, false
	}
	h := recv.hash()
	if h.kind == hashMixed || !isPrimitiveMapKey(key, mrb.stringClass) {
		return 0, false
	}
	v, ok := h.delete(mrb, key)
	if !ok {
		return nilValue, true
	}
	return mrb.takenOut(v), true
}

// AotStrSetbyte evaluates String#setbyte(idx, byte) in place when in bounds.
func (mrb *MrbState) AotStrSetbyte(recv, idx, b Value) (Value, bool) {
	if recv.Type() != MrbTTString || !idx.IsInt() || !b.IsInt() || recv.basic().frozen || !mrb.AotCoreOK(AotCoreStrSetbyte, recv) {
		return 0, false
	}
	rs := mrb.str(recv)
	i := int(idx.Int())
	if i < 0 {
		i += int(rs.slen)
	}
	if i < 0 || i >= int(rs.slen) {
		return 0, false
	}
	c := byte(b.Int())
	ascii := strIsCRASCII(rs) && c < 0x80
	mrb.strMutableBytes(rs)[i] = c
	if ascii {
		rs.flags |= strCRASCII
	}
	return b, true
}

// AotSymName evaluates Symbol#name when builtin.
func (mrb *MrbState) AotSymName(recv Value) (Value, bool) {
	if !recv.IsSym() || !mrb.AotCoreClassOK(AotCoreSymName) {
		return 0, false
	}
	return mrb.symString(recv.Sym()), true
}

// AotSymToSym evaluates Symbol#to_sym when builtin.
func (mrb *MrbState) AotSymToSym(recv Value) (Value, bool) {
	if !recv.IsSym() || !mrb.AotCoreClassOK(AotCoreSymToSym) {
		return 0, false
	}
	return recv, true
}

// AotStrBlank evaluates ActiveSupport's String#blank? inline on UTF-8/ASCII Strings.
func (mrb *MrbState) AotStrBlank(recv Value, ic *AotIC) (Value, bool) {
	if recv.Type() != MrbTTString || recv.basic().classID != classIDOf(mrb.stringClass) || StrBinary(recv) {
		return 0, false
	}
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if !ef.strEmptyOK {
		return 0, false
	}
	e := mrb.aotLookupIC(ic, mrb.stringClass, ef.symBlankQ)
	if e.owner != mrb.stringClass {
		return 0, false
	}
	isAS := (e.m.aot != nil && strings.HasSuffix(e.m.aot.file, "active_support/core_ext/object/blank.rb")) ||
		(e.m.Proc != nil && e.m.Proc.irep != nil && strings.HasSuffix(e.m.Proc.irep.Filename(0), "active_support/core_ext/object/blank.rb"))
	if !isAS {
		return 0, false
	}
	if _, ok := mrb.stringClass.iv.get(ef.symBlankRe); !ok {
		return 0, false
	}
	blank, ok := isBlankBytesCheck(recv.str().bytes())
	if !ok {
		return 0, false
	}
	return BoolValue(blank), true
}

// AotIdentEq answers a == b for a compiled ==/!= site whose operands are
// not numbers or Strings: by identity while the receiver's class resolves
// both == and != to BasicObject's (cached per class and serial). ok false:
// send the operator.
func (mrb *MrbState) AotIdentEq(a, b Value) (eq, ok bool) {
	cls := mrb.ClassOf(a)
	if cls.identEq != cls.serial || cls.serial == 0 {
		m, _ := mrb.FindMethod(cls, mrb.sym.eq)
		n, _ := mrb.FindMethod(cls, mrb.sym.neq)
		cls.identEq = cls.serial
		cls.identEqOK = m.special == methodObjEqual && n.special == methodObjNotEqual
	}
	if !cls.identEqOK {
		return false, false
	}
	return a.Identical(b), true
}
