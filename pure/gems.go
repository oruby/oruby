// Go-gem registry and Kernel#require.
// Port of: none (oruby's gems.go)

package pure

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

type InitError struct {
	Err error
}

func (e *InitError) Error() string {
	if e == nil || e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

var (
	gemsMu   sync.RWMutex
	gems     = make(map[string]func(*MrbState) interface{})
	lazyGems = make(map[string]func(*MrbState) interface{})
	// gemAliases marks lazyGems entries made by GemAlias: a gem registered
	// under the same name (the feature itself, e.g. goext/erb's erb/escape)
	// takes their place, in either registration order
	gemAliases = make(map[string]bool)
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
	if _, dup := lazyGems[name]; dup && !gemAliases[name] {
		panic("lazy gem register called twice for gem " + name)
	}
	if _, dup := gems[name]; dup {
		panic("gem register called twice for gem " + name)
	}
	delete(gemAliases, name)
	lazyGems[name] = initFn
}

// fallbackGems are Go gems that only stand in for a Ruby library: a mounted
// bundle's copy of it is required instead (MarkFallbackGem).
var fallbackGems = map[string]bool{}

// MarkFallbackGem marks Go gem name as a stand-in: require prefers a
// mounted bundle's library of that name (logger, ostruct: partial Go
// versions of pure-Ruby libraries an app's bundle carries complete).
func MarkFallbackGem(name string) {
	gemsMu.Lock()
	defer gemsMu.Unlock()
	fallbackGems[name] = true
}

// GemAlias registers a require alias pointing to target. A gem registered
// under name itself takes precedence over the alias.
func GemAlias(name, target string) {
	if name == "" {
		panic("error - empty name not allowed")
	}
	gemsMu.Lock()
	defer gemsMu.Unlock()
	_, lazy := lazyGems[name]
	_, eager := gems[name]
	if eager || lazy && !gemAliases[name] {
		return
	}
	if lazy {
		panic("gem alias registered twice for " + name)
	}
	gemAliases[name] = true
	lazyGems[name] = func(mrb *MrbState) interface{} {
		if _, err := mrb.Resolve(target); err != nil {
			panic(fmt.Sprintf("gem alias %v: %v", name, err))
		}
		return nil
	}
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

// Require loads a registered Go gem or mounted orb entry by name.
func (mrb *MrbState) Require(name string) (bool, error) {
	if loaded, err := mrb.featureLoaded(name); loaded || err != nil {
		return false, err
	}
	gemsMu.RLock()
	_, isGem := gems[name]
	if !isGem {
		_, isGem = lazyGems[name]
	}
	fallback := fallbackGems[name]
	gemsMu.RUnlock()
	if isGem && fallback {
		// a stand-in for a library a mounted bundle may carry: the bundle's
		// own copy wins (a newer bundled gem wins, as for oruby's own gems)
		if ok, err, handled := mrb.requireFromOrbs(name); handled {
			if err == nil {
				mrb.features[name] = nil
			}
			return ok, err
		}
	}
	if isGem {
		return mrb.Resolve(name)
	}
	if ok, err, handled := mrb.requireFromOrbs(name); handled {
		return ok, err
	}
	return mrb.Resolve(name)
}

// featureLoaded reports whether name is loaded, or being loaded by this
// thread (a circular require). When another thread is loading it, it waits
// for that to end: a require that raised there is this thread's to do again.
func (mrb *MrbState) featureLoaded(name string) (bool, error) {
	for {
		if _, ok := mrb.features[name]; !ok {
			return false, nil
		}
		t := mrb.loading[name]
		if t == nil || t == mrb.c.thread {
			return true, nil
		}
		if _, err := mrb.waitThreadFor(threadWait{ready: func() bool { return mrb.loading[name] != t }}); err != nil {
			return false, err
		}
	}
}

// loadFeature runs load as the require of names, which are loaded features
// from now on, unless it fails.
func (mrb *MrbState) loadFeature(names []string, load func() error) error {
	if mrb.loading == nil {
		mrb.loading = map[string]*rubyThread{}
	}
	for _, n := range names {
		mrb.features[n] = nil
		mrb.loading[n] = mrb.c.thread
	}
	done := false
	defer func() { // also when a killed thread unwinds
		for _, n := range names {
			delete(mrb.loading, n)
			if !done {
				delete(mrb.features, n)
			}
		}
	}()
	err := load()
	done = err == nil
	return err
}

func (mrb *MrbState) requireFromOrbs(name string) (bool, error, bool) {
	if len(mrb.orbs) == 0 {
		return false, nil, false
	}
	if strings.IndexByte(name, '\\') >= 0 {
		name = strings.ReplaceAll(name, "\\", "/")
	}
	hasExt := strings.HasSuffix(name, ".rb") || strings.HasSuffix(name, ".mrb")
	loadEntry := func(orb *OrbFile, e *OrbEntry) (bool, error, bool) {
		root := orb.MountRoot
		if root == "" {
			root = "/@orb/0"
		}
		vp := root + "/" + e.Path
		if loaded, err := mrb.featureLoaded(vp); loaded || err != nil {
			return false, err, true
		}
		err := mrb.loadFeature([]string{vp, name}, func() (err error) {
			if fn := orb.aot[e.Path]; fn != nil {
				_, err = fn(mrb)
			} else if e.Kind == orbKindRuby {
				_, err = mrb.EvalString(string(orb.EntryData(e)), vp, 1, mrb.topSelf, mrb.objectClass)
			} else {
				_, err = mrb.loadOrbIrep(orb.EntryData(e))
			}
			return err
		})
		return err == nil, err, true
	}
	tryOrb := func(orb *OrbFile, raw string) (bool, error, bool) {
		rel := NormalizeOrbPath(raw)
		if e, ok := orb.Lookup(rel); ok && (e.Kind == orbKindMrb || e.Kind == orbKindRuby) {
			return loadEntry(orb, e)
		}
		if !hasExt {
			if e, ok := orb.Lookup(rel + ".rb"); ok && (e.Kind == orbKindMrb || e.Kind == orbKindRuby) {
				return loadEntry(orb, e)
			}
			if e, ok := orb.Lookup(rel + ".mrb"); ok && (e.Kind == orbKindMrb || e.Kind == orbKindRuby) {
				return loadEntry(orb, e)
			}
		}
		return false, nil, false
	}
	// a feature name is searched in the bundle's load path directories
	// ($LOAD_PATH order: the bundle's lib first, then the gems' lib dirs)
	if !strings.HasPrefix(name, "/") && !strings.HasPrefix(name, "./") && !strings.HasPrefix(name, "../") {
		if lp := mrb.GetGV("$LOAD_PATH"); lp.Type() == MrbTTArray {
			for _, entry := range lp.ary().slice() {
				if entry.Type() != MrbTTString {
					continue
				}
				dir := string(entry.str().bytes())
				for _, orb := range mrb.orbs {
					if root := orb.MountRoot; root != "" && (dir == root || strings.HasPrefix(dir, root+"/")) {
						if ok, err, handled := tryOrb(orb, strings.TrimPrefix(dir, root)+"/"+name); handled {
							return ok, err, true
						}
					}
				}
			}
		}
	}
	// a virtual path (/@orb/<n>/...) or a path relative to the bundle root
	p := name
	for _, prefix := range []string{"/@orb/0/", "/@orb/", OrbVirtualRoot + "/0/", OrbVirtualRoot + "/"} {
		p = strings.TrimPrefix(p, prefix)
	}
	for _, orb := range mrb.orbs {
		rel := p
		if root := orb.MountRoot; root != "" && strings.HasPrefix(name, root+"/") {
			rel = strings.TrimPrefix(name, root+"/")
		}
		if ok, err, handled := tryOrb(orb, rel); handled {
			return ok, err, true
		}
	}
	return false, nil, false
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

// loadOrbIrep runs a mounted bundle's bytecode under its virtual path: the
// file name it was compiled under (relative) becomes /@orb/<n>/... in its
// debug info and in its __FILE__ literals, as a required file's full path
// is in MRI (caller_locations' path, Zeitwerk's for_gem, backtraces).
func (mrb *MrbState) loadOrbIrep(bin []byte) (Value, error) {
	var ir *Irep
	if mrb.shared != nil {
		scope := ""
		switch len(mrb.orbs) {
		case 0:
			scope = "orb:0"
		case 1:
			scope = "orb:1"
		case 2:
			scope = "orb:2"
		default:
			scope = fmt.Sprintf("orb:%d", len(mrb.orbs))
		}
		var err error
		ir, err = mrb.shared.getOrLoadIrep(scope, bin, func(loaded *Irep) {
			if old := loaded.FirstFilename(); old != "" {
				if vp := mrb.orbSourcePath(old); vp != old {
					relocateIrep(loaded, old, vp)
				}
			}
		})
		if err != nil {
			return nilValue, err
		}
	} else {
		lb, err := ReadIrep(mrb.SymbolTable, bin)
		if err != nil {
			return nilValue, err
		}
		if old := lb.Irep.FirstFilename(); old != "" {
			if vp := mrb.orbSourcePath(old); vp != old {
				relocateIrep(lb.Irep, old, vp)
			}
		}
		ir = lb.Irep
	}
	res, err := mrb.RunIrep(ir)
	mrb.clearIrepCode(ir)
	return res, err
}

// relocateIrep renames file from to to in ir and its children: the debug
// info's file names and the pool strings equal to from (__FILE__).
func relocateIrep(ir *Irep, from, to string) {
	if ir.lazyDebug != nil && ir.Debug == nil {
		ir.lazyDebug.relocateFrom = from
		ir.lazyDebug.relocateTo = to
	} else if ir.Debug != nil {
		for i := range ir.Debug.Files {
			f := &ir.Debug.Files[i]
			if f.Filename == from {
				f.Filename = to
			}
		}
	}
	for i := range ir.Pool {
		if p := &ir.Pool[i]; (p.Type == PoolStr || p.Type == PoolSStr) && string(p.Str) == from {
			p.Str = []byte(to)
		}
	}
	for _, r := range ir.Reps {
		if r != nil {
			relocateIrep(r, from, to)
		}
	}
}

// orbSourcePath is the virtual path of a file name a mounted bundle's code
// was compiled under, or file itself.
func (mrb *MrbState) orbSourcePath(file string) string {
	if vp, ok := mrb.orbSourcePaths[file]; ok {
		return vp
	}
	return file
}

// MountOrbBytes mounts an in-memory .orb bundle at /@orb/<n> and adds its
// virtual load paths to $LOAD_PATH, its lib first, so the bundle's packed
// bundler/setup is the one required (orb.go's MountOrb).
func (mrb *MrbState) MountOrbBytes(name string, data []byte) (*OrbFile, error) {
	var orb *OrbFile
	var err error
	if mrb.shared != nil {
		orb, err = mrb.shared.getOrParseOrb(name, data)
	} else {
		orb, err = ParseOrb(name, data)
	}
	if err != nil {
		return nil, err
	}
	orb.MountRoot = fmt.Sprintf("/@orb/%d", len(mrb.orbs))
	mrb.orbs = append(mrb.orbs, orb)
	if mrb.orbSourcePaths == nil {
		mrb.orbSourcePaths = make(map[string]string)
	}
	for _, e := range orb.Entries {
		if e.Kind != orbKindMrb && e.Kind != orbKindRuby {
			continue
		}
		vp := orb.MountRoot + "/" + e.Path
		if _, seen := mrb.orbSourcePaths[e.Path]; !seen {
			mrb.orbSourcePaths[e.Path] = vp
		}
		if rb := strings.TrimSuffix(e.Path, ".mrb") + ".rb"; strings.HasSuffix(e.Path, ".mrb") {
			if _, seen := mrb.orbSourcePaths[rb]; !seen {
				mrb.orbSourcePaths[rb] = orb.MountRoot + "/" + rb
			}
		}
	}
	lp := mrb.GVGet(mrb.Intern("$LOAD_PATH"))
	if lp.Type() != MrbTTArray {
		return orb, nil
	}
	existing := map[string]bool{}
	for _, v := range lp.ary().slice() {
		if v.Type() == MrbTTString {
			existing[string(v.str().bytes())] = true
		}
	}
	vlib := orb.MountRoot + "/lib"
	for _, vp := range orb.VirtualLoadPaths() {
		if vp == vlib {
			mrb.AryUnshift(lp, mrb.StrNew(vp))
		} else if !existing[vp] {
			mrb.AryPush(lp, mrb.StrNew(vp))
		}
	}
	return orb, nil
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
			vals[i] = mrb.Value(x)
		}
	}
	self := recv.Value()
	mid := mrb.Intern(name)
	method, owner := mrb.FindMethod(mrb.ClassOf(self), mid)
	if len(vals) == 0 && self.IsString() && mrb.exc == nil {
		switch method.special {
		case methodStrBytesize:
			return IntValue(int64(len(self.str().bytes())))
		case methodStrToS:
			if realClass(mrb.basicClass(self.basic())) == mrb.stringClass {
				return self
			}
		case methodStrEmptyP:
			return BoolValue(len(self.str().bytes()) == 0)
		}
	}
	v, err := mrb.callFoundMethod(self, mid, method, owner, vals, nil)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}
