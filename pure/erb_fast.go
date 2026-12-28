package pure

import (
	"bytes"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type erbFastState struct {
	// the catalog's entries by method name (internIdioms)
	idiomsByName map[MrbSym][]uint8
	idiomBits    []uint64
	init         bool
	constSerial  uint32

	outBufCls         *RClass
	safeBufCls        *RClass
	erbUtilMod        *RClass
	erbUtilSC         *RClass
	i18nProxyCls      *RClass
	concurrentMapCls  *RClass
	concurrentHashCls *RClass
	adRequestCls      *RClass
	rackRequestCls    *RClass
	adResponseCls     *RClass
	rackHeadersCls    *RClass
	tagHelperMod      *RClass
	tagHelperSC       *RClass
	tagBuilderCls     *RClass
	rfpMod            *RClass
	i18nMod           *RClass
	// i18nNormKeys: I18n.normalize_key's result per Symbol or String key and
	// separator, the same Array each time, as I18n's @@normalized_key_cache
	// (pinned GC roots; at most i18nNormKeysMax)
	i18nNormKeys         map[i18nNormKey]Value
	i18nSC               *RClass
	i18nBaseMod          *RClass
	i18nConfigCls        *RClass
	i18nSimpleMod        *RClass
	i18nBackendBaseMod   *RClass
	i18nSimpleCls        *RClass
	contentTypeHeaderCls *RClass
	inflectorMod         *RClass
	inflectorSC          *RClass
	inflectionsCls       *RClass

	strSerial       uint32
	strConcatOK     bool
	strToSOK        bool
	strEmptyOK      bool
	strHtmlSafeNOK  bool
	safeBufSerial   uint32
	safeBufOK       bool
	symNilQ         MrbSym
	safeBufUnsafeIV MrbSym // with safeBufOK: html_safe? is this ivar's nil? (0: always true)
	intSerial       uint32
	intToSOK        bool
	erbUtilSerial   uint32
	erbUtilEscapeOK bool
	i18nSCSerial    uint32
	i18nNormOK      bool

	symRawBuffer             MrbSym
	symAppend                MrbSym
	symLShift                MrbSym
	symSafeExprAppend        MrbSym
	symHtmlSafeQ             MrbSym
	symToS                   MrbSym
	symEmptyQ                MrbSym
	symBlankQ                MrbSym
	symBlankRe               MrbSym
	symUnwrappedEsc          MrbSym
	symBackend               MrbSym
	symDefaultBlock          MrbSym
	symEnv                   MrbSym
	symConfig                MrbSym
	symI18nConfig            MrbSym
	symOwner                 MrbSym
	symNormalizeKey          MrbSym
	symNormalizeKeys         MrbSym
	symLookup                MrbSym
	symCVarDefaultSeparator  MrbSym
	symInitialized           MrbSym
	symTranslations          MrbSym
	symSeparator             MrbSym
	symScope                 MrbSym
	symDefault               MrbSym
	symThrow                 MrbSym
	symRaise                 MrbSym
	symFallback              MrbSym
	symFallbackInProgress    MrbSym
	symFallbackOrigLocale    MrbSym
	symResolve               MrbSym
	symDeepInterp            MrbSym
	symSkipInterp            MrbSym
	symObject                MrbSym
	symFormat                MrbSym
	symCascade               MrbSym
	symMimeType              MrbSym
	symCharset               MrbSym
	symNullContentTypeHeader MrbSym
	symLower                 MrbSym
	symAtAcronyms            MrbSym
	symAtInstances           MrbSym
	symEn                    MrbSym
}

func (e *erbFastState) refresh(mrb *MrbState) {
	if !e.init {
		e.init = true
		e.symRawBuffer = mrb.Intern("@raw_buffer")
		e.symAppend = mrb.Intern("append=")
		e.symLShift = mrb.Intern("<<")
		e.symSafeExprAppend = mrb.Intern("safe_expr_append=")
		e.symHtmlSafeQ = mrb.Intern("html_safe?")
		e.symToS = mrb.Intern("to_s")
		e.symEmptyQ = mrb.Intern("empty?")
		e.symBlankQ = mrb.Intern("blank?")
		e.symNilQ = mrb.Intern("nil?")
		e.symBlankRe = mrb.Intern("BLANK_RE")
		e.symUnwrappedEsc = mrb.Intern("unwrapped_html_escape")
		e.symBackend = mrb.Intern("@backend")
		e.symDefaultBlock = mrb.Intern("@default_block")
		e.symEnv = mrb.Intern("@env")
		e.symConfig = mrb.Intern("config")
		e.symI18nConfig = mrb.Intern("i18n_config")
		e.symOwner = mrb.Intern("@owner")
		e.symNormalizeKey = mrb.Intern("normalize_key")
		e.symNormalizeKeys = mrb.Intern("normalize_keys")
		e.symLookup = mrb.Intern("lookup")
		e.symCVarDefaultSeparator = mrb.Intern("@@default_separator")
		e.symInitialized = mrb.Intern("@initialized")
		e.symTranslations = mrb.Intern("@translations")
		e.symSeparator = mrb.Intern("separator")
		e.symScope = mrb.Intern("scope")
		e.symDefault = mrb.Intern("default")
		e.symThrow = mrb.Intern("throw")
		e.symRaise = mrb.Intern("raise")
		e.symFallback = mrb.Intern("fallback")
		e.symFallbackInProgress = mrb.Intern("fallback_in_progress")
		e.symFallbackOrigLocale = mrb.Intern("fallback_original_locale")
		e.symResolve = mrb.Intern("resolve")
		e.symDeepInterp = mrb.Intern("deep_interpolation")
		e.symSkipInterp = mrb.Intern("skip_interpolation")
		e.symObject = mrb.Intern("object")
		e.symFormat = mrb.Intern("format")
		e.symCascade = mrb.Intern("cascade")
		e.symMimeType = mrb.Intern("mime_type")
		e.symCharset = mrb.Intern("charset")
		e.symNullContentTypeHeader = mrb.Intern("NullContentTypeHeader")
		e.symLower = mrb.Intern("lower")
		e.symAtAcronyms = mrb.Intern("@acronyms")
		e.symAtInstances = mrb.Intern("@__instances__")
		e.symEn = mrb.Intern("en")
		e.internIdioms(mrb)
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
	e.tagHelperMod, _ = resolveSnapshotOwner(mrb, "ActionView::Helpers::TagHelper")
	if e.tagHelperMod != nil {
		e.tagHelperSC, _ = mrb.SingletonClass(e.tagHelperMod.Value())
	} else {
		e.tagHelperSC = nil
	}
	e.tagBuilderCls, _ = resolveSnapshotOwner(mrb, "ActionView::Helpers::TagHelper::TagBuilder")
	e.rfpMod, _ = resolveSnapshotOwner(mrb, "ActionController::RequestForgeryProtection")
	e.i18nMod, _ = resolveSnapshotOwner(mrb, "I18n")
	if e.i18nMod != nil {
		e.i18nSC, _ = mrb.SingletonClass(e.i18nMod.Value())
	} else {
		e.i18nSC = nil
	}
	e.i18nBaseMod, _ = resolveSnapshotOwner(mrb, "I18n::Base")
	e.i18nConfigCls, _ = resolveSnapshotOwner(mrb, "I18n::Config")
	e.i18nSimpleMod, _ = resolveSnapshotOwner(mrb, "I18n::Backend::Simple::Implementation")
	e.i18nBackendBaseMod, _ = resolveSnapshotOwner(mrb, "I18n::Backend::Base")
	e.i18nSimpleCls, _ = resolveSnapshotOwner(mrb, "I18n::Backend::Simple")
	e.contentTypeHeaderCls, _ = resolveSnapshotOwner(mrb, "ActionDispatch::Response::ContentTypeHeader")
	e.inflectorMod, _ = resolveSnapshotOwner(mrb, "ActiveSupport::Inflector")
	if e.inflectorMod != nil {
		e.inflectorSC, _ = mrb.SingletonClass(e.inflectorMod.Value())
	} else {
		e.inflectorSC = nil
	}
	e.inflectionsCls, _ = resolveSnapshotOwner(mrb, "ActiveSupport::Inflector::Inflections")
	e.concurrentHashCls, _ = resolveSnapshotOwner(mrb, "Concurrent::Hash")
	e.safeBufSerial = 0
	e.erbUtilSerial = 0
	e.i18nSCSerial = 0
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
	e.strHtmlSafeNOK = methodReturnsConstBool(mh, false)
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
		e.safeBufOK, e.safeBufUnsafeIV = false, 0
		if methodReturnsSelf(mt) {
			if methodReturnsConstBool(ms, true) {
				e.safeBufOK = true
			} else if iv, ok := methodReturnsIvarNil(ms, e.symNilQ); ok {
				// Rails 7.1+: html_safe? is @html_unsafe.nil?
				e.safeBufOK, e.safeBufUnsafeIV = true, iv
			}
		}
	}
	return e.safeBufOK
}

// safeBufIsSafe reports whether v, a SafeBuffer, is html_safe? by the
// SafeBuffer#html_safe? checkSafeBuf recognized.
func (e *erbFastState) safeBufIsSafe(mrb *MrbState, v Value) bool {
	if !e.checkSafeBuf(mrb) {
		return false
	}
	if e.safeBufUnsafeIV == 0 {
		return true
	}
	t := mrb.basicIV(v.basic())
	if t.shape == nil {
		return true
	}
	u, ok := t.get(e.safeBufUnsafeIV)
	return !ok || u.IsNil()
}

// irepReturnsIvarNil recognizes a body that is only `@x.nil?` and
// returns @x's name.
func irepReturnsIvarNil(ir *Irep, nilQ MrbSym) (MrbSym, bool) {
	if ir == nil || len(ir.Reps) != 0 || len(ir.Catch) != 0 {
		return 0, false
	}
	ops, ok := rawInsns(ir)
	if !ok || len(ops) != 4 || ops[0].Op != OpENTER || ops[0].A != 0 ||
		ops[1].Op != OpGETIV || ops[2].Op != OpSEND0 || ops[3].Op != OpRETURN ||
		ops[1].A != ops[2].A || ops[2].A != ops[3].A ||
		int(ops[1].B) >= len(ir.Syms) || int(ops[2].B) >= len(ir.Syms) {
		return 0, false
	}
	if ir.Syms[ops[2].B] != nilQ {
		return 0, false
	}
	return ir.Syms[ops[1].B], true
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

// fallbackIdiom runs the Ruby method of a call a catalog entry
// (idioms.go) does not handle.
func fallbackIdiom(mrb *MrbState, cc *callCache, a int, recv Value) int {
	if idiomCounting {
		mrb.countIdiomFallback()
	}
	if cc.m.aot != nil && !cc.m.aot.needCtx {
		switch {
		case cc.argc == 0 && cc.m.aot.fn0 != nil:
			return invokeAot0(mrb, cc, a, recv)
		case cc.argc == 1 && cc.m.aot.fn1 != nil:
			return invokeAot1(mrb, cc, a, recv)
		case cc.argc == 2 && cc.m.aot.fn2 != nil:
			return invokeAot2(mrb, cc, a, recv)
		default:
			return invokeAot(mrb, cc, a, recv)
		}
	}
	if cc.m.Proc != nil && cc.m.Proc.irep != nil {
		return invokeIrep(mrb, cc, a, recv)
	}
	kind := sendNormal
	if cc.m.Vis != VisPublic {
		kind = sendSelf
	}
	return mrb.vmSendFrom(kind, a, cc.mid, uint16(cc.argc), false, nil, cc)
}

// fallbackIdiomKw is fallbackIdiom for a site with literal keywords.
func fallbackIdiomKw(mrb *MrbState, cc *callCache, a int) int {
	if idiomCounting {
		mrb.countIdiomFallback()
	}
	kind := sendNormal
	if cc.m.Vis != VisPublic {
		kind = sendSelf
	}
	return mrb.vmSendFrom(kind, a, cc.mid, uint16(cc.argc), false, nil, cc)
}

func erbRawBuffer(mrb *MrbState, recv Value) (*RString, bool) {
	t := mrb.basicIV(recv.basic())
	if t.shape == nil {
		return nil, false
	}
	raw, ok := t.get(mrb.erbFast.symRawBuffer)
	if !ok || raw.Type() != MrbTTString {
		return nil, false
	}
	rb := raw.basic()
	if rb.classID != classIDOf(mrb.stringClass) || rb.frozen || rb.flags&strEncodingMask != 0 {
		return nil, false
	}
	rawStr := mrb.str(raw)
	mrb.strEnsureUnshared(rawStr)
	// room for a short capture or tag body; a page's buffer doubles
	// (appendBytesSmart), so most output buffers, which stay small, do
	// not each hold 4 KB
	if rawStr.bufIdx == 0 && rawStr.slen == 0 {
		rawStr.bufIdx = mrb.allocStrBuf(make([]byte, 0, 512))
	} else if rawStr.bufIdx != 0 && len(mrb.strBufs[rawStr.bufIdx]) == 0 && cap(mrb.strBufs[rawStr.bufIdx]) < 512 {
		mrb.strBufs[rawStr.bufIdx] = make([]byte, 0, 512)
	}
	return rawStr, true
}

// The buffers a page's output outgrows, kept for the next pages: 16, 32 and
// 64 KB, erbSpareMax of each. Growing one page through them made a tenth of
// all the bytes a request allocates.
const (
	erbSpareMin = 16 << 10
	erbSpareMax = 4
)

type erbSpares [3][][]byte

// erbSpareClass is the index in erbSpares of buffers of capacity c, -1 for
// a capacity that is not kept.
func erbSpareClass(c int) int {
	switch c {
	case erbSpareMin:
		return 0
	case 2 * erbSpareMin:
		return 1
	case 4 * erbSpareMin:
		return 2
	}
	return -1
}

// erbRoom makes room for n more bytes in output buffer raw, which
// erbRawBuffer returned. The buffer it outgrows is free at once, unless
// another String or Go code shares it: compiled templates hold raw across
// calls (AotErbAppendDirect), in which it can become shared.
func (mrb *MrbState) erbRoom(raw *RString, n int) {
	if raw.bufIdx == 0 {
		need := int(raw.slen) + n
		if need <= strInlineCap || int(raw.slen) < 2048 {
			return
		}
	}
	old := mrb.strBufs[raw.bufIdx]
	need := len(old) + n
	if need <= cap(old) || len(old) < 2048 {
		return // enough, or small: append grows it
	}
	c := erbSpareMin
	for c < need {
		c *= 2
	}
	if c > 64<<10 && n >= erbSpareMin {
		// a finished page body going into its layout: only the end of the
		// layout follows, so an eighth more does, not up to twice the size
		c = min(c, (need+need/8+8191)&^8191)
	}
	var b []byte
	if i := erbSpareClass(c); i >= 0 && len(mrb.erbSpare[i]) > 0 {
		l := mrb.erbSpare[i]
		b = l[len(l)-1]
		mrb.erbSpare[i] = l[:len(l)-1]
	} else {
		b = make([]byte, 0, c)
	}
	mrb.strBufs[raw.bufIdx] = append(b, old...)
	raw.flags &^= strFlagSpan | strFlagCRMask
	if raw.flags&strFlagShared != 0 {
		raw.flags &^= strFlagShared // the new buffer is raw's alone
	} else if i := erbSpareClass(cap(old)); i >= 0 && len(mrb.erbSpare[i]) < erbSpareMax {
		mrb.erbSpare[i] = append(mrb.erbSpare[i], old[:0])
	}
}

// erbAppend appends src to output buffer raw. src may be a view of raw's
// own bytes: a buffer given up by erbRoom keeps its content until the next
// page grows into it.
func (mrb *MrbState) erbAppend(raw *RString, src []byte) {
	mrb.erbRoom(raw, len(src))
	if raw.bufIdx == 0 {
		mrb.strAppendBytes(raw, src)
		return
	}
	b := append(mrb.strBufs[raw.bufIdx], src...)
	mrb.strBufs[raw.bufIdx] = b
	raw.slen = uint32(len(b))
	raw.flags &^= strFlagSpan | strFlagCRMask
}

// methodReturnsConstBool reports whether m's body only returns want: its
// bytecode, or for a compiled method the shape the compiler recorded.
func methodReturnsConstBool(m Method, want bool) bool {
	if m.Proc != nil && m.Proc.irep != nil {
		return irepReturnsConstBool(m.Proc.irep, want)
	}
	if m.aot != nil {
		if want {
			return m.aot.body == AotBodyTrue
		}
		return m.aot.body == AotBodyFalse
	}
	return false
}

// methodReturnsSelf is methodReturnsConstBool for a body that only
// returns self.
func methodReturnsSelf(m Method) bool {
	if m.Proc != nil && m.Proc.irep != nil {
		return irepReturnsSelf(m.Proc.irep)
	}
	return m.aot != nil && m.aot.body == AotBodySelf
}

// methodReturnsIvarNil is irepReturnsIvarNil for a method, compiled or not.
func methodReturnsIvarNil(m Method, nilQ MrbSym) (MrbSym, bool) {
	if m.Proc != nil && m.Proc.irep != nil {
		return irepReturnsIvarNil(m.Proc.irep, nilQ)
	}
	if m.aot != nil && m.aot.body == AotBodyIvarNil {
		return m.aot.bodyIV, true
	}
	return 0, false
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

func (mrb *MrbState) erbSafeAppend(recv, arg Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.basic().classID != classIDOf(ef.outBufCls) || !ef.strConcatOK {
		return 0, false
	}
	raw, ok := erbRawBuffer(mrb, recv)
	if !ok {
		return 0, false
	}
	if arg.Type() != MrbTTString || strOdd(arg.str()) {
		return 0, false
	}
	mrb.erbAppend(raw, arg.str().bytes())
	return recv, true
}

func (mrb *MrbState) erbBufAppend(recv, arg Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.basic().classID != classIDOf(ef.outBufCls) || !ef.strConcatOK {
		return 0, false
	}
	raw, ok := erbRawBuffer(mrb, recv)
	if !ok {
		return 0, false
	}
	if arg.IsNil() {
		return recv, true
	}
	if arg.Type() != MrbTTString || strOdd(arg.str()) {
		return 0, false
	}
	acid := arg.basic().classID
	if acid == classIDOf(ef.safeBufCls) && ef.safeBufIsSafe(mrb, arg) {
		mrb.erbAppend(raw, arg.str().bytes())
		return recv, true
	}
	if acid == classIDOf(mrb.stringClass) && ef.strToSOK && ef.strHtmlSafeNOK && ef.checkErbUtil(mrb) {
		mrb.erbAppendHTMLEscaped(raw, arg.str().bytes())
		return recv, true
	}
	return 0, false
}

func (mrb *MrbState) erbSafeExprAppend(recv, arg Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.basic().classID != classIDOf(ef.outBufCls) || !ef.strConcatOK {
		return 0, false
	}
	raw, ok := erbRawBuffer(mrb, recv)
	if !ok {
		return 0, false
	}
	if arg.IsNil() {
		return recv, true
	}
	if arg.Type() == MrbTTString && !strOdd(arg.str()) {
		acid := arg.basic().classID
		if (acid == classIDOf(mrb.stringClass) && ef.strToSOK) || (acid == classIDOf(ef.safeBufCls) && ef.safeBufIsSafe(mrb, arg)) {
			mrb.erbAppend(raw, arg.str().bytes())
			return recv, true
		}
		return 0, false
	}
	if arg.Type() == MrbTTInteger && arg&1 == 1 && ef.checkIntToS(mrb) {
		mrb.strAppendInt(raw, arg.Int())
		return recv, true
	}
	return 0, false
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

func (mrb *MrbState) erbStrBlank(recv Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.checkString(mrb)
	if recv.Type() != MrbTTString || recv.basic().classID != classIDOf(mrb.stringClass) || StrBinary(recv) || !ef.strEmptyOK {
		return 0, false
	}
	blank, ok := isBlankBytesCheck(recv.str().bytes())
	if !ok {
		return 0, false
	}
	return BoolValue(blank), true
}

func isPrimitiveMapKey(v Value, strCls *RClass) bool {
	if v == 0 || v.IsSym() || v == trueValue || v == falseValue || (v.Type() == MrbTTInteger && v&1 == 1) {
		return true
	}
	return v.Type() == MrbTTString && v.basic().classID == classIDOf(strCls)
}

func (mrb *MrbState) erbConcurrentMapGet(recv, key Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.concurrentMapCls) {
		return 0, false
	}
	t := mrb.basicIV(b)
	if t.shape == nil {
		return 0, false
	}
	if db, ok := t.get(ef.symDefaultBlock); ok && !db.IsNil() {
		return 0, false
	}
	bv, ok := t.get(ef.symBackend)
	if !ok || bv.Type() != MrbTTHash {
		return 0, false
	}
	h := bv.hash()
	if h.classID != classIDOf(mrb.hashClass) || h.kind == hashMixed || h.defProcID != 0 {
		return 0, false
	}
	if !isPrimitiveMapKey(key, mrb.stringClass) {
		return 0, false
	}
	if v, found := h.get(mrb, key); found {
		return v, true
	}
	return h.ifnone, true
}

func (mrb *MrbState) erbConcurrentMapSet(recv, key, val Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.concurrentMapCls) {
		return 0, false
	}
	t := mrb.basicIV(b)
	if t.shape == nil {
		return 0, false
	}
	bv, ok := t.get(ef.symBackend)
	if !ok || bv.Type() != MrbTTHash {
		return 0, false
	}
	h := bv.hash()
	if h.classID != classIDOf(mrb.hashClass) || h.frozen {
		return 0, false
	}
	if !isPrimitiveMapKey(key, mrb.stringClass) {
		return 0, false
	}
	h.set(mrb, key, val)
	return val, true
}

// AotErbSafeAppendVal is the AOT fast path for ActionView::OutputBuffer#safe_append= / #safe_concat.
func (mrb *MrbState) AotErbSafeAppendVal(self, recv, arg Value, mid MrbSym, ic *AotIC) (Value, error) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.Type() == MrbTTObject && recv.basic().classID == classIDOf(ef.outBufCls) && ef.strConcatOK && arg.Type() == MrbTTString && !strOdd(arg.str()) {
		if raw, ok := erbRawBuffer(mrb, recv); ok {
			mrb.erbAppend(raw, arg.str().bytes())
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
			mrb.erbAppend(raw, lit.str().bytes())
			return recv, nil
		}
	}
	return mrb.AotCall1IC(self, recv, mid, mrb.StrNewBytes(lit.str().bytes()).Freeze(), false, ic)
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

// AppendString appends a Go string directly into s.
func (s *RString) AppendString(str string) {
	if len(str) == 0 {
		return
	}
	s.flags &^= strFlagSpan | strFlagCRMask
	if s.bufIdx != 0 {
		bufs := stateStrBufs[s.val>>52]
		b := bufs[s.bufIdx]
		if s.flags&strFlagShared != 0 {
			b = cloneBytes(b)
			s.flags &^= strFlagShared
		}
		b = appendStringSmart(b, str)
		bufs[s.bufIdx] = b
		s.slen = uint32(len(b))
		return
	}
	if int(s.slen)+len(str) <= strInlineCap {
		copy(s.inline[s.slen:], str)
		s.slen += uint32(len(str))
		return
	}
	stateMrbs[s.val>>52].strAppendString(s, str)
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
	if t.shape == nil {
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
	if raw.bufIdx == 0 && raw.slen == 0 {
		raw.bufIdx = mrb.allocStrBuf(make([]byte, 0, 4096))
	} else if raw.bufIdx != 0 && len(mrb.strBufs[raw.bufIdx]) == 0 && cap(mrb.strBufs[raw.bufIdx]) < 4096 {
		mrb.strBufs[raw.bufIdx] = make([]byte, 0, 4096)
	}
	return raw, outBuf
}

func (mrb *MrbState) erbAppendHTMLEscaped(raw *RString, src []byte) {
	if len(src) == 0 {
		return
	}
	if raw.bufIdx == 0 {
		if !bytes.ContainsAny(src, "&<>\"'") && int(raw.slen)+len(src) <= strInlineCap {
			copy(raw.inline[raw.slen:], src)
			raw.slen += uint32(len(src))
			raw.flags &^= strFlagSpan | strFlagCRMask
			return
		}
		b := mrb.takeStrBuf(int(raw.slen) + len(src))
		b = append(b, raw.inline[:raw.slen]...)
		appendHTMLEscaped(&b, src)
		raw.bufIdx = mrb.allocStrBuf(b)
		raw.slen = uint32(len(b))
		raw.flags &^= strFlagSpan | strFlagCRMask
		return
	}
	mrb.erbRoom(raw, len(src))
	b := mrb.strBufs[raw.bufIdx]
	appendHTMLEscaped(&b, src)
	mrb.strBufs[raw.bufIdx] = b
	raw.slen = uint32(len(b))
	raw.flags &^= strFlagSpan | strFlagCRMask
}

// AotErbAppendDirect appends arg directly to a hoisted ERB raw buffer when safe.
func (mrb *MrbState) AotErbAppendDirect(raw *RString, arg Value) bool {
	if raw == nil || raw.frozen {
		return false
	}
	if arg.IsNil() {
		return true
	}
	if arg.Type() != MrbTTString || strOdd(arg.str()) {
		return false
	}
	ef := &mrb.erbFast
	acid := arg.basic().classID
	if acid == classIDOf(ef.safeBufCls) && ef.safeBufIsSafe(mrb, arg) {
		mrb.erbAppend(raw, arg.str().bytes())
		return true
	}
	if acid == classIDOf(mrb.stringClass) && ef.strToSOK && ef.strHtmlSafeNOK && ef.checkErbUtil(mrb) {
		mrb.erbAppendHTMLEscaped(raw, arg.str().bytes())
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
			if arg.Type() == MrbTTString && !strOdd(arg.str()) {
				acid := arg.basic().classID
				if acid == classIDOf(ef.safeBufCls) && ef.safeBufIsSafe(mrb, arg) {
					mrb.erbAppend(raw, arg.str().bytes())
					return recv, nil
				}
				if acid == classIDOf(mrb.stringClass) && ef.strToSOK && ef.strHtmlSafeNOK && ef.checkErbUtil(mrb) {
					mrb.erbAppendHTMLEscaped(raw, arg.str().bytes())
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
			if arg.Type() == MrbTTString && !strOdd(arg.str()) {
				acid := arg.basic().classID
				if (acid == classIDOf(mrb.stringClass) && ef.strToSOK) || (acid == classIDOf(ef.safeBufCls) && ef.safeBufIsSafe(mrb, arg)) {
					mrb.erbAppend(raw, arg.str().bytes())
					return recv, nil
				}
			} else if arg.Type() == MrbTTInteger && arg&1 == 1 && ef.checkIntToS(mrb) {
				mrb.strAppendInt(raw, arg.Int())
				return recv, nil
			}
		}
	}
	return mrb.AotCall1IC(self, recv, ef.symSafeExprAppend, arg, false, ic)
}

func (mrb *MrbState) erbReqGetHeader(recv, key Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.adRequestCls) && b.classID != classIDOf(ef.rackRequestCls) {
		return 0, false
	}
	t := mrb.basicIV(b)
	if t.shape == nil {
		return 0, false
	}
	ev, ok := t.get(ef.symEnv)
	if !ok || ev.Type() != MrbTTHash {
		return 0, false
	}
	h := ev.hash()
	if h.classID != classIDOf(mrb.hashClass) || h.kind == hashMixed || h.defProcID != 0 {
		return 0, false
	}
	if !isPrimitiveMapKey(key, mrb.stringClass) {
		return 0, false
	}
	if v, found := h.get(mrb, key); found {
		return v, true
	}
	return h.ifnone, true
}

func isLowerASCIIBytes(b []byte) bool {
	for _, c := range b {
		if c >= 'A' && c <= 'Z' || c >= 0x80 {
			return false
		}
	}
	return true
}

func (mrb *MrbState) erbRackHeadersGet(recv, key Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if recv.Type() != MrbTTHash || recv.basic().classID != classIDOf(ef.rackHeadersCls) {
		return 0, false
	}
	h := recv.hash()
	if h.kind == hashMixed || h.defProcID != 0 {
		return 0, false
	}
	if key.Type() != MrbTTString || key.basic().classID != classIDOf(mrb.stringClass) {
		return 0, false
	}
	kb := key.str().bytes()
	if isLowerASCIIBytes(kb) {
		if v, found := h.get(mrb, key); found {
			return v, true
		}
		return h.ifnone, true
	}
	for _, c := range kb {
		if c >= 0x80 {
			return 0, false
		}
	}
	if h.kind == hashEmpty {
		return h.ifnone, true
	}
	if h.kind != hashStrs {
		return 0, false
	}
	var lbuf [64]byte
	var lc []byte
	if len(kb) <= len(lbuf) {
		lc = lbuf[:len(kb)]
	} else {
		lc = make([]byte, len(kb))
	}
	for i, c := range kb {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		lc[i] = c
	}
	if v, found := h.getStrBytes(lc); found {
		return v, true
	}
	return h.ifnone, true
}

func (mrb *MrbState) erbReqSetHeader(recv, key, val Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.adRequestCls) {
		return 0, false
	}
	t := mrb.basicIV(b)
	if t.shape == nil {
		return 0, false
	}
	ev, ok := t.get(ef.symEnv)
	if !ok || ev.Type() != MrbTTHash {
		return 0, false
	}
	h := ev.hash()
	if h.classID != classIDOf(mrb.hashClass) || h.kind == hashMixed || h.frozen {
		return 0, false
	}
	if !isPrimitiveMapKey(key, mrb.stringClass) {
		return 0, false
	}
	h.set(mrb, key, val)
	return val, true
}

func (mrb *MrbState) erbReqFetchHeader(recv, key Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.adRequestCls) {
		return 0, false
	}
	t := mrb.basicIV(b)
	if t.shape == nil {
		return 0, false
	}
	ev, ok := t.get(ef.symEnv)
	if !ok || ev.Type() != MrbTTHash {
		return 0, false
	}
	h := ev.hash()
	if h.classID != classIDOf(mrb.hashClass) || h.kind == hashMixed || h.defProcID != 0 {
		return 0, false
	}
	if !isPrimitiveMapKey(key, mrb.stringClass) {
		return 0, false
	}
	if v, found := h.get(mrb, key); found {
		return v, true
	}
	return 0, false
}

func (mrb *MrbState) erbRackHeadersSet(recv, key, val Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if recv.Type() != MrbTTHash || recv.basic().classID != classIDOf(ef.rackHeadersCls) {
		return 0, false
	}
	h := recv.hash()
	if h.kind == hashMixed || h.frozen {
		return 0, false
	}
	if key.Type() != MrbTTString || key.basic().classID != classIDOf(mrb.stringClass) {
		return 0, false
	}
	kb := key.str().bytes()
	for _, c := range kb {
		if c >= 0x80 {
			return 0, false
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
		key = mrb.StrNewOwned(lc)
	}
	h.set(mrb, key, val)
	return val, true
}

func (mrb *MrbState) erbRackHeadersDowncaseKey(recv, key Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if recv.Type() != MrbTTHash || recv.basic().classID != classIDOf(ef.rackHeadersCls) {
		return 0, false
	}
	if key.Type() != MrbTTString || key.basic().classID != classIDOf(mrb.stringClass) {
		return 0, false
	}
	kb := key.str().bytes()
	for _, c := range kb {
		if c >= 0x80 {
			return 0, false
		}
	}
	if isLowerASCIIBytes(kb) {
		return key, true
	}
	lc := make([]byte, len(kb))
	for i, c := range kb {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		lc[i] = c
	}
	return mrb.StrNewOwned(lc), true
}

func (mrb *MrbState) erbStrPresent(recv Value) (Value, bool) {
	if recv.Type() != MrbTTString || recv.basic().classID != classIDOf(mrb.stringClass) || StrBinary(recv) {
		return 0, false
	}
	blank, ok := isBlankBytesCheck(recv.str().bytes())
	if !ok {
		return 0, false
	}
	return BoolValue(!blank), true
}

func (mrb *MrbState) erbStrHtmlSafe(recv Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if recv.Type() != MrbTTString || recv.basic().classID != classIDOf(mrb.stringClass) || ef.safeBufCls == nil || !ef.checkSafeBuf(mrb) {
		return 0, false
	}
	// the SafeBuffer shares the String's bytes until either is written
	// (strFlagShared, as String#initialize_copy): the receiver is most often
	// a fresh interpolation that is dropped right after
	rs := mrb.str(recv)
	sb := mrb.allocStr()
	if rs.bufIdx == 0 {
		copy(sb.inline[:], rs.inline[:rs.slen])
		sb.slen = rs.slen
	} else {
		rb := mrb.strBufs[rs.bufIdx]
		sb.bufIdx = mrb.allocStrBuf(rb[:len(rb):len(rb)])
		sb.slen = uint32(len(rb))
		sb.flags |= strFlagShared
		rs.flags |= strFlagShared
	}
	sb.setClass(ef.safeBufCls)
	sb.flags |= rs.flags & strEncodingMask
	return sb.val, true
}

func (mrb *MrbState) erbUnwrappedEscape(arg Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if arg.Type() != MrbTTString || strOdd(arg.str()) {
		return 0, false
	}
	acid := arg.basic().classID
	if acid == classIDOf(ef.safeBufCls) && ef.safeBufIsSafe(mrb, arg) {
		return arg, true
	}
	if acid != classIDOf(mrb.stringClass) || !ef.strToSOK || !ef.strHtmlSafeNOK {
		return 0, false
	}
	src := arg.str().bytes()
	var out []byte
	appendHTMLEscaped(&out, src)
	if len(out) == len(src) {
		return arg, true
	}
	sv := mrb.StrNewOwned(out)
	sv.str().flags |= arg.str().flags & strEncodingMask
	return sv, true
}

func (mrb *MrbState) erbXmlNameEscape(arg Value) (Value, bool) {
	if arg.Type() != MrbTTString || arg.basic().classID != classIDOf(mrb.stringClass) {
		return 0, false
	}
	for _, c := range arg.str().bytes() {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == ':' || c == '.' {
			continue
		}
		return 0, false
	}
	return arg, true
}

func (mrb *MrbState) erbI18nProxyOwnedBy(recv, arg Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.i18nProxyCls) {
		return 0, false
	}
	t := mrb.basicIV(b)
	if t.shape == nil {
		return BoolValue(arg.IsNil()), true
	}
	owner, ok := t.get(ef.symOwner)
	if !ok {
		return BoolValue(arg.IsNil()), true
	}
	return BoolValue(owner.Identical(arg)), true
}

func (mrb *MrbState) erbTagOptions(options, escape Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	var buf []byte
	if !appendTagOptions(mrb, &buf, options, escape.Truthy(), ef.safeBufCls) {
		return 0, false
	}
	if len(buf) == 0 {
		return nilValue, true
	}
	return mrb.StrNewOwned(buf), true
}

func (mrb *MrbState) erbTagOption(key, val, escape Value) (Value, bool) {
	keyBytes, ok := tagNameBytes(mrb, key)
	if !ok {
		return 0, false
	}
	ef := &mrb.erbFast
	ef.refresh(mrb)
	var buf []byte
	if !appendSingleTagOption(mrb, &buf, keyBytes, val, escape.Truthy(), ef.safeBufCls) {
		return 0, false
	}
	return mrb.StrNewOwned(buf), true
}

func (mrb *MrbState) erbContentTagString(name, content, options, escapeVal Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if ef.safeBufCls == nil || !ef.checkSafeBuf(mrb) {
		return 0, false
	}
	nameBytes, ok := tagNameBytes(mrb, name)
	if !ok {
		return 0, false
	}
	escape := escapeVal.Truthy()
	buf := make([]byte, 0, 64)
	buf = append(buf, '<')
	buf = append(buf, nameBytes...)
	if !options.IsNil() {
		if !appendTagOptions(mrb, &buf, options, escape, ef.safeBufCls) {
			return 0, false
		}
	}
	buf = append(buf, '>')
	if len(nameBytes) == 8 && string(nameBytes) == "textarea" {
		buf = append(buf, '\n')
	}
	if !content.IsNil() {
		switch content.Type() {
		case MrbTTString:
			ccls := mrb.basicClass(content.basic())
			src := content.str().bytes()
			if strOdd(content.str()) {
				return 0, false
			}
			if ccls == ef.safeBufCls {
				if escape && !ef.safeBufIsSafe(mrb, content) {
					return 0, false // changed since html_safe: Ruby escapes it
				}
				buf = append(buf, src...)
			} else if ccls == mrb.stringClass {
				if escape && len(src) > 0 {
					appendHTMLEscaped(&buf, src)
				} else {
					buf = append(buf, src...)
				}
			} else {
				return 0, false
			}
		case MrbTTSymbol:
			src := []byte(mrb.Name(content.Sym()))
			if escape {
				appendHTMLEscaped(&buf, src)
			} else {
				buf = append(buf, src...)
			}
		case MrbTTInteger:
			if content&1 == 0 {
				return 0, false
			}
			buf = strconv.AppendInt(buf, content.Int(), 10)
		default:
			return 0, false
		}
	}
	buf = append(buf, '<', '/')
	buf = append(buf, nameBytes...)
	buf = append(buf, '>')
	res := mrb.StrNewOwned(buf)
	res.basic().setClass(ef.safeBufCls)
	return res, true
}

func (mrb *MrbState) erbSelfClosingTagString(args []Value) (Value, bool) {
	if len(args) < 2 || len(args) > 4 {
		return 0, false
	}
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if ef.safeBufCls == nil || !ef.checkSafeBuf(mrb) {
		return 0, false
	}
	nameBytes, ok := tagNameBytes(mrb, args[0])
	if !ok {
		return 0, false
	}
	escape := true
	if len(args) >= 3 {
		escape = args[2].Truthy()
	}
	suffix := []byte(" />")
	if len(args) == 4 {
		s, ok := tagNameBytes(mrb, args[3])
		if !ok {
			return 0, false
		}
		suffix = s
	}
	buf := make([]byte, 0, 64)
	buf = append(buf, '<')
	buf = append(buf, nameBytes...)
	if !args[1].IsNil() {
		if !appendTagOptions(mrb, &buf, args[1], escape, ef.safeBufCls) {
			return 0, false
		}
	}
	buf = append(buf, suffix...)
	res := mrb.StrNewOwned(buf)
	res.basic().setClass(ef.safeBufCls)
	return res, true
}

func (mrb *MrbState) erbEnsureValidHtml5TagName(arg Value) (Value, bool) {
	nameBytes, ok := tagNameBytes(mrb, arg)
	if !ok || len(nameBytes) == 0 {
		return 0, false
	}
	c0 := nameBytes[0]
	if !((c0 >= 'a' && c0 <= 'z') || (c0 >= 'A' && c0 <= 'Z')) {
		return 0, false
	}
	for _, c := range nameBytes[1:] {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-') {
			return 0, false
		}
	}
	return nilValue, true
}

