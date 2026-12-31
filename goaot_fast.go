//go:build !oruby_pure

package oruby

// #include "go-mrb.h"
// #include "go-aot.h"
import "C"
import (
	"bytes"
	"strconv"
	"unicode/utf8"
	"unsafe"
)

// AotCoreID identifies a core Ruby stdlib method eligible for guarded zero-cgo
// AOT fast-path execution.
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
	AotCoreAryNew   // Array.new (the singleton lookup, Class#new)
	AotCoreAryInit  // Array#initialize
	AotCoreAryPush  // Array#push
	AotCoreIntToS   // Integer#to_s
	AotCoreStrPlus  // String#+@
	AotCoreHashNew  // Hash.new
	AotCoreHashInit // Hash#initialize
	AotCoreProcCall // Proc#call
	AotCoreStrAdd   // String#+
	AotCoreStrEq    // String#==
	aotCoreCount
)

func (mrb *MrbState) aotInitCoreIntrinsics(st *aotState) {
	regCls := func(id AotCoreID, cls *C.struct_RClass, name string) {
		if cls == nil {
			return
		}
		mid := C.mrb_sym(mrb.Intern(name))
		var found C.mrb_bool
		m := C._aot_intrinsic_method(mrb.p, cls, mid, &found)
		if !bool(found) {
			return
		}
		st.coreIntrinsics[id] = aotIntrinsicSlot{
			cls:    cls,
			mid:    mid,
			method: m,
			way0:   aotMethodCacheWay0(cls, mid),
		}
	}

	ac := mrb.p.array_class
	regCls(AotCoreAryEach, ac, "each")
	regCls(AotCoreAryLen, ac, "length")
	regCls(AotCoreArySize, ac, "size")
	regCls(AotCoreAryEmpty, ac, "empty?")
	regCls(AotCoreAryFirst, ac, "first")
	regCls(AotCoreAryLast, ac, "last")
	regCls(AotCoreAryIdx, ac, "[]")
	regCls(AotCoreAryMap, ac, "map")
	regCls(AotCoreAryCollect, ac, "collect")
	regCls(AotCoreArySelect, ac, "select")
	regCls(AotCoreAryEachWithIndex, ac, "each_with_index")
	regCls(AotCoreArySum, ac, "sum")
	regCls(AotCoreAryInject, ac, "inject")
	regCls(AotCoreAryReduce, ac, "reduce")
	regCls(AotCoreIntToS, mrb.p.integer_class, "to_s")
	regCls(AotCoreStrPlus, mrb.p.string_class, "+@")
	regCls(AotCoreHashInit, mrb.p.hash_class, "initialize")
	regCls(AotCoreProcCall, mrb.p.proc_class, "call")
	regCls(AotCoreStrAdd, mrb.p.string_class, "+")
	regCls(AotCoreStrEq, mrb.p.string_class, "==")
	regCls(AotCoreAryInit, ac, "initialize")
	regCls(AotCoreAryPush, ac, "push")

	regCls(AotCoreIntTimes, mrb.p.integer_class, "times")
	regCls(AotCoreIntUpto, mrb.p.integer_class, "upto")
	regCls(AotCoreIntDownto, mrb.p.integer_class, "downto")
	regCls(AotCoreIntStep, mrb.p.integer_class, "step")
	regCls(AotCoreRangeEach, mrb.p.range_class, "each")

	sc := mrb.p.string_class
	regCls(AotCoreStrBytesize, sc, "bytesize")
	regCls(AotCoreStrLen, sc, "length")
	regCls(AotCoreStrSize, sc, "size")
	regCls(AotCoreStrEmpty, sc, "empty?")
	regCls(AotCoreStrGetbyte, sc, "getbyte")
	regCls(AotCoreStrOrd, sc, "ord")
	regCls(AotCoreStrStartWith, sc, "start_with?")
	regCls(AotCoreStrEndWith, sc, "end_with?")
	regCls(AotCoreStrInclude, sc, "include?")
	regCls(AotCoreStrNeq, sc, "!=")
	regCls(AotCoreStrConcat, sc, "<<")
	regCls(AotCoreStrStrip, sc, "strip")
	regCls(AotCoreStrDowncase, sc, "downcase")
	regCls(AotCoreStrUpcase, sc, "upcase")
	regCls(AotCoreStrGsub, sc, "gsub")
	regCls(AotCoreStrSplit, sc, "split")

	regCls(AotCoreTrueNot, mrb.p.true_class, "!")
	regCls(AotCoreFalseNot, mrb.p.false_class, "!")
	regCls(AotCoreNilNot, mrb.p.nil_class, "!")
	regCls(AotCoreObjNilP, mrb.p.object_class, "nil?")
	regCls(AotCoreNilNilP, mrb.p.nil_class, "nil?")
	regCls(AotCoreTrueNilP, mrb.p.true_class, "nil?")
	regCls(AotCoreFalseNilP, mrb.p.false_class, "nil?")

	hc := mrb.p.hash_class
	regCls(AotCoreHashSize, hc, "size")
	regCls(AotCoreHashLength, hc, "length")
	regCls(AotCoreHashEmpty, hc, "empty?")
	regCls(AotCoreHashKeyP, hc, "key?")
	regCls(AotCoreHashHasKeyP, hc, "has_key?")

	// Array.new and Hash.new: modPtr identifies the class itself (as Math's does
	// the module), the method is looked up in its singleton class
	for _, nc := range []struct {
		name string
		id   AotCoreID
	}{{"Array", AotCoreAryNew}, {"Hash", AotCoreHashNew}} {
		cv := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern(nc.name))
		if cv.Type() != MrbTTClass || cv.Pointer() <= 65536 {
			continue
		}
		scls := C._aot_singleton_class_ptr(mrb.p, cv.v)
		mid := C.mrb_sym(mrb.Intern("new"))
		var found C.mrb_bool
		m := C._aot_intrinsic_method(mrb.p, scls, mid, &found)
		if bool(found) {
			st.coreIntrinsics[nc.id] = aotIntrinsicSlot{cls: scls, modPtr: cv.Pointer(), mid: mid, method: m}
		}
	}

	if mrb.ConstDefined(mrb.ObjectClass(), mrb.Intern("Math")) {
		mathMod := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("Math"))
		if mathMod.Type() == MrbTTModule && mathMod.Pointer() > 65536 {
			scls := C._aot_singleton_class_ptr(mrb.p, mathMod.v)
			modPtr := mathMod.Pointer()
			regMath := func(id AotCoreID, name string) {
				mid := C.mrb_sym(mrb.Intern(name))
				var found C.mrb_bool
				m := C._aot_intrinsic_method(mrb.p, scls, mid, &found)
				if !bool(found) {
					return
				}
				st.coreIntrinsics[id] = aotIntrinsicSlot{
					cls:    scls,
					modPtr: modPtr,
					mid:    mid,
					method: m,
				}
			}
			regMath(AotCoreMathSqrt, "sqrt")
			regMath(AotCoreMathSin, "sin")
			regMath(AotCoreMathCos, "cos")
			regMath(AotCoreMathTan, "tan")
			regMath(AotCoreMathLog, "log")
			regMath(AotCoreMathLog2, "log2")
			regMath(AotCoreMathLog10, "log10")
			regMath(AotCoreMathExp, "exp")
			regMath(AotCoreMathHypot, "hypot")
		}
	}
}

//go:noinline
func (mrb *MrbState) aotCacheMatchSlow(cls *C.struct_RClass, mid C.mrb_sym, expected C.mrb_method_t) bool {
	var found C.mrb_bool
	m := C._aot_intrinsic_method(mrb.p, cls, mid, &found)
	return bool(found) && m == expected
}

// aotCacheMatch checks mruby's 2-way method cache for (cls, mid) == expected
// in pure Go, warming the cache once on a cold miss.
func (mrb *MrbState) aotCacheMatch(cls *C.struct_RClass, mid C.mrb_sym, expected C.mrb_method_t) bool {
	if (mrb.p.refined_mids[0] | mrb.p.refined_mids[1] | mrb.p.refined_mids[2] | mrb.p.refined_mids[3]) != 0 {
		return false
	}
	way0 := aotMethodCacheWay0(cls, mid)
	mc0 := &mrb.p.cache[way0]
	if mc0.c == cls && mc0.mid == mid {
		return aotMCEquals(mc0, expected)
	}
	mc1 := &mrb.p.cache[way0+1]
	if mc1.c == cls && mc1.mid == mid {
		return aotMCEquals(mc1, expected)
	}
	return mrb.aotCacheMatchSlow(cls, mid, expected)
}

// AotIdxSlot names a slot of mruby's idx_class (the guards the VM's inline
// index opcodes use). The slot holds the core class while its builtin is the
// method in force and NULL once it is overridden, refined or a module is
// prepended; mruby keeps it up to date on every method definition.
type AotIdxSlot int

const (
	AotIdxAryAref  = AotIdxSlot(C.MRB_IDX_OP_ARY_AREF)  // Array#[]
	AotIdxHashAref = AotIdxSlot(C.MRB_IDX_OP_HASH_AREF) // Hash#[]
	AotIdxStrAref  = AotIdxSlot(C.MRB_IDX_OP_STR_AREF)  // String#[]
	AotIdxAryAset  = AotIdxSlot(C.MRB_IDX_OP_ARY_ASET)  // Array#[]=
	AotIdxHashAset = AotIdxSlot(C.MRB_IDX_OP_HASH_ASET) // Hash#[]=
	AotIdxStrAset  = AotIdxSlot(C.MRB_IDX_OP_STR_ASET)  // String#[]=
	AotIdxStrAdd   = AotIdxSlot(C.MRB_IDX_OP_STR_ADD)   // String#+
	AotIdxStrEq    = AotIdxSlot(C.MRB_IDX_OP_STR_EQ)    // String#==
)

// AotIdxOK reports whether recv is an instance of exactly the core class slot
// guards and its builtin is still the method in force: one pointer comparison
// in pure Go, as mruby's own OP_GETIDX does. A subclass, a singleton, an
// override and a refinement all fail it, so a user class that defines [] (the
// common case) never affects it.
func (mrb *MrbState) AotIdxOK(slot AotIdxSlot, recv Value) bool {
	if recv.isImmediate() { // an immediate has no class pointer to read
		return false
	}
	return (*C.struct_RBasic)(aotObjPtr(recv)).c == mrb.p.idx_class[slot]
}

// AotIdxArmed reports whether the builtin of an indexing slot is still the
// method in force for its core class (it is disarmed when Ruby code redefines
// it). Unlike AotIdxOK it needs no receiver: compiled code that creates its own
// plain Arrays asks it before relying on e.g. Array#[]=.
func (mrb *MrbState) AotIdxArmed(slot AotIdxSlot) bool {
	return mrb.p.idx_class[slot] != nil
}

// AotAryFromInt64s builds a Ruby Array of Integers from a Go slice: the one
// place a compiled method's Go-owned local array becomes an mruby object (it
// escaped by being returned).
func (mrb *MrbState) AotAryFromInt64s(xs []int64) Value {
	vals := make([]Value, len(xs))
	for i, x := range xs {
		vals[i] = mrb.AotIntValue(x)
	}
	return mrb.AotAryNew(vals...)
}

