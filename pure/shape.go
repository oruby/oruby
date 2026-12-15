// Object shapes: the layout of an instance-variable table, shared.
// Port of: mruby's iv shapes (include/mruby/object.h MRB_FL_OBJ_SHAPED,
// variable.c iv shape cache); the scheme is MRI's object shapes (3.2+).

package pure

import (
	"sync"
	"sync/atomic"
)

// shape is one layout of a variable table: which names are in which slots.
// Shapes form a tree per state (or shared across states in a SharedRuntime),
// rooted at the empty shape: adding a name moves a table to the child shape
// for that name, so every object whose variables were set in the same order
// shares one shape and stores only its values. A table's keys are the names
// on the path from its shape to the root, in slot order.
//
// A shape is immutable once made, so a cache keyed by a shape pointer
// (GETIV/SETIV sites) can never see a different layout under it.
type shape struct {
	parent   *shape
	key      MrbSym // the name in slot n-1 (unused at the root)
	n        int    // number of slots
	shared   bool
	mu       sync.RWMutex
	next     map[MrbSym]*shape
	lookups  atomic.Uint32
	indexPtr atomic.Pointer[map[MrbSym]int]
	index    *shapeIndex // name -> slot, built after shapeIndexThreshold lookups when n > shapeScan
}

// shapeIndex maps the names of the shapes on one path from the root to
// their slots, up to slot n-1. A name has the same slot in every shape on
// its path, so the shapes of a path share one index (a module that gets its
// constants one by one builds one map, not one per size): a shape takes a
// name the index finds only at a slot below its own size.
type shapeIndex struct {
	m map[MrbSym]int32
	n int
}

// buildIndex gives s an index: its nearest indexed ancestor's, extended to
// s's slots, when that index holds s's names wherever the two overlap (it
// was not extended along another branch), else a new one.
func (s *shape) buildIndex() {
	p := s.parent
	for p != nil && p.n > 0 && p.index == nil {
		p = p.parent
	}
	if p != nil && p.index != nil {
		ix := p.index
		onPath := true
		for x := s; x != p; x = x.parent {
			if x.n <= ix.n {
				if i, ok := ix.m[x.key]; !ok || int(i) != x.n-1 {
					onPath = false
					break
				}
			}
		}
		if onPath {
			for x := s; x != p && x.n > ix.n; x = x.parent {
				ix.m[x.key] = int32(x.n - 1)
			}
			ix.n = max(ix.n, s.n)
			s.index = ix
			return
		}
	}
	ix := &shapeIndex{m: make(map[MrbSym]int32, s.n), n: s.n}
	for x := s; x.n > 0; x = x.parent {
		ix.m[x.key] = int32(x.n - 1)
	}
	s.index = ix
}

// shapeScan is the size up to which a lookup walks the parent chain; a
// larger shape (a class with many constants) builds an index after
// shapeIndexThreshold lookups so intermediate shapes during bulk const_set
// never allocate O(N^2) maps.
const (
	shapeScan           = 16
	shapeIndexThreshold = 4
)

func newRootShape() *shape       { return &shape{} }
func newSharedRootShape() *shape { return &shape{shared: true} }

// child returns the shape with k added in a new last slot.
func (s *shape) child(k MrbSym) *shape {
	if !s.shared {
		if c, ok := s.next[k]; ok {
			return c
		}
		c := &shape{parent: s, key: k, n: s.n + 1}
		if s.next == nil {
			s.next = make(map[MrbSym]*shape, 1)
		}
		s.next[k] = c
		return c
	}
	s.mu.RLock()
	c, ok := s.next[k]
	s.mu.RUnlock()
	if ok {
		return c
	}
	s.mu.Lock()
	if c, ok = s.next[k]; ok {
		s.mu.Unlock()
		return c
	}
	c = &shape{parent: s, key: k, n: s.n + 1, shared: true}
	if s.next == nil {
		s.next = make(map[MrbSym]*shape, 1)
	}
	s.next[k] = c
	s.mu.Unlock()
	return c
}

// slot returns the slot of k, or -1.
func (s *shape) slot(k MrbSym) int {
	if s == nil {
		return -1
	}
	if s.n > shapeScan {
		if !s.shared {
			if s.index == nil && s.lookups.Add(1) >= shapeIndexThreshold {
				s.buildIndex()
			}
			if ix := s.index; ix != nil {
				if i, ok := ix.m[k]; ok && int(i) < s.n {
					return int(i)
				}
				return -1
			}
		} else {
			if idxPtr := s.indexPtr.Load(); idxPtr != nil {
				if i, ok := (*idxPtr)[k]; ok {
					return i
				}
				return -1
			}
			if s.lookups.Add(1) >= shapeIndexThreshold {
				s.mu.Lock()
				if s.indexPtr.Load() == nil {
					m := make(map[MrbSym]int, s.n)
					for x := s; x.n > 0; x = x.parent {
						m[x.key] = x.n - 1
					}
					s.indexPtr.Store(&m)
				}
				s.mu.Unlock()
				if idxPtr := s.indexPtr.Load(); idxPtr != nil {
					if i, ok := (*idxPtr)[k]; ok {
						return i
					}
					return -1
				}
			}
		}
	}
	for x := s; x != nil && x.n > 0; x = x.parent {
		if x.key == k {
			return x.n - 1
		}
	}
	return -1
}

