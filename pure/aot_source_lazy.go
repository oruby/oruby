package pure

// Lazy source frames: a compiled program built with lazy source frames
// (compiler LazySourceFrames) pushes nothing per call. Its framed functions
// register once, at package initialization, their file and label and a
// table from generated Go line to Ruby line (AotSourceFuncs); the frames
// are recovered from the Go stack (runtime.Callers) only when something
// reads them: a backtrace, caller, caller_locations, __dir__.
//
// Port of: (none; oruby AOT support)

import (
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

// AotSourceFunc is one compiled function with a source frame: the function
// (its Go value, for its name), its AotSourceMeta id, and Lines: pairs of
// (generated Go line where a Ruby line starts, that Ruby line), ascending.
type AotSourceFunc struct {
	Fn    any
	Meta  uint32
	Lines []int32
}

var aotLazySrc struct {
	sync.Mutex
	pending []AotSourceFunc
	byName  atomic.Pointer[map[string]*AotSourceFunc] // replaced, never changed in place
	active  atomic.Bool
}

// AotSourceFuncs registers compiled functions for lazy source frames
// (generated code calls it from package init).
func AotSourceFuncs(list []AotSourceFunc) {
	m := &aotLazySrc
	m.Lock()
	m.pending = append(m.pending, list...)
	m.byName.Store(nil) // resolved again with these
	m.Unlock()
	m.active.Store(true)
}

// aotLazyFrames reports whether compiled code records its frames lazily.
// It is one switch for the process: a binary is compiled in one mode, and
// in lazy mode no frames are read from c.aotFrames.
func aotLazyFrames() bool { return aotLazySrc.active.Load() }

// aotLazyNames is the registered functions by Go function name (resolved
// on first use: names come from the runtime's symbol table).
func aotLazyNames() map[string]*AotSourceFunc {
	m := &aotLazySrc
	if p := m.byName.Load(); p != nil {
		return *p
	}
	m.Lock()
	defer m.Unlock()
	if p := m.byName.Load(); p != nil {
		return *p
	}
	names := make(map[string]*AotSourceFunc, len(m.pending))
	for i := range m.pending {
		f := &m.pending[i]
		if fn := runtime.FuncForPC(reflect.ValueOf(f.Fn).Pointer()); fn != nil {
			names[fn.Name()] = f
		}
	}
	m.byName.Store(&names)
	return names
}

// rubyLine is the Ruby line of generated Go line goLine.
func (f *AotSourceFunc) rubyLine(goLine int) int {
	n := len(f.Lines) / 2
	i := sort.Search(n, func(i int) bool { return int(f.Lines[2*i]) > goLine })
	if i == 0 {
		if n == 0 {
			return 0
		}
		return int(f.Lines[1])
	}
	return int(f.Lines[2*(i-1)+1])
}

// srcItem is one frame of the Ruby stack, innermost first: a compiled
// frame (src) running above VM frame ci, or VM frame ci itself (vm).
type srcItem struct {
	src rubySourceFrame
	ci  int32
	vm  bool
}

// sourceItems is the Ruby stack of the current context, innermost first:
// compiled frames and VM frames in call order.
func (mrb *MrbState) sourceItems() []srcItem {
	if aotLazyFrames() {
		return mrb.lazySourceItems()
	}
	return mrb.eagerSourceItems()
}

// noCompiledFrames reports that sourceItems would give VM frames alone. (Not
// aot.depth: it counts calls between compiled methods, so a compiled body
// that the VM called, or the program's own, runs at depth 0.)
func (mrb *MrbState) noCompiledFrames() bool {
	if aotLazyFrames() {
		return aotSourceMetas.list.Load() == nil
	}
	return len(mrb.c.aotFrames) == 0
}

// eagerSourceItems merges the compiled frames AotSourcePushMeta recorded
// with the VM frames.
func (mrb *MrbState) eagerSourceItems() []srcItem {
	c := mrb.c
	items := make([]srcItem, 0, c.ci+1+len(c.aotFrames))
	aot := len(c.aotFrames) - 1
	for aot >= 0 && int(c.aotFrames[aot].ci) > c.ci {
		aot--
	}
	for i := c.ci; i >= 0; i-- {
		for aot >= 0 && int(c.aotFrames[aot].ci) == i {
			items = append(items, srcItem{src: c.aotFrames[aot].source(), ci: int32(i)})
			aot--
		}
		items = append(items, srcItem{ci: int32(i), vm: true})
	}
	return items
}

// directPushers are the Go functions that push a cinfoDirect frame (for a
// call from Go) and then run it: through vmExec, through one another
// (callFoundMethodKw → runFrame), or themselves (a Go method or a compiled
// block).
var directPushers = map[string]bool{
	"runFrame": true, "callFoundMethodKw": true, "CallProcKw": true,
	"aotCallFramed": true, "aotCallFramedKwPairs": true,
}

// lazySourceItems recovers the compiled frames from the Go stack. VM frames
// are assigned by the Go frames that run them: vmExec runs the VM frames
// from the top down to the one it was entered with (a cinfoDirect or
// cinfoSkip frame). A directPushers function holds the cinfoDirect frame it
// pushed unless the Go frame just inside it is vmExec or another of them,
// which took it: so a frame pushed and not yet run (an error before the
// call) is held too. A compiled frame runs above the VM frame that is
// current when it is reached.
func (mrb *MrbState) lazySourceItems() []srcItem {
	c := mrb.c
	pcs := make([]uintptr, 128)
	var n int
	for {
		n = runtime.Callers(2, pcs)
		if n < len(pcs) {
			break
		}
		pcs = make([]uintptr, 2*len(pcs))
	}
	byName := aotLazyNames()
	var metas []aotSourceMeta
	if l := aotSourceMetas.list.Load(); l != nil {
		metas = *l
	}
	items := make([]srcItem, 0, c.ci+1+n/4)
	cursor := c.ci
	took := false // the Go frame just inside took the current cinfoDirect frame
	frames := runtime.CallersFrames(pcs[:n])
	for {
		fr, more := frames.Next()
		name := fr.Function
		inner := took
		took = false
		method := ""
		if i := strings.LastIndex(name, "/pure.(*MrbState)."); i >= 0 {
			method = name[i+len("/pure.(*MrbState)."):]
		}
		switch {
		case method == "vmExec":
			for cursor >= 0 {
				cci := c.cis[cursor].cci
				items = append(items, srcItem{ci: int32(cursor), vm: true})
				cursor--
				if cci != cinfoNone {
					break
				}
			}
			took = true
		case directPushers[method]:
			if !inner && cursor >= 0 && c.cis[cursor].cci == cinfoDirect {
				items = append(items, srcItem{ci: int32(cursor), vm: true})
				cursor--
			}
			took = true
		default:
			f := byName[name]
			for f == nil {
				// a Go closure inside a compiled function (pkg.IRep_1.func2)
				// runs in that function's frame
				i := strings.LastIndex(name, ".func")
				if i < 0 || i < strings.LastIndexByte(name, '/') {
					break
				}
				name = name[:i]
				f = byName[name]
			}
			if f != nil && int(f.Meta) < len(metas) {
				k := metas[f.Meta]
				items = append(items, srcItem{src: rubySourceFrame{file: k.file, line: f.rubyLine(fr.Line), label: k.label}, ci: int32(cursor)})
			}
		}
		if !more {
			break
		}
	}
	for ; cursor >= 0; cursor-- {
		items = append(items, srcItem{ci: int32(cursor), vm: true})
	}
	return items
}

// vmSourceFrame is the source frame of VM frame i, false for one that runs
// no bytecode.
func (mrb *MrbState) vmSourceFrame(i int) (rubySourceFrame, bool) {
	ci := mrb.c.cis[i]
	if ci.proc == nil || ci.proc.irep == nil {
		return rubySourceFrame{}, false
	}
	ir := ci.proc.irep
	pc := ci.pc - 1
	if cd := mrb.irepCode(ir); cd != nil {
		pc = cd.byteAddr(pc)
	}
	pc = max(pc, 0)
	frame := rubySourceFrame{file: ir.Filename(pc), line: ir.Line(pc)}
	if ci.mid != 0 {
		frame.label = mrb.Name(ci.mid)
	}
	return frame, true
}

// compiledRoot reports whether the outermost frame of items is compiled
// code running at VM frame 0 (a compiled program's main).
func compiledRoot(items []srcItem) bool {
	for i := len(items) - 1; i >= 0; i-- {
		if !items[i].vm {
			return items[i].ci == 0
		}
	}
	return false
}
