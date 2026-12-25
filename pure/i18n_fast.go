package pure

// Plain translations in Go: a view's t(key) and I18n.t(key), with or
// without a String default:.
//
// Rails goes through four translate methods for one text (TranslationHelper,
// HtmlSafeTranslation, I18n, the backend with its fallbacks), copies the
// options at each and wraps every step in catch. The Go body reads the
// current locale and walks the backend's translations as they are at the
// call; a text is never kept.
//
// It calls no Ruby method and changes no Ruby object, so at anything it does
// not know (another option, a text with %{...}, a Hash, a Symbol link, a
// missing text without a default) it gives up and Ruby translates from the
// start. As for the route helpers (url_fast.go):
//   - none of the classes involved may have had a method redefined or a
//     module prepended, and the backend is I18n::Backend::Simple, with or
//     without Fallbacks; a module that brings its own lookup (Cascade,
//     Memoize, a database) keeps Ruby;
//   - the first translation of each key in a locale is made by both, and Go
//     alone does only those for which they agreed.
//
// Port of: actionview 8.1 action_view/helpers/translation_helper.rb,
// activesupport 8.1 html_safe_translation.rb, i18n 1.14-1.15 i18n.rb,
// backend/{base,simple,fallbacks}.rb. Other versions run in Ruby.

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
)

const (
	i18nIdiomName = "i18n: TranslationHelper#t, I18n.t (plain)"
	trMaxKeys     = 8192 // then the table starts over
	trEncFlags    = strFlagBinary | strJapaneseMask | strFlagSingleByte
)

var (
	trSkipped = idiomSkipped(i18nIdiomName)
	// ORUBY_I18N_CHECK=1 translates everything with both and prints what
	// differs
	trCheckAll = os.Getenv("ORUBY_I18N_CHECK") == "1"
	// trCounts: texts by Go alone, by both, left to Ruby; keys that differed
	trCounts struct{ fast, checked, ruby, differ atomic.Uint64 }
)

// trKey is a key as the caller wrote it; path is the template's for a key
// with a leading dot.
type trKey struct{ path, key string }

type trSeen struct {
	locale Value
	kind   uint8
	ok     bool
}

const (
	trFound   uint8 = iota // no default: given
	trFoundD               // found, though there is a default
	trDefault              // the default
)

type trEntry struct {
	keys []Value // I18n.normalize_keys of the key: Symbols, Integers, true, false
	html bool    // HtmlSafeTranslation.html_safe_translation_key?
	seen []trSeen
}

type trState struct {
	init        bool
	constSerial uint32
	ok          bool // the versions this file is a port of
	view        bool // ActionView's helper too

	helper, safe, config, proxy, simple, fallbacks, table, set *RClass
	i18n                                                       *RClass

	watch        []urlWatch
	clean        bool
	hasFallbacks bool

	keys map[trKey]*trEntry

	t, translate, scopeKey, ivRaise, ivVirtualPath, ivOriginalConfig, ivLocale, cvDefaultLocale, cvEnforce, cvLocales,
	cvBackend, cvFallbacks, ivHash MrbSym
	symDefault, symFallbacks Value
	backendNames, i18nNames  []MrbSym
}

