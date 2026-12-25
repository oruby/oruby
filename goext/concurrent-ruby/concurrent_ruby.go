//go:build !oruby_pure

package concurrentruby

import (
	"fmt"
	"os"
	"sync"
	"sync/atomic"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/rb"
	_ "github.com/oruby/oruby/gem/thread"
)

func init() {
	oruby.LazyGem("concurrent-ruby", initConcurrent)
	for _, alias := range []string{
		"concurrent",
		"concurrent/map",
		"concurrent/atomic/atomic_fixnum",
		"concurrent/atomic/atomic_boolean",
		"concurrent/atomic/atomic_reference",
		"concurrent/atomic/thread_local_var",
		"concurrent/atomic/read_write_lock",
	} {
		oruby.GemAlias(alias, "concurrent-ruby")
	}
}

func initConcurrent(mrb *oruby.MrbState) any {
	mod := mrb.DefineModule("Concurrent")
	mrb.ConstSet(mod, mrb.Intern("VERSION"), mrb.StrNew("1.3.5"))
	nullObj, _ := mrb.ObjNew(mrb.ObjectClass())
	_, _ = mrb.Funcall(nullObj, mrb.Intern("freeze"))
	mrb.ConstSet(mod, mrb.Intern("NULL"), nullObj)

	stdErr := mrb.ExcGet("StandardError")
	mrb.DefineClassUnder(mod, "IllegalOperationError", stdErr)
	mrb.DefineClassUnder(mod, "MultipleAssignmentError", stdErr)

	initAtomicFixnum(mrb, mod)
	initAtomicBoolean(mrb, mod)
	initAtomicReference(mrb, mod)
	initConcurrentMap(mrb, mod)
	initThreadLocalVar(mrb, mod)
	initReadWriteLock(mrb, mod)

	return nil
}

// ---------------------------------------------------------------------------
// Concurrent::AtomicFixnum
// ---------------------------------------------------------------------------

type atomicFixnum struct {
	v atomic.Int64
}

func initAtomicFixnum(mrb *oruby.MrbState, mod oruby.RClass) {
	c := mrb.DefineClassUnder(mod, "AtomicFixnum", mrb.ObjectClass())
	oruby.MrbSetInstanceTT(c, oruby.MrbTTCData)

	c.DefineMethod("initialize", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		af := &atomicFixnum{}
		args := mrb.GetArgs()
		if args.Len() > 0 {
			arg := args.Item(0)
			if !arg.IsInteger() {
				return mrb.Raise(mrb.EArgumentError(), "initial value must be an Integer")
			}
			af.v.Store(arg.Int64())
		}
		rb.Set(mrb, self, af)
		return self
	}, mrb.ArgsOpt(1))

	c.DefineMethod("value", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		af, _ := rb.Get[*atomicFixnum](mrb, self)
		return mrb.Int64Value(af.v.Load())
	}, mrb.ArgsNone())

	c.DefineMethod("value=", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		af, _ := rb.Get[*atomicFixnum](mrb, self)
		arg := mrb.GetArgsFirst()
		if !arg.IsInteger() {
			return mrb.Raise(mrb.EArgumentError(), "value must be an Integer")
		}
		af.v.Store(arg.Int64())
		return arg
	}, mrb.ArgsReq(1))

	c.DefineMethod("increment", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		af, _ := rb.Get[*atomicFixnum](mrb, self)
		delta := int64(1)
		args := mrb.GetArgs()
		if args.Len() > 0 {
			if !args.Item(0).IsInteger() {
				return mrb.Raise(mrb.EArgumentError(), "delta must be an Integer")
			}
			delta = args.Item(0).Int64()
		}
		return mrb.Int64Value(af.v.Add(delta))
	}, mrb.ArgsOpt(1))

	c.DefineMethod("decrement", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		af, _ := rb.Get[*atomicFixnum](mrb, self)
		delta := int64(1)
		args := mrb.GetArgs()
		if args.Len() > 0 {
			if !args.Item(0).IsInteger() {
				return mrb.Raise(mrb.EArgumentError(), "delta must be an Integer")
			}
			delta = args.Item(0).Int64()
		}
		return mrb.Int64Value(af.v.Add(-delta))
	}, mrb.ArgsOpt(1))

	c.DefineMethod("compare_and_set", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		af, _ := rb.Get[*atomicFixnum](mrb, self)
		args := mrb.GetArgs()
		expect, update := args.Item(0), args.Item(1)
		if !expect.IsInteger() || !update.IsInteger() {
			return mrb.Raise(mrb.EArgumentError(), "expected and update values must be Integers")
		}
		return mrb.BoolValue(af.v.CompareAndSwap(expect.Int64(), update.Int64()))
	}, mrb.ArgsReq(2))

	c.DefineMethod("update", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		af, _ := rb.Get[*atomicFixnum](mrb, self)
		blk := mrb.GetArgsBlock()
		if blk.IsNil() {
			return mrb.Raise(mrb.EArgumentError(), "no block given")
		}
		for {
			cur := af.v.Load()
			res, err := mrb.YieldE(blk, mrb.Int64Value(cur))
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !res.IsInteger() {
				return mrb.Raise(mrb.EArgumentError(), "block must return an Integer")
			}
			next := res.Int64()
			if af.v.CompareAndSwap(cur, next) {
				return mrb.Int64Value(next)
			}
		}
	}, mrb.ArgsBlock())
}

