// RHash, the insertion-ordered Hash table.
// Port of: src/hash.c, include/mruby/hash.h

package pure

import (
	"encoding/binary"
	"maps"
	"math"
	"math/bits"
	"slices"
	"strings"
	"unsafe"
)

// RHash is an insertion-ordered Hash (struct RHash). Keys of the core
// value types hash by content (String by bytes, Integer/Float/Symbol by
// value); other objects hash by identity unless their class defines
// #hash, in which case #hash and #eql? are called.
//
// The entries are one slice in insertion order; a deleted entry's key is
// undef until the slice is compacted. How a key is found depends on what
// kind of keys the Hash has held (kind), because nearly every Hash has one
// kind (Symbols: keyword arguments, options, literals; Strings: headers,
// params, JSON objects; Integers: ids, counters):
//
//   - only Symbols, or only Integers: a scan comparing the payload, and
//     past hashScanMax entries an index by it (numIdx) once the Hash is
//     large or often read (hashIndexAt, hashIndexScans);
//   - only Strings: a scan comparing bytes, then likewise an index by the
//     bytes (strIdx; a lookup converts without allocating);
//   - anything else (mixed): each entry's hashKey beside it (hks, so #hash
//     runs once per key); a scan of those, then an index by hashKey (gen),
//     whose entries sharing a key (objects with their own #hash) are
//     chained in next.
//
// A Symbol, Integer or String Hash becomes mixed, for good, when a key of another
// kind is added. A small Hash has no index at all, as MRI's ar_table:
// a new Hash allocates nothing until its first key, then one slice (two
// when mixed).
// RHash slab layout. RHash is exactly 128 bytes (2 cache lines) with zero Go
// pointers so Go places every slab in a noscan span (0 bytes scanned by Go GC).
const (
	hashInlineCap = 4
	hashSlabShift = 9
	hashSlabSize  = 1 << hashSlabShift // 512 (64 KB noscan slab)
	hashSlabMask  = hashSlabSize - 1
	hashSlabIDBit = uint32(1) << 28 // disjoint from obj/str/ary slab bits
)

type RHash struct {
	RBasic                              // 24B
	nlive      int32                    // 4B
	dead       int32                    // 4B
	head       int32                    // 4B
	entsIdx    uint32                   // 4B: 0 => inlineEnts[:elen], >0 => mrb.hashEnts[entsIdx]
	ixIdx      uint32                   // 4B: 0 => nil, >0 => mrb.hashIxs[ixIdx]
	defProcID  uint32                   // 4B: 0 => nil, >0 => RProc ID in mrb.objs
	ifnone     Value                    // 8B
	setIter    uint16                   // 2B: a Set's #each calls running over it (set.go)
	iter       uint16                   // 2B: #each calls under way (no key may be added)
	elen       uint8                    // 1B: inline entry count when entsIdx == 0
	kind       uint8                    // 1B
	scans      uint8                    // 1B: scan lookups past hashScanMax without an index
	_          uint8                    // 1B
	inlineEnts [hashInlineCap]hashEntry // 64B
}

// hashIndex is the part of a Hash only a large or mixed one uses, apart so
// that the many small ones stay small (96 bytes instead of 192).
type hashIndex struct {
	numIdx map[uint64]int32
	strIdx map[string]int32
	hks    []hashKey         // mixed: the key of each entry
	gen    map[hashKey]int32 // mixed: newest entry with that key
	next   []int32           // mixed: next older entry with the same key, -1 for none
}

type hashEntry struct {
	k, v Value
}

// Hash key kinds (RHash.kind).
const (
	hashEmpty uint8 = iota
	hashSyms
	hashInts
	hashStrs
	hashMixed
	hashIdent
)

// hashScanMax is the most entries a Hash finds keys in by scanning: below it
// a scan beats a Go map (1.7 vs 3.5 ns for 8 Symbols).
const hashScanMax = 8

// A Symbol, Integer or String Hash past hashScanMax gets its index (a Go map,
// costly to make) only at hashIndexAt entries, or after hashIndexScans
// lookups by scanning: options Hashes (url_for's, a log payload's) are
// built, merged and read a few times, and scanning 9-31 keys costs about
// what a map lookup does.
const (
	hashIndexAt    = 32
	hashIndexScans = 16
)

func (h *RHash) Value() Value { return objValue(&h.RBasic) }

type hashKey struct {
	tt Type
	n  uint64
	s  string
	v  Value
}

func (mrb *MrbState) hashAt(id uint32) *RHash {
	slot := id &^ hashSlabIDBit
	return &mrb.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask]
}

func (h *RHash) entries() []hashEntry {
	if h.entsIdx == 0 {
		return h.inlineEnts[:h.elen:h.elen]
	}
	return stateHashEnts[h.val>>52][h.entsIdx]
}

func (mrb *MrbState) hashEntries(h *RHash) []hashEntry {
	if h.entsIdx == 0 {
		return h.inlineEnts[:h.elen:h.elen]
	}
	return mrb.hashEnts[h.entsIdx]
}

func (h *RHash) index() *hashIndex {
	if h.ixIdx == 0 {
		return nil
	}
	return stateHashIxs[h.val>>52][h.ixIdx]
}

func (mrb *MrbState) hashIndex(h *RHash) *hashIndex {
	if h.ixIdx == 0 {
		return nil
	}
	return mrb.hashIxs[h.ixIdx]
}

func (mrb *MrbState) setHashIndex(h *RHash, ix *hashIndex) {
	if ix == nil {
		if h.ixIdx != 0 {
			mrb.freeHashIx(h.ixIdx)
			h.ixIdx = 0
		}
		return
	}
	if h.ixIdx != 0 {
		mrb.hashIxs[h.ixIdx] = ix
		return
	}
	h.ixIdx = mrb.allocHashIx(ix)
}

func (h *RHash) ensureIndex(mrb *MrbState) *hashIndex {
	if h.ixIdx == 0 {
		ix := &hashIndex{}
		h.ixIdx = mrb.allocHashIx(ix)
		return ix
	}
	return mrb.hashIxs[h.ixIdx]
}

func (h *RHash) hasDefProc() bool { return h.defProcID != 0 }

func (h *RHash) defProc(mrb *MrbState) *RProc {
	if h.defProcID == 0 {
		return nil
	}
	return (*RProc)(unsafe.Pointer(mrb.objs[h.defProcID]))
}

func (h *RHash) defProcVal(mrb *MrbState) Value {
	if h.defProcID == 0 {
		return nilValue
	}
	return objValue(mrb.objs[h.defProcID])
}

func (mrb *MrbState) setHashDefProc(h *RHash, p *RProc) {
	if p == nil {
		h.defProcID = 0
		return
	}
	h.defProcID = uint32(p.val >> 8)
	mrb.wbBasic(&h.RBasic, &p.RBasic)
}

func (mrb *MrbState) allocHashEnts(e []hashEntry) uint32 {
	var idx uint32
	if n := len(mrb.hashEntsFree); n > 0 {
		idx = mrb.hashEntsFree[n-1]
		mrb.hashEntsFree = mrb.hashEntsFree[:n-1]
		mrb.hashEnts[idx] = e
		return idx
	}
	idx = uint32(len(mrb.hashEnts))
	mrb.hashEnts = append(mrb.hashEnts, e)
	stateHashEnts[mrb.stateID] = mrb.hashEnts
	return idx
}

