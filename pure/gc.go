// Per-state object handle table and mark-and-sweep GC for 8-byte Values.

package pure

import (
	"math"
	"math/big"
	"reflect"
	"runtime"
	"sync"
	"time"
	"unsafe"
)

const maxStates = 4096

var (
	stateMrbs      [maxStates]*MrbState
	stateObjs      [maxStates][]*RBasic
	stateObjSlabs  [maxStates][]*[objSlabSize]RObject
	stateObjIVExt  [maxStates][][]Value
	stateStrSlabs  [maxStates][]*[strSlabSize]RString
	stateStrBufs   [maxStates][][]byte
	stateArySlabs  [maxStates][]*[arySlabSize]RArray
	stateAryBufs   [maxStates][][]Value
	stateHashSlabs [maxStates][]*[hashSlabSize]RHash
	stateHashEnts  [maxStates][][]hashEntry
	stateHashIxs   [maxStates][]*hashIndex
	stateMu        sync.Mutex
	stateFree      []uint16
	stateNext      uint16 = 1

	globalMu     sync.Mutex
	globalObjs   = []*RBasic{nil} // id 0 unused
	globalFloats map[uint64]Value
	globalBigs   map[int64]Value
)

//go:noinline
func globalObj(v Value) *RBasic {
	id := uint32(v >> 8)
	globalMu.Lock()
	b := globalObjs[id]
	globalMu.Unlock()
	return b
}

func globalRegister(b *RBasic) Value {
	id := uint32(len(globalObjs))
	globalObjs = append(globalObjs, b)
	v := makeObjValue(0, b.tt, id)
	b.val = v
	return v
}

func globalFloatValue(f float64) Value {
	bits := math.Float64bits(f)
	globalMu.Lock()
	defer globalMu.Unlock()
	if globalFloats == nil {
		globalFloats = make(map[uint64]Value)
	}
	if v, ok := globalFloats[bits]; ok {
		return v
	}
	rf := &RFloat{RBasic: RBasic{tt: MrbTTFloat, frozen: true}, f: f}
	v := globalRegister(&rf.RBasic)
	globalFloats[bits] = v
	return v
}

func globalCptrValue(p unsafe.Pointer) Value {
	cp := &rCptr{RBasic: RBasic{tt: MrbTTCptr}, ptr: p}
	globalMu.Lock()
	v := globalRegister(&cp.RBasic)
	globalMu.Unlock()
	return v
}

func globalBigValue(n int64) Value {
	globalMu.Lock()
	defer globalMu.Unlock()
	if globalBigs == nil {
		globalBigs = make(map[int64]Value)
	}
	if v, ok := globalBigs[n]; ok {
		return v
	}
	b := &RBigint{RBasic: RBasic{tt: MrbTTBigInt, frozen: true}, b: big.NewInt(n)}
	v := globalRegister(&b.RBasic)
	globalBigs[n] = v
	return v
}

// gcMarker is implemented by RData.Data values that hold Ruby Values.
type gcMarker interface {
	gcMark(mark func(Value))
}

// GCMarker may be implemented by RData.Data values in external packages
// (such as gem/*) to mark Ruby Values directly without reflection.
type GCMarker interface {
	GCMark(mark func(Value))
}

// GCLeaf may be implemented by RData.Data values that hold no Ruby Values
// (a compiled regexp): the collectors skip them, and a minor collection
// does not scan them as old roots.
type GCLeaf interface {
	GCLeaf()
}

func (mrb *MrbState) initHeap() {
	stateMu.Lock()
	var sid uint16
	if n := len(stateFree); n > 0 {
		sid = stateFree[n-1]
		stateFree = stateFree[:n-1]
	} else {
		if int(stateNext) >= maxStates {
			stateMu.Unlock()
			panic("pure: too many concurrent MrbState instances")
		}
		sid = stateNext
		stateNext++
	}
	stateMu.Unlock()

	mrb.stateID = sid
	stateMrbs[sid] = mrb
	mrb.objs = make([]*RBasic, 1, 256) // slot 0 unused
	stateObjs[sid] = mrb.objs
	mrb.objSlabs = []*[objSlabSize]RObject{new([objSlabSize]RObject)}
	mrb.objLen = 1 // slot 0 unused
	stateObjSlabs[sid] = mrb.objSlabs
	mrb.objIVExt = [][]Value{nil} // slot 0 unused
	stateObjIVExt[sid] = mrb.objIVExt
	mrb.strSlabs = []*[strSlabSize]RString{new([strSlabSize]RString)}
	mrb.strLen = 1 // slot 0 unused
	stateStrSlabs[sid] = mrb.strSlabs
	mrb.strBufs = [][]byte{nil} // slot 0 unused
	stateStrBufs[sid] = mrb.strBufs
	mrb.arySlabs = []*[arySlabSize]RArray{new([arySlabSize]RArray)}
	mrb.aryLen = 1 // slot 0 unused
	stateArySlabs[sid] = mrb.arySlabs
	mrb.aryBufs = [][]Value{nil} // slot 0 unused
	stateAryBufs[sid] = mrb.aryBufs
	mrb.hashSlabs = []*[hashSlabSize]RHash{new([hashSlabSize]RHash)}
	mrb.hashLen = 1 // slot 0 unused
	stateHashSlabs[sid] = mrb.hashSlabs
	mrb.hashEnts = [][]hashEntry{nil} // slot 0 unused
	stateHashEnts[sid] = mrb.hashEnts
	mrb.hashIxs = []*hashIndex{nil} // slot 0 unused
	stateHashIxs[sid] = mrb.hashIxs
	mrb.gcArena = make([]uint32, 0, 4096)
	mrb.gcThreshold = 131072
}

