// RArray.
// Port of: src/array.c, include/mruby/array.h

package pure

import (
	"iter"
	"unsafe"
)

// RArray slab layout. RArray is exactly 64 bytes with zero Go pointers so
// Go places every slab in a noscan span (0 bytes scanned by Go GC).
const (
	aryInlineCap = 4
	arySlabShift = 10
	arySlabSize  = 1 << arySlabShift // 1024 (64 KB noscan slab)
	arySlabMask  = arySlabSize - 1
	arySlabIDBit = uint32(1) << 29 // disjoint from objSlabIDBit (1<<31) and strSlabIDBit (1<<30)
)

// RArray is an Array (struct RArray), stored in mrb.arySlabs.
// When bufIdx == 0, elements are inline[:alen:alen] (<= 4 elements, 0 Go allocs).
// When bufIdx > 0, elements are mrb.aryBufs[bufIdx] (len == alen).
type RArray struct {
	RBasic
	alen   uint32
	bufIdx uint32
	inline [aryInlineCap]Value
}

func (a *RArray) Value() Value { return objValue(&a.RBasic) }

func (a *RArray) len() int { return int(a.alen) }

func (a *RArray) slice() []Value {
	if a.bufIdx == 0 {
		return a.inline[:a.alen:a.alen]
	}
	return stateAryBufs[a.val>>52][a.bufIdx]
}

func (a *RArray) cap() int {
	if a.bufIdx == 0 {
		return aryInlineCap
	}
	return cap(stateAryBufs[a.val>>52][a.bufIdx])
}

func (mrb *MrbState) aryAt(id uint32) *RArray {
	slot := id &^ arySlabIDBit
	return &mrb.arySlabs[slot>>arySlabShift][slot&arySlabMask]
}

func (mrb *MrbState) arySlice(a *RArray) []Value {
	if a.bufIdx == 0 {
		return a.inline[:a.alen:a.alen]
	}
	return mrb.aryBufs[a.bufIdx]
}

func (mrb *MrbState) allocAryBuf(b []Value) uint32 {
	var idx uint32
	if n := len(mrb.aryBufFree); n > 0 {
		idx = mrb.aryBufFree[n-1]
		mrb.aryBufFree = mrb.aryBufFree[:n-1]
		mrb.aryBufs[idx] = b
		return idx
	}
	idx = uint32(len(mrb.aryBufs))
	mrb.aryBufs = append(mrb.aryBufs, b)
	stateAryBufs[mrb.stateID] = mrb.aryBufs
	return idx
}

// live iterates over a's elements, reading the length and the element anew at
// each step, as MRI's loops do. slice() aliases the Array's storage: a loop
// that runs Ruby code (a block, ==, to_s, ...) must not hold it, because the
// code may change the Array.
func (a *RArray) live() iter.Seq2[int, Value] {
	return func(yield func(int, Value) bool) {
		for i := 0; i < int(a.alen); i++ {
			if !yield(i, a.slice()[i]) {
				return
			}
		}
	}
}

// at is a[i], or nil past the end.
func (a *RArray) at(i int) Value {
	if i < 0 || i >= int(a.alen) {
		return nilValue
	}
	return a.slice()[i]
}

// recycleAryBuf frees the buffer of a dead Array and keeps it for
// takeAryBuf. Only a collection may call it: a buffer that a living Array
// gave up can still be read by a method further up the stack.
func (mrb *MrbState) recycleAryBuf(idx uint32) {
	if idx == 0 || int(idx) >= len(mrb.aryBufs) {
		return
	}
	buf := mrb.aryBufs[idx]
	if cap(buf) > 0 && cap(buf) <= 32 && len(mrb.freeAryBufs) < maxNurseryFreePool {
		clear(buf[:cap(buf)])
		mrb.freeAryBufs = append(mrb.freeAryBufs, buf[:0])
	}
	mrb.freeAryBufSlot(idx)
}

