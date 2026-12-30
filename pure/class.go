// RClass, method tables, lookup, singleton and include classes.
// Port of: src/class.c, include/mruby/class.h

package pure

import (
	"cmp"
	"maps"
	"reflect"
	"slices"
	"unsafe"
	"weak"
)

// Method visibility, as mrb_method_t flags.
const (
	VisPublic    uint8 = 0
	VisPrivate   uint8 = 1
	VisProtected uint8 = 2
	// visModuleFunc is a body's default "visibility" after a bare
	// module_function (CallInfo.vis, AotScope): later defs become a public
	// singleton method plus a private instance method
	visModuleFunc uint8 = 3
)

// Method is a method table entry (mrb_method_t): a bytecode proc or a Go
// function. The zero Method is "undefined" (MRB_METHOD_UNDEF).
type Method struct {
	Proc *RProc
	Func MrbFuncV
	// aot is the compiled method behind Func (aot.go), which compiled code
	// calls directly
	aot   *aotMethod
	Aspec MrbAspec
	// name is the name the method was defined under. An alias keeps it, so
	// `super` and __method__ in the aliased body use the original name.
	name MrbSym
	// attr is the instance variable of an attr_reader/attr_writer
	attr MrbSym
	Vis  uint8
	// special marks builtins a call site can run inline (invoker.go)
	special uint8
	flags   uint16
}

const (
	methodFlagUndef uint16 = 1 << iota
	// methodFlagNeedsFrame: a Go method that inspects call frames itself (Class#new's
	// generic path, block_given?), which a call site must not run frameless
	methodFlagNeedsFrame
	// methodFlagNoPanic marks core Go methods defined during initCore that cannot panic,
	// allowing Go-to-Go dispatch to skip defer recover().
	methodFlagNoPanic
	// methodFlagZsuper marks a visibility change of an inherited method
	// (`private :m` in a module that only inherits m): MRI's ZSUPER entry.
	// Lookup goes on to the method it stands for, which keeps its owner, so
	// a `super` in its body starts after that owner, not after the module
	// that changed the visibility; the entry gives only the visibility.
	methodFlagZsuper
	// methodFlagFramelessBlock: an audited Go iterator that reads its block
	// only through iterBlock/GetArgsBlock, so compiled code may call it
	// frameless with a compiled block (framelessCall.blk)
	methodFlagFramelessBlock
	// methodFlagSend: the built-in send/__send__ (methodFlagPublicSend:
	// public_send), which compiled call sites dispatch to the named method
	// themselves (aotSend) instead of calling objSend
	methodFlagSend
	methodFlagPublicSend
	// methodFlagNoFL: a 0-arg Go method that never calls GetArgs*, GetMID,
	// rubyCaller, BlockGiven, or KeywordArgs*, so invoke can skip mrb.fl save/restore.
	methodFlagNoFL
	// methodFlagLeaf: a Go method that never re-enters Ruby (cannot grow
	// mrb.c.stack), so vmExecLoop can skip refreshing fs.regs after it.
	methodFlagLeaf
)

func (m Method) isUndef() bool      { return m.flags&methodFlagUndef != 0 }
func (m Method) isNeedsFrame() bool { return m.flags&methodFlagNeedsFrame != 0 }
func (m Method) isNoPanic() bool    { return m.flags&methodFlagNoPanic != 0 }
func (m Method) isNoFL() bool       { return m.flags&methodFlagNoFL != 0 }
func (m Method) isLeaf() bool       { return m.flags&methodFlagLeaf != 0 }

// framelessBlock reports whether compiled code may call m frameless with a
// compiled block (methodFlagFramelessBlock).
func (m Method) framelessBlock() bool {
	return m.flags&methodFlagFramelessBlock != 0 && m.frameless()
}

// Method.special values.
const (
	methodPlain               uint8 = iota
	methodClassNew                  // Class#new
	methodAttrReader                // attr_reader: returns @attr
	methodAttrWriter                // attr_writer: sets @attr
	methodAryPush                   // Array#<< (compiled code appends directly: aot_call.go)
	methodStrUminus                 // String#-@ (a frozen literal is cached per site: opFString)
	methodInitCopyNop               // a built-in initialize_copy: nothing left for dup (objDup) to do
	methodConstAddedNop             // Module#const_added: no hook to call (constAdded)
	methodIdentityEql               // Kernel#eql? compares object identity
	methodHashEql                   // Hash#eql? compares entries
	methodAryEql                    // Array#eql? compares elements
	methodHashDigest                // Hash#hash hashes entries
	methodBuiltinCmp                // Integer/Float/String/Symbol#<=> (sorts compare inline: cmp_fast.go)
	methodObjNot                    // BasicObject#!
	methodObjNilP                   // Kernel#nil?
	methodRespondMissingFalse       // Kernel#respond_to_missing? returns false
	methodObjEqual                  // BasicObject#==, #equal?, Module#==
	methodObjIsA                    // Kernel#is_a?, #kind_of?
	methodObjClass                  // Kernel#class
	methodModEqq                    // Module#===
	methodHashAref                  // Hash#[]
	methodHashKeyP                  // Hash#key?
	methodHashEmptyP                // Hash#empty?
	methodHashDig                   // Hash#dig, Array#dig
	methodAryMin                    // Array#min
	methodAryMax                    // Array#max
	methodIntAnd                    // Integer#&
	methodIntOr                     // Integer#|
	methodIntXor                    // Integer#^
	methodRangeMin                  // Range#min
	methodIntTimes                  // Integer#times
	methodAryEach                   // Array#each
	methodStrEmptyP                 // String#empty?
	methodStrToS                    // String#to_s, #to_str
	methodStrConcat                 // String#<<, #concat
	methodStrBytesize               // String#bytesize
	methodStrForceEncoding          // String#force_encoding
	methodStrEq                     // String#==
	methodNumEqual                  // Integer#==, Float#==
	methodAryEmptyP                 // Array#empty?
	methodAryAref                   // Array#[]
	methodSymName                   // Symbol#name, #id2name
	methodOrubyRelit                // Kernel.__oruby_relit
	methodOrubyKwsplat              // Kernel.__oruby_kwsplat
	methodOrubyLiteralFreeze        // Kernel.__oruby_literal_freeze
	methodDefinedIvar               // Kernel#__defined_ivar? (opDefinedIvar answers inline)
	methodAryHash                   // Array#hash (opArrayHash hashes `[a, b].hash` without the Array)
	methodObjCaseEq                 // Kernel#=== (case/when): rb_equal
	methodObjNotEqual               // BasicObject#!=: !(a == b)
	methodNotImplement              // rb_f_notimplement: exists, raises NotImplementedError, respond_to? is false
	methodProcCall                  // Proc#call, #[], #yield, #===
	methodArySize                   // Array#size, #length
	methodHashSize                  // Hash#size, #length
	methodObjInstanceOf             // Kernel#instance_of?
	methodKernelArray               // Kernel#Array (fast when arg is already Array)
	methodKernelHash                // Kernel#Hash (fast when arg is already Hash)
	methodFloatPow                  // Float#**
	methodFloatDivmod               // Float#divmod
	methodIntToS                    // Integer#to_s (fast Fixnum interpolation in strCatValue)
)