func (mrb *MrbState) closeHeap() {
	if mrb.stateID == 0 {
		return
	}
	sid := mrb.stateID
	stateMrbs[sid] = nil
	if mrb.errToken == nil {
		stateMu.Lock()
		stateObjs[sid] = nil
		stateObjSlabs[sid] = nil
		stateObjIVExt[sid] = nil
		stateStrSlabs[sid] = nil
		stateStrBufs[sid] = nil
		stateArySlabs[sid] = nil
		stateAryBufs[sid] = nil
		stateHashSlabs[sid] = nil
		stateHashEnts[sid] = nil
		stateHashIxs[sid] = nil
		stateFree = append(stateFree, sid)
		stateMu.Unlock()
		mrb.objs = nil
	} else {
		runtime.AddCleanup(mrb.errToken, func(id uint16) {
			stateMu.Lock()
			stateObjs[id] = nil
			stateObjSlabs[id] = nil
			stateObjIVExt[id] = nil
			stateStrSlabs[id] = nil
			stateStrBufs[id] = nil
			stateArySlabs[id] = nil
			stateAryBufs[id] = nil
			stateHashSlabs[id] = nil
			stateHashEnts[id] = nil
			stateHashIxs[id] = nil
			stateFree = append(stateFree, id)
			stateMu.Unlock()
		}, sid)
		mrb.errToken = nil
	}
	mrb.stateID = 0
	mrb.gcFree = nil
	mrb.gcArena = nil
	mrb.argScratch = nil
	mrb.gcReg = nil
	mrb.gcMarks = nil
	mrb.gcGray = nil
	mrb.objSlabs = nil
	mrb.objLen = 0
	mrb.objFree = nil
	mrb.objGCMarks = nil
	mrb.objNurseryStart = 0
	mrb.objNurseryFree = nil
	mrb.objIVExt = nil
	mrb.objIVExtFree = nil
	mrb.strSlabs = nil
	mrb.strLen = 0
	mrb.strFree = nil
	mrb.strGCMarks = nil
	mrb.strNurseryStart = 0
	mrb.strNurseryFree = nil
	mrb.strBufs = nil
	mrb.strBufFree = nil
	mrb.freeStrBufs = nil
	mrb.arySlabs = nil
	mrb.aryLen = 0
	mrb.aryFree = nil
	mrb.aryGCMarks = nil
	mrb.aryNurseryStart = 0
	mrb.aryNurseryFree = nil
	mrb.aryBufs = nil
	mrb.aryBufFree = nil
	mrb.freeAryBufs = nil
	mrb.hashSlabs = nil
	mrb.hashLen = 0
	mrb.hashFree = nil
	mrb.hashGCMarks = nil
	mrb.hashNurseryStart = 0
	mrb.hashNurseryFree = nil
	mrb.hashEnts = nil
	mrb.hashEntsFree = nil
	mrb.hashIxs = nil
	mrb.hashIxsFree = nil
	mrb.freeObjSlabs = nil
	mrb.freeStrSlabs = nil
	mrb.freeArySlabs = nil
	mrb.freeHashSlabs = nil
	mrb.noObjSlab, mrb.noStrSlab, mrb.noArySlab, mrb.noHashSlab = nil, nil, nil, nil
	mrb.freeStrHashIx = nil
	mrb.freeNumHashIx = nil
	mrb.nurseryBase = 0
	mrb.nurseryStart = 0
	mrb.nurseryFree = nil
	mrb.nurseryWeakFstrings = nil
	mrb.weakTables = nil
	mrb.oldDataMarker = nil
	mrb.oldDataReflect = nil
	for _, env := range mrb.oldAotEnvs {
		env.gcOld = false
	}
	mrb.oldAotEnvs = nil
	mrb.gcReflectSeen = nil
	mrb.remembered = nil
	mrb.rememberedSet = nil
	mrb.nurseryPinned = nil
	mrb.dirtyCallCaches = nil
	mrb.dirtySiteExts = nil
	mrb.dirtyAotEntries = nil
	mrb.dirtyAotSlots = nil
	mrb.freeEnts = [4][][]hashEntry{}
	mrb.freeProcs = nil
	mrb.freeEnvs = nil
	mrb.freePE = nil
	mrb.pendingFreePE = nil
	mrb.genericIVs = nil
}

func (mrb *MrbState) registerObj(b *RBasic) Value {
	if allocStatEnabled {
		mrb.allocStatNote(b.tt)
	}
	var id uint32
	if mrb.nurseryStart == 0 {
		if n := len(mrb.gcFree); n > 0 {
			id = mrb.gcFree[n-1]
			mrb.gcFree = mrb.gcFree[:n-1]
			mrb.objs[id] = b
		} else {
			id = uint32(len(mrb.objs))
			mrb.objs = append(mrb.objs, b)
			stateObjs[mrb.stateID] = mrb.objs
		}
	} else if fn := len(mrb.nurseryFree); fn > 0 {
		id = mrb.nurseryFree[fn-1]
		mrb.nurseryFree = mrb.nurseryFree[:fn-1]
		mrb.objs[id] = b
	} else {
		id = uint32(len(mrb.objs))
		mrb.objs = append(mrb.objs, b)
		stateObjs[mrb.stateID] = mrb.objs
	}
	v := makeObjValue(mrb.stateID, b.tt, id)
	b.val = v
	mrb.gcArena = append(mrb.gcArena, id)
	mrb.gcLive++
	mrb.gcAllocSinceGC++
	if mrb.gcAllocSinceGC == mrb.gcThreshold && !mrb.gcDisabled {
		mrb.intr.Or(intrGC)
	}
	return v
}

func (mrb *MrbState) maybeGC() {
	mrb.intr.And(^uint32(intrGC))
	if mrb.nurseryStart != 0 {
		mrb.MinorGC()
	} else {
		mrb.FullGC()
	}
}

// objOwnsSlot reports whether b is still the object its id names (a freed
// object's id may have gone to another one).
func (mrb *MrbState) objOwnsSlot(b *RBasic) bool {
	if b.val == 0 || uint16(b.val>>52) != mrb.stateID {
		return false
	}
	id := uint32(b.val >> 8)
	if id&objSlabIDBit != 0 {
		slot := id &^ objSlabIDBit
		return slot < mrb.objLen && &mrb.objSlabs[slot>>objSlabShift][slot&objSlabMask].RBasic == b
	}
	if id&strSlabIDBit != 0 {
		slot := id &^ strSlabIDBit
		return slot < mrb.strLen && &mrb.strSlabs[slot>>strSlabShift][slot&strSlabMask].RBasic == b
	}
	if id&arySlabIDBit != 0 {
		slot := id &^ arySlabIDBit
		return slot < mrb.aryLen && &mrb.arySlabs[slot>>arySlabShift][slot&arySlabMask].RBasic == b
	}
	if id&hashSlabIDBit != 0 {
		slot := id &^ hashSlabIDBit
		return slot < mrb.hashLen && &mrb.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask].RBasic == b
	}
	return int(id) < len(mrb.objs) && mrb.objs[id] == b
}

// GCArenaSave returns the current GC arena watermark.
func (mrb *MrbState) GCArenaSave() int32 {
	return int32(len(mrb.gcArena))
}

// GCArenaRestore restores the GC arena to a saved watermark.
func (mrb *MrbState) GCArenaRestore(ai int32) {
	if ai >= 0 && int(ai) < len(mrb.gcArena) {
		mrb.gcArena = mrb.gcArena[:ai]
	}
}

// GCProtect protects v from collection in the current GC arena.
func (mrb *MrbState) GCProtect(v Value) {
	if v != 0 && v&7 == 0 && uint16(v>>52) == mrb.stateID {
		mrb.gcArena = append(mrb.gcArena, uint32(v>>8))
	}
}

// takenOut protects v, which a method takes out of the only place that may
// have held it (Hash#delete, Array#pop, a weak map's []): compiled code keeps
// the result in a register, which is no root.
func (mrb *MrbState) takenOut(v Value) Value {
	if v&7 == 0 && !mrb.arenaTailHas(uint32(v>>8)) {
		mrb.GCProtect(v)
	}
	return v
}

// arenaTailHas reports whether id is among the arena's last few entries,
// so protecting it again would add nothing.
func (mrb *MrbState) arenaTailHas(id uint32) bool {
	a := mrb.gcArena
	for i, n := len(a)-1, 0; i >= 0 && n < 4; i, n = i-1, n+1 {
		if a[i] == id {
			return true
		}
	}
	return false
}

// GCRegister pins v as a persistent GC root until GCUnregister is called.
func (mrb *MrbState) GCRegister(v Value) {
	if v != 0 && v&7 == 0 && uint16(v>>52) == mrb.stateID {
		if mrb.gcReg == nil {
			mrb.gcReg = make(map[uint32]int)
		}
		mrb.gcReg[uint32(v>>8)]++
	}
}

// GCUnregister removes one GCRegister pin on v.
func (mrb *MrbState) GCUnregister(v Value) {
	if v != 0 && v&7 == 0 && uint16(v>>52) == mrb.stateID && mrb.gcReg != nil {
		id := uint32(v >> 8)
		if n := mrb.gcReg[id]; n <= 1 {
			delete(mrb.gcReg, id)
		} else {
			mrb.gcReg[id] = n - 1
		}
	}
}

// GCDisabled reports whether automatic GC is disabled.
func (mrb *MrbState) GCDisabled() bool { return mrb.gcDisabled }

// GCDisable disables automatic GC and returns the previous state.
func (mrb *MrbState) GCDisable() bool {
	prev := mrb.gcDisabled
	mrb.gcDisabled = true
	return prev
}

// GCEnable enables automatic GC and returns the previous state.
func (mrb *MrbState) GCEnable() bool {
	prev := mrb.gcDisabled
	mrb.gcDisabled = false
	return prev
}

