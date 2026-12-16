package pure

import (
	"strconv"
	"unicode"
	"unicode/utf8"
)

type erbFastState struct {
	init        bool
	constSerial uint32

	outBufCls        *RClass
	safeBufCls       *RClass
	erbUtilMod       *RClass
	erbUtilSC        *RClass
	i18nProxyCls     *RClass
	concurrentMapCls *RClass
	adRequestCls     *RClass
	rackRequestCls   *RClass
	adResponseCls    *RClass
	rackHeadersCls   *RClass

	strSerial       uint32
	strConcatOK     bool
	strToSOK        bool
	strEmptyOK      bool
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
	symEmptyQ         MrbSym
	symBlankQ         MrbSym
	symPresentQ       MrbSym
	symBlankRe        MrbSym
	symUnwrappedEsc   MrbSym
	symBackend        MrbSym
	symDefaultBlock   MrbSym
	symAref           MrbSym
	symGet            MrbSym
	symAset           MrbSym
	symPut            MrbSym
	symEnv            MrbSym
	symHeaders        MrbSym
	symGetHeader      MrbSym
	symSetHeader      MrbSym
	symFetchHeader    MrbSym
	symDowncaseKey    MrbSym
	symHtmlSafe       MrbSym
	symHtmlEscape     MrbSym
	symXmlNameEsc     MrbSym
	symOwnedByQ       MrbSym
	symLookupContext  MrbSym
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
		e.symEmptyQ = mrb.Intern("empty?")
		e.symBlankQ = mrb.Intern("blank?")
		e.symPresentQ = mrb.Intern("present?")
		e.symBlankRe = mrb.Intern("BLANK_RE")
		e.symUnwrappedEsc = mrb.Intern("unwrapped_html_escape")
		e.symBackend = mrb.Intern("@backend")
		e.symDefaultBlock = mrb.Intern("@default_block")
		e.symAref = mrb.Intern("[]")
		e.symGet = mrb.Intern("get")
		e.symAset = mrb.Intern("[]=")
		e.symPut = mrb.Intern("put")
		e.symEnv = mrb.Intern("@env")
		e.symHeaders = mrb.Intern("@headers")
		e.symGetHeader = mrb.Intern("get_header")
		e.symSetHeader = mrb.Intern("set_header")
		e.symFetchHeader = mrb.Intern("fetch_header")
		e.symDowncaseKey = mrb.Intern("downcase_key")
		e.symHtmlSafe = mrb.Intern("html_safe")
		e.symHtmlEscape = mrb.Intern("html_escape")
		e.symXmlNameEsc = mrb.Intern("xml_name_escape")
		e.symOwnedByQ = mrb.Intern("owned_by?")
		e.symLookupContext = mrb.Intern("@lookup_context")
	}
	if e.constSerial == mrb.constSerial {
		return
	}
	e.constSerial = mrb.constSerial
	e.outBufCls = lookupNestedClass(mrb, "ActionView", "OutputBuffer", MrbTTClass)
	e.safeBufCls = lookupNestedClass(mrb, "ActiveSupport", "SafeBuffer", MrbTTClass)
	e.erbUtilMod = lookupNestedClass(mrb, "ERB", "Util", MrbTTModule)
	if e.erbUtilMod != nil {
		e.erbUtilSC, _ = mrb.SingletonClass(e.erbUtilMod.Value())
	} else {
		e.erbUtilSC = nil
	}
	e.i18nProxyCls = lookupNestedClass(mrb, "ActionView", "I18nProxy", MrbTTClass)
	e.concurrentMapCls = lookupNestedClass(mrb, "Concurrent", "Map", MrbTTClass)
	e.adRequestCls = lookupNestedClass(mrb, "ActionDispatch", "Request", MrbTTClass)
	e.rackRequestCls = lookupNestedClass(mrb, "Rack", "Request", MrbTTClass)
	e.adResponseCls = lookupNestedClass(mrb, "ActionDispatch", "Response", MrbTTClass)
	e.rackHeadersCls = lookupNestedClass(mrb, "Rack", "Headers", MrbTTClass)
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
	me, _ := mrb.FindMethod(sc, e.symEmptyQ)
	e.strEmptyOK = me.special == methodStrEmptyP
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
	if withBlock || m.Proc == nil || m.Proc.irep == nil || cls == nil {
		return nil
	}
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if cls == ef.outBufCls && cc == 1 {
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
	if cls == mrb.stringClass {
		if cc == 0 && mid == ef.symBlankQ {
			if _, ok := mrb.stringClass.iv.get(ef.symBlankRe); ok {
				return invokeStrBlank
			}
		} else if cc == 0 && mid == ef.symPresentQ {
			if _, ok := mrb.stringClass.iv.get(ef.symBlankRe); ok {
				return invokeStrPresent
			}
		} else if cc == 0 && mid == ef.symHtmlSafeQ && irepReturnsConstBool(m.Proc.irep, false) {
			return invokeRetFalse
		} else if cc == 0 && mid == ef.symHtmlSafe && ef.safeBufCls != nil {
			return invokeStrHtmlSafe
		}
		return nil
	}
	if cls == mrb.nilClass && cc == 0 && mid == ef.symPresentQ && irepReturnsConstBool(m.Proc.irep, false) {
		return invokeRetFalse
	}
	if cls == ef.safeBufCls && cc == 0 && mid == ef.symHtmlSafeQ && irepReturnsConstBool(m.Proc.irep, true) {
		return invokeRetTrue
	}
	if cls == ef.erbUtilSC && cc == 1 && mid == ef.symUnwrappedEsc {
		return invokeErbUnwrappedEscape
	}
	if cls == ef.erbUtilSC && cc == 1 && mid == ef.symXmlNameEsc {
		return invokeErbXmlNameEscape
	}
	if cls == ef.i18nProxyCls && cc == 1 && mid == ef.symOwnedByQ {
		return invokeI18nProxyOwnedBy
	}
	if (cls == ef.adRequestCls || cls == ef.rackRequestCls) && cc == 1 && mid == ef.symGetHeader {
		return invokeReqGetHeader
	}
	if cls == ef.adRequestCls && cc == 2 && mid == ef.symSetHeader {
		return invokeReqSetHeader
	}
	if cls == ef.adRequestCls && cc == 1 && mid == ef.symFetchHeader {
		return invokeReqFetchHeader
	}
	if cls == ef.rackHeadersCls {
		if cc == 1 && mid == ef.symAref {
			return invokeRackHeadersGet
		}
		if cc == 2 && mid == ef.symAset {
			return invokeRackHeadersSet
		}
		if cc == 1 && mid == ef.symDowncaseKey {
			return invokeRackHeadersDowncaseKey
		}
	}
	if cls == ef.concurrentMapCls {
		if cc == 1 && (mid == ef.symAref || mid == ef.symGet) {
			return invokeConcurrentMapGet
		}
		if cc == 2 && (mid == ef.symAset || mid == ef.symPut) {
			return invokeConcurrentMapSet
		}
	}
	return nil
}