// freeHashEntsSlot releases the side-table slot without recycling the backing
// slice (safe during live Hash clear/compact while iterators may still read it).
func (mrb *MrbState) freeHashEntsSlot(idx uint32) {
	if idx == 0 || int(idx) >= len(mrb.hashEnts) {
		return
	}
	mrb.hashEnts[idx] = nil
	mrb.hashEntsFree = append(mrb.hashEntsFree, idx)
}

// freeHashEntsAndRecycle is GC-only: recycles the dead Hash's entry buffer
// before releasing its side-table slot.
func (mrb *MrbState) freeHashEntsAndRecycle(idx uint32) {
	if idx == 0 || int(idx) >= len(mrb.hashEnts) {
		return
	}
	mrb.recycleEnts(mrb.hashEnts[idx])
	mrb.hashEnts[idx] = nil
	mrb.hashEntsFree = append(mrb.hashEntsFree, idx)
}

func (mrb *MrbState) allocHashIx(ix *hashIndex) uint32 {
	var idx uint32
	if n := len(mrb.hashIxsFree); n > 0 {
		idx = mrb.hashIxsFree[n-1]
		mrb.hashIxsFree = mrb.hashIxsFree[:n-1]
		mrb.hashIxs[idx] = ix
		return idx
	}
	idx = uint32(len(mrb.hashIxs))
	mrb.hashIxs = append(mrb.hashIxs, ix)
	stateHashIxs[mrb.stateID] = mrb.hashIxs
	return idx
}

const (
	maxFreeHashIx      = 512
	maxPooledHashIxLen = 256
)

func (mrb *MrbState) freeHashIx(idx uint32) {
	if idx == 0 || int(idx) >= len(mrb.hashIxs) {
		return
	}
	mrb.hashIxs[idx] = nil
	mrb.hashIxsFree = append(mrb.hashIxsFree, idx)
}

// freeHashIxAndRecycle is GC-only: clears and pools small secondary indexes
// before releasing their side-table slot.
func (mrb *MrbState) freeHashIxAndRecycle(idx uint32) {
	if idx == 0 || int(idx) >= len(mrb.hashIxs) {
		return
	}
	if ix := mrb.hashIxs[idx]; ix != nil && ix.gen == nil && ix.hks == nil {
		if ix.strIdx != nil && ix.numIdx == nil && len(ix.strIdx) <= maxPooledHashIxLen && len(mrb.freeStrHashIx) < maxFreeHashIx {
			clear(ix.strIdx)
			mrb.freeStrHashIx = append(mrb.freeStrHashIx, ix)
		} else if ix.numIdx != nil && ix.strIdx == nil && len(ix.numIdx) <= maxPooledHashIxLen && len(mrb.freeNumHashIx) < maxFreeHashIx {
			clear(ix.numIdx)
			mrb.freeNumHashIx = append(mrb.freeNumHashIx, ix)
		}
	}
	mrb.hashIxs[idx] = nil
	mrb.hashIxsFree = append(mrb.hashIxsFree, idx)
}

func (mrb *MrbState) takeHashSlab() *[hashSlabSize]RHash {
	if n := len(mrb.freeHashSlabs); n > 0 {
		s := mrb.freeHashSlabs[n-1]
		mrb.freeHashSlabs[n-1] = nil
		mrb.freeHashSlabs = mrb.freeHashSlabs[:n-1]
		return s
	}
	return new([hashSlabSize]RHash)
}

func (mrb *MrbState) releaseHashSlabs(from int) {
	for i := from; i < len(mrb.hashSlabs); i++ {
		if s := mrb.hashSlabs[i]; s != nil && s != mrb.noHashSlab && len(mrb.freeHashSlabs) < maxFreeSlabs {
			mrb.freeHashSlabs = append(mrb.freeHashSlabs, s)
		}
	}
	clear(mrb.hashSlabs[from:])
	mrb.hashSlabs = mrb.hashSlabs[:from]
}

func (h *RHash) setEntries(mrb *MrbState, ents []hashEntry) {
	if len(ents) <= hashInlineCap {
		copy(h.inlineEnts[:], ents)
		if int(h.elen) > len(ents) && h.entsIdx == 0 {
			clear(h.inlineEnts[len(ents):h.elen])
		}
		h.elen = uint8(len(ents))
		if h.entsIdx != 0 {
			mrb.freeHashEntsSlot(h.entsIdx)
			h.entsIdx = 0
		}
		return
	}
	if h.entsIdx == 0 {
		h.entsIdx = mrb.allocHashEnts(ents)
	} else {
		mrb.hashEnts[h.entsIdx] = ents
	}
	h.elen = 0
}

func (mrb *MrbState) allocHashWithClass(classID uint32) *RHash {
	if allocStatEnabled {
		mrb.allocStatNote(MrbTTHash)
	}
	var slot uint32
	if mrb.nurseryStart == 0 {
		if n := len(mrb.hashFree); n > 0 {
			slot = mrb.hashFree[n-1]
			mrb.hashFree = mrb.hashFree[:n-1]
		} else {
			slot = mrb.hashLen
			mrb.hashLen++
			if int(slot>>hashSlabShift) >= len(mrb.hashSlabs) {
				mrb.hashSlabs = append(mrb.hashSlabs, mrb.takeHashSlab())
				stateHashSlabs[mrb.stateID] = mrb.hashSlabs
			}
		}
	} else if fn := len(mrb.hashNurseryFree); fn > 0 {
		slot = mrb.hashNurseryFree[fn-1]
		mrb.hashNurseryFree = mrb.hashNurseryFree[:fn-1]
	} else {
		slot = mrb.hashLen
		mrb.hashLen++
		if int(slot>>hashSlabShift) >= len(mrb.hashSlabs) {
			mrb.hashSlabs = append(mrb.hashSlabs, mrb.takeHashSlab())
			stateHashSlabs[mrb.stateID] = mrb.hashSlabs
		}
	}
	id := slot | hashSlabIDBit
	h := &mrb.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask]
	v := makeObjValue(mrb.stateID, MrbTTHash, id)
	h.tt = MrbTTHash
	h.classID = classID
	h.val = v
	mrb.gcArena = append(mrb.gcArena, id)
	mrb.gcLive++
	mrb.gcAllocSinceGC++
	if mrb.gcAllocSinceGC == mrb.gcThreshold && !mrb.gcDisabled {
		mrb.intr.Or(intrGC)
	}
	return h
}

func newHash(mrb *MrbState) *RHash {
	return mrb.allocHashWithClass(mrb.hashClassID)
}

// maxFreeEnts is how many dead Hashes' entry buffers of a size are kept: up
// to 8 MB in all.
const maxFreeEnts = 4096

// entsClass is the index in freeEnts of the smallest buffers with room for
// n > 4 entries (8, 16, 32, 64); past the last for more.
func entsClass(n int) int { return max(bits.Len(uint(n-1))-3, 0) }

// newEnts is an empty buffer for n > 4 entries or more, a dead Hash's when
// there is one.
func (mrb *MrbState) newEnts(n int) []hashEntry {
	c := entsClass(n)
	if c >= len(mrb.freeEnts) {
		return make([]hashEntry, 0, n)
	}
	l := mrb.freeEnts[c]
	if len(l) == 0 {
		return make([]hashEntry, 0, 8<<c)
	}
	e := l[len(l)-1]
	l[len(l)-1] = nil
	mrb.freeEnts[c] = l[:len(l)-1]
	return e
}

