package pure

// SnapshotSpecFunc runs a type-specialized frameless Go body for a Ruby method.
// Returning (_, false) side-exits cleanly to invokeIrep with zero side effects.
type SnapshotSpecFunc func(mrb *MrbState, proc *RProc, self Value, args []Value, kw Value, blk *RProc) (Value, bool)

// SpecGetIV reads an instance variable using a per-site ivCache.
func SpecGetIV(mrb *MrbState, self Value, sym MrbSym, ic *IVCache) Value {
	return mrb.getIV(&ic.c, self, sym)
}

// IVCache exports ivCache for generated specialized snapshot code.
type IVCache struct {
	c ivCache
}

// SpecHashGet performs a guarded Hash#[] lookup for primitive keys.
func SpecHashGet(mrb *MrbState, recv, key Value) (Value, bool) {
	if recv.Type() != MrbTTHash {
		return 0, false
	}
	h := recv.hash()
	if h.classID != classIDOf(mrb.hashClass) || h.kind == hashMixed || h.defProc != nil {
		return 0, false
	}
	if !isPrimitiveMapKey(key, mrb.stringClass) {
		return 0, false
	}
	if v, ok := h.get(mrb, key); ok {
		return v, true
	}
	return h.ifnone, true
}

// SpecAryGet performs a guarded Array#[] lookup for Fixnum indices.
func SpecAryGet(mrb *MrbState, recv, idx Value) (Value, bool) {
	if recv.Type() != MrbTTArray || recv.basic().classID != classIDOf(mrb.arrayClass) || idx.Type() != MrbTTInteger || idx&1 == 0 {
		return 0, false
	}
	a := recv.ary().a
	i := int(idx.Int())
	if i < 0 {
		i += len(a)
	}
	if i < 0 || i >= len(a) {
		return nilValue, true
	}
	return a[i], true
}

// SpecStrEmpty checks String#empty? when builtin.
func SpecStrEmpty(mrb *MrbState, recv Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.checkString(mrb)
	if recv.Type() != MrbTTString || recv.basic().classID != classIDOf(mrb.stringClass) || !ef.strEmptyOK {
		return 0, false
	}
	return BoolValue(len(recv.str().b) == 0), true
}

// SpecStrBytesize checks String#bytesize when builtin.
func SpecStrBytesize(mrb *MrbState, recv Value) (Value, bool) {
	if recv.Type() != MrbTTString || recv.basic().classID != classIDOf(mrb.stringClass) {
		return 0, false
	}
	m, _ := mrb.FindMethod(mrb.stringClass, mrb.Intern("bytesize"))
	if m.special != methodStrBytesize {
		return 0, false
	}
	return IntValue(int64(len(recv.str().b))), true
}

// SpecStrBlank checks ActiveSupport String#blank? when guarded.
func SpecStrBlank(mrb *MrbState, recv Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.Type() != MrbTTString || recv.basic().classID != classIDOf(mrb.stringClass) || StrBinary(recv) || !ef.strEmptyOK {
		return 0, false
	}
	if _, ok := mrb.stringClass.iv.get(ef.symBlankRe); !ok {
		return 0, false
	}
	blank, ok := isBlankBytesCheck(recv.str().b)
	if !ok {
		return 0, false
	}
	return BoolValue(blank), true
}

// SpecStrToS checks String#to_s when builtin.
func SpecStrToS(mrb *MrbState, recv Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.checkString(mrb)
	if recv.Type() != MrbTTString || recv.basic().classID != classIDOf(mrb.stringClass) || !ef.strToSOK {
		return 0, false
	}
	return recv, true
}

// SpecStrEq checks String#== when builtin.
func SpecStrEq(mrb *MrbState, recv, other Value) (Value, bool) {
	// a non-String other may answer through to_str (strEqOther)
	if recv.Type() != MrbTTString || recv.basic().classID != classIDOf(mrb.stringClass) || other.Type() != MrbTTString {
		return 0, false
	}
	m, _ := mrb.FindMethod(mrb.stringClass, mrb.sym.eq)
	if m.special != methodStrEq {
		return 0, false
	}
	return BoolValue(strEqual(recv.str(), other.str())), true
}

