package pure

import "strconv"

type erbFastState struct {
	init        bool
	constSerial uint32

	outBufCls  *RClass
	safeBufCls *RClass
	erbUtilMod *RClass

	strSerial       uint32
	strConcatOK     bool
	strToSOK        bool
	strHtmlSafeNOK  bool
	safeBufSerial   uint32
	safeBufOK       bool
	intSerial       uint32
	intToSOK        bool
	erbUtilSerial   uint32
	erbUtilEscapeOK bool

	symRawBuffer      MrbSym
	symSafeAppend     MrbSym
	symSafeConcat     MrbSym
	symAppend         MrbSym
	symConcat         MrbSym
	symLShift         MrbSym
	symSafeExprAppend MrbSym
	symHtmlSafeQ      MrbSym
	symToS            MrbSym
	symUnwrappedEsc   MrbSym
}

func (e *erbFastState) refresh(mrb *MrbState) {
	if !e.init {
		e.init = true
		e.symRawBuffer = mrb.Intern("@raw_buffer")
		e.symSafeAppend = mrb.Intern("safe_append=")
		e.symSafeConcat = mrb.Intern("safe_concat")
		e.symAppend = mrb.Intern("append=")
		e.symConcat = mrb.Intern("concat")
		e.symLShift = mrb.Intern("<<")
		e.symSafeExprAppend = mrb.Intern("safe_expr_append=")
		e.symHtmlSafeQ = mrb.Intern("html_safe?")
		e.symToS = mrb.Intern("to_s")
		e.symUnwrappedEsc = mrb.Intern("unwrapped_html_escape")
	}
	if e.constSerial == mrb.constSerial {
		return
	}
	e.constSerial = mrb.constSerial
	e.outBufCls = lookupNestedClass(mrb, "ActionView", "OutputBuffer", MrbTTClass)
	e.safeBufCls = lookupNestedClass(mrb, "ActiveSupport", "SafeBuffer", MrbTTClass)
	e.erbUtilMod = lookupNestedClass(mrb, "ERB", "Util", MrbTTModule)
	e.safeBufSerial = 0
	e.erbUtilSerial = 0
}

func (e *erbFastState) checkString(mrb *MrbState) {
	sc := mrb.stringClass
	if e.strSerial == sc.serial {
		return
	}
	e.strSerial = sc.serial
	mc, _ := mrb.FindMethod(sc, e.symLShift)
	e.strConcatOK = mc.special == methodStrConcat
	mt, _ := mrb.FindMethod(sc, e.symToS)
	e.strToSOK = mt.special == methodStrToS
	mh, _ := mrb.FindMethod(sc, e.symHtmlSafeQ)
	e.strHtmlSafeNOK = mh.Proc != nil && mh.Proc.irep != nil && irepReturnsConstBool(mh.Proc.irep, false)
}

func (e *erbFastState) checkSafeBuf(mrb *MrbState) bool {
	sc := e.safeBufCls
	if sc == nil {
		return false
	}
	if e.safeBufSerial != sc.serial {
		e.safeBufSerial = sc.serial
		ms, _ := mrb.FindMethod(sc, e.symHtmlSafeQ)
		mt, _ := mrb.FindMethod(sc, e.symToS)
		e.safeBufOK = ms.Proc != nil && ms.Proc.irep != nil && irepReturnsConstBool(ms.Proc.irep, true) &&
			mt.Proc != nil && mt.Proc.irep != nil && irepReturnsSelf(mt.Proc.irep)
	}
	return e.safeBufOK
}

func (e *erbFastState) checkIntToS(mrb *MrbState) bool {
	ic := mrb.integerClass
	if e.intSerial != ic.serial {
		e.intSerial = ic.serial
		m, owner := mrb.FindMethod(ic, e.symToS)
		e.intToSOK = owner == ic && m.Func != nil
	}
	return e.intToSOK
}

func (e *erbFastState) checkErbUtil(mrb *MrbState) bool {
	u := e.erbUtilMod
	if u == nil {
		return false
	}
	sc, err := mrb.SingletonClass(u.Value())
	if err != nil || sc == nil {
		return false
	}
	if e.erbUtilSerial != sc.serial {
		e.erbUtilSerial = sc.serial
		m, _ := mrb.FindMethod(sc, e.symUnwrappedEsc)
		e.erbUtilEscapeOK = m.Defined()
	}
	return e.erbUtilEscapeOK
}

func lookupNestedClass(mrb *MrbState, outerName, innerName string, wantTT Type) *RClass {
	ov, ok := mrb.objectClass.iv.get(mrb.Intern(outerName))
	if !ok || (ov.Type() != MrbTTModule && ov.Type() != MrbTTClass) {
		return nil
	}
	iv, ok := ov.Class().iv.get(mrb.Intern(innerName))
	if !ok || iv.Type() != wantTT {
		return nil
	}
	return iv.Class()
}

func (mrb *MrbState) pickErbInvoker(cls *RClass, mid MrbSym, cc uint16, withBlock bool, m Method) invoker {
	if withBlock || cc != 1 || m.Proc == nil || m.Proc.irep == nil {
		return nil
	}
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if cls == nil || cls != ef.outBufCls {
		return nil
	}
	switch mid {
	case ef.symSafeAppend, ef.symSafeConcat:
		return invokeErbSafeAppend
	case ef.symAppend, ef.symConcat, ef.symLShift:
		return invokeErbAppend
	case ef.symSafeExprAppend:
		return invokeErbSafeExprAppend
	}
	return nil
}

