package pure

import (
	"fmt"
	"os"
	"reflect"
	"sort"
	"time"
	"unsafe"
)

func (mrb *MrbState) wb(owner *RBasic, v Value) {
	if mrb.nurseryStart != 0 {
		mrb.wbSlow(owner, v)
	}
}

func (mrb *MrbState) isNurseryID(id uint32) bool {
	if id&objSlabIDBit != 0 {
		return (id &^ objSlabIDBit) >= mrb.objNurseryStart
	}
	if id&strSlabIDBit != 0 {
		return (id &^ strSlabIDBit) >= mrb.strNurseryStart
	}
	if id&arySlabIDBit != 0 {
		return (id &^ arySlabIDBit) >= mrb.aryNurseryStart
	}
	if id&hashSlabIDBit != 0 {
		return (id &^ hashSlabIDBit) >= mrb.hashNurseryStart
	}
	return id >= mrb.nurseryStart
}

//go:noinline
func (mrb *MrbState) wbSlow(owner *RBasic, v Value) {
	if owner == nil || v == 0 || v&7 != 0 || uint16(v>>52) != mrb.stateID {
		return
	}
	vid := uint32(v >> 8)
	if !mrb.isNurseryID(vid) {
		return
	}
	oid := uint32(owner.val >> 8)
	if oid == 0 || mrb.isNurseryID(oid) || uint16(owner.val>>52) != mrb.stateID {
		return
	}
	if mrb.rememberedSet == nil {
		mrb.rememberedSet = make(map[uint32]bool, 32)
	}
	if !mrb.rememberedSet[oid] {
		mrb.rememberedSet[oid] = true
		mrb.remembered = append(mrb.remembered, oid)
	}
}

func (mrb *MrbState) wbBasic(owner, target *RBasic) {
	if mrb.nurseryStart != 0 && target != nil {
		mrb.wbSlow(owner, target.val)
	}
}

func (mrb *MrbState) wbSlice(owner *RBasic, vs []Value) {
	if mrb.nurseryStart != 0 && len(vs) > 0 {
		mrb.wbSliceSlow(owner, vs)
	}
}

//go:noinline
func (mrb *MrbState) wbSliceSlow(owner *RBasic, vs []Value) {
	if owner == nil {
		return
	}
	oid := uint32(owner.val >> 8)
	if oid == 0 || mrb.isNurseryID(oid) || uint16(owner.val>>52) != mrb.stateID {
		return
	}
	for _, v := range vs {
		if v != 0 && v&7 == 0 && uint16(v>>52) == mrb.stateID && mrb.isNurseryID(uint32(v>>8)) {
			if mrb.rememberedSet == nil {
				mrb.rememberedSet = make(map[uint32]bool, 32)
			}
			if !mrb.rememberedSet[oid] {
				mrb.rememberedSet[oid] = true
				mrb.remembered = append(mrb.remembered, oid)
			}
			return
		}
	}
}

func (mrb *MrbState) isNurseryVal(v Value) bool {
	return mrb.nurseryStart != 0 && v != 0 && v&7 == 0 && uint16(v>>52) == mrb.stateID && mrb.isNurseryID(uint32(v>>8))
}

func (mrb *MrbState) noteDirtyCallCache(cc *callCache) {
	if cc != nil && !cc.listed {
		cc.listed = true
		mrb.dirtyCallCaches = append(mrb.dirtyCallCaches, cc)
	}
}

func (mrb *MrbState) noteDirtySiteExt(ext *siteExt) {
	if ext != nil {
		mrb.dirtySiteExts = append(mrb.dirtySiteExts, ext)
	}
}

func (mrb *MrbState) noteDirtyAotEntry(e *aotEntry) {
	if e != nil {
		mrb.dirtyAotEntries = append(mrb.dirtyAotEntries, e)
	}
}

func (mrb *MrbState) noteDirtyAotSlot(s *aotSlot) {
	if s != nil {
		mrb.dirtyAotSlots = append(mrb.dirtyAotSlots, s)
	}
}

func (mrb *MrbState) pinNursery(v Value) {
	if mrb.nurseryStart == 0 || v == 0 || v&7 != 0 || uint16(v>>52) != mrb.stateID {
		return
	}
	id := uint32(v >> 8)
	if mrb.isNurseryID(id) {
		mrb.nurseryPinned = append(mrb.nurseryPinned, id)
	}
}

type oldDataReflectEntry struct {
	id   uint32
	plan *reflectTypePlan
}

// BeginNursery compacts the heap with FullGC and sets the request-nursery
// watermark so subsequent MinorGC calls can truncate dead request objects.
func (mrb *MrbState) BeginNursery() {
	mrb.FullGC()
	mrb.dropFreePools()
	mrb.resetNurseryState()
	dropSourceMetaIDs()
}

func (mrb *MrbState) addOldAotEnv(env *AotEnv) {
	for ; env != nil; env = env.Up {
		env.gcScan = true
		if !env.gcOld {
			env.gcOld = true
			mrb.oldAotEnvs = append(mrb.oldAotEnvs, env)
		}
	}
}