type fullGCMarker struct {
	objs       []*RBasic
	marks      []uint64
	objSlabs   []*[objSlabSize]RObject
	objLen     uint32
	objMarks   []uint64
	strSlabs   []*[strSlabSize]RString
	strLen     uint32
	strMarks   []uint64
	strClassID uint32
	arySlabs   []*[arySlabSize]RArray
	aryLen     uint32
	aryMarks   []uint64
	hashSlabs  []*[hashSlabSize]RHash
	hashLen    uint32
	hashMarks  []uint64
	gray       []uint32
	sid        uint16
}

func (g *fullGCMarker) markID(id uint32) {
	if id&objSlabIDBit != 0 {
		slot := id &^ objSlabIDBit
		if slot == 0 || slot >= g.objLen {
			return
		}
		w, bit := slot>>6, uint64(1)<<(slot&63)
		if g.objMarks[w]&bit != 0 {
			return
		}
		if g.objSlabs[slot>>objSlabShift][slot&objSlabMask].val == 0 {
			return
		}
		g.objMarks[w] |= bit
		g.gray = append(g.gray, id)
		return
	}
	if id&strSlabIDBit != 0 {
		slot := id &^ strSlabIDBit
		if slot == 0 || slot >= g.strLen {
			return
		}
		w, bit := slot>>6, uint64(1)<<(slot&63)
		if g.strMarks[w]&bit != 0 {
			return
		}
		s := &g.strSlabs[slot>>strSlabShift][slot&strSlabMask]
		if s.val == 0 {
			return
		}
		g.strMarks[w] |= bit
		if !s.hasGenericIV && s.classID == g.strClassID && g.marks[g.strClassID>>6]&(uint64(1)<<(g.strClassID&63)) != 0 {
			return
		}
		g.gray = append(g.gray, id)
		return
	}
	if id&arySlabIDBit != 0 {
		slot := id &^ arySlabIDBit
		if slot == 0 || slot >= g.aryLen {
			return
		}
		w, bit := slot>>6, uint64(1)<<(slot&63)
		if g.aryMarks[w]&bit != 0 {
			return
		}
		if g.arySlabs[slot>>arySlabShift][slot&arySlabMask].val == 0 {
			return
		}
		g.aryMarks[w] |= bit
		g.gray = append(g.gray, id)
		return
	}
	if id&hashSlabIDBit != 0 {
		slot := id &^ hashSlabIDBit
		if slot == 0 || slot >= g.hashLen {
			return
		}
		w, bit := slot>>6, uint64(1)<<(slot&63)
		if g.hashMarks[w]&bit != 0 {
			return
		}
		if g.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask].val == 0 {
			return
		}
		g.hashMarks[w] |= bit
		g.gray = append(g.gray, id)
		return
	}
	if id == 0 || int(id) >= len(g.objs) {
		return
	}
	w, bit := id>>6, uint64(1)<<(id&63)
	if g.marks[w]&bit != 0 {
		return
	}
	b := g.objs[id]
	if b == nil {
		return
	}
	g.marks[w] |= bit
	if !b.hasGenericIV {
		switch b.tt {
		case MrbTTString, MrbTTFloat, MrbTTBigInt, MrbTTRational:
			cid := b.classID
			if cid == 0 {
				return
			}
			if int(cid) < len(g.objs) && g.marks[cid>>6]&(uint64(1)<<(cid&63)) != 0 {
				return
			}
		}
	}
	g.gray = append(g.gray, id)
}

func (g *fullGCMarker) markVal(v Value) {
	if v != 0 && v&7 == 0 && uint16(v>>52) == g.sid {
		g.markID(uint32(v >> 8))
	}
}

func (g *fullGCMarker) markBasic(b *RBasic) {
	if b != nil {
		g.markVal(b.val)
	}
}

func (g *fullGCMarker) markClass(c *RClass) {
	if c != nil {
		g.markVal(c.val)
	}
}

func (g *fullGCMarker) markProc(p *RProc) {
	if p != nil {
		g.markVal(p.val)
	}
}

func (g *fullGCMarker) markEnv(e *REnv) {
	if e != nil {
		g.markVal(e.val)
	}
}

func (g *fullGCMarker) markVals(vs []Value) {
	for _, v := range vs {
		g.markVal(v)
	}
}

func (g *fullGCMarker) markIV(t ivTable) {
	g.markVals(t.vals)
}