// ---------------------------------------------------------------------------
// Concurrent::AtomicBoolean
// ---------------------------------------------------------------------------

type atomicBoolean struct {
	v atomic.Bool
}

func initAtomicBoolean(mrb *oruby.MrbState, mod oruby.RClass) {
	c := mrb.DefineClassUnder(mod, "AtomicBoolean", mrb.ObjectClass())
	oruby.MrbSetInstanceTT(c, oruby.MrbTTCData)

	c.DefineMethod("initialize", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		ab := &atomicBoolean{}
		args := mrb.GetArgs()
		if args.Len() > 0 {
			ab.v.Store(args.Item(0).Bool())
		}
		rb.Set(mrb, self, ab)
		return self
	}, mrb.ArgsOpt(1))

	c.DefineMethod("value", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		ab, _ := rb.Get[*atomicBoolean](mrb, self)
		return mrb.BoolValue(ab.v.Load())
	}, mrb.ArgsNone())

	c.DefineMethod("value=", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		ab, _ := rb.Get[*atomicBoolean](mrb, self)
		b := mrb.GetArgsFirst().Bool()
		ab.v.Store(b)
		return mrb.BoolValue(b)
	}, mrb.ArgsReq(1))

	c.DefineMethod("true?", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		ab, _ := rb.Get[*atomicBoolean](mrb, self)
		return mrb.BoolValue(ab.v.Load())
	}, mrb.ArgsNone())

	c.DefineMethod("false?", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		ab, _ := rb.Get[*atomicBoolean](mrb, self)
		return mrb.BoolValue(!ab.v.Load())
	}, mrb.ArgsNone())

	c.DefineMethod("make_true", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		ab, _ := rb.Get[*atomicBoolean](mrb, self)
		return mrb.BoolValue(ab.v.CompareAndSwap(false, true))
	}, mrb.ArgsNone())

	c.DefineMethod("make_false", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		ab, _ := rb.Get[*atomicBoolean](mrb, self)
		return mrb.BoolValue(ab.v.CompareAndSwap(true, false))
	}, mrb.ArgsNone())
}

// ---------------------------------------------------------------------------
// Concurrent::AtomicReference
// ---------------------------------------------------------------------------

type atomicReference struct {
	cell oruby.RArray
}

func initAtomicReference(mrb *oruby.MrbState, mod oruby.RClass) {
	c := mrb.DefineClassUnder(mod, "AtomicReference", mrb.ObjectClass())
	oruby.MrbSetInstanceTT(c, oruby.MrbTTCData)
	valSym := mrb.Intern("@__val")
	numeric := mrb.ClassGetID(oruby.Sym_Numeric)
	nanSym := mrb.Intern("nan?")

	c.DefineMethod("initialize", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		v := mrb.NilValue()
		args := mrb.GetArgs()
		if args.Len() > 0 {
			v = args.Item(0)
		}
		cell := mrb.AryNewFromValues(v)
		if err := mrb.IVSet(self, valSym, cell); err != nil {
			return mrb.RaiseError(err)
		}
		rb.Set(mrb, self, &atomicReference{cell: cell})
		return self
	}, mrb.ArgsOpt(1))

	getFn := func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		ar, _ := rb.Get[*atomicReference](mrb, self)
		return mrb.AryRef(ar.cell, 0)
	}
	c.DefineMethod("get", getFn, mrb.ArgsNone())
	c.DefineMethod("value", getFn, mrb.ArgsNone())

	setFn := func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		ar, _ := rb.Get[*atomicReference](mrb, self)
		v := mrb.GetArgsFirst()
		mrb.ArySet(ar.cell, 0, v)
		return v
	}
	c.DefineMethod("set", setFn, mrb.ArgsReq(1))
	c.DefineMethod("value=", setFn, mrb.ArgsReq(1))

	swapFn := func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		ar, _ := rb.Get[*atomicReference](mrb, self)
		v := mrb.GetArgsFirst()
		old := mrb.AryRef(ar.cell, 0)
		mrb.GCProtect(old)
		mrb.ArySet(ar.cell, 0, v)
		return old
	}
	c.DefineMethod("get_and_set", swapFn, mrb.ArgsReq(1))
	c.DefineMethod("swap", swapFn, mrb.ArgsReq(1))

	// The VM baton covers both operations. Neither operation calls Ruby,
	// so another thread or fiber cannot run between the comparison and store.
	swapIf := func(mrb *oruby.MrbState, ar *atomicReference, expect, update oruby.Value) bool {
		if !mrb.ObjEq(mrb.AryRef(ar.cell, 0), expect) {
			return false
		}
		mrb.ArySet(ar.cell, 0, update)
		return true
	}

	c.DefineMethod("compare_and_set", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		ar, _ := rb.Get[*atomicReference](mrb, self)
		args := mrb.GetArgs()
		expect, update := args.Item(0), args.Item(1)
		if !mrb.ObjIsKindOf(expect, numeric) {
			return mrb.BoolValue(swapIf(mrb, ar, expect, update))
		}

		// Upstream compares Numeric values using Ruby == (and matches NaNs).
		// Recheck the observed value by identity once Ruby has returned.
		isNaN := func(v oruby.Value) (bool, error) {
			if !mrb.RespondTo(v, nanSym) {
				return false, nil
			}
			result, err := mrb.Funcall(v, nanSym)
			return result.Bool(), err
		}
		expectedNaN, err := isNaN(expect)
		if err != nil {
			return mrb.RaiseError(err)
		}
		for {
			arena := mrb.GCArenaSave()
			cur := mrb.AryRef(ar.cell, 0)
			if !mrb.ObjIsKindOf(cur, numeric) {
				return mrb.FalseValue()
			}
			mrb.GCProtect(cur)
			var equal bool
			if expectedNaN {
				equal, err = isNaN(cur)
			} else {
				var result oruby.Value
				result, err = mrb.Funcall(cur, oruby.OpSym_eq, expect)
				equal = result.Bool()
			}
			swapped := err == nil && equal && swapIf(mrb, ar, cur, update)
			if err != nil {
				return mrb.RaiseError(err)
			}
			mrb.GCArenaRestore(arena)
			if !equal || swapped {
				return mrb.BoolValue(swapped)
			}
		}
	}, mrb.ArgsReq(2))

	c.DefineMethod("update", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		ar, _ := rb.Get[*atomicReference](mrb, self)
		blk := mrb.GetArgsBlock()
		if blk.IsNil() {
			return mrb.Raise(mrb.EArgumentError(), "no block given")
		}
		for {
			arena := mrb.GCArenaSave()
			cur := mrb.AryRef(ar.cell, 0)
			mrb.GCProtect(cur)
			res, err := mrb.YieldE(blk, cur)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if swapIf(mrb, ar, cur, res) {
				mrb.GCArenaRestore(arena)
				return res // rooted by the reference
			}
			mrb.GCArenaRestore(arena)
		}
	}, mrb.ArgsBlock())
}