func (mrb *MrbState) erbXorByteStrings(s1, s2 Value) (Value, bool) {
	if s1.Type() != MrbTTString || s2.Type() != MrbTTString ||
		s1.basic().classID != classIDOf(mrb.stringClass) || s2.basic().classID != classIDOf(mrb.stringClass) {
		return 0, false
	}
	b1, b2 := s1.str().bytes(), s2.str().bytes()
	if len(b1) > len(b2) {
		return 0, false
	}
	out := make([]byte, len(b2))
	copy(out, b2)
	for i, v := range b1 {
		out[i] ^= v
	}
	res := mrb.StrNewBytes(out)
	res.str().flags |= s2.str().flags & strFlagBinary
	return res, true
}

func (e *erbFastState) checkI18nNorm(mrb *MrbState) bool {
	if e.i18nSC == nil || e.i18nBaseMod == nil {
		return false
	}
	if e.i18nSCSerial != e.i18nSC.serial {
		e.i18nSCSerial = e.i18nSC.serial
		_, ok1 := mrb.FindMethod(e.i18nSC, e.symNormalizeKeys)
		_, ok2 := mrb.FindMethod(e.i18nSC, e.symNormalizeKey)
		e.i18nNormOK = realOwner(ok1) == e.i18nBaseMod && realOwner(ok2) == e.i18nBaseMod
	}
	return e.i18nNormOK
}