// recycleEnts keeps the entries of a dead Hash for newEnts. Hashes never
// share them, and only a collection between requests may call this: a buffer
// that a living Hash outgrew can still be read by a loop over it.
func (mrb *MrbState) recycleEnts(e []hashEntry) {
	n := cap(e)
	if n < 8 || n > 64 || n&(n-1) != 0 {
		return // inline, or not a size newEnts makes
	}
	if c := entsClass(n); len(mrb.freeEnts[c]) < maxFreeEnts {
		mrb.freeEnts[c] = append(mrb.freeEnts[c], e[:0])
	}
}

// newHashCap makes a Hash with room for n entries (a literal of n pairs).
func newHashCap(mrb *MrbState, n int) *RHash {
	h := newHash(mrb)
	if n > hashInlineCap {
		h.entsIdx = mrb.allocHashEnts(mrb.newEnts(n))
	}
	return h
}

// HashNew makes an empty Hash (mrb_hash_new).
func (mrb *MrbState) HashNew() Value { return newHash(mrb).Value() }

func (mrb *MrbState) HashNewCapa(capa int) Value {
	h := newHash(mrb)
	if capa > hashInlineCap {
		h.entsIdx = mrb.allocHashEnts(mrb.newEnts(capa))
	}
	return h.Value()
}

func strUnsafeKey(b []byte) string {
	return unsafe.String(unsafe.SliceData(b), len(b))
}

func (mrb *MrbState) keyOf(k Value) (hashKey, bool) {
	return mrb.keyOfSeen(k, nil, true)
}

func (mrb *MrbState) keyOfLookup(k Value) (hashKey, bool) {
	return mrb.keyOfSeen(k, nil, false)
}

func (mrb *MrbState) keyOfSeen(k Value, seen []*RArray, copyStr bool) (hashKey, bool) {
	switch kt := k.Type(); kt {
	case MrbTTFalse, MrbTTTrue, MrbTTSymbol, MrbTTInteger:
		return hashKey{tt: kt, n: uint64(k)}, true
	case MrbTTFloat:
		f := k.Float()
		if f == 0 {
			f = 0 // -0.0 eql? 0.0
		}
		return hashKey{tt: kt, n: math.Float64bits(f)}, true
	case MrbTTString:
		// the encoding is part of the key where the bytes alone do not tell
		s, n := k.str(), uint64(0)
		if s.flags&strEncodingMask != 0 && strOdd(s) {
			n = uint64(s.flags & strEncodingMask)
		}
		if !copyStr {
			return hashKey{tt: kt, n: n, s: strUnsafeKey(s.bytes())}, true
		}
		return hashKey{tt: kt, n: n, s: string(s.bytes())}, true
	case MrbTTBigInt:
		return hashKey{tt: kt, s: k.bigint().b.String()}, true
	case MrbTTRational:
		return hashKey{tt: kt, s: k.rat().r.RatString()}, true
	case MrbTTArray:
		if k.basic().classID != classIDOf(mrb.arrayClass) {
			// a subclass or a singleton class: an equal key to an Array
			// unless it has its own #hash
			if m, _ := mrb.FindMethod(mrb.ClassOf(k), mrb.sym.hash); m.special != methodAryHash {
				break
			}
		}
		ary := k.ary()
		for _, s := range seen {
			if s == ary {
				mrb.c.hashCycle = true
				return hashKey{tt: MrbTTObject, n: 0, s: "#"}, false
			}
		}
		for _, b := range mrb.c.hashingObj {
			if b == &ary.RBasic {
				mrb.c.hashCycle = true
				return hashKey{tt: MrbTTObject, n: 0, s: "#"}, false
			}
		}
		outerKey := seen == nil && len(mrb.c.hashingObj) == 0
		if seen == nil {
			var seenBuf [4]*RArray
			seen = seenBuf[:0]
		}
		seen = append(seen, ary)
		// a scratch buffer per nesting depth, this context's: the key is
		// copied out (string(sb)), and a nested array builds at its depth
		c, depth := mrb.c, len(seen)
		for len(c.keyBufs) <= depth {
			c.keyBufs = append(c.keyBufs, make([]byte, 0, 64))
		}
		sb, structural, at, atKey := mrb.aryKeyBytes(ary, seen, c.keyBufs[depth][:0])
		c.keyBufs[depth] = sb[:0]
		if mrb.exc != nil {
			if outerKey {
				c.hashCycle = false
			}
			return hashKey{tt: MrbTTObject}, false
		}
		if c.hashCycle {
			if outerKey {
				c.hashCycle = false
			}
			return hashKey{tt: MrbTTObject, n: 0, s: "#"}, false
		}
		if structural {
			if !copyStr {
				// a lookup's key, used before the buffer is next written:
				// exact, so no Ruby code runs while the Hash compares it
				// (RHash.set copies it to keep it)
				return hashKey{tt: MrbTTArray, s: strUnsafeKey(sb)}, true
			}
			return hashKey{tt: MrbTTArray, s: string(sb)}, true
		}
		// An element with its own #hash, or an object (identity): hashed
		// from its elements and compared by eql?, as MRI. Rails' query
		// cache keys on [sql, binds], and equal binds are different objects.
		d := mrb.aryDigest(ary, seen, at, atKey)
		if mrb.exc != nil {
			if outerKey {
				c.hashCycle = false
			}
			return hashKey{tt: MrbTTObject}, false
		}
		if c.hashCycle {
			if outerKey {
				c.hashCycle = false
			}
			return hashKey{tt: MrbTTObject, n: 0, s: "#"}, false
		}
		return hashKey{tt: MrbTTObject, n: d, s: "#"}, false
	}
	// objects with their own #hash, in Ruby or in Go (Struct, Data): only
	// Kernel#hash is identity
	cls := mrb.ClassOf(k)
	if cls.identHash == cls.serial && cls.serial != 0 {
		return hashKey{tt: MrbTTObject, v: k}, true
	}
	mid := mrb.sym.hash
	m, owner := mrb.FindMethod(cls, mid)
	if m.special == methodHashDigest {
		n, err := mrb.hashDigest(k.hash())
		if err != nil {
			mrb.RaiseError(err)
			return hashKey{tt: MrbTTObject}, false
		}
		return hashKey{tt: MrbTTObject, n: uint64(n), s: "#"}, false
	} else if m.Defined() && realOwner(owner) != mrb.kernelModule {
		v, err := mrb.callFoundMethod(k, mid, m, owner, nil, nil)
		if err != nil {
			mrb.RaiseError(err)
			return hashKey{tt: MrbTTObject}, false
		}
		if !v.IsInt() {
			v, err = mrb.convertType(v, MrbTTInteger, "Integer", "to_int")
			if err != nil {
				mrb.RaiseError(err)
				return hashKey{tt: MrbTTObject}, false
			}
		}
		if v.Type() == MrbTTBigInt {
			n := v.bigint().b
			bits := n.Uint64()
			if n.Sign() < 0 {
				bits = -bits
			}
			return hashKey{tt: MrbTTObject, n: bits, s: "#"}, false
		}
		return hashKey{tt: MrbTTObject, n: uint64(v.Int()), s: "#"}, false
	} else {
		// Kernel#hash or none: identity, until a method changes (serial)
		cls.identHash = cls.serial
	}
	return hashKey{tt: MrbTTObject, v: k}, true
}