// keys returns the names in slot order.
func (s *shape) keys() []MrbSym {
	if s == nil || s.n == 0 {
		return nil
	}
	ks := make([]MrbSym, s.n)
	for x := s; x.n > 0; x = x.parent {
		ks[x.n-1] = x.key
	}
	return ks
}

// ivTable holds an object's instance variables, or a class's constants and
// class variables, or the global variables: a shape and the values of its
// slots. The zero table is empty.
type ivTable struct {
	shape *shape
	vals  []Value
}

func (t *ivTable) get(k MrbSym) (Value, bool) {
	if t == nil {
		return nilValue, false
	}
	if i := t.shape.slot(k); i >= 0 {
		return t.vals[i], true
	}
	return nilValue, false
}

// set writes k, adding a slot (a shape transition) when k is new.
func (t *ivTable) set(mrb *MrbState, k MrbSym, v Value) {
	if i := t.shape.slot(k); i >= 0 {
		t.vals[i] = v
		return
	}
	s := t.shape
	if s == nil {
		s = mrb.rootShape
	}
	t.shape = s.child(k)
	t.vals = append(t.vals, v)
}

// del removes k. The remaining names get a fresh path from the root, so
// shapes stay append-only.
func (t *ivTable) del(mrb *MrbState, k MrbSym) (Value, bool) {
	if t == nil {
		return nilValue, false
	}
	i := t.shape.slot(k)
	if i < 0 {
		return nilValue, false
	}
	v := t.vals[i]
	keys, vals := t.shape.keys(), t.vals
	t.shape, t.vals = nil, make([]Value, 0, len(vals)-1)
	for j, key := range keys {
		if j != i {
			t.set(mrb, key, vals[j])
		}
	}
	return v, true
}

// keys returns the names in slot order.
func (t *ivTable) keys() []MrbSym {
	if t == nil {
		return nil
	}
	return t.shape.keys()
}

// len is the number of variables.
func (t *ivTable) len() int {
	if t == nil {
		return 0
	}
	return len(t.vals)
}

// ivCache is the cache of a GETIV/SETIV instruction or an attr call site:
// the slot of the name under shape, and the transition a SETIV made last
// (adding the name to a table of shape from gives shape to). A shape fixes
// the layout and a table's vals always has one entry per slot, so a hit is
// a pointer compare and an index.
type ivCache struct {
	shape    *shape
	idx      int32
	from, to *shape
}

// objectIVs returns the variable table of v when v is a plain object.
func objectIVs(v Value) *ivTable {
	if v.Type() != MrbTTObject {
		return nil
	}
	return v.obj().iv
}

// getIV reads name from self through cache ic.
func (mrb *MrbState) getIV(ic *ivCache, self Value, name MrbSym) Value {
	if self == 0 || self&7 != 0 || Type((self>>3)&0x1f) != MrbTTObject {
		return mrb.IVGet(self, name)
	}
	t := mrb.obj(self).iv
	if t == nil {
		return mrb.IVGet(self, name)
	}
	if t.shape == ic.shape && t.shape != nil {
		return t.vals[ic.idx]
	}
	i := t.shape.slot(name)
	if i < 0 {
		return nilValue
	}
	ic.shape, ic.idx = t.shape, int32(i)
	return t.vals[i]
}

// setIV writes name on self through cache ic.
func (mrb *MrbState) setIV(ic *ivCache, self Value, name MrbSym, v Value) error {
	if self == 0 || self&7 != 0 || Type((self>>3)&0x1f) != MrbTTObject {
		return mrb.IVSet(self, name, v)
	}
	o := mrb.obj(self)
	t := o.iv
	if t == nil || o.frozen {
		return mrb.IVSet(self, name, v)
	}
	if t.shape == ic.shape && t.shape != nil {
		t.vals[ic.idx] = v
		mrb.wb(&o.RBasic, v)
		return nil
	}
	if t.shape == ic.from && ic.to != nil {
		t.vals = append(t.vals, v)
		t.shape = ic.to
		mrb.wb(&o.RBasic, v)
		if len(t.vals) > int(o.c.ivHint) {
			o.c.ivHint = uint16(len(t.vals))
		}
		return nil
	}
	before := t.shape
	mrb.ivSetBasic(&o.RBasic, name, v)
	if after := t.shape; after == before {
		ic.shape, ic.idx = after, int32(after.slot(name))
	} else {
		ic.from, ic.to = before, after
	}
	return nil
}
