package pure

import (
	"fmt"
	"hash/maphash"
	"slices"
	"strings"
)

// ObjectSpace::WeakMap and ObjectSpace::WeakKeyMap. Neither keeps its keys
// alive (WeakMap: nor its values): both collectors drop, after marking, the
// entries whose objects were not reached (sweepWeakTables).
// Port of: weakmap.c of MRI 4.1.

// weakTable is the Data of a WeakMap or WeakKeyMap.
type weakTable interface {
	// dropDead removes the entries that hold an object dead says is not
	// reachable. A minor collection (minor) frees nursery objects only, so
	// it looks at the entries made since the last full one.
	dropDead(mrb *MrbState, dead func(Value) bool, minor bool)
}

// addWeakTable makes t the Data of self, a WeakMap or WeakKeyMap.
func (mrb *MrbState) addWeakTable(self Value, t weakTable) {
	if _, listed := mrb.DataGetInterface(self).(weakTable); !listed {
		mrb.weakTables = append(mrb.weakTables, self)
	}
	mrb.DataSetInterface(self, t)
}

// sweepWeakTables is the collectors' step between marking and sweeping.
func (mrb *MrbState) sweepWeakTables(dead func(Value) bool, minor bool) {
	keep := mrb.weakTables[:0]
	for _, v := range mrb.weakTables {
		if dead(v) {
			continue
		}
		v.data().Data.(weakTable).dropDead(mrb, dead, minor)
		keep = append(keep, v)
	}
	mrb.weakTables = keep
}

type weakEntry struct {
	k, v  Value
	seq   uint64 // insertion order
	young bool   // in weakMap.young
}

// weakMap is keyed by identity: a Value names its object for as long as that
// lives, and the entry goes with the object.
type weakMap struct {
	m     map[Value]*weakEntry
	young []*weakEntry // entries with a nursery object
	seq   uint64
}

// GCLeaf: the collectors do not mark through the map.
func (w *weakMap) GCLeaf() {}

func (w *weakMap) dropDead(mrb *MrbState, dead func(Value) bool, minor bool) {
	if !minor {
		for k, e := range w.m {
			if e.young = false; dead(e.k) || dead(e.v) {
				delete(w.m, k)
			}
		}
		w.young = nil
		return
	}
	keep := w.young[:0]
	for _, e := range w.young {
		e.young = false
		if w.m[e.k] != e {
			continue // deleted
		}
		if dead(e.k) || dead(e.v) {
			delete(w.m, e.k)
		} else if mrb.isNurseryVal(e.k) || mrb.isNurseryVal(e.v) {
			e.young = true
			keep = append(keep, e)
		}
	}
	clear(w.young[len(keep):])
	w.young = keep
}

func (w *weakMap) set(mrb *MrbState, k, v Value) {
	e := w.m[k]
	if e == nil {
		if w.m == nil {
			w.m = map[Value]*weakEntry{}
		}
		w.seq++
		e = &weakEntry{k: k, seq: w.seq}
		w.m[k] = e
	}
	e.v = v
	if !e.young && (mrb.isNurseryVal(k) || mrb.isNurseryVal(v)) {
		e.young = true
		w.young = append(w.young, e)
	}
}

// entries are the entries in insertion order.
func (w *weakMap) entries() []weakEntry {
	out := make([]weakEntry, 0, len(w.m))
	for _, e := range w.m {
		out = append(out, *e)
	}
	slices.SortFunc(out, func(a, b weakEntry) int {
		if a.seq < b.seq {
			return -1
		}
		return 1
	})
	return out
}