// SpecIntArith performs Fixnum +, -, * when integer operators are not redefined.
func SpecIntArith(mrb *MrbState, op Opcode, x, y Value) (Value, bool) {
	if !x.IsInt() || !y.IsInt() || mrb.bopRedefined {
		return 0, false
	}
	z, ok := intAddSub(op, x.Int(), y.Int())
	if !ok {
		return 0, false
	}
	return IntValue(z), true
}

// SpecIntCmp performs Fixnum ==, <, <=, >, >= when integer operators are not redefined.
func SpecIntCmp(mrb *MrbState, op Opcode, x, y Value) (Value, bool) {
	if !x.IsInt() || !y.IsInt() || mrb.bopRedefined {
		return 0, false
	}
	return BoolValue(intCompare(op, x.Int(), y.Int())), true
}

// SpecSetIV writes an instance variable using a per-site ivCache, returning false if frozen/immediate.
func SpecSetIV(mrb *MrbState, self Value, sym MrbSym, val Value, ic *IVCache) bool {
	return mrb.setIV(&ic.c, self, sym, val) == nil
}

// SpecCallCache exports callCache for generated specialized snapshot code.
type SpecCallCache struct {
	c callCache
}

func specInvokeCached(mrb *MrbState, recv Value, mid MrbSym, m Method, owner *RClass, args []Value, kw Value, blk *RProc, cc *SpecCallCache) (Value, bool) {
	if m.attr != 0 && kw.IsNil() && blk == nil {
		if len(args) == 0 {
			if cc.c.ext == nil {
				cc.c.ext = &siteExt{}
			}
			return mrb.getIV(&cc.c.ext.ivc, recv, m.attr), true
		}
		if len(args) == 1 {
			if cc.c.ext == nil {
				cc.c.ext = &siteExt{}
			}
			if err := mrb.setIV(&cc.c.ext.ivc, recv, m.attr, args[0]); err != nil {
				mrb.exc = mrb.errExc(err)
				return 0, true
			}
			return args[0], true
		}
	}
	if m.Proc != nil && m.Proc.snapshot != nil && m.Proc.snapshot.spec != nil &&
		(kw.IsNil() || m.Proc.snapshot.acceptsKw) &&
		(blk == nil || m.Proc.snapshot.acceptsBlock) &&
		len(args) >= m.Proc.snapshot.minArity && len(args) <= m.Proc.snapshot.maxArity {
		if val, ok := m.Proc.snapshot.spec(mrb, m.Proc, recv, args, kw, blk); ok {
			return val, true
		}
	}
	if m.Func != nil && !m.isNeedsFrame() && kw.IsNil() && blk == nil && aspecFits(m.Aspec, len(args)) {
		c := mrb.c
		saved := mrb.fl
		mrb.fl = framelessCall{c: c, ci: c.ci, args: args, mid: mid, active: true}
		res := mrb.callGo(m.Func, recv)
		mrb.fl = saved
		return res, true
	}
	val, err := mrb.callFoundMethodKw(recv, mid, m, owner, args, kw, blk)
	if err != nil {
		mrb.exc = mrb.errExc(err)
		return 0, true
	}
	return val, true
}

// SpecSend invokes a method on recv using an inline callCache.
// If the target is an attr_reader/writer, frameless Go method, or SnapshotSpec,
// it inlines directly in Go without pushing a Ruby frame.
func SpecSend(mrb *MrbState, recv Value, mid MrbSym, args []Value, allowPrivate bool, cc *SpecCallCache) (Value, bool) {
	if rbProfEnabled {
		rbProfPoll(mrb)
	}
	if recv.Type() == MrbTTProc && mid == mrb.Intern("call") {
		return SpecYield(mrb, recv.proc(), args)
	}
	cls := mrb.ClassOf(recv)
	if cc.c.cls != cls || cc.c.serial != cls.serial || !cc.c.m.Defined() {
		m, owner := mrb.FindMethod(cls, mid)
		if !m.Defined() {
			val, err := mrb.FuncallArgvKw(recv, mid, args, nilValue, nil)
			if err != nil {
				mrb.exc = mrb.errExc(err)
				return 0, true
			}
			return val, true
		}
		cc.c.cls = cls
		cc.c.serial = cls.serial
		cc.c.m = m
		cc.c.owner = owner
		cc.c.mid = mid
	}
	m := cc.c.m
	if !allowPrivate && m.Vis == VisPrivate {
		val, err := mrb.FuncallArgvKw(recv, mid, args, nilValue, nil)
		if err != nil {
			mrb.exc = mrb.errExc(err)
			return 0, true
		}
		return val, true
	}
	return specInvokeCached(mrb, recv, mid, m, cc.c.owner, args, nilValue, nil, cc)
}