func (st *trState) refresh(mrb *MrbState) {
	if !st.init {
		st.init = true
		for _, s := range []struct {
			p *MrbSym
			n string
		}{
			{&st.t, "t"}, {&st.translate, "translate"}, {&st.scopeKey, "scope_key_by_partial"},
			{&st.ivRaise, "@raise_on_missing_translations"}, {&st.ivVirtualPath, "@virtual_path"},
			{&st.ivOriginalConfig, "@original_config"}, {&st.ivLocale, "@locale"}, {&st.cvDefaultLocale, "@@default_locale"},
			{&st.cvEnforce, "@@enforce_available_locales"}, {&st.cvLocales, "@@available_locales_set"},
			{&st.cvBackend, "@@backend"}, {&st.cvFallbacks, "@@fallbacks"}, {&st.ivHash, "@hash"},
		} {
			*s.p = mrb.Intern(s.n)
		}
		st.symDefault, st.symFallbacks = SymbolValue(mrb.Intern("default")), SymbolValue(mrb.Intern("i18n_fallbacks"))
		for _, n := range []string{"translate", "lookup", "translations", "initialized?", "resolve_entry", "resolve", "default",
			"subtrees?", "extract_non_symbol_default!", "on_fallback"} {
			st.backendNames = append(st.backendNames, mrb.Intern(n))
		}
		for _, n := range []string{"translate", "t", "translate_key", "enforce_available_locales!", "locale_available?", "config",
			"normalize_keys", "normalize_key"} {
			st.i18nNames = append(st.i18nNames, mrb.Intern(n))
		}
	}
	if st.constSerial == mrb.constSerial {
		return
	}
	st.constSerial = mrb.constSerial
	st.ok, st.view, st.clean, st.watch = false, false, false, nil
	get := func(name string) *RClass { c, _ := resolveSnapshotOwner(mrb, name); return c }
	if st.i18n = get("I18n"); st.i18n == nil {
		return
	}
	if v, _ := st.i18n.iv.get(mrb.Intern("VERSION")); v.Type() != MrbTTString ||
		!bytes.HasPrefix(v.str().b, []byte("1.14.")) && !bytes.HasPrefix(v.str().b, []byte("1.15.")) {
		return
	}
	st.config, st.simple, st.set = get("I18n::Config"), get("I18n::Backend::Simple"), get("Set")
	base, impl, bbase := get("I18n::Base"), get("I18n::Backend::Simple::Implementation"), get("I18n::Backend::Base")
	if st.config == nil || st.simple == nil || st.set == nil || base == nil || impl == nil || bbase == nil {
		return
	}
	classes := []*RClass{mrb.ClassOf(st.i18n.Value()), base, st.config, st.simple, impl, bbase, st.set}
	st.fallbacks, st.table = get("I18n::Backend::Fallbacks"), get("I18n::Locale::Fallbacks")
	if st.fallbacks != nil && st.table != nil {
		classes = append(classes, st.fallbacks, st.table)
	}
	st.helper, st.safe, st.proxy = get("ActionView::Helpers::TranslationHelper"), get("ActiveSupport::HtmlSafeTranslation"), get("ActionView::I18nProxy")
	if v := get("ActionView::VERSION"); v != nil && st.helper != nil && st.safe != nil && st.proxy != nil {
		major, _ := v.iv.get(mrb.Intern("MAJOR"))
		minor, _ := v.iv.get(mrb.Intern("MINOR"))
		if major.IsInt() && major.Int() == 8 && minor.IsInt() && minor.Int() == 1 {
			st.view = true
			classes = append(classes, st.helper, st.safe, mrb.ClassOf(st.safe.Value()), st.proxy)
		}
	}
	for _, c := range classes {
		st.watch = append(st.watch, urlWatch{c: c, serial: c.serial - 1})
	}
	st.ok = true
}

// unpatched reports whether the classes the Go body stands in for are as
// I18n and Rails define them.
func (st *trState) unpatched(mrb *MrbState) bool {
	for i := range st.watch {
		if w := &st.watch[i]; w.serial != w.c.serial {
			st.clean = st.plainBackend(mrb)
			for j := range st.watch {
				st.watch[j].serial = st.watch[j].c.serial
				st.clean = st.clean && !arelPatched(st.watch[j].c)
			}
			break
		}
	}
	return st.clean
}