// FullGC runs a mark-and-sweep collection over mrb's handle table and RObject slabs.
func (mrb *MrbState) FullGC() {
	if rbProfEnabled {
		rbProfGCStart(mrb)
		defer rbProfGCEnd(mrb)
	}
	n := len(mrb.objs)
	objN := mrb.objLen
	strN := mrb.strLen
	aryN := mrb.aryLen
	hashN := mrb.hashLen
	if n <= 1 && objN <= 1 && strN <= 1 && aryN <= 1 && hashN <= 1 {
		return
	}
	mrb.gcMajor++
	mrb.strSpans, mrb.aryRooms = [4]strSpan{}, [4]aryRoom{} // they keep buffers alive
	defer mrb.gcTimed(time.Now())
	words := (n + 63) / 64
	if cap(mrb.gcMarks) < words {
		mrb.gcMarks = make([]uint64, words)
	} else {
		mrb.gcMarks = mrb.gcMarks[:words]
		clear(mrb.gcMarks)
	}
	objWords := (int(objN) + 63) / 64
	if cap(mrb.objGCMarks) < objWords {
		mrb.objGCMarks = make([]uint64, objWords)
	} else {
		mrb.objGCMarks = mrb.objGCMarks[:objWords]
		clear(mrb.objGCMarks)
	}
	strWords := (int(strN) + 63) / 64
	if cap(mrb.strGCMarks) < strWords {
		mrb.strGCMarks = make([]uint64, strWords)
	} else {
		mrb.strGCMarks = mrb.strGCMarks[:strWords]
		clear(mrb.strGCMarks)
	}
	aryWords := (int(aryN) + 63) / 64
	if cap(mrb.aryGCMarks) < aryWords {
		mrb.aryGCMarks = make([]uint64, aryWords)
	} else {
		mrb.aryGCMarks = mrb.aryGCMarks[:aryWords]
		clear(mrb.aryGCMarks)
	}
	hashWords := (int(hashN) + 63) / 64
	if cap(mrb.hashGCMarks) < hashWords {
		mrb.hashGCMarks = make([]uint64, hashWords)
	} else {
		mrb.hashGCMarks = mrb.hashGCMarks[:hashWords]
		clear(mrb.hashGCMarks)
	}
	gm := fullGCMarker{
		objs:       mrb.objs,
		marks:      mrb.gcMarks,
		objSlabs:   mrb.objSlabs,
		objLen:     objN,
		objMarks:   mrb.objGCMarks,
		strSlabs:   mrb.strSlabs,
		strLen:     strN,
		strMarks:   mrb.strGCMarks,
		strClassID: mrb.strClassID,
		arySlabs:   mrb.arySlabs,
		aryLen:     aryN,
		aryMarks:   mrb.aryGCMarks,
		hashSlabs:  mrb.hashSlabs,
		hashLen:    hashN,
		hashMarks:  mrb.hashGCMarks,
		gray:       mrb.gcGray[:0],
		sid:        mrb.stateID,
	}

	markContext := func(c *Context) {
		if c == nil {
			return
		}
		// Compute active stack top across all frames in c.
		top := 0
		for i := 0; i <= c.ci && i < len(c.cis); i++ {
			ci := c.cis[i]
			if ci == nil {
				continue
			}
			gm.markProc(ci.proc)
			gm.markProc(ci.blk)
			gm.markProc(ci.lazyP)
			gm.markEnv(ci.env)
			gm.markClass(ci.tc)
			gm.markVals(ci.kwbuf)
			gm.markVal(ci.svar.v)
			for _, u := range ci.using {
				gm.markClass(u)
			}
			end := ci.base + ciBidx(ci) + 2
			if ci.proc != nil && ci.proc.irep != nil {
				if r := ci.base + int(ci.proc.irep.Nregs) + 2; r > end {
					end = r
				}
			}
			if end > top {
				top = end
			}
		}
		if top > len(c.stack) {
			top = len(c.stack)
		}
		gm.markVals(c.stack[:top])
		gm.markVals(c.enumRoots)
		for _, pe := range c.freePE {
			gm.markBasic(&pe.p.RBasic)
			gm.markBasic(&pe.e.RBasic)
		}
		for _, list := range c.freeAotEnv {
			for _, env := range list {
				if env != nil {
					gm.markVals(env.R)
					gm.markVal(env.Ary)
				}
			}
		}
		for _, bp := range c.freeAotBlk {
			if bp != nil {
				gm.markBasic(&bp.p.RBasic)
			}
		}
		if c.fib != nil {
			gm.markBasic(&c.fib.RBasic)
		}
	}

	// Mark roots on MrbState.
	gm.markVal(mrb.topSelf)
	gm.markBasic(mrb.exc)
	gm.markIV(mrb.globals)
	gm.markVals(mrb.atExit)
	gm.markVals(mrb.finalizers)
	for _, v := range mrb.fstrings {
		gm.markVal(v)
	}
	for _, p := range mrb.symProcs {
		gm.markBasic(&p.RBasic)
	}
	if mrb.emptyKw != 0 {
		gm.markVal(mrb.emptyKw)
	}
	if mrb.emptyRest != 0 {
		gm.markVal(mrb.emptyRest)
	}
	gm.markVals(mrb.kwScratch)
	gm.markVals(mrb.argScratch)
	if mrb.fl.active {
		gm.markVals(mrb.fl.args)
		gm.markVal(mrb.fl.blk)
	}
	for _, b := range mrb.inspecting {
		gm.markBasic(b)
	}
	for _, c := range []*RClass{
		mrb.basicObjectClass, mrb.objectClass, mrb.moduleClass, mrb.classClass,
		mrb.procClass, mrb.bindingClass, mrb.stringClass, mrb.arrayClass,
		mrb.hashClass, mrb.rangeClass, mrb.floatClass, mrb.integerClass,
		mrb.numericClass, mrb.rationalClass, mrb.trueClass, mrb.falseClass,
		mrb.nilClass, mrb.symbolClass, mrb.kernelModule, mrb.comparableModule,
		mrb.enumerableModule, mrb.exceptionClass, mrb.standardError, mrb.runtimeError,
		mrb.argumentError, mrb.typeError, mrb.nameError, mrb.noMethodError,
		mrb.localJumpError, mrb.zeroDivError, mrb.rangeError, mrb.indexError,
		mrb.keyError, mrb.frozenError, mrb.stopIteration, mrb.fiberError,
		mrb.notImpError, mrb.scriptError, mrb.syntaxError, mrb.loadError, mrb.floatDomainError,
		mrb.mathDomainError, mrb.btLocClass,
	} {
		gm.markClass(c)
	}
	for _, c := range mrb.classmap {
		gm.markClass(c)
	}
	for c := range mrb.autoloads {
		gm.markClass(c)
	}
	for k := range mrb.constLocs {
		gm.markClass(k.cls)
	}
	gm.markVals(mrb.relitVals)
	for _, id := range mrb.gcArena {
		gm.markID(id)
	}
	for id, cnt := range mrb.gcReg {
		if cnt > 0 {
			gm.markID(id)
		}
	}
	markContext(mrb.rootC)
	if mrb.c != mrb.rootC {
		markContext(mrb.c)
	}
	for f := range mrb.fibers {
		// a suspended fiber lives only while something references it (an
		// Enumerator's @fib): an unreachable one is stopped after the sweep
		if f != nil && f.status != FiberSuspended {
			gm.markBasic(&f.RBasic)
		}
	}
	for h := range mrb.url.helpers {
		gm.markVal(h)
	}
	gm.markVals(mrb.asset.roots)
	gm.markClass(mrb.threads.stopClass)
	for _, th := range mrb.threads.live {
		if th != nil {
			gm.markVal(th.obj)
			gm.markVal(th.result)
			gm.markVals(th.start)
			if re, ok := th.err.(*RubyError); ok {
				gm.markBasic(re.exc)
			}
			if th.fiber != nil {
				gm.markBasic(&th.fiber.RBasic)
			}
			if re, ok := th.raised.(*RubyError); ok {
				gm.markBasic(re.exc)
			}
			th.stack.gcMark(gm.markVal, gm.markBasic, gm.markVals, markContext, gm.markID)
			for _, id := range th.arena {
				gm.markID(id)
			}
		}
	}
	for s := range mrb.parkedStacks {
		s.gcMark(gm.markVal, gm.markBasic, gm.markVals, markContext, gm.markID)
	}
	if aot := mrb.aot; aot != nil {
		gm.markClass(aot.breakClass)
		gm.markClass(aot.returnClass)
		gm.markVal(aot.unwindMsg)
		gm.markVals(aot.argBuf)
		if aot.topCx != nil {
			gm.markVal(aot.topCx.DefTarget)
			for cr := aot.topCx.Cref; cr != nil; cr = cr.Up {
				gm.markVal(cr.Class)
			}
		}
		for sc := aot.scope; sc != nil; sc = sc.prev {
			gm.markVal(sc.class)
		}
		for _, pt := range aot.pkgTables {
			if pt != nil {
				gm.markVals(pt.Strs)
				pt.eachIC(func(ic *AotIC) {
					gm.markClass(ic.cls)
					gm.markClass(ic.owner)
					gm.markProc(ic.m.Proc)
					if ic.ext != nil {
						if e := ic.ext.init; e != nil {
							gm.markClass(e.cls)
							gm.markClass(e.owner)
							gm.markProc(e.m.Proc)
						}
						gm.markVal(ic.ext.cc.val)
						for cr := ic.ext.cc.cref; cr != nil; cr = cr.Up {
							gm.markVal(cr.Class)
						}
						gm.markClass(ic.ext.mc.base)
						gm.markVal(ic.ext.mc.val)
					}
				})
			}
		}
		for i := range aot.mcache {
			e := &aot.mcache[i]
			gm.markClass(e.cls)
			gm.markClass(e.owner)
			gm.markProc(e.m.Proc)
		}
		for i := range aot.slots {
			gm.markClass(aot.slots[i].cls)
		}
		for i := range aot.core {
			gm.markClass(aot.core[i].cls)
		}
		for i := range aot.idx {
			gm.markClass(aot.idx[i].cls)
		}
		for i := range aot.consts {
			e := &aot.consts[i]
			gm.markVal(e.val)
			for cr := e.cref; cr != nil; cr = cr.Up {
				gm.markVal(cr.Class)
			}
		}
	}
	var reflectSeen map[uintptr]bool
	mrb.gcGen++
	if mrb.gcGen == 0 {
		mrb.gcGen = 1
	}
	gen := mrb.gcGen
	var markIrep func(ir *Irep)
	markIrep = func(ir *Irep) {
		if ir == nil {
			return
		}
		if ir.id != 0 {
			if int(ir.id) >= len(mrb.irepGCGen) {
				newLen := int(ir.id) + 1
				if cap(mrb.irepGCGen) >= newLen {
					mrb.irepGCGen = mrb.irepGCGen[:newLen]
				} else {
					grow := newLen * 2
					if grow < 256 {
						grow = 256
					}
					nb := make([]uint32, newLen, grow)
					copy(nb, mrb.irepGCGen)
					mrb.irepGCGen = nb
				}
			}
			if mrb.irepGCGen[ir.id] == gen {
				return
			}
			mrb.irepGCGen[ir.id] = gen
		}
		if cd := mrb.irepCode(ir); cd != nil {
			for i := range cd.fstr {
				gm.markVal(cd.fstr[i].v)
			}
			for i := range cd.constc {
				gm.markVal(cd.constc[i].val)
				gm.markProc(cd.constc[i].scope)
			}
			for i := range cd.sites {
				s := &cd.sites[i]
				gm.markClass(s.cls)
				gm.markClass(s.owner)
				gm.markProc(s.m.Proc)
				if s.ext != nil {
					gm.markClass(s.ext.initFor)
					gm.markClass(s.ext.initOwner)
					gm.markProc(s.ext.initM.Proc)
					for j := uint8(0); j < s.ext.picLen; j++ {
						pe := &s.ext.pic[j]
						gm.markClass(pe.cls)
						gm.markClass(pe.owner)
						gm.markProc(pe.m.Proc)
					}
				}
			}
		}
		for _, sub := range ir.Reps {
			markIrep(sub)
		}
	}

	// Drain gray stack.
	for len(gm.gray) > 0 {
		id := gm.gray[len(gm.gray)-1]
		gm.gray = gm.gray[:len(gm.gray)-1]
		if id&objSlabIDBit != 0 {
			o := mrb.objAt(id)
			if o.val == 0 {
				continue
			}
			gm.markID(o.classID)
			gm.markVals(mrb.objVals(o))
			continue
		}
		if id&strSlabIDBit != 0 {
			s := mrb.strAt(id)
			if s.val == 0 {
				continue
			}
			gm.markID(s.classID)
			if s.hasGenericIV {
				gm.markIV(mrb.basicIV(&s.RBasic))
			}
			continue
		}
		if id&arySlabIDBit != 0 {
			a := mrb.aryAt(id)
			if a.val == 0 {
				continue
			}
			gm.markID(a.classID)
			if a.hasGenericIV {
				gm.markIV(mrb.basicIV(&a.RBasic))
			}
			gm.markVals(mrb.arySlice(a))
			continue
		}
		if id&hashSlabIDBit != 0 {
			h := mrb.hashAt(id)
			if h.val == 0 {
				continue
			}
			gm.markID(h.classID)
			if h.hasGenericIV {
				gm.markIV(mrb.basicIV(&h.RBasic))
			}
			ents := mrb.hashEntries(h)
			for i := range ents {
				gm.markVal(ents[i].k)
				gm.markVal(ents[i].v)
			}
			gm.markVal(h.ifnone)
			if h.defProcID != 0 {
				gm.markID(h.defProcID)
			}
			continue
		}
		b := gm.objs[id]
		if b == nil {
			continue
		}
		gm.markID(b.classID)
		gm.markIV(mrb.basicIV(b))
		switch b.tt {
		case MrbTTClass, MrbTTModule, MrbTTSClass, MrbTTIClass:
			c := (*RClass)(unsafe.Pointer(b))
			gm.markClass(c.super)
			gm.markVal(c.attached)
			gm.markClass(c.refinedTarget)
			for k, v := range c.refinements {
				gm.markClass(k)
				gm.markClass(v)
			}
			if c.mt != nil {
				c.mt.each(func(_ MrbSym, m Method) {
					gm.markProc(m.Proc)
				})
			}
			for i := 0; i < int(c.resolvedInlineLen); i++ {
				rm := c.resolvedInline[i].r
				gm.markProc(rm.m.Proc)
				gm.markClass(rm.owner)
			}
			for _, rm := range c.resolved {
				gm.markProc(rm.m.Proc)
				gm.markClass(rm.owner)
			}
		case MrbTTProc:
			p := (*RProc)(unsafe.Pointer(b))
			gm.markProc(p.upper)
			gm.markEnv(p.env)
			gm.markClass(p.tc)
			if p.curry != nil {
				gm.markProc(p.curry.orig)
				gm.markVals(p.curry.given)
			}
			for _, r := range p.refinements {
				gm.markClass(r)
			}
			if p.aot != nil {
				gm.markVal(p.aot.self)
				if p.aot.cx != nil {
					gm.markVal(p.aot.cx.DefTarget)
					for cr := p.aot.cx.Cref; cr != nil; cr = cr.Up {
						gm.markVal(cr.Class)
					}
				}
				for env := p.aot.env; env != nil; env = env.Up {
					gm.markVals(env.R)
					gm.markVal(env.Ary)
					for _, bp := range env.blocks {
						if bp != nil {
							gm.markBasic(&bp.p.RBasic)
						}
					}
				}
			}
			markIrep(p.irep)
		case MrbTTEnv:
			e := (*REnv)(unsafe.Pointer(b))
			gm.markVals(e.heap)
			gm.markClass(e.tc)
			if e.pe != nil {
				gm.markBasic(&e.pe.p.RBasic)
			}
		case MrbTTRange:
			r := (*RRange)(unsafe.Pointer(b))
			gm.markVal(r.beg)
			gm.markVal(r.end)
		case MrbTTException:
			e := (*RException)(unsafe.Pointer(b))
			gm.markVal(e.mesg)
			gm.markVal(e.backtrace)
			gm.markVal(e.locations)
			gm.markVal(e.throwTag)
			gm.markVal(e.throwVal)
		case MrbTTBreak:
			br := (*RBreak)(unsafe.Pointer(b))
			gm.markVal(br.val)
		case MrbTTFiber:
			f := (*RFiber)(unsafe.Pointer(b))
			gm.markProc(f.body)
			gm.markVal(f.storage)
			gm.markVal(f.threadLocals)
			markContext(f.cxt)
			if f.parked != nil {
				f.parked.gcMark(gm.markVal, gm.markBasic, gm.markVals, markContext, gm.markID)
			}
		case MrbTTCData:
			d := (*RData)(unsafe.Pointer(b))
			if _, ok := d.Data.(GCLeaf); ok {
				// no Values
			} else if m, ok := d.Data.(gcMarker); ok {
				m.gcMark(gm.markVal)
			} else if m, ok := d.Data.(GCMarker); ok {
				m.GCMark(gm.markVal)
			} else if d.Data != nil {
				if plan := getReflectPlan(reflect.TypeOf(d.Data)); plan.hasValue {
					if reflectSeen == nil {
						reflectSeen = make(map[uintptr]bool)
					}
					markReflectWithPlan(reflect.ValueOf(d.Data), plan, gm.markVal, reflectSeen)
				}
			}
		}
	}

	mrb.gcGray = gm.gray[:0]

	// Suspended fibers nothing references any more: their goroutines are
	// stopped after the sweep (stopDeadFibers), as MRI frees such a fiber.
	var deadFibers []*RFiber
	for f := range mrb.fibers {
		if f == nil || f.status != FiberSuspended {
			continue
		}
		if id := uint32(f.val >> 8); int(id) < n && mrb.gcMarks[id>>6]&(uint64(1)<<(id&63)) == 0 {
			deadFibers = append(deadFibers, f)
			delete(mrb.fibers, f)
		}
	}
	if len(deadFibers) > 0 {
		defer mrb.stopDeadFibers(deadFibers)
	}

	// Drop weakFstrings entries whose RString was not marked, before sweeping
	// frees and reuses their handle IDs.
	for k, v := range mrb.weakFstrings {
		if v == 0 {
			delete(mrb.weakFstrings, k)
			continue
		}
		id := uint32(v >> 8)
		if id&strSlabIDBit != 0 {
			slot := id &^ strSlabIDBit
			if slot >= strN || mrb.strGCMarks[slot>>6]&(uint64(1)<<(slot&63)) == 0 {
				delete(mrb.weakFstrings, k)
			}
			continue
		}
		if int(id) >= n || mrb.gcMarks[id>>6]&(uint64(1)<<(id&63)) == 0 {
			delete(mrb.weakFstrings, k)
		}
	}

	if len(mrb.weakTables) > 0 {
		mrb.sweepWeakTables(func(v Value) bool {
			if v == 0 || v&7 != 0 || uint16(v>>52) != gm.sid {
				return false
			}
			id := uint32(v >> 8)
			if id&objSlabIDBit != 0 {
				slot := id &^ objSlabIDBit
				return slot >= objN || mrb.objGCMarks[slot>>6]&(uint64(1)<<(slot&63)) == 0
			}
			if id&strSlabIDBit != 0 {
				slot := id &^ strSlabIDBit
				return slot >= strN || mrb.strGCMarks[slot>>6]&(uint64(1)<<(slot&63)) == 0
			}
			if id&arySlabIDBit != 0 {
				slot := id &^ arySlabIDBit
				return slot >= aryN || mrb.aryGCMarks[slot>>6]&(uint64(1)<<(slot&63)) == 0
			}
			if id&hashSlabIDBit != 0 {
				slot := id &^ hashSlabIDBit
				return slot >= hashN || mrb.hashGCMarks[slot>>6]&(uint64(1)<<(slot&63)) == 0
			}
			return int(id) >= n || mrb.gcMarks[id>>6]&(uint64(1)<<(id&63)) == 0
		}, false)
	}

	// Sweep unmarked slots, shrink over-allocated live arrays, and compact trailing free slots.
	mrb.pendingFreePE = mrb.pendingFreePE[:0]
	lastLive := uint32(0)
	objs := mrb.objs
	marks := mrb.gcMarks
	for id := uint32(1); id < uint32(n); id++ {
		b := objs[id]
		if b == nil {
			continue
		}
		if marks[id>>6]&(uint64(1)<<(id&63)) == 0 {
			if b.hasID {
				mrb.forgetObjectID(b)
			}
			if b.hasGenericIV {
				delete(mrb.genericIVs, id)
			}
			mrb.recycleNurseryObj(b, 0, uint32(n))
			objs[id] = nil
			mrb.gcLive--
		} else {
			lastLive = id
		}
	}
	if len(mrb.pendingFreePE) > 0 {
		for _, pe := range mrb.pendingFreePE {
			*pe = procEnv{}
			mrb.freePE = append(mrb.freePE, pe)
		}
		clear(mrb.pendingFreePE)
		mrb.pendingFreePE = mrb.pendingFreePE[:0]
	}
	newLen := int(lastLive) + 1
	if cap(mrb.objs) > 65536 && newLen < cap(mrb.objs)/2 {
		nb := make([]*RBasic, newLen)
		copy(nb, mrb.objs[:newLen])
		mrb.objs = nb
	} else {
		mrb.objs = mrb.objs[:newLen]
	}
	stateObjs[mrb.stateID] = mrb.objs
	// Sweep unmarked RObject slab slots and compact trailing empty slabs.
	lastLiveObj := uint32(0)
	objMarks := mrb.objGCMarks
	for slot := uint32(1); slot < objN; slot++ {
		slab := mrb.objSlabs[slot>>objSlabShift]
		if slab == mrb.noObjSlab {
			slot |= objSlabMask // to the next slab
			continue
		}
		o := &slab[slot&objSlabMask]
		if o.val == 0 {
			continue
		}
		if objMarks[slot>>6]&(uint64(1)<<(slot&63)) == 0 {
			if o.hasID {
				mrb.forgetObjectID(&o.RBasic)
			}
			if o.extIdx != 0 {
				mrb.freeObjIVExt(o.extIdx)
			}
			*o = RObject{}
			mrb.gcLive--
		} else {
			lastLiveObj = slot
		}
	}
	newObjLen := lastLiveObj + 1
	newSlabs := (int(newObjLen) + objSlabMask) >> objSlabShift
	if newSlabs < 1 {
		newSlabs = 1
	}
	if newSlabs < len(mrb.objSlabs) {
		mrb.releaseObjSlabs(newSlabs)
	}
	mrb.objLen = newObjLen
	stateObjSlabs[mrb.stateID] = mrb.objSlabs

	// Sweep unmarked RString slab slots and compact trailing empty slabs.
	lastLiveStr := uint32(0)
	strMarks := mrb.strGCMarks
	for slot := uint32(1); slot < strN; slot++ {
		slab := mrb.strSlabs[slot>>strSlabShift]
		if slab == mrb.noStrSlab {
			slot |= strSlabMask // to the next slab
			continue
		}
		s := &slab[slot&strSlabMask]
		if s.val == 0 {
			continue
		}
		if strMarks[slot>>6]&(uint64(1)<<(slot&63)) == 0 {
			if s.hasID {
				mrb.forgetObjectID(&s.RBasic)
			}
			if s.hasGenericIV {
				delete(mrb.genericIVs, slot|strSlabIDBit)
			}
			if s.bufIdx != 0 {
				mrb.freeStrBuf(s.bufIdx, !s.frozen && s.flags&strFlagShared == 0)
			}
			*s = RString{}
			mrb.gcLive--
		} else {
			lastLiveStr = slot
		}
	}
	newStrLen := lastLiveStr + 1
	newStrSlabs := (int(newStrLen) + strSlabMask) >> strSlabShift
	if newStrSlabs < 1 {
		newStrSlabs = 1
	}
	if newStrSlabs < len(mrb.strSlabs) {
		mrb.releaseStrSlabs(newStrSlabs)
	}
	mrb.strLen = newStrLen
	stateStrSlabs[mrb.stateID] = mrb.strSlabs

	if len(mrb.strBufs) > 4096 {
		lastBuf := len(mrb.strBufs) - 1
		for lastBuf > 0 && mrb.strBufs[lastBuf] == nil {
			lastBuf--
		}
		if lastBuf+1 < len(mrb.strBufs) {
			mrb.strBufs = mrb.strBufs[:lastBuf+1]
			stateStrBufs[mrb.stateID] = mrb.strBufs
			mrb.strBufFree = mrb.strBufFree[:0]
			for i := 1; i <= lastBuf; i++ {
				if mrb.strBufs[i] == nil {
					mrb.strBufFree = append(mrb.strBufFree, uint32(i))
				}
			}
		}
	}

	// Sweep unmarked RArray slab slots, shrink over-allocated live arrays, and compact trailing empty slabs.
	lastLiveAry := uint32(0)
	aryMarks := mrb.aryGCMarks
	for slot := uint32(1); slot < aryN; slot++ {
		slab := mrb.arySlabs[slot>>arySlabShift]
		if slab == mrb.noArySlab {
			slot |= arySlabMask // to the next slab
			continue
		}
		a := &slab[slot&arySlabMask]
		if a.val == 0 {
			continue
		}
		if aryMarks[slot>>6]&(uint64(1)<<(slot&63)) == 0 {
			if a.hasID {
				mrb.forgetObjectID(&a.RBasic)
			}
			if a.hasGenericIV {
				delete(mrb.genericIVs, slot|arySlabIDBit)
			}
			if a.bufIdx != 0 {
				mrb.recycleAryBuf(a.bufIdx)
			}
			*a = RArray{}
			mrb.gcLive--
		} else {
			lastLiveAry = slot
			if a.bufIdx != 0 {
				buf := mrb.aryBufs[a.bufIdx]
				if len(buf) == 0 {
					mrb.freeAryBufSlot(a.bufIdx)
					a.bufIdx = 0
				} else if cap(buf) >= 16 && cap(buf) > 2*len(buf) {
					nb := make([]Value, len(buf))
					copy(nb, buf)
					mrb.aryBufs[a.bufIdx] = nb
				}
			}
		}
	}
	newAryLen := lastLiveAry + 1
	newArySlabs := (int(newAryLen) + arySlabMask) >> arySlabShift
	if newArySlabs < 1 {
		newArySlabs = 1
	}
	if newArySlabs < len(mrb.arySlabs) {
		mrb.releaseArySlabs(newArySlabs)
	}
	mrb.aryLen = newAryLen
	stateArySlabs[mrb.stateID] = mrb.arySlabs

	if len(mrb.aryBufs) > 4096 {
		lastBuf := len(mrb.aryBufs) - 1
		for lastBuf > 0 && mrb.aryBufs[lastBuf] == nil {
			lastBuf--
		}
		if lastBuf+1 < len(mrb.aryBufs) {
			mrb.aryBufs = mrb.aryBufs[:lastBuf+1]
			stateAryBufs[mrb.stateID] = mrb.aryBufs
			mrb.aryBufFree = mrb.aryBufFree[:0]
			for i := 1; i <= lastBuf; i++ {
				if mrb.aryBufs[i] == nil {
					mrb.aryBufFree = append(mrb.aryBufFree, uint32(i))
				}
			}
		}
	}

	// Sweep unmarked RHash slab slots and compact trailing empty slabs.
	lastLiveHash := uint32(0)
	hashMarks := mrb.hashGCMarks
	for slot := uint32(1); slot < hashN; slot++ {
		slab := mrb.hashSlabs[slot>>hashSlabShift]
		if slab == mrb.noHashSlab {
			slot |= hashSlabMask // to the next slab
			continue
		}
		h := &slab[slot&hashSlabMask]
		if h.val == 0 {
			continue
		}
		if hashMarks[slot>>6]&(uint64(1)<<(slot&63)) == 0 {
			if h.hasID {
				mrb.forgetObjectID(&h.RBasic)
			}
			if h.hasGenericIV {
				delete(mrb.genericIVs, slot|hashSlabIDBit)
			}
			if h.entsIdx != 0 {
				mrb.freeHashEntsAndRecycle(h.entsIdx)
			}
			if h.ixIdx != 0 {
				mrb.freeHashIxAndRecycle(h.ixIdx)
			}
			*h = RHash{}
			mrb.gcLive--
		} else {
			lastLiveHash = slot
		}
	}
	newHashLen := lastLiveHash + 1
	newHashSlabs := (int(newHashLen) + hashSlabMask) >> hashSlabShift
	if newHashSlabs < 1 {
		newHashSlabs = 1
	}
	if newHashSlabs < len(mrb.hashSlabs) {
		mrb.releaseHashSlabs(newHashSlabs)
	}
	mrb.hashLen = newHashLen
	stateHashSlabs[mrb.stateID] = mrb.hashSlabs

	if len(mrb.hashEnts) > 4096 {
		lastE := len(mrb.hashEnts) - 1
		for lastE > 0 && mrb.hashEnts[lastE] == nil {
			lastE--
		}
		if lastE+1 < len(mrb.hashEnts) {
			mrb.hashEnts = mrb.hashEnts[:lastE+1]
			stateHashEnts[mrb.stateID] = mrb.hashEnts
			mrb.hashEntsFree = mrb.hashEntsFree[:0]
			for i := 1; i <= lastE; i++ {
				if mrb.hashEnts[i] == nil {
					mrb.hashEntsFree = append(mrb.hashEntsFree, uint32(i))
				}
			}
		}
	}
	if len(mrb.hashIxs) > 4096 {
		lastIx := len(mrb.hashIxs) - 1
		for lastIx > 0 && mrb.hashIxs[lastIx] == nil {
			lastIx--
		}
		if lastIx+1 < len(mrb.hashIxs) {
			mrb.hashIxs = mrb.hashIxs[:lastIx+1]
			stateHashIxs[mrb.stateID] = mrb.hashIxs
			mrb.hashIxsFree = mrb.hashIxsFree[:0]
			for i := 1; i <= lastIx; i++ {
				if mrb.hashIxs[i] == nil {
					mrb.hashIxsFree = append(mrb.hashIxsFree, uint32(i))
				}
			}
		}
	}

	if mrb.nurseryStart != 0 {
		// Nursery allocations use nurseryFree. Reset the watermark after compaction.
		mrb.dropEmptySlabs()
		mrb.resetNurseryState()
	} else {
		mrb.gcFree = shrinkFreeList(mrb.gcFree[:0])
		for id := uint32(1); id <= lastLive; id++ {
			if mrb.objs[id] == nil {
				mrb.gcFree = append(mrb.gcFree, id)
			}
		}
		mrb.gcFree = shrinkFreeList(mrb.gcFree)
		mrb.objFree = mrb.objFree[:0]
		for slot := uint32(1); slot <= lastLiveObj; slot++ {
			if mrb.objSlabs[slot>>objSlabShift][slot&objSlabMask].val == 0 {
				mrb.objFree = append(mrb.objFree, slot)
			}
		}
		mrb.objFree = shrinkFreeList(mrb.objFree)
		mrb.strFree = mrb.strFree[:0]
		for slot := uint32(1); slot <= lastLiveStr; slot++ {
			if mrb.strSlabs[slot>>strSlabShift][slot&strSlabMask].val == 0 {
				mrb.strFree = append(mrb.strFree, slot)
			}
		}
		mrb.strFree = shrinkFreeList(mrb.strFree)
		mrb.aryFree = mrb.aryFree[:0]
		for slot := uint32(1); slot <= lastLiveAry; slot++ {
			if mrb.arySlabs[slot>>arySlabShift][slot&arySlabMask].val == 0 {
				mrb.aryFree = append(mrb.aryFree, slot)
			}
		}
		mrb.aryFree = shrinkFreeList(mrb.aryFree)
		mrb.hashFree = mrb.hashFree[:0]
		for slot := uint32(1); slot <= lastLiveHash; slot++ {
			if mrb.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask].val == 0 {
				mrb.hashFree = append(mrb.hashFree, slot)
			}
		}
		mrb.hashFree = shrinkFreeList(mrb.hashFree)
	}
	mrb.gcAllocSinceGC = 0
	mrb.intr.And(^uint32(intrGC))
	if thr := mrb.gcLive; thr > 131072 {
		mrb.gcThreshold = thr
	} else {
		mrb.gcThreshold = 131072
	}
}

