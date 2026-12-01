// RHash, the insertion-ordered Hash table.
// Port of: src/hash.c, include/mruby/hash.h

package pure

import (
	"math"
	"unsafe"
)

// RHash is an insertion-ordered Hash (struct RHash). Keys of the core
// value types hash by content (String by bytes, Integer/Float/Symbol by
// value); other objects hash by identity unless their class defines
// #hash, in which case #hash and #eql? are called.
type RHash struct {
	RBasic
	keys    []Value
	vals    []Value
	live    []bool
	nlive   int
	idx     map[hashKey][]int
	ifnone  Value
	defProc *RProc
}

func (h *RHash) Value() Value { return objValue(&h.RBasic) }

type hashKey struct {
	tt Type
	n  uint64
	s  string
	p  unsafe.Pointer
}

func newHash(mrb *MrbState) *RHash {
	h := &RHash{idx: make(map[hashKey][]int)}
	h.tt = MrbTTHash
	h.c = mrb.hashClass
	return h
}

// HashNew makes an empty Hash (mrb_hash_new).
func (mrb *MrbState) HashNew() Value { return newHash(mrb).Value() }

func (mrb *MrbState) keyOf(k Value) (hashKey, bool) {
	switch k.tt {
	case MrbTTFalse, MrbTTTrue, MrbTTSymbol, MrbTTInteger:
		return hashKey{tt: k.tt, n: k.n}, true
	case MrbTTFloat:
		f := k.Float()
		if f == 0 {
			f = 0 // -0.0 eql? 0.0
		}
		return hashKey{tt: k.tt, n: math.Float64bits(f)}, true
	case MrbTTString:
		return hashKey{tt: k.tt, s: string(k.str().b)}, true
	case MrbTTBigInt:
		return hashKey{tt: k.tt, s: k.bigint().b.String()}, true
	case MrbTTArray:
		// structural key for arrays of plain values
		var sb []byte
		for _, e := range k.ary().a {
			ek, ok := mrb.keyOf(e)
			if !ok {
				return hashKey{tt: MrbTTObject, p: k.p}, false
			}
			sb = append(sb, byte(ek.tt))
			sb = append(sb, unsafeBytes(ek.n)...)
			sb = append(sb, ek.s...)
			sb = append(sb, 0)
			if ek.p != nil {
				return hashKey{tt: MrbTTObject, p: k.p}, false
			}
		}
		return hashKey{tt: MrbTTArray, s: string(sb)}, true
	}
	// objects with a user #hash
	if m, owner := mrb.FindMethod(mrb.ClassOf(k), mrb.Intern("hash")); m.Defined() && m.Proc != nil && realOwner(owner) != mrb.kernelModule {
		if v, err := mrb.Funcall(k, "hash"); err == nil && v.tt == MrbTTInteger {
			return hashKey{tt: MrbTTObject, n: v.n, s: "#"}, false
		}
	}
	return hashKey{tt: MrbTTObject, p: k.p}, true
}

func unsafeBytes(n uint64) []byte {
	return []byte{byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24), byte(n >> 32), byte(n >> 40), byte(n >> 48), byte(n >> 56)}
}

func (h *RHash) find(mrb *MrbState, k Value) int {
	hk, exact := mrb.keyOf(k)
	for _, i := range h.idx[hk] {
		if !h.live[i] {
			continue
		}
		if exact || mrb.eql(h.keys[i], k) {
			return i
		}
	}
	return -1
}

func (h *RHash) get(mrb *MrbState, k Value) (Value, bool) {
	if i := h.find(mrb, k); i >= 0 {
		return h.vals[i], true
	}
	return nilValue, false
}

func (h *RHash) set(mrb *MrbState, k, v Value) {
	if i := h.find(mrb, k); i >= 0 {
		h.vals[i] = v
		return
	}
	if k.tt == MrbTTString && !k.basic().frozen {
		// a String key is copied and frozen
		k = mrb.StrNewBytes(k.str().b)
		k.basic().frozen = true
	}
	hk, _ := mrb.keyOf(k)
	h.idx[hk] = append(h.idx[hk], len(h.keys))
	h.keys = append(h.keys, k)
	h.vals = append(h.vals, v)
	h.live = append(h.live, true)
	h.nlive++
}

func (h *RHash) delete(mrb *MrbState, k Value) (Value, bool) {
	i := h.find(mrb, k)
	if i < 0 {
		return nilValue, false
	}
	v := h.vals[i]
	h.live[i] = false
	h.keys[i], h.vals[i] = nilValue, nilValue
	h.nlive--
	if h.nlive == 0 {
		h.clear()
	} else if len(h.keys) > 32 && h.nlive < len(h.keys)/2 {
		h.compact(mrb)
	}
	return v, true
}

func (h *RHash) clear() {
	h.keys, h.vals, h.live = nil, nil, nil
	h.nlive = 0
	h.idx = make(map[hashKey][]int)
}

func (h *RHash) compact(mrb *MrbState) {
	keys, vals := h.keys, h.vals
	live := h.live
	h.clear()
	for i := range keys {
		if live[i] {
			h.set(mrb, keys[i], vals[i])
		}
	}
}

func (h *RHash) size() int { return h.nlive }

func (h *RHash) keyAt(n int) Value {
	for i := range h.keys {
		if h.live[i] {
			if n == 0 {
				return h.keys[i]
			}
			n--
		}
	}
	return nilValue
}

// each calls f for each pair in order; f returns false to stop.
func (h *RHash) each(f func(k, v Value) bool) {
	for i := 0; i < len(h.keys); i++ {
		if h.live[i] && !f(h.keys[i], h.vals[i]) {
			return
		}
	}
}

func (mrb *MrbState) hashDup(v Value) Value {
	src := v.hash()
	h := newHash(mrb)
	src.each(func(k, x Value) bool { h.set(mrb, k, x); return true })
	return h.Value()
}

// HashSet and HashGet are the Go API (mrb_hash_set / mrb_hash_get).
func (mrb *MrbState) HashSet(h, k, v Value) { h.hash().set(mrb, k, v) }

func (mrb *MrbState) HashGet(h, k Value) Value {
	v, _ := h.hash().get(mrb, k)
	return v
}
