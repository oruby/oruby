//go:build !oruby_pure

package oruby

// #include "go-mrb.h"
import "C"
import (
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)
import "errors"

// states is an immutable slice published through an atomic pointer: the
// callbacks that map a state index to its MrbState (every Go method call from
// the VM) read it without a lock, which an RWMutex would turn into a shared
// cache line bounced between cores. Writers (state open/close, rare) copy the
// slice under stateMu.
var (
	stateMu sync.Mutex
	states  atomic.Pointer[[]*MrbState]
)

func init() {
	s := make([]*MrbState, 1, 10)
	states.Store(&s)
}

// GetMrbState returns Go MrbState from C.mrb_state reference
func getMrbState(cmrb *C.struct_mrb_state) *MrbState {
	return getMrbStateIndex(int(C._mrb_get_idx(cmrb)))
}

// getMrbStateIndex returns the MrbState registered under idx.
func getMrbStateIndex(idx int) *MrbState {
	s := *states.Load()
	if idx < 0 || idx >= len(s) {
		panic("State index is out of range")
	}
	if s[idx] == nil {
		panic(errors.New("State does not exists"))
	}
	return s[idx]
}

func lookupMrbStateIndex(idx int) *MrbState {
	s := *states.Load()
	if idx <= 0 || idx >= len(s) {
		return nil
	}
	return s[idx]
}

// GetMrbState returns Go MrbState from C.mrb_state reference
func GetMrbState(cmrb uintptr) *MrbState {
	return getMrbStateIndex(int(C._cmrb_get_idx(C.uintptr_t(cmrb))))
}

func registerState(mrb *MrbState) {
	stateMu.Lock()
	old := *states.Load()
	next := make([]*MrbState, len(old), len(old)+1)
	copy(next, old)
	idx := 1
	for ; idx < len(next); idx++ {
		if next[idx] == nil {
			next[idx] = mrb
			break
		}
	}
	if idx == len(next) {
		next = append(next, mrb)
	}
	states.Store(&next)
	stateMu.Unlock()
	C._mrb_set_idx(mrb.p, C.mrb_int(idx))
}

func removeStateIndex(index int) {
	stateMu.Lock()
	defer stateMu.Unlock()
	old := *states.Load()
	next := make([]*MrbState, len(old))
	copy(next, old)
	next[index] = nil
	states.Store(&next)
}

func (mrb *MrbState) registerFunc(f interface{}) C.mrb_value {
	idx := mrb.registerFuncIndex(f)
	return C.mrb_fixnum_value((C.mrb_int)(idx))
}

// funcvalOf is the identity of a func value: its funcval. A top-level
// function has one funcval wherever it is named, a closure one per
// creation (so closures over different values stay apart).
func funcvalOf(f MrbFuncT) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&f))
}

// registerFuncIndex: a function registered again gets its first index, so
// the methods defined with it are one method definition (Method#== of
// aliases: Dir.getwd and Dir.pwd)
func (mrb *MrbState) registerFuncIndex(f interface{}) int {
	if cf, ok := f.(MrbFuncT); ok {
		return mrb.registerMrbFuncT(cf)
	}
	mrb.funcs = append(mrb.funcs, f)
	mrb.cfuncs = append(mrb.cfuncs, nil)
	return len(mrb.funcs) - 1
}

func (mrb *MrbState) registerMrbFuncT(f MrbFuncT) int {
	key := funcvalOf(f)
	if i, ok := mrb.funcIndex[key]; ok {
		return i
	}
	mrb.funcs = append(mrb.funcs, f)
	mrb.cfuncs = append(mrb.cfuncs, f)
	if mrb.funcIndex == nil {
		mrb.funcIndex = map[unsafe.Pointer]int{}
	}
	mrb.funcIndex[key] = len(mrb.cfuncs) - 1
	return len(mrb.cfuncs) - 1
}

// registerMrbFuncV registers an MrbFuncV; its index shares cfuncs' space (the
// cfuncs slot stays nil), a function registered again gets its first index.
func (mrb *MrbState) registerMrbFuncV(f MrbFuncV) int {
	key := *(*unsafe.Pointer)(unsafe.Pointer(&f))
	if i, ok := mrb.funcIndex[key]; ok {
		return i
	}
	mrb.funcs = append(mrb.funcs, f)
	mrb.cfuncs = append(mrb.cfuncs, nil)
	idx := len(mrb.cfuncs) - 1
	for len(mrb.vfuncs) <= idx {
		mrb.vfuncs = append(mrb.vfuncs, nil)
	}
	mrb.vfuncs[idx] = f
	if mrb.funcIndex == nil {
		mrb.funcIndex = map[unsafe.Pointer]int{}
	}
	mrb.funcIndex[key] = idx
	return idx
}

func (mrb *MrbState) getMrbFuncV(index uint) MrbFuncV {
	if index >= uint(len(mrb.vfuncs)) {
		return nil
	}
	return mrb.vfuncs[index]
}

func (mrb *MrbState) getFunc(index uint) (interface{}, error) {
	if index >= uint(len(mrb.funcs)) {
		return nil, errors.New("Function index is out of range")
	}

	return mrb.funcs[index], nil
}

func (mrb *MrbState) getMrbFuncT(index uint) MrbFuncT {
	if index >= uint(len(mrb.cfuncs)) {
		return nil
	}
	return mrb.cfuncs[index]
}

func (mrb *MrbState) setHook(p unsafe.Pointer, v interface{}) {
	mrb.Lock()
	defer mrb.Unlock()

	if v == nil {
		delete(mrb.hooks, p)
	} else {
		mrb.hooks[p] = v
		if _, ok := v.(Freer); ok {
			runtime.SetFinalizer(&v, func(v interface{}) {
				v.(Freer).Free()
			})
		}
	}
}

func (mrb *MrbState) getHook(p unsafe.Pointer) interface{} {
	mrb.Lock()
	defer mrb.Unlock()

	return mrb.hooks[p]
}
