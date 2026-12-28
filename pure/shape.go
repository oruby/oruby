// Object shapes: the layout of an instance-variable table, shared.
// Port of: mruby's iv shapes (include/mruby/object.h MRB_FL_OBJ_SHAPED,
// variable.c iv shape cache); the scheme is MRI's object shapes (3.2+).

package pure

import (
	"slices"
	"sync"
	"sync/atomic"
)

const (
	shapeChunkShift = 10
	shapeChunkSize  = 1 << shapeChunkShift // 1024
	maxShapeChunks  = 1024                 // in shapeChunks; the rest are in shapeMore
)

var (
	shapeChunks [maxShapeChunks]atomic.Pointer[[shapeChunkSize]*shape]
	shapeMore   atomic.Pointer[[]*[shapeChunkSize]*shape] // replaced, never changed, when it grows
	shapeMu     sync.Mutex
	shapeNext   uint32 = 1 // 0 means empty/nil shape
)

func registerShape(s *shape) uint32 {
	shapeMu.Lock()
	defer shapeMu.Unlock()
	id := shapeNext
	chunkIdx := int(id >> shapeChunkShift)
	shapeNext++
	var chunk *[shapeChunkSize]*shape
	if chunkIdx < maxShapeChunks {
		if chunk = shapeChunks[chunkIdx].Load(); chunk == nil {
			chunk = new([shapeChunkSize]*shape)
			shapeChunks[chunkIdx].Store(chunk)
		}
	} else {
		var more []*[shapeChunkSize]*shape
		if p := shapeMore.Load(); p != nil {
			more = *p
		}
		if chunkIdx -= maxShapeChunks; chunkIdx == len(more) {
			more = append(slices.Clip(more), new([shapeChunkSize]*shape))
			shapeMore.Store(&more)
		}
		chunk = more[chunkIdx]
	}
	s.id = id
	chunk[id&(shapeChunkSize-1)] = s
	return id
}

// releaseShapes takes the shapes of a closed state's own tree out of the
// registry, so they can be collected. Their ids are not used again.
func releaseShapes(root *shape) {
	if root == nil || root.shared {
		return
	}
	shapeMu.Lock()
	defer shapeMu.Unlock()
	todo := []*shape{root}
	for len(todo) > 0 {
		s := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, c := range s.next {
			todo = append(todo, c)
		}
		if s.id != 0 {
			*shapeSlot(s.id) = nil
		}
	}
}

func shapeSlot(id uint32) **shape {
	i := id >> shapeChunkShift
	if i < maxShapeChunks {
		return &shapeChunks[i].Load()[id&(shapeChunkSize-1)]
	}
	return &(*shapeMore.Load())[i-maxShapeChunks][id&(shapeChunkSize-1)]
}

func shapeByID(id uint32) *shape {
	if id == 0 {
		return nil
	}
	return *shapeSlot(id)
}

func shapeIDOf(s *shape) uint32 {
	if s == nil {
		return 0
	}
	return s.id
}

// shape is one layout of a variable table: which names are in which slots.
// Shapes form a tree per state (or shared across states in a SharedRuntime),
// rooted at the empty shape: adding a name moves a table to the child shape
// for that name, so every object whose variables were set in the same order
// shares one shape and stores only its values. A table's keys are the names
// on the path from its shape to the root, in slot order.
//
// A shape is immutable once made, so a cache keyed by a shape ID
// (GETIV/SETIV sites) can never see a different layout under it.
type shape struct {
	id      uint32
	parent  *shape
	key     MrbSym // the name in slot n-1 (unused at the root)
	n       int    // number of slots
	shared  bool
	mu      sync.RWMutex
	next    map[MrbSym]*shape
	lookups atomic.Uint32
	index   atomic.Pointer[shapeIndex] // name -> slot, built after shapeIndexThreshold lookups when n > shapeScan
}