func (mrb *MrbState) resetNurseryState() {
	n := uint32(len(mrb.objs))
	mrb.nurseryBase = n
	mrb.nurseryStart = n
	mrb.objNurseryStart = mrb.objLen
	mrb.strNurseryStart = mrb.strLen
	mrb.aryNurseryStart = mrb.aryLen
	mrb.hashNurseryStart = mrb.hashLen
	mrb.gcSurvived = 0
	mrb.gcFree = nil
	mrb.objFree = nil
	mrb.strFree = nil
	mrb.aryFree = nil
	mrb.hashFree = nil
	mrb.nurseryFree = mrb.nurseryFree[:0]
	mrb.objNurseryFree = mrb.objNurseryFree[:0]
	mrb.strNurseryFree = mrb.strNurseryFree[:0]
	mrb.aryNurseryFree = mrb.aryNurseryFree[:0]
	mrb.hashNurseryFree = mrb.hashNurseryFree[:0]
	mrb.nurseryWeakFstrings = mrb.nurseryWeakFstrings[:0]
	mrb.remembered = mrb.remembered[:0]
	if len(mrb.rememberedSet) > 0 {
		clear(mrb.rememberedSet)
	}
	mrb.nurseryPinned = mrb.nurseryPinned[:0]
	for _, cc := range mrb.dirtyCallCaches {
		cc.listed = false
	}
	clear(mrb.dirtyCallCaches)
	mrb.dirtyCallCaches = mrb.dirtyCallCaches[:0]
	clear(mrb.dirtySiteExts)
	mrb.dirtySiteExts = mrb.dirtySiteExts[:0]
	clear(mrb.dirtyAotEntries)
	mrb.dirtyAotEntries = mrb.dirtyAotEntries[:0]
	clear(mrb.dirtyAotSlots)
	mrb.dirtyAotSlots = mrb.dirtyAotSlots[:0]
	mrb.oldDataMarker = mrb.oldDataMarker[:0]
	mrb.oldDataReflect = mrb.oldDataReflect[:0]
	for _, env := range mrb.oldAotEnvs {
		env.gcOld = false
	}
	clear(mrb.oldAotEnvs)
	mrb.oldAotEnvs = mrb.oldAotEnvs[:0]
	for id := uint32(1); id < n; id++ {
		b := mrb.objs[id]
		if b == nil {
			continue
		}
		switch b.tt {
		case MrbTTProc:
			p := (*RProc)(unsafe.Pointer(b))
			if p.aot != nil && p.aot.env != nil {
				for env := p.aot.env; env != nil; env = env.Up {
					if !env.gcOld {
						env.gcOld, env.gcScan = true, true
						mrb.oldAotEnvs = append(mrb.oldAotEnvs, env)
					}
				}
			}
		case MrbTTCData:
			d := (*RData)(unsafe.Pointer(b))
			if d.Data == nil {
				continue
			}
			if _, ok := d.Data.(GCLeaf); ok {
				continue
			}
			if _, ok := d.Data.(*weakKeyMap); ok {
				continue // has a write barrier
			}
			if _, ok := d.Data.(gcMarker); ok {
				mrb.oldDataMarker = append(mrb.oldDataMarker, id)
			} else if _, ok := d.Data.(GCMarker); ok {
				mrb.oldDataMarker = append(mrb.oldDataMarker, id)
			} else if plan := getReflectPlan(reflect.TypeOf(d.Data)); plan.hasValue {
				mrb.oldDataReflect = append(mrb.oldDataReflect, oldDataReflectEntry{id: id, plan: plan})
			}
		}
	}
	if gcOldStat {
		mrb.printOldRoots()
	}
}

// gcOldStat (ORUBY_GC_OLDSTAT=1) prints, at each nursery reset, the old
// objects every minor collection scans as roots (no write barrier): Data
// marked by reflection or gcMarker, by Go type, and compiled environments.
var gcOldStat = os.Getenv("ORUBY_GC_OLDSTAT") == "1"

func (mrb *MrbState) printOldRoots() {
	count := map[string]int{}
	for _, e := range mrb.oldDataReflect {
		if b := mrb.objs[e.id]; b != nil {
			count["reflect "+reflect.TypeOf((*RData)(unsafe.Pointer(b)).Data).String()]++
		}
	}
	for _, id := range mrb.oldDataMarker {
		if b := mrb.objs[id]; b != nil {
			count["marker "+reflect.TypeOf((*RData)(unsafe.Pointer(b)).Data).String()]++
		}
	}
	vals := 0
	for _, env := range mrb.oldAotEnvs {
		vals += len(env.R)
	}
	fmt.Fprintf(os.Stderr, "gc-oldstat: objs=%d aotEnvs=%d envVals=%d reflect=%d marker=%d\n",
		len(mrb.objs), len(mrb.oldAotEnvs), vals, len(mrb.oldDataReflect), len(mrb.oldDataMarker))
	keys := make([]string, 0, len(count))
	for k := range count {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return count[keys[i]] > count[keys[j]] })
	for i, k := range keys {
		if i == 15 {
			break
		}
		fmt.Fprintf(os.Stderr, "gc-oldstat:   %6d %s\n", count[k], k)
	}
}

// CollectAfterRequest gives the nursery a chance to collect before the VM
// triggers a full collection during a subsequent request.
func (mrb *MrbState) CollectAfterRequest() {
	mrb.MinorGCIfNeeded(min(131072, mrb.gcThreshold/2))
}

// MinorGCIfNeeded runs MinorGC only when at least minAlloc objects have been
// allocated since the last GC.
func (mrb *MrbState) MinorGCIfNeeded(minAlloc int) {
	if mrb.nurseryStart != 0 && mrb.gcAllocSinceGC >= minAlloc {
		mrb.MinorGC()
	}
}

// MinorGC collects only objects allocated since nurseryStart (the request
// nursery) and truncates mrb.objs back to the highest surviving slot.
// gcTimed adds the time since t0 to the GC time (GC.stat :time).
func (mrb *MrbState) gcTimed(t0 time.Time) { mrb.gcNanos += int64(time.Since(t0)) }