const maxFreeSlabs = 256

func shrinkFreeList(s []uint32) []uint32 {
	if cap(s) > 131072 && len(s) < cap(s)/4 {
		nf := make([]uint32, len(s), max(len(s), 65536))
		copy(nf, s)
		return nf
	}
	return s
}

func (mrb *MrbState) dropFreePools() {
	if len(mrb.freeObjSlabs) > 0 {
		clear(mrb.freeObjSlabs)
		mrb.freeObjSlabs = mrb.freeObjSlabs[:0]
	}
	if len(mrb.freeStrSlabs) > 0 {
		clear(mrb.freeStrSlabs)
		mrb.freeStrSlabs = mrb.freeStrSlabs[:0]
	}
	if len(mrb.freeArySlabs) > 0 {
		clear(mrb.freeArySlabs)
		mrb.freeArySlabs = mrb.freeArySlabs[:0]
	}
	if len(mrb.freeHashSlabs) > 0 {
		clear(mrb.freeHashSlabs)
		mrb.freeHashSlabs = mrb.freeHashSlabs[:0]
	}
	if len(mrb.freeStrHashIx) > 0 {
		clear(mrb.freeStrHashIx)
		mrb.freeStrHashIx = mrb.freeStrHashIx[:0]
	}
	if len(mrb.freeNumHashIx) > 0 {
		clear(mrb.freeNumHashIx)
		mrb.freeNumHashIx = mrb.freeNumHashIx[:0]
	}
	if len(mrb.freeStrBufs) > 0 {
		clear(mrb.freeStrBufs)
		mrb.freeStrBufs = mrb.freeStrBufs[:0]
	}
	if len(mrb.freeAryBufs) > 0 {
		clear(mrb.freeAryBufs)
		mrb.freeAryBufs = mrb.freeAryBufs[:0]
	}
	for i := range mrb.freeEnts {
		clear(mrb.freeEnts[i])
		mrb.freeEnts[i] = mrb.freeEnts[i][:0]
	}
	if len(mrb.freeProcs) > 0 {
		clear(mrb.freeProcs)
		mrb.freeProcs = mrb.freeProcs[:0]
	}
	if len(mrb.freeEnvs) > 0 {
		clear(mrb.freeEnvs)
		mrb.freeEnvs = mrb.freeEnvs[:0]
	}
	if len(mrb.freePE) > 0 {
		clear(mrb.freePE)
		mrb.freePE = mrb.freePE[:0]
	}
	if len(mrb.pendingFreePE) > 0 {
		clear(mrb.pendingFreePE)
		mrb.pendingFreePE = mrb.pendingFreePE[:0]
	}
	if len(mrb.argScratch) == 0 && cap(mrb.argScratch) > 1024 {
		mrb.argScratch = nil
	}
}

