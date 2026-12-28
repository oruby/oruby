// Running bytecode and calling Ruby from Go.
// Port of: src/vm.c (mrb_funcall, mrb_yield, mrb_top_run), src/load.c (mrb_load_irep)

package pure

import (
	"fmt"
	"os"
)

// LoadIrepBytes reads a .mrb image and runs it at the top level
// (mrb_load_irep_buf).
func (mrb *MrbState) LoadIrepBytes(bin []byte) (Value, error) {
	lb, err := ReadIrep(mrb.SymbolTable, bin)
	if err != nil {
		return nilValue, err
	}
	return mrb.RunIrep(lb.Irep)
}

// LoadIrepFile reads and runs a .mrb file.
func (mrb *MrbState) LoadIrepFile(path string) (Value, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nilValue, err
	}
	return mrb.LoadIrepBytes(b)
}

// RunIrep runs a top-level irep with self = main (mrb_top_run).
func (mrb *MrbState) RunIrep(ir *Irep) (Value, error) {
	p := mrb.procAlloc(ir)
	p.tc = mrb.objectClass
	p.flags |= procScope
	return mrb.TopRun(p, mrb.topSelf)
}

// TopRun runs proc p with the given self as a top-level program.
func (mrb *MrbState) TopRun(p *RProc, self Value) (Value, error) {
	c := mrb.c
	var ci *CallInfo
	saved := c.ci
	// frame 0 is free only when no compiled code runs there either: a file
	// a compiled program requires runs in a frame of its own, or the source
	// frames (caller, require_relative, __dir__) put the compiled caller in
	// front of it
	root := c.ci == 0 && c.cis[0].proc == nil && len(c.aotFrames) == 0 && !aotLazyFrames()
	if root {
		ci = c.cis[0]
		*ci = CallInfo{proc: p, tc: mrb.objectClass}
	} else {
		var ok bool
		ci, ok = mrb.cipush(frameTop(c.cis[c.ci]), cinfoSkip, mrb.objectClass, p, nil, 0, 0)
		if !ok {
			return nilValue, mrb.takeError()
		}
	}
	n := int(p.irep.Nregs)
	c.stackExtend(ci.base, n+1)
	clear(c.stack[ci.base : ci.base+n])
	c.stack[ci.base] = self
	ci.pc = 0
	v := mrb.vmExec()
	// (a frame pushed here, the VM popped; with lazy source frames, frame 0
	// is the compiled program's)
	if root || saved == 0 && !aotLazyFrames() {
		// the root frame stays for the next run, emptied; its env is closed
		// first, as cipop does, so an at_exit block or finalizer keeps the
		// program's locals
		c.ci = 0
		if e := c.cis[0].env; e != nil {
			e.bidx = ciBidx(c.cis[0])
			c.releaseEnv(mrb, e)
		}
		c.cis[0].proc = nil
		c.cis[0].blk = nil
		c.cis[0].env = nil
		clear(c.stack[:min(len(c.stack), n+1)])
	} else {
		c.ci = saved
	}
	if err := mrb.takeError(); err != nil {
		return nilValue, err
	}
	return v, nil
}

// Funcall calls a method by name (mrb_funcall).
func (mrb *MrbState) Funcall(self Value, name string, args ...Value) (Value, error) {
	return mrb.FuncallArgv(self, mrb.Intern(name), args, nil)
}

// FuncallWithBlock calls a method by name; if the last arg is a Proc Value it
// is passed as the block.
func (mrb *MrbState) FuncallWithBlock(self Value, name string, args ...any) (Value, error) {
	var blk *RProc
	n := len(args)
	if n > 0 {
		if v, ok := args[n-1].(Value); ok && v.Type() == MrbTTProc {
			blk = v.proc()
			args = args[:n-1]
		}
	}
	vals := make([]Value, len(args))
	for i, a := range args {
		vals[i] = mrb.Value(a)
	}
	return mrb.FuncallArgv(self, mrb.Intern(name), vals, blk)
}

