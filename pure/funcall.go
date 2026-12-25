// Running bytecode and calling Ruby from Go.
// Port of: src/vm.c (mrb_funcall, mrb_yield, mrb_top_run), src/load.c (mrb_load_irep)

package pure

import (
	"bytes"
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

// yieldProc calls block p with a copy of args in the compiled code's
// argument stack (a GC root): a block from a Go method's loop takes no
// slice per call, and the caller's arguments do not escape.
func (mrb *MrbState) yieldProc(p *RProc, args []Value) (Value, error) {
	if st := mrb.aot; st != nil {
		buf, mark := st.aotArgs(args...)
		v, err := mrb.CallProc(p, procSelf(p), buf, nil)
		st.release(mark)
		return v, err
	}
	return mrb.CallProc(p, procSelf(p), append([]Value(nil), args...), nil)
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
		return mrb.symProcCall(p.symMid, args[0], args[1:])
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
			return BoolValue(bytes.Equal(a.str().b, b.str().b)), nil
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
	if blk.Type() != MrbTTProc {
		mrb.RaiseError(mrb.errorf(mrb.localJumpError, "no block given (yield)"))
		return nilValue, false
	}
	v, err := mrb.yieldProc(blk.proc(), []Value{arg})
	if err != nil {
		mrb.RaiseError(err)
		return nilValue, false
	}
	return v, true
}