// freeAryBufSlot gives up a living Array's buffer: its index is free again,
// the memory is left to Go's collector.
func (mrb *MrbState) freeAryBufSlot(idx uint32) {
	if idx == 0 || int(idx) >= len(mrb.aryBufs) {
		return
	}
	mrb.aryBufs[idx] = nil
	mrb.aryBufFree = append(mrb.aryBufFree, idx)
}

func (mrb *MrbState) takeAryBuf(need int) []Value {
	if need <= 32 && len(mrb.freeAryBufs) > 0 {
		n := len(mrb.freeAryBufs) - 1
		buf := mrb.freeAryBufs[n]
		mrb.freeAryBufs[n] = nil
		mrb.freeAryBufs = mrb.freeAryBufs[:n]
		if cap(buf) >= need {
			return buf[:0]
		}
	}
	if need < 8 {
		need = 8
	}
	return make([]Value, 0, need)
}

func (mrb *MrbState) takeArySlab() *[arySlabSize]RArray {
	if n := len(mrb.freeArySlabs); n > 0 {
		s := mrb.freeArySlabs[n-1]
		mrb.freeArySlabs[n-1] = nil
		mrb.freeArySlabs = mrb.freeArySlabs[:n-1]
		return s
	}
	return new([arySlabSize]RArray)
}

func (mrb *MrbState) releaseArySlabs(from int) {
	for i := from; i < len(mrb.arySlabs); i++ {
		if s := mrb.arySlabs[i]; s != nil && s != mrb.noArySlab && len(mrb.freeArySlabs) < maxFreeSlabs {
			mrb.freeArySlabs = append(mrb.freeArySlabs, s)
		}
	}
	clear(mrb.arySlabs[from:])
	mrb.arySlabs = mrb.arySlabs[:from]
}

func (mrb *MrbState) allocAryWithClass(classID uint32) *RArray {
	if allocStatEnabled {
		mrb.allocStatNote(MrbTTArray)
	}
	var slot uint32
	if mrb.nurseryStart == 0 {
		if n := len(mrb.aryFree); n > 0 {
			slot = mrb.aryFree[n-1]
			mrb.aryFree = mrb.aryFree[:n-1]
		} else {
			slot = mrb.aryLen
			mrb.aryLen++
			if int(slot>>arySlabShift) >= len(mrb.arySlabs) {
				mrb.arySlabs = append(mrb.arySlabs, mrb.takeArySlab())
				stateArySlabs[mrb.stateID] = mrb.arySlabs
			}
		}
	} else if fn := len(mrb.aryNurseryFree); fn > 0 {
		slot = mrb.aryNurseryFree[fn-1]
		mrb.aryNurseryFree = mrb.aryNurseryFree[:fn-1]
	} else {
		slot = mrb.aryLen
		mrb.aryLen++
		if int(slot>>arySlabShift) >= len(mrb.arySlabs) {
			mrb.arySlabs = append(mrb.arySlabs, mrb.takeArySlab())
			stateArySlabs[mrb.stateID] = mrb.arySlabs
		}
	}
	id := slot | arySlabIDBit
	a := &mrb.arySlabs[slot>>arySlabShift][slot&arySlabMask]
	v := makeObjValue(mrb.stateID, MrbTTArray, id)
	a.tt = MrbTTArray
	a.classID = classID
	a.val = v
	mrb.gcArena = append(mrb.gcArena, id)
	mrb.gcLive++
	mrb.gcAllocSinceGC++
	if mrb.gcAllocSinceGC == mrb.gcThreshold && !mrb.gcDisabled {
		mrb.intr.Or(intrGC)
	}
	return a
}

func (mrb *MrbState) allocAry() *RArray {
	return mrb.allocAryWithClass(mrb.aryClassID)
}

func (mrb *MrbState) arySetOwned(a *RArray, vs []Value) {
	if len(vs) <= aryInlineCap {
		copy(a.inline[:], vs)
		if int(a.alen) > len(vs) && a.bufIdx == 0 {
			clear(a.inline[len(vs):a.alen])
		}
		a.alen = uint32(len(vs))
		if a.bufIdx != 0 {
			mrb.freeAryBufSlot(a.bufIdx)
			a.bufIdx = 0
		}
		mrb.wbSlice(&a.RBasic, a.inline[:a.alen])
		return
	}
	if a.bufIdx == 0 {
		a.bufIdx = mrb.allocAryBuf(vs)
	} else {
		mrb.aryBufs[a.bufIdx] = vs
	}
	a.alen = uint32(len(vs))
	mrb.wbSlice(&a.RBasic, vs)
}