// FuncallArgv calls method mid with args and an optional block
// (mrb_funcall_with_block). An exception comes back as a *RubyError.
func (mrb *MrbState) FuncallArgv(self Value, mid MrbSym, args []Value, blk *RProc) (Value, error) {
	m, owner := mrb.FindMethod(mrb.ClassOf(self), mid)
	return mrb.callFoundMethod(self, mid, m, owner, args, blk)
}

func (mrb *MrbState) FuncallArgvKw(self Value, mid MrbSym, args []Value, kw Value, blk *RProc) (Value, error) {
	m, owner := mrb.FindMethod(mrb.ClassOf(self), mid)
	return mrb.callFoundMethodKw(self, mid, m, owner, args, kw, blk)
}

func (mrb *MrbState) callFoundMethod(self Value, mid MrbSym, m Method, owner *RClass, args []Value, blk *RProc) (Value, error) {
	return mrb.callFoundMethodKw(self, mid, m, owner, args, nilValue, blk)
}

func (mrb *MrbState) callFoundMethodKw(self Value, mid MrbSym, m Method, owner *RClass, args []Value, kw Value, blk *RProc) (Value, error) {
	if rbProfEnabled {
		rbProfPollCaller(mrb)
	}
	c := mrb.c
	saved := c.ci
	cur := c.cis[c.ci]
	argc := len(args)
	cc := uint16(argc)
	if argc >= callMaxArgs {
		cc = callMaxArgs
	}
	hasKw := kw.Type() == MrbTTHash && kw.hash().size() > 0
	if hasKw {
		cc |= callMaxArgs << 4
	}
	ci, ok := mrb.cipush(frameTop(cur), cinfoDirect, owner, nil, blk, mid, cc)
	if !ok {
		c.ci = saved
		return nilValue, mrb.takeError()
	}
	c.stackExtend(ci.base, argc+4)
	regs := c.stack[ci.base:]
	regs[0] = self
	blkv := nilValue
	if blk != nil {
		blkv = blk.Value()
	}
	var pos int
	if argc >= callMaxArgs {
		regs[1] = mrb.AryNewFrom(append([]Value(nil), args...))
		pos = 2
	} else {
		copy(regs[1:], args)
		pos = argc + 1
	}
	if hasKw {
		regs[pos] = kw
		pos++
	}
	regs[pos] = blkv
	if !m.Defined() {
		var err error
		m, owner, err = mrb.prepareMissing(ci, self, mid, false)
		if err != nil {
			c.ci = saved
			return nilValue, err
		}
		ci.tc = owner
	}
	return mrb.runFrame(ci, m, self, saved)
}

// runFrame runs method m in the frame ci that Go pushed.
func (mrb *MrbState) runFrame(ci *CallInfo, m Method, self Value, saved int) (Value, error) {
	if opStatEnabled {
		opStatPaths[pathRunFrame]++
	}
	c := mrb.c
	if m.name != 0 && ci.mid != mrb.sym.methodMissing {
		ci.mid = m.name
	}
	if m.Proc != nil && !m.Proc.isGo() {
		ci.proc, ci.cd = m.Proc, nil
		n := int(m.Proc.irep.Nregs)
		c.stackExtend(ci.base, n+1)
		ci.pc = 0
		v := mrb.vmExec()
		mrb.c.ci = saved
		if err := mrb.takeError(); err != nil {
			return nilValue, err
		}
		return v, nil
	}
	fn := m.Func
	if fn == nil {
		fn = m.Proc.fn
		ci.proc, ci.cd = m.Proc, nil
	}
	if m.Func != nil {
		if err := mrb.checkArgc(ci, m.Aspec, m.aot); err != nil {
			c.ci = saved
			return nilValue, err
		}
	}
	var v Value
	if m.isNoPanic() {
		v = fn(mrb, self)
		if rbProfEnabled {
			rbProfPollGo(mrb, 0)
		}
	} else {
		v = mrb.callGoRecover(fn, self)
	}
	mrb.c.ci = saved
	if err := mrb.takeError(); err != nil {
		return nilValue, err
	}
	return v, nil
}