type reflectTypePlan struct {
	hasValue   bool
	isValue    bool
	kind       reflect.Kind
	elemPlan   *reflectTypePlan
	keyPlan    *reflectTypePlan
	fields     []int
	fieldPlans []*reflectTypePlan
}

var (
	valueReflectType    = reflect.TypeOf(Value(0))
	mrbStateReflectType = reflect.TypeOf((*MrbState)(nil))
	contextReflectType  = reflect.TypeOf((*Context)(nil))
	irepReflectType     = reflect.TypeOf((*Irep)(nil))
	rclassReflectType   = reflect.TypeOf((*RClass)(nil))
	rprocReflectType    = reflect.TypeOf((*RProc)(nil))
	rbasicReflectType   = reflect.TypeOf((*RBasic)(nil))
	reflectPlanCache    sync.Map // reflect.Type -> *reflectTypePlan
	reflectPlanMu       sync.Mutex
	reflectPlanEmpty    = &reflectTypePlan{}
)

func getReflectPlan(t reflect.Type) *reflectTypePlan {
	if t == nil {
		return reflectPlanEmpty
	}
	if v, ok := reflectPlanCache.Load(t); ok {
		return v.(*reflectTypePlan)
	}
	reflectPlanMu.Lock()
	defer reflectPlanMu.Unlock()
	if v, ok := reflectPlanCache.Load(t); ok {
		return v.(*reflectTypePlan)
	}
	building := make(map[reflect.Type]*reflectTypePlan)
	plan := buildReflectPlan(t, building)
	for bt, bp := range building {
		reflectPlanCache.Store(bt, bp)
	}
	return plan
}