// AotAryFromBools is AotAryFromInt64s for true/false.
func (mrb *MrbState) AotAryFromBools(xs []bool) Value {
	vals := make([]Value, len(xs))
	for i, x := range xs {
		vals[i] = mrb.BoolValue(x)
	}
	return mrb.AotAryNew(vals...)
}

// AotAryFromFloat64s is AotAryFromInt64s for Floats.
func (mrb *MrbState) AotAryFromFloat64s(xs []float64) Value {
	vals := make([]Value, len(xs))
	for i, x := range xs {
		vals[i] = mrb.AotFloatValue(x)
	}
	return mrb.AotAryNew(vals...)
}

// AotCoreOK checks in pure Go (zero cgo on warm cache) that calling core
// method id on recv resolves to the original unmodified core method (exact
// core class, no monkey-patch, subclass, singleton override, or refinement).
func (mrb *MrbState) AotCoreOK(id AotCoreID, recv Value) bool {
	if mrb.aot == nil || id < 0 || id >= aotCoreCount {
		return false
	}
	s := &mrb.aot.coreIntrinsics[id]
	if s.cls == nil {
		return false
	}
	if s.modPtr != 0 {
		if recv.Pointer() != s.modPtr {
			return false
		}
		if (*C.struct_RBasic)(aotObjPtr(recv)).c != s.cls {
			return false
		}
	} else {
		oc := mrb.aotReceiverClass(recv)
		if oc != s.cls {
			return false
		}
	}
	return mrb.aotCacheMatch(s.cls, s.mid, s.method)
}

// AotCoreClassOK verifies that core method id on its registered class/module
// has not been monkey-patched or refined (zero cgo on warm cache).
func (mrb *MrbState) AotCoreClassOK(id AotCoreID) bool {
	if mrb.aot == nil || id < 0 || id >= aotCoreCount {
		return false
	}
	s := &mrb.aot.coreIntrinsics[id]
	if s.cls == nil {
		return false
	}
	return mrb.aotCacheMatch(s.cls, s.mid, s.method)
}

//go:noinline
func (mrb *MrbState) aotProtectSlow(v Value) Value {
	C.mrb_gc_protect(mrb.p, v.v)
	return v
}

// aotProtect registers a heap Value in mruby's GC arena in pure Go (zero cgo),
// falling back to C only when the arena needs to grow. Immediate values are
// returned untouched.
func (mrb *MrbState) aotProtect(v Value) Value {
	if v.isImmediate() { // an immediate: nothing to keep alive (small, so callers inline it)
		return v
	}
	return mrb.aotProtectObj(v)
}

//go:noinline
func (mrb *MrbState) aotProtectObj(v Value) Value {
	idx := mrb.p.gc.arena_idx
	if idx < mrb.p.gc.arena_capa && mrb.p.gc.arena != nil {
		slot := (**C.struct_RBasic)(unsafe.Add(unsafe.Pointer(mrb.p.gc.arena), uintptr(idx)*unsafe.Sizeof((*C.struct_RBasic)(nil))))
		*slot = (*C.struct_RBasic)(aotObjPtr(v))
		mrb.p.gc.arena_idx = idx + 1
		return v
	}
	return mrb.aotProtectSlow(v)
}

// aotAryMem returns the element pointer and length of an RArray in pure Go.
func aotAryMem(ary Value) (*C.mrb_value, int) {
	if ary.Type() != MrbTTArray || ary.Pointer() <= 65536 {
		return nil, 0
	}
	up := aotObjPtr(ary)
	flags := (*(*uint32)(unsafe.Add(up, 8))) >> 12
	if embed := flags & 7; embed != 0 { // MRB_ARY_EMBED_MASK
		return (*C.mrb_value)(unsafe.Add(up, 16)), int(embed - 1)
	}
	n := int(*(*int64)(unsafe.Add(up, 16)))
	if n <= 0 {
		return nil, 0
	}
	return *(**C.mrb_value)(unsafe.Add(up, 32)), n
}

// aotStructSlotRef reads slot i of a Struct or Data object (MRB_TT_STRUCT,
// which uses the RArray layout) in pure Go without cgo.
func (mrb *MrbState) aotStructSlotRef(obj Value, i int) (Value, bool) {
	if obj.Type() != MrbTTStruct || obj.Pointer() <= 65536 || i < 0 {
		return nilValue, false
	}
	up := aotObjPtr(obj)
	flags := (*(*uint32)(unsafe.Add(up, 8))) >> 12
	var ptr *C.mrb_value
	var n int
	if embed := flags & 7; embed != 0 {
		ptr = (*C.mrb_value)(unsafe.Add(up, 16))
		n = int(embed - 1)
	} else {
		n = int(*(*int64)(unsafe.Add(up, 16)))
		ptr = *(**C.mrb_value)(unsafe.Add(up, 32))
	}
	if i >= n || ptr == nil {
		return nilValue, true
	}
	v := *(*C.mrb_value)(unsafe.Add(unsafe.Pointer(ptr), uintptr(i)*unsafe.Sizeof(C.mrb_value{})))
	return mrb.aotProtect(Value{v}), true
}

// AotAryNewCapa allocates an empty Ruby Array with capacity n and protects it
// in the current GC arena.
func (mrb *MrbState) AotAryNewCapa(n int) Value {
	return mrb.aotProtect(Value{C.mrb_ary_new_capa(mrb.p, C.mrb_int(n))})
}

// AotKeep roots v in the GC arena again. An inlined loop holds its accumulator
// (the result array of map, the value of inject) in a Go local: the arena
// reset at a back edge would drop its only root.
func (mrb *MrbState) AotKeep(v Value) { mrb.aotProtect(v) }

//go:noinline
func (mrb *MrbState) aotAryPushSlow(ary, v Value) {
	C.mrb_ary_push(mrb.p, ary.v, v.v)
}

// AotAryPushFast appends v to a non-frozen, non-shared plain Array in pure Go
// when capacity suffices, falling back to C.mrb_ary_push only on growth,
// frozen/shared arrays, or non-Array values.
func (mrb *MrbState) AotAryPushFast(ary, v Value) {
	if ary.Type() == MrbTTArray && ary.Pointer() > 65536 {
		up := aotObjPtr(ary)
		word := *(*uint32)(unsafe.Add(up, 8))
		if (word & (1 << 11)) == 0 { // not frozen
			flags := word >> 12
			if embed := flags & 7; embed != 0 {
				n := int(embed - 1)
				if n < int(C.MRB_ARY_EMBED_LEN_MAX) {
					slot := (*C.mrb_value)(unsafe.Add(up, 16+uintptr(n)*unsafe.Sizeof(C.mrb_value{})))
					*slot = v.v
					*(*uint32)(unsafe.Add(up, 8)) = (word &^ (7 << 12)) | (uint32(n+2) << 12)
					if v.isHeapObj() && (word&(7<<8)) == (4<<8) {
						mrb.aotWBSlow(ary)
					}
					return
				}
			} else if (flags & 256) == 0 { // not MRB_ARY_SHARED
				n := *(*int64)(unsafe.Add(up, 16))
				capa := *(*int64)(unsafe.Add(up, 24))
				if n < capa {
					if ptr := *(**C.mrb_value)(unsafe.Add(up, 32)); ptr != nil {
						slot := (*C.mrb_value)(unsafe.Add(unsafe.Pointer(ptr), uintptr(n)*unsafe.Sizeof(C.mrb_value{})))
						*slot = v.v
						*(*int64)(unsafe.Add(up, 16)) = n + 1
						if v.isHeapObj() && (word&(7<<8)) == (4<<8) {
							mrb.aotWBSlow(ary)
						}
						return
					}
				}
			}
		}
	}
	mrb.aotAryPushSlow(ary, v)
}

// AotAryCapaSlice returns a mutable Go slice over the full allocated capacity
// of a non-frozen, non-shared plain Array in pure Go.
func (mrb *MrbState) AotAryCapaSlice(ary Value) ([]Value, bool) {
	if ary.Type() != MrbTTArray || ary.Pointer() <= 65536 {
		return nil, false
	}
	up := aotObjPtr(ary)
	if (*C.struct_RBasic)(up).c != mrb.p.array_class {
		return nil, false
	}
	word := *(*uint32)(unsafe.Add(up, 8))
	if (word & (1 << 11)) != 0 { // frozen
		return nil, false
	}
	flags := word >> 12
	if (flags & 7) != 0 { // embedded
		ptr := (*Value)(unsafe.Add(up, 16))
		return unsafe.Slice(ptr, int(C.MRB_ARY_EMBED_LEN_MAX)), true
	}
	if (flags & 256) != 0 { // MRB_ARY_SHARED
		return nil, false
	}
	capa := int(*(*int64)(unsafe.Add(up, 24)))
	if capa <= 0 {
		return nil, true
	}
	ptr := *(**Value)(unsafe.Add(up, 32))
	if ptr == nil {
		return nil, false
	}
	return unsafe.Slice(ptr, capa), true
}

// AotArySetLen updates the length of a non-frozen, non-shared plain Array in
// pure Go (caller must ensure n <= capacity).
func (mrb *MrbState) AotArySetLen(ary Value, n int) {
	up := aotObjPtr(ary)
	word := *(*uint32)(unsafe.Add(up, 8))
	if ((word >> 12) & 7) != 0 {
		*(*uint32)(unsafe.Add(up, 8)) = (word &^ (7 << 12)) | (uint32(n+1) << 12)
		return
	}
	*(*int64)(unsafe.Add(up, 16)) = int64(n)
}

// AotArySlice returns a read-only Go slice over the backing mrb_value buffer of
// a plain Array in pure Go (zero cgo).
func (mrb *MrbState) AotArySlice(ary Value) ([]Value, bool) {
	if ary.Type() != MrbTTArray || ary.Pointer() <= 65536 {
		return nil, false
	}
	up := aotObjPtr(ary)
	if (*C.struct_RBasic)(up).c != mrb.p.array_class {
		return nil, false
	}
	ptr, n := aotAryMem(ary)
	if n == 0 || ptr == nil {
		return nil, true
	}
	return unsafe.Slice((*Value)(unsafe.Pointer(ptr)), n), true
}

// AotArySliceMutable returns a mutable Go slice over the backing mrb_value
// buffer of a non-frozen, non-shared plain Array in pure Go (for immediate
// Fixnum/Float/Bool writes without write barriers).
func (mrb *MrbState) AotArySliceMutable(ary Value) ([]Value, bool) {
	if ary.Type() != MrbTTArray || ary.Pointer() <= 65536 {
		return nil, false
	}
	up := aotObjPtr(ary)
	if (*C.struct_RBasic)(up).c != mrb.p.array_class {
		return nil, false
	}
	word := *(*uint32)(unsafe.Add(up, 8))
	if (word & (1 << 11)) != 0 { // frozen
		return nil, false
	}
	flags := word >> 12
	if (flags & 256) != 0 { // MRB_ARY_SHARED
		return nil, false
	}
	ptr, n := aotAryMem(ary)
	if n == 0 || ptr == nil {
		return nil, true
	}
	return unsafe.Slice((*Value)(unsafe.Pointer(ptr)), n), true
}