// SpecString allocates a fresh mutable Ruby String from a Go string literal.
func SpecString(mrb *MrbState, s string) Value {
	return mrb.StrNew(s)
}

// SpecArray allocates a Ruby Array from the given elements.
func SpecArray(mrb *MrbState, elems ...Value) Value {
	return mrb.AryNewFromValues(elems...)
}

// SpecHash allocates a Ruby Hash from alternating key, value arguments.
func SpecHash(mrb *MrbState, kv ...Value) Value {
	h := newHashCap(mrb, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		h.set(mrb, kv[i], kv[i+1])
	}
	return h.Value()
}

// SpecHashSet performs a guarded Hash#[]= write for primitive keys.
func SpecHashSet(mrb *MrbState, recv, key, val Value) (Value, bool) {
	if recv.Type() != MrbTTHash {
		return 0, false
	}
	h := recv.hash()
	if h.classID != classIDOf(mrb.hashClass) || h.kind == hashMixed || h.frozen {
		return 0, false
	}
	if !isPrimitiveMapKey(key, mrb.stringClass) {
		return 0, false
	}
	h.set(mrb, key, val)
	return val, true
}

// SpecGetGV reads a global variable by symbol.
func SpecGetGV(mrb *MrbState, sym MrbSym) Value {
	return mrb.GVGet(sym)
}

// SpecSetGV writes a global variable by symbol.
func SpecSetGV(mrb *MrbState, sym MrbSym, val Value) {
	mrb.GVSet(sym, val)
}

// SpecAryLen returns Array#length / Array#size as a Fixnum when guarded.
func SpecAryLen(mrb *MrbState, recv Value) (Value, bool) {
	if recv.Type() != MrbTTArray || recv.basic().classID != classIDOf(mrb.arrayClass) {
		return 0, false
	}
	return IntValue(int64(len(recv.ary().a))), true
}

// SpecStrDowncase returns an ASCII-lowercased String when recv is a plain ASCII String.
func SpecStrDowncase(mrb *MrbState, recv Value) (Value, bool) {
	if recv.Type() != MrbTTString || recv.basic().classID != classIDOf(mrb.stringClass) {
		return 0, false
	}
	b := recv.str().b
	for _, c := range b {
		if c >= 0x80 {
			return 0, false
		}
	}
	out := make([]byte, len(b))
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return mrb.StrNewBytes(out), true
}

// SpecCloneKw returns a shallow copy of kw when kw is a Hash, or nilValue.
func SpecCloneKw(mrb *MrbState, kw Value) Value {
	if kw.Type() != MrbTTHash {
		return nilValue
	}
	return mrb.HashDup(kw)
}

// SpecKwHas reports whether keyword sym is present in kw.
func SpecKwHas(mrb *MrbState, kw Value, sym MrbSym) Value {
	if kw.Type() != MrbTTHash {
		return falseValue
	}
	_, ok := kw.hash().get(mrb, SymbolValue(sym))
	return BoolValue(ok)
}

// SpecKwTake deletes and returns keyword sym from kw, setting ArgumentError on mrb.exc if missing.
func SpecKwTake(mrb *MrbState, kw Value, sym MrbSym) (Value, bool) {
	k := SymbolValue(sym)
	if kw.Type() != MrbTTHash {
		mrb.exc = mrb.newExc(mrb.argumentError, "missing keyword: "+mrb.inspectString(k)).basic()
		return 0, false
	}
	v, ok := kw.hash().delete(mrb, k)
	if !ok {
		mrb.exc = mrb.newExc(mrb.argumentError, "missing keyword: "+mrb.inspectString(k)).basic()
		return 0, false
	}
	return v, true
}

// SpecKwEnd validates that no unexpected keywords remain in kw.
func SpecKwEnd(mrb *MrbState, kw Value, hasKdict bool) bool {
	if kw.Type() != MrbTTHash || kw.hash().size() == 0 {
		return true
	}
	if hasKdict {
		mrb.exc = mrb.newExc(mrb.argumentError, "no keywords accepted").basic()
	} else {
		mrb.exc = mrb.unknownKeywords(hashKeysOf(kw))
	}
	return false
}

