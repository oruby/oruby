package pure

import "unsafe"

// The helpers oruby's source rewrite calls (Kernel.__oruby_*, prism.go), as
// compiled code calls them: directly (compiler/helpers.go).

// AotRelit is Kernel.__oruby_relit(id): the Regexp or Range of literal site
// id, nil before its first evaluation. It never changes, and stays in ic.
func (mrb *MrbState) AotRelit(id Value, ic *AotIC) Value {
	if ic.ext != nil && ic.ext.cc.val != 0 {
		return ic.ext.cc.val
	}
	v := nilValue
	if i := int(id.Int()); i >= 0 && i < 65536 {
		if i < len(mrb.relitVals) && mrb.relitVals[i] != 0 {
			v = mrb.relitVals[i]
		}
	} else {
		v = mrb.relitHashed(id)
	}
	if !v.IsNil() {
		mrb.pinNursery(v)
		ic.ensureExt().cc.val = v
	}
	return v
}

// AotAryOf is Kernel.__oruby_ary_of(obj) and __oruby_masgn_ary(obj).
func (mrb *MrbState) AotAryOf(obj Value) (Value, error) {
	if obj.Type() == MrbTTArray {
		return obj, nil
	}
	return mrb.aotHelperResult(mrb.aryOf(obj))
}

// AotKwsplat is Kernel.__oruby_kwsplat(obj).
func (mrb *MrbState) AotKwsplat(obj Value) (Value, error) {
	if obj.Type() == MrbTTHash {
		return obj, nil
	}
	return mrb.aotHelperResult(mrb.kwsplat(obj))
}

func (mrb *MrbState) aotHelperResult(v Value) (Value, error) {
	if mrb.exc != nil {
		return nilValue, mrb.AotErr()
	}
	return v, nil
}

// AotDefinedIVar is defined?(@name).
func (mrb *MrbState) AotDefinedIVar(self, name Value) Value {
	return mrb.definedIvarOf(self, name.Sym())
}

// strFreezeOK reports whether String#freeze is the builtin.
func (mrb *MrbState) strFreezeOK() bool {
	if mrb.stringClass.serial != mrb.strFreezeSerial {
		m, _ := mrb.FindMethod(mrb.stringClass, mrb.Intern("freeze"))
		mrb.strFreezeBuiltin = !m.rubyCode()
		mrb.strFreezeSerial = mrb.stringClass.serial
	}
	return mrb.strFreezeBuiltin
}

// AotLitFreeze is Kernel.__oruby_literal_freeze(str) { |s| s.freeze }: str,
// a String just made, frozen, or what a redefined String#freeze returns.
func (mrb *MrbState) AotLitFreeze(self, str Value) (Value, error) {
	if str.Type() == MrbTTString && mrb.strFreezeOK() {
		str.basic().frozen = true
		return str, nil
	}
	return mrb.AotCall0(self, str, mrb.Intern("freeze"), false)
}

// AotFrozenLiteral is "lit".freeze: while String#freeze is the builtin, the
// state's one frozen String for proto's bytes, as MRI's opt_str_freeze.
func (mrb *MrbState) AotFrozenLiteral(self, proto Value) (Value, error) {
	if proto.Type() == MrbTTString && mrb.strFreezeOK() {
		rs := proto.str()
		e := &mrb.fstrLit[(uintptr(unsafe.Pointer(rs))>>4)&(uintptr(len(mrb.fstrLit))-1)]
		if e.proto != rs {
			*e = fstrLitEntry{proto: rs, v: mrb.fstring(string(rs.bytes()))}
		}
		return e.v, nil
	}
	return mrb.AotCall0(self, mrb.AotStrDup(proto), mrb.Intern("freeze"), false)
}