// ---------------------------------------------------------------------------
// Concurrent::Map
// ---------------------------------------------------------------------------

type mapKey struct {
	kind uint8 // 1: string, 2: symbol, 3: int64, 4: bool, 5: nil
	s    string
	i    int64
}

func toFastMapKey(v oruby.Value) (mapKey, bool) {
	switch v.Type() {
	case oruby.MrbTTString:
		return mapKey{kind: 1, s: v.String()}, true
	case oruby.MrbTTSymbol:
		return mapKey{kind: 2, i: int64(v.Symbol())}, true
	case oruby.MrbTTInteger:
		return mapKey{kind: 3, i: v.Int64()}, true
	case oruby.MrbTTTrue:
		return mapKey{kind: 4, i: 1}, true
	case oruby.MrbTTFalse:
		if v.IsNil() {
			return mapKey{kind: 5}, true
		}
		return mapKey{kind: 4, i: 0}, true
	default:
		return mapKey{}, false
	}
}

type mapEntry struct {
	key  oruby.Value
	val  oruby.Value
	root int
}

type concurrentMap struct {
	fast        map[mapKey]mapEntry
	slow        []mapEntry
	keep        oruby.RArray
	freeRoots   []int
	defaultProc oruby.RProc

	// Ruby owns the state baton when accessing the map. This gate serializes
	// mutations across callbacks that can hand that baton to another thread.
	depth        int
	ownerThread  *oruby.Thread
	ownerFiber   oruby.Value
	waiters      map[*oruby.Waiter]struct{}
	initializing []oruby.Value
}

func mapThread(mrb *oruby.MrbState) *oruby.Thread {
	t := mrb.CurrentThread()
	if t != nil && t.Main() {
		return nil // the main thread can start a scheduler while holding the gate
	}
	return t
}

func (cm *concurrentMap) enter(mrb *oruby.MrbState) error {
	thread := mapThread(mrb)
	fiber := mrb.CurrentFiber()
	for cm.depth != 0 {
		if cm.ownerThread == thread {
			if !mrb.ObjEq(cm.ownerFiber, fiber) {
				// A synchronously resumed fiber cannot wait for its resumer.
				return oruby.EThreadError("map mutation is already running in another fiber on this thread")
			}
			break
		}
		waiter := mrb.NewWaiter()
		if cm.waiters == nil {
			cm.waiters = make(map[*oruby.Waiter]struct{})
		}
		cm.waiters[waiter] = struct{}{}
		status, err := mrb.ThreadWait(waiter.C(), -1, true)
		delete(cm.waiters, waiter)
		if err != nil {
			return err
		}
		if status == oruby.WaitTimeout {
			return os.ErrClosed
		}
		if status == oruby.WaitWoken {
			if err := mrb.GoContext().Err(); err != nil {
				return err
			}
		}
	}
	cm.ownerThread, cm.ownerFiber = thread, fiber
	cm.depth++
	return nil
}

func (cm *concurrentMap) leave() {
	cm.depth--
	if cm.depth == 0 {
		cm.ownerThread, cm.ownerFiber = nil, oruby.Nil
		for waiter := range cm.waiters {
			waiter.Wake()
		}
	}
}