// Yield calls a block with args (mrb_yield_argv).
func (mrb *MrbState) Yield(blk Value, args ...Value) (Value, error) {
	if callProfEnabled {
		callProfNote("yield from Go")
	}
	if blk.Type() != MrbTTProc {
		return nilValue, mrb.errorf(mrb.localJumpError, "no block given (yield)")
	}
	return mrb.yieldProc(blk.proc(), args)
}

// yieldProc calls block p with args. In bytecode mode CallProcKw copies args
// into regs[1:] (or a new Array for >= callMaxArgs) without retaining the
// slice, so no copy is needed when mrb.aot is nil.
func (mrb *MrbState) yieldProc(p *RProc, args []Value) (Value, error) {
	if st := mrb.aot; st != nil {
		buf, mark := st.aotArgs(args...)
		v, err := mrb.CallProc(p, procSelf(p), buf, nil)
		st.release(mark)
		return v, err
	}
	return mrb.CallProc(p, procSelf(p), args, nil)
}

func (mrb *MrbState) yield1(blk Value, arg Value) (Value, error) {
	if blk.Type() != MrbTTProc {
		return nilValue, mrb.errorf(mrb.localJumpError, "no block given (yield)")
	}
	mark := len(mrb.argScratch)
	mrb.argScratch = append(mrb.argScratch, arg)
	v, err := mrb.yieldProc(blk.proc(), mrb.argScratch[mark:])
	mrb.argScratch = mrb.argScratch[:mark]
	return v, err
}

func (mrb *MrbState) yield2(blk Value, a, b Value) (Value, error) {
	if blk.Type() != MrbTTProc {
		return nilValue, mrb.errorf(mrb.localJumpError, "no block given (yield)")
	}
	mark := len(mrb.argScratch)
	mrb.argScratch = append(mrb.argScratch, a, b)
	v, err := mrb.yieldProc(blk.proc(), mrb.argScratch[mark:])
	mrb.argScratch = mrb.argScratch[:mark]
	return v, err
}

// blockRunner caches decoded bytecode metadata and reuses a single CallInfo
// frame across an iterator loop under one defer/recover, avoiding per-iteration
// CallProcKw/vmExec/cipush overhead.
type blockRunner struct {
	mrb        *MrbState
	p          *RProc
	cd         *code
	self       Value
	tc         *RClass
	mid        MrbSym
	m1         int
	nregs      int
	nlocals    int
	strict     bool
	inlineIter bool
	// set by run() for frame reuse
	savedCI int
	ciIdx   int
	base    int
	ci      *CallInfo
	// Symbol#to_proc (&:sym) monomorphic inline cache
	symMid    MrbSym
	symCls    *RClass
	symSerial uint32
	symM      Method
	symIvc    ivCache
}

func (mrb *MrbState) newBlockRunner(blk Value) (blockRunner, bool) {
	if blk.Type() != MrbTTProc {
		return blockRunner{}, false
	}
	p := blk.proc()
	if p.symMid != 0 && !mrb.hasRefinements && p.aot == nil && p.snapshot == nil {
		return blockRunner{
			mrb:    mrb,
			p:      p,
			symMid: p.symMid,
		}, true
	}
	if p.irep == nil || p.isGo() || p.symMid != 0 || p.aot != nil || p.snapshot != nil {
		return blockRunner{}, false
	}
	cd := p.irep.decoded(mrb)
	m1 := int(cd.sc.reqOnly)
	if m1 < 0 || m1 > 2 {
		return blockRunner{}, false
	}
	nregs := int(p.irep.Nregs)
	if nregs < 4 {
		nregs = 4
	}
	var mid MrbSym
	if p.env != nil {
		mid = p.env.mid
	}
	return blockRunner{
		mrb:     mrb,
		p:       p,
		cd:      cd,
		self:    procSelf(p),
		tc:      p.targetClass(),
		mid:     mid,
		m1:      m1,
		nregs:   nregs,
		nlocals: int(p.irep.Nlocals),
		strict:  p.strict(),
	}, true
}

