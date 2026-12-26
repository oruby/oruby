// RHash, the insertion-ordered Hash table.
// Port of: src/hash.c, include/mruby/hash.h

package pure

import (
	"encoding/binary"
	"math"
	"math/bits"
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
type RHash struct {
	RBasic
	ents       []hashEntry
	inlineEnts [4]hashEntry
	nlive      int32
	dead       int32
	kind       uint8
	// scans counts lookups by scanning in a Symbol, Integer or String Hash
	// past hashScanMax without an index (see hashIndexAt)
	scans uint8
	// iter counts the each calls under way: no key may be added then
	iter    uint16
	ix      *hashIndex // nil for a small Symbol, Integer or String Hash
	ifnone  Value
	defProc *RProc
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

type hashEqlPair struct {
	left, right *RHash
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

func (mrb *MrbState) allocHash() *RHash {
	if n := len(mrb.freeHashes); n > 0 {
		h := mrb.freeHashes[n-1]
		mrb.freeHashes[n-1] = nil
		mrb.freeHashes = mrb.freeHashes[:n-1]
		return h
	}
	return &RHash{}
}

func newHash(mrb *MrbState) *RHash {
	h := mrb.allocHash()
	h.tt = MrbTTHash
	h.setClass(mrb.hashClass)
	h.ents = h.inlineEnts[:0:len(h.inlineEnts)]
	mrb.registerObj(&h.RBasic)
	return h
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
	if n > len(h.inlineEnts) {
		h.ents = mrb.newEnts(n)
	}
	return h
}

// HashNew makes an empty Hash (mrb_hash_new).
func (mrb *MrbState) HashNew() Value { return newHash(mrb).Value() }

func (mrb *MrbState) HashNewCapa(capa int) Value {
	h := newHash(mrb)
	if capa > len(h.inlineEnts) {
		h.ents = mrb.newEnts(capa)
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
			return hashKey{tt: kt, n: n, s: strUnsafeKey(s.b)}, true
		}
		return hashKey{tt: kt, n: n, s: string(s.b)}, true
	case MrbTTBigInt:
		return hashKey{tt: kt, s: k.bigint().b.String()}, true
	case MrbTTRational:
		return hashKey{tt: kt, s: k.rat().r.RatString()}, true
	case MrbTTArray:
		ary := k.ary()
		for _, s := range seen {
			if s == ary {
				return hashKey{tt: MrbTTObject, v: k}, false
			}
		}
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
		sb, structural, at, atKey := mrb.aryKeyBytes(ary.a, seen, c.keyBufs[depth][:0])
		c.keyBufs[depth] = sb[:0]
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
		return hashKey{tt: MrbTTObject, n: mrb.aryDigest(ary.a, seen, at, atKey), s: "#"}, false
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
		if n, err := mrb.hashDigest(k.hash()); err == nil {
			return hashKey{tt: MrbTTObject, n: uint64(n), s: "#"}, false
		}
	} else if m.Defined() && realOwner(owner) != mrb.kernelModule {
		if v, err := mrb.callFoundMethod(k, mid, m, owner, nil, nil); err == nil && v.IsInt() {
			return hashKey{tt: MrbTTObject, n: uint64(v.Int()), s: "#"}, false
		}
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
func (mrb *MrbState) aryKeyBytes(elems []Value, seen []*RArray, sb []byte) (out []byte, structural bool, at int, atKey hashKey) {
	for i, e := range elems {
		ek, ok := mrb.keyOfSeen(e, seen, false)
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

// aryHash is Array#hash: the FNV-1a of the structural key, or the element
// digest when there is none (equal to keyOf's hashing of the same array).
func (mrb *MrbState) aryHash(ary *RArray) Value {
	seenBuf := [4]*RArray{ary}
	return mrb.elemsHash(ary.a, seenBuf[:1])
}

// elemsHash hashes elems as Array#hash hashes an Array of them; seen holds
// the arrays being hashed (none for opArrayHash's array literal, which
// nothing else can reach).
func (mrb *MrbState) elemsHash(elems []Value, seen []*RArray) Value {
	// the FNV-1a of aryKeyBytes's key, hashed as it goes (no buffer)
	var h uint64 = 14695981039346656037
	for i, e := range elems {
		ek, ok := mrb.keyOfSeen(e, seen, false)
		if !ok || ek.v != 0 {
			return IntValue(int64(mrb.aryDigest(elems, seen, i, ek) >> 2))
		}
		h ^= uint64(byte(ek.tt))
		h *= 1099511628211
		for i := 0; i < 8; i++ {
			h ^= uint64(byte(ek.n >> (8 * i)))
			h *= 1099511628211
		}
		for i := 0; i < len(ek.s); i++ {
			h ^= uint64(ek.s[i])
			h *= 1099511628211
		}
		h *= 1099511628211 // the 0 separator
	}
	return IntValue(int64(h >> 2))
}

// aryDigest hashes an Array that has no structural key: each element's
// structural key, #hash, or identity, mixed in order. seen holds the
// Arrays being hashed (a recursive one is keyed by identity). The element
// at index at has key atKey already (computed by the pass that gave up
// there): its #hash is not called twice.
func (mrb *MrbState) aryDigest(elems []Value, seen []*RArray, at int, atKey hashKey) uint64 {
	h := uint64(14695981039346656037)
	mix := func(x uint64) {
		h ^= x
		h *= 1099511628211
	}
	mix(uint64(len(elems)))
	for i, e := range elems {
		var ek hashKey
		if i == at {
			ek = atKey
		} else {
			ek, _ = mrb.keyOfSeen(e, seen, false)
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
	c := mrb.c
	for _, active := range c.hashing {
		if h == active {
			c.hashCycle = true
			return 0, nil
		}
	}
	n := len(c.hashing)
	c.hashing = append(c.hashing, h)
	defer func() {
		c.hashing[n] = nil
		c.hashing = c.hashing[:n]
		if n == 0 {
			c.hashCycle = false
		}
	}()
	digest := uint64(h.nlive)
	for i := 0; i < len(h.ents); i++ {
		e := h.ents[i]
		if e.k.IsUndef() {
			continue
		}
		key, err := mrb.hashMemberDigest(e.k)
		if err != nil {
			return 0, err
		}
		value, err := mrb.hashMemberDigest(e.v)
		if err != nil {
			return 0, err
		}
		// Keep the same entry mix as the core extension's Hash#hash.
		digest += key ^ (value * 31)
	}
	if c.hashCycle {
		return 0, nil
	}
	return int64(digest & 0x3fffffff), nil
}

func (mrb *MrbState) hashMemberDigest(v Value) (uint64, error) {
	mid := mrb.sym.hash
	m, owner := mrb.FindMethod(mrb.ClassOf(v), mid)
	if m.special == methodHashDigest {
		n, err := mrb.hashDigest(v.hash())
		return uint64(n), err
	}
	result, err := mrb.callFoundMethod(v, mid, m, owner, nil, nil)
	if err != nil {
		return 0, err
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

// find returns the entry index of key k, or -1.
func (h *RHash) find(mrb *MrbState, k Value) int {
	switch h.kind {
	case hashEmpty:
		return -1
	case hashSyms:
		if !k.IsSym() {
			return -1
		}
		h.noteScan()
		return h.findNum(k)
	case hashInts:
		if !k.IsInt() {
			return -1
		}
		h.noteScan()
		return h.findNum(k)
	case hashStrs:
		if k.Type() != MrbTTString || strOdd(k.str()) {
			return -1 // hashStrs has no key that strOdd is true of
		}
		h.noteScan()
		return h.findStr(k)
	case hashIdent:
		h.noteScan()
		return h.findNum(k)
	}
	hk, exact := mrb.keyOfLookup(k)
	return h.findMixed(mrb, k, hk, exact)
}

// noteScan counts a lookup that is about to scan a Symbol, Integer or
// String Hash past hashScanMax, and gives the Hash its index at the
// hashIndexScans-th.
func (h *RHash) noteScan() {
	if h.ix != nil || len(h.ents) <= hashScanMax {
		return
	}
	if h.scans++; h.scans >= hashIndexScans {
		h.buildIndex()
	}
}

// findNum finds a Symbol in a Symbol Hash or an Integer in an Integer
// Hash: by its payload.
func (h *RHash) findNum(k Value) int {
	if h.ix != nil {
		if i, ok := h.ix.numIdx[uint64(k)]; ok {
			return int(i)
		}
		return -1
	}
	for i := range h.ents {
		// a deleted entry's key is undef, so it never matches
		if e := &h.ents[i]; e.k == k {
			return i
		}
	}
	return -1
}

func (h *RHash) findStr(k Value) int {
	b := k.str().b
	if h.ix != nil {
		if i, ok := h.ix.strIdx[string(b)]; ok {
			return int(i)
		}
		return -1
	}
	for i := range h.ents {
		if e := &h.ents[i]; e.k.Type() == MrbTTString && string(e.k.str().b) == string(b) {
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
	if h.ix.gen == nil {
		for i := range h.ents {
			if h.ix.hks[i] == hk && !h.ents[i].k.IsUndef() && (exact || mrb.eql(h.ents[i].k, k)) {
				return i
			}
		}
		return -1
	}
	i, ok := h.ix.gen[hk]
	if !ok {
		return -1
	}
	for ; i >= 0; i = h.ix.next[i] {
		if e := &h.ents[i]; !e.k.IsUndef() && (exact || mrb.eql(e.k, k)) {
			return int(i)
		}
	}
	return -1
}

func (h *RHash) get(mrb *MrbState, k Value) (Value, bool) {
	if i := h.find(mrb, k); i >= 0 {
		return h.ents[i].v, true
	}
	return nilValue, false
}

func (h *RHash) getStrBytes(kb []byte) (Value, bool) {
	if h.kind != hashStrs {
		return nilValue, false
	}
	if h.ix != nil {
		if i, ok := h.ix.strIdx[string(kb)]; ok {
			return h.ents[i].v, true
		}
		return nilValue, false
	}
	for i := range h.ents {
		if e := &h.ents[i]; e.k.Type() == MrbTTString && string(e.k.str().b) == string(kb) {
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

	// Recursive pairs are equal until another entry proves otherwise. Keep
	// the active pairs on the current fiber so Ruby callbacks can reenter.
	c := mrb.c
	pair := hashEqlPair{left, right}
	for _, active := range c.hashEql {
		if pair == active {
			return true, nil
		}
	}
	n := len(c.hashEql)
	c.hashEql = append(c.hashEql, pair)
	defer func() {
		c.hashEql[n] = hashEqlPair{}
		c.hashEql = c.hashEql[:n]
	}()
	for i := 0; i < len(left.ents); i++ {
		e := left.ents[i]
		if e.k.IsUndef() {
			continue
		}
		v, ok := right.get(mrb, e.k)
		if !ok {
			return false, nil
		}
		if equal, err := mrb.callEql(e.v, v); err != nil || !equal {
			return false, err
		}
	}
	return true, nil
}

// eqTrackAt is how deep Array#== and Hash#== nest before their operands are
// recorded: only one that contains itself gets much deeper, so the plain ones
// cost a counter.
const eqTrackAt = 8

// eqEnter starts a == of two Arrays or Hashes. True means the same two are
// being compared already: a recursive pair is equal until another element
// proves otherwise (rb_exec_recursive_paired), and eqLeave is not called.
func (mrb *MrbState) eqEnter(a, b Value) bool {
	c := mrb.c
	if c.eqDepth >= eqTrackAt {
		for _, p := range c.eqPairs {
			if p[0].Identical(a) && p[1].Identical(b) {
				return true
			}
		}
		c.eqPairs = append(c.eqPairs, [2]Value{a, b})
	}
	c.eqDepth++
	return false
}

func (mrb *MrbState) eqLeave() {
	c := mrb.c
	c.eqDepth--
	if c.eqDepth >= eqTrackAt {
		c.eqPairs = c.eqPairs[:c.eqDepth-eqTrackAt]
	}
}

// addErr is the error for a store of k while each runs over h, nil when the
// key is there already.
func (h *RHash) addErr(mrb *MrbState, k Value) error {
	if _, ok := h.get(mrb, k); ok {
		return nil
	}
	return mrb.errorf(mrb.runtimeError, "can't add a new key into hash during iteration")
}

// hashKeyCopy is the key a Hash stores for k: an unfrozen String is copied
// and frozen.
func (mrb *MrbState) hashKeyCopy(k Value) Value {
	if k.Type() == MrbTTString && !k.basic().frozen {
		k = mrb.StrNewBytes(k.str().b)
		k.basic().frozen = true
	}
	return k
}

func (h *RHash) set(mrb *MrbState, k, v Value) {
	mrb.wb(&h.RBasic, k)
	mrb.wb(&h.RBasic, v)
	switch {
	case h.kind == hashIdent:
		if i := h.findNum(k); i >= 0 {
			h.ents[i].v = v
			return
		}
		i := h.push(mrb, k, v)
		if h.ix != nil {
			h.ix.numIdx[uint64(k)] = int32(i)
		} else if len(h.ents) >= hashIndexAt {
			h.buildIndex()
		}
		return
	case k.IsSym() && (h.kind == hashSyms || h.kind == hashEmpty),
		k.IsInt() && (h.kind == hashInts || h.kind == hashEmpty):
		if i := h.findNum(k); i >= 0 {
			h.ents[i].v = v
			return
		}
		if k.IsSym() {
			h.kind = hashSyms
		} else {
			h.kind = hashInts
		}
		i := h.push(mrb, k, v)
		if h.ix != nil {
			h.ix.numIdx[uint64(k)] = int32(i)
		} else if len(h.ents) >= hashIndexAt {
			h.buildIndex()
		}
		return
	case k.Type() == MrbTTString && (h.kind == hashStrs || h.kind == hashEmpty) && !strOdd(k.str()):
		if i := h.findStr(k); i >= 0 {
			h.ents[i].v = v
			return
		}
		h.kind = hashStrs
		k = mrb.hashKeyCopy(k)
		i := h.push(mrb, k, v)
		if h.ix != nil {
			h.ix.strIdx[strUnsafeKey(k.str().b)] = int32(i)
		} else if len(h.ents) >= hashIndexAt {
			h.buildIndex()
		}
		return
	}
	if h.kind != hashMixed {
		h.kind = hashMixed
		h.reindex(mrb)
	}
	hk, exact := mrb.keyOfLookup(k)
	if i := h.findMixed(mrb, k, hk, exact); i >= 0 {
		h.ents[i].v = v
		return
	}
	k = mrb.hashKeyCopy(k)
	if k.Type() == MrbTTString {
		hk.s = strUnsafeKey(k.str().b)
	} else if hk.tt == MrbTTArray {
		hk.s = strings.Clone(hk.s) // keyOfLookup's is the scratch buffer
	}
	i := h.push(mrb, k, v)
	h.ix.hks = append(h.ix.hks, hk)
	if h.ix.gen != nil {
		h.link(hk, i)
	} else if len(h.ents) > hashScanMax {
		h.reindex(mrb)
	}
}

// push appends an entry (the capacity doubles, at least 4) and returns its index.
func (h *RHash) push(mrb *MrbState, k, v Value) int {
	if len(h.ents) == cap(h.ents) {
		if c := 2 * cap(h.ents); c > 4 {
			h.ents = append(mrb.newEnts(c), h.ents...)
		} else {
			h.ents = append(make([]hashEntry, 0, 4), h.ents...)
		}
	}
	h.ents = append(h.ents, hashEntry{k, v})
	h.nlive++
	return len(h.ents) - 1
}

// link chains entry i into the mixed index under hk.
func (h *RHash) link(hk hashKey, i int) {
	for len(h.ix.next) < i {
		h.ix.next = append(h.ix.next, -1) // entries made before the Hash was mixed are indexed by reindex
	}
	prev, ok := h.ix.gen[hk]
	if !ok {
		prev = -1
	}
	h.ix.next = append(h.ix.next[:i], prev)
	h.ix.gen[hk] = int32(i)
}

// reindex rebuilds the index for the Hash's kind and size: none for a
// small Symbol or String Hash. The index is made for at least 16 entries:
// the one place an initial capacity pays (a small Hash never gets one).
func (h *RHash) reindex(mrb *MrbState) {
	had := h.ix != nil
	if h.kind == hashMixed {
		if h.ix == nil {
			h.ix = &hashIndex{}
		}
		h.ix.numIdx, h.ix.strIdx, h.ix.gen, h.ix.next = nil, nil, nil, nil
	} else {
		h.ix = nil
	}
	n := max(2*int(h.nlive), 16)
	switch h.kind {
	case hashSyms, hashInts, hashIdent, hashStrs:
		// one that had an index keeps one; otherwise as set and find give it
		if len(h.ents) > hashScanMax && (had || len(h.ents) >= hashIndexAt || h.scans >= hashIndexScans) {
			h.buildIndex()
		}
	case hashMixed:
		if len(h.ix.hks) != len(h.ents) {
			// just became mixed: the keys so far are Symbols or Strings,
			// whose hashKey runs no Ruby code
			h.ix.hks = make([]hashKey, len(h.ents), cap(h.ents))
			for i, e := range h.ents {
				if !e.k.IsUndef() {
					h.ix.hks[i], _ = mrb.keyOf(e.k)
				}
			}
		}
		if len(h.ents) <= hashScanMax {
			return
		}
		h.ix.gen = make(map[hashKey]int32, n)
		h.ix.next = make([]int32, 0, cap(h.ents))
		for i, e := range h.ents {
			if e.k.IsUndef() {
				h.ix.next = append(h.ix.next, -1)
				continue
			}
			h.link(h.ix.hks[i], i)
		}
	}
}

// buildIndex makes the index of a Symbol, Integer, identity or String Hash.
func (h *RHash) buildIndex() {
	n := max(2*int(h.nlive), 16)
	if h.kind == hashStrs {
		h.ix = &hashIndex{strIdx: make(map[string]int32, n)}
		for i, e := range h.ents {
			if !e.k.IsUndef() {
				h.ix.strIdx[strUnsafeKey(e.k.str().b)] = int32(i)
			}
		}
		return
	}
	h.ix = &hashIndex{numIdx: make(map[uint64]int32, n)}
	for i, e := range h.ents {
		if !e.k.IsUndef() {
			h.ix.numIdx[uint64(e.k)] = int32(i)
		}
	}
}

func (h *RHash) delete(mrb *MrbState, k Value) (Value, bool) {
	i := h.find(mrb, k)
	if i < 0 {
		return nilValue, false
	}
	e := &h.ents[i]
	v := e.v
	switch {
	case h.ix != nil && h.ix.numIdx != nil:
		delete(h.ix.numIdx, uint64(e.k))
	case h.ix != nil && h.ix.strIdx != nil:
		delete(h.ix.strIdx, strUnsafeKey(e.k.str().b))
	}
	// in a mixed index the entry stays in its chain, skipped as deleted
	*e = hashEntry{k: undefValue}
	h.nlive--
	h.dead++
	if h.nlive == 0 {
		h.clear()
	} else if h.dead > hashScanMax && int(h.dead) > len(h.ents)/2 {
		h.compact(mrb)
	}
	return v, true
}

func (h *RHash) clear() {
	h.ents = nil
	h.nlive, h.dead = 0, 0
	if h.kind != hashIdent {
		h.kind = hashEmpty
	}
	h.ix = nil
}

// rehash enters every key again by its present #hash; of equal keys the first
// stays, with the last one's value.
func (h *RHash) rehash(mrb *MrbState) {
	ents := h.ents
	h.clear()
	for _, e := range ents {
		if !e.k.IsUndef() {
			h.set(mrb, e.k, e.v)
		}
	}
}

// compact drops deleted entries and rebuilds the index.
func (h *RHash) compact(mrb *MrbState) {
	live := make([]hashEntry, 0, max(int(h.nlive), 4))
	var hks []hashKey
	if h.kind == hashMixed {
		hks = make([]hashKey, 0, cap(live))
	}
	for i, e := range h.ents {
		if !e.k.IsUndef() {
			live = append(live, e)
			if hks != nil {
				hks = append(hks, h.ix.hks[i])
			}
		}
	}
	h.ents, h.dead = live, 0
	if hks != nil {
		h.ix.hks = hks
	}
	h.reindex(mrb)
}

func (h *RHash) size() int { return int(h.nlive) }

func (h *RHash) keyAt(n int) Value {
	for _, e := range h.ents {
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
	for i := 0; i < len(h.ents); i++ {
		if e := h.ents[i]; !e.k.IsUndef() && !f(e.k, e.v) {
			return
		}
	}
}

func (mrb *MrbState) hashDup(v Value) Value {
	src := v.hash()
	h := newHashCap(mrb, int(src.nlive))
	if src.kind == hashMixed {
		h.ix = &hashIndex{hks: make([]hashKey, 0, src.nlive)}
	}
	for i, e := range src.ents {
		if !e.k.IsUndef() {
			h.ents = append(h.ents, e)
			if src.kind == hashMixed {
				h.ix.hks = append(h.ix.hks, src.ix.hks[i])
			}
		}
	}
	h.nlive, h.kind = src.nlive, src.kind
	h.ifnone, h.defProc = src.ifnone, src.defProc
	h.reindex(mrb)
	return h.Value()
}

// hasDefault reports a default value or block.
func (h *RHash) hasDefault() bool { return h.defProc != nil || !h.ifnone.IsNil() }

// splat is `**src` in a call or a Hash literal h (OP_HASHCAT). As in MRI, a
// lone one copies src's default and compare_by_identity; with anything after
// it (here, or an OP_HASHADD) the Hash has no default.
func (h *RHash) splat(mrb *MrbState, src *RHash) {
	switch {
	case h.hasDefault():
		h.ifnone, h.defProc = nilValue, nil
	case h.nlive == 0 && h.kind != hashIdent:
		if src.kind == hashIdent {
			h.kind = hashIdent
		}
		if src.hasDefault() {
			h.ifnone, h.defProc = src.ifnone, src.defProc
			mrb.wb(&h.RBasic, h.ifnone)
			if h.defProc != nil {
				mrb.wbBasic(&h.RBasic, &h.defProc.RBasic)
			}
		}
	}
	src.each(func(k, v Value) bool { h.set(mrb, k, v); return true })
}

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
	keys := make([]Value, 0, rh.nlive)
	for _, e := range rh.ents {
		if !e.k.IsUndef() {
			keys = append(keys, e.k)
		}
	}
	return mrb.AryNewFrom(keys)
}

// RHashEntries returns the live [key, value] pairs of h in insertion order.
func RHashEntries(h Value) [][2]Value {
	if h.Type() != MrbTTHash {
		return nil
	}
	rh := h.hash()
	out := make([][2]Value, 0, rh.nlive)
	for _, e := range rh.ents {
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
	return v.Type() == MrbTTHash && v.hash().defProc != nil
}

func (mrb *MrbState) RHashIfNone(v Value) Value {
	if v.Type() != MrbTTHash {
		return nilValue
	}
	rh := v.hash()
	if rh.defProc != nil {
		return objValue(&rh.defProc.RBasic)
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