func (cm *concurrentMap) newEntry(mrb *oruby.MrbState, k, v oruby.Value) mapEntry {
	root := oruby.RArrayLen(cm.keep)
	if n := len(cm.freeRoots); n != 0 {
		root = cm.freeRoots[n-1]
		cm.freeRoots = cm.freeRoots[:n-1]
	}
	mrb.ArySet(cm.keep, root, k)
	mrb.ArySet(cm.keep, root+1, v)
	return mapEntry{key: k, val: v, root: root}
}

func (cm *concurrentMap) removeEntry(mrb *oruby.MrbState, ent mapEntry) {
	mrb.ArySet(cm.keep, ent.root, oruby.Nil)
	mrb.ArySet(cm.keep, ent.root+1, oruby.Nil)
	cm.freeRoots = append(cm.freeRoots, ent.root)
}

// A callback can remove entries and trigger GC while a snapshot is in use.
func rootEntries(mrb *oruby.MrbState, entries []mapEntry) {
	if len(entries) == 0 {
		return
	}
	roots := mrb.AotAryNewCapa(2 * len(entries))
	for _, ent := range entries {
		mrb.AryPush(roots, ent.key)
		mrb.AryPush(roots, ent.val)
	}
}

func sameMapKey(mrb *oruby.MrbState, a, b oruby.Value) (bool, error) {
	if ka, fast := toFastMapKey(a); fast {
		kb, fast := toFastMapKey(b)
		return fast && ka == kb, nil
	}
	if mrb.ObjEq(a, b) {
		return true, nil
	}
	result, err := mrb.Funcall(a, oruby.SymQ_eql, b)
	return result.Bool(), err
}

func (cm *concurrentMap) get(mrb *oruby.MrbState, key oruby.Value) (oruby.Value, bool, error) {
	if fk, ok := toFastMapKey(key); ok {
		ent, found := cm.fast[fk]
		if found {
			return ent.val, true, nil
		}
		return oruby.Nil, false, nil
	}
	slowCopy := append([]mapEntry(nil), cm.slow...)
	rootEntries(mrb, slowCopy)
	for _, ent := range slowCopy {
		equal, err := sameMapKey(mrb, ent.key, key)
		if err != nil {
			return oruby.Nil, false, err
		}
		if equal {
			return ent.val, true, nil
		}
	}
	return oruby.Nil, false, nil
}

func (cm *concurrentMap) put(mrb *oruby.MrbState, key, val oruby.Value) error {
	if fk, ok := toFastMapKey(key); ok {
		if ent, found := cm.fast[fk]; found {
			mrb.ArySet(cm.keep, ent.root+1, val)
			ent.val = val
			cm.fast[fk] = ent
		} else {
			cm.fast[fk] = cm.newEntry(mrb, key, val)
		}
		return nil
	}
	slowCopy := append([]mapEntry(nil), cm.slow...)
	rootEntries(mrb, slowCopy)
	for _, ent := range slowCopy {
		equal, err := sameMapKey(mrb, ent.key, key)
		if err != nil {
			return err
		}
		if equal {
			for i, cur := range cm.slow {
				if mrb.ObjEq(cur.key, ent.key) {
					mrb.ArySet(cm.keep, cur.root+1, val)
					cm.slow[i].val = val
					return nil
				}
			}
		}
	}
	cm.slow = append(cm.slow, cm.newEntry(mrb, key, val))
	return nil
}

func (cm *concurrentMap) del(mrb *oruby.MrbState, key oruby.Value) (oruby.Value, bool, error) {
	if fk, ok := toFastMapKey(key); ok {
		ent, found := cm.fast[fk]
		if found {
			delete(cm.fast, fk)
			mrb.GCProtect(ent.val)
			cm.removeEntry(mrb, ent)
			return ent.val, true, nil
		}
		return oruby.Nil, false, nil
	}
	slowCopy := append([]mapEntry(nil), cm.slow...)
	rootEntries(mrb, slowCopy)
	for _, ent := range slowCopy {
		equal, err := sameMapKey(mrb, ent.key, key)
		if err != nil {
			return oruby.Nil, false, err
		}
		if equal {
			for i, cur := range cm.slow {
				if mrb.ObjEq(cur.key, ent.key) {
					copy(cm.slow[i:], cm.slow[i+1:])
					cm.slow[len(cm.slow)-1] = mapEntry{}
					cm.slow = cm.slow[:len(cm.slow)-1]
					mrb.GCProtect(cur.val)
					cm.removeEntry(mrb, cur)
					return cur.val, true, nil
				}
			}
		}
	}
	return oruby.Nil, false, nil
}

func (cm *concurrentMap) snapshot() []mapEntry {
	out := make([]mapEntry, 0, len(cm.fast)+len(cm.slow))
	for _, ent := range cm.fast {
		out = append(out, ent)
	}
	return append(out, cm.slow...)
}