// AotAryRefRaw reads element i of a plain Array in pure Go without GC arena
// protection (caller must either extract an immediate payload immediately or
// keep ary alive). Returns (val, true) if in bounds, (nilValue, false) if OOB.
func (mrb *MrbState) AotAryRefRaw(ary Value, i int) (Value, bool) {
	ptr, n := aotAryMem(ary)
	if i < 0 {
		i += n
	}
	if i < 0 || i >= n || ptr == nil {
		return nilValue, false
	}
	v := *(*C.mrb_value)(unsafe.Add(unsafe.Pointer(ptr), uintptr(i)*unsafe.Sizeof(C.mrb_value{})))
	return Value{v}, true
}

// AotHashSize returns the number of entries in a plain Hash in pure Go.
func (mrb *MrbState) AotHashSize(h Value) int {
	if h.Type() != MrbTTHash || h.Pointer() <= 65536 {
		return 0
	}
	return int((*C.struct_RHash)(aotObjPtr(h)).size)
}

// AotRangeIntBounds extracts integer range bounds (beg, end, excl) in pure Go
// for an initialized plain Range whose endpoints are both Fixnums.
func (mrb *MrbState) AotRangeIntBounds(v Value) (beg, end int64, excl, ok bool) {
	if v.Type() != MrbTTRange || v.Pointer() <= 65536 {
		return 0, 0, false, false
	}
	up := aotObjPtr(v)
	if (*C.struct_RBasic)(up).c != mrb.p.range_class {
		return 0, 0, false, false
	}
	flags := (*(*uint32)(unsafe.Add(up, 8))) >> 12
	if (flags & 1) == 0 { // RANGE_INITIALIZED_FLAG
		return 0, 0, false, false
	}
	begV := Value{*(*C.mrb_value)(unsafe.Add(up, 16))}
	endV := Value{*(*C.mrb_value)(unsafe.Add(up, 24))}
	if !begV.isFixnum() || !endV.isFixnum() {
		return 0, 0, false, false
	}
	beg = AotInt(begV)
	end = AotInt(endV)
	excl = *(*uint8)(unsafe.Add(up, 32)) != 0
	return beg, end, excl, true
}

// AotBigInt creates a Ruby BigInt from irep pool digits and base.
func (mrb *MrbState) AotBigInt(digits string, base int8) Value {
	if len(digits) == 0 {
		return Value{C._aot_bigint_new_str(mrb.p, nil, 0, C.int8_t(base))}
	}
	b := unsafe.StringData(digits)
	return Value{C._aot_bigint_new_str(mrb.p, (*C.char)(unsafe.Pointer(b)), C.mrb_int(len(digits)), C.int8_t(base))}
}

// aotShapeLookup finds the slot index of sym in a shaped RObject's iv_shape
// in pure Go, using mruby's per-state iv_cache for deep shapes (> 12 ivars).
func (mrb *MrbState) aotShapeLookup(shape *C.mrb_iv_shape, sym C.mrb_sym) int {
	if shape == nil {
		return -1
	}
	if shape.count > 12 {
		h := ((uintptr(unsafe.Pointer(shape)) >> 4) ^ (uintptr(sym) * 2654435761)) & (C.MRB_IV_CACHE_SIZE - 1)
		e := &mrb.p.iv_cache[h]
		if e.shape == shape && e.sym == sym {
			return int(e.idx)
		}
		idx := -1
		for s := shape; s != nil && s.count > 0; s = s.parent {
			if s.edge == sym {
				idx = int(s.count) - 1
				break
			}
		}
		e.shape = shape
		e.sym = sym
		e.idx = C.int(idx)
		return idx
	}
	for s := shape; s != nil && s.count > 0; s = s.parent {
		if s.edge == sym {
			return int(s.count) - 1
		}
	}
	return -1
}

// AotIVGetShaped reads an instance variable from a shaped RObject in pure Go
// without cgo. Returns (val, true) when obj is a shaped MRB_TT_OBJECT (val is
// nilValue if unset); returns (nilValue, false) if caller should fall back to C.
func (mrb *MrbState) AotIVGetShaped(obj Value, sym MrbSym) (Value, bool) {
	if obj.Type() != MrbTTObject || obj.Pointer() <= 65536 {
		return nilValue, false
	}
	up := aotObjPtr(obj)
	flags := (*(*uint32)(unsafe.Add(up, 8))) >> 12
	if (flags & (1 << 5)) == 0 { // MRB_FL_OBJ_SHAPED
		return nilValue, false
	}
	siv := *(**C.mrb_shaped_iv)(unsafe.Add(up, 16))
	if siv == nil {
		return nilValue, true
	}
	idx := mrb.aotShapeLookup(siv.shape, C.mrb_sym(sym))
	if idx < 0 {
		return nilValue, true
	}
	v := *(*C.mrb_value)(unsafe.Add(unsafe.Pointer(&siv.values[0]), uintptr(idx)*unsafe.Sizeof(C.mrb_value{})))
	if (Value{v}).isUndef() {
		return nilValue, true
	}
	return mrb.aotProtect(Value{v}), true
}

// AotIVGetIC is AotIVGet with a cache for the call site: the slot of the
// variable in the object's shape, found once (a shape never changes its layout),
// so a repeated read of one variable on objects of one shape needs no walk of the
// shape chain.
func (mrb *MrbState) AotIVGetIC(obj Value, sym MrbSym, ic *AotIC) Value {
	if obj.Type() == MrbTTObject && obj.Pointer() > 65536 {
		up := aotObjPtr(obj)
		if ((*(*uint32)(unsafe.Add(up, 8)))>>12)&(1<<5) != 0 { // MRB_FL_OBJ_SHAPED
			if siv := *(**C.mrb_shaped_iv)(unsafe.Add(up, 16)); siv != nil {
				if uintptr(unsafe.Pointer(siv.shape)) != ic.shape {
					idx := mrb.aotShapeLookup(siv.shape, C.mrb_sym(sym))
					if idx < 0 {
						return nilValue
					}
					ic.shape, ic.slot = uintptr(unsafe.Pointer(siv.shape)), int32(idx)
				}
				v := *(*C.mrb_value)(unsafe.Add(unsafe.Pointer(&siv.values[0]), uintptr(ic.slot)*unsafe.Sizeof(C.mrb_value{})))
				if (Value{v}).isUndef() {
					return nilValue
				}
				return mrb.aotProtect(Value{v})
			}
			return nilValue
		}
	}
	return mrb.AotIVGet(obj, sym)
}

// AotIVSetFastIC is AotIVSetFast with a cache for the call site (see AotIVGetIC).
func (mrb *MrbState) AotIVSetFastIC(obj Value, sym MrbSym, val Value, ic *AotIC) bool {
	if obj.Type() != MrbTTObject || obj.Pointer() <= 65536 {
		return false
	}
	up := aotObjPtr(obj)
	word := *(*uint32)(unsafe.Add(up, 8))
	if word&(1<<11) != 0 || (word>>12)&(1<<5) == 0 { // frozen, or not shaped
		return false
	}
	siv := *(**C.mrb_shaped_iv)(unsafe.Add(up, 16))
	if siv == nil {
		return false
	}
	if uintptr(unsafe.Pointer(siv.shape)) != ic.shape {
		idx := mrb.aotShapeLookup(siv.shape, C.mrb_sym(sym))
		if idx < 0 {
			return false
		}
		ic.shape, ic.slot = uintptr(unsafe.Pointer(siv.shape)), int32(idx)
	}
	*(*C.mrb_value)(unsafe.Add(unsafe.Pointer(&siv.values[0]), uintptr(ic.slot)*unsafe.Sizeof(C.mrb_value{}))) = val.v
	if val.isHeapObj() && (word&(7<<8)) == (4<<8) { // MRB_GC_BLACK
		mrb.aotWBSlow(obj)
	}
	return true
}

// AotIVSetImmediate writes an immediate Value (Fixnum/Float/Bool/Nil/Symbol)
// into an existing slot of a non-frozen shaped RObject in pure Go (zero cgo,
// no GC write barrier needed for immediates). Returns false if frozen, unshaped,
// or if the ivar slot does not yet exist (requiring shape transition in C).
func (mrb *MrbState) AotIVSetImmediate(obj Value, sym MrbSym, val Value) bool {
	if val.isHeapObj() || obj.Type() != MrbTTObject || obj.Pointer() <= 65536 {
		return false
	}
	up := aotObjPtr(obj)
	word := *(*uint32)(unsafe.Add(up, 8))
	// bit 11 is frozen:1 (tt:8, gc_color:3, frozen:1, flags:20)
	if (word & (1 << 11)) != 0 {
		return false
	}
	flags := word >> 12
	if (flags & (1 << 5)) == 0 { // MRB_FL_OBJ_SHAPED
		return false
	}
	siv := *(**C.mrb_shaped_iv)(unsafe.Add(up, 16))
	if siv == nil {
		return false
	}
	idx := mrb.aotShapeLookup(siv.shape, C.mrb_sym(sym))
	if idx < 0 {
		return false
	}
	slot := (*C.mrb_value)(unsafe.Add(unsafe.Pointer(&siv.values[0]), uintptr(idx)*unsafe.Sizeof(C.mrb_value{})))
	*slot = val.v
	return true
}

// AotIVSetFast writes any Value (immediate or heap object) into an existing
// slot of a non-frozen shaped RObject in pure Go (zero cgo), running the
// incremental GC write barrier only when val is a heap object and obj is black.
func (mrb *MrbState) AotIVSetFast(obj Value, sym MrbSym, val Value) bool {
	if obj.Type() != MrbTTObject || obj.Pointer() <= 65536 {
		return false
	}
	up := aotObjPtr(obj)
	word := *(*uint32)(unsafe.Add(up, 8))
	if (word & (1 << 11)) != 0 { // frozen
		return false
	}
	flags := word >> 12
	if (flags & (1 << 5)) == 0 { // MRB_FL_OBJ_SHAPED
		return false
	}
	siv := *(**C.mrb_shaped_iv)(unsafe.Add(up, 16))
	if siv == nil {
		return false
	}
	idx := mrb.aotShapeLookup(siv.shape, C.mrb_sym(sym))
	if idx < 0 {
		return false
	}
	slot := (*C.mrb_value)(unsafe.Add(unsafe.Pointer(&siv.values[0]), uintptr(idx)*unsafe.Sizeof(C.mrb_value{})))
	*slot = val.v
	if val.isHeapObj() && (word&(7<<8)) == (4<<8) { // MRB_GC_BLACK
		mrb.aotWBSlow(obj)
	}
	return true
}

const (
	aotFastAttrRead  = -2
	aotFastAttrWrite = -3
	aotFastStructRef = -4
)

// AotShapedBase returns the base values pointer and shape of a shaped RObject
// in pure Go (zero cgo) so _typed methods can hoist slot lookups once at entry.
func (mrb *MrbState) AotShapedBase(obj Value) (unsafe.Pointer, unsafe.Pointer, bool) {
	if obj.Type() != MrbTTObject || obj.Pointer() <= 65536 {
		return nil, nil, false
	}
	up := aotObjPtr(obj)
	flags := (*(*uint32)(unsafe.Add(up, 8))) >> 12
	if (flags & (1 << 5)) == 0 { // MRB_FL_OBJ_SHAPED
		return nil, nil, false
	}
	siv := *(**C.mrb_shaped_iv)(unsafe.Add(up, 16))
	if siv == nil || siv.shape == nil {
		return nil, nil, false
	}
	return unsafe.Pointer(&siv.values[0]), unsafe.Pointer(siv.shape), true
}