// plainBackend reports whether Backend::Simple and I18n find the methods
// the Go body stands in for in their own modules, and sets hasFallbacks.
func (st *trState) plainBackend(mrb *MrbState) bool {
	base, _ := resolveSnapshotOwner(mrb, "I18n::Base")
	impl, _ := resolveSnapshotOwner(mrb, "I18n::Backend::Simple::Implementation")
	bbase, _ := resolveSnapshotOwner(mrb, "I18n::Backend::Base")
	sc := mrb.ClassOf(st.i18n.Value())
	for _, n := range st.i18nNames {
		if m, owner := mrb.FindMethod(sc, n); !m.Defined() || realOwner(owner) != base {
			return false
		}
	}
	st.hasFallbacks = false
	for c := st.simple; c != nil; c = c.super {
		switch r := realOwner(c); r {
		case st.simple, impl, bbase:
		case st.fallbacks:
			st.hasFallbacks = true
		default:
			for _, n := range st.backendNames {
				if _, ok := originClass(r).mt.get(n); ok {
					return false
				}
			}
		}
	}
	return true
}

// trPick reports whether method mid, found on owner for receivers of class
// cls, is one trCall stands in for: a view's (view) or I18n's own.
func (mrb *MrbState) trPick(cls, owner *RClass, mid MrbSym) (view, ok bool) {
	st := &mrb.tr
	if st.init && mid != st.t && mid != st.translate || idiomsOff || trSkipped {
		return false, false
	}
	st.refresh(mrb)
	if !st.ok || mid != st.t && mid != st.translate {
		return false, false
	}
	if cls == mrb.ClassOf(st.i18n.Value()) {
		return false, true // the owner: plainBackend
	}
	if !st.view || realOwner(owner) != st.helper {
		return false, false
	}
	_, o := mrb.FindMethod(cls, st.scopeKey)
	return true, realOwner(o) == st.helper
}

// trLocale is the current locale, when it is one I18n would accept.
func (st *trState) trLocale(mrb *MrbState) (Value, bool) {
	cfg, ok := mrb.erbI18nConfig()
	if !ok {
		return nilValue, false
	}
	if st.view && cfg.basic().classID == classIDOf(st.proxy) {
		cfg = objIV(cfg, st.ivOriginalConfig)
	}
	if cfg.Type() != MrbTTObject || cfg.basic().classID != classIDOf(st.config) {
		return nilValue, false
	}
	locale := objIV(cfg, st.ivLocale)
	if locale.IsNil() {
		locale, _ = st.config.iv.get(st.cvDefaultLocale)
	}
	if !locale.IsSym() {
		return nilValue, false
	}
	if enforce, ok := st.config.iv.get(st.cvEnforce); !ok || enforce.Truthy() {
		set, _ := st.config.iv.get(st.cvLocales)
		if set.Type() != MrbTTObject || set.basic().classID != classIDOf(st.set) {
			return nilValue, false
		}
		known := objIV(set, st.ivHash)
		if known.Type() != MrbTTHash {
			return nilValue, false
		}
		if _, ok := known.hash().get(mrb, locale); !ok {
			return nilValue, false
		}
	}
	return locale, true
}

// trLocales are the locales to look in, in order.
func (st *trState) trLocales(mrb *MrbState, locale Value, one *[1]Value) []Value {
	one[0] = locale
	if !st.hasFallbacks {
		return one[:]
	}
	all := nilValue
	if f := mrb.c.fib; f != nil && f.storage.IsHash() {
		all, _ = f.storage.hash().get(mrb, st.symFallbacks)
	}
	if !all.Truthy() {
		all, _ = st.i18n.iv.get(st.cvFallbacks)
	}
	if all.Type() != MrbTTHash || all.basic().classID != classIDOf(st.table) {
		return nil
	}
	list, _ := all.hash().get(mrb, locale)
	if list.Type() != MrbTTArray {
		return nil // Fallbacks#[] computes it
	}
	return list.ary().a
}