func (mrb *MrbState) MinorGC() {
	start := mrb.nurseryStart
	n := uint32(len(mrb.objs))
	objStart := mrb.objNurseryStart
	objN := mrb.objLen
	strStart := mrb.strNurseryStart
	strN := mrb.strLen
	aryStart := mrb.aryNurseryStart
	aryN := mrb.aryLen
	hashStart := mrb.hashNurseryStart
	hashN := mrb.hashLen
	if start == 0 || (n <= start && objN <= objStart && strN <= strStart && aryN <= aryStart && hashN <= hashStart) {
		return
	}
	if rbProfEnabled {
		rbProfGCStart(mrb)
		defer rbProfGCEnd(mrb)
	}
	mrb.gcMinor++
	mrb.strSpans = [4]strSpan{}
	mrb.aryRooms = [4]aryRoom{}
	defer mrb.gcTimed(time.Now())

	nurseryLen := int(n - start)
	words := (nurseryLen + 63) / 64
	if cap(mrb.gcMarks) < words {
		mrb.gcMarks = make([]uint64, words)
	} else {
		mrb.gcMarks = mrb.gcMarks[:words]
		clear(mrb.gcMarks)
	}
	objNurseryLen := int(objN - objStart)
	objWords := (objNurseryLen + 63) / 64
	if cap(mrb.objGCMarks) < objWords {
		mrb.objGCMarks = make([]uint64, objWords)
	} else {
		mrb.objGCMarks = mrb.objGCMarks[:objWords]
		clear(mrb.objGCMarks)
	}
	strNurseryLen := int(strN - strStart)
	strWords := (strNurseryLen + 63) / 64
	if cap(mrb.strGCMarks) < strWords {
		mrb.strGCMarks = make([]uint64, strWords)
	} else {
		mrb.strGCMarks = mrb.strGCMarks[:strWords]
		clear(mrb.strGCMarks)
	}
	aryNurseryLen := int(aryN - aryStart)
	aryWords := (aryNurseryLen + 63) / 64
	if cap(mrb.aryGCMarks) < aryWords {
		mrb.aryGCMarks = make([]uint64, aryWords)
	} else {
		mrb.aryGCMarks = mrb.aryGCMarks[:aryWords]
		clear(mrb.aryGCMarks)
	}
	hashNurseryLen := int(hashN - hashStart)
	hashWords := (hashNurseryLen + 63) / 64
	if cap(mrb.hashGCMarks) < hashWords {
		mrb.hashGCMarks = make([]uint64, hashWords)
	} else {
		mrb.hashGCMarks = mrb.hashGCMarks[:hashWords]
		clear(mrb.hashGCMarks)
	}
	gray := mrb.gcGray[:0]
	sid := mrb.stateID
	strClassID := mrb.strClassID
	sawNursery := false

	markID := func(id uint32) {
		if id&objSlabIDBit != 0 {
			slot := id &^ objSlabIDBit
			if slot < objStart || slot >= objN || mrb.objSlabs[slot>>objSlabShift][slot&objSlabMask].val == 0 {
				return
			}
			sawNursery = true
			rel := slot - objStart
			w, bit := rel>>6, uint64(1)<<(rel&63)
			if mrb.objGCMarks[w]&bit == 0 {
				mrb.objGCMarks[w] |= bit
				gray = append(gray, id)
			}
			return
		}
		if id&strSlabIDBit != 0 {
			slot := id &^ strSlabIDBit
			if slot < strStart || slot >= strN {
				return
			}
			s := &mrb.strSlabs[slot>>strSlabShift][slot&strSlabMask]
			if s.val == 0 {
				return
			}
			sawNursery = true
			rel := slot - strStart
			w, bit := rel>>6, uint64(1)<<(rel&63)
			if mrb.strGCMarks[w]&bit == 0 {
				mrb.strGCMarks[w] |= bit
				if s.hasGenericIV || s.classID != strClassID {
					gray = append(gray, id)
				}
			}
			return
		}
		if id&arySlabIDBit != 0 {
			slot := id &^ arySlabIDBit
			if slot < aryStart || slot >= aryN || mrb.arySlabs[slot>>arySlabShift][slot&arySlabMask].val == 0 {
				return
			}
			sawNursery = true
			rel := slot - aryStart
			w, bit := rel>>6, uint64(1)<<(rel&63)
			if mrb.aryGCMarks[w]&bit == 0 {
				mrb.aryGCMarks[w] |= bit
				gray = append(gray, id)
			}
			return
		}
		if id&hashSlabIDBit != 0 {
			slot := id &^ hashSlabIDBit
			if slot < hashStart || slot >= hashN || mrb.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask].val == 0 {
				return
			}
			sawNursery = true
			rel := slot - hashStart
			w, bit := rel>>6, uint64(1)<<(rel&63)
			if mrb.hashGCMarks[w]&bit == 0 {
				mrb.hashGCMarks[w] |= bit
				gray = append(gray, id)
			}
			return
		}
		if id < start || id >= n || mrb.objs[id] == nil {
			return
		}
		sawNursery = true
		rel := id - start
		w, bit := rel>>6, uint64(1)<<(rel&63)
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
	markIV := func(t ivTable) {
		markVals(t.vals)
	}
	markContext := func(c *Context) {
		if c == nil {
			return
		}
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
		markVals(c.masgn[:])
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

	var reflectSeen map[uintptr]bool
	useReflectSeen := func() map[uintptr]bool {
		if reflectSeen == nil {
			if mrb.gcReflectSeen == nil {
				mrb.gcReflectSeen = make(map[uintptr]bool, 64)
			} else {
				clear(mrb.gcReflectSeen)
			}
			reflectSeen = mrb.gcReflectSeen
		}
		return reflectSeen
	}
	scanObj := func(b *RBasic) {
		markID(b.classID)
		markIV(mrb.basicIV(b))
		switch b.tt {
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
				c.mt.each(func(_ MrbSym, m Method) {
					markProc(m.Proc)
				})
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
			if p.curry != nil {
				markProc(p.curry.orig)
				markVals(p.curry.given)
			}
			for _, ref := range p.refinements {
				markClass(ref)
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
			markVal(e.throwTag)
			markVal(e.throwVal)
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
			if _, ok := d.Data.(GCLeaf); ok {
				// no Values
			} else if gm, ok := d.Data.(gcMarker); ok {
				gm.gcMark(markVal)
			} else if gm, ok := d.Data.(GCMarker); ok {
				gm.GCMark(markVal)
			} else if d.Data != nil {
				if plan := getReflectPlan(reflect.TypeOf(d.Data)); plan.hasValue {
					markReflectWithPlan(reflect.ValueOf(d.Data), plan, markVal, useReflectSeen())
				}
			}
		}
	}

	// Mark and deduplicate nurseryPinned first while gcMarks is clean.
	keepPin := mrb.nurseryPinned[:0]
	for _, id := range mrb.nurseryPinned {
		if id&objSlabIDBit != 0 {
			slot := id &^ objSlabIDBit
			if slot < objStart || slot >= objN || mrb.objSlabs[slot>>objSlabShift][slot&objSlabMask].val == 0 {
				continue
			}
			rel := slot - objStart
			w, bit := rel>>6, uint64(1)<<(rel&63)
			if mrb.objGCMarks[w]&bit == 0 {
				mrb.objGCMarks[w] |= bit
				gray = append(gray, id)
				keepPin = append(keepPin, id)
			}
			continue
		}
		if id&strSlabIDBit != 0 {
			slot := id &^ strSlabIDBit
			if slot < strStart || slot >= strN {
				continue
			}
			s := &mrb.strSlabs[slot>>strSlabShift][slot&strSlabMask]
			if s.val == 0 {
				continue
			}
			rel := slot - strStart
			w, bit := rel>>6, uint64(1)<<(rel&63)
			if mrb.strGCMarks[w]&bit == 0 {
				mrb.strGCMarks[w] |= bit
				if s.hasGenericIV || s.classID != strClassID {
					gray = append(gray, id)
				}
				keepPin = append(keepPin, id)
			}
			continue
		}
		if id&arySlabIDBit != 0 {
			slot := id &^ arySlabIDBit
			if slot < aryStart || slot >= aryN || mrb.arySlabs[slot>>arySlabShift][slot&arySlabMask].val == 0 {
				continue
			}
			rel := slot - aryStart
			w, bit := rel>>6, uint64(1)<<(rel&63)
			if mrb.aryGCMarks[w]&bit == 0 {
				mrb.aryGCMarks[w] |= bit
				gray = append(gray, id)
				keepPin = append(keepPin, id)
			}
			continue
		}
		if id&hashSlabIDBit != 0 {
			slot := id &^ hashSlabIDBit
			if slot < hashStart || slot >= hashN || mrb.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask].val == 0 {
				continue
			}
			rel := slot - hashStart
			w, bit := rel>>6, uint64(1)<<(rel&63)
			if mrb.hashGCMarks[w]&bit == 0 {
				mrb.hashGCMarks[w] |= bit
				gray = append(gray, id)
				keepPin = append(keepPin, id)
			}
			continue
		}
		if id < start || id >= n || mrb.objs[id] == nil {
			continue
		}
		rel := id - start
		w, bit := rel>>6, uint64(1)<<(rel&63)
		if mrb.gcMarks[w]&bit == 0 {
			mrb.gcMarks[w] |= bit
			gray = append(gray, id)
			keepPin = append(keepPin, id)
		}
	}
	mrb.nurseryPinned = keepPin

	// Mark VM/State roots (only nursery IDs are recorded in gcMarks).
	markVal(mrb.topSelf)
	markBasic(mrb.exc)
	markIV(mrb.globals)
	markVals(mrb.atExit)
	markVals(mrb.finalizers)
	markVals(mrb.kwScratch)
	if mrb.fl.active {
		markVals(mrb.fl.args)
		if mrb.fl.blk.Type() == MrbTTProc {
			markProc(mrb.fl.blk.proc())
		}
	}
	for _, b := range mrb.inspecting {
		markBasic(b)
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
	if mrb.c != nil && mrb.c != mrb.rootC {
		markContext(mrb.c)
	}
	for f := range mrb.fibers {
		if f != nil {
			// an old fiber's stack and saved scratch change without a write
			// barrier: scan them (a minor GC frees no old fiber anyway)
			markBasic(&f.RBasic)
			markContext(f.cxt)
			if f.parked != nil {
				f.parked.gcMark(markVal, markBasic, markVals, markContext, markID)
			}
		}
	}
	markClass(mrb.threads.stopClass)
	for _, th := range mrb.threads.live {
		if th != nil {
			markVal(th.obj)
			markVal(th.result)
			markVals(th.start)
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
		markVal(aot.unwindMsg)
		markVals(aot.argBuf)
		if aot.topCx != nil {
			markVal(aot.topCx.DefTarget)
			for cr := aot.topCx.Cref; cr != nil; cr = cr.Up {
				markVal(cr.Class)
			}
		}
		for sc := aot.scope; sc != nil; sc = sc.prev {
			markVal(sc.class)
		}
	}

	// Scan old RData objects that may hold Go-side Ruby Values.
	for _, id := range mrb.oldDataMarker {
		if b := mrb.objs[id]; b != nil && b.tt == MrbTTCData {
			d := (*RData)(unsafe.Pointer(b))
			if gm, ok := d.Data.(gcMarker); ok {
				gm.gcMark(markVal)
			} else if gm, ok := d.Data.(GCMarker); ok {
				gm.GCMark(markVal)
			}
		}
	}
	for _, e := range mrb.oldDataReflect {
		if b := mrb.objs[e.id]; b != nil && b.tt == MrbTTCData {
			d := (*RData)(unsafe.Pointer(b))
			if d.Data != nil {
				markReflectWithPlan(reflect.ValueOf(d.Data), e.plan, markVal, useReflectSeen())
			}
		}
	}
	for _, env := range mrb.oldAotEnvs {
		// a finished frame's env changes only through AotWBVal: scan it
		// while its frame runs, after a nursery store, and until a scan
		// finds no nursery value in it
		if env.gcScan || !env.Done {
			sawNursery = false
			markVals(env.R)
			env.gcScan = sawNursery || !env.Done
		}
		markVal(env.Ary)
		for _, bp := range env.blocks {
			if bp != nil {
				markBasic(&bp.p.RBasic)
			}
		}
	}

	// Scan remembered old objects mutated with nursery Values and filter in place.
	keepRem := mrb.remembered[:0]
	for _, id := range mrb.remembered {
		if id&objSlabIDBit != 0 {
			slot := id &^ objSlabIDBit
			if slot < objStart {
				o := &mrb.objSlabs[slot>>objSlabShift][slot&objSlabMask]
				if o.val != 0 {
					sawNursery = false
					markID(o.classID)
					markVals(mrb.objVals(o))
					if sawNursery {
						keepRem = append(keepRem, id)
						continue
					}
				}
			}
			if mrb.rememberedSet != nil {
				delete(mrb.rememberedSet, id)
			}
			continue
		}
		if id&strSlabIDBit != 0 {
			slot := id &^ strSlabIDBit
			if slot < strStart {
				s := &mrb.strSlabs[slot>>strSlabShift][slot&strSlabMask]
				if s.val != 0 {
					sawNursery = false
					markID(s.classID)
					if s.hasGenericIV {
						markIV(mrb.basicIV(&s.RBasic))
					}
					if sawNursery {
						keepRem = append(keepRem, id)
						continue
					}
				}
			}
			if mrb.rememberedSet != nil {
				delete(mrb.rememberedSet, id)
			}
			continue
		}
		if id&arySlabIDBit != 0 {
			slot := id &^ arySlabIDBit
			if slot < aryStart {
				a := &mrb.arySlabs[slot>>arySlabShift][slot&arySlabMask]
				if a.val != 0 {
					sawNursery = false
					markID(a.classID)
					if a.hasGenericIV {
						markIV(mrb.basicIV(&a.RBasic))
					}
					markVals(mrb.arySlice(a))
					if sawNursery {
						keepRem = append(keepRem, id)
						continue
					}
				}
			}
			if mrb.rememberedSet != nil {
				delete(mrb.rememberedSet, id)
			}
			continue
		}
		if id&hashSlabIDBit != 0 {
			slot := id &^ hashSlabIDBit
			if slot < hashStart {
				h := &mrb.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask]
				if h.val != 0 {
					sawNursery = false
					markID(h.classID)
					if h.hasGenericIV {
						markIV(mrb.basicIV(&h.RBasic))
					}
					markVal(h.ifnone)
					if h.defProcID != 0 {
						markID(h.defProcID)
					}
					ents := mrb.hashEntries(h)
					for i := range ents {
						if e := &ents[i]; !e.k.IsUndef() {
							markVal(e.k)
							markVal(e.v)
						}
					}
					if sawNursery {
						keepRem = append(keepRem, id)
						continue
					}
				}
			}
			if mrb.rememberedSet != nil {
				delete(mrb.rememberedSet, id)
			}
			continue
		}
		if id < start {
			if b := mrb.objs[id]; b != nil {
				sawNursery = false
				scanObj(b)
				if sawNursery {
					keepRem = append(keepRem, id)
					continue
				}
			}
		}
		if mrb.rememberedSet != nil {
			delete(mrb.rememberedSet, id)
		}
	}
	mrb.remembered = keepRem

	// Drain nursery gray stack.
	for len(gray) > 0 {
		id := gray[len(gray)-1]
		gray = gray[:len(gray)-1]
		if id&objSlabIDBit != 0 {
			o := mrb.objAt(id)
			if o.val != 0 {
				markID(o.classID)
				markVals(mrb.objVals(o))
			}
			continue
		}
		if id&strSlabIDBit != 0 {
			s := mrb.strAt(id)
			if s.val != 0 {
				markID(s.classID)
				if s.hasGenericIV {
					markIV(mrb.basicIV(&s.RBasic))
				}
			}
			continue
		}
		if id&arySlabIDBit != 0 {
			a := mrb.aryAt(id)
			if a.val != 0 {
				markID(a.classID)
				if a.hasGenericIV {
					markIV(mrb.basicIV(&a.RBasic))
				}
				markVals(mrb.arySlice(a))
			}
			continue
		}
		if id&hashSlabIDBit != 0 {
			h := mrb.hashAt(id)
			if h.val != 0 {
				markID(h.classID)
				if h.hasGenericIV {
					markIV(mrb.basicIV(&h.RBasic))
				}
				markVal(h.ifnone)
				if h.defProcID != 0 {
					markID(h.defProcID)
				}
				ents := mrb.hashEntries(h)
				for i := range ents {
					if e := &ents[i]; !e.k.IsUndef() {
						markVal(e.k)
						markVal(e.v)
					}
				}
			}
			continue
		}
		if b := mrb.objs[id]; b != nil {
			scanObj(b)
		}
	}
	mrb.gcGray = gray[:0]

	// Invalidate dead nursery entries in inline caches (weak references)
	// before gc_verify and sweeping so neither verifyMinorGC nor subsequent
	// lookups see freed nursery classes or procs.
	if len(mrb.dirtyCallCaches) > 0 || len(mrb.dirtySiteExts) > 0 || len(mrb.dirtyAotEntries) > 0 || len(mrb.dirtyAotSlots) > 0 {
		isDeadNursery := func(v Value) bool {
			if v == 0 || v&7 != 0 || uint16(v>>52) != sid {
				return false
			}
			id := uint32(v >> 8)
			if id < start {
				return false
			}
			if id >= n || mrb.objs[id] == nil {
				return true
			}
			rel := id - start
			return mrb.gcMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0
		}
		isLiveNursery := func(v Value) bool {
			if v == 0 || v&7 != 0 || uint16(v>>52) != sid {
				return false
			}
			id := uint32(v >> 8)
			if id < start || id >= n || mrb.objs[id] == nil {
				return false
			}
			rel := id - start
			return mrb.gcMarks[rel>>6]&(uint64(1)<<(rel&63)) != 0
		}
		if len(mrb.dirtyCallCaches) > 0 {
			keep := mrb.dirtyCallCaches[:0]
			for _, cc := range mrb.dirtyCallCaches {
				if cc == nil {
					continue
				}
				if (cc.cls != nil && isDeadNursery(cc.cls.val)) ||
					(cc.owner != nil && isDeadNursery(cc.owner.val)) ||
					(cc.m.Proc != nil && isDeadNursery(cc.m.Proc.val)) {
					*cc = callCache{ext: cc.ext, listed: true}
				}
				hasLive := (cc.cls != nil && isLiveNursery(cc.cls.val)) ||
					(cc.owner != nil && isLiveNursery(cc.owner.val)) ||
					(cc.m.Proc != nil && isLiveNursery(cc.m.Proc.val))
				if cc.ext != nil && cc.ext.picLen > 0 {
					w := uint8(0)
					for i := uint8(0); i < cc.ext.picLen; i++ {
						pe := cc.ext.pic[i]
						if (pe.cls != nil && isDeadNursery(pe.cls.val)) ||
							(pe.owner != nil && isDeadNursery(pe.owner.val)) ||
							(pe.m.Proc != nil && isDeadNursery(pe.m.Proc.val)) {
							continue
						}
						if (pe.cls != nil && isLiveNursery(pe.cls.val)) ||
							(pe.owner != nil && isLiveNursery(pe.owner.val)) ||
							(pe.m.Proc != nil && isLiveNursery(pe.m.Proc.val)) {
							hasLive = true
						}
						cc.ext.pic[w] = pe
						w++
					}
					for i := w; i < cc.ext.picLen; i++ {
						cc.ext.pic[i] = picEntry{}
					}
					cc.ext.picLen = w
					if cc.ext.picNext >= w {
						cc.ext.picNext = 0
					}
				}
				if hasLive {
					keep = append(keep, cc)
				} else {
					cc.listed = false
				}
			}
			clear(mrb.dirtyCallCaches[len(keep):])
			mrb.dirtyCallCaches = keep
		}
		if len(mrb.dirtySiteExts) > 0 {
			keep := mrb.dirtySiteExts[:0]
			for _, ext := range mrb.dirtySiteExts {
				if ext == nil {
					continue
				}
				if (ext.initFor != nil && isDeadNursery(ext.initFor.val)) ||
					(ext.initOwner != nil && isDeadNursery(ext.initOwner.val)) ||
					(ext.initM.Proc != nil && isDeadNursery(ext.initM.Proc.val)) {
					ext.initFor, ext.initSerial, ext.initM, ext.initOwner = nil, 0, Method{}, nil
					ext.initKind, ext.initSkip = 0, false
				} else if (ext.initFor != nil && isLiveNursery(ext.initFor.val)) ||
					(ext.initOwner != nil && isLiveNursery(ext.initOwner.val)) ||
					(ext.initM.Proc != nil && isLiveNursery(ext.initM.Proc.val)) {
					keep = append(keep, ext)
				}
			}
			clear(mrb.dirtySiteExts[len(keep):])
			mrb.dirtySiteExts = keep
		}
		if len(mrb.dirtyAotEntries) > 0 {
			keep := mrb.dirtyAotEntries[:0]
			for _, e := range mrb.dirtyAotEntries {
				if e == nil {
					continue
				}
				if (e.cls != nil && isDeadNursery(e.cls.val)) ||
					(e.owner != nil && isDeadNursery(e.owner.val)) ||
					(e.m.Proc != nil && isDeadNursery(e.m.Proc.val)) {
					*e = aotEntry{}
				} else if (e.cls != nil && isLiveNursery(e.cls.val)) ||
					(e.owner != nil && isLiveNursery(e.owner.val)) ||
					(e.m.Proc != nil && isLiveNursery(e.m.Proc.val)) {
					keep = append(keep, e)
				}
			}
			clear(mrb.dirtyAotEntries[len(keep):])
			mrb.dirtyAotEntries = keep
		}
		if len(mrb.dirtyAotSlots) > 0 {
			keep := mrb.dirtyAotSlots[:0]
			for _, s := range mrb.dirtyAotSlots {
				if s == nil || s.cls == nil {
					continue
				}
				if isDeadNursery(s.cls.val) {
					s.cls, s.serial = nil, 0
				} else if isLiveNursery(s.cls.val) {
					keep = append(keep, s)
				}
			}
			clear(mrb.dirtyAotSlots[len(keep):])
			mrb.dirtyAotSlots = keep
		}
	}

	if gcVerifyEnabled {
		mrb.verifyMinorGC(start, n)
	}

	// Drop unmarked nursery weakFstrings entries.
	keepWeak := mrb.nurseryWeakFstrings[:0]
	for _, k := range mrb.nurseryWeakFstrings {
		v, ok := mrb.weakFstrings[k]
		if !ok || v == 0 {
			delete(mrb.weakFstrings, k)
			continue
		}
		id := uint32(v >> 8)
		if id&strSlabIDBit != 0 {
			slot := id &^ strSlabIDBit
			if slot >= strStart {
				rel := slot - strStart
				if slot >= strN || mrb.strGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
					delete(mrb.weakFstrings, k)
					continue
				}
				keepWeak = append(keepWeak, k)
			}
			continue
		}
		if id >= start {
			rel := id - start
			if id >= n || mrb.gcMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
				delete(mrb.weakFstrings, k)
				continue
			}
			keepWeak = append(keepWeak, k)
		}
	}
	mrb.nurseryWeakFstrings = keepWeak

	if len(mrb.weakTables) > 0 {
		mrb.sweepWeakTables(func(v Value) bool {
			if v == 0 || v&7 != 0 || uint16(v>>52) != sid {
				return false
			}
			id := uint32(v >> 8)
			if id&objSlabIDBit != 0 {
				slot := id &^ objSlabIDBit
				if slot < objStart {
					return false
				}
				rel := slot - objStart
				return slot >= objN || mrb.objGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0
			}
			if id&strSlabIDBit != 0 {
				slot := id &^ strSlabIDBit
				if slot < strStart {
					return false
				}
				rel := slot - strStart
				return slot >= strN || mrb.strGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0
			}
			if id&arySlabIDBit != 0 {
				slot := id &^ arySlabIDBit
				if slot < aryStart {
					return false
				}
				rel := slot - aryStart
				return slot >= aryN || mrb.aryGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0
			}
			if id&hashSlabIDBit != 0 {
				slot := id &^ hashSlabIDBit
				if slot < hashStart {
					return false
				}
				rel := slot - hashStart
				return slot >= hashN || mrb.hashGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0
			}
			if id < start {
				return false
			}
			rel := id - start
			return id >= n || mrb.gcMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0
		}, true)
	}

	// Two-phase nursery sweep keeping nurseryStart fixed:
	// 1) Trim trailing dead/nil slots.
	mrb.pendingFreePE = mrb.pendingFreePE[:0]
	lastLive := start - 1
	for id := n - 1; id >= start; id-- {
		b := mrb.objs[id]
		if b == nil {
			continue
		}
		rel := id - start
		if mrb.gcMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
			if b.hasID {
				mrb.forgetObjectID(b)
			}
			if b.hasGenericIV {
				delete(mrb.genericIVs, id)
			}
			mrb.recycleNurseryObj(b, start, n)
			mrb.objs[id] = nil
			mrb.gcLive--
		} else {
			lastLive = id
			break
		}
	}

	newLen := int(lastLive) + 1
	clear(mrb.objs[newLen:n])
	mrb.objs = mrb.objs[:newLen]
	stateObjs[mrb.stateID] = mrb.objs

	// 2) Rebuild nurseryFree over surviving range [start, lastLive] and count live survivors.
	mrb.nurseryFree = mrb.nurseryFree[:0]
	liveNursery := 0
	for id := start; id <= lastLive; id++ {
		b := mrb.objs[id]
		if b == nil {
			mrb.nurseryFree = append(mrb.nurseryFree, id)
			continue
		}
		rel := id - start
		if mrb.gcMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
			if b.hasID {
				mrb.forgetObjectID(b)
			}
			if b.hasGenericIV {
				delete(mrb.genericIVs, id)
			}
			mrb.recycleNurseryObj(b, start, n)
			mrb.objs[id] = nil
			mrb.gcLive--
			mrb.nurseryFree = append(mrb.nurseryFree, id)
		} else {
			liveNursery++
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

	// Two-phase nursery sweep for RObject slabs keeping objNurseryStart fixed.
	lastLiveObj := objStart - 1
	for slot := objN; slot > objStart; {
		slot--
		o := &mrb.objSlabs[slot>>objSlabShift][slot&objSlabMask]
		if o.val == 0 {
			continue
		}
		rel := slot - objStart
		if mrb.objGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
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
			break
		}
	}
	newObjLen := lastLiveObj + 1
	newSlabs := (int(newObjLen) + objSlabMask) >> objSlabShift
	if newSlabs < 1 {
		newSlabs = 1
	}
	if newSlabs < len(mrb.objSlabs) {
		clear(mrb.objSlabs[newSlabs:])
		mrb.objSlabs = mrb.objSlabs[:newSlabs]
	}
	mrb.objLen = newObjLen
	stateObjSlabs[mrb.stateID] = mrb.objSlabs

	mrb.objNurseryFree = mrb.objNurseryFree[:0]
	liveObjNursery := 0
	for slot := objStart; slot <= lastLiveObj; slot++ {
		o := &mrb.objSlabs[slot>>objSlabShift][slot&objSlabMask]
		if o.val == 0 {
			mrb.objNurseryFree = append(mrb.objNurseryFree, slot)
			continue
		}
		rel := slot - objStart
		if mrb.objGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
			if o.hasID {
				mrb.forgetObjectID(&o.RBasic)
			}
			if o.extIdx != 0 {
				mrb.freeObjIVExt(o.extIdx)
			}
			*o = RObject{}
			mrb.gcLive--
			mrb.objNurseryFree = append(mrb.objNurseryFree, slot)
		} else {
			liveObjNursery++
		}
	}

	// Two-phase nursery sweep for RString slabs keeping strNurseryStart fixed.
	lastLiveStr := strStart - 1
	for slot := strN; slot > strStart; {
		slot--
		s := &mrb.strSlabs[slot>>strSlabShift][slot&strSlabMask]
		if s.val == 0 {
			continue
		}
		rel := slot - strStart
		if mrb.strGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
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
			break
		}
	}
	newStrLen := lastLiveStr + 1
	newStrSlabs := (int(newStrLen) + strSlabMask) >> strSlabShift
	if newStrSlabs < 1 {
		newStrSlabs = 1
	}
	if newStrSlabs < len(mrb.strSlabs) {
		clear(mrb.strSlabs[newStrSlabs:])
		mrb.strSlabs = mrb.strSlabs[:newStrSlabs]
	}
	mrb.strLen = newStrLen
	stateStrSlabs[mrb.stateID] = mrb.strSlabs

	mrb.strNurseryFree = mrb.strNurseryFree[:0]
	liveStrNursery := 0
	for slot := strStart; slot <= lastLiveStr; slot++ {
		s := &mrb.strSlabs[slot>>strSlabShift][slot&strSlabMask]
		if s.val == 0 {
			mrb.strNurseryFree = append(mrb.strNurseryFree, slot)
			continue
		}
		rel := slot - strStart
		if mrb.strGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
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
			mrb.strNurseryFree = append(mrb.strNurseryFree, slot)
		} else {
			liveStrNursery++
		}
	}

	// Two-phase nursery sweep for RArray slabs keeping aryNurseryStart fixed.
	lastLiveAry := aryStart - 1
	for slot := aryN; slot > aryStart; {
		slot--
		a := &mrb.arySlabs[slot>>arySlabShift][slot&arySlabMask]
		if a.val == 0 {
			continue
		}
		rel := slot - aryStart
		if mrb.aryGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
			if a.hasID {
				mrb.forgetObjectID(&a.RBasic)
			}
			if a.hasGenericIV {
				delete(mrb.genericIVs, slot|arySlabIDBit)
			}
			if a.bufIdx != 0 {
				mrb.freeAryBuf(a.bufIdx)
			}
			*a = RArray{}
			mrb.gcLive--
		} else {
			lastLiveAry = slot
			break
		}
	}
	newAryLen := lastLiveAry + 1
	newArySlabs := (int(newAryLen) + arySlabMask) >> arySlabShift
	if newArySlabs < 1 {
		newArySlabs = 1
	}
	if newArySlabs < len(mrb.arySlabs) {
		clear(mrb.arySlabs[newArySlabs:])
		mrb.arySlabs = mrb.arySlabs[:newArySlabs]
	}
	mrb.aryLen = newAryLen
	stateArySlabs[mrb.stateID] = mrb.arySlabs

	mrb.aryNurseryFree = mrb.aryNurseryFree[:0]
	liveAryNursery := 0
	for slot := aryStart; slot <= lastLiveAry; slot++ {
		a := &mrb.arySlabs[slot>>arySlabShift][slot&arySlabMask]
		if a.val == 0 {
			mrb.aryNurseryFree = append(mrb.aryNurseryFree, slot)
			continue
		}
		rel := slot - aryStart
		if mrb.aryGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
			if a.hasID {
				mrb.forgetObjectID(&a.RBasic)
			}
			if a.hasGenericIV {
				delete(mrb.genericIVs, slot|arySlabIDBit)
			}
			if a.bufIdx != 0 {
				mrb.freeAryBuf(a.bufIdx)
			}
			*a = RArray{}
			mrb.gcLive--
			mrb.aryNurseryFree = append(mrb.aryNurseryFree, slot)
		} else {
			liveAryNursery++
		}
	}

	// Two-phase nursery sweep for RHash slabs keeping hashNurseryStart fixed.
	lastLiveHash := hashStart - 1
	for slot := hashN; slot > hashStart; {
		slot--
		h := &mrb.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask]
		if h.val == 0 {
			continue
		}
		rel := slot - hashStart
		if mrb.hashGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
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
				mrb.freeHashIx(h.ixIdx)
			}
			*h = RHash{}
			mrb.gcLive--
		} else {
			lastLiveHash = slot
			break
		}
	}
	newHashLen := lastLiveHash + 1
	newHashSlabs := (int(newHashLen) + hashSlabMask) >> hashSlabShift
	if newHashSlabs < 1 {
		newHashSlabs = 1
	}
	if newHashSlabs < len(mrb.hashSlabs) {
		clear(mrb.hashSlabs[newHashSlabs:])
		mrb.hashSlabs = mrb.hashSlabs[:newHashSlabs]
	}
	mrb.hashLen = newHashLen
	stateHashSlabs[mrb.stateID] = mrb.hashSlabs

	mrb.hashNurseryFree = mrb.hashNurseryFree[:0]
	liveHashNursery := 0
	for slot := hashStart; slot <= lastLiveHash; slot++ {
		h := &mrb.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask]
		if h.val == 0 {
			mrb.hashNurseryFree = append(mrb.hashNurseryFree, slot)
			continue
		}
		rel := slot - hashStart
		if mrb.hashGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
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
				mrb.freeHashIx(h.ixIdx)
			}
			*h = RHash{}
			mrb.gcLive--
			mrb.hashNurseryFree = append(mrb.hashNurseryFree, slot)
		} else {
			liveHashNursery++
		}
	}

	mrb.gcAllocSinceGC = 0
	mrb.intr.And(^uint32(intrGC))

	if mrb.promoteSurvivors(liveNursery + liveObjNursery + liveStrNursery + liveAryNursery + liveHashNursery) {
		mrb.FullGC()
	}
}