// frameless reports whether m is a Go method a call site may run without a
// frame, including builtins marked for direct calls by other runtime paths.
func (m Method) frameless() bool {
	if m.Func == nil || m.isNeedsFrame() {
		return false
	}
	switch m.special {
	case methodPlain, methodAryPush, methodStrUminus, methodIdentityEql, methodHashEql, methodAryEql, methodHashDigest, methodBuiltinCmp,
		methodObjNot, methodObjNilP, methodRespondMissingFalse, methodObjEqual, methodObjIsA, methodObjClass, methodModEqq,
		methodHashAref, methodHashKeyP, methodHashEmptyP, methodHashDig, methodAryMin, methodAryMax, methodIntAnd, methodIntOr, methodIntXor, methodRangeMin, methodIntTimes, methodAryEach, methodStrEmptyP, methodStrToS, methodStrBytesize, methodStrForceEncoding, methodStrEq,
		methodNumEqual, methodAryEmptyP, methodAryAref, methodSymName,
		methodOrubyRelit, methodOrubyKwsplat, methodOrubyLiteralFreeze, methodDefinedIvar, methodAryHash, methodObjCaseEq, methodObjNotEqual,
		methodArySize, methodHashSize, methodObjInstanceOf, methodKernelArray, methodKernelHash, methodFloatPow, methodFloatDivmod, methodIntToS:
		return true
	}
	return false
}

// rubyCode reports whether m was written in Ruby: bytecode, a block, or
// compiled Ruby (m.aot), not a builtin Go method. Hooks and overrides of
// builtins (#hash, #method_missing, .inherited) are looked for this way.
func (m Method) rubyCode() bool { return m.Proc != nil || m.aot != nil }

// Defined reports whether the method has a body.
func (m Method) Defined() bool { return !m.isUndef() && (m.Proc != nil || m.Func != nil) }

// RClass is a class, module, singleton class or include-class
// (struct RClass). For an ICLASS, RBasic.c is the module it stands for and
// mt is the module's own table.
type RClass struct {
	RBasic
	iv    *ivTable
	mrb   *MrbState
	mt    *methodTable
	super *RClass
	name  string // set when assigned to a constant (classname cache)
	// tmpName marks name as set_temporary_name's: a constant still names it
	tmpName bool
	// constScope marks a singleton class a constant lookup started from
	// (the innermost lexical scope: `class << obj`, an eval on obj): only
	// then can a module extending its object change a cached lookup
	constScope bool
	// attached is the object a singleton class belongs to.
	attached      Value
	refinements   map[*RClass]*RClass
	privConst     map[MrbSym]bool // private_constant's names
	refinedTarget *RClass

	// instTT is the type of the objects allocObject makes for this class
	// (0 until the first one); ivHint the most instance variables an
	// instance has had, the capacity the next one starts with.
	instTT Type
	ivHint uint16

	// serial changes whenever a method lookup from this class could answer
	// differently: a method defined, removed or made undefined here or in
	// an ancestor, or a module included. Call-site caches compare it.
	serial uint32
	// plainAnswer is serial+1 when CheckFuncall found that nothing but
	// mruby's own respond_to?, respond_to_missing? and method_missing
	// answers for instances
	plainAnswer uint32
	// methodReplaced: a method of the class's own was defined again or
	// removed after its first definition (someone patched the class)
	methodReplaced bool
	// replacedMethods names them
	replacedMethods map[MrbSym]struct{}
	// resolved caches FindMethod answers for lookups that start here
	// (dropped when serial changes). Small classes/singletons stay in the
	// inline array before promoting to a Go map.
	resolvedInline    [resolvedInlineCap]resolvedEntry
	resolvedInlineLen uint8
	resolved          map[MrbSym]resolvedMethod
	// dependents are the classes whose lookups pass through this one: its
	// subclasses (singleton classes included) and, for a module, the
	// classes that include it. Weak, so an anonymous or singleton class can
	// still be collected.
	dependents []weak.Pointer[RClass]
	// kindOf caches IsKindOf answers for objects of this class, keyed on
	// the module and on serial, which moves whenever the ancestry does
	// (methodsChanged on include/prepend/extend): Rails models have long
	// chains that a negative kind_of?/=== otherwise walks to the end.
	kindOf     [4]kindOfEntry
	kindOfNext uint8
	// identHash is the serial at which #hash, looked up from here, was
	// Kernel#hash (identity): a Hash keyed on such objects (classes,
	// models' singletons, plain objects) skips the lookup. 0: unknown.
	identHash uint32
	// identEq is the serial at which == and != here were BasicObject's
	// (identity), identEqOK the answer then; 0: unknown
	identEq   uint32
	identEqOK bool
	// structMembers caches a Struct subclass's member symbols (struct.go)
	structMembers []MrbSym
}

type kindOfEntry struct {
	mod    *RClass
	serial uint32
	is     bool
}

const resolvedInlineCap = 2

type resolvedEntry struct {
	mid MrbSym
	r   resolvedMethod
}

// resolvedMethod is a FindMethod answer: the method (undefined when there
// is none) and the class or ICLASS whose table holds it.
type resolvedMethod struct {
	m     Method
	owner *RClass
}

func (c *RClass) Value() Value { return objValue(&c.RBasic) }

func (c *RClass) IsNil() bool { return c == nil }

func (c *RClass) Name() string {
	if c == nil {
		return ""
	}
	return c.mrb.ClassName(c)
}

// Super returns the superclass link (including ICLASSes).
func (c *RClass) Super() *RClass { return c.super }

const methodTableSmallMax = 6

type methodEntry struct {
	mid MrbSym
	m   Method
}

type methodTable struct {
	small []methodEntry
	m     map[MrbSym]Method // nil while len(small) <= methodTableSmallMax
	// aliased: for an alias of an inherited method, the class or module the
	// method is from. `super` in its body starts there (lookupMethod).
	aliased map[MrbSym]*RClass
}

func newMethodTable() *methodTable { return &methodTable{} }

func (mt *methodTable) get(mid MrbSym) (Method, bool) {
	if mt == nil {
		return Method{}, false
	}
	if mt.m != nil {
		m, ok := mt.m[mid]
		return m, ok
	}
	for i := range mt.small {
		if mt.small[i].mid == mid {
			return mt.small[i].m, true
		}
	}
	return Method{}, false
}

func (mt *methodTable) set(mid MrbSym, m Method) {
	if mt.m != nil {
		mt.m[mid] = m
		return
	}
	for i := range mt.small {
		if mt.small[i].mid == mid {
			mt.small[i].m = m
			return
		}
	}
	if len(mt.small) < methodTableSmallMax {
		mt.small = append(mt.small, methodEntry{mid: mid, m: m})
		return
	}
	mp := make(map[MrbSym]Method, methodTableSmallMax+2)
	for _, e := range mt.small {
		mp[e.mid] = e.m
	}
	mp[mid] = m
	mt.small = nil
	mt.m = mp
}

func (mt *methodTable) del(mid MrbSym) {
	if mt == nil {
		return
	}
	delete(mt.aliased, mid)
	if mt.m != nil {
		delete(mt.m, mid)
		return
	}
	for i := range mt.small {
		if mt.small[i].mid == mid {
			last := len(mt.small) - 1
			mt.small[i] = mt.small[last]
			mt.small[last] = methodEntry{}
			mt.small = mt.small[:last]
			return
		}
	}
}

func (mt *methodTable) each(fn func(mid MrbSym, m Method)) {
	if mt == nil {
		return
	}
	if mt.m != nil {
		for mid, m := range mt.m {
			fn(mid, m)
		}
		return
	}
	for _, e := range mt.small {
		fn(e.mid, e.m)
	}
}

func (mt *methodTable) clone() *methodTable {
	if mt == nil {
		return nil
	}
	if mt.m != nil {
		cp := make(map[MrbSym]Method, len(mt.m))
		for mid, m := range mt.m {
			cp[mid] = m
		}
		return &methodTable{m: cp, aliased: maps.Clone(mt.aliased)}
	}
	if len(mt.small) == 0 {
		return &methodTable{}
	}
	cp := make([]methodEntry, len(mt.small))
	copy(cp, mt.small)
	return &methodTable{small: cp, aliased: maps.Clone(mt.aliased)}
}