func (e *erbFastState) i18nDefaultSepDot(mrb *MrbState) bool {
	if e.i18nConfigCls == nil {
		return false
	}
	if v, ok := e.i18nConfigCls.iv.get(e.symCVarDefaultSeparator); ok && !v.IsNil() {
		if v.Type() != MrbTTString || string(v.str().bytes()) != "." {
			return false
		}
	}
	return true
}

func (mrb *MrbState) erbI18nConfig() (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	f := mrb.c.fib
	if f == nil || !f.storage.IsHash() {
		return 0, false
	}
	cur, ok := f.storage.hash().get(mrb, SymbolValue(ef.symI18nConfig))
	if !ok || cur.IsNil() || cur.Immediate() {
		return 0, false
	}
	cid := cur.basic().classID
	if cid == classIDOf(ef.i18nConfigCls) || cid == classIDOf(ef.i18nProxyCls) {
		t := mrb.basicIV(cur.basic())
		if t.shape == nil {
			return 0, false
		}
		owner, ok := t.get(ef.symOwner)
		if ok && owner.Identical(objValue(&f.RBasic)) {
			return cur, true
		}
		return 0, false
	}
	return 0, false
}

func erbParseI18nInt(s string) (int64, bool) {
	i := 0
	if s[0] == '-' || s[0] == '+' {
		i = 1
		if len(s) == 1 {
			return 0, false
		}
	}
	if s[i] == '0' {
		if len(s) == i+1 {
			return 0, true
		}
		return 0, false
	}
	if s[i] < '1' || s[i] > '9' {
		return 0, false
	}
	for j := i + 1; j < len(s); j++ {
		if s[j] < '0' || s[j] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func erbNormalizeKeyPart(mrb *MrbState, k string) (Value, bool) {
	if k == "true" {
		return trueValue, true
	}
	if k == "false" {
		return falseValue, true
	}
	if n, ok := erbParseI18nInt(k); ok {
		if !fitsFixnum(n) {
			return 0, false
		}
		return IntValue(n), true
	}
	return SymbolValue(mrb.Intern(k)), true
}

func erbAppendNormalizedKey(mrb *MrbState, dst []Value, key Value, sep string) ([]Value, bool) {
	if key.IsNil() {
		return dst, true
	}
	if key.Type() == MrbTTArray && key.basic().classID == classIDOf(mrb.arrayClass) {
		for _, elem := range key.ary().slice() {
			var ok bool
			dst, ok = erbAppendNormalizedKey(mrb, dst, elem, sep)
			if !ok {
				return nil, false
			}
		}
		return dst, true
	}
	var s string
	if key.IsSym() {
		s = mrb.Name(key.Sym())
	} else if key.Type() == MrbTTString && key.basic().classID == classIDOf(mrb.stringClass) {
		s = string(key.str().bytes())
	} else {
		return nil, false
	}
	if s == "" {
		return dst, true
	}
	for {
		idx := strings.Index(s, sep)
		var part string
		if idx < 0 {
			part = s
		} else {
			part = s[:idx]
		}
		if part != "" {
			v, ok := erbNormalizeKeyPart(mrb, part)
			if !ok {
				return nil, false
			}
			dst = append(dst, v)
		}
		if idx < 0 {
			break
		}
		s = s[idx+len(sep):]
		if s == "" {
			break
		}
	}
	return dst, true
}

func (mrb *MrbState) erbI18nNormalizeKey(key, sepVal Value) (Value, bool) {
	if sepVal.Type() != MrbTTString || sepVal.basic().classID != classIDOf(mrb.stringClass) || len(sepVal.str().bytes()) == 0 {
		return 0, false
	}
	var ck i18nNormKey
	cacheable := false
	switch {
	case key.IsSym():
		ck, cacheable = i18nNormKey{sep: string(sepVal.str().bytes()), sym: key.Sym()}, true
	case key.Type() == MrbTTString && key.basic().classID == classIDOf(mrb.stringClass):
		ck, cacheable = i18nNormKey{sep: string(sepVal.str().bytes()), str: string(key.str().bytes()), isStr: true}, true
	}
	ef := &mrb.erbFast
	if cacheable {
		if v, ok := ef.i18nNormKeys[ck]; ok {
			return v, true
		}
	}
	sep := string(sepVal.str().bytes())
	var buf [8]Value
	out, ok := erbAppendNormalizedKey(mrb, buf[:0], key, sep)
	if !ok {
		return 0, false
	}
	res := make([]Value, len(out))
	copy(res, out)
	v := mrb.aryValue(res)
	if cacheable && len(ef.i18nNormKeys) < i18nNormKeysMax {
		if ef.i18nNormKeys == nil {
			ef.i18nNormKeys = make(map[i18nNormKey]Value)
		}
		mrb.GCRegister(v)
		ef.i18nNormKeys[ck] = v
	}
	return v, true
}

// i18nNormKey is a key of erbFastState.i18nNormKeys: a Symbol key, or a
// String key by its text (as Hash#[] finds it), with its separator.
type i18nNormKey struct {
	sep   string
	sym   MrbSym
	str   string
	isStr bool
}

const i18nNormKeysMax = 8192

func (mrb *MrbState) erbI18nNormalizeKeys(args []Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if !ef.checkI18nNorm(mrb) {
		return 0, false
	}
	sep := "."
	if len(args) == 4 && !args[3].IsNil() {
		sv := args[3]
		if sv.Type() != MrbTTString || sv.basic().classID != classIDOf(mrb.stringClass) || len(sv.str().bytes()) == 0 {
			return 0, false
		}
		sep = string(sv.str().bytes())
	} else if !ef.i18nDefaultSepDot(mrb) {
		return 0, false
	}
	var buf [12]Value
	out, ok := erbAppendNormalizedKey(mrb, buf[:0], args[0], sep)
	if !ok {
		return 0, false
	}
	out, ok = erbAppendNormalizedKey(mrb, out, args[2], sep)
	if !ok {
		return 0, false
	}
	out, ok = erbAppendNormalizedKey(mrb, out, args[1], sep)
	if !ok {
		return 0, false
	}
	res := make([]Value, len(out))
	copy(res, out)
	return mrb.aryValue(res), true
}

func (mrb *MrbState) erbI18nSimpleLookup(recv Value, args []Value) (Value, bool) {
	if len(args) < 2 || len(args) > 4 || recv.Immediate() {
		return 0, false
	}
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if !ef.checkI18nNorm(mrb) {
		return 0, false
	}
	t := mrb.basicIV(recv.basic())
	if t.shape == nil {
		return 0, false
	}
	inited, ok := t.get(ef.symInitialized)
	if !ok || !inited.Truthy() {
		return 0, false
	}
	cur, ok := t.get(ef.symTranslations)
	if !ok || cur.Type() != MrbTTHash {
		return 0, false
	}
	sep := "."
	hasSep := false
	if len(args) == 4 {
		opts := args[3]
		if opts.Type() != MrbTTHash || opts.basic().classID != classIDOf(mrb.hashClass) || opts.hash().kind == hashMixed || opts.hash().defProcID != 0 {
			return 0, false
		}
		if sv, found := opts.hash().get(mrb, SymbolValue(ef.symSeparator)); found && !sv.IsNil() {
			if sv.Type() != MrbTTString || sv.basic().classID != classIDOf(mrb.stringClass) || len(sv.str().bytes()) == 0 {
				return 0, false
			}
			sep = string(sv.str().bytes())
			hasSep = true
		}
	}
	if !hasSep && !ef.i18nDefaultSepDot(mrb) {
		return 0, false
	}
	var scope Value
	if len(args) >= 3 {
		scope = args[2]
	}
	var buf [16]Value
	keys, ok := erbAppendNormalizedKey(mrb, buf[:0], args[0], sep)
	if !ok {
		return 0, false
	}
	keys, ok = erbAppendNormalizedKey(mrb, keys, scope, sep)
	if !ok {
		return 0, false
	}
	keys, ok = erbAppendNormalizedKey(mrb, keys, args[1], sep)
	if !ok {
		return 0, false
	}
	return mrb.i18nWalk(cur, keys)
}

// i18nWalk is the inject of Simple::Implementation#lookup from cur on;
// false at a Symbol, which Ruby resolves, or a Hash that is not plain.
func (mrb *MrbState) i18nWalk(cur Value, keys []Value) (Value, bool) {
	ef := &mrb.erbFast
	for _, k := range keys {
		if cur.Type() != MrbTTHash {
			return nilValue, true
		}
		curCID := cur.basic().classID
		if (curCID != classIDOf(mrb.hashClass) && (ef.concurrentHashCls == nil || curCID != classIDOf(ef.concurrentHashCls))) || cur.hash().kind == hashMixed {
			return 0, false
		}
		h := cur.hash()
		v, found := h.get(mrb, k)
		if !found {
			if k.IsSym() {
				return nilValue, true
			}
			var symK Value
			switch {
			case k == trueValue:
				symK = SymbolValue(mrb.Intern("true"))
			case k == falseValue:
				symK = SymbolValue(mrb.Intern("false"))
			case k.IsInt():
				symK = SymbolValue(mrb.Intern(strconv.FormatInt(k.Int(), 10)))
			default:
				return 0, false
			}
			v, found = h.get(mrb, symK)
			if !found {
				return nilValue, true
			}
		}
		if v.IsSym() {
			return 0, false
		}
		cur = v
	}
	return cur, true
}

func (e *erbFastState) isI18nReservedKey(sym MrbSym) bool {
	switch sym {
	case e.symScope, e.symDefault, e.symSeparator, e.symThrow, e.symRaise,
		e.symFallback, e.symFallbackInProgress, e.symFallbackOrigLocale,
		e.symResolve, e.symDeepInterp, e.symSkipInterp,
		e.symObject, e.symFormat, e.symCascade:
		return true
	}
	return false
}

func (mrb *MrbState) erbI18nBackendTranslate(recv Value, args []Value) (Value, bool) {
	if (len(args) != 2 && len(args) != 3) || recv.Immediate() {
		return 0, false
	}
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if ef.i18nSimpleCls == nil || ef.i18nSimpleMod == nil || recv.basic().classID != classIDOf(ef.i18nSimpleCls) {
		return 0, false
	}
	_, lookupOwner := mrb.FindMethod(ef.i18nSimpleCls, ef.symLookup)
	if realOwner(lookupOwner) != ef.i18nSimpleMod {
		return 0, false
	}
	locale, key := args[0], args[1]
	if locale.IsNil() || key.IsNil() {
		return 0, false
	}
	if locale.IsSym() {
		if len(mrb.Name(locale.Sym())) == 0 {
			return 0, false
		}
	} else if locale.Type() == MrbTTString && locale.basic().classID == classIDOf(mrb.stringClass) {
		if len(locale.str().bytes()) == 0 {
			return 0, false
		}
	} else {
		return 0, false
	}
	if key.IsSym() {
		if len(mrb.Name(key.Sym())) == 0 {
			return 0, false
		}
	} else if key.Type() == MrbTTString && key.basic().classID == classIDOf(mrb.stringClass) {
		if len(key.str().bytes()) == 0 {
			return 0, false
		}
	} else {
		return 0, false
	}
	var scope Value
	var lookupArgsBuf [4]Value
	var lookupArgs []Value
	if len(args) == 3 {
		opts := args[2]
		if opts.Type() != MrbTTHash || opts.basic().classID != classIDOf(mrb.hashClass) || opts.hash().kind == hashMixed || opts.hash().defProcID != 0 {
			return 0, false
		}
		oh := opts.hash()
		ohents := mrb.hashEntries(oh)
		for i := range ohents {
			k := ohents[i].k
			if k.IsUndef() {
				continue
			}
			if !k.IsSym() || !ef.isI18nReservedKey(k.Sym()) {
				return 0, false
			}
		}
		if sv, found := oh.get(mrb, SymbolValue(ef.symScope)); found {
			scope = sv
		}
		lookupArgsBuf[0], lookupArgsBuf[1], lookupArgsBuf[2], lookupArgsBuf[3] = locale, key, scope, opts
		lookupArgs = lookupArgsBuf[:4]
	} else {
		lookupArgsBuf[0], lookupArgsBuf[1] = locale, key
		lookupArgs = lookupArgsBuf[:2]
	}
	entry, ok := mrb.erbI18nSimpleLookup(recv, lookupArgs)
	if !ok || entry.IsNil() || entry.Type() != MrbTTString || entry.basic().classID != classIDOf(mrb.stringClass) {
		return 0, false
	}
	sb := entry.str().bytes()
	if bytes.Contains(sb, []byte("%{")) {
		return 0, false
	}
	res := mrb.StrNewBytes(sb)
	res.str().flags |= entry.str().flags & strEncodingMask
	return res, true
}

func (mrb *MrbState) erbHashStringifyKeys(recv Value) (Value, bool) {
	if recv.Type() != MrbTTHash || recv.basic().classID != classIDOf(mrb.hashClass) {
		return 0, false
	}
	h := recv.hash()
	if h.kind != hashSyms && h.kind != hashStrs && h.kind != hashEmpty {
		return 0, false
	}
	nh := newHashCap(mrb, int(h.nlive))
	hents := mrb.hashEntries(h)
	for i := range hents {
		e := &hents[i]
		if e.k.IsUndef() {
			continue
		}
		var nk Value
		if e.k.IsSym() {
			nk = mrb.fstring(mrb.Name(e.k.Sym()))
		} else if e.k.Type() == MrbTTString && e.k.basic().classID == classIDOf(mrb.stringClass) {
			nk = e.k
		} else {
			return 0, false
		}
		nh.set(mrb, nk, e.v)
	}
	return nh.Value(), true
}

func (mrb *MrbState) erbHashSymbolizeKeys(recv Value) (Value, bool) {
	if recv.Type() != MrbTTHash || recv.basic().classID != classIDOf(mrb.hashClass) {
		return 0, false
	}
	h := recv.hash()
	if h.kind != hashSyms && h.kind != hashStrs && h.kind != hashEmpty {
		return 0, false
	}
	nh := newHashCap(mrb, int(h.nlive))
	hents := mrb.hashEntries(h)
	for i := range hents {
		e := &hents[i]
		if e.k.IsUndef() {
			continue
		}
		var nk Value
		if e.k.IsSym() {
			nk = e.k
		} else if e.k.Type() == MrbTTString && e.k.basic().classID == classIDOf(mrb.stringClass) {
			nk = SymbolValue(mrb.Intern(string(e.k.str().bytes())))
		} else {
			return 0, false
		}
		nh.set(mrb, nk, e.v)
	}
	return nh.Value(), true
}

func (mrb *MrbState) erbParseContentType(ct Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if ef.contentTypeHeaderCls == nil || ef.adResponseCls == nil {
		return 0, false
	}
	if ct.IsNil() {
		if nc, ok := ef.adResponseCls.iv.get(ef.symNullContentTypeHeader); ok && !nc.IsNil() {
			return nc, true
		}
		return 0, false
	}
	if ct.Type() != MrbTTString || ct.basic().classID != classIDOf(mrb.stringClass) {
		return 0, false
	}
	b := ct.str().bytes()
	if len(b) == 0 {
		return 0, false
	}
	semi := -1
	for i, c := range b {
		if c >= 0x80 {
			return 0, false
		}
		if c == ';' {
			if semi >= 0 {
				return 0, false
			}
			semi = i
		}
	}
	var mime, charset string
	if semi < 0 {
		for _, c := range b {
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
				return 0, false
			}
		}
		mime = string(b)
	} else {
		left := strings.TrimRight(string(b[:semi]), " \t")
		if len(left) == 0 {
			return 0, false
		}
		for i := 0; i < len(left); i++ {
			c := left[i]
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
				return 0, false
			}
		}
		right := strings.TrimLeft(string(b[semi+1:]), " \t")
		if !strings.HasPrefix(right, "charset=") {
			return 0, false
		}
		cs := right[len("charset="):]
		if len(cs) == 0 {
			return 0, false
		}
		for i := 0; i < len(cs); i++ {
			c := cs[i]
			if c == '"' || c == ' ' || c == '\t' || c == '\r' || c == '\n' {
				return 0, false
			}
		}
		mime = left
		charset = cs
	}
	obj := mrb.allocObject(ef.contentTypeHeaderCls)
	_ = mrb.IVSet(obj, ef.symMimeType, mrb.StrNew(mime))
	if charset != "" {
		_ = mrb.IVSet(obj, ef.symCharset, mrb.StrNew(charset))
	} else {
		_ = mrb.IVSet(obj, ef.symCharset, nilValue)
	}
	return obj, true
}