// SpecBlkPush returns the block Value for blk, or nilValue.
func SpecBlkPush(blk *RProc) Value {
	if blk == nil {
		return nilValue
	}
	return blk.Value()
}

// SpecYield yields args to blk, setting LocalJumpError or propagating any raised exception via mrb.exc.
func SpecYield(mrb *MrbState, blk *RProc, args []Value) (Value, bool) {
	if blk == nil {
		mrb.exc = mrb.newExc(mrb.localJumpError, "no block given (yield)").basic()
		return 0, true
	}
	val, err := mrb.YieldArgv(blk.Value(), args)
	if err != nil {
		mrb.exc = mrb.errExc(err)
		return 0, true
	}
	return val, true
}

// SpecBlkCall invokes procVal (from OpBLKPUSH) with args for OpBLKCALL.
func SpecBlkCall(mrb *MrbState, procVal Value, args []Value) (Value, bool) {
	if procVal.Type() == MrbTTProc {
		return SpecYield(mrb, procVal.proc(), args)
	}
	return SpecYield(mrb, nil, args)
}

// SpecSendKw invokes mid on recv with optional keyword hash kw and block blkVal.
func SpecSendKw(mrb *MrbState, recv Value, mid MrbSym, args []Value, kw, blkVal Value, allowPrivate bool, cc *SpecCallCache) (Value, bool) {
	var blk *RProc
	if blkVal.Type() == MrbTTProc {
		blk = blkVal.proc()
	} else if !blkVal.IsNil() {
		v, err := mrb.toProc(blkVal)
		if err != nil {
			mrb.exc = mrb.errExc(err)
			return 0, true
		}
		if v.Type() == MrbTTProc {
			blk = v.proc()
		}
	}
	if recv.Type() == MrbTTProc && mid == mrb.Intern("call") && kw.IsNil() {
		return SpecYield(mrb, recv.proc(), args)
	}
	cls := mrb.ClassOf(recv)
	if cc.c.cls != cls || cc.c.serial != cls.serial || !cc.c.m.Defined() {
		m, owner := mrb.FindMethod(cls, mid)
		if !m.Defined() {
			val, err := mrb.FuncallArgvKw(recv, mid, args, kw, blk)
			if err != nil {
				mrb.exc = mrb.errExc(err)
				return 0, true
			}
			return val, true
		}
		cc.c.cls = cls
		cc.c.serial = cls.serial
		cc.c.m = m
		cc.c.owner = owner
		cc.c.mid = mid
	}
	m := cc.c.m
	if !allowPrivate && m.Vis == VisPrivate {
		val, err := mrb.FuncallArgvKw(recv, mid, args, kw, blk)
		if err != nil {
			mrb.exc = mrb.errExc(err)
			return 0, true
		}
		return val, true
	}
	return specInvokeCached(mrb, recv, mid, m, cc.c.owner, args, kw, blk, cc)
}

// SpecPopExc returns the current pending exception and clears mrb.exc (OpEXCEPT).
func SpecPopExc(mrb *MrbState) Value {
	v := objValue(mrb.exc)
	mrb.exc = nil
	return v
}

// SpecRescueMatch checks whether exc matches rescue class/module cls (OpRESCUE).
func SpecRescueMatch(mrb *MrbState, exc, cls Value) (Value, bool) {
	ec := cls.Class()
	if ec == nil {
		mrb.exc = mrb.newExc(mrb.typeError, "class or module required for rescue clause").basic()
		return 0, false
	}
	return BoolValue(!mrb.AotIsUnwindValue(exc) && mrb.IsKindOf(exc, ec)), true
}

// SpecRaiseIf sets mrb.exc when v is non-nil (OpRAISEIF). Returns true if raised.
func SpecRaiseIf(mrb *MrbState, v Value) bool {
	if v.IsNil() {
		mrb.exc = nil
		return false
	}
	mrb.exc = v.basic()
	return true
}