func (br *blockRunner) run(fn func() error) (err error) {
	if br.symMid != 0 {
		mrb := br.mrb
		savedFL := mrb.fl
		defer func() {
			if r := recover(); r != nil {
				mrb.fl = savedFL
				if re, ok := r.(*RubyError); ok {
					mrb.exc = re.exc
				} else {
					mrb.exc = mrb.goPanicExc(r).basic()
				}
				err = mrb.takeError()
			}
		}()
		return fn()
	}
	mrb := br.mrb
	c := mrb.c
	savedFL := mrb.fl
	savedCI := c.ci
	br.savedCI = savedCI
	br.ciIdx = savedCI + 1
	if br.ciIdx >= len(c.cis) {
		if len(c.cis) >= maxCallDepth {
			mrb.exc = mrb.newExc(mrb.makeSysStackError(), "stack level too deep").basic()
			return mrb.takeError()
		}
		n := len(c.cis)
		c.cis = append(c.cis, make([]*CallInfo, n)...)
		for i := n; i < len(c.cis); i++ {
			c.cis[i] = &CallInfo{}
		}
	}
	cur := c.cis[savedCI]
	br.base = cur.base + frameTop(cur)
	ci := c.cis[br.ciIdx]
	br.ci = ci
	if len(ci.kwbuf) != 0 {
		clear(ci.kwbuf)
		ci.kwbuf = ci.kwbuf[:0]
	}
	ci.kw = false
	ci.kwFresh = false
	ci.nkw = 0
	ci.cci = cinfoDirect
	ci.vis = 0
	ci.inlineIter = br.inlineIter
	ci.mid = br.mid
	ci.blk = nil
	ci.lazyP = nil
	ci.base = br.base
	ci.tc = br.tc
	ci.acc = frameTop(cur)
	if ci.using != nil {
		ci.using = nil
	}
	if br.base+br.nregs > len(c.stack) {
		c.stackGrow(br.base + br.nregs)
	}
	defer func() {
		if br.ci != nil {
			br.ci.proc = nil
			br.ci.env = nil
			br.ci.inlineIter = false
		}
		mrb.c.ci = savedCI
		if r := recover(); r != nil {
			mrb.fl = savedFL
			if re, ok := r.(*RubyError); ok {
				mrb.exc = re.exc
			} else {
				mrb.exc = mrb.goPanicExc(r).basic()
			}
			err = mrb.takeError()
		}
	}()
	return fn()
}