func erbRawBuffer(mrb *MrbState, recv Value) (*RString, bool) {
	t := mrb.basicIV(recv.basic())
	if t == nil {
		return nil, false
	}
	raw, ok := t.get(mrb.erbFast.symRawBuffer)
	if !ok || raw.Type() != MrbTTString {
		return nil, false
	}
	rb := raw.basic()
	if rb.classID != classIDOf(mrb.stringClass) || rb.frozen {
		return nil, false
	}
	rawStr := raw.str()
	rawStr.ensureUnshared()
	if len(rawStr.b) == 0 && cap(rawStr.b) < 4096 {
		rawStr.b = make([]byte, 0, 4096)
	}
	return rawStr, true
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
	if recv.basic().classID != classIDOf(ef.outBufCls) || !ef.strConcatOK {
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
	if recv.basic().classID != classIDOf(ef.outBufCls) || !ef.strConcatOK {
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
	acid := arg.basic().classID
	if acid == classIDOf(ef.safeBufCls) && ef.checkSafeBuf(mrb) {
		raw.b = appendBytesSmart(raw.b, arg.str().b)
		mrb.c.stack[base] = recv
		return stNext
	}
	if acid == classIDOf(mrb.stringClass) && ef.strToSOK && ef.strHtmlSafeNOK && ef.checkErbUtil(mrb) {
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
	if recv.basic().classID != classIDOf(ef.outBufCls) || !ef.strConcatOK {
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
		acid := arg.basic().classID
		if (acid == classIDOf(mrb.stringClass) && ef.strToSOK) || (acid == classIDOf(ef.safeBufCls) && ef.checkSafeBuf(mrb)) {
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

func isBlankBytesCheck(b []byte) (blank, ok bool) {
	for i := 0; i < len(b); {
		c := b[i]
		if c < utf8.RuneSelf {
			switch c {
			case ' ', '\t', '\n', '\r', '\f', '\v':
				i++
				continue
			default:
				return false, true
			}
		}
		r, w := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && w == 1 {
			return false, false
		}
		if !unicode.IsSpace(r) {
			return false, true
		}
		i += w
	}
	return true, true
}

func invokeStrBlank(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.checkString(mrb)
	if recv.Type() != MrbTTString || recv.basic().classID != classIDOf(mrb.stringClass) || StrBinary(recv) || !ef.strEmptyOK {
		return invokeIrep(mrb, cc, a, recv)
	}
	blank, ok := isBlankBytesCheck(recv.str().b)
	if !ok {
		return invokeIrep(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	mrb.c.stack[base] = BoolValue(blank)
	return stNext
}

func isPrimitiveMapKey(v Value, strCls *RClass) bool {
	if v == 0 || v.IsSym() || v == trueValue || v == falseValue || (v.Type() == MrbTTInteger && v&1 == 1) {
		return true
	}
	return v.Type() == MrbTTString && v.basic().classID == classIDOf(strCls)
}

func invokeConcurrentMapGet(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.concurrentMapCls) {
		return invokeIrep(mrb, cc, a, recv)
	}
	t := mrb.basicIV(b)
	if t == nil {
		return invokeIrep(mrb, cc, a, recv)
	}
	if db, ok := t.get(ef.symDefaultBlock); ok && !db.IsNil() {
		return invokeIrep(mrb, cc, a, recv)
	}
	bv, ok := t.get(ef.symBackend)
	if !ok || bv.Type() != MrbTTHash {
		return invokeIrep(mrb, cc, a, recv)
	}
	h := bv.hash()
	if h.classID != classIDOf(mrb.hashClass) || h.kind == hashMixed || h.defProc != nil {
		return invokeIrep(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	key := mrb.c.stack[base+1]
	if !isPrimitiveMapKey(key, mrb.stringClass) {
		return invokeIrep(mrb, cc, a, recv)
	}
	if v, found := h.get(mrb, key); found {
		mrb.c.stack[base] = v
	} else {
		mrb.c.stack[base] = h.ifnone
	}
	return stNext
}

func invokeConcurrentMapSet(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.concurrentMapCls) {
		return invokeIrep(mrb, cc, a, recv)
	}
	t := mrb.basicIV(b)
	if t == nil {
		return invokeIrep(mrb, cc, a, recv)
	}
	bv, ok := t.get(ef.symBackend)
	if !ok || bv.Type() != MrbTTHash {
		return invokeIrep(mrb, cc, a, recv)
	}
	h := bv.hash()
	if h.classID != classIDOf(mrb.hashClass) || h.frozen {
		return invokeIrep(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	key := mrb.c.stack[base+1]
	val := mrb.c.stack[base+2]
	if !isPrimitiveMapKey(key, mrb.stringClass) {
		return invokeIrep(mrb, cc, a, recv)
	}
	h.set(mrb, key, val)
	mrb.c.stack[base] = val
	return stNext
}

// AotErbSafeAppendVal is the AOT fast path for ActionView::OutputBuffer#safe_append= / #safe_concat.
func (mrb *MrbState) AotErbSafeAppendVal(self, recv, arg Value, mid MrbSym, ic *AotIC) (Value, error) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.Type() == MrbTTObject && recv.basic().classID == classIDOf(ef.outBufCls) && ef.strConcatOK && arg.Type() == MrbTTString {
		if raw, ok := erbRawBuffer(mrb, recv); ok {
			raw.b = appendBytesSmart(raw.b, arg.str().b)
			return recv, nil
		}
	}
	return mrb.AotCall1IC(self, recv, mid, arg, false, ic)
}

// AotErbSafeAppendLit is the AOT fast path for ActionView::OutputBuffer#safe_append= / #safe_concat
// with a pre-interned package literal Value (avoiding per-call string allocation).
func (mrb *MrbState) AotErbSafeAppendLit(self, recv, lit Value, mid MrbSym, ic *AotIC) (Value, error) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.Type() == MrbTTObject && recv.basic().classID == classIDOf(ef.outBufCls) && ef.strConcatOK && lit.Type() == MrbTTString {
		if raw, ok := erbRawBuffer(mrb, recv); ok {
			raw.b = appendBytesSmart(raw.b, lit.str().b)
			return recv, nil
		}
	}
	return mrb.AotCall1IC(self, recv, mid, mrb.StrNewBytes(lit.str().b).Freeze(), false, ic)
}

func appendStringSmart(dst []byte, src string) []byte {
	need := len(dst) + len(src)
	if need > cap(dst) && len(dst) >= 2048 && need < 16384 {
		b := make([]byte, need, 16384)
		copy(b, dst)
		copy(b[len(dst):], src)
		return b
	}
	return append(dst, src...)
}

// IsFrozen reports whether the String is frozen.
func (s *RString) IsFrozen() bool { return s.frozen }

// AppendString appends a Go string directly into s.b.
func (s *RString) AppendString(str string) {
	s.ensureUnshared()
	s.b = appendStringSmart(s.b, str)
}

// AotErbRawBuf resolves self's @output_buffer and its underlying *RString @raw_buffer
// for hoisted direct-to-Go ERB writes.
func (mrb *MrbState) AotErbRawBuf(self Value) (*RString, Value) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if !ef.strConcatOK || ef.outBufCls == nil {
		return nil, nilValue
	}
	b := self.basic()
	t := mrb.basicIV(b)
	if t == nil {
		return nil, nilValue
	}
	outBuf, ok := t.get(mrb.Intern("@output_buffer"))
	if !ok || outBuf.Type() != MrbTTObject || outBuf.basic().classID != classIDOf(ef.outBufCls) {
		return nil, nilValue
	}
	raw, ok := erbRawBuffer(mrb, outBuf)
	if !ok {
		return nil, nilValue
	}
	if len(raw.b) == 0 && cap(raw.b) < 4096 {
		raw.b = make([]byte, 0, 4096)
	}
	return raw, outBuf
}

// AotErbAppendDirect appends arg directly to a hoisted ERB raw buffer when safe.
func (mrb *MrbState) AotErbAppendDirect(raw *RString, arg Value) bool {
	if raw == nil || raw.frozen {
		return false
	}
	if arg.IsNil() {
		return true
	}
	if arg.Type() != MrbTTString {
		return false
	}
	ef := &mrb.erbFast
	acid := arg.basic().classID
	if acid == classIDOf(ef.safeBufCls) && ef.checkSafeBuf(mrb) {
		raw.b = appendBytesSmart(raw.b, arg.str().b)
		return true
	}
	if acid == classIDOf(mrb.stringClass) && ef.strToSOK && ef.strHtmlSafeNOK && ef.checkErbUtil(mrb) {
		appendHTMLEscaped(&raw.b, arg.str().b)
		return true
	}
	return false
}

// AotErbAppendVal is the AOT fast path for ActionView::OutputBuffer#append=.
func (mrb *MrbState) AotErbAppendVal(self, recv, arg Value, ic *AotIC) (Value, error) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.Type() == MrbTTObject && recv.basic().classID == classIDOf(ef.outBufCls) && ef.strConcatOK {
		if raw, ok := erbRawBuffer(mrb, recv); ok {
			if arg.IsNil() {
				return recv, nil
			}
			if arg.Type() == MrbTTString {
				acid := arg.basic().classID
				if acid == classIDOf(ef.safeBufCls) && ef.checkSafeBuf(mrb) {
					raw.b = appendBytesSmart(raw.b, arg.str().b)
					return recv, nil
				}
				if acid == classIDOf(mrb.stringClass) && ef.strToSOK && ef.strHtmlSafeNOK && ef.checkErbUtil(mrb) {
					appendHTMLEscaped(&raw.b, arg.str().b)
					return recv, nil
				}
			}
		}
	}
	return mrb.AotCall1IC(self, recv, ef.symAppend, arg, false, ic)
}

// AotErbSafeExprAppendVal is the AOT fast path for ActionView::OutputBuffer#safe_expr_append=.
func (mrb *MrbState) AotErbSafeExprAppendVal(self, recv, arg Value, ic *AotIC) (Value, error) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.Type() == MrbTTObject && recv.basic().classID == classIDOf(ef.outBufCls) && ef.strConcatOK {
		if raw, ok := erbRawBuffer(mrb, recv); ok {
			if arg.IsNil() {
				return recv, nil
			}
			if arg.Type() == MrbTTString {
				acid := arg.basic().classID
				if (acid == classIDOf(mrb.stringClass) && ef.strToSOK) || (acid == classIDOf(ef.safeBufCls) && ef.checkSafeBuf(mrb)) {
					raw.b = appendBytesSmart(raw.b, arg.str().b)
					return recv, nil
				}
			} else if arg.Type() == MrbTTInteger && arg&1 == 1 && ef.checkIntToS(mrb) {
				raw.b = strconv.AppendInt(raw.b, arg.Int(), 10)
				return recv, nil
			}
		}
	}
	return mrb.AotCall1IC(self, recv, ef.symSafeExprAppend, arg, false, ic)
}

func invokeRetFalse(mrb *MrbState, _ *callCache, a int, _ Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	mrb.c.stack[base] = falseValue
	return stNext
}

func invokeRetTrue(mrb *MrbState, _ *callCache, a int, _ Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	mrb.c.stack[base] = trueValue
	return stNext
}

func invokeReqGetHeader(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.adRequestCls) && b.classID != classIDOf(ef.rackRequestCls) {
		return invokeIrep(mrb, cc, a, recv)
	}
	t := mrb.basicIV(b)
	if t == nil {
		return invokeIrep(mrb, cc, a, recv)
	}
	ev, ok := t.get(ef.symEnv)
	if !ok || ev.Type() != MrbTTHash {
		return invokeIrep(mrb, cc, a, recv)
	}
	h := ev.hash()
	if h.classID != classIDOf(mrb.hashClass) || h.kind == hashMixed || h.defProc != nil {
		return invokeIrep(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	key := mrb.c.stack[base+1]
	if !isPrimitiveMapKey(key, mrb.stringClass) {
		return invokeIrep(mrb, cc, a, recv)
	}
	if v, found := h.get(mrb, key); found {
		mrb.c.stack[base] = v
	} else {
		mrb.c.stack[base] = h.ifnone
	}
	return stNext
}

func isLowerASCIIBytes(b []byte) bool {
	for _, c := range b {
		if c >= 'A' && c <= 'Z' {
			return false
		}
	}
	return true
}

func invokeRackHeadersGet(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if recv.Type() != MrbTTHash || recv.basic().classID != classIDOf(ef.rackHeadersCls) {
		return invokeIrep(mrb, cc, a, recv)
	}
	h := recv.hash()
	if h.kind == hashMixed || h.defProc != nil {
		return invokeIrep(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	key := mrb.c.stack[base+1]
	if key.Type() != MrbTTString || key.basic().classID != classIDOf(mrb.stringClass) || !isLowerASCIIBytes(key.str().b) {
		return invokeIrep(mrb, cc, a, recv)
	}
	if v, found := h.get(mrb, key); found {
		mrb.c.stack[base] = v
	} else {
		mrb.c.stack[base] = h.ifnone
	}
	return stNext
}

func invokeReqSetHeader(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.adRequestCls) {
		return invokeIrep(mrb, cc, a, recv)
	}
	t := mrb.basicIV(b)
	if t == nil {
		return invokeIrep(mrb, cc, a, recv)
	}
	ev, ok := t.get(ef.symEnv)
	if !ok || ev.Type() != MrbTTHash {
		return invokeIrep(mrb, cc, a, recv)
	}
	h := ev.hash()
	if h.classID != classIDOf(mrb.hashClass) || h.kind == hashMixed || h.frozen {
		return invokeIrep(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	key := mrb.c.stack[base+1]
	val := mrb.c.stack[base+2]
	if !isPrimitiveMapKey(key, mrb.stringClass) {
		return invokeIrep(mrb, cc, a, recv)
	}
	h.set(mrb, key, val)
	mrb.c.stack[base] = val
	return stNext
}

func invokeReqFetchHeader(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.adRequestCls) {
		return invokeIrep(mrb, cc, a, recv)
	}
	t := mrb.basicIV(b)
	if t == nil {
		return invokeIrep(mrb, cc, a, recv)
	}
	ev, ok := t.get(ef.symEnv)
	if !ok || ev.Type() != MrbTTHash {
		return invokeIrep(mrb, cc, a, recv)
	}
	h := ev.hash()
	if h.classID != classIDOf(mrb.hashClass) || h.kind == hashMixed || h.defProc != nil {
		return invokeIrep(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	key := mrb.c.stack[base+1]
	if !isPrimitiveMapKey(key, mrb.stringClass) {
		return invokeIrep(mrb, cc, a, recv)
	}
	if v, found := h.get(mrb, key); found {
		mrb.c.stack[base] = v
		return stNext
	}
	return invokeIrep(mrb, cc, a, recv)
}

func invokeRackHeadersSet(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if recv.Type() != MrbTTHash || recv.basic().classID != classIDOf(ef.rackHeadersCls) {
		return invokeIrep(mrb, cc, a, recv)
	}
	h := recv.hash()
	if h.kind == hashMixed || h.frozen {
		return invokeIrep(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	key := mrb.c.stack[base+1]
	val := mrb.c.stack[base+2]
	if key.Type() != MrbTTString || key.basic().classID != classIDOf(mrb.stringClass) {
		return invokeIrep(mrb, cc, a, recv)
	}
	kb := key.str().b
	for _, c := range kb {
		if c >= 0x80 {
			return invokeIrep(mrb, cc, a, recv)
		}
	}
	if !isLowerASCIIBytes(kb) {
		lc := make([]byte, len(kb))
		for i, c := range kb {
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			lc[i] = c
		}
		key = mrb.StrNewBytes(lc)
	}
	h.set(mrb, key, val)
	mrb.c.stack[base] = val
	return stNext
}

func invokeRackHeadersDowncaseKey(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if recv.Type() != MrbTTHash || recv.basic().classID != classIDOf(ef.rackHeadersCls) {
		return invokeIrep(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	key := mrb.c.stack[base+1]
	if key.Type() != MrbTTString || key.basic().classID != classIDOf(mrb.stringClass) {
		return invokeIrep(mrb, cc, a, recv)
	}
	kb := key.str().b
	for _, c := range kb {
		if c >= 0x80 {
			return invokeIrep(mrb, cc, a, recv)
		}
	}
	if isLowerASCIIBytes(kb) {
		mrb.c.stack[base] = key
		return stNext
	}
	lc := make([]byte, len(kb))
	for i, c := range kb {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		lc[i] = c
	}
	mrb.c.stack[base] = mrb.StrNewBytes(lc)
	return stNext
}

func invokeStrPresent(mrb *MrbState, cc *callCache, a int, recv Value) int {
	if recv.Type() != MrbTTString || recv.basic().classID != classIDOf(mrb.stringClass) || StrBinary(recv) {
		return invokeIrep(mrb, cc, a, recv)
	}
	blank, ok := isBlankBytesCheck(recv.str().b)
	if !ok {
		return invokeIrep(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	mrb.c.stack[base] = BoolValue(!blank)
	return stNext
}

func invokeStrHtmlSafe(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if recv.Type() != MrbTTString || recv.basic().classID != classIDOf(mrb.stringClass) || ef.safeBufCls == nil || !ef.checkSafeBuf(mrb) {
		return invokeIrep(mrb, cc, a, recv)
	}
	sv := mrb.StrNewBytes(cloneBytes(recv.str().b))
	sb := sv.str()
	sb.setClass(ef.safeBufCls)
	if recv.str().flags&strFlagBinary != 0 {
		sb.flags |= strFlagBinary
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	mrb.c.stack[base] = sv
	return stNext
}

func invokeErbUnwrappedEscape(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	base := mrb.c.cis[mrb.c.ci].base + a
	arg := mrb.c.stack[base+1]
	if arg.Type() != MrbTTString {
		return invokeIrep(mrb, cc, a, recv)
	}
	acid := arg.basic().classID
	if acid == classIDOf(ef.safeBufCls) && ef.checkSafeBuf(mrb) {
		mrb.c.stack[base] = arg
		return stNext
	}
	if acid != classIDOf(mrb.stringClass) || !ef.strToSOK || !ef.strHtmlSafeNOK {
		return invokeIrep(mrb, cc, a, recv)
	}
	src := arg.str().b
	var out []byte
	appendHTMLEscaped(&out, src)
	if len(out) == len(src) {
		mrb.c.stack[base] = arg
		return stNext
	}
	sv := mrb.StrNewBytes(out)
	if arg.str().flags&strFlagBinary != 0 {
		sv.str().flags |= strFlagBinary
	}
	mrb.c.stack[base] = sv
	return stNext
}

func invokeErbXmlNameEscape(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	arg := mrb.c.stack[base+1]
	if arg.Type() != MrbTTString || arg.basic().classID != classIDOf(mrb.stringClass) {
		return invokeIrep(mrb, cc, a, recv)
	}
	for _, c := range arg.str().b {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == ':' || c == '.' {
			continue
		}
		return invokeIrep(mrb, cc, a, recv)
	}
	mrb.c.stack[base] = arg
	return stNext
}

func invokeI18nProxyOwnedBy(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.i18nProxyCls) {
		return invokeIrep(mrb, cc, a, recv)
	}
	t := mrb.basicIV(b)
	if t == nil {
		return invokeIrep(mrb, cc, a, recv)
	}
	lv, ok := t.get(ef.symLookupContext)
	if !ok {
		return invokeIrep(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	arg := mrb.c.stack[base+1]
	mrb.c.stack[base] = BoolValue(lv.Identical(arg))
	return stNext
}