func erbRawBuffer(mrb *MrbState, recv Value) (*RString, bool) {
	b := recv.basic()
	if b.iv == nil {
		return nil, false
	}
	raw, ok := b.iv.get(mrb.erbFast.symRawBuffer)
	if !ok || raw.Type() != MrbTTString {
		return nil, false
	}
	rb := raw.basic()
	if rb.c != mrb.stringClass || rb.frozen {
		return nil, false
	}
	return raw.str(), true
}

func irepReturnsConstBool(ir *Irep, want bool) bool {
	if ir == nil || len(ir.Reps) != 0 || len(ir.Catch) != 0 {
		return false
	}
	ops, ok := rawInsns(ir)
	if !ok || len(ops) < 2 || ops[0].Op != OpENTER || ops[0].A != 0 {
		return false
	}
	if len(ops) == 2 {
		if want {
			return ops[1].Op == OpRETTRUE
		}
		return ops[1].Op == OpRETFALSE
	}
	if len(ops) == 3 && ops[2].Op == OpRETURN && ops[1].A == ops[2].A {
		if want {
			return ops[1].Op == OpLOADTRUE
		}
		return ops[1].Op == OpLOADFALSE
	}
	return false
}

func irepReturnsSelf(ir *Irep) bool {
	if ir == nil || len(ir.Reps) != 0 || len(ir.Catch) != 0 {
		return false
	}
	ops, ok := rawInsns(ir)
	if !ok || len(ops) < 2 || ops[0].Op != OpENTER || ops[0].A != 0 {
		return false
	}
	if len(ops) == 2 {
		return ops[1].Op == OpRETSELF
	}
	return len(ops) == 3 && ops[1].Op == OpLOADSELF && ops[2].Op == OpRETURN && ops[1].A == ops[2].A
}

func appendHTMLEscaped(dst *[]byte, src []byte) {
	start := 0
	for i := 0; i < len(src); i++ {
		var esc string
		switch src[i] {
		case '&':
			esc = "&amp;"
		case '"':
			esc = "&quot;"
		case '\'':
			esc = "&#39;"
		case '<':
			esc = "&lt;"
		case '>':
			esc = "&gt;"
		default:
			continue
		}
		if start == 0 {
			*dst = appendBytesSmart(*dst, src[:i])
		} else if i > start {
			*dst = appendBytesSmart(*dst, src[start:i])
		}
		*dst = append(*dst, esc...)
		start = i + 1
	}
	if start == 0 {
		*dst = appendBytesSmart(*dst, src)
	} else if start < len(src) {
		*dst = appendBytesSmart(*dst, src[start:])
	}
}

func invokeErbSafeAppend(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.basic().c != ef.outBufCls || !ef.strConcatOK {
		return invokeIrep(mrb, cc, a, recv)
	}
	raw, ok := erbRawBuffer(mrb, recv)
	if !ok {
		return invokeIrep(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	arg := mrb.c.stack[base+1]
	if arg.Type() != MrbTTString {
		return invokeIrep(mrb, cc, a, recv)
	}
	raw.b = appendBytesSmart(raw.b, arg.str().b)
	mrb.c.stack[base] = recv
	return stNext
}

func invokeErbAppend(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.basic().c != ef.outBufCls || !ef.strConcatOK {
		return invokeIrep(mrb, cc, a, recv)
	}
	raw, ok := erbRawBuffer(mrb, recv)
	if !ok {
		return invokeIrep(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	arg := mrb.c.stack[base+1]
	if arg.IsNil() {
		mrb.c.stack[base] = recv
		return stNext
	}
	if arg.Type() != MrbTTString {
		return invokeIrep(mrb, cc, a, recv)
	}
	ac := arg.basic().c
	if ac == ef.safeBufCls && ef.checkSafeBuf(mrb) {
		raw.b = appendBytesSmart(raw.b, arg.str().b)
		mrb.c.stack[base] = recv
		return stNext
	}
	if ac == mrb.stringClass && ef.strToSOK && ef.strHtmlSafeNOK && ef.checkErbUtil(mrb) {
		appendHTMLEscaped(&raw.b, arg.str().b)
		mrb.c.stack[base] = recv
		return stNext
	}
	return invokeIrep(mrb, cc, a, recv)
}

func invokeErbSafeExprAppend(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.basic().c != ef.outBufCls || !ef.strConcatOK {
		return invokeIrep(mrb, cc, a, recv)
	}
	raw, ok := erbRawBuffer(mrb, recv)
	if !ok {
		return invokeIrep(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	arg := mrb.c.stack[base+1]
	if arg.IsNil() {
		mrb.c.stack[base] = recv
		return stNext
	}
	if arg.Type() == MrbTTString {
		ac := arg.basic().c
		if (ac == mrb.stringClass && ef.strToSOK) || (ac == ef.safeBufCls && ef.checkSafeBuf(mrb)) {
			raw.b = appendBytesSmart(raw.b, arg.str().b)
			mrb.c.stack[base] = recv
			return stNext
		}
		return invokeIrep(mrb, cc, a, recv)
	}
	if arg.Type() == MrbTTInteger && arg&1 == 1 && ef.checkIntToS(mrb) {
		raw.b = strconv.AppendInt(raw.b, arg.Int(), 10)
		mrb.c.stack[base] = recv
		return stNext
	}
	return invokeIrep(mrb, cc, a, recv)
}
