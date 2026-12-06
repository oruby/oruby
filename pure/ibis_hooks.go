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
	for _, h := range hooks {
		if err := h.fn(mrb); err != nil {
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
	tbl := NewIbisTTLTable()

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
		var keyStr string
		switch keyVal.Type() {
		case MrbTTSymbol:
			keyStr = ":" + m.Name(keyVal.Sym())
		case MrbTTString:
			keyStr = "s:" + keyVal.String()
		default:
			return fallback()
		}
		var defStr string
		if !kw.IsNil() && kw.Type() == MrbTTHash {
			h := kw.hash()
			if h.nlive > 1 {
				return fallback()
			}
			if h.nlive == 1 {
				dv, ok := h.get(m, SymbolValue(symDefault))
				if !ok || (dv.Type() != MrbTTString && dv.Type() != MrbTTSymbol) {
					return fallback()
				}
				if dv.Type() == MrbTTSymbol {
					defStr = ":" + m.Name(dv.Sym())
				} else {
					defStr = "s:" + dv.String()
				}
			}
		}
		locVal, err := m.Funcall(self, "locale")
		if err != nil {
			return m.RaiseError(err)
		}
		var locStr string
		if locVal.Type() == MrbTTSymbol {
			locStr = m.Name(locVal.Sym())
		} else if locVal.Type() == MrbTTString {
			locStr = locVal.String()
		} else {
			return fallback()
		}
		_ = symLocale
		cacheKey := locStr + "\x00" + keyStr + "\x00" + defStr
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