// entryOf is what is known of key, or nil for a key left to Ruby.
func (st *trState) entryOf(mrb *MrbState, recv, key Value, view bool) *trEntry {
	var k trKey
	switch {
	case key.IsSym():
		k.key = mrb.SymString(key.Sym())
	case key.Type() == MrbTTString && key.basic().classID == classIDOf(mrb.stringClass):
		b, ok := plainStr(key)
		if !ok {
			return nil
		}
		if len(b) > 0 && (b[0] != '.' || !view) {
			if e := st.keys[trKey{key: string(b)}]; e != nil {
				return e
			}
		}
		k.key = string(b)
	default:
		return nil
	}
	if k.key == "" {
		return nil
	}
	full := k.key
	if view && k.key[0] == '.' {
		b, ok := plainStr(objIV(recv, st.ivVirtualPath))
		if !ok || len(b) == 0 {
			return nil
		}
		if e := st.keys[trKey{string(b), k.key}]; e != nil {
			return e
		}
		k.path = string(b)
		full = strings.ReplaceAll(strings.ReplaceAll(k.path, "/_", "."), "/", ".") + k.key
	} else if e := st.keys[k]; e != nil {
		return e
	}
	e := &trEntry{}
	if head, ok := strings.CutSuffix(full, "html"); ok {
		// /(?:_|\b)html\z/
		if head == "" {
			e.html = true
		} else if c := head[len(head)-1]; c >= 0x80 {
			return nil
		} else {
			e.html = !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9')
		}
	}
	for part := range strings.SplitSeq(full, ".") {
		if part == "" {
			continue
		}
		v, ok := erbNormalizeKeyPart(mrb, part)
		if !ok {
			return nil
		}
		e.keys = append(e.keys, v)
	}
	if len(e.keys) == 0 {
		return nil
	}
	if st.keys == nil || len(st.keys) >= trMaxKeys {
		st.keys = map[trKey]*trEntry{}
	}
	k.key = strings.Clone(k.key)
	st.keys[k] = e
	return e
}

// trText finds key's text: the String it is in, and how it was found.
func (mrb *MrbState) trText(recv, key, def Value, view bool) (src, locale Value, e *trEntry, kind uint8) {
	st, ef := &mrb.tr, &mrb.erbFast
	if view {
		if v, _ := st.helper.iv.get(st.ivRaise); v.Truthy() {
			return
		}
	}
	locale, ok := st.trLocale(mrb)
	if !ok || !ef.i18nDefaultSepDot(mrb) {
		return
	}
	backend, _ := st.config.iv.get(st.cvBackend)
	if backend.Type() != MrbTTObject || backend.basic().classID != classIDOf(st.simple) || !objIV(backend, ef.symInitialized).Truthy() {
		return
	}
	table := objIV(backend, ef.symTranslations)
	entry := st.entryOf(mrb, recv, key, view)
	if entry == nil || table.Type() != MrbTTHash {
		return
	}
	hasDef := !def.IsUndef()
	var one [1]Value
	locales := st.trLocales(mrb, locale, &one)
	if len(locales) == 0 {
		return
	}
	for _, l := range locales {
		v, ok := mrb.i18nWalk(table, []Value{l})
		if ok && !v.IsNil() {
			v, ok = mrb.i18nWalk(v, entry.keys)
		}
		if !ok {
			return
		}
		if v.IsNil() {
			continue
		}
		if hasDef {
			kind = trFoundD
		}
		src, e = v, entry
		break
	}
	if e == nil {
		if !hasDef || entry.html {
			return
		}
		src, e, kind = def, entry, trDefault
	}
	if src.Type() != MrbTTString || src.basic().classID != classIDOf(mrb.stringClass) || bytes.Contains(src.str().b, []byte("%{")) {
		e = nil
	}
	return
}