// shapeIndex maps the names of the shapes on one path from the root to
// their slots, up to slot n-1. A name has the same slot in every shape on
// its path, so the shapes of a path share one index (a module that gets its
// constants one by one builds one table, not one per size): a shape takes a
// name the index finds only at a slot below its own size.
//
// Entries are only added, each written once, so lookups need no lock even
// while another shape of the path (in a SharedRuntime, of another state)
// extends the index: a shape's own names were all in before it was given
// the index, and those added later are at slots it does not take.
type shapeIndex struct {
	mu  sync.Mutex // writers
	tab atomic.Pointer[shapeTab]
	cnt int // entries, under mu
	n   int // slots covered, under mu
}

// shapeTab is an open-addressing table of name<<32 | slot+1 (0: empty).
type shapeTab struct {
	e     []atomic.Uint64
	shift uint
}

func newShapeIndex(n int) *shapeIndex {
	ix := &shapeIndex{}
	ix.tab.Store(newShapeTab(n))
	return ix
}

func newShapeTab(n int) *shapeTab {
	bits := uint(3)
	for 1<<bits < 2*n {
		bits++
	}
	return &shapeTab{e: make([]atomic.Uint64, 1<<bits), shift: 32 - bits}
}

func (t *shapeTab) home(k MrbSym) int { return int((uint32(k) * 0x9E3779B1) >> t.shift) }

func (ix *shapeIndex) get(k MrbSym) (int, bool) {
	t := ix.tab.Load()
	mask := len(t.e) - 1
	for i := t.home(k); ; i = (i + 1) & mask {
		e := t.e[i].Load()
		if e == 0 {
			return 0, false
		}
		if MrbSym(e>>32) == k {
			return int(uint32(e)) - 1, true
		}
	}
}

// put adds k at slot, under mu (or before the index is published).
func (ix *shapeIndex) put(k MrbSym, slot int) {
	t := ix.tab.Load()
	if (ix.cnt+1)*2 > len(t.e) {
		nt := newShapeTab(len(t.e))
		for i := range t.e {
			if e := t.e[i].Load(); e != 0 {
				nt.insert(e)
			}
		}
		ix.tab.Store(nt)
		t = nt
	}
	t.insert(uint64(k)<<32 | uint64(slot+1))
	ix.cnt++
}

func (t *shapeTab) insert(e uint64) {
	mask := len(t.e) - 1
	i := t.home(MrbSym(e >> 32))
	for t.e[i].Load() != 0 {
		i = (i + 1) & mask
	}
	t.e[i].Store(e)
}

