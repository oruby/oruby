package pure

import (
	"bytes"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type erbFastState struct {
	// pickMids: the method names pickErbAotKind can answer for
	pickMids map[MrbSym]struct{}
	// pickBits is pickMids as a bitset by symbol, which aotEntry.fill
	// reads before it calls pickErbAotKind
	pickBits    []uint64
	init        bool
	constSerial uint32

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

	symRawBuffer               MrbSym
	symSafeAppend              MrbSym
	symSafeConcat              MrbSym
	symAppend                  MrbSym
	symConcat                  MrbSym
	symLShift                  MrbSym
	symSafeExprAppend          MrbSym
	symHtmlSafeQ               MrbSym
	symToS                     MrbSym
	symEmptyQ                  MrbSym
	symBlankQ                  MrbSym
	symPresentQ                MrbSym
	symBlankRe                 MrbSym
	symUnwrappedEsc            MrbSym
	symBackend                 MrbSym
	symDefaultBlock            MrbSym
	symAref                    MrbSym
	symGet                     MrbSym
	symAset                    MrbSym
	symPut                     MrbSym
	symEnv                     MrbSym
	symHeaders                 MrbSym
	symGetHeader               MrbSym
	symSetHeader               MrbSym
	symFetchHeader             MrbSym
	symDowncaseKey             MrbSym
	symHtmlSafe                MrbSym
	symHtmlEscape              MrbSym
	symXmlNameEsc              MrbSym
	symOwnedByQ                MrbSym
	symLookupContext           MrbSym
	symTagOptions              MrbSym
	symTagOption               MrbSym
	symContentTagString        MrbSym
	symSelfClosingTagString    MrbSym
	symEnsureValidHtml5TagName MrbSym
	symXorByteStrings          MrbSym
	symConfig                  MrbSym
	symI18nConfig              MrbSym
	symOwner                   MrbSym
	symNormalizeKey            MrbSym
	symNormalizeKeys           MrbSym
	symLookup                  MrbSym
	symCVarDefaultSeparator    MrbSym
	symInitialized             MrbSym
	symTranslations            MrbSym
	symSeparator               MrbSym
	symTranslate               MrbSym
	symScope                   MrbSym
	symDefault                 MrbSym
	symCount                   MrbSym
	symThrow                   MrbSym
	symRaise                   MrbSym
	symFallback                MrbSym
	symFallbackInProgress      MrbSym
	symFallbackOrigLocale      MrbSym
	symResolve                 MrbSym
	symDeepInterp              MrbSym
	symSkipInterp              MrbSym
	symObject                  MrbSym
	symFormat                  MrbSym
	symCascade                 MrbSym
	symStringifyKeys           MrbSym
	symSymbolizeKeys           MrbSym
	symToOptions               MrbSym
	symParseContentType        MrbSym
	symMimeType                MrbSym
	symCharset                 MrbSym
	symNullContentTypeHeader   MrbSym
	symCamelize                MrbSym
	symLower                   MrbSym
	symAtAcronyms              MrbSym
	symAtInstances             MrbSym
	symEn                      MrbSym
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
		e.symNilQ = mrb.Intern("nil?")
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
		e.symTagOptions = mrb.Intern("tag_options")
		e.symTagOption = mrb.Intern("tag_option")
		e.symContentTagString = mrb.Intern("content_tag_string")
		e.symSelfClosingTagString = mrb.Intern("self_closing_tag_string")
		e.symEnsureValidHtml5TagName = mrb.Intern("ensure_valid_html5_tag_name")
		e.symXorByteStrings = mrb.Intern("xor_byte_strings")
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
		e.symTranslate = mrb.Intern("translate")
		e.symScope = mrb.Intern("scope")
		e.symDefault = mrb.Intern("default")
		e.symCount = mrb.Intern("count")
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
		e.symStringifyKeys = mrb.Intern("stringify_keys")
		e.symSymbolizeKeys = mrb.Intern("symbolize_keys")
		e.symToOptions = mrb.Intern("to_options")
		e.symParseContentType = mrb.Intern("parse_content_type")
		e.symMimeType = mrb.Intern("mime_type")
		e.symCharset = mrb.Intern("charset")
		e.symNullContentTypeHeader = mrb.Intern("NullContentTypeHeader")
		e.symCamelize = mrb.Intern("camelize")
		e.symLower = mrb.Intern("lower")
		e.symAtAcronyms = mrb.Intern("@acronyms")
		e.symAtInstances = mrb.Intern("@__instances__")
		e.symEn = mrb.Intern("en")
		e.pickMids = map[MrbSym]struct{}{}
		for _, m := range []MrbSym{e.symAref, e.symAset, e.symBlankQ, e.symCamelize, e.symConfig, e.symDowncaseKey, e.symEnsureValidHtml5TagName, e.symFetchHeader, e.symGet, e.symGetHeader, e.symHtmlSafe, e.symHtmlSafeQ, e.symLookup, e.symNormalizeKey, e.symOwnedByQ, e.symParseContentType, e.symPresentQ, e.symPut, e.symSelfClosingTagString, e.symSetHeader, e.symStringifyKeys, e.symSymbolizeKeys, e.symTagOptions, e.symToOptions, e.symUnwrappedEsc, e.symXmlNameEsc, e.symXorByteStrings, mrb.Intern("compile"), mrb.Intern("call"), mrb.Intern("t"), mrb.Intern("translate"), mrb.Intern("merge"), mrb.Intern("build_where_clause"), mrb.Intern("find_target"), mrb.Intern("scope"), mrb.Intern("skip_statement_cache?"), mrb.Intern("cast_result")} {
			e.pickMids[m] = struct{}{}
			if w := int(m >> 6); w >= len(e.pickBits) {
				e.pickBits = append(e.pickBits, make([]uint64, w+1-len(e.pickBits))...)
			}
			e.pickBits[m>>6] |= 1 << (m & 63)
		}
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
	if t == nil {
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

const (
	erbAotNone uint8 = iota
	erbAotStrBlank
	erbAotStrPresent
	erbAotStrHtmlSafe
	erbAotRetFalse
	erbAotRetTrue
	erbAotUnwrappedEsc
	erbAotXmlNameEsc
	erbAotI18nOwnedBy
	erbAotReqGetHeader
	erbAotReqFetchHeader
	erbAotRackHeadersGet
	erbAotRackHeadersDowncaseKey
	erbAotConcurrentMapGet
	erbAotReqSetHeader
	erbAotRackHeadersSet
	erbAotConcurrentMapSet
	erbAotTagOptions1
	erbAotTagOptions2
	erbAotTagOption
	erbAotContentTagString3
	erbAotContentTagString4
	erbAotSelfClosingTagString2
	erbAotSelfClosingTagString3
	erbAotSelfClosingTagString4
	erbAotEnsureValidHtml5TagName
	erbAotXorByteStrings
	erbAotI18nConfig
	erbAotI18nNormalizeKey
	erbAotI18nNormalizeKeys3
	erbAotI18nNormalizeKeys4
	erbAotI18nSimpleLookup2
	erbAotI18nSimpleLookup3
	erbAotI18nSimpleLookup4
	erbAotHashStringifyKeys
	erbAotHashSymbolizeKeys
	erbAotParseContentType
	erbAotCamelize1
	erbAotArelCompile
	erbAotCaptured  // aotEntry.captured
	erbAotURLHelper // five arguments: AotCallN
	erbAotViewT     // one argument, or one and default: (AotCallKw)
	erbAotViewTranslate
	erbAotI18nT
	erbAotI18nTranslate
	erbAotCastResult
	erbAotRelation // + relMerge...: relation_fast.go
)

// erbPickable reports whether pickErbAotKind may answer for mid: false
// for most names once the names are known.
func (mrb *MrbState) erbPickable(mid MrbSym) bool {
	ef := &mrb.erbFast
	if !ef.init {
		return true
	}
	w := int(mid >> 6)
	return w < len(ef.pickBits) && ef.pickBits[w]&(1<<(mid&63)) != 0
}

func (mrb *MrbState) pickErbAotKind(cls, owner *RClass, mid MrbSym, m Method) uint8 {
	if !m.Defined() || cls == nil || ((m.Proc == nil || m.Proc.irep == nil) && m.aot == nil) {
		return erbAotNone
	}
	ef := &mrb.erbFast
	if ef.init {
		// most fills (a cache miss at a call site) are for other names:
		// no class lookups (refresh) for them
		if _, ok := ef.pickMids[mid]; !ok {
			return erbAotNone
		}
	}
	if mrb.urlPickable(cls, owner, mid) {
		return erbAotURLHelper
	}
	if view, ok := mrb.trPick(cls, owner, mid); ok {
		kind := erbAotI18nT
		if view {
			kind = erbAotViewT
		}
		if mid == mrb.tr.translate {
			kind++
		}
		return kind
	}
	if k := mrb.relPick(cls, owner, mid); k != 0 {
		return erbAotRelation + k
	}
	if mrb.resPick(owner, mid) {
		return erbAotCastResult
	}
	ef.refresh(mrb)
	switch cls {
	case mrb.stringClass:
		switch mid {
		case ef.symBlankQ:
			if _, ok := mrb.stringClass.iv.get(ef.symBlankRe); ok {
				return erbAotStrBlank
			}
		case ef.symPresentQ:
			if _, ok := mrb.stringClass.iv.get(ef.symBlankRe); ok {
				return erbAotStrPresent
			}
		case ef.symHtmlSafeQ:
			if methodReturnsConstBool(m, false) {
				return erbAotRetFalse
			}
		case ef.symHtmlSafe:
			if ef.safeBufCls != nil {
				return erbAotStrHtmlSafe
			}
		}
	case mrb.nilClass:
		if mid == ef.symPresentQ && methodReturnsConstBool(m, false) {
			return erbAotRetFalse
		}
	case ef.safeBufCls:
		if mid == ef.symHtmlSafeQ && methodReturnsConstBool(m, true) {
			return erbAotRetTrue
		}
	case ef.erbUtilSC:
		if mid == ef.symUnwrappedEsc {
			return erbAotUnwrappedEsc
		}
		if mid == ef.symXmlNameEsc {
			return erbAotXmlNameEsc
		}
	case ef.i18nProxyCls:
		if mid == ef.symOwnedByQ {
			return erbAotI18nOwnedBy
		}
	case ef.adRequestCls, ef.rackRequestCls:
		switch mid {
		case ef.symGetHeader:
			return erbAotReqGetHeader
		case ef.symSetHeader:
			if cls == ef.adRequestCls {
				return erbAotReqSetHeader
			}
		case ef.symFetchHeader:
			if cls == ef.adRequestCls {
				return erbAotReqFetchHeader
			}
		}
	case ef.rackHeadersCls:
		switch mid {
		case ef.symAref:
			return erbAotRackHeadersGet
		case ef.symAset:
			return erbAotRackHeadersSet
		case ef.symDowncaseKey:
			return erbAotRackHeadersDowncaseKey
		}
	case ef.concurrentMapCls:
		switch mid {
		case ef.symAref, ef.symGet:
			return erbAotConcurrentMapGet
		case ef.symAset, ef.symPut:
			return erbAotConcurrentMapSet
		}
	case ef.tagBuilderCls:
		switch mid {
		case ef.symTagOptions:
			return erbAotTagOptions1
		case ef.symSelfClosingTagString:
			return erbAotSelfClosingTagString2
		}
	case ef.i18nSC:
		switch mid {
		case ef.symConfig:
			return erbAotI18nConfig
		case ef.symNormalizeKey:
			return erbAotI18nNormalizeKey
		}
	case mrb.hashClass:
		switch mid {
		case ef.symStringifyKeys:
			return erbAotHashStringifyKeys
		case ef.symSymbolizeKeys, ef.symToOptions:
			return erbAotHashSymbolizeKeys
		}
	case ef.adResponseCls:
		if mid == ef.symParseContentType {
			return erbAotParseContentType
		}
	}
	ro := realOwner(owner)
	if mid == ef.symEnsureValidHtml5TagName && ef.tagHelperMod != nil && (cls == ef.tagHelperSC || ro == ef.tagHelperMod) {
		return erbAotEnsureValidHtml5TagName
	}
	if mid == ef.symXorByteStrings && ef.rfpMod != nil && ro == ef.rfpMod {
		return erbAotXorByteStrings
	}
	if mid == ef.symLookup && ef.i18nSimpleMod != nil && ro == ef.i18nSimpleMod {
		return erbAotI18nSimpleLookup2
	}
	if mid == ef.symCamelize && ef.inflectorMod != nil && (cls == ef.inflectorSC || ro == ef.inflectorMod) {
		return erbAotCamelize1
	}
	if ro != nil && mrb.arel.pickMid(mrb) == mid && mrb.arelPickable(owner) {
		return erbAotArelCompile
	}
	return erbAotNone
}

func (mrb *MrbState) runErbAot0(kind uint8, recv Value) (Value, bool) {
	switch kind {
	case erbAotStrBlank:
		return mrb.erbStrBlank(recv)
	case erbAotStrPresent:
		return mrb.erbStrPresent(recv)
	case erbAotStrHtmlSafe:
		return mrb.erbStrHtmlSafe(recv)
	case erbAotRetFalse:
		return falseValue, true
	case erbAotRetTrue:
		return trueValue, true
	case erbAotI18nConfig:
		return mrb.erbI18nConfig()
	case erbAotHashStringifyKeys:
		return mrb.erbHashStringifyKeys(recv)
	case erbAotHashSymbolizeKeys:
		return mrb.erbHashSymbolizeKeys(recv)
	case erbAotRelation + relMerge:
		return mrb.relMergeCall(recv)
	case erbAotRelation + relFindTarget:
		return mrb.relFindTargetCall(recv, undefValue)
	case erbAotRelation + relScope:
		return mrb.relScopeCall(recv)
	}
	return 0, false
}

func (mrb *MrbState) runErbAot1(kind uint8, recv, a Value) (Value, bool) {
	switch kind {
	case erbAotUnwrappedEsc:
		return mrb.erbUnwrappedEscape(a)
	case erbAotXmlNameEsc:
		return mrb.erbXmlNameEscape(a)
	case erbAotI18nOwnedBy:
		return mrb.erbI18nProxyOwnedBy(recv, a)
	case erbAotReqGetHeader:
		return mrb.erbReqGetHeader(recv, a)
	case erbAotReqFetchHeader:
		return mrb.erbReqFetchHeader(recv, a)
	case erbAotRackHeadersGet:
		return mrb.erbRackHeadersGet(recv, a)
	case erbAotRackHeadersDowncaseKey:
		return mrb.erbRackHeadersDowncaseKey(recv, a)
	case erbAotConcurrentMapGet:
		return mrb.erbConcurrentMapGet(recv, a)
	case erbAotTagOptions1:
		return mrb.erbTagOptions(a, trueValue)
	case erbAotEnsureValidHtml5TagName:
		return mrb.erbEnsureValidHtml5TagName(a)
	case erbAotParseContentType:
		return mrb.erbParseContentType(a)
	case erbAotCamelize1:
		return mrb.erbCamelize(a, trueValue)
	case erbAotViewT, erbAotI18nT:
		return mrb.trCall(recv, mrb.tr.t, a, undefValue, kind == erbAotViewT)
	case erbAotViewTranslate, erbAotI18nTranslate:
		return mrb.trCall(recv, mrb.tr.translate, a, undefValue, kind == erbAotViewTranslate)
	case erbAotRelation + relWhere:
		return mrb.relWhereCall(recv, a, nilValue)
	case erbAotRelation + relSkipCache:
		return mrb.relSkipCacheCall(a)
	case erbAotRelation + relBuildScope:
		return mrb.relBuildScopeCall(recv, a)
	case erbAotCastResult:
		return mrb.resCastCall(recv, a)
	}
	return 0, false
}

func (mrb *MrbState) runErbAot2(kind uint8, recv, a, b Value) (Value, bool) {
	switch kind {
	case erbAotReqSetHeader:
		return mrb.erbReqSetHeader(recv, a, b)
	case erbAotRackHeadersSet:
		return mrb.erbRackHeadersSet(recv, a, b)
	case erbAotConcurrentMapSet:
		return mrb.erbConcurrentMapSet(recv, a, b)
	case erbAotTagOptions1:
		return mrb.erbTagOptions(a, b)
	case erbAotSelfClosingTagString2:
		return mrb.erbSelfClosingTagString([]Value{a, b})
	case erbAotXorByteStrings:
		return mrb.erbXorByteStrings(a, b)
	case erbAotI18nNormalizeKey:
		return mrb.erbI18nNormalizeKey(a, b)
	case erbAotI18nSimpleLookup2:
		return mrb.erbI18nSimpleLookup(recv, []Value{a, b})
	case erbAotArelCompile:
		return mrb.arelCompile(recv, a, b)
	case erbAotRelation + relWhere:
		return mrb.relWhereCall(recv, a, b)
	}
	return 0, false
}

// fallbackErbInvoker runs the Ruby method of a call a catalog entry
// (idioms.go) does not handle.
func fallbackErbInvoker(mrb *MrbState, cc *callCache, a int, recv Value) int {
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
	// room for a short capture or tag body; a page's buffer doubles
	// (appendBytesSmart), so most output buffers, which stay small, do
	// not each hold 4 KB
	if len(rawStr.b) == 0 && cap(rawStr.b) < 512 {
		rawStr.b = make([]byte, 0, 512)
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
	old := raw.b
	need := len(old) + n
	if need <= cap(old) || len(old) < 2048 {
		return // enough, or small: append grows it
	}
	c := erbSpareMin
	for c < need {
		c *= 2
	}
	var b []byte
	if i := erbSpareClass(c); i >= 0 && len(mrb.erbSpare[i]) > 0 {
		l := mrb.erbSpare[i]
		b = l[len(l)-1]
		mrb.erbSpare[i] = l[:len(l)-1]
	} else {
		b = make([]byte, 0, c)
	}
	raw.b = append(b, old...)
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
	raw.b = append(raw.b, src...)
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

func invokeErbSafeAppend(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.basic().classID != classIDOf(ef.outBufCls) || !ef.strConcatOK {
		return fallbackErbInvoker(mrb, cc, a, recv)
	}
	raw, ok := erbRawBuffer(mrb, recv)
	if !ok {
		return fallbackErbInvoker(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	arg := mrb.c.stack[base+1]
	if arg.Type() != MrbTTString {
		return fallbackErbInvoker(mrb, cc, a, recv)
	}
	mrb.erbAppend(raw, arg.str().b)
	mrb.c.stack[base] = recv
	return stNext
}

func invokeErbAppend(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.basic().classID != classIDOf(ef.outBufCls) || !ef.strConcatOK {
		return fallbackErbInvoker(mrb, cc, a, recv)
	}
	raw, ok := erbRawBuffer(mrb, recv)
	if !ok {
		return fallbackErbInvoker(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	arg := mrb.c.stack[base+1]
	if arg.IsNil() {
		mrb.c.stack[base] = recv
		return stNext
	}
	if arg.Type() != MrbTTString {
		return fallbackErbInvoker(mrb, cc, a, recv)
	}
	acid := arg.basic().classID
	if acid == classIDOf(ef.safeBufCls) && ef.safeBufIsSafe(mrb, arg) {
		mrb.erbAppend(raw, arg.str().b)
		mrb.c.stack[base] = recv
		return stNext
	}
	if acid == classIDOf(mrb.stringClass) && ef.strToSOK && ef.strHtmlSafeNOK && ef.checkErbUtil(mrb) {
		mrb.erbRoom(raw, len(arg.str().b))
		appendHTMLEscaped(&raw.b, arg.str().b)
		mrb.c.stack[base] = recv
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
}

func invokeErbSafeExprAppend(mrb *MrbState, cc *callCache, a int, recv Value) int {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.basic().classID != classIDOf(ef.outBufCls) || !ef.strConcatOK {
		return fallbackErbInvoker(mrb, cc, a, recv)
	}
	raw, ok := erbRawBuffer(mrb, recv)
	if !ok {
		return fallbackErbInvoker(mrb, cc, a, recv)
	}
	base := mrb.c.cis[mrb.c.ci].base + a
	arg := mrb.c.stack[base+1]
	if arg.IsNil() {
		mrb.c.stack[base] = recv
		return stNext
	}
	if arg.Type() == MrbTTString {
		acid := arg.basic().classID
		if (acid == classIDOf(mrb.stringClass) && ef.strToSOK) || (acid == classIDOf(ef.safeBufCls) && ef.safeBufIsSafe(mrb, arg)) {
			mrb.erbAppend(raw, arg.str().b)
			mrb.c.stack[base] = recv
			return stNext
		}
		return fallbackErbInvoker(mrb, cc, a, recv)
	}
	if arg.Type() == MrbTTInteger && arg&1 == 1 && ef.checkIntToS(mrb) {
		raw.b = strconv.AppendInt(raw.b, arg.Int(), 10)
		mrb.c.stack[base] = recv
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
	blank, ok := isBlankBytesCheck(recv.str().b)
	if !ok {
		return 0, false
	}
	return BoolValue(blank), true
}

func invokeStrBlank(mrb *MrbState, cc *callCache, a int, recv Value) int {
	if v, ok := mrb.erbStrBlank(recv); ok {
		mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
	if t == nil {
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
	if h.classID != classIDOf(mrb.hashClass) || h.kind == hashMixed || h.defProc != nil {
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

func invokeConcurrentMapGet(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbConcurrentMapGet(recv, mrb.c.stack[base+1]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
}

func (mrb *MrbState) erbConcurrentMapSet(recv, key, val Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.concurrentMapCls) {
		return 0, false
	}
	t := mrb.basicIV(b)
	if t == nil {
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

func invokeConcurrentMapSet(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbConcurrentMapSet(recv, mrb.c.stack[base+1], mrb.c.stack[base+2]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
}

// AotErbSafeAppendVal is the AOT fast path for ActionView::OutputBuffer#safe_append= / #safe_concat.
func (mrb *MrbState) AotErbSafeAppendVal(self, recv, arg Value, mid MrbSym, ic *AotIC) (Value, error) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	ef.checkString(mrb)
	if recv.Type() == MrbTTObject && recv.basic().classID == classIDOf(ef.outBufCls) && ef.strConcatOK && arg.Type() == MrbTTString {
		if raw, ok := erbRawBuffer(mrb, recv); ok {
			mrb.erbAppend(raw, arg.str().b)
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
			mrb.erbAppend(raw, lit.str().b)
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
	if acid == classIDOf(ef.safeBufCls) && ef.safeBufIsSafe(mrb, arg) {
		mrb.erbAppend(raw, arg.str().b)
		return true
	}
	if acid == classIDOf(mrb.stringClass) && ef.strToSOK && ef.strHtmlSafeNOK && ef.checkErbUtil(mrb) {
		mrb.erbRoom(raw, len(arg.str().b))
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
				if acid == classIDOf(ef.safeBufCls) && ef.safeBufIsSafe(mrb, arg) {
					mrb.erbAppend(raw, arg.str().b)
					return recv, nil
				}
				if acid == classIDOf(mrb.stringClass) && ef.strToSOK && ef.strHtmlSafeNOK && ef.checkErbUtil(mrb) {
					mrb.erbRoom(raw, len(arg.str().b))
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
				if (acid == classIDOf(mrb.stringClass) && ef.strToSOK) || (acid == classIDOf(ef.safeBufCls) && ef.safeBufIsSafe(mrb, arg)) {
					mrb.erbAppend(raw, arg.str().b)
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

func (mrb *MrbState) erbReqGetHeader(recv, key Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.adRequestCls) && b.classID != classIDOf(ef.rackRequestCls) {
		return 0, false
	}
	t := mrb.basicIV(b)
	if t == nil {
		return 0, false
	}
	ev, ok := t.get(ef.symEnv)
	if !ok || ev.Type() != MrbTTHash {
		return 0, false
	}
	h := ev.hash()
	if h.classID != classIDOf(mrb.hashClass) || h.kind == hashMixed || h.defProc != nil {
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

func invokeReqGetHeader(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbReqGetHeader(recv, mrb.c.stack[base+1]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
}

func isLowerASCIIBytes(b []byte) bool {
	for _, c := range b {
		if c >= 'A' && c <= 'Z' {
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
	if h.kind == hashMixed || h.defProc != nil {
		return 0, false
	}
	if key.Type() != MrbTTString || key.basic().classID != classIDOf(mrb.stringClass) {
		return 0, false
	}
	kb := key.str().b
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

func invokeRackHeadersGet(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbRackHeadersGet(recv, mrb.c.stack[base+1]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
}

func (mrb *MrbState) erbReqSetHeader(recv, key, val Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.adRequestCls) {
		return 0, false
	}
	t := mrb.basicIV(b)
	if t == nil {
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

func invokeReqSetHeader(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbReqSetHeader(recv, mrb.c.stack[base+1], mrb.c.stack[base+2]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
}

func (mrb *MrbState) erbReqFetchHeader(recv, key Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.adRequestCls) {
		return 0, false
	}
	t := mrb.basicIV(b)
	if t == nil {
		return 0, false
	}
	ev, ok := t.get(ef.symEnv)
	if !ok || ev.Type() != MrbTTHash {
		return 0, false
	}
	h := ev.hash()
	if h.classID != classIDOf(mrb.hashClass) || h.kind == hashMixed || h.defProc != nil {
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

func invokeReqFetchHeader(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbReqFetchHeader(recv, mrb.c.stack[base+1]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
	kb := key.str().b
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
		key = mrb.StrNewBytes(lc)
	}
	h.set(mrb, key, val)
	return val, true
}

func invokeRackHeadersSet(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbRackHeadersSet(recv, mrb.c.stack[base+1], mrb.c.stack[base+2]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
	kb := key.str().b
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
	return mrb.StrNewBytes(lc), true
}

func invokeRackHeadersDowncaseKey(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbRackHeadersDowncaseKey(recv, mrb.c.stack[base+1]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
}

func (mrb *MrbState) erbStrPresent(recv Value) (Value, bool) {
	if recv.Type() != MrbTTString || recv.basic().classID != classIDOf(mrb.stringClass) || StrBinary(recv) {
		return 0, false
	}
	blank, ok := isBlankBytesCheck(recv.str().b)
	if !ok {
		return 0, false
	}
	return BoolValue(!blank), true
}

func invokeStrPresent(mrb *MrbState, cc *callCache, a int, recv Value) int {
	if v, ok := mrb.erbStrPresent(recv); ok {
		mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
	rs := recv.str()
	sv := mrb.StrNewBytes(nil)
	sb := sv.str()
	sb.b = rs.b[:len(rs.b):len(rs.b)]
	sb.flags |= strFlagShared
	if !recv.basic().frozen {
		rs.flags |= strFlagShared
	}
	sb.setClass(ef.safeBufCls)
	if recv.str().flags&strFlagBinary != 0 {
		sb.flags |= strFlagBinary
	}
	return sv, true
}

func invokeStrHtmlSafe(mrb *MrbState, cc *callCache, a int, recv Value) int {
	if v, ok := mrb.erbStrHtmlSafe(recv); ok {
		mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
}

func (mrb *MrbState) erbUnwrappedEscape(arg Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if arg.Type() != MrbTTString {
		return 0, false
	}
	acid := arg.basic().classID
	if acid == classIDOf(ef.safeBufCls) && ef.safeBufIsSafe(mrb, arg) {
		return arg, true
	}
	if acid != classIDOf(mrb.stringClass) || !ef.strToSOK || !ef.strHtmlSafeNOK {
		return 0, false
	}
	src := arg.str().b
	var out []byte
	appendHTMLEscaped(&out, src)
	if len(out) == len(src) {
		return arg, true
	}
	sv := mrb.StrNewBytes(out)
	if arg.str().flags&strFlagBinary != 0 {
		sv.str().flags |= strFlagBinary
	}
	return sv, true
}

func invokeErbUnwrappedEscape(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbUnwrappedEscape(mrb.c.stack[base+1]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
}

func (mrb *MrbState) erbXmlNameEscape(arg Value) (Value, bool) {
	if arg.Type() != MrbTTString || arg.basic().classID != classIDOf(mrb.stringClass) {
		return 0, false
	}
	for _, c := range arg.str().b {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == ':' || c == '.' {
			continue
		}
		return 0, false
	}
	return arg, true
}

func invokeErbXmlNameEscape(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbXmlNameEscape(mrb.c.stack[base+1]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
}

func (mrb *MrbState) erbI18nProxyOwnedBy(recv, arg Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	b := recv.basic()
	if b.classID != classIDOf(ef.i18nProxyCls) {
		return 0, false
	}
	t := mrb.basicIV(b)
	if t == nil {
		return BoolValue(arg.IsNil()), true
	}
	owner, ok := t.get(ef.symOwner)
	if !ok {
		return BoolValue(arg.IsNil()), true
	}
	return BoolValue(owner.Identical(arg)), true
}

func invokeI18nProxyOwnedBy(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbI18nProxyOwnedBy(recv, mrb.c.stack[base+1]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
	return mrb.StrNewBytes(buf), true
}

func invokeTagOptions(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	escape := trueValue
	if cc.argc == 2 {
		escape = mrb.c.stack[base+2]
	}
	if v, ok := mrb.erbTagOptions(mrb.c.stack[base+1], escape); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
	return mrb.StrNewBytes(buf), true
}

func invokeTagOption(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbTagOption(mrb.c.stack[base+1], mrb.c.stack[base+2], mrb.c.stack[base+3]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
			src := content.str().b
			if ccls == ef.safeBufCls {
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
	res := mrb.StrNewBytes(buf)
	res.basic().setClass(ef.safeBufCls)
	return res, true
}

func invokeContentTagString(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	escape := trueValue
	if cc.argc == 4 {
		escape = mrb.c.stack[base+4]
	}
	if v, ok := mrb.erbContentTagString(mrb.c.stack[base+1], mrb.c.stack[base+2], mrb.c.stack[base+3], escape); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
	res := mrb.StrNewBytes(buf)
	res.basic().setClass(ef.safeBufCls)
	return res, true
}

func invokeSelfClosingTagString(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	args := mrb.c.stack[base+1 : base+1+int(cc.argc)]
	if v, ok := mrb.erbSelfClosingTagString(args); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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

func invokeEnsureValidHtml5TagName(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbEnsureValidHtml5TagName(mrb.c.stack[base+1]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
}

func (mrb *MrbState) erbXorByteStrings(s1, s2 Value) (Value, bool) {
	if s1.Type() != MrbTTString || s2.Type() != MrbTTString ||
		s1.basic().classID != classIDOf(mrb.stringClass) || s2.basic().classID != classIDOf(mrb.stringClass) {
		return 0, false
	}
	b1, b2 := s1.str().b, s2.str().b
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

func invokeXorByteStrings(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbXorByteStrings(mrb.c.stack[base+1], mrb.c.stack[base+2]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
		if v.Type() != MrbTTString || string(v.str().b) != "." {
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
		if t == nil {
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

func invokeI18nConfig(mrb *MrbState, cc *callCache, a int, recv Value) int {
	if v, ok := mrb.erbI18nConfig(); ok {
		mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
		for _, elem := range key.ary().a {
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
		s = string(key.str().b)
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
	if sepVal.Type() != MrbTTString || sepVal.basic().classID != classIDOf(mrb.stringClass) || len(sepVal.str().b) == 0 {
		return 0, false
	}
	var ck i18nNormKey
	cacheable := false
	switch {
	case key.IsSym():
		ck, cacheable = i18nNormKey{sep: string(sepVal.str().b), sym: key.Sym()}, true
	case key.Type() == MrbTTString && key.basic().classID == classIDOf(mrb.stringClass):
		ck, cacheable = i18nNormKey{sep: string(sepVal.str().b), str: string(key.str().b), isStr: true}, true
	}
	ef := &mrb.erbFast
	if cacheable {
		if v, ok := ef.i18nNormKeys[ck]; ok {
			return v, true
		}
	}
	sep := string(sepVal.str().b)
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

func invokeI18nNormalizeKey(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbI18nNormalizeKey(mrb.c.stack[base+1], mrb.c.stack[base+2]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
}

func (mrb *MrbState) erbI18nNormalizeKeys(args []Value) (Value, bool) {
	ef := &mrb.erbFast
	ef.refresh(mrb)
	if !ef.checkI18nNorm(mrb) {
		return 0, false
	}
	sep := "."
	if len(args) == 4 && !args[3].IsNil() {
		sv := args[3]
		if sv.Type() != MrbTTString || sv.basic().classID != classIDOf(mrb.stringClass) || len(sv.str().b) == 0 {
			return 0, false
		}
		sep = string(sv.str().b)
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

func invokeI18nNormalizeKeys(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	args := mrb.c.stack[base+1 : base+1+int(cc.argc)]
	if v, ok := mrb.erbI18nNormalizeKeys(args); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
	if t == nil {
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
		if opts.Type() != MrbTTHash || opts.basic().classID != classIDOf(mrb.hashClass) || opts.hash().kind == hashMixed || opts.hash().defProc != nil {
			return 0, false
		}
		if sv, found := opts.hash().get(mrb, SymbolValue(ef.symSeparator)); found && !sv.IsNil() {
			if sv.Type() != MrbTTString || sv.basic().classID != classIDOf(mrb.stringClass) || len(sv.str().b) == 0 {
				return 0, false
			}
			sep = string(sv.str().b)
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

func invokeI18nSimpleLookup(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	args := mrb.c.stack[base+1 : base+1+int(cc.argc)]
	if v, ok := mrb.erbI18nSimpleLookup(recv, args); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
		if len(locale.str().b) == 0 {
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
		if len(key.str().b) == 0 {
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
		if opts.Type() != MrbTTHash || opts.basic().classID != classIDOf(mrb.hashClass) || opts.hash().kind == hashMixed || opts.hash().defProc != nil {
			return 0, false
		}
		oh := opts.hash()
		for i := range oh.ents {
			k := oh.ents[i].k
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
	sb := entry.str().b
	if bytes.Contains(sb, []byte("%{")) {
		return 0, false
	}
	res := mrb.StrNewBytes(sb)
	res.str().flags |= entry.str().flags & strFlagBinary
	return res, true
}

func invokeI18nBackendTranslate(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	args := mrb.c.stack[base+1 : base+1+int(cc.argc)]
	if v, ok := mrb.erbI18nBackendTranslate(recv, args); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
	for i := range h.ents {
		e := &h.ents[i]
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

func invokeHashStringifyKeys(mrb *MrbState, cc *callCache, a int, recv Value) int {
	if v, ok := mrb.erbHashStringifyKeys(recv); ok {
		mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
	for i := range h.ents {
		e := &h.ents[i]
		if e.k.IsUndef() {
			continue
		}
		var nk Value
		if e.k.IsSym() {
			nk = e.k
		} else if e.k.Type() == MrbTTString && e.k.basic().classID == classIDOf(mrb.stringClass) {
			nk = SymbolValue(mrb.Intern(string(e.k.str().b)))
		} else {
			return 0, false
		}
		nh.set(mrb, nk, e.v)
	}
	return nh.Value(), true
}

func invokeHashSymbolizeKeys(mrb *MrbState, cc *callCache, a int, recv Value) int {
	if v, ok := mrb.erbHashSymbolizeKeys(recv); ok {
		mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
	b := ct.str().b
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

func invokeParseContentType(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	if v, ok := mrb.erbParseContentType(mrb.c.stack[base+1]); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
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
	if t == nil {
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
		src = term.str().b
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
				out = append(out, av.str().b...)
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

func invokeCamelize(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	upper := trueValue
	if cc.argc == 2 {
		upper = mrb.c.stack[base+2]
	}
	if v, ok := mrb.erbCamelize(mrb.c.stack[base+1], upper); ok {
		mrb.c.stack[base] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
}