func initConcurrentMap(mrb *oruby.MrbState, mod oruby.RClass) {
	c := mrb.DefineClassUnder(mod, "Map", mrb.ObjectClass())
	oruby.MrbSetInstanceTT(c, oruby.MrbTTCData)
	keepSym := mrb.Intern("@__keep")
	dpSym := mrb.Intern("@__default_proc")

	mutate := func(fn oruby.MrbFuncT) oruby.MrbFuncT {
		return func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
			cm, _ := rb.Get[*concurrentMap](mrb, self)
			if err := cm.enter(mrb); err != nil {
				return mrb.RaiseError(err)
			}
			defer cm.leave()
			return fn(mrb, self)
		}
	}

	c.DefineMethod("initialize", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		_ = mrb.GetArgs()
		blk := mrb.GetArgsBlock()
		keep := mrb.AryNew()
		cm := &concurrentMap{
			fast:        make(map[mapKey]mapEntry),
			keep:        keep,
			defaultProc: blk,
		}
		rb.Set(mrb, self, cm)
		mrb.IVSet(self, keepSym, keep.Value())
		if !blk.IsNil() {
			mrb.IVSet(self, dpSym, blk.Value())
		}
		return self
	}, mrb.ArgsOpt(1)|mrb.ArgsKey(0, 1)|mrb.ArgsBlock())

	getFn := func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		key := mrb.GetArgsFirst()
		if v, ok, err := cm.get(mrb, key); err != nil {
			return mrb.RaiseError(err)
		} else if ok {
			return v
		}
		if !cm.defaultProc.IsNil() {
			res, err := mrb.YieldArgvE(cm.defaultProc, self, key)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return res
		}
		return mrb.NilValue()
	}
	c.DefineMethod("[]", getFn, mrb.ArgsReq(1))
	c.DefineMethod("get", getFn, mrb.ArgsReq(1))

	putFn := func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		args := mrb.GetArgs()
		k, v := args.Item(0), args.Item(1)
		if err := cm.put(mrb, k, v); err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	c.DefineMethod("[]=", mutate(putFn), mrb.ArgsReq(2))
	c.DefineMethod("put", mutate(putFn), mrb.ArgsReq(2))

	c.DefineMethod("fetch", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		args := mrb.GetArgs()
		blk := mrb.GetArgsBlock()
		key := args.Item(0)
		if v, ok, err := cm.get(mrb, key); err != nil {
			return mrb.RaiseError(err)
		} else if ok {
			return v
		}
		if !blk.IsNil() {
			res, err := mrb.YieldE(blk, key)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return res
		}
		if args.Len() >= 2 {
			return args.Item(1)
		}
		return mrb.Raise(mrb.ExcGet("KeyError"), fmt.Sprintf("key not found: %v", key))
	}, mrb.ArgsArg(1, 1)|mrb.ArgsBlock())

	c.DefineMethod("fetch_or_store", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		args := mrb.GetArgs()
		blk := mrb.GetArgsBlock()
		key := args.Item(0)
		if v, ok, err := cm.get(mrb, key); err != nil {
			return mrb.RaiseError(err)
		} else if ok {
			return v
		}
		var val oruby.Value
		if !blk.IsNil() {
			var err error
			val, err = mrb.YieldE(blk, key)
			if err != nil {
				return mrb.RaiseError(err)
			}
		} else if args.Len() >= 2 {
			val = args.Item(1)
		} else {
			return mrb.Raise(mrb.EArgumentError(), "default value or block required")
		}
		mrb.GCProtect(val)
		if err := cm.enter(mrb); err != nil {
			return mrb.RaiseError(err)
		}
		defer cm.leave()
		if err := cm.put(mrb, key, val); err != nil {
			return mrb.RaiseError(err)
		}
		return val
	}, mrb.ArgsArg(1, 1)|mrb.ArgsBlock())

	c.DefineMethod("put_if_absent", mutate(func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		args := mrb.GetArgs()
		key, val := args.Item(0), args.Item(1)
		if v, ok, err := cm.get(mrb, key); err != nil {
			return mrb.RaiseError(err)
		} else if ok {
			return v
		}
		if err := cm.put(mrb, key, val); err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.NilValue()
	}), mrb.ArgsReq(2))

	c.DefineMethod("compute_if_absent", mutate(func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		key := mrb.GetArgsFirst()
		blk := mrb.GetArgsBlock()
		if v, ok, err := cm.get(mrb, key); err != nil {
			return mrb.RaiseError(err)
		} else if ok {
			return v
		}
		if blk.IsNil() {
			return mrb.Raise(mrb.EArgumentError(), "no block given")
		}
		for _, pending := range cm.initializing {
			equal, err := sameMapKey(mrb, pending, key)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if equal {
				return mrb.Raise(mrb.EThreadError(), "recursive initialization of the same map key")
			}
		}
		cm.initializing = append(cm.initializing, key)
		defer func() {
			cm.initializing = cm.initializing[:len(cm.initializing)-1]
		}()
		val, err := mrb.YieldE(blk, mrb.NilValue())
		if err != nil {
			return mrb.RaiseError(err)
		}
		if v, ok, err := cm.get(mrb, key); err != nil {
			return mrb.RaiseError(err)
		} else if ok {
			return v // a reentrant callback already stored the key
		}
		if err := cm.put(mrb, key, val); err != nil {
			return mrb.RaiseError(err)
		}
		return val
	}), mrb.ArgsReq(1)|mrb.ArgsBlock())

	c.DefineMethod("compute_if_present", mutate(func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		key := mrb.GetArgsFirst()
		blk := mrb.GetArgsBlock()
		old, ok, err := cm.get(mrb, key)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !ok {
			return mrb.NilValue()
		}
		if blk.IsNil() {
			return mrb.Raise(mrb.EArgumentError(), "no block given")
		}
		val, err := mrb.YieldE(blk, old)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if val.IsNil() {
			if _, _, err := cm.del(mrb, key); err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.NilValue()
		}
		if err := cm.put(mrb, key, val); err != nil {
			return mrb.RaiseError(err)
		}
		return val
	}), mrb.ArgsReq(1)|mrb.ArgsBlock())

	c.DefineMethod("compute", mutate(func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		key := mrb.GetArgsFirst()
		blk := mrb.GetArgsBlock()
		if blk.IsNil() {
			return mrb.Raise(mrb.EArgumentError(), "no block given")
		}
		old, ok, err := cm.get(mrb, key)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !ok {
			old = mrb.NilValue()
		}
		val, err := mrb.YieldE(blk, old)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if val.IsNil() {
			if _, _, err := cm.del(mrb, key); err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.NilValue()
		}
		if err := cm.put(mrb, key, val); err != nil {
			return mrb.RaiseError(err)
		}
		return val
	}), mrb.ArgsReq(1)|mrb.ArgsBlock())

	c.DefineMethod("get_and_set", mutate(func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		args := mrb.GetArgs()
		key, val := args.Item(0), args.Item(1)
		old, ok, err := cm.get(mrb, key)
		if err != nil {
			return mrb.RaiseError(err)
		}
		mrb.GCProtect(old)
		if err := cm.put(mrb, key, val); err != nil {
			return mrb.RaiseError(err)
		}
		if ok {
			return old
		}
		return mrb.NilValue()
	}), mrb.ArgsReq(2))

	c.DefineMethod("delete", mutate(func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		v, ok, err := cm.del(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		if ok {
			return v
		}
		return mrb.NilValue()
	}), mrb.ArgsReq(1))

	c.DefineMethod("delete_pair", mutate(func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		args := mrb.GetArgs()
		key, expected := args.Item(0), args.Item(1)
		cur, ok, err := cm.get(mrb, key)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !ok {
			return mrb.FalseValue()
		}
		if !mrb.ObjEq(cur, expected) {
			equal, err := mrb.Funcall(cur, oruby.OpSym_eq, expected)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !equal.Bool() {
				return mrb.FalseValue()
			}
		}
		if _, _, err := cm.del(mrb, key); err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.TrueValue()
	}), mrb.ArgsReq(2))

	keyPFn := func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		_, ok, err := cm.get(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.BoolValue(ok)
	}
	c.DefineMethod("key?", keyPFn, mrb.ArgsReq(1))
	c.DefineMethod("valid_key?", keyPFn, mrb.ArgsReq(1))

	c.DefineMethod("empty?", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		empty := len(cm.fast) == 0 && len(cm.slow) == 0
		return mrb.BoolValue(empty)
	}, mrb.ArgsNone())

	sizeFn := func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		n := len(cm.fast) + len(cm.slow)
		return mrb.FixnumValue(n)
	}
	c.DefineMethod("size", sizeFn, mrb.ArgsNone())
	c.DefineMethod("length", sizeFn, mrb.ArgsNone())

	c.DefineMethod("keys", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		ents := cm.snapshot()
		ary := mrb.AotAryNewCapa(len(ents))
		for _, ent := range ents {
			mrb.AryPush(ary, ent.key)
		}
		return ary.Value()
	}, mrb.ArgsNone())

	c.DefineMethod("values", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		ents := cm.snapshot()
		ary := mrb.AotAryNewCapa(len(ents))
		for _, ent := range ents {
			mrb.AryPush(ary, ent.val)
		}
		return ary.Value()
	}, mrb.ArgsNone())

	eachFn := func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		blk := mrb.GetArgsBlock()
		if blk.IsNil() {
			return self
		}
		entries := cm.snapshot()
		rootEntries(mrb, entries)
		for _, ent := range entries {
			if _, err := mrb.YieldArgvE(blk, ent.key, ent.val); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}
	c.DefineMethod("each_pair", eachFn, mrb.ArgsBlock())
	c.DefineMethod("each", eachFn, mrb.ArgsBlock())

	c.DefineMethod("clear", mutate(func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		cm, _ := rb.Get[*concurrentMap](mrb, self)
		cm.fast = make(map[mapKey]mapEntry)
		cm.slow = nil
		cm.freeRoots = nil
		mrb.AryClear(cm.keep)
		return self
	}), mrb.ArgsNone())
}

