//go:build gc_verify

package pure

import (
	"fmt"
	"reflect"
	"strings"
	"unsafe"
)

const gcVerifyEnabled = true

type verifyMarker struct {
	objs       []*RBasic
	marks      []uint64
	objSlabs   []*[objSlabSize]RObject
	objLen     uint32
	objMarks   []uint64
	strSlabs   []*[strSlabSize]RString
	strLen     uint32
	strMarks   []uint64
	arySlabs   []*[arySlabSize]RArray
	aryLen     uint32
	aryMarks   []uint64
	hashSlabs  []*[hashSlabSize]RHash
	hashLen    uint32
	hashMarks  []uint64
	gray       []uint32
	sid        uint16
	parent     []uint32
	label      []string
	objParent  []uint32
	objLabel   []string
	strParent  []uint32
	strLabel   []string
	aryParent  []uint32
	aryLabel   []string
	hashParent []uint32
	hashLabel  []string
}

func (vm *verifyMarker) markID(id, from uint32, edge string) {
	if id&objSlabIDBit != 0 {
		slot := id &^ objSlabIDBit
		if slot == 0 || slot >= vm.objLen || vm.objSlabs[slot>>objSlabShift][slot&objSlabMask].val == 0 {
			return
		}
		w, bit := slot>>6, uint64(1)<<(slot&63)
		if vm.objMarks[w]&bit == 0 {
			vm.objMarks[w] |= bit
			vm.objParent[slot] = from
			vm.objLabel[slot] = edge
			vm.gray = append(vm.gray, id)
		}
		return
	}
	if id&strSlabIDBit != 0 {
		slot := id &^ strSlabIDBit
		if slot == 0 || slot >= vm.strLen || vm.strSlabs[slot>>strSlabShift][slot&strSlabMask].val == 0 {
			return
		}
		w, bit := slot>>6, uint64(1)<<(slot&63)
		if vm.strMarks[w]&bit == 0 {
			vm.strMarks[w] |= bit
			vm.strParent[slot] = from
			vm.strLabel[slot] = edge
			vm.gray = append(vm.gray, id)
		}
		return
	}
	if id&arySlabIDBit != 0 {
		slot := id &^ arySlabIDBit
		if slot == 0 || slot >= vm.aryLen || vm.arySlabs[slot>>arySlabShift][slot&arySlabMask].val == 0 {
			return
		}
		w, bit := slot>>6, uint64(1)<<(slot&63)
		if vm.aryMarks[w]&bit == 0 {
			vm.aryMarks[w] |= bit
			vm.aryParent[slot] = from
			vm.aryLabel[slot] = edge
			vm.gray = append(vm.gray, id)
		}
		return
	}
	if id&hashSlabIDBit != 0 {
		slot := id &^ hashSlabIDBit
		if slot == 0 || slot >= vm.hashLen || vm.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask].val == 0 {
			return
		}
		w, bit := slot>>6, uint64(1)<<(slot&63)
		if vm.hashMarks[w]&bit == 0 {
			vm.hashMarks[w] |= bit
			vm.hashParent[slot] = from
			vm.hashLabel[slot] = edge
			vm.gray = append(vm.gray, id)
		}
		return
	}
	if id == 0 || int(id) >= len(vm.objs) || vm.objs[id] == nil {
		return
	}
	w, bit := id>>6, uint64(1)<<(id&63)
	if vm.marks[w]&bit == 0 {
		vm.marks[w] |= bit
		vm.parent[id] = from
		vm.label[id] = edge
		vm.gray = append(vm.gray, id)
	}
}

func (vm *verifyMarker) markVal(v Value, from uint32, edge string) {
	if v != 0 && v&7 == 0 && uint16(v>>52) == vm.sid {
		vm.markID(uint32(v>>8), from, edge)
	}
}

func (vm *verifyMarker) markBasic(b *RBasic, from uint32, edge string) {
	if b != nil {
		vm.markVal(b.val, from, edge)
	}
}

func (vm *verifyMarker) markClass(c *RClass, from uint32, edge string) {
	if c != nil {
		vm.markVal(c.val, from, edge)
	}
}

