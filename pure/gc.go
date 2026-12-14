// Per-state object handle table and mark-and-sweep GC for 8-byte Values.

package pure

import (
	"math"
	"math/big"
	"reflect"
	"runtime"
	"sync"
	"unsafe"
)

const maxStates = 4096

var (
	stateObjs [maxStates][]*RBasic
	stateMu   sync.Mutex
	stateFree []uint16
	stateNext uint16 = 1

	globalMu     sync.Mutex
	globalObjs   = []*RBasic{nil} // id 0 unused
	globalFloats map[uint64]Value
	globalBigs   map[int64]Value
)

func globalObj(id uint32) *RBasic {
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
	mrb.objs = make([]*RBasic, 1, 256) // slot 0 unused
	stateObjs[sid] = mrb.objs
	mrb.gcArena = make([]uint32, 0, 4096)
	mrb.gcThreshold = 131072
}

func (mrb *MrbState) closeHeap() {
	if mrb.stateID == 0 {
		return
	}
	sid := mrb.stateID
	if mrb.errToken == nil {
		stateMu.Lock()
		stateObjs[sid] = nil
		stateFree = append(stateFree, sid)
		stateMu.Unlock()
		mrb.objs = nil
	} else {
		runtime.AddCleanup(mrb.errToken, func(id uint16) {
			stateMu.Lock()
			stateObjs[id] = nil
			stateFree = append(stateFree, id)
			stateMu.Unlock()
		}, sid)
		mrb.errToken = nil
	}
	mrb.stateID = 0
	mrb.gcFree = nil
	mrb.gcArena = nil
	mrb.gcReg = nil
	mrb.gcMarks = nil
	mrb.gcGray = nil
	mrb.nurseryBase = 0
	mrb.nurseryStart = 0
	mrb.nurseryFree = nil
	mrb.nurseryWeakFstrings = nil
	mrb.oldDataMarker = nil
	mrb.oldDataReflect = nil
	mrb.gcReflectSeen = nil
	mrb.remembered = nil
	mrb.rememberedSet = nil
	mrb.nurseryPinned = nil
	mrb.freeStrs = nil
	mrb.freeArys = nil
	mrb.freeHashes = nil
	mrb.freeProcs = nil
	mrb.freeEnvs = nil
	mrb.freeObjs = nil
}

func (mrb *MrbState) registerObj(b *RBasic) Value {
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
	return v
}