// ---------------------------------------------------------------------------
// Concurrent::ThreadLocalVar
// ---------------------------------------------------------------------------

type threadLocalVar struct {
	key          oruby.Value
	def          oruby.Value
	defaultBlock oruby.RProc
}

func initThreadLocalVar(mrb *oruby.MrbState, mod oruby.RClass) {
	c := mrb.DefineClassUnder(mod, "ThreadLocalVar", mrb.ObjectClass())
	oruby.MrbSetInstanceTT(c, oruby.MrbTTCData)
	keepSym := mrb.Intern("@__keep")
	localsSym := mrb.Intern("@__oruby_concurrent_locals")
	weakKeyMap := mrb.ClassGetUnder(mrb.ModuleGetID(oruby.Sym_ObjectSpace), "WeakKeyMap")

	// A thread owns its cells. Weak keys let the cells disappear when the
	// ThreadLocalVar is collected; clearing the thread's map releases all its
	// values at thread exit, even when Ruby code still holds the Thread object.
	mrb.OnThreadFinish(func(t *oruby.Thread) {
		if root := mrb.IVGet(t.Object(), localsSym); !root.IsNil() {
			mrb.AryClear(root)
		}
	})

	cellFor := func(mrb *oruby.MrbState, tlv *threadLocalVar) (oruby.Value, error) {
		var thread oruby.Value
		if t := mrb.CurrentThread(); t != nil {
			thread = t.Object()
		} else {
			var err error
			thread, err = mrb.Funcall(mrb.ClassGetID(oruby.Sym_Thread), oruby.Sym_current)
			if err != nil {
				return oruby.Nil, err
			}
		}
		root := mrb.IVGet(thread, localsSym)
		if root.IsNil() {
			table, err := mrb.ObjNew(weakKeyMap)
			if err != nil {
				return oruby.Nil, err
			}
			root = mrb.AryNewFromValues(table.Value()).Value()
			if err := mrb.IVSet(thread, localsSym, root); err != nil {
				return oruby.Nil, err
			}
		}
		locals := mrb.AryRef(root, 0)
		cell, err := mrb.Funcall(locals, oruby.OpSym_aref, tlv.key)
		if err != nil || !cell.IsNil() {
			return cell, err
		}
		cell = mrb.AryNew().Value()
		_, err = mrb.Funcall(locals, oruby.OpSym_aset, tlv.key, cell)
		return cell, err
	}

	c.DefineMethod("initialize", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		args := mrb.GetArgs()
		blk := mrb.GetArgsBlock()
		def := mrb.NilValue()
		if args.Len() > 0 {
			def = args.Item(0)
		}
		key := mrb.ObjAlloc(oruby.MrbTTObject, mrb.ObjectClass()).Value()
		rb.Set(mrb, self, &threadLocalVar{key: key, def: def, defaultBlock: blk})
		mrb.IVSet(self, keepSym, mrb.AryNewFromValues(key, def, blk.Value()))
		return self
	}, mrb.ArgsOpt(1)|mrb.ArgsBlock())

	c.DefineMethod("value", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		tlv, _ := rb.Get[*threadLocalVar](mrb, self)
		cell, err := cellFor(mrb, tlv)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if oruby.RArrayLen(cell) != 0 {
			return mrb.AryRef(cell, 0)
		}
		if !tlv.defaultBlock.IsNil() {
			res, err := mrb.YieldE(tlv.defaultBlock, mrb.NilValue())
			if err != nil {
				return mrb.RaiseError(err)
			}
			return res
		}
		return tlv.def
	}, mrb.ArgsNone())

	c.DefineMethod("value=", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		tlv, _ := rb.Get[*threadLocalVar](mrb, self)
		v := mrb.GetArgsFirst()
		cell, err := cellFor(mrb, tlv)
		if err != nil {
			return mrb.RaiseError(err)
		}
		mrb.ArySet(cell, 0, v)
		return v
	}, mrb.ArgsReq(1))

	c.DefineMethod("bind", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		tlv, _ := rb.Get[*threadLocalVar](mrb, self)
		val := mrb.GetArgsFirst()
		blk := mrb.GetArgsBlock()
		if blk.IsNil() {
			return mrb.Raise(mrb.EArgumentError(), "no block given")
		}
		cell, err := cellFor(mrb, tlv)
		if err != nil {
			return mrb.RaiseError(err)
		}
		hadPrev := oruby.RArrayLen(cell) != 0
		prev := mrb.AryRef(cell, 0)
		mrb.GCProtect(prev)
		mrb.ArySet(cell, 0, val)
		res, err := mrb.YieldE(blk, mrb.NilValue())
		if hadPrev {
			mrb.ArySet(cell, 0, prev)
		} else {
			mrb.AryClear(cell)
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		return res
	}, mrb.ArgsReq(1)|mrb.ArgsBlock())
}