// SpecSuper invokes the superclass method of owner#methodName on self.
func SpecSuper(mrb *MrbState, self Value, owner, methodName string, isSingleton bool, args []Value, kw, blkVal Value, cc *SpecCallCache) (Value, bool) {
	var blk *RProc
	if blkVal.Type() == MrbTTProc {
		blk = blkVal.proc()
	} else if !blkVal.IsNil() {
		v, err := mrb.toProc(blkVal)
		if err != nil {
			mrb.exc = mrb.errExc(err)
			return 0, true
		}
		if v.Type() == MrbTTProc {
			blk = v.proc()
		}
	}
	cls, _ := resolveSnapshotOwner(mrb, owner)
	if cls == nil {
		return 0, false
	}
	if isSingleton {
		sc, err := mrb.SingletonClass(cls.Value())
		if err != nil || sc == nil {
			return 0, false
		}
		cls = sc
	}
	var parent *RClass
	if cls.tt == MrbTTModule {
		for c := mrb.ClassOf(self); c != nil; c = c.super {
			if c.tt == MrbTTIClass && c.classID == classIDOf(cls) {
				parent = c.super
				break
			}
		}
	} else {
		parent = cls.super
	}
	if parent == nil {
		mrb.exc = mrb.newExc(mrb.noMethodError, "super: no superclass method '"+methodName+"'").basic()
		return 0, true
	}
	mid := mrb.Intern(methodName)
	if cc.c.cls != parent || cc.c.serial != parent.serial || !cc.c.m.Defined() {
		m, mowner := mrb.FindMethod(parent, mid)
		if !m.Defined() {
			mrb.exc = mrb.newExc(mrb.noMethodError, "super: no superclass method '"+methodName+"'").basic()
			return 0, true
		}
		cc.c.cls = parent
		cc.c.serial = parent.serial
		cc.c.m = m
		cc.c.owner = mowner
		cc.c.mid = mid
	}
	return specInvokeCached(mrb, self, mid, cc.c.m, cc.c.owner, args, kw, blk, cc)
}

// SpecSendSplat invokes mid on recv using splatAry as positional arguments.
func SpecSendSplat(mrb *MrbState, recv Value, mid MrbSym, splatAry, kw, blkVal Value, allowPrivate bool, cc *SpecCallCache) (Value, bool) {
	if splatAry.Type() != MrbTTArray {
		return 0, false
	}
	return SpecSendKw(mrb, recv, mid, splatAry.ary().a, kw, blkVal, allowPrivate, cc)
}

// SpecAryCat appends src to dst (or creates a new Array if dst is nil) for OpARYCAT.
func SpecAryCat(mrb *MrbState, dst, src Value) Value {
	if dst.IsNil() {
		if src.Type() == MrbTTArray {
			return mrb.AryNewFromValues(src.ary().a...)
		}
		v, err := mrb.splat(src)
		if err != nil {
			mrb.exc = mrb.errExc(err)
			return nilValue
		}
		return v
	}
	if dst.Type() == MrbTTArray {
		if src.Type() == MrbTTArray {
			dst.ary().a = append(dst.ary().a, src.ary().a...)
			return dst
		}
		v, err := mrb.splat(src)
		if err != nil {
			mrb.exc = mrb.errExc(err)
			return dst
		}
		if v.Type() == MrbTTArray {
			dst.ary().a = append(dst.ary().a, v.ary().a...)
		}
		return dst
	}
	return dst
}

// SpecSuperSplat invokes super using splatAry as positional arguments.
func SpecSuperSplat(mrb *MrbState, self Value, owner, methodName string, isSingleton bool, splatAry, kw, blkVal Value, cc *SpecCallCache) (Value, bool) {
	if splatAry.Type() != MrbTTArray {
		return 0, false
	}
	return SpecSuper(mrb, self, owner, methodName, isSingleton, splatAry.ary().a, kw, blkVal, cc)
}

// SpecStrCat appends src to dst for string interpolation (OpSTRCAT).
func SpecStrCat(mrb *MrbState, dst, src Value) (Value, bool) {
	if src.Type() != MrbTTString || src.basic().classID != classIDOf(mrb.stringClass) {
		var err error
		src, err = mrb.FuncallArgvKw(src, mrb.Intern("to_s"), nil, nilValue, nil)
		if err != nil {
			mrb.exc = mrb.errExc(err)
			return 0, true
		}
	}
	if dst.Type() == MrbTTString && dst.basic().classID == classIDOf(mrb.stringClass) && !dst.basic().frozen &&
		src.Type() == MrbTTString && src.basic().classID == classIDOf(mrb.stringClass) {
		if err := mrb.strTake(dst.str(), src.str()); err != nil {
			mrb.exc = mrb.errExc(err)
			return 0, true
		}
		dst.str().b = appendBytesSmart(dst.str().b, src.str().b)
		return dst, true
	}
	v, err := mrb.FuncallArgvKw(dst, mrb.Intern("<<"), []Value{src}, nilValue, nil)
	if err != nil {
		mrb.exc = mrb.errExc(err)
		return 0, true
	}
	return v, true
}