func (mt *methodTable) len() int {
	if mt == nil {
		return 0
	}
	if mt.m != nil {
		return len(mt.m)
	}
	return len(mt.small)
}

// MrbFuncV is a method implemented in Go. It reads its arguments with the
// GetArgs* family and returns the result. To raise, it returns
// mrb.Raise(...): the exception is recorded in the state and the VM unwinds
// once the function returns (mruby's cfunc epilogue).
type MrbFuncV func(mrb *MrbState, self Value) Value

// MrbFuncT is oruby's method signature, kept for source compatibility.
type MrbFuncT func(mrb *MrbState, self Value) MrbValue

func (mrb *MrbState) allocClass(tt Type, klass *RClass, super *RClass) *RClass {
	var mt *methodTable
	if tt != MrbTTSClass && tt != MrbTTIClass {
		mt = newMethodTable()
	}
	c := &RClass{mrb: mrb, super: super, mt: mt, serial: mrb.newSerial()}
	c.tt = tt
	c.setClass(klass)
	if super != nil && tt != MrbTTIClass {
		c.instTT = super.instTT
		super.addDependent(c)
	}
	mrb.registerObj(&c.RBasic)
	if tt != MrbTTSClass && tt != MrbTTIClass {
		mrb.pinNursery(c.val)
	}
	return c
}

func (mrb *MrbState) newSerial() uint32 {
	mrb.classSerial++
	return mrb.classSerial
}

func (c *RClass) addDependent(d *RClass) {
	if len(c.dependents) == cap(c.dependents) && cap(c.dependents) >= 16 {
		live := c.dependents[:0]
		for _, w := range c.dependents {
			if w.Value() != nil {
				live = append(live, w)
			}
		}
		clear(c.dependents[len(live):])
		c.dependents = live
	}
	c.dependents = append(c.dependents, weak.Make(d))
}

// methodsChanged invalidates the lookups that pass through c: c's own and
// those of every class depending on it, transitively (the per-class
// version of mruby's mrb_mc_clear_by_class). A lookup can also start at an
// included module's iclass in a dependent's chain (super from a method of
// the dependent): those iclasses are invalidated with their class.
func (mrb *MrbState) methodsChanged(c *RClass) {
	serial := mrb.newSerial()
	stack := []*RClass{c}
	for len(stack) > 0 {
		k := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if k.serial == serial {
			continue // reached twice (a module included along two paths)
		}
		k.forgetLookups(serial)
		if k == mrb.arrayClass || k == mrb.hashClass {
			mrb.aryArefID, mrb.hashArefID = 0, 0
		}
		for ic := k.super; ic != nil && ic.tt == MrbTTIClass && ic.serial != serial; ic = ic.super {
			ic.forgetLookups(serial)
		}
		live := k.dependents[:0]
		for _, w := range k.dependents {
			if d := w.Value(); d != nil {
				live = append(live, w)
				stack = append(stack, d)
			}
		}
		clear(k.dependents[len(live):])
		k.dependents = live
	}
}

// forgetLookups drops k's cached lookups and moves its serial, so that
// the call sites keyed on k miss.
func (k *RClass) forgetLookups(serial uint32) {
	k.serial = serial
	k.resolved = nil
	if k.resolvedInlineLen > 0 {
		clear(k.resolvedInline[:k.resolvedInlineLen])
		k.resolvedInlineLen = 0
	}
}

// singletonClassOf returns the singleton class of a class or module,
// creating it (prepare_singleton_class). A class's singleton class inherits
// from its superclass's singleton class, so class methods are inherited.
func (mrb *MrbState) singletonClassOf(o *RBasic) *RClass {
	if sc := mrb.basicClass(o); sc != nil && sc.tt == MrbTTSClass && sc.attached == o.val {
		return sc
	}
	var super *RClass
	switch o.tt {
	case MrbTTClass, MrbTTSClass:
		// a singleton class too: an object's singleton class inherits from
		// the object's class, so its own singleton class inherits from that
		// class's (obj.singleton_class.class_method, as MRI and mruby)
		k := (*RClass)(unsafePointer(o))
		s := k.super
		for s != nil && s.tt == MrbTTIClass {
			s = s.super
		}
		if s != nil {
			super = mrb.singletonClassOf(&s.RBasic)
		} else {
			super = mrb.classClass
		}
	default:
		super = mrb.basicClass(o)
	}
	sc := mrb.allocClass(MrbTTSClass, mrb.classClass, super)
	sc.attached = objValue(o)
	if o.tt == MrbTTClass || o.tt == MrbTTSClass {
		// the singleton class of a class is itself an instance of Class's
		// singleton chain; keep it simple: Class
		sc.setClass(mrb.classClass)
	} else if super != nil {
		// an object's singleton class answers its class's class methods
		// (MRI: its singleton class inherits from the class's). mruby makes
		// that singleton class here; the class's own one, which already
		// exists, finds the same methods without an allocation per
		// singleton (singleton_class makes the real one when asked)
		sc.setClass(mrb.singletonClassOf(&super.RBasic))
	}
	// the object's lookups now start at sc, a new class: caches keyed by
	// the old class simply stop matching it
	o.setClass(sc)
	mrb.wbBasic(o, &sc.RBasic)
	return sc
}

// SingletonClass returns v's singleton class (mrb_singleton_class).
func (mrb *MrbState) SingletonClass(v Value) (*RClass, error) {
	switch v.Type() {
	case MrbTTFalse, MrbTTTrue:
		if v.IsNil() {
			return mrb.nilClass, nil
		}
		if v.IsTrue() {
			return mrb.trueClass, nil
		}
		return mrb.falseClass, nil
	case MrbTTInteger, MrbTTFloat, MrbTTSymbol, MrbTTCptr, MrbTTBigInt:
		return nil, mrb.errorf(mrb.typeError, "can't define singleton")
	}
	return mrb.singletonClassOf(v.basic()), nil
}

// ClassOf returns the class used for method lookup on v (mrb_class).
// classIDInline returns v's classID for Fixnums, Flonums, and heap objects
// of this state, or 0 for other immediates / foreign handles.
func (mrb *MrbState) classIDInline(v Value) uint32 {
	if v&1 != 0 {
		return mrb.intClassID
	}
	if v&3 == 2 {
		return mrb.floatClassID
	}
	if v&7 == 0 && v != 0 && uint16(v>>52) == mrb.stateID {
		id := uint32(v >> 8)
		if id&objSlabIDBit != 0 {
			slot := id &^ objSlabIDBit
			return mrb.objSlabs[slot>>objSlabShift][slot&objSlabMask].classID
		}
		if id&strSlabIDBit != 0 {
			slot := id &^ strSlabIDBit
			return mrb.strSlabs[slot>>strSlabShift][slot&strSlabMask].classID
		}
		if id&arySlabIDBit != 0 {
			slot := id &^ arySlabIDBit
			return mrb.arySlabs[slot>>arySlabShift][slot&arySlabMask].classID
		}
		if id&hashSlabIDBit != 0 {
			slot := id &^ hashSlabIDBit
			return mrb.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask].classID
		}
		if b := mrb.objs[id]; b != nil {
			return b.classID
		}
	}
	return 0
}