// aryKeyBytes appends the structural key of an array of plain values (seen
// already holding ary) to sb; structural is false when an element has its
// own #hash or is hashed by identity.
//
// When it is false, at is the element it stopped at and atKey that
// element's key (aryDigest goes on with it).
func (mrb *MrbState) aryKeyBytes(ary *RArray, seen []*RArray, sb []byte) (out []byte, structural bool, at int, atKey hashKey) {
	for i := 0; i < int(ary.alen); i++ { // #hash may be Ruby code that changes ary
		e := ary.slice()[i]
		ek, ok := mrb.keyOfSeen(e, seen, false)
		if mrb.exc != nil {
			return sb, false, i, ek
		}
		if !ok || ek.v != 0 {
			return sb, false, i, ek
		}
		sb = append(sb, byte(ek.tt))
		sb = binary.LittleEndian.AppendUint64(sb, ek.n)
		sb = append(sb, ek.s...)
		sb = append(sb, 0)
	}
	return sb, true, -1, hashKey{}
}

// aryHash is Array#hash: mixes each element's #hash (with to_int), returning 0
// when any recursive cycle is encountered so equal recursive arrays share a hash.
func (mrb *MrbState) aryHash(ary *RArray) Value {
	h, err := mrb.aryHashUint64(ary)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return IntValue(int64(h))
}

func (mrb *MrbState) aryHashUint64(ary *RArray) (uint64, error) {
	entered, outer := mrb.c.hashEnter(&ary.RBasic)
	if !entered {
		return 0, nil
	}
	defer mrb.c.hashLeave(outer)
	return mrb.elemsDigest(nil, ary)
}

// elemsHash hashes elems as Array#hash hashes an Array of them (used by
// opArrayHash for `[a, b].hash` without allocating the Array, and Struct/Data).
func (mrb *MrbState) elemsHash(elems []Value, _ []*RArray) Value {
	entered, outer := mrb.c.hashEnter(nil)
	if !entered {
		return IntValue(0)
	}
	defer mrb.c.hashLeave(outer)
	h, err := mrb.elemsHashUint64(elems)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return IntValue(int64(h))
}

func (mrb *MrbState) elemsHashUint64(elems []Value) (uint64, error) {
	return mrb.elemsDigest(elems, nil)
}

// elemsDigest is elemsHashUint64 of elems, or of ary's elements read again
// at each step (their #hash may be Ruby code that changes ary).
func (mrb *MrbState) elemsDigest(elems []Value, ary *RArray) (uint64, error) {
	if ary != nil {
		elems = ary.slice()
	}
	var h uint64 = 14695981039346656037
	h ^= uint64(len(elems))
	h *= 1099511628211
	for i := 0; i < len(elems); i++ {
		eh, err := mrb.hashMemberDigest(elems[i])
		if err != nil {
			return 0, err
		}
		if ary != nil && elems[i]&7 == 0 { // an object: its #hash may be Ruby code
			elems = ary.slice()
		}
		if mrb.c.hashCycle {
			return 0, nil
		}
		h ^= eh
		h *= 1099511628211
	}
	if mrb.c.hashCycle {
		return 0, nil
	}
	return h >> 2, nil
}

// aryDigest hashes an Array that has no structural key: each element's
// structural key, #hash, or identity, mixed in order. seen holds the
// Arrays being hashed (a recursive one is keyed by identity). The element
// at index at has key atKey already (computed by the pass that gave up
// there): its #hash is not called twice.
func (mrb *MrbState) aryDigest(ary *RArray, seen []*RArray, at int, atKey hashKey) uint64 {
	h := uint64(14695981039346656037)
	mix := func(x uint64) {
		h ^= x
		h *= 1099511628211
	}
	mix(uint64(ary.alen))
	for i := 0; i < int(ary.alen); i++ {
		e := ary.slice()[i]
		var ek hashKey
		if i == at {
			ek = atKey
		} else {
			ek, _ = mrb.keyOfSeen(e, seen, false)
			if mrb.exc != nil {
				return 0
			}
		}
		if ek.v != 0 {
			mix(uint64(ek.v))
			continue
		}
		mix(uint64(ek.tt))
		mix(ek.n)
		for i := 0; i < len(ek.s); i++ {
			mix(uint64(ek.s[i]))
		}
	}
	return h
}

func (mrb *MrbState) hashDigest(h *RHash) (int64, error) {
	entered, outer := mrb.c.hashEnter(&h.RBasic)
	if !entered {
		return 0, nil
	}
	defer mrb.c.hashLeave(outer)
	digest := uint64(h.nlive)
	ents := mrb.hashEntries(h)
	for i := int(h.head); i < len(ents); i++ {
		e := ents[i]
		if e.k.IsUndef() {
			continue
		}
		key, err := mrb.hashMemberDigest(e.k)
		if err != nil {
			return 0, err
		}
		if mrb.c.hashCycle {
			return 0, nil
		}
		value, err := mrb.hashMemberDigest(e.v)
		if err != nil {
			return 0, err
		}
		if mrb.c.hashCycle {
			return 0, nil
		}
		// Keep the same entry mix as the core extension's Hash#hash.
		digest += key ^ (value * 31)
	}
	if mrb.c.hashCycle {
		return 0, nil
	}
	return int64(digest & 0x3fffffff), nil
}

// hashMemberDigest is v.hash. The plain values, most of what is hashed, are
// done here without the call: the same as their #hash.
func (mrb *MrbState) hashMemberDigest(v Value) (uint64, error) {
	switch v.Type() {
	case MrbTTInteger:
		return uint64(v.Int()), nil
	case MrbTTFalse, MrbTTTrue, MrbTTSymbol:
		return uint64(objID(mrb, v).Int()), nil
	case MrbTTFloat:
		if v.Float() == 0 {
			v = FloatValue(0) // -0.0 eql? 0.0
		}
		return uint64(objID(mrb, v).Int()), nil
	case MrbTTString:
		if mrb.ClassOf(v) == mrb.stringClass {
			return strDigest(v.str()), nil
		}
	}
	mid := mrb.sym.hash
	m, owner := mrb.FindMethod(mrb.ClassOf(v), mid)
	switch m.special {
	case methodHashDigest:
		n, err := mrb.hashDigest(v.hash())
		return uint64(n), err
	case methodAryHash:
		return mrb.aryHashUint64(v.ary())
	}
	if m.Defined() && realOwner(owner) == mrb.kernelModule {
		return uint64(objID(mrb, v).Int()), nil
	}
	result, err := mrb.callFoundMethod(v, mid, m, owner, nil, nil)
	if err != nil {
		return 0, err
	}
	if result.IsInt() {
		return uint64(result.Int()), nil
	}
	result, err = mrb.convertType(result, MrbTTInteger, "Integer", "to_int")
	if err != nil {
		return 0, err
	}
	if result.Type() == MrbTTBigInt {
		n := result.bigint().b
		bits := n.Uint64()
		if n.Sign() < 0 {
			bits = -bits
		}
		return bits, nil
	}
	return uint64(result.Int()), nil
}

// findForeign is find of k in a Hash that has only keys of another type: -1,
// but k's own #hash is asked, as Ruby does, and may raise.
func (mrb *MrbState) findForeign(k Value) int {
	switch k.Type() {
	case MrbTTFalse, MrbTTTrue, MrbTTSymbol, MrbTTInteger, MrbTTFloat, MrbTTString, MrbTTBigInt, MrbTTRational:
	default:
		mrb.keyOfLookup(k)
	}
	return -1
}