// SpecGetMCnst looks up constant sym under mod (OpGETMCNST).
func SpecGetMCnst(mrb *MrbState, mod Value, sym MrbSym) (Value, bool) {
	cls := mod.Class()
	if cls == nil {
		return 0, false
	}
	v, err := mrb.ConstGet(cls, sym)
	if err != nil {
		return 0, false
	}
	return v, true
}

// SpecGetMCnstOrRaise looks up constant sym under mod after side effects,
// setting mrb.exc on error/missing constant.
func SpecGetMCnstOrRaise(mrb *MrbState, mod Value, sym MrbSym) (Value, bool) {
	cls := mod.Class()
	if cls == nil {
		mrb.exc = mrb.newExc(mrb.typeError, mrb.inspectString(mod)+" is not a class/module").basic()
		return 0, true
	}
	v, err := mrb.ConstGet(cls, sym)
	if err != nil {
		mrb.exc = mrb.errExc(err)
		return 0, true
	}
	return v, true
}

// SpecGetCV reads class variable sym from owner's class hierarchy.
func SpecGetCV(mrb *MrbState, owner string, sym MrbSym) (Value, bool) {
	cls, _ := resolveSnapshotOwner(mrb, owner)
	if cls == nil {
		return 0, false
	}
	for x := cls; x != nil; x = x.super {
		if v, ok := x.iv.get(sym); ok {
			return v, true
		}
	}
	mrb.exc = mrb.errExc(mrb.errorf(mrb.nameError, "uninitialized class variable %s in %s", mrb.Name(sym), mrb.ClassName(cls)))
	return 0, true
}

// SpecSetCV writes class variable sym on owner's class.
func SpecSetCV(mrb *MrbState, owner string, sym MrbSym, val Value) bool {
	cls, _ := resolveSnapshotOwner(mrb, owner)
	if cls == nil {
		return false
	}
	for x := cls; x != nil; x = x.super {
		if _, ok := x.iv.get(sym); ok {
			x.iv.set(mrb, sym, val)
			mrb.wb(&x.RBasic, val)
			return true
		}
	}
	mrb.ivSetBasic(&cls.RBasic, sym, val)
	return true
}

// SpecHasExc reports whether an exception is currently pending on mrb.
func SpecHasExc(mrb *MrbState) bool {
	return mrb.exc != nil
}

// SpecGetConst looks up a constant from owner's lexical scope, side-exiting on miss.
func SpecGetConst(mrb *MrbState, owner string, sym MrbSym, ic *AotIC) (Value, bool) {
	if ic.ext != nil && ic.ext.cc.serial == mrb.constSerial && ic.ext.cc.sym == sym && ic.ext.cc.val != 0 {
		return ic.ext.cc.val, true
	}
	_, cref := resolveSnapshotOwner(mrb, owner)
	if cref == nil {
		return 0, false
	}
	v, ok, err := mrb.aotConstLookup(cref, sym)
	if err != nil || !ok {
		return 0, false
	}
	mrb.pinNursery(v)
	for cr := cref; cr != nil; cr = cr.Up {
		mrb.pinNursery(cr.Class)
	}
	ic.ensureExt().cc = aotConstEntry{cref: cref, sym: sym, serial: mrb.constSerial, val: v}
	return v, true
}

// SpecGetConstOrRaise looks up a constant after side effects, setting NameError on mrb.exc if missing.
func SpecGetConstOrRaise(mrb *MrbState, owner string, sym MrbSym, ic *AotIC) (Value, bool) {
	if v, ok := SpecGetConst(mrb, owner, sym, ic); ok {
		return v, true
	}
	_, cref := resolveSnapshotOwner(mrb, owner)
	if cref == nil {
		return 0, false
	}
	v, ok, err := mrb.aotConstLookup(cref, sym)
	if err != nil {
		mrb.exc = mrb.errExc(err)
		return 0, true
	}
	if !ok {
		v, err := mrb.constMissing(mrb.aotCrefClass(cref), sym)
		if err != nil {
			mrb.exc = mrb.errExc(err)
		}
		return v, true
	}
	mrb.pinNursery(v)
	for cr := cref; cr != nil; cr = cr.Up {
		mrb.pinNursery(cr.Class)
	}
	ic.ensureExt().cc = aotConstEntry{cref: cref, sym: sym, serial: mrb.constSerial, val: v}
	return v, true
}