// classOfInline returns v's class for Fixnums and heap objects of this state,
// or nil for other immediates / foreign handles (caller falls back to ClassOf).
func (mrb *MrbState) classOfInline(v Value) *RClass {
	if v&1 != 0 {
		return mrb.integerClass
	}
	if v&3 == 2 {
		return mrb.floatClass
	}
	if v&7 == 0 && v != 0 && uint16(v>>52) == mrb.stateID {
		objs := mrb.objs
		id := uint32(v >> 8)
		var b *RBasic
		if id&objSlabIDBit != 0 {
			slot := id &^ objSlabIDBit
			b = &mrb.objSlabs[slot>>objSlabShift][slot&objSlabMask].RBasic
		} else if id&strSlabIDBit != 0 {
			slot := id &^ strSlabIDBit
			b = &mrb.strSlabs[slot>>strSlabShift][slot&strSlabMask].RBasic
		} else if id&arySlabIDBit != 0 {
			slot := id &^ arySlabIDBit
			b = &mrb.arySlabs[slot>>arySlabShift][slot&arySlabMask].RBasic
		} else if id&hashSlabIDBit != 0 {
			slot := id &^ hashSlabIDBit
			b = &mrb.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask].RBasic
		} else {
			b = objs[id]
		}
		if b != nil && b.classID != 0 {
			return (*RClass)(unsafe.Pointer(objs[b.classID]))
		}
	}
	return nil
}

// classOfFast is ClassOf with the common case, a Fixnum or an object of this
// state with a class, inline.
func (mrb *MrbState) classOfFast(v Value) *RClass {
	if c := mrb.classOfInline(v); c != nil {
		return c
	}
	return mrb.ClassOf(v)
}

func (mrb *MrbState) ClassOf(v Value) *RClass {
	if v&1 != 0 {
		return mrb.integerClass
	}
	if v&7 == 0 {
		if v == 0 {
			return mrb.nilClass
		}
		b := mrb.objBasic(v)
		if c := mrb.basicClass(b); c != nil {
			return c
		}
		if b.tt == MrbTTFloat {
			return mrb.floatClass
		}
		return mrb.objectClass
	}
	if v&3 == 2 {
		return mrb.floatClass
	}
	if v&0xff == symTag {
		return mrb.symbolClass
	}
	switch v {
	case falseValue:
		return mrb.falseClass
	case trueValue:
		return mrb.trueClass
	}
	return mrb.floatClass
}

// icHeapClass is ClassOf for a heap object of this state, small enough to
// inline into an inline-cache check (aot_call.go): the object table, as
// objBasic and basicClass read it; nil sends the caller to ClassOf.
func icHeapClass(mrb *MrbState, v Value) *RClass {
	if v&7 != 0 || v == 0 || uint16(v>>52) != mrb.stateID {
		return nil
	}
	objs := mrb.objs
	id := uint32(v >> 8)
	var b *RBasic
	if id&objSlabIDBit != 0 {
		slot := id &^ objSlabIDBit
		b = &mrb.objSlabs[slot>>objSlabShift][slot&objSlabMask].RBasic
	} else if id&strSlabIDBit != 0 {
		slot := id &^ strSlabIDBit
		b = &mrb.strSlabs[slot>>strSlabShift][slot&strSlabMask].RBasic
	} else if id&arySlabIDBit != 0 {
		slot := id &^ arySlabIDBit
		b = &mrb.arySlabs[slot>>arySlabShift][slot&arySlabMask].RBasic
	} else if id&hashSlabIDBit != 0 {
		slot := id &^ hashSlabIDBit
		b = &mrb.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask].RBasic
	} else {
		b = objs[id]
	}
	if b == nil || b.classID == 0 || int(b.classID) >= len(objs) {
		return nil
	}
	return (*RClass)(unsafe.Pointer(objs[b.classID]))
}

// ObjClass returns v's real class, skipping singleton and include classes
// (mrb_obj_class).
func (mrb *MrbState) ObjClass(v Value) *RClass {
	return realClass(mrb.ClassOf(v))
}

func realClass(c *RClass) *RClass {
	for c != nil && (c.tt == MrbTTSClass || c.tt == MrbTTIClass) {
		c = c.super
	}
	return c
}

// newClass makes an anonymous class (mrb_class_new).
func (mrb *MrbState) newClass(super *RClass) *RClass {
	c := mrb.allocClass(MrbTTClass, mrb.classClass, super)
	if super != nil {
		// make the singleton chain follow the superclass
		mrb.singletonClassOf(&c.RBasic)
	}
	return c
}

func (mrb *MrbState) newModule() *RClass {
	return mrb.allocClass(MrbTTModule, mrb.moduleClass, nil)
}

// DefineClass defines (or reopens) a top-level class (mrb_define_class).
func (mrb *MrbState) DefineClass(name string, super *RClass) *RClass {
	return mrb.DefineClassUnder(mrb.objectClass, name, super)
}

// DefineClassUnder defines (or reopens) outer::name.
func (mrb *MrbState) DefineClassUnder(outer *RClass, name string, super *RClass) *RClass {
	id := mrb.Intern(name)
	if v, ok := outer.iv.get(id); ok && v.Type() == MrbTTClass {
		return v.class()
	}
	if super == nil {
		super = mrb.objectClass
	}
	c := mrb.newClass(super)
	mrb.nameClass(c, outer, id)
	return c
}

// DefineModule defines (or reopens) a top-level module (mrb_define_module).
func (mrb *MrbState) DefineModule(name string) *RClass {
	return mrb.DefineModuleUnder(mrb.objectClass, name)
}

// DefineModuleUnder defines (or reopens) outer::name.
func (mrb *MrbState) DefineModuleUnder(outer *RClass, name string) *RClass {
	id := mrb.Intern(name)
	if v, ok := outer.iv.get(id); ok && v.Type() == MrbTTModule {
		return v.class()
	}
	m := mrb.newModule()
	mrb.nameClass(m, outer, id)
	return m
}

func (mrb *MrbState) nameClass(c *RClass, outer *RClass, id MrbSym) {
	if outer == nil || outer == mrb.objectClass {
		c.name = mrb.Name(id)
	} else {
		c.name = mrb.ClassName(outer) + "::" + mrb.Name(id)
	}
	mrb.ivSetBasic(&outer.RBasic, id, c.Value())
	mrb.noteConstLocation(outer, id)
	mrb.constAdded(outer, id)
}

// ClassName returns a class's path name ("" for an anonymous class).
func (mrb *MrbState) ClassName(c *RClass) string {
	if c == nil {
		return ""
	}
	if c.tt == MrbTTSClass {
		return "#<Class:" + mrb.inspectString(c.attached) + ">"
	}
	if c.tt == MrbTTIClass {
		return mrb.ClassName(c.Class())
	}
	if c.name == "" {
		kind := "Class"
		if c.tt == MrbTTModule {
			kind = "Module"
		}
		return "#<" + kind + ":0x" + hexPtr(unsafePointer(&c.RBasic)) + ">"
	}
	return c.name
}

// DefineMethodV defines a Go method (mrb_define_method).
func (mrb *MrbState) DefineMethodV(c *RClass, name string, f MrbFuncV, aspec MrbAspec) {
	mrb.DefineMethodRaw(c, mrb.Intern(name), Method{Func: f, Aspec: aspec})
}

// DefineMethod defines a Go method with oruby's MrbFuncT signature.
func (mrb *MrbState) DefineMethod(c *RClass, name string, f MrbFuncT, aspec MrbAspec) {
	mrb.DefineMethodV(c, name, adaptFuncT(f), aspec)
}

func adaptFuncT(f MrbFuncT) MrbFuncV {
	return func(mrb *MrbState, self Value) Value {
		r := f(mrb, self)
		if r == nil {
			return nilValue
		}
		return r.Value()
	}
}

// DefineClassMethodV defines a singleton method on a class.
func (mrb *MrbState) DefineClassMethodV(c *RClass, name string, f MrbFuncV, aspec MrbAspec) {
	mrb.DefineMethodV(mrb.singletonClassOf(&c.RBasic), name, f, aspec)
}

// DefineClassMethod defines a singleton method on a class with MrbFuncT.
func (mrb *MrbState) DefineClassMethod(c *RClass, name string, f MrbFuncT, aspec MrbAspec) {
	mrb.DefineClassMethodV(c, name, adaptFuncT(f), aspec)
}