func (mrb *MrbState) arySetCopy(a *RArray, vs []Value) {
	if len(vs) <= aryInlineCap {
		copy(a.inline[:], vs)
		if int(a.alen) > len(vs) && a.bufIdx == 0 {
			clear(a.inline[len(vs):a.alen])
		}
		a.alen = uint32(len(vs))
		if a.bufIdx != 0 {
			mrb.freeAryBufSlot(a.bufIdx)
			a.bufIdx = 0
		}
		mrb.wbSlice(&a.RBasic, a.inline[:a.alen])
		return
	}
	if a.bufIdx == 0 {
		nb := append(mrb.takeAryBuf(len(vs)), vs...)
		a.bufIdx = mrb.allocAryBuf(nb)
		a.alen = uint32(len(nb))
		mrb.wbSlice(&a.RBasic, nb)
		return
	}
	cur := mrb.aryBufs[a.bufIdx]
	if len(cur) > 0 && len(vs) > 0 && &cur[0] == &vs[0] {
		nb := append(mrb.takeAryBuf(len(vs)), vs...)
		mrb.aryBufs[a.bufIdx] = nb
		a.alen = uint32(len(nb))
		mrb.wbSlice(&a.RBasic, nb)
		return
	}
	if cap(cur) >= len(vs) {
		n := copy(cur[:cap(cur)], vs)
		clear(cur[n:cap(cur)])
		mrb.aryBufs[a.bufIdx] = cur[:n]
	} else {
		nb := append(mrb.takeAryBuf(len(vs)), vs...)
		mrb.aryBufs[a.bufIdx] = nb
	}
	a.alen = uint32(len(vs))
	mrb.wbSlice(&a.RBasic, mrb.aryBufs[a.bufIdx])
}

func (mrb *MrbState) aryClear(a *RArray) {
	if a.bufIdx == 0 {
		clear(a.inline[:a.alen])
		a.alen = 0
		return
	}
	buf := mrb.aryBufs[a.bufIdx]
	clear(buf)
	mrb.aryBufs[a.bufIdx] = buf[:0]
	a.alen = 0
}

func (mrb *MrbState) aryTruncate(a *RArray, n int) {
	if n < 0 {
		n = 0
	}
	cur := int(a.alen)
	if n >= cur {
		return
	}
	if a.bufIdx == 0 {
		clear(a.inline[n:cur])
		a.alen = uint32(n)
		return
	}
	buf := mrb.aryBufs[a.bufIdx]
	clear(buf[n:cur])
	mrb.aryBufs[a.bufIdx] = buf[:n]
	a.alen = uint32(n)
}

func (mrb *MrbState) aryPushVal(a *RArray, v Value) {
	if a.bufIdx == 0 {
		n := int(a.alen)
		if n < aryInlineCap {
			a.inline[n] = v
			a.alen = uint32(n + 1)
			mrb.wb(&a.RBasic, v)
			return
		}
		nb := mrb.takeAryBuf(8)
		nb = append(nb, a.inline[:n]...)
		nb = append(nb, v)
		clear(a.inline[:])
		a.bufIdx = mrb.allocAryBuf(nb)
		a.alen = uint32(len(nb))
		mrb.wb(&a.RBasic, v)
		return
	}
	nb := aryPush(mrb.aryBufs[a.bufIdx], v)
	mrb.aryBufs[a.bufIdx] = nb
	a.alen = uint32(len(nb))
	mrb.wb(&a.RBasic, v)
}

