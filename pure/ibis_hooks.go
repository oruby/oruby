package pure

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// IbisHook runs once per MrbState after the application boots (before serving requests).
type IbisHook func(mrb *MrbState) error

type ibisHookEntry struct {
	name string
	fn   IbisHook
}

var (
	ibisHooksMu sync.Mutex
	ibisHooks   []ibisHookEntry
)

func init() {
	LazyGem("ibis/hooks", func(mrb *MrbState) any {
		if err := mrb.RunIbisBootHooks(); err != nil {
			return mrb.RaiseError(err)
		}
		return nil
	})
}

// RegisterIbisBootHook registers a per-app Go optimization hook to run once after boot.
func RegisterIbisBootHook(name string, fn IbisHook) {
	if fn == nil {
		return
	}
	ibisHooksMu.Lock()
	ibisHooks = append(ibisHooks, ibisHookEntry{name: name, fn: fn})
	ibisHooksMu.Unlock()
}

// RunIbisBootHooks executes all registered boot hooks once for this MrbState.
func (mrb *MrbState) RunIbisBootHooks() error {
	if mrb.ibisHooksRan {
		return nil
	}
	mrb.ibisHooksRan = true
	ibisHooksMu.Lock()
	hooks := append([]ibisHookEntry(nil), ibisHooks...)
	ibisHooksMu.Unlock()
	// What a hook made is garbage once it returns: values left in the arena
	// would live, and be walked by every minor collection, for good.
	ai := len(mrb.gcArena)
	for _, h := range hooks {
		err := h.fn(mrb)
		mrb.gcArena = mrb.gcArena[:ai]
		if err != nil {
			return fmt.Errorf("ibis boot hook %s: %w", h.name, err)
		}
	}
	return nil
}

type ibisTTLEntry struct {
	val     Value
	expires time.Time
}

// IbisTTLTable is a per-MrbState TTL cache for Ruby Values with explicit GC rooting.
type IbisTTLTable struct {
	entries map[string]ibisTTLEntry
}

// NewIbisTTLTable creates an empty IbisTTLTable.
func NewIbisTTLTable() *IbisTTLTable {
	return &IbisTTLTable{entries: make(map[string]ibisTTLEntry)}
}

// Get returns a cached Value if present and unexpired.
func (t *IbisTTLTable) Get(key string) (Value, bool) {
	e, ok := t.entries[key]
	if !ok {
		return nilValue, false
	}
	if time.Now().After(e.expires) {
		return nilValue, false
	}
	return e.val, true
}

// Set stores v under key for ttl, keeping v rooted across FullGC.
func (t *IbisTTLTable) Set(mrb *MrbState, key string, v Value, ttl time.Duration) {
	if prev, ok := t.entries[key]; ok {
		mrb.GCUnregister(prev.val)
	}
	mrb.GCRegister(v)
	t.entries[key] = ibisTTLEntry{val: v, expires: time.Now().Add(ttl)}
}

// Clear removes all cached entries and releases their GC roots.
func (t *IbisTTLTable) Clear(mrb *MrbState) {
	for k, e := range t.entries {
		mrb.GCUnregister(e.val)
		delete(t.entries, k)
	}
}