// DefineSingletonMethod defines a singleton method on obj with MrbFuncT.
func (mrb *MrbState) DefineSingletonMethod(obj Value, name string, f MrbFuncT, aspec MrbAspec) {
	if sc, err := mrb.SingletonClass(obj); err == nil {
		mrb.DefineMethodV(sc, name, adaptFuncT(f), aspec)
	}
}

// DefineModuleFunctionV defines a private instance method and a singleton
// method (mrb_define_module_function).
func (mrb *MrbState) DefineModuleFunctionV(c *RClass, name string, f MrbFuncV, aspec MrbAspec) {
	mrb.DefineClassMethodV(c, name, f, aspec)
	mrb.DefineMethodRaw(c, mrb.Intern(name), Method{Func: f, Aspec: aspec, Vis: VisPrivate})
}

// DefineNotImplemented defines a module function (public singleton + private
// instance method) that raises NotImplementedError and makes respond_to? false,
// as MRI's rb_f_notimplement (e.g. fork on platforms without fork).
func (mrb *MrbState) DefineNotImplemented(c *RClass, name string) {
	id := mrb.Intern(name)
	fn := func(mrb *MrbState, _ Value) Value {
		return mrb.Raisef(mrb.notImpError, "%s() function is unimplemented on this machine", name)
	}
	mrb.DefineMethodRaw(mrb.singletonClassOf(&c.RBasic), id, Method{Func: fn, Aspec: ArgsAny(), special: methodNotImplement})
	mrb.DefineMethodRaw(c, id, Method{Func: fn, Aspec: ArgsAny(), Vis: VisPrivate, special: methodNotImplement})
}

// DefineModuleFunction defines a private instance method and a singleton
// method with MrbFuncT.
func (mrb *MrbState) DefineModuleFunction(c *RClass, name string, f MrbFuncT, aspec MrbAspec) {
	mrb.DefineModuleFunctionV(c, name, adaptFuncT(f), aspec)
}

// DefineModuleFunctionID defines a private instance method and a singleton
// method by symbol ID.
func (mrb *MrbState) DefineModuleFunctionID(c *RClass, id MrbSym, f MrbFuncT, aspec MrbAspec) {
	fv := adaptFuncT(f)
	mrb.DefineMethodRaw(mrb.singletonClassOf(&c.RBasic), id, Method{Func: fv, Aspec: aspec})
	mrb.DefineMethodRaw(c, id, Method{Func: fv, Aspec: aspec, Vis: VisPrivate})
}

func (c *RClass) DefineMethod(name string, f MrbFuncT, aspec MrbAspec) {
	c.mrb.DefineMethod(c, name, f, aspec)
}

func (c *RClass) DefineMethodV(name string, f MrbFuncV, aspec MrbAspec) {
	c.mrb.DefineMethodV(c, name, f, aspec)
}

func (c *RClass) DefineClassMethod(name string, f MrbFuncT, aspec MrbAspec) {
	c.mrb.DefineClassMethod(c, name, f, aspec)
}

func (c *RClass) DefineClassMethodV(name string, f MrbFuncV, aspec MrbAspec) {
	c.mrb.DefineClassMethodV(c, name, f, aspec)
}

func (c *RClass) UndefMethod(name string) {
	c.mrb.UndefMethod(c, c.mrb.Intern(name))
}

func (c *RClass) DefineModuleFunction(name string, f MrbFuncT, aspec MrbAspec) {
	c.mrb.DefineModuleFunction(c, name, f, aspec)
}

func (c *RClass) DefineConst(name string, v Value) {
	c.mrb.ConstSet(c, c.mrb.Intern(name), v)
}

func (c *RClass) Const(name string, v any) {
	c.mrb.ConstSet(c, c.mrb.Intern(name), c.mrb.Value(v))
}

func (c *RClass) ConstGet(name string) Value {
	if c == nil {
		return nilValue
	}
	v := c.mrb.constGetOpt(c, c.mrb.Intern(name))
	if v.IsUndef() {
		return nilValue
	}
	return v
}

func (c *RClass) Raise(msg string) Value {
	return c.mrb.Raise(c, msg)
}

func (c *RClass) Raisef(format string, args ...any) Value {
	return c.mrb.Raisef(c, format, args...)
}

func (c *RClass) RegisterGoClass(_ any) {}
func (c *RClass) AttachType(v any) {
	if c == nil || v == nil || c.mrb == nil {
		return
	}
	c.instTT = MrbTTCData
	if c.mrb.classmap == nil {
		c.mrb.classmap = make(map[reflect.Type]*RClass)
	}
	t := reflect.TypeOf(v)
	if t.Kind() == reflect.Func && t.NumOut() > 0 {
		t = t.Out(0)
	}
	c.mrb.classmap[t] = c
	if t.Kind() == reflect.Ptr {
		c.mrb.classmap[t.Elem()] = c
	}
	c.mrb.pinNursery(c.val)
}
func (c *RClass) SetAsGoClass(v any)  { c.AttachType(v) }
func (c *RClass) Include(mod *RClass) { c.mrb.IncludeModule(c, mod) }
func (c *RClass) DefineClassUnder(name string, super *RClass) *RClass {
	return c.mrb.DefineClassUnder(c, name, super)
}

func (mrb *MrbState) ObjIsKindOf(v Value, c *RClass) bool {
	if c == nil {
		return false
	}
	for x := mrb.ClassOf(v); x != nil; x = x.super {
		if x == c {
			return true
		}
		if x.tt == MrbTTIClass && x.classID == classIDOf(c) {
			return true
		}
	}
	return false
}

func (mrb *MrbState) DefineGoClass(name string, _ ...any) *RClass {
	c := mrb.DefineClass(name, mrb.objectClass)
	MrbSetInstanceTT(c, MrbTTCData)
	return c
}

func (c *RClass) New(args ...Value) (Value, error) {
	return c.mrb.Funcall(c.Value(), "new", args...)
}

func (c *RClass) ConstDefinedAt(name string) bool {
	if c == nil {
		return false
	}
	_, ok := c.iv.get(c.mrb.Intern(name))
	return ok
}

func (mrb *MrbState) ClassPtr(v Value) *RClass {
	return v.Class()
}

func (mrb *MrbState) ClassReal(c *RClass) *RClass {
	return realClassOrSelf(c)
}

func (mrb *MrbState) ObjNew(c *RClass, args ...Value) (Value, error) {
	return mrb.Funcall(c.Value(), "new", args...)
}

func (mrb *MrbState) ClassGetUnder(outer *RClass, name string) *RClass {
	if outer == nil {
		return nil
	}
	return mrb.constGetOpt(outer, mrb.Intern(name)).Class()
}

func (mrb *MrbState) ModuleGetUnder(outer *RClass, name string) *RClass {
	return mrb.ClassGetUnder(outer, name)
}

func (mrb *MrbState) ClassGetID(id MrbSym) *RClass {
	return mrb.constGetOpt(mrb.objectClass, id).Class()
}

func (mrb *MrbState) ClassGet(name string) *RClass {
	return mrb.ClassGetID(mrb.Intern(name))
}

func (mrb *MrbState) ClassDefined(name string) bool {
	return !mrb.constGetOpt(mrb.objectClass, mrb.Intern(name)).IsUndef()
}

func (mrb *MrbState) ModuleGet(name string) *RClass {
	return mrb.ClassGet(name)
}

func (mrb *MrbState) EncodingClass() *RClass {
	return mrb.ClassGet("Encoding")
}

func (c *RClass) DefineAlias(newName, oldName string) {
	_ = c.mrb.AliasMethod(c, c.mrb.Intern(newName), c.mrb.Intern(oldName))
}

