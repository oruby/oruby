// RArray.
// Port of: src/array.c, include/mruby/array.h

package pure

import "unsafe"

// RArray is an Array (struct RArray).
type RArray struct {
	RBasic
	a []Value
}

// aryRoom is the buffer aryUnshift gave ary, with free slots before the
// elements. ary.a still lies in buf as long as nothing has replaced it.
type aryRoom struct {
	ary *RArray
	buf []Value
}

// aryUnshift puts vals before a's elements. A longer Array gets room at the
// front for the next ones, half its length, so n calls cost n, not n*n.
func (mrb *MrbState) aryUnshift(a *RArray, vals []Value) {
	k, n := len(vals), len(a.a)
	if k == 0 {
		return
	}
	if n < 32 {
		a.a = append(append([]Value(nil), vals...), a.a...)
		return
	}
	slot := int(mrb.aryRoomNext)
	for i := range mrb.aryRooms {
		e := &mrb.aryRooms[i]
		if e.ary != a {
			continue
		}
		slot = i
		base, at := uintptr(unsafe.Pointer(unsafe.SliceData(e.buf))), uintptr(unsafe.Pointer(unsafe.SliceData(a.a)))
		if at < base || at >= base+uintptr(cap(e.buf))*unsafe.Sizeof(Value(0)) {
			break // a new buffer since
		}
		if off := int((at - base) / unsafe.Sizeof(Value(0))); off >= k {
			copy(e.buf[off-k:off], vals)
			a.a = e.buf[off-k : off+n]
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
	copy(buf[room+k:], a.a)
	a.a = buf[room:]
	mrb.aryRooms[slot] = aryRoom{ary: a, buf: buf}
}

func (a *RArray) Value() Value { return objValue(&a.RBasic) }

// RArraySlice returns the backing slice of an Array Value, or nil.
func RArraySlice(v Value) []Value {
	if v.Type() != MrbTTArray {
		return nil
	}
	return v.ary().a
}

// RArrayLen returns the length of an Array Value (0 otherwise).
func RArrayLen(v Value) int {
	if v.Type() != MrbTTArray {
		return 0
	}
	return len(v.ary().a)
}

// AryNew makes an empty Array (mrb_ary_new).
func (mrb *MrbState) AryNew() Value {
	if allocStatEnabled {
		mrb.aryStatNote(0)
	}
	r := mrb.allocAry()
	r.a = r.a[:0]
	r.tt = MrbTTArray
	r.setClass(mrb.arrayClass)
	return mrb.registerObj(&r.RBasic)
}

// AryNewCapa makes an empty Array with initial capacity capa (mrb_ary_new_capa).
func (mrb *MrbState) AryNewCapa(capa int) Value {
	if capa <= 0 {
		return mrb.AryNew()
	}
	if allocStatEnabled {
		mrb.aryStatNote(0)
	}
	r := mrb.allocAry()
	if cap(r.a) >= capa {
		r.a = r.a[:0]
	} else {
		r.a = make([]Value, 0, capa)
	}
	r.tt = MrbTTArray
	r.setClass(mrb.arrayClass)
	return mrb.registerObj(&r.RBasic)
}

// AryNewFrom makes an Array of a copy of vals (mrb_ary_new_from_values).
func (mrb *MrbState) AryNewFrom(vals []Value) Value {
	if allocStatEnabled {
		mrb.aryStatNote(len(vals))
	}
	r := mrb.allocAry()
	if len(vals) == 0 {
		r.a = r.a[:0]
	} else {
		r.a = append(r.a[:0], vals...)
	}
	r.tt = MrbTTArray
	r.setClass(mrb.arrayClass)
	return mrb.registerObj(&r.RBasic)
}

// AryNewFromValues makes an Array from variadic vals (mrb_ary_new_from_values).
func (mrb *MrbState) AryNewFromValues(vals ...Value) Value {
	return mrb.AryNewFrom(vals)
}

// allocAry is an Array to fill in, with a dead one's buffer when there is
// one.
func (mrb *MrbState) allocAry() *RArray {
	if a := popAry(&mrb.freeArys); a != nil {
		return a
	}
	if a := popAry(&mrb.freeArysBare); a != nil {
		return a
	}
	return &RArray{}
}

// allocAryBare is allocAry for a caller that brings its own buffer.
func (mrb *MrbState) allocAryBare() *RArray {
	if a := popAry(&mrb.freeArysBare); a != nil {
		return a
	}
	if a := popAry(&mrb.freeArys); a != nil {
		return a
	}
	return &RArray{}
}

func popAry(l *[]*RArray) *RArray {
	n := len(*l)
	if n == 0 {
		return nil
	}
	a := (*l)[n-1]
	(*l)[n-1] = nil
	*l = (*l)[:n-1]
	return a
}

// aryBuf is an empty buffer for n elements to build a result in, a dead
// Array's when the next one is large enough. It is the caller's alone, who
// makes an Array of it with aryValue (or drops it).
func (mrb *MrbState) aryBuf(n int) []Value {
	if n == 0 {
		return nil
	}
	if l := len(mrb.freeArys); l > 0 && cap(mrb.freeArys[l-1].a) >= n {
		a := popAry(&mrb.freeArys)
		b := a.a[:0]
		a.a = nil
		mrb.freeArysBare = append(mrb.freeArysBare, a)
		return b
	}
	return make([]Value, 0, n)
}

// aryValue makes an Array owning a: its buffer, which the nursery GC
// clears and reuses for another Array once this one is garbage. a must be
// a fresh slice nothing else holds: never GetArgs (the caller's registers),
// a frame's stack, or another object's storage (use AryNewFrom to copy).
func (mrb *MrbState) aryValue(a []Value) Value {
	if allocStatEnabled {
		mrb.aryStatNote(len(a))
	}
	r := mrb.allocAryBare()
	r.a = a
	r.tt = MrbTTArray
	r.setClass(mrb.arrayClass)
	return mrb.registerObj(&r.RBasic)
}

func (mrb *MrbState) aryNew2(v0, v1 Value) Value {
	b := mrb.aryBuf(2)
	b = append(b, v0, v1)
	return mrb.aryValue(b)
}

// AryPush appends v (mrb_ary_push).
func (mrb *MrbState) AryPush(ary, v Value) {
	a := ary.ary()
	a.a = aryPush(a.a, v)
	mrb.wb(&a.RBasic, v)
}

// AryUnshift prepends v (mrb_ary_unshift).
func (mrb *MrbState) AryUnshift(ary, v Value) {
	a := ary.ary()
	a.a = append([]Value{v}, a.a...)
	mrb.wb(&a.RBasic, v)
}

func (mrb *MrbState) AryEntry(ary Value, idx int) Value {
	if ary.Type() != MrbTTArray {
		return nilValue
	}
	return aryEntry(ary.ary().a, idx)
}

func (mrb *MrbState) AryRef(ary Value, idx int) Value {
	return mrb.AryEntry(ary, idx)
}

func (mrb *MrbState) AryPop(ary Value) Value {
	if ary.Type() != MrbTTArray {
		return nilValue
	}
	a := ary.ary()
	if len(a.a) == 0 {
		return nilValue
	}
	v := a.a[len(a.a)-1]
	a.a = a.a[:len(a.a)-1]
	return v
}

func (mrb *MrbState) ArrayP(v Value) bool { return v.Type() == MrbTTArray }

// aryPush appends v to an Array's elements, doubling the capacity when they
// are full (ary_expand_capa). Go's append grows a large slice by about 1.25x,
// so an Array filled one push at a time would be copied into a new block (of
// fresh pages) several times as often: 300k pushes took 3.1 ms, 33
// allocations and 41 MB; doubling takes 1.8 ms, 17 and 25 MB.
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
func aryReserve(a *RArray, n int) {
	if n > 0 && len(a.a)+n > cap(a.a) {
		na := make([]Value, len(a.a), len(a.a)+n)
		copy(na, a.a)
		a.a = na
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
	if i >= len(a.a) {
		if i < cap(a.a) {
			n := len(a.a)
			a.a = a.a[:i+1]
			clear(a.a[n:i])
		} else {
			a.a = aryExpand(a.a, i+1-len(a.a))[:i+1]
		}
	}
	a.a[i] = v
	mrb.wb(&a.RBasic, v)
}

// splat converts v for `*v` (OP_ARYSPLAT): an Array copy, the result of
// #to_a, or [v].
func (mrb *MrbState) splat(v Value) (Value, error) {
	if v.Type() == MrbTTArray {
		return mrb.AryNewFrom(v.ary().a), nil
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
			return mrb.AryNewFrom(r.ary().a), nil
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