func (mrb *MrbState) erbCamelize(term, upper Value) (Value, bool) {
	if !upper.Truthy() || upper.Identical(SymbolValue(mrb.erbFast.symLower)) {
		return 0, false
	}
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if ef.inflectionsCls == nil {
		return 0, false
	}
	instHash, ok := ef.inflectionsCls.iv.get(ef.symAtInstances)
	if !ok || instHash.Type() != MrbTTHash {
		return 0, false
	}
	inst, ok := instHash.hash().get(mrb, SymbolValue(ef.symEn))
	if !ok || inst.Immediate() {
		return 0, false
	}
	t := mrb.basicIV(inst.basic())
	if t.shape == nil {
		return 0, false
	}
	acronymsVal, ok := t.get(ef.symAtAcronyms)
	if !ok || acronymsVal.Type() != MrbTTHash || acronymsVal.hash().classID != classIDOf(mrb.hashClass) {
		return 0, false
	}
	acronyms := acronymsVal.hash()
	if acronyms.kind != hashStrs && acronyms.kind != hashEmpty {
		return 0, false
	}
	var src []byte
	if term.IsSym() {
		src = []byte(mrb.Name(term.Sym()))
	} else if term.Type() == MrbTTString && term.basic().classID == classIDOf(mrb.stringClass) {
		src = term.str().bytes()
	} else {
		return 0, false
	}
	for _, c := range src {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '/' {
			continue
		}
		return 0, false
	}
	out := make([]byte, 0, len(src)+4)
	appendSeg := func(seg []byte) bool {
		if acronyms.kind == hashStrs {
			if av, found := acronyms.getStrBytes(seg); found {
				if av.Type() != MrbTTString {
					return false
				}
				out = append(out, av.str().bytes()...)
				return true
			}
		}
		if len(seg) > 0 {
			c0 := seg[0]
			if c0 >= 'a' && c0 <= 'z' {
				c0 -= 'a' - 'A'
			}
			out = append(out, c0)
			out = append(out, seg[1:]...)
		}
		return true
	}
	i := 0
	for i < len(src) && src[i] != '_' && src[i] != '/' {
		i++
	}
	if !appendSeg(src[:i]) {
		return 0, false
	}
	for i < len(src) {
		delim := src[i]
		i++
		if delim == '/' {
			out = append(out, ':', ':')
		}
		start := i
		for i < len(src) && src[i] != '_' && src[i] != '/' {
			i++
		}
		if !appendSeg(src[start:i]) {
			return 0, false
		}
	}
	return mrb.StrNewBytes(out), true
}