// AotShapedBaseMutable is AotShapedBase plus a non-frozen check, used by
// call-free _typed methods that promote @ivars into Go locals and flush on exit.
func (mrb *MrbState) AotShapedBaseMutable(obj Value) (unsafe.Pointer, unsafe.Pointer, bool) {
	if obj.Type() != MrbTTObject || obj.Pointer() <= 65536 {
		return nil, nil, false
	}
	up := aotObjPtr(obj)
	word := *(*uint32)(unsafe.Add(up, 8))
	if (word & (1 << 11)) != 0 { // frozen
		return nil, nil, false
	}
	flags := word >> 12
	if (flags & (1 << 5)) == 0 { // MRB_FL_OBJ_SHAPED
		return nil, nil, false
	}
	siv := *(**C.mrb_shaped_iv)(unsafe.Add(up, 16))
	if siv == nil || siv.shape == nil {
		return nil, nil, false
	}
	return unsafe.Pointer(&siv.values[0]), unsafe.Pointer(siv.shape), true
}

// AotShapedWriteUnchecked writes an immediate Value into a pre-resolved shaped
// ivar slot when the caller already verified !frozen via AotShapedBaseMutable.
func (mrb *MrbState) AotShapedWriteUnchecked(valsPtr unsafe.Pointer, idx int, v Value) {
	slot := (*C.mrb_value)(unsafe.Add(valsPtr, uintptr(idx)*unsafe.Sizeof(C.mrb_value{})))
	*slot = v.v
}

// AotShapedSlot resolves the slot index of sym in a shape previously returned by
// AotShapedBase, or -1 if absent.
func (mrb *MrbState) AotShapedSlot(shapePtr unsafe.Pointer, sym MrbSym) int {
	return mrb.aotShapeLookup((*C.mrb_iv_shape)(shapePtr), C.mrb_sym(sym))
}

// AotShapedRead reads an already-resolved shaped ivar slot in pure Go.
func (mrb *MrbState) AotShapedRead(valsPtr unsafe.Pointer, idx int) Value {
	v := *(*C.mrb_value)(unsafe.Add(valsPtr, uintptr(idx)*unsafe.Sizeof(C.mrb_value{})))
	if (Value{v}).isUndef() {
		return nilValue
	}
	return Value{v}
}

// AotShapedWriteImm writes an immediate Value into a pre-resolved shaped ivar
// slot on a non-frozen object in pure Go (zero cgo, no write barrier needed).
func (mrb *MrbState) AotShapedWriteImm(obj Value, valsPtr unsafe.Pointer, idx int, v Value) bool {
	up := aotObjPtr(obj)
	if (*(*uint32)(unsafe.Add(up, 8)) & (1 << 11)) != 0 { // frozen
		return false
	}
	slot := (*C.mrb_value)(unsafe.Add(valsPtr, uintptr(idx)*unsafe.Sizeof(C.mrb_value{})))
	*slot = v.v
	return true
}

// aotMethodIdxFromCache probes mruby's 2-way method cache in pure Go (zero cgo)
// to resolve recv.mid directly to a compiled AOT method index and owner class.
// Returns (idx, owner, fastVal, mcIdx, mcMethod, hit):
//   - hit == true && idx >= 0: cache hit on a callable compiled method
//   - hit == true && idx < 0:  cache hit on a non-compiled or visibility-gated method
//   - hit == false:            cache miss (caller should probe C to warm cache)
func (mrb *MrbState) aotMethodIdxFromCache(recv Value, mid MrbSym, fcall bool) (idx int, owner *C.struct_RClass, fastVal uintptr, mcIdx uint32, mcMethod C.mrb_method_t, hit bool) {
	if (mrb.p.refined_mids[0] | mrb.p.refined_mids[1] | mrb.p.refined_mids[2] | mrb.p.refined_mids[3]) != 0 {
		return -1, nil, 0, 0, C.mrb_method_t{}, false
	}
	oc := mrb.aotReceiverClass(recv)
	if oc == nil {
		return -1, nil, 0, 0, C.mrb_method_t{}, false
	}
	cmid := C.mrb_sym(mid)
	slotIdx := aotMethodCacheWay0(oc, cmid)
	mc := &mrb.p.cache[slotIdx]
	if mc.c != oc || mc.mid != cmid {
		slotIdx++
		mc = &mrb.p.cache[slotIdx]
		if mc.c != oc || mc.mid != cmid {
			return -1, nil, 0, 0, C.mrb_method_t{}, false
		}
	}
	mcMethod = aotMCMethod(mc)
	mflags := mc.flags
	// MRB_METHOD_FUNC_FL = 1<<24; check Data direct-ref C getters (data_ref_0..3)
	if (mflags & (1 << 24)) != 0 {
		if fcall || (mflags&((1<<25)|(1<<26))) == 0 {
			fn := *(*unsafe.Pointer)(unsafe.Pointer(&mc.as))
			if fn != nil {
				for i := 0; i < 4; i++ {
					if fn == mrb.aot.dataDirectRefPtrs[i] {
						return aotFastStructRef, nil, uintptr(i), slotIdx, mcMethod, true
					}
				}
			}
		}
		return -1, nil, 0, slotIdx, mcMethod, true
	}
	if !fcall && (mflags&((1<<25)|(1<<26))) != 0 { // private or protected
		return -1, nil, 0, slotIdx, mcMethod, true
	}
	proc := *(**C.struct_RProc)(unsafe.Pointer(&mc.as))
	if proc == nil {
		return -1, nil, 0, slotIdx, mcMethod, true
	}
	pFlags := (*(*uint32)(unsafe.Add(unsafe.Pointer(proc), 8))) >> 12
	// Need MRB_PROC_CFUNC_FL (128) | MRB_PROC_ENVSET (1024), and NOT MRB_PROC_ALIAS (8192)
	if (pFlags & (128 | 1024 | 8192)) != (128 | 1024) {
		return -1, nil, 0, slotIdx, mcMethod, true
	}
	fnPtr := *(*unsafe.Pointer)(unsafe.Add(unsafe.Pointer(proc), 16))
	env := *(**C.struct_REnv)(unsafe.Add(unsafe.Pointer(proc), 32))
	if env == nil {
		return -1, nil, 0, slotIdx, mcMethod, true
	}
	// AOT methods have [idx, marker] or [idx, params, info, marker].
	// Built-in accessors use one env slot.
	envLen := ((*(*uint32)(unsafe.Add(unsafe.Pointer(env), 8))) >> 12) & 0xff
	if envLen != 1 && envLen != 2 && envLen != 4 {
		return -1, nil, 0, slotIdx, mcMethod, true
	}
	stack := *(**C.mrb_value)(unsafe.Add(unsafe.Pointer(env), 16))
	if stack == nil {
		return -1, nil, 0, slotIdx, mcMethod, true
	}
	if fnPtr == mrb.aot.envCallbackPtr {
		if envLen == 1 || !(Value{*stack}).isFixnum() {
			return -1, nil, 0, slotIdx, mcMethod, true
		}
		mark := (*C.mrb_value)(unsafe.Add(unsafe.Pointer(stack), uintptr(envLen-1)*unsafe.Sizeof(*stack)))
		if !(Value{*mark}).isFixnum() || AotInt(Value{*mark}) != C.ORB_AOT_SIG_MARK {
			return -1, nil, 0, slotIdx, mcMethod, true
		}
		return int(AotInt(Value{*stack})), mc.c0, 0, slotIdx, mcMethod, true
	}
	if envLen == 1 {
		if (fnPtr == mrb.aot.attrReaderPtr || fnPtr == mrb.aot.attrWriterPtr) && (Value{*stack}).IsSymbol() {
			sym := uintptr((Value{*stack}).Symbol())
			code := aotFastAttrRead
			if fnPtr == mrb.aot.attrWriterPtr {
				code = aotFastAttrWrite
			}
			return code, nil, sym, slotIdx, mcMethod, true
		}
		if (fnPtr == mrb.aot.structRefPtr || fnPtr == mrb.aot.dataRefPtr) && (Value{*stack}).isFixnum() {
			slot := uintptr(AotInt(Value{*stack}))
			return aotFastStructRef, nil, slot, slotIdx, mcMethod, true
		}
	}
	return -1, nil, 0, slotIdx, mcMethod, true
}

// AotIC is a per-call-site monomorphic inline cache for calls with up to two
// arguments to attr_reader, attr_writer, Struct/Data accessors, and compiled AOT
// methods.
type aotICEntry struct {
	cls    uintptr
	mcIdx  uint32
	kind   uint8 // 0=empty, 1=attr_reader, 2=attr_writer, 3=struct/data_ref, 4=compiled
	method C.mrb_method_t
	slot   int32
	shape  uintptr
}

// AotIC is the cache of one call site: up to four entries, one per receiver
// class seen (a monomorphic site, the common case, uses only the first).
type AotIC struct {
	aotICEntry
	next *AotIC
}

// polySlot returns the entry of the chain to fill for receiver class cls: the
// one already holding it, else an empty one, else a new one (up to four; the
// last is reused beyond that).
func (ic *AotIC) polySlot(cls uintptr) *AotIC {
	n := 0
	c := ic
	for {
		if c.kind == 0 || c.cls == cls {
			return c
		}
		n++
		if c.next == nil {
			if n >= 4 {
				return c
			}
			c.next = &AotIC{}
			return c.next
		}
		c = c.next
	}
}

//go:noinline
func (mrb *MrbState) aotCall0ICCompiled(recv Value, slot int32) (Value, error, bool) {
	st := mrb.aot
	if st != nil && st.depth < aotMaxDirectDepth && !mrb.hasFastArgs && !mrb.aotPollNeeded() {
		mi := st.methods[slot]
		if mi != nil && !mi.needCtx {
			ci := mrb.p.c.ci
			vis := ci.vis
			ci.vis = 0
			st.depth++
			var res Value
			var err error
			if mi.fn0 != nil {
				res, err = mi.fn0(mrb, recv, nilValue, mi.cx)
			} else {
				res, err = mi.fn(mrb, recv, nil, nilValue, mi.cx, nil)
			}
			st.depth--
			mrb.p.c.ci.vis = vis
			return res, err, true
		}
	}
	return nilValue, nil, false
}