// IbisWrapClassMethodCache wraps a 1-arg class method on owner (e.g. "Branding", "find_by_host")
// with a fast Go TTL cache keyed by normalized String/Symbol argument, calling the original
// Ruby method on miss. If invalidateHook is non-empty (e.g. "after_commit") and owner responds
// to it, a callback is registered to clear the cache on model writes.
func (mrb *MrbState) IbisWrapClassMethodCache(owner, methodName string, ttl time.Duration, invalidateHook string) error {
	cls, _ := resolveSnapshotOwner(mrb, owner)
	if cls == nil {
		return nil
	}
	sc, err := mrb.SingletonClass(cls.Value())
	if err != nil || sc == nil {
		return err
	}
	mid := mrb.Intern(methodName)
	orig, found := mrb.FindMethod(sc, mid)
	if found != sc || !orig.Defined() {
		return nil
	}
	origName := "__ibis_orig_" + methodName
	origSym := mrb.Intern(origName)
	mrb.DefineMethodRaw(sc, origSym, orig)
	if orig.Proc != nil {
		mrb.GCRegister(orig.Proc.Value())
	}

	tbl := NewIbisTTLTable()
	mrb.DefineMethodV(sc, methodName, func(m *MrbState, self Value) Value {
		arg := m.GetArgsFirst()
		var key string
		if arg.IsNil() {
			key = ""
		} else {
			switch arg.Type() {
			case MrbTTString:
				key = strings.ToLower(strings.TrimSpace(arg.String()))
			case MrbTTSymbol:
				key = strings.ToLower(strings.TrimSpace(m.Name(arg.Sym())))
			default:
				res, err := m.Funcall(self, origName, arg)
				if err != nil {
					return m.RaiseError(err)
				}
				return res
			}
		}
		if v, ok := tbl.Get(key); ok {
			return v
		}
		res, err := m.Funcall(self, origName, arg)
		if err != nil {
			return m.RaiseError(err)
		}
		tbl.Set(m, key, res, ttl)
		return res
	}, ArgsReq(1))

	if invalidateHook != "" && mrb.RespondTo(cls.Value(), mrb.Intern(invalidateHook)) {
		clearName := "__ibis_clear_" + methodName + "_cache__"
		clearSym := mrb.Intern(clearName)
		mrb.DefineMethodV(cls, clearName, func(m *MrbState, self Value) Value {
			tbl.Clear(m)
			return nilValue
		}, ArgsAny())
		if _, err := mrb.Funcall(cls.Value(), invalidateHook, SymbolValue(clearSym)); err != nil {
			return err
		}
	}
	return nil
}

// IbisWrapZeroArgClassMethodCache wraps a 0-arg class method on owner (e.g. "Branding", "default")
// with a Go TTL cache, calling the original Ruby method on miss and clearing on invalidateHook.
func (mrb *MrbState) IbisWrapZeroArgClassMethodCache(owner, methodName string, ttl time.Duration, invalidateHook string) error {
	cls, _ := resolveSnapshotOwner(mrb, owner)
	if cls == nil {
		return nil
	}
	sc, err := mrb.SingletonClass(cls.Value())
	if err != nil || sc == nil {
		return err
	}
	mid := mrb.Intern(methodName)
	orig, found := mrb.FindMethod(sc, mid)
	if found != sc || !orig.Defined() {
		return nil
	}
	origName := "__ibis_orig_" + methodName
	mrb.DefineMethodRaw(sc, mrb.Intern(origName), orig)
	if orig.Proc != nil {
		mrb.GCRegister(orig.Proc.Value())
	}

	tbl := NewIbisTTLTable()
	mrb.DefineMethodV(sc, methodName, func(m *MrbState, self Value) Value {
		if v, ok := tbl.Get(""); ok {
			return v
		}
		res, err := m.Funcall(self, origName)
		if err != nil {
			return m.RaiseError(err)
		}
		tbl.Set(m, "", res, ttl)
		return res
	}, ArgsNone())

	if invalidateHook != "" && mrb.RespondTo(cls.Value(), mrb.Intern(invalidateHook)) {
		clearName := "__ibis_clear_" + methodName + "_cache__"
		clearSym := mrb.Intern(clearName)
		mrb.DefineMethodV(cls, clearName, func(m *MrbState, self Value) Value {
			tbl.Clear(m)
			return nilValue
		}, ArgsAny())
		if _, err := mrb.Funcall(cls.Value(), invalidateHook, SymbolValue(clearSym)); err != nil {
			return err
		}
	}
	return nil
}