// What an application sets up during its first requests (caches, memoized
// values, classes loaded late) lives on in the nursery, and every minor
// collection marks it again. When that many objects survive that many
// collections in a row, a full collection makes them old.
const (
	nurseryPromoteLive  = 4096
	nurseryPromoteAfter = 8
)

// promoteSurvivors reports whether the live objects of the nursery should be
// made old now. The wait doubles each time, so that a program whose
// survivors keep changing pays for few full collections.
func (mrb *MrbState) promoteSurvivors(live int) bool {
	if live >= 65536 {
		return true
	}
	if live < nurseryPromoteLive {
		mrb.gcSurvived = 0
		return false
	}
	mrb.gcSurvived++
	if mrb.gcSurvived < max(mrb.gcPromoteAfter, nurseryPromoteAfter) {
		return false
	}
	mrb.gcPromoteAfter = 2 * mrb.gcSurvived
	return true
}

// How many dead objects of a type a minor collection keeps for reuse. A
// Rails request makes ~10,000 objects, 40% of them Arrays and 30% Strings,
// and a collection runs every 131,072: with 16,384 two thirds of the Arrays
// came from Go's allocator.
const (
	maxNurseryFreePool    = 131072
	maxNurseryFreeStrPool = 131072
)

func (mrb *MrbState) recycleNurseryObj(b *RBasic, start, n uint32) {
	switch b.tt {
	case MrbTTProc:
		p := (*RProc)(unsafe.Pointer(b))
		if p.flags&procInPE != 0 {
			if p.env != nil && uintptr(unsafe.Pointer(p.env)) == uintptr(unsafe.Pointer(p))+unsafe.Offsetof(procEnv{}.e) {
				pe := (*procEnv)(unsafe.Pointer(p))
				eVal := pe.e.val
				eID := uint32(eVal >> 8)
				eDead := eVal == 0 || (eID >= start && eID < n && mrb.gcMarks[(eID-start)>>6]&(uint64(1)<<((eID-start)&63)) == 0)
				if eDead && len(mrb.freePE)+len(mrb.pendingFreePE) < maxNurseryFreePool {
					mrb.pendingFreePE = append(mrb.pendingFreePE, pe)
				}
			}
		} else if len(mrb.freeProcs) < maxNurseryFreePool {
			*p = RProc{}
			mrb.freeProcs = append(mrb.freeProcs, p)
		}
	case MrbTTEnv:
		e := (*REnv)(unsafe.Pointer(b))
		if e.flags&envInPE == 0 && len(mrb.freeEnvs) < maxNurseryFreePool {
			*e = REnv{}
			mrb.freeEnvs = append(mrb.freeEnvs, e)
		}
	}
}