const (
	classIsOrigin    uint32 = 1 << 0
	classIsPrepended uint32 = 1 << 1
)

func originClass(c *RClass) *RClass {
	if c.flags&classIsPrepended != 0 {
		for k := c.super; k != nil; k = k.super {
			if k.flags&classIsOrigin != 0 {
				return k
			}
		}
	}
	return c
}

// methodAdded runs the method_added hook after mid is defined on c, or
// singleton_method_added on the object of a singleton class
// (mrb_method_added). Only a hook written in Ruby runs: the default ones do
// nothing, and until a program defines one (methodAddedHooks) a definition
// does not look for it.
func (mrb *MrbState) methodAdded(c *RClass, mid MrbSym) error {
	if !mrb.methodAddedHooks {
		return nil
	}
	recv, hook := c.Value(), mrb.sym.methodAdded
	if c.tt == MrbTTSClass {
		recv, hook = c.attached, mrb.sym.singletonMethodAdded
	}
	if m, _ := mrb.FindMethod(mrb.ClassOf(recv), hook); !m.Defined() || !m.rubyCode() {
		return nil
	}
	_, err := mrb.FuncallArgv(recv, hook, []Value{SymbolValue(mid)}, nil)
	return err
}

// DefineMethodRaw adds m to c's method table (mrb_define_method_raw).
func (mrb *MrbState) DefineMethodRaw(c *RClass, mid MrbSym, m Method) {
	orig := originClass(c)
	if orig.mt == nil {
		orig.mt = newMethodTable()
	}
	if m.name == 0 {
		m.name = mid
	}
	if mrb.initializingCore && m.Func != nil {
		m.flags |= methodFlagNoPanic
	}
	// always private, as MRI's rb_method_entry_make makes them
	if m.Vis == VisPublic && (mid == mrb.sym.initialize || mid == mrb.sym.initializeCopy || mid == mrb.sym.respondToMissing) {
		m.Vis = VisPrivate
	}
	if old, ok := orig.mt.get(mid); ok && methodIdentity(old) != methodIdentity(m) {
		delete(orig.mt.aliased, mid)
		if !old.isUndef() {
			c.noteReplaced(mid)
		}
	}
	orig.mt.set(mid, m)
	if (mid == mrb.sym.methodAdded || mid == mrb.sym.singletonMethodAdded) && m.rubyCode() {
		mrb.methodAddedHooks = true
	}
	if m.Proc != nil {
		mrb.wbBasic(&orig.RBasic, &m.Proc.RBasic)
		mrb.pinNursery(m.Proc.val)
	}
	mrb.methodsChanged(c)
}

// noteReplaced records that c's own method mid was defined again or removed.
func (c *RClass) noteReplaced(mid MrbSym) {
	c.methodReplaced = true
	if c.replacedMethods == nil {
		c.replacedMethods = map[MrbSym]struct{}{}
	}
	c.replacedMethods[mid] = struct{}{}
}

// methodOverridden reports whether the method cls answers mid with is not
// the first its owner had, or comes from a module prepended to a class (by).
func methodOverridden(cls *RClass, mid MrbSym) (by *RClass, over bool) {
	var origin *RClass // of the prepended class being walked, until reached
	for k := cls; k != nil; k = k.super {
		if k == origin {
			origin = nil
		} else if k.tt != MrbTTIClass && k.flags&classIsPrepended != 0 {
			origin = originClass(k)
		}
		if _, ok := realOwner(k).replacedMethods[mid]; ok {
			return nil, true
		}
		if m, ok := k.mt.get(mid); ok && m.flags&methodFlagZsuper == 0 {
			if origin != nil {
				return realOwner(k), true
			}
			return nil, false
		}
	}
	return nil, false
}

// RemoveMethod deletes mid from c's own table, so the lookup goes on to the
// ancestors (mrb_remove_method).
func (mrb *MrbState) RemoveMethod(c *RClass, mid MrbSym) error {
	if err := mrb.CheckFrozen(c.Value()); err != nil {
		return err
	}
	orig := originClass(c)
	if orig.mt == nil {
		return mrb.errorf(mrb.nameError, "method '%s' not defined in %s", mrb.Name(mid), mrb.ClassName(c))
	}
	if m, ok := orig.mt.get(mid); !ok || m.isUndef() {
		return mrb.errorf(mrb.nameError, "method '%s' not defined in %s", mrb.Name(mid), mrb.ClassName(c))
	}
	orig.mt.del(mid)
	c.noteReplaced(mid)
	mrb.methodsChanged(c)
	return nil
}

// UndefMethod makes mid undefined in c (mrb_undef_method_id).
func (mrb *MrbState) UndefMethod(c *RClass, mid MrbSym) {
	orig := originClass(c)
	if orig.mt == nil {
		orig.mt = newMethodTable()
	}
	orig.mt.set(mid, Method{flags: methodFlagUndef})
	mrb.methodsChanged(c)
}

// usesSym reports whether the code or a block in it names sym.
func (ir *Irep) usesSym(sym MrbSym) bool {
	return slices.Contains(ir.Syms, sym) || slices.ContainsFunc(ir.Reps, func(r *Irep) bool { return r.usesSym(sym) })
}

// undefinedMethodErr is the NameError of naming a method mid that c lacks.
func (mrb *MrbState) undefinedMethodErr(c *RClass, mid MrbSym) error {
	return mrb.methodNameErr(c, mid, "undefined method '"+mrb.Name(mid)+"' for ")
}

// inaccessibleMethodErr is the NameError of asking for c's method mid, which
// is private or protected, where only a public one is given.
func (mrb *MrbState) inaccessibleMethodErr(c *RClass, mid MrbSym, vis uint8) error {
	what := "private"
	if vis == VisProtected {
		what = "protected"
	}
	err := mrb.methodNameErr(c, mid, "method '"+mrb.Name(mid)+"' for ")
	e := mrb.errExc(err)
	(*RException)(unsafe.Pointer(e)).mesg = mrb.StrNew(mrb.excMessage(objValue(e)) + " is " + what)
	return err
}

func (mrb *MrbState) methodNameErr(c *RClass, mid MrbSym, what string) error {
	kind := "class"
	if c.tt == MrbTTModule {
		kind = "module"
	}
	exc := mrb.newExc(mrb.nameError, what+kind+" '"+mrb.ClassName(c)+"'")
	_ = mrb.IVSet(exc, mrb.Intern("@name"), SymbolValue(mid))
	_ = mrb.IVSet(exc, mrb.Intern("@receiver"), c.Value())
	return mrb.rubyError(exc.basic())
}

// AliasMethod copies old as name in c (mrb_alias_method).
func (mrb *MrbState) AliasMethod(c *RClass, name, old MrbSym) error {
	if err := mrb.CheckFrozen(c.Value()); err != nil {
		return err
	}
	m, owner := mrb.FindMethod(c, old)
	if !m.Defined() && c.tt == MrbTTModule {
		m, owner = mrb.FindMethod(mrb.objectClass, old) // as rb_alias
	}
	if !m.Defined() {
		return mrb.undefinedMethodErr(c, old)
	}
	if m.Proc != nil && m.Proc.irep != nil && m.Proc.irep.usesSym(mrb.Intern("__callee__")) {
		// a frame has the original's name: the alias gets a proc of its own
		// to find this one by
		p := *m.Proc
		m.Proc = &p
		if mrb.calleeNames == nil {
			mrb.calleeNames = map[*RProc]MrbSym{}
		}
		mrb.calleeNames[&p] = name
	}
	mrb.DefineMethodRaw(c, name, m)
	mt := originClass(c).mt
	delete(mt.aliased, name)
	if from := realOwner(owner); from != c && m.rubyCode() {
		if mt.aliased == nil {
			mt.aliased = map[MrbSym]*RClass{}
		}
		mt.aliased[name] = from
	}
	return nil
}