// buildIndex gives s an index: its nearest indexed ancestor's, extended to
// s's slots, when that index holds s's names wherever the two overlap (it
// was not extended along another branch), else a new one.
func (s *shape) buildIndex() *shapeIndex {
	if s.shared {
		s.mu.Lock()
		defer s.mu.Unlock()
		if ix := s.index.Load(); ix != nil {
			return ix
		}
	}
	p := s.parent
	for p != nil && p.n > 0 && p.index.Load() == nil {
		p = p.parent
	}
	if p != nil {
		if ix := p.index.Load(); ix != nil {
			ix.mu.Lock()
			onPath := true
			for x := s; x != p; x = x.parent {
				if x.n <= ix.n {
					if i, ok := ix.get(x.key); !ok || i != x.n-1 {
						onPath = false
						break
					}
				}
			}
			if onPath {
				for x := s; x != p && x.n > ix.n; x = x.parent {
					ix.put(x.key, x.n-1)
				}
				ix.n = max(ix.n, s.n)
				ix.mu.Unlock()
				s.index.Store(ix)
				return ix
			}
			ix.mu.Unlock()
		}
	}
	ix := newShapeIndex(s.n)
	for x := s; x.n > 0; x = x.parent {
		ix.put(x.key, x.n-1)
	}
	ix.n = s.n
	s.index.Store(ix)
	return ix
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
		registerShape(c)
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
	registerShape(c)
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
		ix := s.index.Load()
		if ix == nil && s.lookups.Add(1) >= shapeIndexThreshold {
			ix = s.buildIndex()
		}
		if ix != nil {
			if i, ok := ix.get(k); ok && i < s.n {
				return i
			}
			return -1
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
// the slot of the name under shapeID, and the transition a SETIV made last
// (adding the name to a table of shape fromID gives shape toID). A shape fixes
// the layout and a table's vals always has one entry per slot, so a hit is
// an integer compare and an index.
type ivCache struct {
	shapeID  uint32
	idx      int32
	fromID   uint32
	toID     uint32
	shape2ID uint32
	idx2     int32
	// name is the variable getIV's entries are for: an attr_reader call
	// site can reach readers of different variables, and shapes are
	// shared between classes
	name MrbSym
}

// getIV reads name from self through cache ic.
func (mrb *MrbState) getIV(ic *ivCache, self Value, name MrbSym) Value {
	if self == 0 || self&7 != 0 {
		return mrb.IVGet(self, name)
	}
	if Type((self>>3)&0x1f) == MrbTTObject {
		o := mrb.obj(self)
		sid := o.shapeID
		if sid == 0 {
			return nilValue
		}
		if ic.name == name {
			if sid == ic.shapeID {
				return mrb.objGetSlot(o, int(ic.idx))
			}
			if sid == ic.shape2ID {
				return mrb.objGetSlot(o, int(ic.idx2))
			}
		}
		i := shapeByID(sid).slot(name)
		if i < 0 {
			return nilValue
		}
		if ic.name != name {
			ic.name, ic.shape2ID = name, 0
		} else {
			ic.shape2ID, ic.idx2 = ic.shapeID, ic.idx
		}
		ic.shapeID, ic.idx = sid, int32(i)
		return mrb.objGetSlot(o, i)
	}
	t := mrb.basicIV(self.basic())
	if t.shape == nil {
		return nilValue
	}
	sid := t.shape.id
	if ic.name == name && sid != 0 {
		if sid == ic.shapeID {
			return t.vals[ic.idx]
		}
		if sid == ic.shape2ID {
			return t.vals[ic.idx2]
		}
	}
	i := t.shape.slot(name)
	if i < 0 {
		return nilValue
	}
	if ic.name != name {
		ic.name, ic.shape2ID = name, 0
	} else {
		ic.shape2ID, ic.idx2 = ic.shapeID, ic.idx
	}
	ic.shapeID, ic.idx = sid, int32(i)
	return t.vals[i]
}

// setIV writes name on self through cache ic.
func (mrb *MrbState) setIV(ic *ivCache, self Value, name MrbSym, v Value) error {
	if self == 0 || self&7 != 0 || Type((self>>3)&0x1f) != MrbTTObject {
		return mrb.IVSet(self, name, v)
	}
	o := mrb.obj(self)
	if o.frozen {
		return mrb.IVSet(self, name, v)
	}
	if ic.name != name {
		*ic = ivCache{name: name}
	}
	sid := o.shapeID
	if sid == ic.shapeID && sid != 0 {
		mrb.objSetSlot(o, int(ic.idx), v)
		mrb.wb(&o.RBasic, v)
		return nil
	}
	if sid == ic.fromID && ic.toID != 0 {
		mrb.objAppendSlot(o, v)
		o.shapeID = ic.toID
		mrb.wb(&o.RBasic, v)
		if cls := mrb.basicClass(&o.RBasic); cls != nil && o.ivLen > cls.ivHint {
			cls.ivHint = o.ivLen
		}
		return nil
	}
	before := sid
	mrb.ivSetBasic(&o.RBasic, name, v)
	if after := o.shapeID; after == before {
		ic.shapeID, ic.idx = after, int32(shapeByID(after).slot(name))
	} else {
		ic.fromID, ic.toID = before, after
	}
	return nil
}