// find returns the entry index of key k, or -1.
func (h *RHash) find(mrb *MrbState, k Value) int {
	switch h.kind {
	case hashEmpty:
		return -1
	case hashSyms:
		if !k.IsSym() {
			return mrb.findForeign(k)
		}
		h.noteScan(mrb)
		return h.findNum(mrb, k)
	case hashInts:
		if !k.IsInt() {
			return mrb.findForeign(k)
		}
		h.noteScan(mrb)
		return h.findNum(mrb, k)
	case hashStrs:
		if k.Type() != MrbTTString || strOdd(k.str()) {
			return mrb.findForeign(k) // hashStrs has no key that strOdd is true of
		}
		h.noteScan(mrb)
		return h.findStr(mrb, k)
	case hashIdent:
		h.noteScan(mrb)
		return h.findNum(mrb, k)
	}
	hk, exact := mrb.keyOfLookup(k)
	if mrb.exc != nil {
		return -1
	}
	return h.findMixed(mrb, k, hk, exact)
}

// noteScan counts a lookup that is about to scan a Symbol, Integer or
// String Hash past hashScanMax, and gives the Hash its index at the
// hashIndexScans-th.
func (h *RHash) noteScan(mrb *MrbState) {
	if h.ixIdx != 0 || len(mrb.hashEntries(h)) <= hashScanMax {
		return
	}
	if h.scans++; h.scans >= hashIndexScans {
		h.buildIndex(mrb)
	}
}

// findNum finds a Symbol in a Symbol Hash or an Integer in an Integer
// Hash: by its payload.
func (h *RHash) findNum(mrb *MrbState, k Value) int {
	if ix := mrb.hashIndex(h); ix != nil {
		if i, ok := ix.numIdx[uint64(k)]; ok {
			return int(i)
		}
		return -1
	}
	ents := mrb.hashEntries(h)
	for i := range ents {
		// a deleted entry's key is undef, so it never matches
		if e := &ents[i]; e.k == k {
			return i
		}
	}
	return -1
}

func (h *RHash) findStr(mrb *MrbState, k Value) int {
	b := k.str().bytes()
	if ix := mrb.hashIndex(h); ix != nil {
		if i, ok := ix.strIdx[string(b)]; ok {
			return int(i)
		}
		return -1
	}
	ents := mrb.hashEntries(h)
	for i := range ents {
		if e := &ents[i]; e.k.Type() == MrbTTString && string(e.k.str().bytes()) == string(b) {
			return i
		}
	}
	return -1
}

func (h *RHash) findMixed(mrb *MrbState, k Value, hk hashKey, exact bool) int {
	// an Array key can change after it went in (MRI compares the stored
	// key itself): equal key bytes still need eql? (structural: plain
	// values only, no Ruby code runs)
	exact = exact && hk.tt != MrbTTArray
	ix := mrb.hashIndex(h)
	ents := mrb.hashEntries(h)
	if ix.gen == nil {
		for i := range ents {
			if ix.hks[i] == hk && !ents[i].k.IsUndef() {
				if exact || mrb.eql(k, ents[i].k) {
					return i
				}
				if mrb.exc != nil {
					return -1
				}
			}
		}
		return -1
	}
	i, ok := ix.gen[hk]
	if !ok {
		return -1
	}
	for ; i >= 0; i = ix.next[i] {
		if e := &ents[i]; !e.k.IsUndef() {
			if exact || mrb.eql(k, e.k) {
				return int(i)
			}
			if mrb.exc != nil {
				return -1
			}
		}
	}
	return -1
}

func (h *RHash) get(mrb *MrbState, k Value) (Value, bool) {
	if i := h.find(mrb, k); i >= 0 {
		return mrb.hashEntries(h)[i].v, true
	}
	return nilValue, false
}

func (h *RHash) getStrBytes(kb []byte) (Value, bool) {
	if h.kind != hashStrs {
		return nilValue, false
	}
	ents := h.entries()
	if ix := h.index(); ix != nil {
		if i, ok := ix.strIdx[string(kb)]; ok {
			return ents[i].v, true
		}
		return nilValue, false
	}
	for i := range ents {
		if e := &ents[i]; e.k.Type() == MrbTTString && string(e.k.str().bytes()) == string(kb) {
			return e.v, true
		}
	}
	return nilValue, false
}

func (mrb *MrbState) hashEql(a, b Value) (bool, error) {
	if a.Identical(b) {
		return true, nil
	}
	if a.Type() != MrbTTHash || b.Type() != MrbTTHash {
		return false, nil
	}
	left, right := a.hash(), b.hash()
	if left.nlive != right.nlive {
		return false, nil
	}
	if left.nlive == 0 {
		return true, nil
	}
	byIdentity := left.kind == hashIdent
	if byIdentity != (right.kind == hashIdent) {
		return false, nil
	}

	// Recursive pairs are equal until another entry proves otherwise.
	if mrb.pairEnter('e', a, b) {
		return true, nil
	}
	defer mrb.pairLeave()
	leftEnts := left.entries()
	for i := 0; i < len(leftEnts); i++ {
		e := leftEnts[i]
		if e.k.IsUndef() {
			continue
		}
		v, ok := right.get(mrb, e.k)
		if mrb.exc != nil {
			err := mrb.rubyError(mrb.exc)
			mrb.exc = nil
			return false, err
		}
		if !ok {
			return false, nil
		}
		if equal, err := mrb.callEql(e.v, v); err != nil || !equal {
			return false, err
		}
	}
	return true, nil
}

func (mrb *MrbState) aryEql(a, b Value) (bool, error) {
	if a.Identical(b) {
		return true, nil
	}
	if a.Type() != MrbTTArray || b.Type() != MrbTTArray {
		return false, nil
	}
	if len(a.ary().slice()) != len(b.ary().slice()) {
		return false, nil
	}
	// Arrays of plain values cannot contain themselves, and no Ruby code runs
	// to compare them
	i := 0
	x, y := a.ary().slice(), b.ary().slice()
	for ; i < len(x); i++ {
		if x[i].Identical(y[i]) {
			continue
		}
		t := x[i].Type()
		if t == MrbTTString && mrb.ClassOf(x[i]) == mrb.stringClass {
			if y[i].Type() != MrbTTString || !strEqual(x[i].str(), y[i].str()) {
				return false, nil
			}
			continue
		}
		if t == MrbTTFalse || t == MrbTTTrue || t == MrbTTSymbol || t == MrbTTInteger {
			return false, nil
		}
		break
	}
	if i == len(x) {
		return true, nil
	}
	if mrb.pairEnter('e', a, b) {
		return true, nil
	}
	defer mrb.pairLeave()
	for ; i < len(a.ary().slice()); i++ {
		x, y := a.ary().slice(), b.ary().slice()
		if len(x) != len(y) {
			return false, nil
		}
		if x[i].Identical(y[i]) {
			continue
		}
		if equal, err := mrb.callEql(x[i], y[i]); err != nil || !equal {
			return false, err
		}
	}
	return true, nil
}

// pairEnter starts a recursive paired operation (op: '=' for ==, 'e' for eql?,
// 'c' for <=>) of two containers. True means the same pair and op are already
// in progress (rb_exec_recursive_paired), and pairLeave must not be called.
func (mrb *MrbState) pairEnter(op byte, a, b Value) bool {
	c := mrb.c
	n := c.eqDepth
	p := eqPair{a, b, op}
	if n == 0 {
		c.eqStack[0] = p
		c.eqDepth = 1
		return false
	}
	lim := n
	if lim > len(c.eqStack) {
		lim = len(c.eqStack)
	}
	for i := 0; i < lim; i++ {
		if c.eqStack[i] == p {
			return true
		}
	}
	for i := range c.eqOverflow {
		if c.eqOverflow[i] == p {
			return true
		}
	}
	if n < len(c.eqStack) {
		c.eqStack[n] = p
	} else {
		c.eqOverflow = append(c.eqOverflow, p)
	}
	c.eqDepth = n + 1
	return false
}