func (mrb *MrbState) aryPushSlice(a *RArray, vs []Value) {
	if len(vs) == 0 {
		return
	}
	if a.bufIdx == 0 {
		n := int(a.alen)
		if n+len(vs) <= aryInlineCap {
			copy(a.inline[n:], vs)
			a.alen = uint32(n + len(vs))
			mrb.wbSlice(&a.RBasic, vs)
			return
		}
		nb := mrb.takeAryBuf(n + len(vs))
		nb = append(nb, a.inline[:n]...)
		nb = append(nb, vs...)
		clear(a.inline[:])
		a.bufIdx = mrb.allocAryBuf(nb)
		a.alen = uint32(len(nb))
		mrb.wbSlice(&a.RBasic, vs)
		return
	}
	nb := aryCat(mrb.aryBufs[a.bufIdx], vs)
	mrb.aryBufs[a.bufIdx] = nb
	a.alen = uint32(len(nb))
	mrb.wbSlice(&a.RBasic, vs)
}

func (mrb *MrbState) aryPopVal(a *RArray) (Value, bool) {
	n := int(a.alen)
	if n == 0 {
		return nilValue, false
	}
	n--
	if a.bufIdx == 0 {
		v := a.inline[n]
		a.inline[n] = nilValue
		a.alen = uint32(n)
		return v, true
	}
	buf := mrb.aryBufs[a.bufIdx]
	v := buf[n]
	buf[n] = nilValue
	mrb.aryBufs[a.bufIdx] = buf[:n]
	a.alen = uint32(n)
	return v, true
}

// aryRoom is the buffer aryUnshift gave ary, with free slots before the
// elements. ary's slice still lies in buf as long as nothing has replaced it.
type aryRoom struct {
	ary *RArray
	buf []Value
}

// aryUnshift puts vals before a's elements. A longer Array gets room at the
// front for the next ones, half its length, so n calls cost n, not n*n.
func (mrb *MrbState) aryUnshift(a *RArray, vals []Value) {
	k, n := len(vals), int(a.alen)
	if k == 0 {
		return
	}
	if n+k <= aryInlineCap && a.bufIdx == 0 {
		copy(a.inline[k:], a.inline[:n])
		copy(a.inline[:k], vals)
		a.alen = uint32(n + k)
		mrb.wbSlice(&a.RBasic, vals)
		return
	}
	cur := mrb.arySlice(a)
	if n < 32 {
		nb := make([]Value, k+n)
		copy(nb, vals)
		copy(nb[k:], cur)
		mrb.arySetOwned(a, nb)
		return
	}
	slot := int(mrb.aryRoomNext)
	for i := range mrb.aryRooms {
		e := &mrb.aryRooms[i]
		if e.ary != a {
			continue
		}
		slot = i
		base, at := uintptr(unsafe.Pointer(unsafe.SliceData(e.buf))), uintptr(unsafe.Pointer(unsafe.SliceData(cur)))
		if at < base || at >= base+uintptr(cap(e.buf))*unsafe.Sizeof(Value(0)) {
			break // a new buffer since
		}
		if off := int((at - base) / unsafe.Sizeof(Value(0))); off >= k {
			copy(e.buf[off-k:off], vals)
			mrb.aryBufs[a.bufIdx] = e.buf[off-k : off+n]
			a.alen = uint32(n + k)
			mrb.wbSlice(&a.RBasic, vals)
			return
		}
		break
	}
	if slot == int(mrb.aryRoomNext) {
		mrb.aryRoomNext = uint8((slot + 1) % len(mrb.aryRooms))
	}
	room := n/2 + 16
	buf := make([]Value, room+k+n, room+k+n+n/8)
	copy(buf[room:], vals)
	copy(buf[room+k:], cur)
	mrb.arySetOwned(a, buf[room:])
	mrb.aryRooms[slot] = aryRoom{ary: a, buf: buf}
}

// RArraySlice returns the backing slice of an Array Value, or nil.
func RArraySlice(v Value) []Value {
	if v.Type() != MrbTTArray {
		return nil
	}
	return v.ary().slice()
}

// RArrayLen returns the length of an Array Value (0 otherwise).
func RArrayLen(v Value) int {
	if v.Type() != MrbTTArray {
		return 0
	}
	return int(v.ary().alen)
}