func buildReflectPlan(t reflect.Type, building map[reflect.Type]*reflectTypePlan) *reflectTypePlan {
	if t == nil {
		return reflectPlanEmpty
	}
	if v, ok := reflectPlanCache.Load(t); ok {
		return v.(*reflectTypePlan)
	}
	if p, ok := building[t]; ok {
		return p
	}
	if t == mrbStateReflectType || t == contextReflectType || t == irepReflectType ||
		t == rclassReflectType || t == rprocReflectType || t == rbasicReflectType {
		p := &reflectTypePlan{kind: t.Kind()}
		building[t] = p
		return p
	}
	if t == valueReflectType {
		p := &reflectTypePlan{hasValue: true, isValue: true, kind: t.Kind()}
		building[t] = p
		return p
	}
	has := computeTypeHasValue(t, make(map[reflect.Type]bool))
	p := &reflectTypePlan{hasValue: has, kind: t.Kind()}
	building[t] = p
	if !has {
		return p
	}
	switch t.Kind() {
	case reflect.Ptr, reflect.Slice, reflect.Array:
		p.elemPlan = buildReflectPlan(t.Elem(), building)
	case reflect.Map:
		p.keyPlan = buildReflectPlan(t.Key(), building)
		p.elemPlan = buildReflectPlan(t.Elem(), building)
	case reflect.Struct:
		nf := t.NumField()
		for i := 0; i < nf; i++ {
			fp := buildReflectPlan(t.Field(i).Type, building)
			if fp.hasValue {
				p.fields = append(p.fields, i)
				p.fieldPlans = append(p.fieldPlans, fp)
			}
		}
	}
	return p
}