func (vm *verifyMarker) markProc(p *RProc, from uint32, edge string) {
	if p != nil {
		vm.markVal(p.val, from, edge)
	}
}

func (vm *verifyMarker) markEnv(e *REnv, from uint32, edge string) {
	if e != nil {
		vm.markVal(e.val, from, edge)
	}
}

func (vm *verifyMarker) markVals(vs []Value, from uint32, edge string) {
	for _, v := range vs {
		vm.markVal(v, from, edge)
	}
}

func (vm *verifyMarker) markIV(t ivTable, from uint32, edge string) {
	vm.markVals(t.vals, from, edge)
}

func (mrb *MrbState) verifyMinorGC(start, n uint32) {
	mrb.verifyNoSlabs()
	total := len(mrb.objs)
	objTotal := mrb.objLen
	strTotal := mrb.strLen
	aryTotal := mrb.aryLen
	hashTotal := mrb.hashLen
	if total <= 1 && objTotal <= 1 && strTotal <= 1 && aryTotal <= 1 {
		return
	}
	vm := verifyMarker{
		objs:       mrb.objs,
		marks:      make([]uint64, (total+63)/64),
		objSlabs:   mrb.objSlabs,
		objLen:     objTotal,
		objMarks:   make([]uint64, (int(objTotal)+63)/64),
		strSlabs:   mrb.strSlabs,
		strLen:     strTotal,
		strMarks:   make([]uint64, (int(strTotal)+63)/64),
		arySlabs:   mrb.arySlabs,
		aryLen:     aryTotal,
		aryMarks:   make([]uint64, (int(aryTotal)+63)/64),
		hashSlabs:  mrb.hashSlabs,
		hashLen:    hashTotal,
		hashMarks:  make([]uint64, (int(hashTotal)+63)/64),
		sid:        mrb.stateID,
		parent:     make([]uint32, total),
		label:      make([]string, total),
		objParent:  make([]uint32, objTotal),
		objLabel:   make([]string, objTotal),
		strParent:  make([]uint32, strTotal),
		strLabel:   make([]string, strTotal),
		aryParent:  make([]uint32, aryTotal),
		aryLabel:   make([]string, aryTotal),
		hashParent: make([]uint32, hashTotal),
		hashLabel:  make([]string, hashTotal),
	}

	markContext := func(c *Context, tag string) {
		if c == nil {
			return
		}
		top := 0
		for i := 0; i <= c.ci && i < len(c.cis); i++ {
			ci := c.cis[i]
			if ci == nil {
				continue
			}
			vm.markProc(ci.proc, 0, tag+".ci.proc")
			vm.markProc(ci.blk, 0, tag+".ci.blk")
			vm.markProc(ci.lazyP, 0, tag+".ci.lazyP")
			vm.markEnv(ci.env, 0, tag+".ci.env")
			vm.markClass(ci.tc, 0, tag+".ci.tc")
			vm.markVals(ci.kwbuf, 0, tag+".ci.kwbuf")
			vm.markVal(ci.svar.v, 0, tag+".ci.svar")
			for _, u := range ci.using {
				vm.markClass(u, 0, tag+".ci.using")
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
		vm.markVals(c.stack[:top], 0, tag+".stack")
		vm.markVals(c.enumRoots, 0, tag+".enumRoots")
		for _, pe := range c.freePE {
			vm.markBasic(&pe.p.RBasic, 0, tag+".freePE.p")
			vm.markBasic(&pe.e.RBasic, 0, tag+".freePE.e")
		}
		for _, list := range c.freeAotEnv {
			for _, env := range list {
				if env != nil {
					vm.markVals(env.R, 0, tag+".freeAotEnv.R")
					vm.markVal(env.Ary, 0, tag+".freeAotEnv.Ary")
				}
			}
		}
		for _, bp := range c.freeAotBlk {
			if bp != nil {
				vm.markBasic(&bp.p.RBasic, 0, tag+".freeAotBlk")
			}
		}
		if c.fib != nil {
			vm.markBasic(&c.fib.RBasic, 0, tag+".fib")
		}
	}

	vm.markVal(mrb.topSelf, 0, "mrb.topSelf")
	vm.markBasic(mrb.exc, 0, "mrb.exc")
	vm.markIV(mrb.globals, 0, "mrb.globals")
	vm.markVals(mrb.atExit, 0, "mrb.atExit")
	vm.markVals(mrb.finalizers, 0, "mrb.finalizers")
	for _, v := range mrb.fstrings {
		vm.markVal(v, 0, "mrb.fstrings")
	}
	for _, p := range mrb.symProcs {
		vm.markVal(p.Value(), 0, "mrb.symProcs")
	}
	if mrb.emptyKw != 0 {
		vm.markVal(mrb.emptyKw, 0, "mrb.emptyKw")
	}
	if mrb.emptyRest != 0 {
		vm.markVal(mrb.emptyRest, 0, "mrb.emptyRest")
	}
	vm.markVals(mrb.kwScratch, 0, "mrb.kwScratch")
	vm.markVals(mrb.argScratch, 0, "mrb.argScratch")
	if mrb.fl.active {
		vm.markVals(mrb.fl.args, 0, "mrb.fl.args")
		vm.markVal(mrb.fl.blk, 0, "mrb.fl.blk")
	}
	for _, b := range mrb.inspecting {
		vm.markBasic(b, 0, "mrb.inspecting")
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
		vm.markClass(c, 0, "mrb.coreClass")
	}
	for _, c := range mrb.classmap {
		vm.markClass(c, 0, "mrb.classmap")
	}
	for c := range mrb.autoloads {
		vm.markClass(c, 0, "mrb.autoloads")
	}
	for k := range mrb.constLocs {
		vm.markClass(k.cls, 0, "mrb.constLocs")
	}
	vm.markVals(mrb.relitVals, 0, "mrb.relitVals")
	for _, id := range mrb.gcArena {
		vm.markID(id, 0, "mrb.gcArena")
	}
	for id, cnt := range mrb.gcReg {
		if cnt > 0 {
			vm.markID(id, 0, "mrb.gcReg")
		}
	}
	markContext(mrb.rootC, "rootC")
	if mrb.c != mrb.rootC {
		markContext(mrb.c, "c")
	}
	for f := range mrb.fibers {
		if f != nil && f.status != FiberSuspended {
			vm.markBasic(&f.RBasic, 0, "mrb.fibers")
		}
	}
	for h := range mrb.url.helpers {
		vm.markVal(h, 0, "mrb.url.helpers")
	}
	vm.markVals(mrb.asset.roots, 0, "mrb.asset.roots")
	vm.markClass(mrb.threads.stopClass, 0, "mrb.threads.stopClass")
	for _, th := range mrb.threads.live {
		if th != nil {
			vm.markVal(th.obj, 0, "th.obj")
			vm.markVal(th.result, 0, "th.result")
			vm.markVals(th.start, 0, "th.start")
			if re, ok := th.err.(*RubyError); ok {
				vm.markBasic(re.exc, 0, "th.err")
			}
			if th.fiber != nil {
				vm.markBasic(&th.fiber.RBasic, 0, "th.fiber")
			}
			if re, ok := th.raised.(*RubyError); ok {
				vm.markBasic(re.exc, 0, "th.raised")
			}
			th.stack.gcMark(
				func(v Value) { vm.markVal(v, 0, "th.stack") },
				func(b *RBasic) { vm.markBasic(b, 0, "th.stack") },
				func(vs []Value) { vm.markVals(vs, 0, "th.stack") },
				func(c *Context) { markContext(c, "th.stack.ctx") },
				func(id uint32) { vm.markID(id, 0, "th.stack") },
			)
			for _, id := range th.arena {
				vm.markID(id, 0, "th.arena")
			}
		}
	}
	for s := range mrb.parkedStacks {
		s.gcMark(
			func(v Value) { vm.markVal(v, 0, "parked") },
			func(b *RBasic) { vm.markBasic(b, 0, "parked") },
			func(vs []Value) { vm.markVals(vs, 0, "parked") },
			func(c *Context) { markContext(c, "parked.ctx") },
			func(id uint32) { vm.markID(id, 0, "parked") },
		)
	}
	if aot := mrb.aot; aot != nil {
		vm.markClass(aot.breakClass, 0, "aot.breakClass")
		vm.markClass(aot.returnClass, 0, "aot.returnClass")
		vm.markVal(aot.unwindMsg, 0, "aot.unwindMsg")
		vm.markVals(aot.argBuf, 0, "aot.argBuf")
		if aot.topCx != nil {
			vm.markVal(aot.topCx.DefTarget, 0, "aot.topCx.DefTarget")
			for cr := aot.topCx.Cref; cr != nil; cr = cr.Up {
				vm.markVal(cr.Class, 0, "aot.topCx.Cref")
			}
		}
		for sc := aot.scope; sc != nil; sc = sc.prev {
			vm.markVal(sc.class, 0, "aot.scope")
		}
		for _, pt := range aot.pkgTables {
			if pt != nil {
				vm.markVals(pt.Strs, 0, "aot.pkg.Strs")
				pt.eachIC(func(ic *AotIC) {
					vm.markClass(ic.cls, 0, "aot.ic.cls")
					vm.markClass(ic.owner, 0, "aot.ic.owner")
					vm.markProc(ic.m.Proc, 0, "aot.ic.m.Proc")
					if ic.ext != nil {
						if e := ic.ext.init; e != nil {
							vm.markClass(e.cls, 0, "aot.ic.ext.cls")
							vm.markClass(e.owner, 0, "aot.ic.ext.owner")
							vm.markProc(e.m.Proc, 0, "aot.ic.ext.Proc")
						}
						vm.markVal(ic.ext.cc.val, 0, "aot.ic.ext.cc.val")
						for cr := ic.ext.cc.cref; cr != nil; cr = cr.Up {
							vm.markVal(cr.Class, 0, "aot.ic.ext.cc.cref")
						}
						vm.markClass(ic.ext.mc.base, 0, "aot.ic.ext.mc.base")
						vm.markVal(ic.ext.mc.val, 0, "aot.ic.ext.mc.val")
					}
				})
			}
		}
		for i := range aot.mcache {
			e := &aot.mcache[i]
			vm.markClass(e.cls, 0, "aot.mcache.cls")
			vm.markClass(e.owner, 0, "aot.mcache.owner")
			vm.markProc(e.m.Proc, 0, "aot.mcache.Proc")
		}
		for i := range aot.slots {
			vm.markClass(aot.slots[i].cls, 0, "aot.slots")
		}
		for i := range aot.core {
			vm.markClass(aot.core[i].cls, 0, "aot.core")
		}
		for i := range aot.idx {
			vm.markClass(aot.idx[i].cls, 0, "aot.idx")
		}
		for i := range aot.consts {
			e := &aot.consts[i]
			vm.markVal(e.val, 0, "aot.consts.val")
			for cr := e.cref; cr != nil; cr = cr.Up {
				vm.markVal(cr.Class, 0, "aot.consts.cref")
			}
		}
	}

	irepSeen := make(map[*Irep]bool, 256)
	var markIrep func(ir *Irep, from uint32)
	markIrep = func(ir *Irep, from uint32) {
		if ir == nil || irepSeen[ir] {
			return
		}
		irepSeen[ir] = true
		if cd := mrb.irepCode(ir); cd != nil {
			for i := range cd.fstr {
				vm.markVal(cd.fstr[i].v, from, "irep.fstr")
			}
			for i := range cd.constc {
				vm.markVal(cd.constc[i].val, from, "irep.constc.val")
				vm.markProc(cd.constc[i].scope, from, "irep.constc.scope")
			}
			for i := range cd.sites {
				s := &cd.sites[i]
				vm.markClass(s.cls, from, "irep.site.cls")
				vm.markClass(s.owner, from, "irep.site.owner")
				vm.markProc(s.m.Proc, from, "irep.site.Proc")
				if s.ext != nil {
					vm.markClass(s.ext.initFor, from, "irep.site.ext.initFor")
					vm.markClass(s.ext.initOwner, from, "irep.site.ext.initOwner")
					vm.markProc(s.ext.initM.Proc, from, "irep.site.ext.initM")
					for j := uint8(0); j < s.ext.picLen; j++ {
						pe := &s.ext.pic[j]
						vm.markClass(pe.cls, from, "irep.site.pic.cls")
						vm.markClass(pe.owner, from, "irep.site.pic.owner")
						vm.markProc(pe.m.Proc, from, "irep.site.pic.Proc")
					}
				}
			}
		}
		for _, sub := range ir.Reps {
			markIrep(sub, from)
		}
	}

	var reflectSeen map[uintptr]bool
	for len(vm.gray) > 0 {
		id := vm.gray[len(vm.gray)-1]
		vm.gray = vm.gray[:len(vm.gray)-1]
		if id&objSlabIDBit != 0 {
			o := mrb.objAt(id)
			if o.val == 0 {
				continue
			}
			vm.markID(o.classID, id, "obj.c")
			vm.markVals(mrb.objVals(o), id, "obj.iv")
			continue
		}
		if id&strSlabIDBit != 0 {
			s := mrb.strAt(id)
			if s.val == 0 {
				continue
			}
			vm.markID(s.classID, id, "str.c")
			if s.hasGenericIV {
				vm.markIV(mrb.basicIV(&s.RBasic), id, "str.iv")
			}
			continue
		}
		if id&arySlabIDBit != 0 {
			a := mrb.aryAt(id)
			if a.val == 0 {
				continue
			}
			vm.markID(a.classID, id, "ary.c")
			if a.hasGenericIV {
				vm.markIV(mrb.basicIV(&a.RBasic), id, "ary.iv")
			}
			vm.markVals(mrb.arySlice(a), id, "ary.a")
			continue
		}
		if id&hashSlabIDBit != 0 {
			h := mrb.hashAt(id)
			if h.val == 0 {
				continue
			}
			vm.markID(h.classID, id, "hash.c")
			if h.hasGenericIV {
				vm.markIV(mrb.basicIV(&h.RBasic), id, "hash.iv")
			}
			ents := mrb.hashEntries(h)
			for i := range ents {
				vm.markVal(ents[i].k, id, "hash.k")
				vm.markVal(ents[i].v, id, "hash.v")
			}
			vm.markVal(h.ifnone, id, "hash.ifnone")
			if h.defProcID != 0 {
				vm.markID(h.defProcID, id, "hash.defProc")
			}
			continue
		}
		b := vm.objs[id]
		if b == nil {
			continue
		}
		vm.markID(b.classID, id, "obj.c")
		vm.markIV(mrb.basicIV(b), id, "obj.iv")
		switch b.tt {
		case MrbTTClass, MrbTTModule, MrbTTSClass, MrbTTIClass:
			c := (*RClass)(unsafe.Pointer(b))
			vm.markClass(c.super, id, "class.super")
			vm.markVal(c.attached, id, "class.attached")
			vm.markClass(c.refinedTarget, id, "class.refinedTarget")
			for k, v := range c.refinements {
				vm.markClass(k, id, "class.ref.k")
				vm.markClass(v, id, "class.ref.v")
			}
			if c.mt != nil {
				c.mt.each(func(_ MrbSym, m Method) {
					vm.markProc(m.Proc, id, "class.mt")
				})
			}
			for i := 0; i < int(c.resolvedInlineLen); i++ {
				rm := c.resolvedInline[i].r
				vm.markProc(rm.m.Proc, id, "class.resolvedInline.Proc")
				vm.markClass(rm.owner, id, "class.resolvedInline.owner")
			}
			for _, rm := range c.resolved {
				vm.markProc(rm.m.Proc, id, "class.resolved.Proc")
				vm.markClass(rm.owner, id, "class.resolved.owner")
			}
		case MrbTTProc:
			p := (*RProc)(unsafe.Pointer(b))
			vm.markProc(p.upper, id, "proc.upper")
			vm.markEnv(p.env, id, "proc.env")
			vm.markClass(p.tc, id, "proc.tc")
			if p.curry != nil {
				vm.markProc(p.curry.orig, id, "proc.curry.orig")
				vm.markVals(p.curry.given, id, "proc.curry.given")
			}
			for _, r := range p.refinements {
				vm.markClass(r, id, "proc.ref")
			}
			if p.aot != nil {
				vm.markVal(p.aot.self, id, "proc.aot.self")
				if p.aot.cx != nil {
					vm.markVal(p.aot.cx.DefTarget, id, "proc.aot.cx.DefTarget")
					for cr := p.aot.cx.Cref; cr != nil; cr = cr.Up {
						vm.markVal(cr.Class, id, "proc.aot.cx.Cref")
					}
				}
				for env := p.aot.env; env != nil; env = env.Up {
					vm.markVals(env.R, id, "proc.aot.env.R")
					vm.markVal(env.Ary, id, "proc.aot.env.Ary")
					for _, bp := range env.blocks {
						if bp != nil {
							vm.markBasic(&bp.p.RBasic, id, "proc.aot.env.blk")
						}
					}
				}
			}
			markIrep(p.irep, id)
		case MrbTTEnv:
			e := (*REnv)(unsafe.Pointer(b))
			vm.markVals(e.heap, id, "env.heap")
			vm.markClass(e.tc, id, "env.tc")
			if e.pe != nil {
				vm.markBasic(&e.pe.p.RBasic, id, "env.pe")
			}
		case MrbTTRange:
			r := (*RRange)(unsafe.Pointer(b))
			vm.markVal(r.beg, id, "range.beg")
			vm.markVal(r.end, id, "range.end")
		case MrbTTException:
			e := (*RException)(unsafe.Pointer(b))
			vm.markVal(e.mesg, id, "exc.mesg")
			vm.markVal(e.backtrace, id, "exc.backtrace")
			vm.markVal(e.locations, id, "exc.locations")
			vm.markVal(e.throwTag, id, "exc.throwTag")
			vm.markVal(e.throwVal, id, "exc.throwVal")
		case MrbTTBreak:
			br := (*RBreak)(unsafe.Pointer(b))
			vm.markVal(br.val, id, "break.val")
		case MrbTTFiber:
			f := (*RFiber)(unsafe.Pointer(b))
			vm.markProc(f.body, id, "fiber.body")
			vm.markVal(f.storage, id, "fiber.storage")
			vm.markVal(f.threadLocals, id, "fiber.threadLocals")
			markContext(f.cxt, "fiber.cxt")
			if f.parked != nil {
				f.parked.gcMark(
					func(v Value) { vm.markVal(v, id, "fiber.parked") },
					func(b *RBasic) { vm.markBasic(b, id, "fiber.parked") },
					func(vs []Value) { vm.markVals(vs, id, "fiber.parked") },
					func(c *Context) { markContext(c, "fiber.parked.ctx") },
					func(pid uint32) { vm.markID(pid, id, "fiber.parked") },
				)
			}
		case MrbTTCData:
			d := (*RData)(unsafe.Pointer(b))
			if _, ok := d.Data.(GCLeaf); ok {
				// no Values, or weak ones
			} else if m, ok := d.Data.(gcMarker); ok {
				m.gcMark(func(v Value) { vm.markVal(v, id, "rdata.gcMarker") })
			} else if m, ok := d.Data.(GCMarker); ok {
				m.GCMark(func(v Value) { vm.markVal(v, id, "rdata.GCMarker") })
			} else if d.Data != nil {
				if plan := getReflectPlan(reflect.TypeOf(d.Data)); plan.hasValue {
					if reflectSeen == nil {
						reflectSeen = make(map[uintptr]bool)
					}
					markReflectWithPlan(reflect.ValueOf(d.Data), plan, func(v Value) { vm.markVal(v, id, "rdata.reflect") }, reflectSeen)
				}
			}
		}
	}

	for id := start; id < n; id++ {
		if mrb.objs[id] == nil {
			continue
		}
		if vm.marks[id>>6]&(uint64(1)<<(id&63)) != 0 {
			rel := id - start
			if mrb.gcMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
				var hops []string
				cur := id
				for step := 0; step < 16 && cur != 0; step++ {
					if cur&objSlabIDBit != 0 {
						s := cur &^ objSlabIDBit
						hops = append(hops, fmt.Sprintf("obj%d<-%s", s, vm.objLabel[s]))
						cur = vm.objParent[s]
					} else if cur&strSlabIDBit != 0 {
						s := cur &^ strSlabIDBit
						hops = append(hops, fmt.Sprintf("str%d<-%s", s, vm.strLabel[s]))
						cur = vm.strParent[s]
					} else {
						hops = append(hops, fmt.Sprintf("%d(tt=%d)<-%s", cur, mrb.objs[cur].tt, vm.label[cur]))
						cur = vm.parent[cur]
					}
				}
				panic(fmt.Sprintf("MinorGC missed live nursery object id=%d tt=%d path=%s", id, mrb.objs[id].tt, strings.Join(hops, " ")))
			}
		}
	}
	objStart := mrb.objNurseryStart
	for slot := objStart; slot < objTotal; slot++ {
		if mrb.objSlabs[slot>>objSlabShift][slot&objSlabMask].val == 0 {
			continue
		}
		if vm.objMarks[slot>>6]&(uint64(1)<<(slot&63)) != 0 {
			rel := slot - objStart
			if mrb.objGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
				var hops []string
				cur := objSlabIDBit | slot
				for step := 0; step < 16 && cur != 0; step++ {
					if cur&objSlabIDBit != 0 {
						s := cur &^ objSlabIDBit
						hops = append(hops, fmt.Sprintf("obj%d<-%s", s, vm.objLabel[s]))
						cur = vm.objParent[s]
					} else if cur&strSlabIDBit != 0 {
						s := cur &^ strSlabIDBit
						hops = append(hops, fmt.Sprintf("str%d<-%s", s, vm.strLabel[s]))
						cur = vm.strParent[s]
					} else {
						hops = append(hops, fmt.Sprintf("%d(tt=%d)<-%s", cur, mrb.objs[cur].tt, vm.label[cur]))
						cur = vm.parent[cur]
					}
				}
				panic(fmt.Sprintf("MinorGC missed live nursery RObject slot=%d path=%s", slot, strings.Join(hops, " ")))
			}
		}
	}
	strStart := mrb.strNurseryStart
	for slot := strStart; slot < strTotal; slot++ {
		if mrb.strSlabs[slot>>strSlabShift][slot&strSlabMask].val == 0 {
			continue
		}
		if vm.strMarks[slot>>6]&(uint64(1)<<(slot&63)) != 0 {
			rel := slot - strStart
			if mrb.strGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
				var hops []string
				cur := strSlabIDBit | slot
				for step := 0; step < 16 && cur != 0; step++ {
					if cur&objSlabIDBit != 0 {
						s := cur &^ objSlabIDBit
						hops = append(hops, fmt.Sprintf("obj%d<-%s", s, vm.objLabel[s]))
						cur = vm.objParent[s]
					} else if cur&strSlabIDBit != 0 {
						s := cur &^ strSlabIDBit
						hops = append(hops, fmt.Sprintf("str%d<-%s", s, vm.strLabel[s]))
						cur = vm.strParent[s]
					} else {
						hops = append(hops, fmt.Sprintf("%d(tt=%d)<-%s", cur, mrb.objs[cur].tt, vm.label[cur]))
						cur = vm.parent[cur]
					}
				}
				panic(fmt.Sprintf("MinorGC missed live nursery RString slot=%d path=%s", slot, strings.Join(hops, " ")))
			}
		}
	}
	aryStart := mrb.aryNurseryStart
	for slot := aryStart; slot < aryTotal; slot++ {
		if mrb.arySlabs[slot>>arySlabShift][slot&arySlabMask].val == 0 {
			continue
		}
		if vm.aryMarks[slot>>6]&(uint64(1)<<(slot&63)) != 0 {
			rel := slot - aryStart
			if mrb.aryGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
				panic(fmt.Sprintf("MinorGC missed live nursery RArray slot=%d label=%s", slot, vm.aryLabel[slot]))
			}
		}
	}
	hashStart := mrb.hashNurseryStart
	for slot := hashStart; slot < hashTotal; slot++ {
		if mrb.hashSlabs[slot>>hashSlabShift][slot&hashSlabMask].val == 0 {
			continue
		}
		if vm.hashMarks[slot>>6]&(uint64(1)<<(slot&63)) != 0 {
			rel := slot - hashStart
			if mrb.hashGCMarks[rel>>6]&(uint64(1)<<(rel&63)) == 0 {
				panic(fmt.Sprintf("MinorGC missed live nursery RHash slot=%d label=%s", slot, vm.hashLabel[slot]))
			}
		}
	}
}