// AotResolvePureAccessor resolves a 0-arg pure attr_reader or Struct/Data
// getter on recv once before a call-free loop, returning a direct pointer to
// its backing mrb_value slot. Caller must ensure no Ruby calls or GC happen
// while using the returned pointer.
func (mrb *MrbState) AotResolvePureAccessor(recv Value, mid MrbSym) (*Value, bool) {
	if (mrb.p.refined_mids[0] | mrb.p.refined_mids[1] | mrb.p.refined_mids[2] | mrb.p.refined_mids[3]) != 0 {
		return nil, false
	}
	idx, _, fastVal, _, _, hit := mrb.aotMethodIdxFromCache(recv, mid, false)
	if !hit {
		_, _ = mrb.aotLookupCompiledSlow(recv, mid, false)
		idx, _, fastVal, _, _, hit = mrb.aotMethodIdxFromCache(recv, mid, false)
	}
	if !hit {
		return nil, false
	}
	switch idx {
	case aotFastAttrRead:
		if recv.Type() != MrbTTObject || recv.Pointer() <= 65536 {
			return nil, false
		}
		up := aotObjPtr(recv)
		if (((*(*uint32)(unsafe.Add(up, 8))) >> 12) & (1 << 5)) == 0 {
			return nil, false
		}
		siv := *(**C.mrb_shaped_iv)(unsafe.Add(up, 16))
		if siv == nil || siv.shape == nil {
			return nil, false
		}
		slot := mrb.aotShapeLookup(siv.shape, C.mrb_sym(fastVal))
		if slot < 0 {
			return nil, false
		}
		return (*Value)(unsafe.Add(unsafe.Pointer(&siv.values[0]), uintptr(slot)*unsafe.Sizeof(C.mrb_value{}))), true
	case aotFastStructRef:
		if recv.Type() != MrbTTStruct || recv.Pointer() <= 65536 {
			return nil, false
		}
		up := aotObjPtr(recv)
		flags := (*(*uint32)(unsafe.Add(up, 8))) >> 12
		var ptr *C.mrb_value
		var n int
		if embed := flags & 7; embed != 0 {
			ptr = (*C.mrb_value)(unsafe.Add(up, 16))
			n = int(embed - 1)
		} else {
			n = int(*(*int64)(unsafe.Add(up, 16)))
			ptr = *(**C.mrb_value)(unsafe.Add(up, 32))
		}
		i := int(fastVal)
		if i < 0 || i >= n || ptr == nil {
			return nil, false
		}
		return (*Value)(unsafe.Add(unsafe.Pointer(ptr), uintptr(i)*unsafe.Sizeof(C.mrb_value{}))), true
	}
	return nil, false
}

// AotCall0IC calls a 0-argument method using a monomorphic inline cache ic.
func (mrb *MrbState) AotCall0IC(self, recv Value, mid MrbSym, fcall bool, ic *AotIC) (Value, error) {
	mrb.aotStress()
	if ic != nil && ic.kind != 0 && (mrb.p.refined_mids[0]|mrb.p.refined_mids[1]|mrb.p.refined_mids[2]|mrb.p.refined_mids[3]) == 0 {
		oc := mrb.aotReceiverClass(recv)
		for c := ic; c != nil && oc != nil; c = c.next {
			if c.kind == 0 || uintptr(unsafe.Pointer(oc)) != c.cls {
				continue
			}
			mc := &mrb.p.cache[c.mcIdx]
			if mc.c == oc && mc.mid == C.mrb_sym(mid) && aotMCEquals(mc, c.method) {
				switch c.kind {
				case 1: // attr_reader
					if recv.Type() == MrbTTObject && recv.Pointer() > 65536 {
						up := aotObjPtr(recv)
						if (((*(*uint32)(unsafe.Add(up, 8))) >> 12) & (1 << 5)) != 0 {
							siv := *(**C.mrb_shaped_iv)(unsafe.Add(up, 16))
							if siv != nil && uintptr(unsafe.Pointer(siv.shape)) == c.shape {
								v := *(*C.mrb_value)(unsafe.Add(unsafe.Pointer(&siv.values[0]), uintptr(c.slot)*unsafe.Sizeof(C.mrb_value{})))
								if (Value{v}).isUndef() {
									return nilValue, nil
								}
								return mrb.aotProtect(Value{v}), nil
							}
						}
					}
				case 3: // Struct / Data reader
					if v, ok := mrb.aotStructSlotRef(recv, int(c.slot)); ok {
						return v, nil
					}
				case 4: // compiled method
					if res, err, ok := mrb.aotCall0ICCompiled(recv, c.slot); ok {
						return res, err
					}
				}
			}
		}
	}
	return mrb.aotCall0ICSlow(self, recv, mid, fcall, ic)
}

//go:noinline
func (mrb *MrbState) aotCall0ICSlow(self, recv Value, mid MrbSym, fcall bool, ic *AotIC) (Value, error) {
	if ic != nil {
		if oc := mrb.aotReceiverClass(recv); oc != nil {
			ic = ic.polySlot(uintptr(unsafe.Pointer(oc)))
		}
	}
	if mid == Sym_call {
		if res, err, ok := mrb.aotProcCallDirect(recv, nil); ok {
			return res, err
		}
	}
	if mrb.aotSendFamily(mid) {
		return mrb.aotDispatch(0, recv, mid, nil, nil, nilValue)
	}
	st := mrb.aot
	if st != nil && st.depth < aotMaxDirectDepth && !mrb.hasFastArgs {
		idx, owner, fastVal, mcIdx, mcMethod, hit := mrb.aotMethodIdxFromCache(recv, mid, fcall)
		if !hit {
			idx, owner = mrb.aotLookupCompiledSlow(recv, mid, fcall)
			idx2, owner2, fastVal2, mcIdx2, mcMethod2, hit2 := mrb.aotMethodIdxFromCache(recv, mid, fcall)
			if hit2 {
				idx, owner, fastVal, mcIdx, mcMethod, hit = idx2, owner2, fastVal2, mcIdx2, mcMethod2, true
			}
		}
		if hit && ic != nil {
			oc := mrb.aotReceiverClass(recv)
			switch {
			case idx == aotFastAttrRead:
				if recv.Type() == MrbTTObject && recv.Pointer() > 65536 {
					up := aotObjPtr(recv)
					if (((*(*uint32)(unsafe.Add(up, 8))) >> 12) & (1 << 5)) != 0 {
						if siv := *(**C.mrb_shaped_iv)(unsafe.Add(up, 16)); siv != nil && siv.shape != nil {
							if slot := mrb.aotShapeLookup(siv.shape, C.mrb_sym(fastVal)); slot >= 0 {
								ic.aotICEntry = aotICEntry{
									cls:    uintptr(unsafe.Pointer(oc)),
									mcIdx:  mcIdx,
									kind:   1,
									method: mcMethod,
									slot:   int32(slot),
									shape:  uintptr(unsafe.Pointer(siv.shape)),
								}
								v := *(*C.mrb_value)(unsafe.Add(unsafe.Pointer(&siv.values[0]), uintptr(slot)*unsafe.Sizeof(C.mrb_value{})))
								if (Value{v}).isUndef() {
									return nilValue, nil
								}
								return mrb.aotProtect(Value{v}), nil
							}
						}
					}
				}
			case idx == aotFastStructRef:
				ic.aotICEntry = aotICEntry{
					cls:    uintptr(unsafe.Pointer(oc)),
					mcIdx:  mcIdx,
					kind:   3,
					method: mcMethod,
					slot:   int32(fastVal),
				}
			case idx >= 0 && idx < len(st.methods) && st.methods[idx] != nil:
				ic.aotICEntry = aotICEntry{
					cls:    uintptr(unsafe.Pointer(oc)),
					mcIdx:  mcIdx,
					kind:   4,
					method: mcMethod,
					slot:   int32(idx),
				}
			}
		}
		switch {
		case idx == aotFastAttrRead:
			return mrb.AotIVGet(recv, MrbSym(fastVal)), nil
		case idx == aotFastStructRef:
			if v, ok := mrb.aotStructSlotRef(recv, int(fastVal)); ok {
				return v, nil
			}
		case idx >= 0 && idx < len(st.methods) && st.methods[idx] != nil:
			mi := st.methods[idx]
			if mrb.aotPollNeeded() {
				C._aot_poll(mrb.p)
				if mrb.p.exc != nil {
					return nilValue, mrb.aotExc()
				}
			}
			mcx := mi.cx
			if mi.needCtx {
				mcx = &AotCtx{Cref: mi.cx.Cref, Mid: mid, Super: unsafe.Pointer(owner)}
			}
			ci := mrb.p.c.ci
			vis := ci.vis
			ci.vis = 0
			st.depth++
			var res Value
			var err error
			if mi.fn0 != nil {
				res, err = mi.fn0(mrb, recv, nilValue, mcx)
			} else {
				res, err = mi.fn(mrb, recv, nil, nilValue, mcx, nil)
			}
			st.depth--
			mrb.p.c.ci.vis = vis
			return res, err
		}
	}
	var v Value
	if !fcall {
		v = Value{C._aot_funcall_public(mrb.p, self.v, recv.v, C.mrb_sym(mid), 0, nil, nilValue.v)}
	} else {
		v = Value{C._aot_funcall(mrb.p, recv.v, C.mrb_sym(mid), 0, nil, nilValue.v)}
	}
	if mrb.p.exc != nil {
		return nilValue, mrb.aotExc()
	}
	return v, nil
}

//go:noinline
func (mrb *MrbState) aotCall1ICCompiled(recv, a Value, slot int32) (Value, error, bool) {
	st := mrb.aot
	if st != nil && st.depth < aotMaxDirectDepth && !mrb.hasFastArgs && !mrb.aotPollNeeded() {
		mi := st.methods[slot]
		if mi != nil && !mi.needCtx {
			ci := mrb.p.c.ci
			vis := ci.vis
			ci.vis = 0
			st.depth++
			var res Value
			var err error
			if mi.fn1 != nil {
				res, err = mi.fn1(mrb, recv, nilValue, mi.cx, a)
			} else {
				argSlot := &st.argBuf[st.depth-1]
				argSlot[0] = a
				mrb.setEnterKw(argSlot[:1], false)
				res, err = mi.fn(mrb, recv, argSlot[:1], nilValue, mi.cx, nil)
			}
			st.depth--
			mrb.p.c.ci.vis = vis
			return res, err, true
		}
	}
	return nilValue, nil, false
}

// AotCall1IC calls a 1-argument method using a monomorphic inline cache ic.
func (mrb *MrbState) AotCall1IC(self, recv Value, mid MrbSym, a Value, fcall bool, ic *AotIC) (Value, error) {
	mrb.aotStress()
	if ic != nil && ic.kind != 0 && (mrb.p.refined_mids[0]|mrb.p.refined_mids[1]|mrb.p.refined_mids[2]|mrb.p.refined_mids[3]) == 0 {
		oc := mrb.aotReceiverClass(recv)
		for c := ic; c != nil && oc != nil; c = c.next {
			if c.kind == 0 || uintptr(unsafe.Pointer(oc)) != c.cls {
				continue
			}
			mc := &mrb.p.cache[c.mcIdx]
			if mc.c == oc && mc.mid == C.mrb_sym(mid) && aotMCEquals(mc, c.method) {
				switch c.kind {
				case 2: // attr_writer
					if recv.Type() == MrbTTObject && recv.Pointer() > 65536 {
						up := aotObjPtr(recv)
						word := *(*uint32)(unsafe.Add(up, 8))
						if (word&(1<<11)) == 0 && ((word>>12)&(1<<5)) != 0 {
							siv := *(**C.mrb_shaped_iv)(unsafe.Add(up, 16))
							if siv != nil && uintptr(unsafe.Pointer(siv.shape)) == c.shape {
								slot := (*C.mrb_value)(unsafe.Add(unsafe.Pointer(&siv.values[0]), uintptr(c.slot)*unsafe.Sizeof(C.mrb_value{})))
								*slot = a.v
								if a.isHeapObj() && (word&(7<<8)) == (4<<8) {
									mrb.aotWBSlow(recv)
								}
								return a, nil
							}
						}
					}
				case 4: // compiled method
					if res, err, ok := mrb.aotCall1ICCompiled(recv, a, c.slot); ok {
						return res, err
					}
				}
			}
		}
	}
	return mrb.aotCall1ICSlow(self, recv, mid, a, fcall, ic)
}