func (mrb *MrbState) pairLeave() {
	c := mrb.c
	c.eqDepth--
	if c.eqDepth < len(c.eqStack) {
		c.eqStack[c.eqDepth] = eqPair{}
	} else {
		k := c.eqDepth - len(c.eqStack)
		c.eqOverflow[k] = eqPair{}
		c.eqOverflow = c.eqOverflow[:k]
	}
}

func (mrb *MrbState) eqEnter(a, b Value) bool { return mrb.pairEnter('=', a, b) }
func (mrb *MrbState) eqLeave()                { mrb.pairLeave() }

// addErr is the error for a store of k while each runs over h, nil when the
// key is there already.
func (h *RHash) addErr(mrb *MrbState, k Value) error {
	if _, ok := h.get(mrb, k); ok {
		return nil
	}
	return mrb.errorf(mrb.runtimeError, "can't add a new key into hash during iteration")
}

// hashKeyCopy is the key h stores for k: an unfrozen String is copied and
// frozen. The copy is younger than k, so it needs a write barrier of its own.
func (h *RHash) hashKeyCopy(mrb *MrbState, k Value) Value {
	if k.Type() == MrbTTString && !k.basic().frozen {
		c := mrb.StrNewBytes(k.str().bytes())
		c.str().flags |= strDerivedFlags(k.str()) // its encoding
		c.basic().frozen = true
		mrb.wb(&h.RBasic, c)
		return c
	}
	return k
}

func (h *RHash) set(mrb *MrbState, k, v Value) {
	mrb.wb(&h.RBasic, k)
	mrb.wb(&h.RBasic, v)
	switch {
	case h.kind == hashIdent:
		if i := h.findNum(mrb, k); i >= 0 {
			mrb.hashEntries(h)[i].v = v
			return
		}
		i := h.push(mrb, k, v)
		if ix := mrb.hashIndex(h); ix != nil {
			ix.numIdx[uint64(k)] = int32(i)
		} else if len(mrb.hashEntries(h)) >= hashIndexAt {
			h.buildIndex(mrb)
		}
		return
	case k.IsSym() && (h.kind == hashSyms || h.kind == hashEmpty),
		k.IsInt() && (h.kind == hashInts || h.kind == hashEmpty):
		if i := h.findNum(mrb, k); i >= 0 {
			mrb.hashEntries(h)[i].v = v
			return
		}
		if k.IsSym() {
			h.kind = hashSyms
		} else {
			h.kind = hashInts
		}
		i := h.push(mrb, k, v)
		if ix := mrb.hashIndex(h); ix != nil {
			ix.numIdx[uint64(k)] = int32(i)
		} else if len(mrb.hashEntries(h)) >= hashIndexAt {
			h.buildIndex(mrb)
		}
		return
	case k.Type() == MrbTTString && (h.kind == hashStrs || h.kind == hashEmpty) && !strOdd(k.str()):
		if i := h.findStr(mrb, k); i >= 0 {
			mrb.hashEntries(h)[i].v = v
			return
		}
		h.kind = hashStrs
		k = h.hashKeyCopy(mrb, k)
		i := h.push(mrb, k, v)
		if ix := mrb.hashIndex(h); ix != nil {
			ix.strIdx[strUnsafeKey(k.str().bytes())] = int32(i)
		} else if len(mrb.hashEntries(h)) >= hashIndexAt {
			h.buildIndex(mrb)
		}
		return
	}
	if h.kind != hashMixed {
		h.kind = hashMixed
		h.reindex(mrb)
	}
	hk, exact := mrb.keyOfLookup(k)
	if mrb.exc != nil {
		return
	}
	if i := h.findMixed(mrb, k, hk, exact); i >= 0 {
		mrb.hashEntries(h)[i].v = v
		return
	} else if mrb.exc != nil {
		return
	}
	k = h.hashKeyCopy(mrb, k)
	if k.Type() == MrbTTString {
		hk.s = strUnsafeKey(k.str().bytes())
	} else if hk.tt == MrbTTArray {
		hk.s = strings.Clone(hk.s) // keyOfLookup's is the scratch buffer
	}
	i := h.push(mrb, k, v)
	ix := mrb.hashIndex(h)
	ix.hks = append(ix.hks, hk)
	if ix.gen != nil {
		h.link(ix, hk, i)
	} else if len(mrb.hashEntries(h)) > hashScanMax {
		h.reindex(mrb)
	}
}

// add enters k (value true) and reports whether it is new: get and set in
// one, so that k's #hash is asked once. False also when mrb.exc is set.
func (h *RHash) add(mrb *MrbState, k Value) bool {
	switch k.Type() {
	case MrbTTFalse, MrbTTTrue, MrbTTSymbol, MrbTTInteger, MrbTTString:
		// no #hash to ask: a lookup costs less than a set
		if h.find(mrb, k) >= 0 {
			return false
		}
	}
	n := h.nlive
	h.set(mrb, k, trueValue)
	return h.nlive > n
}

// push appends an entry (inline up to hashInlineCap, then pooled slices) and returns its index.
func (h *RHash) push(mrb *MrbState, k, v Value) int {
	if h.entsIdx == 0 {
		if int(h.elen) < hashInlineCap {
			i := int(h.elen)
			h.inlineEnts[i] = hashEntry{k, v}
			h.elen++
			h.nlive++
			return i
		}
		e := mrb.newEnts(8)
		e = append(e, h.inlineEnts[:h.elen]...)
		e = append(e, hashEntry{k, v})
		h.entsIdx = mrb.allocHashEnts(e)
		h.elen = 0
		h.nlive++
		return len(e) - 1
	}
	e := mrb.hashEnts[h.entsIdx]
	if h.dead > hashScanMax && int(h.dead) > len(e)/2 {
		h.compact(mrb)
		if h.entsIdx == 0 {
			if int(h.elen) < hashInlineCap {
				i := int(h.elen)
				h.inlineEnts[i] = hashEntry{k, v}
				h.elen++
				h.nlive++
				return i
			}
			e = mrb.newEnts(8)
			e = append(e, h.inlineEnts[:h.elen]...)
			e = append(e, hashEntry{k, v})
			h.entsIdx = mrb.allocHashEnts(e)
			h.elen = 0
			h.nlive++
			return len(e) - 1
		}
		e = mrb.hashEnts[h.entsIdx]
	}
	if len(e) == cap(e) {
		c := 2 * cap(e)
		if c <= 4 {
			c = 8
		}
		e = append(mrb.newEnts(c), e...)
	}
	e = append(e, hashEntry{k, v})
	mrb.hashEnts[h.entsIdx] = e
	h.nlive++
	return len(e) - 1
}

// link chains entry i into the mixed index under hk.
func (h *RHash) link(ix *hashIndex, hk hashKey, i int) {
	for len(ix.next) < i {
		ix.next = append(ix.next, -1) // entries made before the Hash was mixed are indexed by reindex
	}
	prev, ok := ix.gen[hk]
	if !ok {
		prev = -1
	}
	ix.next = append(ix.next[:i], prev)
	ix.gen[hk] = int32(i)
}