// trCall is recv.t(key), or recv.t(key, default: def) unless def is undef,
// in Go; false leaves the call to Ruby, with nothing changed.
func (mrb *MrbState) trCall(recv Value, mid MrbSym, key, def Value, view bool) (Value, bool) {
	st, ef := &mrb.tr, &mrb.erbFast
	st.refresh(mrb)
	ef.refresh(mrb)
	if !st.ok || view && !st.view || !st.unpatched(mrb) {
		return nilValue, false
	}
	if idiomStatsPath != "" {
		idiomDumpOnce.Do(startIdiomStatsWriter)
	}
	src, locale, e, kind := mrb.trText(recv, key, def, view)
	html := e != nil && view && e.html
	if e == nil || html && (ef.safeBufCls == nil || !ef.checkSafeBuf(mrb)) {
		trCounts.ruby.Add(1)
		return nilValue, false
	}
	at := -1
	for i := range e.seen {
		if e.seen[i].locale == locale && e.seen[i].kind == kind {
			at = i
			break
		}
	}
	if at >= 0 && !e.seen[at].ok {
		trCounts.ruby.Add(1)
		return nilValue, false
	}
	if at >= 0 && !trCheckAll {
		// the text's bytes are shared until either String is written
		from := src.str()
		res := mrb.StrNewBytes(nil)
		to := res.str()
		to.b = from.b[:len(from.b):len(from.b)]
		to.flags |= strFlagShared | from.flags&trEncFlags
		if !src.basic().frozen {
			from.flags |= strFlagShared
		}
		if html {
			to.setClass(ef.safeBufCls)
		}
		trCounts.fast.Add(1)
		return res, true
	}
	text := bytes.Clone(src.str().b)
	ai := mrb.GCArenaSave()
	kw := nilValue
	if !def.IsUndef() {
		kw = mrb.HashNew()
		mrb.HashSet(kw, st.symDefault, def)
	}
	res, err := mrb.FuncallArgvKw(recv, mid, []Value{key}, kw, nil)
	mrb.GCArenaRestore(ai)
	if err != nil {
		return mrb.RaiseError(err), true
	}
	mrb.GCProtect(res)
	want := mrb.stringClass
	if html {
		want = ef.safeBufCls
	}
	same := res.Type() == MrbTTString && mrb.ClassOf(res) == want && bytes.Equal(res.str().b, text)
	if !same {
		trCounts.differ.Add(1)
		if trCheckAll {
			fmt.Fprintf(os.Stderr, "i18n check: Go and Ruby differ for %s\n  go:   %q\n  ruby: %s\n", mrb.inspectString(key), text, mrb.inspectString(res))
		}
	}
	if at < 0 {
		e.seen = append(e.seen, trSeen{locale, kind, same})
	} else {
		e.seen[at].ok = same
	}
	trCounts.checked.Add(1)
	return res, true
}

// trDefaultArg is the default: of a call with that one keyword, when it is
// a plain String.
func (mrb *MrbState) trDefaultArg(k, v Value) bool {
	return k == mrb.tr.symDefault && v.Type() == MrbTTString && v.basic().classID == classIDOf(mrb.stringClass)
}

// pickTranslate: argc 1, or 1 and one keyword (n | nk<<4).
func pickTranslate(mrb *MrbState, s *idiomSite) invoker {
	if s.argc != 1 && s.argc != 1|1<<4 {
		return nil
	}
	view, ok := mrb.trPick(s.cls, s.owner, s.mid)
	switch {
	case !ok:
		return nil
	case view:
		return invokeViewTranslate
	}
	return invokeI18nTranslate
}

func invokeViewTranslate(mrb *MrbState, cc *callCache, a int, recv Value) int {
	return invokeTranslate(mrb, cc, a, recv, true)
}

func invokeI18nTranslate(mrb *MrbState, cc *callCache, a int, recv Value) int {
	return invokeTranslate(mrb, cc, a, recv, false)
}

func invokeTranslate(mrb *MrbState, cc *callCache, a int, recv Value, view bool) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	regs := mrb.c.stack[base:]
	kw := cc.argc != 1
	def := undefValue
	if kw {
		def = regs[3]
	}
	if !kw || mrb.trDefaultArg(regs[2], def) {
		if v, ok := mrb.trCall(recv, cc.mid, regs[1], def, view); ok {
			if mrb.exc != nil {
				return stRaise
			}
			mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a] = v
			return stNext
		}
	}
	if !kw {
		return fallbackErbInvoker(mrb, cc, a, recv)
	}
	if idiomCounting {
		mrb.countIdiomFallback()
	}
	kind := sendNormal
	if cc.m.Vis != VisPublic {
		kind = sendSelf
	}
	return mrb.vmSendFrom(kind, a, cc.mid, uint16(cc.argc), false, nil, cc)
}
