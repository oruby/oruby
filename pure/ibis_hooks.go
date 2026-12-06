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