// objOwnsSlot reports whether b is still the object its id names (a freed
// object's id may have gone to another one).
func (mrb *MrbState) objOwnsSlot(b *RBasic) bool {
	if b.val == 0 || uint16(b.val>>52) != mrb.stateID {
		return false
	}
	id := uint32(b.val >> 8)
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

// FullGC runs a mark-and-sweep collection over mrb's handle table.
func (mrb *MrbState) FullGC() {
	n := len(mrb.objs)
	if n <= 1 {
		return
	}
	words := (n + 63) / 64
	if cap(mrb.gcMarks) < words {
		mrb.gcMarks = make([]uint64, words)
	} else {
		mrb.gcMarks = mrb.gcMarks[:words]
		clear(mrb.gcMarks)
	}
	gray := mrb.gcGray[:0]
	sid := mrb.stateID

	markID := func(id uint32) {
		if id == 0 || int(id) >= n || mrb.objs[id] == nil {
			return
		}
		w, bit := id>>6, uint64(1)<<(id&63)
		if mrb.gcMarks[w]&bit == 0 {
			mrb.gcMarks[w] |= bit
			gray = append(gray, id)
		}
	}
	markVal := func(v Value) {
		if v != 0 && v&7 == 0 && uint16(v>>52) == sid {
			markID(uint32(v >> 8))
		}
	}
	markBasic := func(b *RBasic) {
		if b != nil {
			markVal(b.val)
		}
	}
	markClass := func(c *RClass) {
		if c != nil {
			markVal(c.val)
		}
	}
	markProc := func(p *RProc) {
		if p != nil {
			markVal(p.val)
		}
	}
	markEnv := func(e *REnv) {
		if e != nil {
			markVal(e.val)
		}
	}
	markVals := func(vs []Value) {
		for _, v := range vs {
			markVal(v)
		}
	}
	markIV := func(t *ivTable) {
		if t != nil {
			markVals(t.vals)
		}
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
			markProc(ci.proc)
			markProc(ci.blk)
			markProc(ci.lazyP)
			markEnv(ci.env)
			markClass(ci.tc)
			markVals(ci.kwbuf)
			markVal(ci.svar.v)
			for _, u := range ci.using {
				markClass(u)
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
		markVals(c.stack[:top])
		markVals(c.enumRoots)
		for _, pe := range c.freePE {
			markBasic(&pe.p.RBasic)
			markBasic(&pe.e.RBasic)
		}
		for _, list := range c.freeAotEnv {
			for _, env := range list {
				if env != nil {
					markVals(env.R)
					markVal(env.Ary)
				}
			}
		}
		for _, bp := range c.freeAotBlk {
			if bp != nil {
				markBasic(&bp.p.RBasic)
			}
		}
		if c.fib != nil {
			markBasic(&c.fib.RBasic)
		}
	}

	// Mark roots on MrbState.
	markVal(mrb.topSelf)
	markBasic(mrb.exc)
	markIV(&mrb.globals)
	markVals(mrb.atExit)
	markVals(mrb.finalizers)
	for _, v := range mrb.fstrings {
		markVal(v)
	}
	markVals(mrb.kwScratch)
	if mrb.fl.active {
		markVals(mrb.fl.args)
	}
	for _, b := range mrb.inspecting {
		markBasic(b)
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
		mrb.notImpError, mrb.scriptError, mrb.loadError, mrb.floatDomainError,
		mrb.mathDomainError,
	} {
		markClass(c)
	}
	for _, c := range mrb.classmap {
		markClass(c)
	}
	for c := range mrb.autoloads {
		markClass(c)
	}
	for c := range mrb.constLocs {
		markClass(c)
	}
	markVals(mrb.relitVals)
	for _, id := range mrb.gcArena {
		markID(id)
	}
	for id, cnt := range mrb.gcReg {
		if cnt > 0 {
			markID(id)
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
			markBasic(&f.RBasic)
		}
	}
	markClass(mrb.threads.stopClass)
	for _, th := range mrb.threads.live {
		if th != nil {
			markVal(th.obj)
			markVal(th.result)
			if re, ok := th.err.(*RubyError); ok {
				markBasic(re.exc)
			}
			if th.fiber != nil {
				markBasic(&th.fiber.RBasic)
			}
			if re, ok := th.raised.(*RubyError); ok {
				markBasic(re.exc)
			}
			th.stack.gcMark(markVal, markBasic, markVals, markContext, markID)
			for _, id := range th.arena {
				markID(id)
			}
		}
	}
	for s := range mrb.parkedStacks {
		s.gcMark(markVal, markBasic, markVals, markContext, markID)
	}
	if aot := mrb.aot; aot != nil {
		markClass(aot.breakClass)
		markClass(aot.returnClass)
		markVals(aot.argBuf)
		markVals(aot.keywordPairs[:aot.keywordPairCount])
		if aot.topCx != nil {
			markVal(aot.topCx.DefTarget)
			for cr := aot.topCx.Cref; cr != nil; cr = cr.Up {
				markVal(cr.Class)
			}
		}
		for sc := aot.scope; sc != nil; sc = sc.prev {
			markVal(sc.class)
		}
		for _, pt := range aot.pkgTables {
			if pt != nil {
				markVals(pt.Strs)
				for i := range pt.ICs {
					ic := &pt.ICs[i]
					markClass(ic.cls)
					markClass(ic.owner)
					markProc(ic.m.Proc)
					if ic.ext != nil {
						markClass(ic.ext.init.cls)
						markClass(ic.ext.init.owner)
						markProc(ic.ext.init.m.Proc)
						markVal(ic.ext.cc.val)
						for cr := ic.ext.cc.cref; cr != nil; cr = cr.Up {
							markVal(cr.Class)
						}
					}
				}
			}
		}
		for i := range aot.mcache {
			e := &aot.mcache[i]
			markClass(e.cls)
			markClass(e.owner)
			markProc(e.m.Proc)
		}
		for i := range aot.slots {
			markClass(aot.slots[i].cls)
		}
		for i := range aot.core {
			markClass(aot.core[i].cls)
		}
		for i := range aot.idx {
			markClass(aot.idx[i].cls)
		}
		for i := range aot.consts {
			e := &aot.consts[i]
			markVal(e.val)
			for cr := e.cref; cr != nil; cr = cr.Up {
				markVal(cr.Class)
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
				markVal(cd.fstr[i].v)
			}
			for i := range cd.constc {
				markVal(cd.constc[i].val)
				markProc(cd.constc[i].scope)
			}
			for i := range cd.sites {
				s := &cd.sites[i]
				markClass(s.cls)
				markClass(s.owner)
				markProc(s.m.Proc)
				if s.ext != nil {
					markClass(s.ext.initFor)
					markClass(s.ext.initOwner)
					markProc(s.ext.initM.Proc)
					for j := uint8(0); j < s.ext.picLen; j++ {
						pe := &s.ext.pic[j]
						markClass(pe.cls)
						markClass(pe.owner)
						markProc(pe.m.Proc)
					}
				}
			}
		}
		for _, sub := range ir.Reps {
			markIrep(sub)
		}
	}

	// Drain gray stack.
	for len(gray) > 0 {
		id := gray[len(gray)-1]
		gray = gray[:len(gray)-1]
		b := mrb.objs[id]
		if b == nil {
			continue
		}
		markClass(b.c)
		markIV(b.iv)
		switch b.tt {
		case MrbTTArray:
			a := (*RArray)(unsafe.Pointer(b))
			markVals(a.a)
		case MrbTTHash:
			h := (*RHash)(unsafe.Pointer(b))
			for i := range h.ents {
				markVal(h.ents[i].k)
				markVal(h.ents[i].v)
			}
			markVal(h.ifnone)
			markProc(h.defProc)
		case MrbTTClass, MrbTTModule, MrbTTSClass, MrbTTIClass:
			c := (*RClass)(unsafe.Pointer(b))
			markClass(c.super)
			markVal(c.attached)
			markClass(c.refinedTarget)
			for k, v := range c.refinements {
				markClass(k)
				markClass(v)
			}
			if c.mt != nil {
				for _, m := range c.mt.m {
					markProc(m.Proc)
				}
			}
			for i := 0; i < int(c.resolvedInlineLen); i++ {
				rm := c.resolvedInline[i].r
				markProc(rm.m.Proc)
				markClass(rm.owner)
			}
			for _, rm := range c.resolved {
				markProc(rm.m.Proc)
				markClass(rm.owner)
			}
		case MrbTTProc:
			p := (*RProc)(unsafe.Pointer(b))
			markProc(p.upper)
			markEnv(p.env)
			markClass(p.tc)
			for _, r := range p.refinements {
				markClass(r)
			}
			if p.aot != nil {
				markVal(p.aot.self)
				if p.aot.cx != nil {
					markVal(p.aot.cx.DefTarget)
					for cr := p.aot.cx.Cref; cr != nil; cr = cr.Up {
						markVal(cr.Class)
					}
				}
				for env := p.aot.env; env != nil; env = env.Up {
					markVals(env.R)
					markVal(env.Ary)
					for _, bp := range env.blocks {
						if bp != nil {
							markBasic(&bp.p.RBasic)
						}
					}
				}
			}
			markIrep(p.irep)
		case MrbTTEnv:
			e := (*REnv)(unsafe.Pointer(b))
			markVals(e.heap)
			markClass(e.tc)
			if e.pe != nil {
				markBasic(&e.pe.p.RBasic)
			}
		case MrbTTRange:
			r := (*RRange)(unsafe.Pointer(b))
			markVal(r.beg)
			markVal(r.end)
		case MrbTTException:
			e := (*RException)(unsafe.Pointer(b))
			markVal(e.mesg)
			markVal(e.backtrace)
			markVal(e.locations)
		case MrbTTBreak:
			br := (*RBreak)(unsafe.Pointer(b))
			markVal(br.val)
		case MrbTTFiber:
			f := (*RFiber)(unsafe.Pointer(b))
			markProc(f.body)
			markVal(f.storage)
			markVal(f.threadLocals)
			markContext(f.cxt)
			if f.parked != nil {
				f.parked.gcMark(markVal, markBasic, markVals, markContext, markID)
			}
		case MrbTTCData:
			d := (*RData)(unsafe.Pointer(b))
			if gm, ok := d.Data.(gcMarker); ok {
				gm.gcMark(markVal)
			} else if gm, ok := d.Data.(GCMarker); ok {
				gm.GCMark(markVal)
			} else if d.Data != nil {
				if plan := getReflectPlan(reflect.TypeOf(d.Data)); plan.hasValue {
					if reflectSeen == nil {
						reflectSeen = make(map[uintptr]bool)
					}
					markReflectWithPlan(reflect.ValueOf(d.Data), plan, markVal, reflectSeen)
				}
			}
		}
	}

	mrb.gcGray = gray[:0]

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
	for k, wp := range mrb.weakFstrings {
		s := wp.Value()
		if s == nil || s.val == 0 {
			delete(mrb.weakFstrings, k)
			continue
		}
		id := uint32(s.val >> 8)
		if int(id) >= n || mrb.gcMarks[id>>6]&(uint64(1)<<(id&63)) == 0 {
			delete(mrb.weakFstrings, k)
		}
	}

	// Sweep unmarked slots, shrink over-allocated live arrays, and compact trailing free slots.
	lastLive := uint32(0)
	for id := uint32(1); id < uint32(n); id++ {
		b := mrb.objs[id]
		if b == nil {
			continue
		}
		if mrb.gcMarks[id>>6]&(uint64(1)<<(id&63)) == 0 {
			if b.hasID {
				mrb.forgetObjectID(b)
			}
			mrb.objs[id] = nil
			mrb.gcLive--
		} else {
			lastLive = id
			if b.tt == MrbTTArray {
				a := (*RArray)(unsafe.Pointer(b))
				if len(a.a) == 0 && cap(a.a) > 0 {
					a.a = nil
				} else if cap(a.a) >= 16 && cap(a.a) > 2*len(a.a) {
					nb := make([]Value, len(a.a))
					copy(nb, a.a)
					a.a = nb
				}
			}
		}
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
	if mrb.nurseryStart != 0 {
		// Nursery allocations use nurseryFree. Reset the watermark after compaction.
		mrb.resetNurseryState()
	} else {
		mrb.gcFree = mrb.gcFree[:0]
		for id := uint32(1); id <= lastLive; id++ {
			if mrb.objs[id] == nil {
				mrb.gcFree = append(mrb.gcFree, id)
			}
		}
		if cap(mrb.gcFree) > 65536 && len(mrb.gcFree) < cap(mrb.gcFree)/2 {
			nf := make([]uint32, len(mrb.gcFree))
			copy(nf, mrb.gcFree)
			mrb.gcFree = nf
		}
	}
	mrb.gcAllocSinceGC = 0
	if thr := mrb.gcLive; thr > 131072 {
		mrb.gcThreshold = thr
	} else {
		mrb.gcThreshold = 131072
	}
	if len(mrb.freeStrs) > 0 {
		clear(mrb.freeStrs)
		mrb.freeStrs = mrb.freeStrs[:0]
	}
	if len(mrb.freeArys) > 0 {
		clear(mrb.freeArys)
		mrb.freeArys = mrb.freeArys[:0]
	}
	if len(mrb.freeHashes) > 0 {
		clear(mrb.freeHashes)
		mrb.freeHashes = mrb.freeHashes[:0]
	}
	if len(mrb.freeProcs) > 0 {
		clear(mrb.freeProcs)
		mrb.freeProcs = mrb.freeProcs[:0]
	}
	if len(mrb.freeEnvs) > 0 {
		clear(mrb.freeEnvs)
		mrb.freeEnvs = mrb.freeEnvs[:0]
	}
	if len(mrb.freeObjs) > 0 {
		clear(mrb.freeObjs)
		mrb.freeObjs = mrb.freeObjs[:0]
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