// IbisInstallFastI18n wraps I18n.translate / I18n.t with a Go TTL cache for
// simple static key lookups (single Symbol/String key with optional static default:),
// falling back to the original Ruby implementation for all other call shapes.
func (mrb *MrbState) IbisInstallFastI18n(ttl time.Duration) error {
	cls, _ := resolveSnapshotOwner(mrb, "I18n")
	if cls == nil {
		return nil
	}
	sc, err := mrb.SingletonClass(cls.Value())
	if err != nil || sc == nil {
		return err
	}
	mid := mrb.Intern("translate")
	orig, found := mrb.FindMethod(sc, mid)
	if found != sc || !orig.Defined() {
		return nil
	}
	const origName = "__ibis_orig_translate"
	mrb.DefineMethodRaw(sc, mrb.Intern(origName), orig)
	if orig.Proc != nil {
		mrb.GCRegister(orig.Proc.Value())
	}

	symDefault := mrb.Intern("default")
	symLocale := mrb.Intern("locale")
	symScope := mrb.Intern("scope")
	symRaise := mrb.Intern("raise")
	tbl := NewIbisTTLTable()

	encodeStaticArg := func(m *MrbState, v Value) (string, bool) {
		if v.IsNil() {
			return "N", true
		}
		switch v.Type() {
		case MrbTTSymbol:
			return ":" + m.Name(v.Sym()), true
		case MrbTTString:
			return "s:" + v.String(), true
		case MrbTTTrue:
			return "T", true
		case MrbTTFalse:
			return "F", true
		case MrbTTArray:
			var sb strings.Builder
			sb.WriteByte('[')
			for i, el := range v.ary().slice() {
				if i > 0 {
					sb.WriteByte(',')
				}
				if el.IsNil() {
					sb.WriteByte('N')
					continue
				}
				switch el.Type() {
				case MrbTTSymbol:
					sb.WriteByte(':')
					sb.WriteString(m.Name(el.Sym()))
				case MrbTTString:
					sb.WriteString("s:")
					sb.WriteString(el.String())
				default:
					return "", false
				}
			}
			sb.WriteByte(']')
			return sb.String(), true
		default:
			return "", false
		}
	}

	extractKwKey := func(m *MrbState, kw Value) (string, string, bool) {
		if kw.IsNil() || kw.Type() != MrbTTHash {
			return "", "", true
		}
		h := kw.hash()
		if h.nlive == 0 {
			return "", "", true
		}
		if h.nlive > 4 || h.kind == hashMixed {
			return "", "", false
		}
		var defStr, scopeStr, locOverride, raiseStr string
		matched := 0
		if dv, ok := h.get(m, SymbolValue(symDefault)); ok {
			enc, ok2 := encodeStaticArg(m, dv)
			if !ok2 || (dv.Type() != MrbTTString && dv.Type() != MrbTTSymbol && dv.Type() != MrbTTArray && !dv.IsNil()) {
				return "", "", false
			}
			defStr = enc
			matched++
		}
		if sv, ok := h.get(m, SymbolValue(symScope)); ok {
			enc, ok2 := encodeStaticArg(m, sv)
			if !ok2 {
				return "", "", false
			}
			scopeStr = enc
			matched++
		}
		if lv, ok := h.get(m, SymbolValue(symLocale)); ok {
			enc, ok2 := encodeStaticArg(m, lv)
			if !ok2 || (lv.Type() != MrbTTSymbol && lv.Type() != MrbTTString) {
				return "", "", false
			}
			locOverride = enc
			matched++
		}
		if rv, ok := h.get(m, SymbolValue(symRaise)); ok {
			if rv.Type() != MrbTTTrue && rv.Type() != MrbTTFalse {
				return "", "", false
			}
			raiseStr, _ = encodeStaticArg(m, rv)
			matched++
		}
		if matched != int(h.nlive) {
			return "", "", false
		}
		return defStr + "\x00" + scopeStr + "\x00" + raiseStr, locOverride, true
	}

	fastTranslate := func(m *MrbState, self Value) Value {
		args := m.GetArgs()
		kw := m.GetArgsKw()
		if !kw.IsNil() && len(args) > 0 && args[len(args)-1] == kw {
			args = args[:len(args)-1]
		}
		blk := m.GetArgsBlock()
		var blkProc *RProc
		if blk.Type() == MrbTTProc {
			blkProc = blk.proc()
		}
		fallback := func() Value {
			res, err := m.FuncallArgvKw(self, m.Intern(origName), args, kw, blkProc)
			if err != nil {
				return m.RaiseError(err)
			}
			return res
		}
		if blkProc != nil || len(args) != 1 {
			return fallback()
		}
		keyVal := args[0]
		keyStr, okKey := encodeStaticArg(m, keyVal)
		if !okKey || (keyVal.Type() != MrbTTSymbol && keyVal.Type() != MrbTTString) {
			return fallback()
		}
		kwKey, locStr, okKw := extractKwKey(m, kw)
		if !okKw {
			return fallback()
		}
		if locStr == "" {
			locVal, err := m.Funcall(self, "locale")
			if err != nil {
				return m.RaiseError(err)
			}
			var okLoc bool
			locStr, okLoc = encodeStaticArg(m, locVal)
			if !okLoc {
				return fallback()
			}
		}
		cacheKey := "i18n\x00" + locStr + "\x00" + keyStr + "\x00" + kwKey
		if v, ok := tbl.Get(cacheKey); ok {
			return v
		}
		res := fallback()
		if m.exc == nil {
			tbl.Set(m, cacheKey, res, ttl)
		}
		return res
	}

	mrb.DefineMethodV(sc, "translate", fastTranslate, ArgsAny())
	mrb.AliasMethod(sc, mrb.Intern("t"), mid)

	// Also wrap ActionView::Helpers::TranslationHelper#translate / #t for static non-HTML, non-relative keys.
	if avMod, ok := mrb.objectClass.iv.get(mrb.Intern("ActionView")); ok && avMod.Type() == MrbTTModule {
		if hMod, ok := avMod.Class().iv.get(mrb.Intern("Helpers")); ok && hMod.Type() == MrbTTModule {
			if thMod, ok := hMod.Class().iv.get(mrb.Intern("TranslationHelper")); ok && thMod.Type() == MrbTTModule {
				thCls := thMod.Class()
				thMid := mrb.Intern("translate")
				if origTH, foundTH := mrb.FindMethod(thCls, thMid); foundTH == thCls && origTH.Defined() {
					const origTHName = "__ibis_orig_av_translate"
					mrb.DefineMethodRaw(thCls, mrb.Intern(origTHName), origTH)
					if origTH.Proc != nil {
						mrb.GCRegister(origTH.Proc.Value())
					}
					i18nVal := cls.Value()
					symVirtualPath := mrb.Intern("@virtual_path")
					fastAVTranslate := func(m *MrbState, self Value) Value {
						args := m.GetArgs()
						kw := m.GetArgsKw()
						if !kw.IsNil() && len(args) > 0 && args[len(args)-1] == kw {
							args = args[:len(args)-1]
						}
						blk := m.GetArgsBlock()
						var blkProc *RProc
						if blk.Type() == MrbTTProc {
							blkProc = blk.proc()
						}
						fallback := func() Value {
							res, err := m.FuncallArgvKw(self, m.Intern(origTHName), args, kw, blkProc)
							if err != nil {
								return m.RaiseError(err)
							}
							return res
						}
						if blkProc != nil || len(args) != 1 {
							return fallback()
						}
						keyVal := args[0]
						var rawKey string
						switch keyVal.Type() {
						case MrbTTSymbol:
							rawKey = m.Name(keyVal.Sym())
						case MrbTTString:
							rawKey = keyVal.String()
						default:
							return fallback()
						}
						if strings.HasSuffix(rawKey, "_html") || strings.HasSuffix(rawKey, ".html") {
							return fallback()
						}
						vpPrefix := ""
						if strings.HasPrefix(rawKey, ".") {
							vp := m.IVGet(self, symVirtualPath)
							if vp.Type() != MrbTTString {
								return fallback()
							}
							vpPrefix = vp.String()
						}
						kwKey, locStr, okKw := extractKwKey(m, kw)
						if !okKw {
							return fallback()
						}
						if locStr == "" {
							locVal, err := m.Funcall(i18nVal, "locale")
							if err != nil {
								return m.RaiseError(err)
							}
							var okLoc bool
							locStr, okLoc = encodeStaticArg(m, locVal)
							if !okLoc {
								return fallback()
							}
						}
						keyStr, _ := encodeStaticArg(m, keyVal)
						cacheKey := "av\x00" + locStr + "\x00" + vpPrefix + "\x00" + keyStr + "\x00" + kwKey
						if v, ok := tbl.Get(cacheKey); ok {
							return v
						}
						res := fallback()
						if m.exc == nil {
							tbl.Set(m, cacheKey, res, ttl)
						}
						return res
					}
					mrb.DefineMethodV(thCls, "translate", fastAVTranslate, ArgsAny())
					mrb.AliasMethod(thCls, mrb.Intern("t"), thMid)
				}
			}
		}
	}

	reloadMid := mrb.Intern("reload!")
	if origReload, foundR := mrb.FindMethod(sc, reloadMid); foundR == sc && origReload.Defined() {
		const origReloadName = "__ibis_orig_reload!"
		mrb.DefineMethodRaw(sc, mrb.Intern(origReloadName), origReload)
		if origReload.Proc != nil {
			mrb.GCRegister(origReload.Proc.Value())
		}
		mrb.DefineMethodV(sc, "reload!", func(m *MrbState, self Value) Value {
			tbl.Clear(m)
			res, err := m.Funcall(self, origReloadName)
			if err != nil {
				return m.RaiseError(err)
			}
			return res
		}, ArgsAny())
	}
	return nil
}