// aliasOwner is where, above class k, the method is from that k has as an
// alias mid, or k.
func aliasOwner(k *RClass, mid MrbSym) *RClass {
	from := k.mt.aliased[mid]
	if from == nil {
		return k
	}
	for c := k.super; c != nil; c = c.super {
		if realOwner(c) == from {
			return originClass(c)
		}
	}
	return k
}

// methodClass is the class or module of c's ancestors that has method mid in
// its own table: Method#owner. FindMethod's owner differs for an alias.
func methodClass(c *RClass, mid MrbSym) *RClass {
	for k := c; k != nil; k = k.super {
		if m, ok := k.mt.get(mid); ok && m.flags&methodFlagZsuper == 0 {
			return realOwner(k)
		}
	}
	return nil
}

// methodIn is FindMethod with methodClass: whose method it is for a caller,
// where FindMethod answers what its body belongs to.
func (mrb *MrbState) methodIn(c *RClass, mid MrbSym) (Method, *RClass) {
	m, _ := mrb.FindMethod(c, mid)
	return m, methodClass(c, mid)
}

const findCacheSize = 2048

// findCacheEntry is one remembered answer of FindMethod.
type findCacheEntry struct {
	cls    *RClass
	serial uint32
	mid    MrbSym
	r      resolvedMethod
}

// FindMethod looks mid up from c along the superclass chain
// (mrb_vm_find_method). It returns the method and the class (or ICLASS)
// whose table holds it; for an alias of an inherited method, the one the
// method is from, after which `super` in it goes on.
//
// The answer is cached in c (RClass.resolved) until a change in c or an
// ancestor; call sites add their own cache in front (callCache).
func (mrb *MrbState) FindMethod(c *RClass, mid MrbSym) (Method, *RClass) {
	if c.tt == MrbTTSClass && c.mt == nil && c.super != nil && c.super.tt != MrbTTIClass {
		return mrb.FindMethod(c.super, mid)
	}
	if c.resolved != nil {
		// The state's cache in front of the map. An entry with c's present
		// serial is one c.resolved had, which keeps its method alive.
		h := uint32(uintptr(unsafe.Pointer(c))>>4) ^ uint32(mid)*0x9e3779b1
		e := &mrb.findCache[(h^h>>16)&(findCacheSize-1)]
		if e.cls == c && e.serial == c.serial && e.mid == mid {
			return e.r.m, e.r.owner
		}
		if r, ok := c.resolved[mid]; ok {
			*e = findCacheEntry{cls: c, serial: c.serial, mid: mid, r: r}
			return r.m, r.owner
		}
		r := lookupMethod(c, mid)
		c.resolved[mid] = r
		if r.m.Proc != nil {
			mrb.wbBasic(&c.RBasic, &r.m.Proc.RBasic)
		}
		if r.owner != nil {
			mrb.wbBasic(&c.RBasic, &r.owner.RBasic)
		}
		return r.m, r.owner
	}
	n := int(c.resolvedInlineLen)
	for i := 0; i < n; i++ {
		if c.resolvedInline[i].mid == mid {
			r := c.resolvedInline[i].r
			return r.m, r.owner
		}
	}
	r := lookupMethod(c, mid)
	if n < resolvedInlineCap {
		c.resolvedInline[n] = resolvedEntry{mid: mid, r: r}
		c.resolvedInlineLen = uint8(n + 1)
	} else {
		m := make(map[MrbSym]resolvedMethod, resolvedInlineCap*2)
		for i := 0; i < resolvedInlineCap; i++ {
			e := c.resolvedInline[i]
			m[e.mid] = e.r
		}
		clear(c.resolvedInline[:])
		c.resolvedInlineLen = 0
		m[mid] = r
		c.resolved = m
	}
	if r.m.Proc != nil {
		mrb.wbBasic(&c.RBasic, &r.m.Proc.RBasic)
	}
	if r.owner != nil {
		mrb.wbBasic(&c.RBasic, &r.owner.RBasic)
	}
	return r.m, r.owner
}

// lookupMethod walks the ancestry (mrb_vm_find_method without caches).
func lookupMethod(c *RClass, mid MrbSym) resolvedMethod {
	for k := c; k != nil; k = k.super {
		if k.mt == nil {
			continue
		}
		if m, ok := k.mt.get(mid); ok {
			if m.isUndef() {
				break
			}
			if m.flags&methodFlagZsuper != 0 {
				if r := lookupMethod(k.super, mid); r.owner != nil {
					r.m.Vis = m.Vis
					return r
				}
				m.flags &^= methodFlagZsuper // nothing above: the copy itself
			}
			if k.mt.aliased != nil {
				return resolvedMethod{m, aliasOwner(k, mid)}
			}
			return resolvedMethod{m, k}
		}
	}
	return resolvedMethod{}
}

// RespondTo reports whether v has a method mid (mrb_respond_to).
func (mrb *MrbState) RespondTo(v Value, mid MrbSym) bool {
	m, _ := mrb.FindMethod(mrb.ClassOf(v), mid)
	return (m.Defined() && m.special != methodNotImplement) || mrb.respondToMissing(v, mid)
}

// IncludeModule inserts m (and the modules it includes) above c
// (mrb_include_module).
func (mrb *MrbState) IncludeModule(c, m *RClass) {
	mrb.includeModuleAt(c, originClass(c), m)
	if c.tt == MrbTTModule {
		mrb.propagateInclude(c, m, false)
	}
}

// propagateInclude gives the classes and modules that already include
// module c the module m that c just included (after c) or prepended
// (before c), as MRI 3's and mruby's fix_include_module/fix_prepend_module:
// lexxy prepends to ActionText::TagHelper once the view classes include it.
func (mrb *MrbState) propagateInclude(c, m *RClass, prepend bool) {
	for _, w := range slices.Clone(c.dependents) {
		d := w.Value()
		if d == nil || d == c || d.tt == MrbTTIClass {
			continue
		}
		// c's prepended modules, already given to d, sit right before c's
		// entry in d's chain; one prepended now goes before them all
		prepended := map[*RClass]bool{}
		for j := c.super; prepend && j != nil && j.flags&classIsOrigin == 0; j = j.super {
			if j.tt == MrbTTIClass && j.classID != classIDOf(m) {
				prepended[j.Class()] = true
			}
		}
		var prev, runPrev *RClass
		for k := d; k != nil; prev, k = k, k.super {
			if k.tt != MrbTTIClass || k.classID != classIDOf(c) || k.flags&classIsOrigin != 0 {
				if k.tt == MrbTTIClass && prepended[k.Class()] {
					if runPrev == nil {
						runPrev = prev
					}
				} else {
					runPrev = nil
				}
				continue
			}
			if !prepend {
				mrb.includeModuleAt(k, k, m)
			} else if at := cmp.Or(runPrev, prev); at != nil && !mrb.includes(at, m) {
				mrb.includeModuleAt(at, at, m)
			}
			// m's later methods change d's lookups
			for j := m; j != nil; j = j.super {
				if j.tt == MrbTTModule {
					j.addDependent(d)
				} else if j.tt == MrbTTIClass {
					mrb.basicClass(&j.RBasic).addDependent(d)
				}
			}
			mrb.methodsChanged(d)
			break
		}
	}
}

// PrependModule inserts m (and the modules it includes/prepends) before c
// (mrb_prepend_module).
func (mrb *MrbState) PrependModule(c, m *RClass) {
	if c.flags&classIsPrepended == 0 {
		if c.mt == nil {
			c.mt = newMethodTable()
		}
		orig := mrb.allocClass(MrbTTIClass, c, c.super)
		orig.mt = c.mt
		orig.iv = c.iv
		orig.flags |= classIsOrigin
		c.mt = newMethodTable()
		c.flags |= classIsPrepended
		c.super = orig
		mrb.wbBasic(&c.RBasic, &orig.RBasic)
	}
	mrb.insertModules(c, c, m, true)
	if c.tt == MrbTTModule {
		mrb.propagateInclude(c, m, true)
	}
}