// ---------------------------------------------------------------------------
// Concurrent::ReadWriteLock
// ---------------------------------------------------------------------------

type readWriteLock struct {
	mu             sync.Mutex
	readers        int
	writer         bool
	waitingWriters []chan struct{}
	waitingReaders []chan struct{}
}

func (rw *readWriteLock) acquireRead(mrb *oruby.MrbState) error {
	for {
		rw.mu.Lock()
		if !rw.writer && len(rw.waitingWriters) == 0 {
			rw.readers++
			rw.mu.Unlock()
			return nil
		}
		ch := make(chan struct{}, 1)
		rw.waitingReaders = append(rw.waitingReaders, ch)
		rw.mu.Unlock()

		_, err := mrb.ThreadWait(ch, -1, true)
		if err != nil {
			rw.mu.Lock()
			for i, w := range rw.waitingReaders {
				if w == ch {
					rw.waitingReaders = append(rw.waitingReaders[:i], rw.waitingReaders[i+1:]...)
					break
				}
			}
			rw.mu.Unlock()
			return err
		}
	}
}

func (rw *readWriteLock) releaseRead() {
	rw.mu.Lock()
	if rw.readers > 0 {
		rw.readers--
	}
	if rw.readers == 0 && len(rw.waitingWriters) > 0 {
		w := rw.waitingWriters[0]
		rw.waitingWriters = rw.waitingWriters[1:]
		rw.mu.Unlock()
		w <- struct{}{}
		return
	}
	rw.mu.Unlock()
}

