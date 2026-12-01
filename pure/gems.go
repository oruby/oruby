// Go-gem registry and Kernel#require.
// Port of: none (oruby's gems.go)

package pure

import (
	"fmt"
	"sort"
	"sync"
)

var (
	gemsMu   sync.RWMutex
	gems     = make(map[string]func(*MrbState) interface{})
	lazyGems = make(map[string]func(*MrbState) interface{})
)

// Gem registers an eagerly initialized Go gem under name.
func Gem(name string, initFn func(*MrbState) interface{}) {
	if name == "" {
		panic("error - empty name not allowed")
	}
	gemsMu.Lock()
	defer gemsMu.Unlock()
	if _, dup := gems[name]; dup {
		panic("gem register called twice for gem " + name)
	}
	if _, dup := lazyGems[name]; dup {
		panic("lazy gem register called twice for gem " + name)
	}
	gems[name] = initFn
}

// LazyGem registers a Go gem initialized on first `require name`.
func LazyGem(name string, initFn func(*MrbState) interface{}) {
	if name == "" {
		panic("error - empty name not allowed")
	}
	gemsMu.Lock()
	defer gemsMu.Unlock()
	if _, dup := lazyGems[name]; dup {
		panic("lazy gem register called twice for gem " + name)
	}
	if _, dup := gems[name]; dup {
		panic("gem register called twice for gem " + name)
	}
	lazyGems[name] = initFn
}

// GemAlias registers a require alias pointing to target.
func GemAlias(name, target string) {
	LazyGem(name, func(mrb *MrbState) interface{} {
		if _, err := mrb.Resolve(target); err != nil {
			panic(fmt.Sprintf("gem alias %v: %v", name, err))
		}
		return nil
	})
}

// GemNames lists all registered Go gem names, sorted.
func GemNames() []string {
	gemsMu.RLock()
	defer gemsMu.RUnlock()
	names := make([]string, 0, len(gems)+len(lazyGems))
	for n := range gems {
		names = append(names, n)
	}
	for n := range lazyGems {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// GemExists reports whether an eager Go gem is registered under name.
func GemExists(name string) bool {
	gemsMu.RLock()
	defer gemsMu.RUnlock()
	_, ok := gems[name]
	return ok
}

func sortedGemNames() []string {
	gemsMu.RLock()
	defer gemsMu.RUnlock()
	names := make([]string, 0, len(gems))
	for k := range gems {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// GemData returns the state data registered by gem name.
func (mrb *MrbState) GemData(name string) interface{} {
	return mrb.features[name]
}

// Resolve initializes gem name if not already loaded.
func (mrb *MrbState) Resolve(name string) (bool, error) {
	if name == "" {
		return false, mrb.errorf(mrb.argumentError, "error - empty feature name")
	}
	if _, loaded := mrb.features[name]; loaded {
		return false, nil
	}
	gemsMu.RLock()
	initFn, ok := gems[name]
	if !ok {
		initFn, ok = lazyGems[name]
	}
	gemsMu.RUnlock()
	if !ok {
		return false, mrb.errorf(mrb.loadError, "cannot load such file -- %s", name)
	}
	mrb.features[name] = nil
	data := initFn(mrb)
	if err, ok := data.(error); ok {
		delete(mrb.features, name)
		return false, err
	}
	mrb.features[name] = data
	return true, nil
}

// Require loads a registered Go gem by name.
func (mrb *MrbState) Require(name string) (bool, error) {
	return mrb.Resolve(name)
}

func (mrb *MrbState) FeatureAdd(name string) {
	if mrb.features != nil {
		mrb.features[name] = nil
	}
}

func (mrb *MrbState) GemAvailable(name string) bool {
	gemsMu.RLock()
	defer gemsMu.RUnlock()
	if _, ok := gems[name]; ok {
		return true
	}
	_, ok := lazyGems[name]
	return ok
}

func (mrb *MrbState) MountOrbBytes(_ string, _ []byte) (*OrbFile, error) {
	return nil, nil
}

func (mrb *MrbState) initGems() {
	for _, name := range sortedGemNames() {
		if _, err := mrb.Resolve(name); err != nil {
			panic("pure: init gem " + name + ": " + err.Error())
		}
	}
}

// String returns the string representation of v (calling to_s if needed).
func (mrb *MrbState) String(v Value) string {
	if v.Type() == MrbTTString {
		return v.String()
	}
	b, err := mrb.objAsString(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// StringValue returns a Ruby String from a Go string.
func (mrb *MrbState) StringValue(s string) Value { return mrb.StrNew(s) }

// BytesValue returns a Ruby String from a Go byte slice.
func (mrb *MrbState) BytesValue(b []byte) Value { return mrb.StrNewBytes(b) }

// Call invokes method name on recv, raising any Ruby error on mrb.
func (mrb *MrbState) Call(recv MrbValue, name string, args ...any) Value {
	vals := make([]Value, len(args))
	for i, a := range args {
		switch x := a.(type) {
		case Value:
			vals[i] = x
		case MrbValue:
			vals[i] = x.Value()
		case string:
			vals[i] = mrb.StrNew(x)
		case []byte:
			vals[i] = mrb.StrNewBytes(x)
		case int:
			vals[i] = IntValue(int64(x))
		case int64:
			vals[i] = IntValue(x)
		case float64:
			vals[i] = FloatValue(x)
		case bool:
			vals[i] = BoolValue(x)
		case nil:
			vals[i] = nilValue
		default:
			vals[i] = mrb.StrNew(fmt.Sprint(x))
		}
	}
	v, err := mrb.Funcall(recv.Value(), name, vals...)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}