// reindex rebuilds the index for the Hash's kind and size: none for a
// small Symbol or String Hash. The index is made for at least 16 entries:
// the one place an initial capacity pays (a small Hash never gets one).
func (h *RHash) reindex(mrb *MrbState) {
	had := h.ixIdx != 0
	var ix *hashIndex
	if h.kind == hashMixed {
		ix = h.ensureIndex(mrb)
		ix.numIdx, ix.strIdx, ix.gen, ix.next = nil, nil, nil, nil
	} else {
		mrb.setHashIndex(h, nil)
	}
	ents := mrb.hashEntries(h)
	n := max(2*int(h.nlive), 16)
	switch h.kind {
	case hashSyms, hashInts, hashIdent, hashStrs:
		// one that had an index keeps one; otherwise as set and find give it
		if len(ents) > hashScanMax && (had || len(ents) >= hashIndexAt || h.scans >= hashIndexScans) {
			h.buildIndex(mrb)
		}
	case hashMixed:
		if len(ix.hks) != len(ents) {
			// just became mixed: the keys so far are Symbols or Strings,
			// whose hashKey runs no Ruby code
			ix.hks = make([]hashKey, len(ents), cap(ents))
			for i, e := range ents {
				if !e.k.IsUndef() {
					ix.hks[i], _ = mrb.keyOf(e.k)
				}
			}
		}
		if len(ents) <= hashScanMax {
			return
		}
		ix.gen = make(map[hashKey]int32, n)
		ix.next = make([]int32, 0, cap(ents))
		for i, e := range ents {
			if e.k.IsUndef() {
				ix.next = append(ix.next, -1)
				continue
			}
			h.link(ix, ix.hks[i], i)
		}
	}
}

// buildIndex makes the index of a Symbol, Integer, identity or String Hash.
func (h *RHash) buildIndex(mrb *MrbState) {
	ents := mrb.hashEntries(h)
	n := max(2*int(h.nlive), 16)
	if h.kind == hashStrs {
		var ix *hashIndex
		if n <= maxPooledHashIxLen && len(mrb.freeStrHashIx) > 0 {
			last := len(mrb.freeStrHashIx) - 1
			ix = mrb.freeStrHashIx[last]
			mrb.freeStrHashIx[last] = nil
			mrb.freeStrHashIx = mrb.freeStrHashIx[:last]
		} else {
			ix = &hashIndex{strIdx: make(map[string]int32, n)}
		}
		for i, e := range ents {
			if !e.k.IsUndef() {
				ix.strIdx[strUnsafeKey(e.k.str().bytes())] = int32(i)
			}
		}
		mrb.setHashIndex(h, ix)
		return
	}
	var ix *hashIndex
	if n <= maxPooledHashIxLen && len(mrb.freeNumHashIx) > 0 {
		last := len(mrb.freeNumHashIx) - 1
		ix = mrb.freeNumHashIx[last]
		mrb.freeNumHashIx[last] = nil
		mrb.freeNumHashIx = mrb.freeNumHashIx[:last]
	} else {
		ix = &hashIndex{numIdx: make(map[uint64]int32, n)}
	}
	for i, e := range ents {
		if !e.k.IsUndef() {
			ix.numIdx[uint64(e.k)] = int32(i)
		}
	}
	mrb.setHashIndex(h, ix)
}

func (h *RHash) delete(mrb *MrbState, k Value) (Value, bool) {
	i := h.find(mrb, k)
	if i < 0 {
		return nilValue, false
	}
	ents := mrb.hashEntries(h)
	e := &ents[i]
	v := e.v
	if ix := mrb.hashIndex(h); ix != nil {
		switch {
		case ix.numIdx != nil:
			delete(ix.numIdx, uint64(e.k))
		case ix.strIdx != nil:
			delete(ix.strIdx, strUnsafeKey(e.k.str().bytes()))
		}
	}
	// in a mixed index the entry stays in its chain, skipped as deleted
	*e = hashEntry{k: undefValue}
	h.nlive--
	h.dead++
	for int(h.head) < len(ents) && ents[h.head].k.IsUndef() {
		h.head++
	}
	// push compacts: a block going over the Hash may delete from it, and the
	// entries must stay where they are until it is done
	if h.nlive == 0 {
		h.clear(mrb)
	}
	return v, true
}

func (h *RHash) clear(mrb *MrbState) {
	if h.entsIdx != 0 {
		mrb.freeHashEntsSlot(h.entsIdx)
		h.entsIdx = 0
	}
	for i := 0; i < int(h.elen); i++ {
		h.inlineEnts[i] = hashEntry{k: undefValue}
	}
	h.elen = 0
	h.nlive, h.dead, h.head = 0, 0, 0
	if h.kind != hashIdent {
		h.kind = hashEmpty
	}
	if h.ixIdx != 0 {
		mrb.freeHashIx(h.ixIdx)
		h.ixIdx = 0
	}
}

// rehash enters every key again by its present #hash; of equal keys the first
// stays, with the last one's value.
func (h *RHash) rehash(mrb *MrbState) {
	var ents []hashEntry
	if h.entsIdx == 0 {
		ents = make([]hashEntry, h.elen)
		copy(ents, h.inlineEnts[:h.elen])
	} else {
		ents = mrb.hashEnts[h.entsIdx]
	}
	h.clear(mrb)
	for _, e := range ents {
		if !e.k.IsUndef() {
			h.set(mrb, e.k, e.v)
			if mrb.exc != nil {
				return
			}
		}
	}
}

// compact drops deleted entries and rebuilds the index.
func (h *RHash) compact(mrb *MrbState) {
	ents := mrb.hashEntries(h)
	ix := mrb.hashIndex(h)
	live := make([]hashEntry, 0, max(int(h.nlive), 4))
	var hks []hashKey
	if h.kind == hashMixed {
		hks = make([]hashKey, 0, cap(live))
	}
	for i, e := range ents {
		if !e.k.IsUndef() {
			live = append(live, e)
			if hks != nil {
				hks = append(hks, ix.hks[i])
			}
		}
	}
	h.setEntries(mrb, live)
	h.dead, h.head = 0, 0
	if hks != nil {
		ix.hks = hks
	}
	h.reindex(mrb)
}

func (h *RHash) size() int { return int(h.nlive) }

func (h *RHash) keyAt(n int) Value {
	for _, e := range h.entries() {
		if !e.k.IsUndef() {
			if n == 0 {
				return e.k
			}
			n--
		}
	}
	return nilValue
}

// each calls f for each pair in order; f returns false to stop. Entries
// added by f are visited too.
func (h *RHash) each(f func(k, v Value) bool) {
	for i := int(h.head); i < len(h.entries()); i++ {
		if e := h.entries()[i]; !e.k.IsUndef() && !f(e.k, e.v) {
			return
		}
	}
}