func (rw *readWriteLock) acquireWrite(mrb *oruby.MrbState) error {
	for {
		rw.mu.Lock()
		if !rw.writer && rw.readers == 0 {
			rw.writer = true
			rw.mu.Unlock()
			return nil
		}
		ch := make(chan struct{}, 1)
		rw.waitingWriters = append(rw.waitingWriters, ch)
		rw.mu.Unlock()

		_, err := mrb.ThreadWait(ch, -1, true)
		if err != nil {
			rw.mu.Lock()
			for i, w := range rw.waitingWriters {
				if w == ch {
					rw.waitingWriters = append(rw.waitingWriters[:i], rw.waitingWriters[i+1:]...)
					break
				}
			}
			rw.mu.Unlock()
			return err
		}
	}
}

func (rw *readWriteLock) releaseWrite() {
	rw.mu.Lock()
	rw.writer = false
	if len(rw.waitingWriters) > 0 {
		w := rw.waitingWriters[0]
		rw.waitingWriters = rw.waitingWriters[1:]
		rw.mu.Unlock()
		w <- struct{}{}
		return
	}
	readers := rw.waitingReaders
	rw.waitingReaders = nil
	rw.mu.Unlock()
	for _, r := range readers {
		r <- struct{}{}
	}
}

func initReadWriteLock(mrb *oruby.MrbState, mod oruby.RClass) {
	c := mrb.DefineClassUnder(mod, "ReadWriteLock", mrb.ObjectClass())
	oruby.MrbSetInstanceTT(c, oruby.MrbTTCData)

	c.DefineMethod("initialize", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		rb.Set(mrb, self, &readWriteLock{})
		return self
	}, mrb.ArgsNone())

	c.DefineMethod("acquire_read_lock", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		rw, _ := rb.Get[*readWriteLock](mrb, self)
		if err := rw.acquireRead(mrb); err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.TrueValue()
	}, mrb.ArgsNone())

	c.DefineMethod("release_read_lock", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		rw, _ := rb.Get[*readWriteLock](mrb, self)
		rw.releaseRead()
		return mrb.TrueValue()
	}, mrb.ArgsNone())

	c.DefineMethod("acquire_write_lock", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		rw, _ := rb.Get[*readWriteLock](mrb, self)
		if err := rw.acquireWrite(mrb); err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.TrueValue()
	}, mrb.ArgsNone())

	c.DefineMethod("release_write_lock", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		rw, _ := rb.Get[*readWriteLock](mrb, self)
		rw.releaseWrite()
		return mrb.TrueValue()
	}, mrb.ArgsNone())

	c.DefineMethod("with_read_lock", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		rw, _ := rb.Get[*readWriteLock](mrb, self)
		blk := mrb.GetArgsBlock()
		if blk.IsNil() {
			return mrb.Raise(mrb.EArgumentError(), "no block given")
		}
		if err := rw.acquireRead(mrb); err != nil {
			return mrb.RaiseError(err)
		}
		defer rw.releaseRead()
		res, err := mrb.YieldE(blk, mrb.NilValue())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return res
	}, mrb.ArgsBlock())

	c.DefineMethod("with_write_lock", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		rw, _ := rb.Get[*readWriteLock](mrb, self)
		blk := mrb.GetArgsBlock()
		if blk.IsNil() {
			return mrb.Raise(mrb.EArgumentError(), "no block given")
		}
		if err := rw.acquireWrite(mrb); err != nil {
			return mrb.RaiseError(err)
		}
		defer rw.releaseWrite()
		res, err := mrb.YieldE(blk, mrb.NilValue())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return res
	}, mrb.ArgsBlock())

	c.DefineMethod("write_locked?", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		rw, _ := rb.Get[*readWriteLock](mrb, self)
		rw.mu.Lock()
		w := rw.writer
		rw.mu.Unlock()
		return mrb.BoolValue(w)
	}, mrb.ArgsNone())

	c.DefineMethod("has_waiters?", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		rw, _ := rb.Get[*readWriteLock](mrb, self)
		rw.mu.Lock()
		hw := len(rw.waitingWriters) > 0 || len(rw.waitingReaders) > 0
		rw.mu.Unlock()
		return mrb.BoolValue(hw)
	}, mrb.ArgsNone())
}