// AryNew makes an empty Array (mrb_ary_new).
func (mrb *MrbState) AryNew() Value {
	if allocStatEnabled {
		mrb.aryStatNote(0)
	}
	return mrb.allocAry().val
}

// AryNewCapa makes an empty Array with initial capacity capa (mrb_ary_new_capa).
func (mrb *MrbState) AryNewCapa(capa int) Value {
	if capa <= aryInlineCap {
		return mrb.AryNew()
	}
	if allocStatEnabled {
		mrb.aryStatNote(0)
	}
	r := mrb.allocAry()
	r.bufIdx = mrb.allocAryBuf(mrb.takeAryBuf(capa))
	return r.val
}

// AryNewFrom makes an Array of a copy of vals (mrb_ary_new_from_values).
func (mrb *MrbState) AryNewFrom(vals []Value) Value {
	if allocStatEnabled {
		mrb.aryStatNote(len(vals))
	}
	r := mrb.allocAry()
	if len(vals) == 0 {
		return r.val
	}
	if len(vals) <= aryInlineCap {
		copy(r.inline[:], vals)
		r.alen = uint32(len(vals))
		return r.val
	}
	nb := append(mrb.takeAryBuf(len(vals)), vals...)
	r.bufIdx = mrb.allocAryBuf(nb)
	r.alen = uint32(len(nb))
	return r.val
}

// AryNewFromValues makes an Array from variadic vals (mrb_ary_new_from_values).
func (mrb *MrbState) AryNewFromValues(vals ...Value) Value {
	return mrb.AryNewFrom(vals)
}

// aryBuf is an empty buffer for n elements to build a result in, a dead
// Array's when the next one is large enough. It is the caller's alone, who
// makes an Array of it with aryValue (or drops it).
func (mrb *MrbState) aryBuf(n int) []Value {
	if n == 0 {
		return nil
	}
	if n <= aryInlineCap {
		return make([]Value, 0, n)
	}
	return mrb.takeAryBuf(n)
}

// aryValue makes an Array owning a: its buffer, which the nursery GC
// clears and reuses for another Array once this one is garbage. a must be
// a fresh slice nothing else holds: never GetArgs (the caller's registers),
// a frame's stack, or another object's storage (use AryNewFrom to copy).
func (mrb *MrbState) aryValue(a []Value) Value {
	if allocStatEnabled {
		mrb.aryStatNote(len(a))
	}
	r := mrb.allocAry()
	if len(a) <= aryInlineCap {
		copy(r.inline[:], a)
		r.alen = uint32(len(a))
		return r.val
	}
	r.bufIdx = mrb.allocAryBuf(a)
	r.alen = uint32(len(a))
	return r.val
}

func (mrb *MrbState) aryNew2(v0, v1 Value) Value {
	if allocStatEnabled {
		mrb.aryStatNote(2)
	}
	r := mrb.allocAry()
	r.inline[0] = v0
	r.inline[1] = v1
	r.alen = 2
	return r.val
}

// AryPush appends v (mrb_ary_push).
func (mrb *MrbState) AryPush(ary, v Value) {
	mrb.aryPushVal(mrb.ary(ary), v)
}

// AryUnshift prepends v (mrb_ary_unshift).
func (mrb *MrbState) AryUnshift(ary, v Value) {
	mrb.aryUnshift(mrb.ary(ary), []Value{v})
}

func (mrb *MrbState) AryEntry(ary Value, idx int) Value {
	if ary.Type() != MrbTTArray {
		return nilValue
	}
	return aryEntry(mrb.arySlice(mrb.ary(ary)), idx)
}

func (mrb *MrbState) AryRef(ary Value, idx int) Value {
	return mrb.AryEntry(ary, idx)
}

func (mrb *MrbState) AryPop(ary Value) Value {
	if ary.Type() != MrbTTArray {
		return nilValue
	}
	v, _ := mrb.aryPopVal(mrb.ary(ary))
	return v
}

func (mrb *MrbState) ArrayP(v Value) bool { return v.Type() == MrbTTArray }

// aryPush appends v to an Array's elements, doubling the capacity when they
// are full (ary_expand_capa).
func aryPush(a []Value, v Value) []Value {
	if len(a) == cap(a) {
		a = aryExpand(a, 1)
	}
	return append(a, v)
}