// SpecMakeBlock creates a non-capturing RProc for OpBLOCK / OpLAMBDA inside a
// frameless specialized snapshot method, capturing self in a closed 1-slot REnv.
func SpecMakeBlock(mrb *MrbState, self Value, ownerProc *RProc, repIdx int, isLambda bool) Value {
	if ownerProc == nil || ownerProc.irep == nil || repIdx < 0 || repIdx >= len(ownerProc.irep.Reps) {
		return nilValue
	}
	e := mrb.allocEnv()
	e.cxt = mrb.c
	e.n = 1
	e.inlineHeap[0] = self
	e.heap = e.inlineHeap[:1]
	e.tc = ownerProc.targetClass()
	e.tt = MrbTTEnv
	mrb.registerObj(&e.RBasic)

	p := mrb.allocProc()
	p.irep = ownerProc.irep.Reps[repIdx]
	p.upper = ownerProc
	p.env = e
	p.refinements = ownerProc.refinements
	p.tt = MrbTTProc
	p.setClass(mrb.procClass)
	if isLambda {
		p.flags = procStrict
	}
	mrb.registerObj(&p.RBasic)
	return p.Value()
}

// SpecMakeBlockEnv creates an RProc for OpBLOCK / OpLAMBDA inside a frameless
// specialized snapshot method, capturing a read-only snapshot of outer locals in a closed REnv.
func SpecMakeBlockEnv(mrb *MrbState, ownerProc *RProc, repIdx int, isLambda bool, locals []Value) Value {
	if ownerProc == nil || ownerProc.irep == nil || repIdx < 0 || repIdx >= len(ownerProc.irep.Reps) {
		return nilValue
	}
	e := mrb.allocEnv()
	var heap []Value
	if len(locals) <= len(e.inlineHeap) {
		heap = e.inlineHeap[:len(locals)]
	} else {
		heap = make([]Value, len(locals))
	}
	copy(heap, locals)
	e.cxt = mrb.c
	e.n = len(heap)
	e.heap = heap
	e.tc = ownerProc.targetClass()
	e.tt = MrbTTEnv
	mrb.registerObj(&e.RBasic)

	p := mrb.allocProc()
	p.irep = ownerProc.irep.Reps[repIdx]
	p.upper = ownerProc
	p.env = e
	p.refinements = ownerProc.refinements
	p.tt = MrbTTProc
	p.setClass(mrb.procClass)
	if isLambda {
		p.flags = procStrict
	}
	mrb.registerObj(&p.RBasic)
	return p.Value()
}

// SpecMakeSharedBlock creates an RProc for OpBLOCK / OpLAMBDA inside a frameless
// specialized snapshot method, sharing outer locals via a single lazily-created
// REnv backed by sharedRegs (r[:sharedEnvSize]) so both outer SpecRun and
// block OpGETUPVAR/OpSETUPVAR read and write the same slots.
func SpecMakeSharedBlock(mrb *MrbState, ownerProc *RProc, repIdx int, isLambda bool, sharedRegs []Value, envSlot **REnv) Value {
	if ownerProc == nil || ownerProc.irep == nil || repIdx < 0 || repIdx >= len(ownerProc.irep.Reps) {
		return nilValue
	}
	e := *envSlot
	if e == nil {
		e = mrb.allocEnv()
		e.cxt = mrb.c
		e.n = len(sharedRegs)
		e.heap = sharedRegs
		e.tc = ownerProc.targetClass()
		e.tt = MrbTTEnv
		mrb.registerObj(&e.RBasic)
		*envSlot = e
	}

	p := mrb.allocProc()
	p.irep = ownerProc.irep.Reps[repIdx]
	p.upper = ownerProc
	p.env = e
	p.refinements = ownerProc.refinements
	p.tt = MrbTTProc
	p.setClass(mrb.procClass)
	if isLambda {
		p.flags = procStrict
	}
	mrb.registerObj(&p.RBasic)
	return p.Value()
}