func (br *blockRunner) call1(arg Value) (Value, error) {
	if br.symMid != 0 {
		mrb := br.mrb
		cls := mrb.classOfInline(arg)
		if cls == nil {
			cls = mrb.ClassOf(arg)
		}
		if cls != br.symCls || cls.serial != br.symSerial {
			m, _ := mrb.FindMethod(cls, br.symMid)
			if !m.Defined() || m.Vis != VisPublic {
				return mrb.symProcCall(br.symMid, arg, nil, nilValue, nil)
			}
			br.symCls = cls
			br.symSerial = cls.serial
			br.symM = m
			br.symIvc = ivCache{}
		}
		m := br.symM
		if m.special == methodAttrReader {
			return mrb.getIV(&br.symIvc, arg, m.attr), nil
		}
		if m.Func != nil && !m.isNeedsFrame() && aspecFits(m.Aspec, 0) {
			if m.isNoFL() {
				res := mrb.callGoFrameless(m.Func, arg, br.symMid)
				if mrb.exc != nil {
					return nilValue, mrb.takeError()
				}
				return res, nil
			}
			c := mrb.c
			saved := mrb.fl
			mrb.fl = framelessCall{c: c, ci: c.ci, mid: br.symMid, active: true}
			res := mrb.callGoFrameless(m.Func, arg, br.symMid)
			mrb.fl = saved
			if mrb.exc != nil {
				return nilValue, mrb.takeError()
			}
			return res, nil
		}
		return mrb.symProcCall(br.symMid, arg, nil, nilValue, nil)
	}
	if br.strict && br.m1 != 1 {
		return br.mrb.yield1(br.p.Value(), arg)
	}
	if br.m1 > 1 && arg.Type() == MrbTTArray {
		return br.mrb.yield1(br.p.Value(), arg)
	}
	mrb := br.mrb
	c := mrb.c
	ci := br.ci
	c.ci = br.ciIdx
	ci.proc = br.p
	ci.cd = br.cd
	ci.pc = 1
	ci.env = nil
	ci.svar = svarSlot{}
	if ci.using != nil {
		ci.using = nil
	}
	if br.base+br.nregs > len(c.stack) {
		c.stackGrow(br.base + br.nregs)
	}
	regs := c.stack[br.base : br.base+br.nregs]
	regs[0] = br.self
	switch br.m1 {
	case 0:
		regs[1] = nilValue
		if br.nlocals > 2 {
			clear(regs[2:br.nlocals])
		}
		ci.n = 0
	case 1:
		regs[1] = arg
		regs[2] = nilValue
		if br.nlocals > 3 {
			clear(regs[3:br.nlocals])
		}
		ci.n = 1
	default:
		regs[1] = arg
		regs[2] = nilValue
		regs[3] = nilValue
		if br.nlocals > 4 {
			clear(regs[4:br.nlocals])
		}
		ci.n = 2
	}
	v := mrb.vmExecLoop(false)
	mrb.c.ci = br.savedCI
	if mrb.exc != nil {
		return nilValue, mrb.takeError()
	}
	return v, nil
}

func (br *blockRunner) call2(a, b Value) (Value, error) {
	if br.symMid != 0 {
		return br.mrb.symProcCall(br.symMid, a, []Value{b}, nilValue, nil)
	}
	if br.strict && br.m1 != 2 {
		return br.mrb.yield2(br.p.Value(), a, b)
	}
	mrb := br.mrb
	c := mrb.c
	ci := br.ci
	c.ci = br.ciIdx
	ci.proc = br.p
	ci.cd = br.cd
	ci.pc = 1
	ci.env = nil
	ci.svar = svarSlot{}
	if ci.using != nil {
		ci.using = nil
	}
	if br.base+br.nregs > len(c.stack) {
		c.stackGrow(br.base + br.nregs)
	}
	regs := c.stack[br.base : br.base+br.nregs]
	regs[0] = br.self
	switch br.m1 {
	case 0:
		regs[1] = nilValue
		if br.nlocals > 2 {
			clear(regs[2:br.nlocals])
		}
		ci.n = 0
	case 1:
		regs[1] = a
		regs[2] = nilValue
		if br.nlocals > 3 {
			clear(regs[3:br.nlocals])
		}
		ci.n = 1
	default:
		regs[1] = a
		regs[2] = b
		regs[3] = nilValue
		if br.nlocals > 4 {
			clear(regs[4:br.nlocals])
		}
		ci.n = 2
	}
	v := mrb.vmExecLoop(false)
	mrb.c.ci = br.savedCI
	if mrb.exc != nil {
		return nilValue, mrb.takeError()
	}
	return v, nil
}

// cmpRunner caches a monomorphic bytecode <=> method and reuses one CallInfo
// frame under a single defer/recover across sort/min/max loops.
type cmpRunner struct {
	mrb     *MrbState
	cls     *RClass
	serial  uint32
	p       *RProc
	cd      *code
	tc      *RClass
	nregs   int
	nlocals int
	savedCI int
	ciIdx   int
	base    int
	ci      *CallInfo
}