func (mrb *MrbState) initWeakMap(osMod *RClass) {
	cls := mrb.DefineClassUnder(osMod, "WeakMap", mrb.objectClass)
	MrbSetInstanceTT(cls, MrbTTCData)
	mrb.IncludeModule(cls, mrb.enumerableModule)
	get := func(self Value) *weakMap {
		w, _ := mrb.DataGetInterface(self).(*weakMap)
		if w == nil {
			w = &weakMap{}
			mrb.addWeakTable(self, w)
		}
		return w
	}
	// a copy is empty, as MRI's
	cls.DefineMethodV("initialize_copy", func(mrb *MrbState, self Value) Value {
		mrb.DataSetInterface(self, nil) // the original's, not listed for self
		mrb.addWeakTable(self, &weakMap{})
		return self
	}, ArgsReq(1))
	cls.DefineMethodV("[]", func(mrb *MrbState, self Value) Value {
		if e := get(self).m[mrb.GetArgsFirst()]; e != nil {
			return mrb.takenOut(e.v)
		}
		return nilValue
	}, ArgsReq(1))
	cls.DefineMethodV("[]=", func(mrb *MrbState, self Value) Value {
		k, v := mrb.GetArgs2()
		get(self).set(mrb, k, v)
		return v
	}, ArgsReq(2))
	for _, name := range []string{"key?", "include?", "member?"} {
		cls.DefineMethodV(name, func(mrb *MrbState, self Value) Value {
			return BoolValue(get(self).m[mrb.GetArgsFirst()] != nil)
		}, ArgsReq(1))
	}
	cls.DefineMethodV("delete", func(mrb *MrbState, self Value) Value {
		k, w := mrb.GetArgsFirst(), get(self)
		if e := w.m[k]; e != nil {
			delete(w.m, k)
			return mrb.takenOut(e.v)
		}
		return mrb.weakDeleteMissing(k)
	}, ArgsReq(1)|ArgsBlock())
	for _, name := range []string{"size", "length"} {
		cls.DefineMethodV(name, func(mrb *MrbState, self Value) Value {
			return IntValue(int64(len(get(self).m)))
		}, ArgsNone())
	}
	list := func(pick func(e weakEntry) Value) func(mrb *MrbState, self Value) Value {
		return func(mrb *MrbState, self Value) Value {
			es := get(self).entries()
			out := make([]Value, len(es))
			for i, e := range es {
				out[i] = pick(e)
			}
			return mrb.aryValue(out)
		}
	}
	keysOf := list(func(e weakEntry) Value { return e.k })
	valuesOf := list(func(e weakEntry) Value { return e.v })
	cls.DefineMethodV("keys", keysOf, ArgsNone())
	cls.DefineMethodV("values", valuesOf, ArgsNone())
	// each/each_pair, each_key, each_value: over a snapshot that holds the
	// objects, so that the block may change the map
	each := func(key, val bool) func(mrb *MrbState, self Value) Value {
		return func(mrb *MrbState, self Value) Value {
			blk := mrb.GetArgsBlock()
			if blk.IsNil() {
				return mrb.Raise(mrb.localJumpError, "no block given")
			}
			ks, vs := keysOf(mrb, self).ary(), valuesOf(mrb, self).ary()
			for i := range ks.slice() {
				var err error
				switch {
				case key && val:
					_, err = mrb.Yield(blk, ks.slice()[i], vs.slice()[i])
				case key:
					_, err = mrb.Yield(blk, ks.slice()[i])
				default:
					_, err = mrb.Yield(blk, vs.slice()[i])
				}
				if err != nil {
					return mrb.RaiseError(err)
				}
			}
			return self
		}
	}
	cls.DefineMethodV("each", each(true, true), ArgsBlock())
	cls.DefineMethodV("each_pair", each(true, true), ArgsBlock())
	cls.DefineMethodV("each_key", each(true, false), ArgsBlock())
	cls.DefineMethodV("each_value", each(false, true), ArgsBlock())
	cls.DefineMethodV("inspect", func(mrb *MrbState, self Value) Value {
		var sb strings.Builder
		fmt.Fprintf(&sb, "#<ObjectSpace::WeakMap:0x%016x", mrb.ObjID(self))
		one := func(v Value) {
			if v.Immediate() {
				str, _ := mrb.Inspect(v)
				sb.WriteString(str)
			} else {
				fmt.Fprintf(&sb, "#<%s:0x%016x>", mrb.ClassName(mrb.ObjClass(v)), mrb.ObjID(v))
			}
		}
		for i, e := range get(self).entries() {
			sb.WriteString([]string{": ", ", "}[min(i, 1)])
			one(e.k)
			sb.WriteString(" => ")
			one(e.v)
		}
		sb.WriteString(">")
		return mrb.StrNew(sb.String())
	}, ArgsNone())
}

// weakDeleteMissing is what delete returns for a key that is not there: the
// block's value, or nil.
func (mrb *MrbState) weakDeleteMissing(k Value) Value {
	blk := mrb.GetArgsBlock()
	if blk.IsNil() {
		return nilValue
	}
	v, err := mrb.Yield(blk, k)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}

type weakKeyEntry struct {
	hk    hashKey
	k, v  Value
	young bool // in weakKeyMap.young
	gone  bool // deleted
}

// weakKeyMap: keys are the same if they are eql?, as in a Hash, and getkey
// gives back the key object that was stored. The values are held strongly
// (one that refers to its own key keeps it, as in MRI).
type weakKeyMap struct {
	m     map[uint64][]*weakKeyEntry // by bucket; never changed in place: see find
	n     int
	young []*weakKeyEntry // entries with a nursery key
}

// gcMark marks the values. A minor collection comes here only for a map that
// got a nursery value (set's write barrier), not for every old one.
func (w *weakKeyMap) gcMark(mark func(Value)) {
	for _, es := range w.m {
		for _, e := range es {
			mark(e.v)
		}
	}
}

func (w *weakKeyMap) dropDead(mrb *MrbState, dead func(Value) bool, minor bool) {
	if !minor {
		for _, es := range w.m {
			for _, e := range es {
				if e.young = false; dead(e.k) {
					w.remove(e)
				}
			}
		}
		w.young = nil
		return
	}
	keep := w.young[:0]
	for _, e := range w.young {
		e.young = false
		if e.gone {
			continue
		}
		if dead(e.k) {
			w.remove(e)
		} else if mrb.isNurseryVal(e.k) {
			e.young = true
			keep = append(keep, e)
		}
	}
	clear(w.young[len(keep):])
	w.young = keep
}

