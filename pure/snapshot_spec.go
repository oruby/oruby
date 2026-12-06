package pure

// SnapshotSpecFunc runs a type-specialized frameless Go body for a Ruby method.
// Returning (_, false) side-exits cleanly to invokeIrep with zero side effects.
type SnapshotSpecFunc func(mrb *MrbState, self Value, args []Value) (Value, bool)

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
	if h.c != mrb.hashClass || h.kind == hashMixed || h.defProc != nil {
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
	if recv.Type() != MrbTTArray || recv.basic().c != mrb.arrayClass || idx.Type() != MrbTTInteger || idx&1 == 0 {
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
	if recv.Type() != MrbTTString || recv.basic().c != mrb.stringClass || !ef.strEmptyOK {
		return 0, false
	}
	return BoolValue(len(recv.str().b) == 0), true
}

// SpecStrBytesize checks String#bytesize when builtin.
func SpecStrBytesize(mrb *MrbState, recv Value) (Value, bool) {
	if recv.Type() != MrbTTString || recv.basic().c != mrb.stringClass {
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
	if recv.Type() != MrbTTString || recv.basic().c != mrb.stringClass || StrBinary(recv) || !ef.strEmptyOK {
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
	if recv.Type() != MrbTTString || recv.basic().c != mrb.stringClass || !ef.strToSOK {
		return 0, false
	}
	return recv, true
}

// SpecStrEq checks String#== when builtin.
func SpecStrEq(mrb *MrbState, recv, other Value) (Value, bool) {
	if recv.Type() != MrbTTString || recv.basic().c != mrb.stringClass {
		return 0, false
	}
	m, _ := mrb.FindMethod(mrb.stringClass, mrb.sym.eq)
	if m.special != methodStrEq {
		return 0, false
	}
	return BoolValue(other.Type() == MrbTTString && string(recv.str().b) == string(other.str().b)), true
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

// SpecGetConst looks up a constant from owner's lexical scope, side-exiting on miss.
func SpecGetConst(mrb *MrbState, owner string, sym MrbSym, ic *AotIC) (Value, bool) {
	if ic.cc.serial == mrb.constSerial && ic.cc.sym == sym && ic.cc.val != 0 {
		return ic.cc.val, true
	}
	_, cref := resolveSnapshotOwner(mrb, owner)
	if cref == nil {
		return 0, false
	}
	v, ok, err := mrb.aotConstLookup(cref, sym)
	if err != nil || !ok {
		return 0, false
	}
	ic.cc = aotConstEntry{cref: cref, sym: sym, serial: mrb.constSerial, val: v}
	return v, true
}