func (mrb *MrbState) newCmpRunner(sample Value) (cmpRunner, bool) {
	if mrb.hasRefinements {
		return cmpRunner{}, false
	}
	cls := mrb.ClassOf(sample)
	m, owner := mrb.FindMethod(cls, mrb.sym.cmp)
	if !m.Defined() || m.Vis != VisPublic || m.Proc == nil || m.Proc.irep == nil ||
		m.Func != nil || m.aot != nil || m.Proc.snapshot != nil || !mrb.enterSkippable(m.Proc, 1) {
		return cmpRunner{}, false
	}
	ir := m.Proc.irep
	nregs := int(ir.Nregs)
	if nregs < 4 {
		nregs = 4
	}
	return cmpRunner{
		mrb:     mrb,
		cls:     cls,
		serial:  cls.serial,
		p:       m.Proc,
		cd:      ir.decoded(mrb),
		tc:      owner,
		nregs:   nregs,
		nlocals: int(ir.Nlocals),
	}, true
}

func (cr *cmpRunner) run(fn func() error) (err error) {
	mrb := cr.mrb
	c := mrb.c
	savedFL := mrb.fl
	savedCI := c.ci
	cr.savedCI = savedCI
	cr.ciIdx = savedCI + 1
	if cr.ciIdx >= len(c.cis) {
		if len(c.cis) >= maxCallDepth {
			mrb.exc = mrb.newExc(mrb.makeSysStackError(), "stack level too deep").basic()
			return mrb.takeError()
		}
		n := len(c.cis)
		c.cis = append(c.cis, make([]*CallInfo, n)...)
		for i := n; i < len(c.cis); i++ {
			c.cis[i] = &CallInfo{}
		}
	}
	cur := c.cis[savedCI]
	cr.base = cur.base + frameTop(cur)
	ci := c.cis[cr.ciIdx]
	cr.ci = ci
	if len(ci.kwbuf) != 0 {
		clear(ci.kwbuf)
		ci.kwbuf = ci.kwbuf[:0]
	}
	ci.kw = false
	ci.kwFresh = false
	ci.nkw = 0
	ci.cci = cinfoDirect
	ci.vis = 0
	ci.mid = mrb.sym.cmp
	ci.blk = nil
	ci.lazyP = nil
	ci.base = cr.base
	ci.tc = cr.tc
	ci.n = 1
	ci.acc = frameTop(cur)
	if ci.using != nil {
		ci.using = nil
	}
	if cr.base+cr.nregs > len(c.stack) {
		c.stackGrow(cr.base + cr.nregs)
	}
	defer func() {
		if cr.ci != nil {
			cr.ci.proc = nil
			cr.ci.env = nil
		}
		mrb.c.ci = savedCI
		if r := recover(); r != nil {
			mrb.fl = savedFL
			if re, ok := r.(*RubyError); ok {
				mrb.exc = re.exc
			} else {
				mrb.exc = mrb.goPanicExc(r).basic()
			}
			err = mrb.takeError()
		}
	}()
	return fn()
}

func (cr *cmpRunner) cmp(a, b Value) (Value, error) {
	mrb := cr.mrb
	cls := mrb.classOfInline(a)
	if cls == nil {
		cls = mrb.ClassOf(a)
	}
	if cls != cr.cls || cls.serial != cr.serial {
		return mrb.FuncallArgv(a, mrb.sym.cmp, []Value{b}, nil)
	}
	c := mrb.c
	ci := cr.ci
	c.ci = cr.ciIdx
	ci.proc = cr.p
	ci.cd = cr.cd
	ci.pc = 1
	ci.env = nil
	ci.svar = svarSlot{}
	if ci.using != nil {
		ci.using = nil
	}
	if cr.base+cr.nregs > len(c.stack) {
		c.stackGrow(cr.base + cr.nregs)
	}
	regs := c.stack[cr.base : cr.base+cr.nregs]
	regs[0] = a
	regs[1] = b
	regs[2] = nilValue
	if cr.nlocals > 3 {
		clear(regs[3:cr.nlocals])
	}
	v := mrb.vmExecLoop(false)
	mrb.c.ci = cr.savedCI
	if mrb.exc != nil {
		return nilValue, mrb.takeError()
	}
	return v, nil
}