var weakSeed = maphash.MakeSeed()

// weakBucket hashes hk, as a map would at twice the cost (hk is large).
func weakBucket(hk hashKey) uint64 {
	h := hk.n ^ uint64(hk.v)
	if hk.s != "" {
		h ^= maphash.String(weakSeed, hk.s)
	}
	return h
}

func (w *weakKeyMap) remove(e *weakKeyEntry) {
	e.gone = true
	w.n--
	b := weakBucket(e.hk)
	es := w.m[b]
	if len(es) == 1 {
		delete(w.m, b)
		return
	}
	out := make([]*weakKeyEntry, 0, len(es)-1)
	for _, o := range es {
		if o != e {
			out = append(out, o)
		}
	}
	w.m[b] = out
}

// find is k's entry. An eql? written in Ruby may collect garbage or change
// the map: the entries it walks stay a list of their own, and one that went
// meanwhile (its key may be freed) is passed over.
func (w *weakKeyMap) find(mrb *MrbState, k Value, hk hashKey, exact bool) *weakKeyEntry {
	exact = exact && hk.tt != MrbTTArray // as RHash.findMixed
	for _, e := range w.m[weakBucket(hk)] {
		if !e.gone && e.hk == hk && (exact || mrb.eql(mrb.takenOut(e.k), k)) && !e.gone {
			return e
		}
	}
	return nil
}

func (w *weakKeyMap) lookup(mrb *MrbState, k Value) *weakKeyEntry {
	hk, exact := mrb.keyOfLookup(k)
	return w.find(mrb, k, hk, exact)
}

func (mrb *MrbState) initWeakKeyMap(osMod *RClass) {
	cls := mrb.DefineClassUnder(osMod, "WeakKeyMap", mrb.objectClass)
	MrbSetInstanceTT(cls, MrbTTCData)
	get := func(self Value) *weakKeyMap {
		w, _ := mrb.DataGetInterface(self).(*weakKeyMap)
		if w == nil {
			w = &weakKeyMap{}
			mrb.addWeakTable(self, w)
		}
		return w
	}
	cls.DefineMethodV("initialize_copy", func(mrb *MrbState, self Value) Value {
		mrb.DataSetInterface(self, nil) // the original's, not listed for self
		mrb.addWeakTable(self, &weakKeyMap{})
		return self
	}, ArgsReq(1))
	cls.DefineMethodV("[]", func(mrb *MrbState, self Value) Value {
		if e := get(self).lookup(mrb, mrb.GetArgsFirst()); e != nil {
			return mrb.takenOut(e.v)
		}
		return nilValue
	}, ArgsReq(1))
	cls.DefineMethodV("[]=", func(mrb *MrbState, self Value) Value {
		k, v := mrb.GetArgs2()
		switch k.Type() {
		case MrbTTFalse, MrbTTTrue, MrbTTSymbol, MrbTTInteger, MrbTTFloat, MrbTTBigInt:
			return mrb.Raise(mrb.argumentError, "WeakKeyMap keys must be garbage collectable")
		}
		w := get(self)
		e := w.lookup(mrb, k)
		if e == nil {
			hk, _ := mrb.keyOf(k)
			if w.m == nil {
				w.m = map[uint64][]*weakKeyEntry{}
			}
			e = &weakKeyEntry{hk: hk, k: k}
			b := weakBucket(hk)
			es := w.m[b]
			w.m[b] = append(es[:len(es):len(es)], e)
			w.n++
			if mrb.isNurseryVal(k) {
				e.young = true
				w.young = append(w.young, e)
			}
		}
		e.v = v
		mrb.wb(self.basic(), v)
		return v
	}, ArgsReq(2))
	cls.DefineMethodV("key?", func(mrb *MrbState, self Value) Value {
		return BoolValue(get(self).lookup(mrb, mrb.GetArgsFirst()) != nil)
	}, ArgsReq(1))
	cls.DefineMethodV("getkey", func(mrb *MrbState, self Value) Value {
		if e := get(self).lookup(mrb, mrb.GetArgsFirst()); e != nil {
			return mrb.takenOut(e.k)
		}
		return nilValue
	}, ArgsReq(1))
	cls.DefineMethodV("delete", func(mrb *MrbState, self Value) Value {
		k, w := mrb.GetArgsFirst(), get(self)
		if e := w.lookup(mrb, k); e != nil {
			w.remove(e)
			return mrb.takenOut(e.v)
		}
		return mrb.weakDeleteMissing(k)
	}, ArgsReq(1)|ArgsBlock())
	cls.DefineMethodV("clear", func(mrb *MrbState, self Value) Value {
		mrb.addWeakTable(self, &weakKeyMap{})
		return self
	}, ArgsNone())
	cls.DefineMethodV("inspect", func(mrb *MrbState, self Value) Value {
		return mrb.StrNew(fmt.Sprintf("#<ObjectSpace::WeakKeyMap:0x%016x size=%d>", mrb.ObjID(self), get(self).n))
	}, ArgsNone())
}