//go:noinline
func (mrb *MrbState) aotCall1ICSlow(self, recv Value, mid MrbSym, a Value, fcall bool, ic *AotIC) (Value, error) {
	if ic != nil {
		if oc := mrb.aotReceiverClass(recv); oc != nil {
			ic = ic.polySlot(uintptr(unsafe.Pointer(oc)))
		}
	}
	if mid == Sym_call {
		if res, err, ok := mrb.aotProcCallDirect(recv, []Value{a}); ok {
			return res, err
		}
	}
	if mrb.aotSendFamily(mid) {
		return mrb.aotDispatch(0, recv, mid, nil, []Value{a}, nilValue)
	}
	st := mrb.aot
	if st != nil && st.depth < aotMaxDirectDepth && !mrb.hasFastArgs {
		idx, owner, fastVal, mcIdx, mcMethod, hit := mrb.aotMethodIdxFromCache(recv, mid, fcall)
		if !hit {
			idx, owner = mrb.aotLookupCompiledSlow(recv, mid, fcall)
			idx2, owner2, fastVal2, mcIdx2, mcMethod2, hit2 := mrb.aotMethodIdxFromCache(recv, mid, fcall)
			if hit2 {
				idx, owner, fastVal, mcIdx, mcMethod, hit = idx2, owner2, fastVal2, mcIdx2, mcMethod2, true
			}
		}
		if hit && ic != nil {
			oc := mrb.aotReceiverClass(recv)
			switch {
			case idx == aotFastAttrWrite:
				if recv.Type() == MrbTTObject && recv.Pointer() > 65536 {
					up := aotObjPtr(recv)
					word := *(*uint32)(unsafe.Add(up, 8))
					if (word&(1<<11)) == 0 && ((word>>12)&(1<<5)) != 0 {
						if siv := *(**C.mrb_shaped_iv)(unsafe.Add(up, 16)); siv != nil && siv.shape != nil {
							if slot := mrb.aotShapeLookup(siv.shape, C.mrb_sym(fastVal)); slot >= 0 {
								ic.aotICEntry = aotICEntry{
									cls:    uintptr(unsafe.Pointer(oc)),
									mcIdx:  mcIdx,
									kind:   2,
									method: mcMethod,
									slot:   int32(slot),
									shape:  uintptr(unsafe.Pointer(siv.shape)),
								}
								sptr := (*C.mrb_value)(unsafe.Add(unsafe.Pointer(&siv.values[0]), uintptr(slot)*unsafe.Sizeof(C.mrb_value{})))
								*sptr = a.v
								if a.isHeapObj() && (word&(7<<8)) == (4<<8) {
									mrb.aotWBSlow(recv)
								}
								return a, nil
							}
						}
					}
				}
			case idx >= 0 && idx < len(st.methods) && st.methods[idx] != nil:
				ic.aotICEntry = aotICEntry{
					cls:    uintptr(unsafe.Pointer(oc)),
					mcIdx:  mcIdx,
					kind:   4,
					method: mcMethod,
					slot:   int32(idx),
				}
			}
		}
		switch {
		case idx == aotFastAttrWrite:
			if mrb.AotIVSetFast(recv, MrbSym(fastVal), a) {
				return a, nil
			}
		case idx >= 0 && idx < len(st.methods) && st.methods[idx] != nil:
			mi := st.methods[idx]
			if mrb.aotPollNeeded() {
				C._aot_poll(mrb.p)
				if mrb.p.exc != nil {
					return nilValue, mrb.aotExc()
				}
			}
			mcx := mi.cx
			if mi.needCtx {
				mcx = &AotCtx{Cref: mi.cx.Cref, Mid: mid, Super: unsafe.Pointer(owner)}
			}
			ci := mrb.p.c.ci
			vis := ci.vis
			ci.vis = 0
			st.depth++
			var res Value
			var err error
			if mi.fn1 != nil {
				res, err = mi.fn1(mrb, recv, nilValue, mcx, a)
			} else {
				slot := &st.argBuf[st.depth-1]
				slot[0] = a
				mrb.setEnterKw(slot[:1], false)
				res, err = mi.fn(mrb, recv, slot[:1], nilValue, mcx, nil)
			}
			st.depth--
			mrb.p.c.ci.vis = vis
			return res, err
		}
	}
	return mrb.aotCall1Slow(self, recv, mid, a, fcall)
}

//go:noinline
func (mrb *MrbState) aotCall2ICCompiled(recv, a, b Value, slot int32) (Value, error, bool) {
	st := mrb.aot
	if st != nil && st.depth < aotMaxDirectDepth && !mrb.hasFastArgs && !mrb.aotPollNeeded() {
		mi := st.methods[slot]
		if mi != nil && !mi.needCtx {
			ci := mrb.p.c.ci
			vis := ci.vis
			ci.vis = 0
			st.depth++
			var res Value
			var err error
			if mi.fn2 != nil {
				res, err = mi.fn2(mrb, recv, nilValue, mi.cx, a, b)
			} else {
				argSlot := &st.argBuf[st.depth-1]
				argSlot[0] = a
				argSlot[1] = b
				mrb.setEnterKw(argSlot[:2], false)
				res, err = mi.fn(mrb, recv, argSlot[:2], nilValue, mi.cx, nil)
			}
			st.depth--
			mrb.p.c.ci.vis = vis
			return res, err, true
		}
	}
	return nilValue, nil, false
}

// AotCall2IC calls a 2-argument method using a monomorphic inline cache ic.
func (mrb *MrbState) AotCall2IC(self, recv Value, mid MrbSym, a, b Value, fcall bool, ic *AotIC) (Value, error) {
	mrb.aotStress()
	if ic != nil && ic.kind == 4 && (mrb.p.refined_mids[0]|mrb.p.refined_mids[1]|mrb.p.refined_mids[2]|mrb.p.refined_mids[3]) == 0 {
		oc := mrb.aotReceiverClass(recv)
		for c := ic; c != nil && oc != nil; c = c.next {
			if c.kind != 4 || uintptr(unsafe.Pointer(oc)) != c.cls {
				continue
			}
			mc := &mrb.p.cache[c.mcIdx]
			if mc.c == oc && mc.mid == C.mrb_sym(mid) && aotMCEquals(mc, c.method) {
				if res, err, ok := mrb.aotCall2ICCompiled(recv, a, b, c.slot); ok {
					return res, err
				}
			}
		}
	}
	return mrb.aotCall2ICSlow(self, recv, mid, a, b, fcall, ic)
}

//go:noinline
func (mrb *MrbState) aotCall2ICSlow(self, recv Value, mid MrbSym, a, b Value, fcall bool, ic *AotIC) (Value, error) {
	if ic != nil {
		if oc := mrb.aotReceiverClass(recv); oc != nil {
			ic = ic.polySlot(uintptr(unsafe.Pointer(oc)))
		}
	}
	if mid == Sym_call {
		if res, err, ok := mrb.aotProcCallDirect(recv, []Value{a, b}); ok {
			return res, err
		}
	}
	if mrb.aotSendFamily(mid) {
		return mrb.aotDispatch(0, recv, mid, nil, []Value{a, b}, nilValue)
	}
	st := mrb.aot
	if st != nil && st.depth < aotMaxDirectDepth && !mrb.hasFastArgs {
		idx, owner, _, mcIdx, mcMethod, hit := mrb.aotMethodIdxFromCache(recv, mid, fcall)
		if !hit {
			idx, owner = mrb.aotLookupCompiledSlow(recv, mid, fcall)
			idx2, owner2, _, mcIdx2, mcMethod2, hit2 := mrb.aotMethodIdxFromCache(recv, mid, fcall)
			if hit2 {
				idx, owner, mcIdx, mcMethod, hit = idx2, owner2, mcIdx2, mcMethod2, true
			}
		}
		if hit && ic != nil && idx >= 0 && idx < len(st.methods) && st.methods[idx] != nil {
			oc := mrb.aotReceiverClass(recv)
			ic.aotICEntry = aotICEntry{
				cls:    uintptr(unsafe.Pointer(oc)),
				mcIdx:  mcIdx,
				kind:   4,
				method: mcMethod,
				slot:   int32(idx),
			}
		}
		if idx >= 0 && idx < len(st.methods) && st.methods[idx] != nil {
			mi := st.methods[idx]
			if mrb.aotPollNeeded() {
				C._aot_poll(mrb.p)
				if mrb.p.exc != nil {
					return nilValue, mrb.aotExc()
				}
			}
			mcx := mi.cx
			if mi.needCtx {
				mcx = &AotCtx{Cref: mi.cx.Cref, Mid: mid, Super: unsafe.Pointer(owner)}
			}
			ci := mrb.p.c.ci
			vis := ci.vis
			ci.vis = 0
			st.depth++
			var res Value
			var err error
			if mi.fn2 != nil {
				res, err = mi.fn2(mrb, recv, nilValue, mcx, a, b)
			} else {
				slot := &st.argBuf[st.depth-1]
				slot[0] = a
				slot[1] = b
				mrb.setEnterKw(slot[:2], false)
				res, err = mi.fn(mrb, recv, slot[:2], nilValue, mcx, nil)
			}
			st.depth--
			mrb.p.c.ci.vis = vis
			return res, err
		}
	}
	return mrb.aotCall2Slow(self, recv, mid, a, b, fcall)
}

func aotConstHash(key, sym uintptr) uint32 {
	x := uint32(key ^ sym)
	x = ((x >> 16) ^ x) * 0x45d9f3b
	x = ((x >> 16) ^ x) * 0x45d9f3b
	x = (x >> 16) ^ x
	return x & (C.MRB_CONST_CACHE_SIZE - 1)
}