func (mrb *MrbState) hashDup(v Value) Value {
	src := v.hash()
	srcEnts := mrb.hashEntries(src)
	srcIx := mrb.hashIndex(src)
	h := newHashCap(mrb, int(src.nlive))
	if src.dead == 0 && src.head == 0 {
		if len(srcEnts) <= hashInlineCap {
			copy(h.inlineEnts[:], srcEnts)
			h.elen = uint8(len(srcEnts))
		} else {
			mrb.hashEnts[h.entsIdx] = append(mrb.hashEnts[h.entsIdx], srcEnts...)
		}
		h.nlive, h.kind = src.nlive, src.kind
		h.ifnone, h.defProcID = src.ifnone, src.defProcID
		if srcIx != nil {
			mrb.setHashIndex(h, &hashIndex{
				numIdx: maps.Clone(srcIx.numIdx),
				strIdx: maps.Clone(srcIx.strIdx),
				hks:    slices.Clone(srcIx.hks),
				gen:    maps.Clone(srcIx.gen),
				next:   slices.Clone(srcIx.next),
			})
		}
		if mrb.nurseryStart != 0 {
			mrb.wb(&h.RBasic, h.ifnone)
			if h.defProcID != 0 {
				mrb.wbBasic(&h.RBasic, mrb.objs[h.defProcID])
			}
		}
		return h.Value()
	}
	var ix *hashIndex
	if src.kind == hashMixed {
		ix = &hashIndex{hks: make([]hashKey, 0, src.nlive)}
		mrb.setHashIndex(h, ix)
	}
	if int(src.nlive) <= hashInlineCap {
		for i := int(src.head); i < len(srcEnts); i++ {
			e := srcEnts[i]
			if !e.k.IsUndef() {
				h.inlineEnts[h.elen] = e
				h.elen++
				if src.kind == hashMixed {
					ix.hks = append(ix.hks, srcIx.hks[i])
				}
			}
		}
	} else {
		dstEnts := mrb.hashEnts[h.entsIdx]
		for i := int(src.head); i < len(srcEnts); i++ {
			e := srcEnts[i]
			if !e.k.IsUndef() {
				dstEnts = append(dstEnts, e)
				if src.kind == hashMixed {
					ix.hks = append(ix.hks, srcIx.hks[i])
				}
			}
		}
		mrb.hashEnts[h.entsIdx] = dstEnts
	}
	h.nlive, h.kind = src.nlive, src.kind
	h.ifnone, h.defProcID = src.ifnone, src.defProcID
	if mrb.nurseryStart != 0 {
		mrb.wb(&h.RBasic, h.ifnone)
		if h.defProcID != 0 {
			mrb.wbBasic(&h.RBasic, mrb.objs[h.defProcID])
		}
	}
	h.reindex(mrb)
	return h.Value()
}

// hasDefault reports a default value or block.
func (h *RHash) hasDefault() bool { return h.defProcID != 0 || !h.ifnone.IsNil() }

// plain drops the default and compare_by_identity that a `**h` brought.
func (h *RHash) plain(mrb *MrbState) {
	h.ifnone, h.defProcID = nilValue, 0
	if h.kind != hashIdent {
		return
	}
	p := mrb.HashNew()
	mrb.GCProtect(p)
	t := p.hash()
	h.each(func(k, v Value) bool { t.set(mrb, k, v); return mrb.exc == nil })
	h.kind, t.kind = t.kind, h.kind
	h.nlive, t.nlive = t.nlive, h.nlive
	h.dead, t.dead = t.dead, h.dead
	h.head, t.head = t.head, h.head
	h.entsIdx, t.entsIdx = t.entsIdx, h.entsIdx
	h.ixIdx, t.ixIdx = t.ixIdx, h.ixIdx
	h.elen, t.elen = t.elen, h.elen
	h.scans, t.scans = t.scans, h.scans
	h.inlineEnts, t.inlineEnts = t.inlineEnts, h.inlineEnts
	h.each(func(k, v Value) bool {
		mrb.wb(&h.RBasic, k)
		mrb.wb(&h.RBasic, v)
		return true
	})
}

// splat is `**src` in a call or a Hash literal h (OP_HASHCAT). As in MRI, the
// lone one of a call copies src's default and compare_by_identity; a literal,
// or a call with anything beside it, makes a plain Hash: what follows the
// copy makes it one, at least the compiler's empty OP_HASHADD.
func (h *RHash) splat(mrb *MrbState, src *RHash) {
	switch {
	case h.notPlain():
		h.plain(mrb)
	case h.nlive == 0:
		if src.kind == hashIdent {
			h.kind = hashIdent
		}
		if src.hasDefault() {
			h.ifnone, h.defProcID = src.ifnone, src.defProcID
			mrb.wb(&h.RBasic, h.ifnone)
			if h.defProcID != 0 {
				mrb.wbBasic(&h.RBasic, mrb.objs[h.defProcID])
			}
		}
	}
	if mrb.exc == nil {
		src.each(func(k, v Value) bool { h.set(mrb, k, v); return mrb.exc == nil })
	}
}

// kwPassed reports whether kw is keywords to pass on: an empty Hash is only
// for the default or compare_by_identity it hands to a **rest.
func kwPassed(kw Value) bool {
	return kw.Type() == MrbTTHash && (kw.hash().size() > 0 || kw.hash().notPlain())
}

// notPlain reports a default or compare_by_identity.
func (h *RHash) notPlain() bool { return h.kind == hashIdent || h.hasDefault() }

// HashSet and HashGet are the Go API (mrb_hash_set / mrb_hash_get).
func (mrb *MrbState) HashSet(h, k, v Value) { h.hash().set(mrb, k, v) }

func (mrb *MrbState) HashGet(h, k Value) Value {
	v, _ := h.hash().get(mrb, k)
	return v
}

func (mrb *MrbState) HashKeyP(h, k Value) bool {
	if h.Type() != MrbTTHash {
		return false
	}
	_, ok := h.hash().get(mrb, k)
	return ok
}

func (mrb *MrbState) HashDeleteKey(h, k Value) Value {
	if h.Type() != MrbTTHash {
		return nilValue
	}
	v, _ := h.hash().delete(mrb, k)
	return v
}

func (mrb *MrbState) HashKeys(h Value) Value {
	if h.Type() != MrbTTHash {
		return mrb.AryNew()
	}
	rh := h.hash()
	ents := mrb.hashEntries(rh)
	keys := make([]Value, 0, rh.nlive)
	if rh.dead == 0 {
		for i := int(rh.head); i < len(ents); i++ {
			keys = append(keys, ents[i].k)
		}
		return mrb.aryValue(keys)
	}
	for i := int(rh.head); i < len(ents); i++ {
		if e := ents[i]; !e.k.IsUndef() {
			keys = append(keys, e.k)
		}
	}
	return mrb.aryValue(keys)
}

// RHashEntries returns the live [key, value] pairs of h in insertion order.
func RHashEntries(h Value) [][2]Value {
	if h.Type() != MrbTTHash {
		return nil
	}
	rh := h.hash()
	ents := rh.entries()
	out := make([][2]Value, 0, rh.nlive)
	for _, e := range ents {
		if !e.k.IsUndef() {
			out = append(out, [2]Value{e.k, e.v})
		}
	}
	return out
}

func (mrb *MrbState) HashSize(h Value) int {
	if h.Type() != MrbTTHash {
		return 0
	}
	return int(h.hash().nlive)
}

func (h HashRef) Keys() Value {
	if h.mrb == nil {
		return nilValue
	}
	return h.mrb.HashKeys(h.Value())
}

func RHashProcDefaultP(v Value) bool {
	return v.Type() == MrbTTHash && v.hash().defProcID != 0
}

func (mrb *MrbState) RHashIfNone(v Value) Value {
	if v.Type() != MrbTTHash {
		return nilValue
	}
	rh := v.hash()
	if rh.defProcID != 0 {
		return rh.defProcVal(mrb)
	}
	return rh.ifnone
}

func (mrb *MrbState) HashDup(h Value) Value {
	if h.Type() != MrbTTHash {
		return mrb.HashNew()
	}
	return mrb.hashDup(h)
}

func (mrb *MrbState) HashFetch(h, key, def Value) Value {
	if h.Type() != MrbTTHash {
		return def
	}
	if v, ok := h.hash().get(mrb, key); ok {
		return v
	}
	return def
}