func computeTypeHasValue(t reflect.Type, seen map[reflect.Type]bool) bool {
	if t == valueReflectType {
		return true
	}
	if t == mrbStateReflectType || t == contextReflectType || t == irepReflectType ||
		t == rclassReflectType || t == rprocReflectType || t == rbasicReflectType {
		return false
	}
	switch t.Kind() {
	case reflect.Interface:
		return true
	case reflect.Ptr, reflect.Slice, reflect.Array:
		if seen[t] {
			return false
		}
		seen[t] = true
		return computeTypeHasValue(t.Elem(), seen)
	case reflect.Map:
		if seen[t] {
			return false
		}
		seen[t] = true
		return computeTypeHasValue(t.Key(), seen) || computeTypeHasValue(t.Elem(), seen)
	case reflect.Struct:
		if seen[t] {
			return false
		}
		seen[t] = true
		for i := 0; i < t.NumField(); i++ {
			if computeTypeHasValue(t.Field(i).Type, seen) {
				return true
			}
		}
	}
	return false
}

func markReflectWithPlan(rv reflect.Value, plan *reflectTypePlan, mark func(Value), seen map[uintptr]bool) {
	if !rv.IsValid() || !plan.hasValue {
		return
	}
	if plan.isValue {
		mark(Value(rv.Uint()))
		return
	}
	switch plan.kind {
	case reflect.Interface:
		if !rv.IsNil() {
			el := rv.Elem()
			if ep := getReflectPlan(el.Type()); ep.hasValue {
				markReflectWithPlan(el, ep, mark, seen)
			}
		}
	case reflect.Ptr:
		if rv.IsNil() {
			return
		}
		ptr := rv.Pointer()
		if seen[ptr] {
			return
		}
		seen[ptr] = true
		if plan.elemPlan.hasValue {
			markReflectWithPlan(rv.Elem(), plan.elemPlan, mark, seen)
		}
	case reflect.Slice, reflect.Array:
		if plan.kind == reflect.Slice && rv.IsNil() {
			return
		}
		if !plan.elemPlan.hasValue {
			return
		}
		n := rv.Len()
		for i := 0; i < n; i++ {
			markReflectWithPlan(rv.Index(i), plan.elemPlan, mark, seen)
		}
	case reflect.Map:
		if rv.IsNil() {
			return
		}
		ptr := rv.Pointer()
		if seen[ptr] {
			return
		}
		seen[ptr] = true
		hasK, hasV := plan.keyPlan.hasValue, plan.elemPlan.hasValue
		if !hasK && !hasV {
			return
		}
		iter := rv.MapRange()
		for iter.Next() {
			if hasK {
				markReflectWithPlan(iter.Key(), plan.keyPlan, mark, seen)
			}
			if hasV {
				markReflectWithPlan(iter.Value(), plan.elemPlan, mark, seen)
			}
		}
	case reflect.Struct:
		for idx, fi := range plan.fields {
			markReflectWithPlan(rv.Field(fi), plan.fieldPlans[idx], mark, seen)
		}
	}
}