// aotLexicalConstAt mirrors the array-backed iv_tbl used by mruby's variable.c.
// Object's lookup also sees ancestors, and special constants need mruby's
// autoload and deprecation handling. Those lookups use the C path.
func (mrb *MrbState) aotLexicalConstAt(mod Value, sym MrbSym) (value Value, found, handled bool) {
	switch mod.Type() {
	case MrbTTClass, MrbTTModule, MrbTTSClass:
	default:
		return nilValue, false, false
	}
	ptr := mod.unsafePtr()
	cls := (*C.struct_RClass)(ptr)
	if cls == nil || cls == mrb.p.object_class {
		return nilValue, false, false
	}
	type ivTable struct {
		size, capacity C.int
		values         *C.mrb_value
	}
	table := (*ivTable)(unsafe.Pointer(cls.iv))
	if table == nil || table.size == 0 {
		return nilValue, false, true
	}
	keys := unsafe.Slice((*C.mrb_sym)(unsafe.Add(unsafe.Pointer(table.values), uintptr(table.capacity)*unsafe.Sizeof(*table.values))), int(table.size))
	lo, hi := 0, len(keys)
	for lo < hi {
		mid := lo + (hi-lo)/2
		if keys[mid] < C.mrb_sym(sym) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo == len(keys) || keys[lo] != C.mrb_sym(sym) {
		return nilValue, false, true
	}
	value = Value{unsafe.Slice(table.values, int(table.size))[lo]}
	flags := *(*uint32)(unsafe.Add(ptr, 8)) >> 12
	if flags&C.MRB_FL_CLASS_CONST_FLAGS != 0 || value.Type() == MrbTTCData {
		return nilValue, false, false
	}
	return value, true, true
}

func (mrb *MrbState) aotLexicalConstDefinedAt(mod Value, sym MrbSym) bool {
	if _, found, handled := mrb.aotLexicalConstAt(mod, sym); handled {
		return found
	}
	return C.mrb_const_defined_at(mrb.p, mod.v, C.mrb_sym(sym)) != false
}

// AotConstPeek reads a constant without ever invoking const_missing or raising.
// Zero cgo on warm mrb->const_cache.
func (mrb *MrbState) AotConstPeek(cx *AotCtx, sym MrbSym) (Value, bool) {
	var cref *AotCref
	if cx != nil {
		cref = cx.Cref
	}
	if cref == nil || cref.Up == nil {
		baseCls := mrb.p.object_class
		if cref != nil && cref.Class.Pointer() > 65536 {
			baseCls = (*C.struct_RClass)(aotObjPtr(cref.Class))
		}
		key := (*C.struct_mrb_irep)(unsafe.Pointer(baseCls))
		h := aotConstHash(uintptr(unsafe.Pointer(key)), uintptr(sym))
		cc := &mrb.p.const_cache[h]
		if cc.irep == key && cc.sym == C.mrb_sym(sym) && cc.scope == nil {
			return Value{cc.value}, true
		}
	}
	for c := cref; c != nil; c = c.Up {
		if mrb.aotLexicalConstDefinedAt(c.Class, sym) {
			v := mrb.AotConstGet(cx, sym)
			if mrb.p.exc != nil {
				mrb.p.exc = nil
				return nilValue, false
			}
			return v, true
		}
	}
	base := mrb.ObjectClass().Value()
	if cref != nil {
		base = cref.Class
	}
	if C._aot_const_defined_vm(mrb.p, base.v, C.mrb_sym(sym)) == false {
		return nilValue, false
	}
	v := mrb.AotConstGet(cx, sym)
	if mrb.p.exc != nil {
		mrb.p.exc = nil
		return nilValue, false
	}
	return v, true
}

// AotCoreConstOK verifies without side effects that constant sym resolves to
// the expected core module (e.g. Math) and core method id is unmodified.
func (mrb *MrbState) AotCoreConstOK(cx *AotCtx, sym MrbSym, id AotCoreID) bool {
	v, ok := mrb.AotConstPeek(cx, sym)
	if !ok {
		return false
	}
	return mrb.AotCoreOK(id, v)
}

// AotConstMethodOK verifies without side effects that constant clsSym resolves
// to a receiver whose method mid matches compiled method slot.
func (mrb *MrbState) AotConstMethodOK(cx *AotCtx, clsSym, mid MrbSym, slot int) bool {
	v, ok := mrb.AotConstPeek(cx, clsSym)
	if !ok {
		return false
	}
	return mrb.AotCompiledMethodOK(v, mid, slot)
}

// AotStrGetbyte implements String#getbyte(i) in pure Go without cgo.
// Returns (byteVal, isInt, ok): if !ok caller must fall back; if ok && !isInt result is nil.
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

// AotStrOrd implements String#ord in pure Go without cgo for ASCII/BINARY and
// valid UTF-8 strings. Returns (0, false) on empty or invalid UTF-8 so Ruby
// raises ArgumentError via the fallback path.
func (mrb *MrbState) AotStrOrd(s Value) (int64, bool) {
	b, ok := mrb.AotStringBytes(s)
	if !ok || len(b) == 0 {
		return 0, false
	}
	if b[0] < 0x80 {
		return int64(b[0]), true
	}
	up := aotObjPtr(s)
	flags := (*(*uint32)(unsafe.Add(up, 8))) >> 12
	enc := (flags >> 11) & 3 // MRB_STR_ENCODING_SHIFT = 11, 2 bits (1 = BINARY)
	if enc == 1 {
		return int64(b[0]), true
	}
	r, sz := utf8.DecodeRune(b)
	if r == utf8.RuneError && sz == 1 {
		return 0, false
	}
	return int64(r), true
}

func aotStrEncCompat(a, b Value) bool {
	fa := (*(*uint32)(unsafe.Add(aotObjPtr(a), 8))) >> 12
	fb := (*(*uint32)(unsafe.Add(aotObjPtr(b), 8))) >> 12
	ea := (fa >> 11) & 3
	eb := (fb >> 11) & 3
	if ea == eb {
		return true
	}
	// ASCII-7BIT coderange (1) is compatible with both UTF-8 and BINARY
	cra := (fa >> 9) & 3
	crb := (fb >> 9) & 3
	return cra == 1 || crb == 1
}

// AotStrStartWith implements single-argument String#start_with?(prefix) in pure Go.
func (mrb *MrbState) AotStrStartWith(s, prefix Value) (bool, bool) {
	bs, ok1 := mrb.AotStringBytes(s)
	bp, ok2 := mrb.AotStringBytes(prefix)
	if !ok1 || !ok2 || !aotStrEncCompat(s, prefix) {
		return false, false
	}
	return bytes.HasPrefix(bs, bp), true
}

// AotStrInclude implements String#include?(sub) in pure Go.
func (mrb *MrbState) AotStrInclude(s, sub Value) (bool, bool) {
	bs, ok1 := mrb.AotStringBytes(s)
	bp, ok2 := mrb.AotStringBytes(sub)
	if !ok1 || !ok2 || !aotStrEncCompat(s, sub) {
		return false, false
	}
	return bytes.Contains(bs, bp), true
}

// AotStrLen implements String#length / String#size in pure Go without cgo.
// O(1) for 7-bit ASCII and BINARY strings; utf8.RuneCount for valid UTF-8.
func (mrb *MrbState) AotStrLen(s Value) (int64, bool) {
	b, ok := mrb.AotStringBytes(s)
	if !ok {
		return 0, false
	}
	if len(b) == 0 {
		return 0, true
	}
	flags := (*(*uint32)(unsafe.Add(aotObjPtr(s), 8))) >> 12
	cr := (flags >> 9) & 3
	enc := (flags >> 11) & 3
	// A string of any encoding but UTF-8 is flagged BINARY and carries its
	// encoding as a tag the flags do not show (gem/core_ext 00_encoding.rb:
	// UTF-16 and UTF-32 are not one byte a character): String#length decides.
	if enc == 1 {
		return 0, false
	}
	if cr == 1 { // MRB_STR_CODERANGE_7BIT
		return int64(len(b)), true
	}
	if cr == 2 || (cr == 0 && utf8.Valid(b)) { // MRB_STR_CODERANGE_VALID
		return int64(utf8.RuneCount(b)), true
	}
	return 0, false
}

// Tagged Ruby encodings use mruby's binary flag. The Ruby wrapper must
// handle those strings, including two strings with different encoding tags.
func aotPlainUTF8Pair(a, b Value) bool {
	const mask = uint32(C.MRB_STR_ENCODING_MASK) << 12
	return (*(*uint32)(unsafe.Add(aotObjPtr(a), 8))|*(*uint32)(unsafe.Add(aotObjPtr(b), 8)))&mask == 0
}

// aotAppendKeepsEncoding reports whether appending src (its bytes sb) onto dst
// leaves dst a plain UTF-8 string: src is plain UTF-8 too, or tagged US-ASCII
// (what Integer#to_s answers) with only 7-bit bytes.
func aotAppendKeepsEncoding(dst, src Value, sb []byte) bool {
	const mask = uint32(C.MRB_STR_ENCODING_MASK) << 12
	if *(*uint32)(unsafe.Add(aotObjPtr(dst), 8))&mask != 0 {
		return false
	}
	sw := *(*uint32)(unsafe.Add(aotObjPtr(src), 8)) & mask
	if sw == 0 {
		return true
	}
	if sw>>(12+C.MRB_STR_ENCODING_SHIFT) != 2 { // not US-ASCII
		return false
	}
	for _, c := range sb {
		if c >= 0x80 {
			return false
		}
	}
	return true
}

// AotHashFromLocal builds a Ruby Hash from a compiled method's Go-owned local
// hash (keys in insertion order, Integer or Symbol keys, Integer or Float
// values), with its Hash.new default when it has one.
func (mrb *MrbState) AotHashFromLocal(keys []int64, skeys []string, symKeys bool, vi []int64, vf []float64, floatVals, hasDef bool, defI int64, defF float64) Value {
	n := len(keys) + len(skeys)
	h := Value{C.mrb_hash_new_capa(mrb.p, C.mrb_int(n))}
	for i := 0; i < n; i++ {
		var kv, vv Value
		switch {
		case len(skeys) > 0:
			kv = mrb.AotStrNew(skeys[i])
			kv = Value{C.mrb_obj_freeze(mrb.p, kv.v)}
		case symKeys:
			kv = MrbSymbolValue(MrbSym(keys[i]))
		default:
			kv = mrb.AotIntValue(keys[i])
		}
		if floatVals {
			vv = mrb.AotFloatValue(vf[i])
		} else {
			vv = mrb.AotIntValue(vi[i])
		}
		C.mrb_hash_set(mrb.p, h.v, kv.v, vv.v)
	}
	if hasDef {
		d := mrb.AotIntValue(defI)
		if floatVals {
			d = mrb.AotFloatValue(defF)
		}
		mrb.Funcall(h, mrb.Intern("default="), d)
	}
	return h
}

// AotIsPlainStr reports whether v is a String of plain UTF-8 (no other
// encoding tag): what a typed function takes as a String parameter.
func (mrb *MrbState) AotIsPlainStr(v Value) bool {
	const mask = uint32(C.MRB_STR_ENCODING_MASK) << 12
	// exactly String (a subclass or a singleton could override what the typed code inlines)
	return v.Type() == MrbTTString && v.Pointer() > 65536 && *(*uint32)(unsafe.Add(aotObjPtr(v), 8))&mask == 0 &&
		(*C.struct_RBasic)(aotObjPtr(v)).c == mrb.p.string_class
}

// AotAppendInt appends the decimal digits of n to b (a local String's bytes).
func AotAppendInt(b []byte, n int64) []byte { return strconv.AppendInt(b, n, 10) }

// AotLocalStrSize is String#size of a local String's bytes (UTF-8 characters);
// false when they are not valid UTF-8 (the generic code decides then).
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

// AotStrFromLocal boxes a local String's bytes into an mruby String: UTF-8, or
// US-ASCII when it is what Integer#to_s answered and nothing was appended.
func (mrb *MrbState) AotStrFromLocal(b []byte, ascii bool) Value {
	var p *C.char
	if len(b) > 0 {
		p = (*C.char)(unsafe.Pointer(&b[0]))
	}
	if ascii {
		return Value{C._aot_str_new_ascii(mrb.p, p, C.mrb_int(len(b)))}
	}
	return Value{C.mrb_str_new(mrb.p, p, C.mrb_int(len(b)))}
}

// AotIntToS is Integer#to_s for a Fixnum: its decimal digits as a US-ASCII String.
func (mrb *MrbState) AotIntToS(n int64) Value {
	var buf [24]byte
	b := strconv.AppendInt(buf[:0], n, 10)
	return Value{C._aot_str_new_ascii(mrb.p, (*C.char)(unsafe.Pointer(&buf[0])), C.mrb_int(len(b)))}
}

// AotStrConcatInPlace appends src onto dst in pure Go (zero cgo) when dst is
// a non-frozen, non-chilled, normal heap RString with spare capacity and src
// is a distinct String with compatible encoding. Returns false when growth,
// unsharing, frozen/chilled error, or Integer coercion requires the fallback.
func (mrb *MrbState) AotStrConcatInPlace(dst, src Value) bool {
	if dst.Type() != MrbTTString || src.Type() != MrbTTString {
		return false
	}
	if dst.Pointer() <= 65536 || src.Pointer() <= 65536 || dst.Pointer() == src.Pointer() {
		return false
	}
	up := aotObjPtr(dst)
	word := *(*uint32)(unsafe.Add(up, 8))
	// Reject frozen (bit 11)
	if (word & (1 << 11)) != 0 {
		return false
	}
	flags := word >> 12
	// Reject ORUBY_STRING_CHILLED (bit 18): mutating it has to be reported
	if (flags & (1 << 18)) != 0 {
		return false
	}
	sb, ok := mrb.AotStringBytes(src)
	if !ok || !aotAppendKeepsEncoding(dst, src, sb) {
		return false
	}
	if len(sb) == 0 {
		return true
	}
	// A plain heap string with spare capacity takes the bytes here; a shared
	// (a fresh copy of a literal), embedded or full one goes to mrb_str_cat,
	// which unshares and grows it (it cannot raise: not frozen, short).
	if (flags & 15) == 0 {
		dlen := *(*int64)(unsafe.Add(up, 16))
		dcapa := *(*int64)(unsafe.Add(up, 24))
		newLen := dlen + int64(len(sb))
		dp := *(**byte)(unsafe.Add(up, 32))
		if newLen <= dcapa && dp != nil {
			dstSlice := unsafe.Slice(dp, int(dcapa)+1)
			copy(dstSlice[dlen:], sb)
			dstSlice[newLen] = 0
			*(*int64)(unsafe.Add(up, 16)) = newLen
			// Update coderange conservatively: keep 7BIT only if both are 7BIT, else clear to UNKNOWN
			sflags := (*(*uint32)(unsafe.Add(aotObjPtr(src), 8))) >> 12
			if ((flags>>9)&3) != 1 || ((sflags>>9)&3) != 1 {
				*(*uint32)(unsafe.Add(up, 8)) = word &^ (3 << (12 + 9))
			}
			return true
		}
	}
	C._aot_str_cat_raw(mrb.p, dst.v, (*C.char)(unsafe.Pointer(&sb[0])), C.mrb_int(len(sb)))
	*(*uint32)(unsafe.Add(up, 8)) &^= 3 << (12 + 9)
	return true
}

// AotStrASCIIOp runs strip (0), downcase (1), or upcase (2) in 1 cgo call
// without VM frame/visibility overhead when s is 7-bit ASCII or BINARY.
func (mrb *MrbState) AotStrASCIIOp(s Value, op int) (Value, bool) {
	if s.Type() != MrbTTString || s.Pointer() <= 65536 {
		return nilValue, false
	}
	flags := (*(*uint32)(unsafe.Add(aotObjPtr(s), 8))) >> 12
	cr := (flags >> 9) & 3
	enc := (flags >> 11) & 3
	if cr != 1 && enc != 1 {
		// Check ASCII quickly for small/unknown coderange strings
		if cr != 0 {
			return nilValue, false
		}
		b, ok := mrb.AotStringBytes(s)
		if !ok {
			return nilValue, false
		}
		for _, ch := range b {
			if ch >= 0x80 {
				return nilValue, false
			}
		}
	}
	return Value{C._aot_str_ascii_op(mrb.p, s.v, C.int(op))}, true
}

// AotStrGsubPlain runs plain-string gsub(pat, rep) in 1 cgo call when pat is a
// non-empty String, rep is a String with no backslash escapes, and encodings match.
func (mrb *MrbState) AotStrGsubPlain(s, pat, rep Value) (Value, bool) {
	if s.Type() != MrbTTString || pat.Type() != MrbTTString || rep.Type() != MrbTTString {
		return nilValue, false
	}
	pb, ok1 := mrb.AotStringBytes(pat)
	rb, ok2 := mrb.AotStringBytes(rep)
	if !ok1 || !ok2 || len(pb) == 0 || bytes.IndexByte(rb, '\\') >= 0 {
		return nilValue, false
	}
	if !aotStrEncCompat(s, pat) || !aotStrEncCompat(s, rep) {
		return nilValue, false
	}
	return Value{C._aot_str_gsub_plain(mrb.p, s.v, pat.v, rep.v)}, true
}

// AotStrSplitPlain runs 1-argument split(sep) in 1 cgo call when sep is a
// non-empty, non-single-space String with compatible encoding.
func (mrb *MrbState) AotStrSplitPlain(s, sep Value) (Value, bool) {
	if s.Type() != MrbTTString || sep.Type() != MrbTTString {
		return nilValue, false
	}
	sb, ok := mrb.AotStringBytes(sep)
	if !ok || len(sb) == 0 || (len(sb) == 1 && sb[0] == ' ') {
		return nilValue, false
	}
	if !aotStrEncCompat(s, sep) {
		return nilValue, false
	}
	return Value{C._aot_str_split_plain(mrb.p, s.v, sep.v)}, true
}

// AotStrEq implements String#== in pure Go (zero cgo) when String#== is
// unmodified (AotIdxStrEq) and both operands are plain Strings with compatible
// encodings.
func (mrb *MrbState) AotStrEq(a, b Value) (bool, bool) {
	if !mrb.AotIdxOK(AotIdxStrEq, a) || b.Type() != MrbTTString || b.Pointer() <= 65536 {
		return false, false
	}
	if (*C.struct_RBasic)(aotObjPtr(b)).c != mrb.p.string_class {
		return false, false
	}
	ba, ok1 := mrb.AotStringBytes(a)
	bb, ok2 := mrb.AotStringBytes(b)
	if !ok1 || !ok2 {
		return false, false
	}
	if !aotPlainUTF8Pair(a, b) {
		return false, false
	}
	if len(ba) != len(bb) {
		return false, true
	}
	if len(ba) == 0 {
		return true, true
	}
	return bytes.Equal(ba, bb), true
}

// AotStrEndWith implements single-argument String#end_with?(suffix) in pure Go.
func (mrb *MrbState) AotStrEndWith(s, suffix Value) (bool, bool) {
	bs, ok1 := mrb.AotStringBytes(s)
	bp, ok2 := mrb.AotStringBytes(suffix)
	if !ok1 || !ok2 || !aotPlainUTF8Pair(s, suffix) {
		return false, false
	}
	return bytes.HasSuffix(bs, bp), true
}

// AotHashKeyPFast implements Hash#key?(k) / Hash#has_key?(k) in pure Go for
// small hashes with immediate/string/symbol keys.
func (mrb *MrbState) AotHashKeyPFast(h, key Value) (bool, bool) {
	_, found, handled := hashGetSmall(h, key)
	return found, handled
}

// Capture Kernel#is_a? and Module#=== before application or embedding code can redefine it.
func (mrb *MrbState) aotCaptureBuiltinIsA() {
	var found C.mrb_bool
	m := C._aot_intrinsic_method(mrb.p, mrb.p.kernel_module, C.mrb_sym(SymQ_is_a), &found)
	if bool(found) && m.flags&C.MRB_METHOD_VISIBILITY_MASK == C.MRB_METHOD_PUBLIC_FL {
		mrb.aotBuiltinIsA = m
	}
	m = C._aot_intrinsic_method(mrb.p, mrb.p.module_class, C.mrb_sym(OpSym_eqq), &found)
	if bool(found) {
		mrb.aotBuiltinModEqq = m
	}
}

// AotIsA answers the original public Kernel#is_a? on a warm method cache.
func (mrb *MrbState) AotIsA(recv, mod Value) (Value, bool) {
	cls := mrb.aotReceiverClass(recv)
	expected := mrb.aotBuiltinIsA
	if cls == nil || expected == (C.mrb_method_t{}) || !mrb.aotCacheMatch(cls, C.mrb_sym(SymQ_is_a), expected) {
		return nilValue, false
	}
	return mrb.aotKindOf(cls, mod)
}

// AotRescueP implements the VM's class-chain test for OP_RESCUE, while the
// class or module has no === of its own (AotOpRescueP calls that one).
func (mrb *MrbState) AotRescueP(exc, mod Value) (Value, bool) {
	if mod.Type() != MrbTTClass && mod.Type() != MrbTTModule {
		return nilValue, false
	}
	cls, eqq := mrb.aotReceiverClass(mod), mrb.aotBuiltinModEqq
	if cls == nil || eqq == (C.mrb_method_t{}) || !mrb.aotCacheMatch(cls, C.mrb_sym(OpSym_eqq), eqq) {
		return nilValue, false
	}
	return mrb.aotKindOf(mrb.aotReceiverClass(exc), mod)
}

func (mrb *MrbState) aotKindOf(cls *C.struct_RClass, mod Value) (Value, bool) {
	switch mod.Type() {
	case MrbTTClass, MrbTTModule, MrbTTSClass, MrbTTIClass:
	default:
		return nilValue, false
	}
	if mod.Pointer() <= 65536 {
		return nilValue, false
	}
	target := (*C.struct_RClass)(aotObjPtr(mod))
	const prepended = uint32(C.MRB_FL_CLASS_IS_PREPENDED) << 12
	const origin = uint32(C.MRB_FL_CLASS_IS_ORIGIN) << 12
	if *(*uint32)(unsafe.Add(unsafe.Pointer(target), 8))&prepended != 0 {
		for target = target.super; *(*uint32)(unsafe.Add(unsafe.Pointer(target), 8))&origin == 0; target = target.super {
		}
	}
	for c := cls; c != nil; c = c.super {
		if c == target || c.mt == target.mt {
			return True.Value(), true
		}
	}
	return False.Value(), true
}

// AotNilP implements Object#nil? / NilClass#nil? / TrueClass#nil? / FalseClass#nil?
// in pure Go (zero cgo on warm method cache).
func (mrb *MrbState) AotNilP(recv Value) (Value, bool) {
	if mrb.aot == nil {
		return nilValue, false
	}
	if recv.IsNil() {
		if mrb.AotCoreClassOK(AotCoreNilNilP) {
			return True.Value(), true
		}
		return nilValue, false
	}
	switch recv.Type() {
	case MrbTTTrue:
		if mrb.AotCoreClassOK(AotCoreTrueNilP) {
			return False.Value(), true
		}
		return nilValue, false
	case MrbTTFalse:
		if mrb.AotCoreClassOK(AotCoreFalseNilP) {
			return False.Value(), true
		}
		return nilValue, false
	}
	oc := mrb.aotReceiverClass(recv)
	if oc == nil {
		return nilValue, false
	}
	s := &mrb.aot.coreIntrinsics[AotCoreObjNilP]
	if s.cls == nil || !mrb.aotCacheMatch(oc, s.mid, s.method) {
		return nilValue, false
	}
	return False.Value(), true
}

// AotIdentEq is the pure runtime's identity shortcut for compiled ==/!=
// sites (BasicObject's == and != in force). The cgo build sends the
// operator as before: ok is always false.
func (mrb *MrbState) AotIdentEq(a, b Value) (eq, ok bool) { return false, false }