func (mrb *MrbState) YieldArgv(blk Value, args []Value) (Value, error) {
	return mrb.Yield(blk, args...)
}

// CallProc calls proc p with self and args (mrb_yield_with_class).
func (mrb *MrbState) CallProc(p *RProc, self Value, args []Value, blk *RProc) (Value, error) {
	return mrb.CallProcKw(p, self, args, nilValue, blk)
}

// CallProcKw is CallProc with keyword arguments: kw is a Hash (or nil for
// none). The callee copies it before taking keys out (vmEnter).
func (mrb *MrbState) CallProcKw(p *RProc, self Value, args []Value, kw Value, blk *RProc) (Value, error) {
	if opStatEnabled {
		opStatPaths[pathCallProcKw]++
	}
	if lazyCheck {
		checkLive(p)
	}
	if bd := p.aot; bd != nil && blk == nil && p.flags&(procMethodBody|procScope) == 0 && !p.r2kw &&
		(kw.IsNil() || kw.Type() == MrbTTHash && kw.hash().size() == 0) && mrb.aot != nil {
		return mrb.callAotBlockDirect(p, bd, self, args)
	}
	if p.symMid != 0 && blk == nil && len(args) > 0 && kw.IsNil() {
		// &:name: the call its proc makes, without the proc's own frame
		return mrb.symProcCall(p.symMid, args[0], args[1:], nilValue, nil)
	}
	c := mrb.c
	saved := c.ci
	cur := c.cis[c.ci]
	argc := len(args)
	cc := uint16(argc)
	if argc >= callMaxArgs {
		cc = callMaxArgs
	}
	hasKw := kw.Type() == MrbTTHash && kw.hash().size() > 0
	if hasKw {
		cc |= callMaxArgs << 4
	}
	mid := MrbSym(0)
	if p.env != nil {
		mid = p.env.mid
	}
	ci, ok := mrb.cipush(frameTop(cur), cinfoDirect, p.targetClass(), p, blk, mid, cc)
	if !ok {
		c.ci = saved
		return nilValue, mrb.takeError()
	}
	n := argc + 4
	if p.irep != nil && int(p.irep.Nregs) > n {
		n = int(p.irep.Nregs)
	}
	c.stackExtend(ci.base, n)
	regs := c.stack[ci.base : ci.base+n]
	// the block's locals start nil (OP_ENTER clears them too, but a block
	// without parameters has no OP_ENTER); registers past the locals are
	// temporaries the code writes before it reads them
	if p.irep != nil && int(p.irep.Nlocals) > argc+2 {
		clear(regs[argc+2 : p.irep.Nlocals])
	}
	regs[0] = self
	blkv := nilValue
	if blk != nil {
		blkv = blk.Value()
	}
	next := 1
	if argc >= callMaxArgs {
		regs[1] = mrb.AryNewFrom(append([]Value(nil), args...))
		next = 2
	} else {
		copy(regs[1:], args)
		next = argc + 1
	}
	if hasKw {
		regs[next] = kw
		next++
	}
	regs[next] = blkv
	if p.isGo() {
		var v Value
		if p.aot != nil {
			v = p.aot.call(mrb, self)
		} else {
			v = mrb.callGoRecover(p.fn, self)
		}
		mrb.c.ci = saved
		if err := mrb.takeError(); err != nil {
			return nilValue, err
		}
		return v, nil
	}
	ci.pc = 0
	if p.irep != nil && !hasKw && argc < callMaxArgs {
		ci.cd = p.irep.decoded(mrb)
		ci.pc = enterSimpleBlock(ci, ci.cd, p, regs, argc)
	}
	v := mrb.vmExec()
	mrb.c.ci = saved
	if err := mrb.takeError(); err != nil {
		return nilValue, err
	}
	return v, nil
}