func (mrb *MrbState) includeModuleAt(c, ins, m *RClass) {
	mrb.insertModules(c, ins, m, false)
}

// insertModules puts m and the modules m includes into c's chain after
// ins, skipping each one c already has. Include looks through c's whole
// chain (superclasses too); prepend only through c's own prepended
// modules, down to its origin (MRI's search_super): a module a superclass
// prepends is prepended to a subclass again.
func (mrb *MrbState) insertModules(c, ins, m *RClass, prepend bool) {
	var mods []*RClass
	for k := m; k != nil; k = k.super {
		if k.flags&classIsPrepended != 0 {
			continue
		}
		if k.tt == MrbTTIClass {
			mods = append(mods, k.Class())
		} else if k.tt == MrbTTModule {
			mods = append(mods, k)
		}
	}
	for _, mod := range mods {
		if prepend && mrb.prependedTo(c, mod) || !prepend && mrb.includes(c, mod) {
			continue
		}
		orig := originClass(mod)
		if orig.mt == nil {
			orig.mt = newMethodTable()
		}
		if orig.iv == nil { // shared, so that a constant set later is seen
			orig.iv = &ivTable{}
		}
		ic := mrb.allocClass(MrbTTIClass, mod, ins.super)
		ic.mt = orig.mt
		ic.iv = orig.iv
		ins.super = ic
		mrb.wbBasic(&ins.RBasic, &ic.RBasic)
		ins = ic
		// a method later defined in mod changes c's lookups
		mod.addDependent(c)
	}
	mrb.methodsChanged(c)
	// c's constants now include mod's; an object extended (Kaminari's
	// relation.extend, per query) changes no cached lookup unless one
	// started from its singleton class
	if c.tt != MrbTTSClass || c.constScope || c.attached.Type() == MrbTTClass || c.attached.Type() == MrbTTModule || c.attached.Type() == MrbTTSClass {
		mrb.constSerial++
	}
}

// prependedTo reports whether mod is among c's prepended modules (between
// c and its origin).
func (mrb *MrbState) prependedTo(c, mod *RClass) bool {
	for k := c.super; k != nil && k.flags&classIsOrigin == 0; k = k.super {
		if k.tt == MrbTTIClass && k.classID == classIDOf(mod) {
			return true
		}
	}
	return false
}

func (mrb *MrbState) includes(c, mod *RClass) bool {
	id := classIDOf(mod)
	for k := c; k != nil; k = k.super {
		if k == mod || (k.tt == MrbTTIClass && k.classID == id) {
			return true
		}
	}
	return false
}

// IsKindOf reports whether v is an instance of c or of a subclass, or
// includes module c (mrb_obj_is_kind_of).
func (mrb *MrbState) IsKindOf(v Value, c *RClass) bool {
	return mrb.kindOf(mrb.ClassOf(v), c)
}

// kindOf is includes behind k's kindOf cache. Short chains are walked:
// a hit in the first few ancestors costs less than the cache.
func (mrb *MrbState) kindOf(k, mod *RClass) bool {
	id := classIDOf(mod)
	n := k
	for i := 0; i < 4; i++ {
		if n == nil {
			return false
		}
		if n == mod || (n.tt == MrbTTIClass && n.classID == id) {
			return true
		}
		n = n.super
	}
	for i := range k.kindOf {
		if e := &k.kindOf[i]; e.mod == mod && e.serial == k.serial {
			return e.is
		}
	}
	is := false
	for ; n != nil; n = n.super {
		if n == mod || (n.tt == MrbTTIClass && n.classID == id) {
			is = true
			break
		}
	}
	k.kindOf[k.kindOfNext&3] = kindOfEntry{mod: mod, serial: k.serial, is: is}
	k.kindOfNext++
	return is
}

// Ancestors lists c's ancestry (Module#ancestors).
func (mrb *MrbState) Ancestors(c *RClass) []*RClass {
	var r []*RClass
	for k := c; k != nil; k = k.super {
		if k.flags&classIsPrepended != 0 {
			continue
		}
		switch k.tt {
		case MrbTTIClass:
			r = append(r, k.Class())
		case MrbTTSClass:
		default:
			r = append(r, k)
		}
	}
	return r
}

// defineClassVM implements OP_CLASS (mrb_vm_define_class).
func (mrb *MrbState) defineClassVM(outer Value, super Value, id MrbSym) (*RClass, error) {
	oc := outer.Class()
	if oc == nil {
		return nil, mrb.errorf(mrb.typeError, "%s is not a class/module", mrb.inspectString(outer))
	}
	var sc *RClass
	if !super.IsNil() {
		if super.Type() != MrbTTClass {
			return nil, mrb.errorf(mrb.typeError, "superclass must be a Class (%s given)", mrb.inspectString(super))
		}
		sc = super.class()
	}
	if _, ok := oc.iv.get(id); !ok {
		if err := mrb.triggerAutoload(oc, id); err != nil {
			return nil, err
		}
	}
	if v, ok := oc.iv.get(id); ok {
		if v.Type() != MrbTTClass {
			return nil, mrb.errorf(mrb.typeError, "%s is not a class", mrb.Name(id))
		}
		c := v.class()
		if sc != nil && realClass(c.super) != sc {
			return nil, mrb.errorf(mrb.typeError, "superclass mismatch for class %s", mrb.Name(id))
		}
		return c, nil
	}
	if sc == nil {
		sc = mrb.objectClass
	}
	c := mrb.newClass(sc)
	mrb.nameClass(c, oc, id)
	if m, _ := mrb.FindMethod(mrb.ClassOf(sc.Value()), mrb.sym.inherited); m.Defined() && m.rubyCode() {
		if _, err := mrb.Funcall(sc.Value(), "inherited", c.Value()); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// defineModuleVM implements OP_MODULE (mrb_vm_define_module).
func (mrb *MrbState) defineModuleVM(outer Value, id MrbSym) (*RClass, error) {
	oc := outer.Class()
	if oc == nil {
		return nil, mrb.errorf(mrb.typeError, "%s is not a class/module", mrb.inspectString(outer))
	}
	if _, ok := oc.iv.get(id); !ok {
		if err := mrb.triggerAutoload(oc, id); err != nil {
			return nil, err
		}
	}
	if v, ok := oc.iv.get(id); ok {
		if v.Type() != MrbTTModule {
			return nil, mrb.errorf(mrb.typeError, "%s is not a module", mrb.Name(id))
		}
		return v.class(), nil
	}
	m := mrb.newModule()
	mrb.nameClass(m, oc, id)
	return m, nil
}

func realOwner(c *RClass) *RClass {
	if c != nil && c.tt == MrbTTIClass {
		return c.Class()
	}
	return c
}

func (mrb *MrbState) ObjSetClass(v Value, c *RClass) {
	if b := v.basic(); b != nil && c != nil {
		b.setClass(c)
		mrb.wbBasic(b, &c.RBasic)
	}
}

func (mrb *MrbState) ClassPath(c *RClass) Value {
	if c == nil {
		return nilValue
	}
	name := mrb.ClassName(c)
	if name == "" || name[0] == '#' {
		return nilValue
	}
	return mrb.StrNew(name)
}

func (mrb *MrbState) Class(v Value) *RClass { return v.Class() }

func (mrb *MrbState) DefineAlias(c *RClass, newName, oldName string) {
	if c == nil {
		return
	}
	mrb.AliasMethod(c, mrb.Intern(newName), mrb.Intern(oldName))
}