// aryCat appends vals as aryPush does.
func aryCat(a []Value, vals []Value) []Value {
	if len(a)+len(vals) > cap(a) {
		a = aryExpand(a, len(vals))
	}
	return append(a, vals...)
}

// aryExpand returns a with room for n more elements: double the capacity
// (at least 4), or more if n needs it.
func aryExpand(a []Value, n int) []Value {
	c := 2 * cap(a)
	if c < 4 {
		c = 4
	}
	for c < len(a)+n {
		c *= 2
	}
	na := make([]Value, len(a), c)
	copy(na, a)
	return na
}

// aryReserve makes room for n more elements of ary without changing it, so
// that the next n pushes do not reallocate (compiled loops whose push count is
// known up front: AotAryReserve).
func (mrb *MrbState) aryReserve(a *RArray, n int) {
	if n <= 0 {
		return
	}
	need := int(a.alen) + n
	if a.bufIdx == 0 {
		if need <= aryInlineCap {
			return
		}
		na := make([]Value, a.alen, need)
		copy(na, a.inline[:a.alen])
		clear(a.inline[:])
		a.bufIdx = mrb.allocAryBuf(na)
		return
	}
	cur := mrb.aryBufs[a.bufIdx]
	if need > cap(cur) {
		na := make([]Value, len(cur), need)
		copy(na, cur)
		mrb.aryBufs[a.bufIdx] = na
	}
}

func aryEntry(a []Value, i int) Value {
	if i < 0 {
		i += len(a)
	}
	if i < 0 || i >= len(a) {
		return nilValue
	}
	return a[i]
}

func (mrb *MrbState) arySet(a *RArray, i int, v Value) {
	if a.bufIdx == 0 {
		if i < aryInlineCap {
			a.inline[i] = v
			if i >= int(a.alen) {
				a.alen = uint32(i + 1)
			}
			mrb.wb(&a.RBasic, v)
			return
		}
		na := aryExpand(a.inline[:a.alen], i+1-int(a.alen))[:i+1]
		clear(a.inline[:])
		na[i] = v
		a.bufIdx = mrb.allocAryBuf(na)
		a.alen = uint32(i + 1)
		mrb.wb(&a.RBasic, v)
		return
	}
	cur := mrb.aryBufs[a.bufIdx]
	if i >= len(cur) {
		if i < cap(cur) {
			n := len(cur)
			cur = cur[:i+1]
			clear(cur[n:i])
		} else {
			cur = aryExpand(cur, i+1-len(cur))[:i+1]
		}
		mrb.aryBufs[a.bufIdx] = cur
		a.alen = uint32(i + 1)
	}
	cur[i] = v
	mrb.wb(&a.RBasic, v)
}

// splat converts v for `*v` (OP_ARYSPLAT): an Array copy, the result of
// #to_a, or [v].
func (mrb *MrbState) splat(v Value) (Value, error) {
	if v.Type() == MrbTTArray {
		return mrb.AryNewFrom(mrb.arySlice(mrb.ary(v))), nil
	}
	if v.IsNil() {
		return mrb.AryNew(), nil
	}
	if mrb.RespondTo(v, mrb.sym.toA) {
		r, err := mrb.Funcall(v, "to_a")
		if err != nil {
			return nilValue, err
		}
		if r.Type() == MrbTTArray {
			return mrb.AryNewFrom(mrb.arySlice(mrb.ary(r))), nil
		}
		if !r.IsNil() {
			return nilValue, mrb.errorf(mrb.typeError, "can't convert %s to Array", mrb.ClassName(mrb.ObjClass(v)))
		}
	}
	return mrb.AryNewFrom([]Value{v}), nil
}

// aryIndexTooSmall is the IndexError of a store at negative index i into an
// Array of n elements (as MRI words it: the minimum is -n).
func (mrb *MrbState) aryIndexTooSmall(i int64, n int) error {
	return mrb.errorf(mrb.indexError, "index %d too small for array; minimum: %d", i, -n)
}