// enterSimpleBlock does the OP_ENTER of block p (frame ci, code cd) when it
// takes required parameters only and argc positional arguments need no
// spreading (vmEnter's fast paths), and returns the pc to start at: 1 past
// the ENTER, or 0 to run it. regs[argc+1] is the block slot; the locals
// past it are nil.
func enterSimpleBlock(ci *CallInfo, cd *code, p *RProc, regs []Value, argc int) int {
	m1 := int(cd.sc.reqOnly)
	if m1 < 0 || p.snapshot != nil {
		return 0
	}
	switch {
	case argc == m1:
	case p.strict():
		return 0 // a lambda's ENTER raises the ArgumentError
	case argc < m1:
		if argc == 1 && regs[1].Type() == MrbTTArray {
			return 0 // spread over the parameters by the ENTER
		}
		blk := regs[argc+1]
		clear(regs[argc+1 : m1+1])
		regs[m1+1] = blk
		ci.n = uint8(m1)
	default:
		// extra arguments are dropped
		regs[m1+1] = regs[argc+1]
		if nl := int(p.irep.Nlocals); nl > m1+2 {
			clear(regs[m1+2 : nl])
		}
		ci.n = uint8(m1)
	}
	return 1
}

// TryCallGoDirect runs a resolved Go method without pushing a frame, the way
// a cached bytecode send does (invokeGo): the method reads its positional
// arguments from args through mrb.fl. It reports ok=false when the method or
// the method needs the ordinary path. Callers supply positional arguments
// only, with no block. When ok is true, err carries any Ruby error raised.
func (mrb *MrbState) TryCallGoDirect(self Value, mid MrbSym, m Method, args []Value) (v Value, err error, ok bool) {
	if !m.frameless() || !aspecFits(m.Aspec, len(args)) {
		return nilValue, nil, false
	}
	name := mid
	if m.name != 0 {
		name = m.name
	}
	if rbProfEnabled {
		rbProfPollCaller(mrb)
	}
	saved := mrb.fl
	mrb.fl = framelessCall{c: mrb.c, ci: mrb.c.ci, args: args, mid: name, active: true}
	if m.isNoPanic() {
		v = m.Func(mrb, self)
		if rbProfEnabled {
			rbProfPollGo(mrb, name)
		}
	} else {
		v = mrb.callGoRecover(m.Func, self)
	}
	mrb.fl = saved
	if e := mrb.takeError(); e != nil {
		return nilValue, e, true
	}
	return v, nil, true
}

// eqValue performs Ruby == with guarded inline comparisons for the builtin
// identity, string and plain-Integer definitions (the callers of == that
// produce the most generic calls: !=, ===, Array#include?). A redefinition
// replaces the method, misses the guard and dispatches ordinarily.
func (mrb *MrbState) eqValue(a, b Value) (Value, error) {
	m, owner := mrb.FindMethod(mrb.ClassOf(a), mrb.sym.eq)
	switch m.special {
	case methodObjEqual:
		// identity, for any receiver whose == still resolves to it
		return BoolValue(a.Identical(b)), nil
	case methodStrEq:
		if a.Type() == MrbTTString && b.Type() == MrbTTString {
			return BoolValue(strEqual(a.str(), b.str())), nil
		}
	case methodNumEqual:
		if a.IsInt() && b.IsInt() {
			// plain Integers are immediates: equal exactly when identical
			return BoolValue(a.Identical(b)), nil
		}
	}
	if v, err, ok := mrb.TryCallGoDirect(a, mrb.sym.eq, m, []Value{b}); ok {
		return v, err
	}
	return mrb.callFoundMethod(a, mrb.sym.eq, m, owner, []Value{b}, nil)
}

func toString(v any) string { return fmt.Sprint(v) }

func (mrb *MrbState) yieldOrRaise(blk Value, args ...Value) (Value, bool) {
	v, err := mrb.Yield(blk, args...)
	if err != nil {
		mrb.RaiseError(err)
		return nilValue, false
	}
	return v, true
}

func (mrb *MrbState) yield1OrRaise(blk Value, arg Value) (Value, bool) {
	v, err := mrb.yield1(blk, arg)
	if err != nil {
		mrb.RaiseError(err)
		return nilValue, false
	}
	return v, true
}
