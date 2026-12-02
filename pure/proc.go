// RProc and REnv: procs, closures and captured environments.
// Port of: src/proc.c, include/mruby/proc.h

package pure

// Proc flags (proc.h MRB_PROC_*).
const (
	procStrict = 256
	procOrphan = 512
	procScope  = 2048
	procCref   = 16384
	// procMethodBody: the copy of a block define_method made a method body
	procMethodBody = 32768
)

// RProc is a Proc: a bytecode body (irep) or a Go function, its lexically
// enclosing proc, and either a captured environment or a target class
// (struct RProc; mruby keeps env and target class in one union).
type RProc struct {
	RBasic
	irep  *Irep
	fn    MrbFuncV
	upper *RProc
	env   *REnv
	tc    *RClass
	// aot is the compiled block behind fn (aot_call.go)
	aot  *aotBlock
	r2kw bool
}

func (p *RProc) Value() Value { return objValue(&p.RBasic) }

// ProcNewCFunc wraps a Go MrbFuncT as a Proc (mrb_proc_new_cfunc).
func (mrb *MrbState) ProcNewCFunc(f MrbFuncT) *RProc {
	p := &RProc{fn: adaptFuncT(f)}
	p.tt, p.c = MrbTTProc, mrb.procClass
	return p
}

// Irep returns the bytecode body (nil for a Go proc).
func (p *RProc) Irep() *Irep { return p.irep }

func (p *RProc) isGo() bool { return p.fn != nil }

func (p *RProc) strict() bool { return p.flags&procStrict != 0 }

func (p *RProc) isScope() bool { return p.flags&procScope != 0 }

func (p *RProc) isOrphan() bool { return p.flags&procOrphan != 0 }

// targetClass is MRB_PROC_TARGET_CLASS: the env's class or the proc's own.
func (p *RProc) targetClass() *RClass {
	if p.tc != nil {
		return p.tc
	}
	if p.env != nil {
		return p.env.tc
	}
	return nil
}

// REnv holds the local variables a closure captured (struct REnv). While
// the frame that owns them is live, the variables are that frame's
// registers, read through the context's stack (index-based, so a stack
// reallocation needs no fix-up); when the frame returns they are copied out
// (mrb_env_unshare).
type REnv struct {
	RBasic
	c       *Context // nil once closed
	cxt     *Context // the context the env was made in (kept after closing)
	base    int      // stack index of R0 while on the stack
	n       int      // number of slots (irep nlocals)
	heap    []Value  // the slots after the frame has gone
	mid     MrbSym
	tc      *RClass
	ciIndex int // frame index while on the stack
}

func (e *REnv) onStack() bool { return e.c != nil }

func (e *REnv) get(i int) Value {
	if i < 0 || i >= e.n {
		return nilValue
	}
	if e.c != nil {
		return e.c.stack[e.base+i]
	}
	return e.heap[i]
}

func (e *REnv) set(i int, v Value) {
	if i < 0 || i >= e.n {
		return
	}
	if e.c != nil {
		e.c.stack[e.base+i] = v
		return
	}
	e.heap[i] = v
}

// unshare copies the slots off the stack (mrb_env_unshare).
func (e *REnv) unshare() {
	if e.c == nil {
		return
	}
	e.heap = make([]Value, e.n)
	copy(e.heap, e.c.stack[e.base:e.base+e.n])
	e.c = nil
}

// Lambda flags of OP_LAMBDA/OP_BLOCK/OP_METHOD (opcode.h OP_L_*).
const (
	opLStrict  = 1
	opLCapture = 2
	opLMethod  = opLStrict
	opLLambda  = opLStrict | opLCapture
	opLBlock   = opLCapture
)

// uvenv finds the env `up` levels out from the frame's proc (uvenv).
func uvenv(ci *CallInfo, up int) *REnv {
	p := ci.proc
	for ; up > 0; up-- {
		p = p.upper
		if p == nil {
			return nil
		}
	}
	return p.env
}

// makeProc builds the proc of OP_LAMBDA/OP_BLOCK/OP_METHOD/OP_TDEF.
func (mrb *MrbState) makeProc(ci *CallInfo, ir *Irep, flags int) *RProc {
	p := mrb.procAlloc(ir)
	p.upper = ci.proc
	if flags&opLCapture != 0 {
		p.env = mrb.ciEnv(ci)
	} else {
		// a method body: its class is the scope it is written in
		p.tc = mrb.crefClass(ci)
		p.flags |= procScope | procCref
	}
	if flags&opLStrict != 0 {
		p.flags |= procStrict
	}
	return p
}

func (mrb *MrbState) procAlloc(ir *Irep) *RProc {
	p := &RProc{irep: ir}
	p.tt = MrbTTProc
	p.c = mrb.procClass
	return p
}

// ciEnv returns the frame's env, creating it (closure_setup).
func (mrb *MrbState) ciEnv(ci *CallInfo) *REnv {
	if ci.env != nil {
		return ci.env
	}
	c := mrb.c
	n := 0
	if ci.proc != nil && ci.proc.irep != nil {
		n = int(ci.proc.irep.Nlocals)
	}
	e := &REnv{c: c, cxt: c, base: ci.base, n: n, mid: ci.mid, tc: ci.tc}
	e.tt = MrbTTEnv
	if ci.proc != nil && !ci.proc.isScope() && ci.proc.env != nil && ci.proc.env.cxt == nil {
		e.mid = ci.proc.env.mid
	}
	// a block's frame names the method it runs in
	if e.mid == 0 && ci.proc != nil && ci.proc.env != nil {
		e.mid = ci.proc.env.mid
	}
	ci.env = e
	return e
}

// ProcNewFunc wraps a Go function as a Proc (mrb_proc_new_cfunc).
func (mrb *MrbState) ProcNewFunc(f MrbFuncV) *RProc {
	p := &RProc{fn: f}
	p.tt = MrbTTProc
	p.c = mrb.procClass
	return p
}

// toProc converts a block argument (&obj) with #to_proc.
func (mrb *MrbState) toProc(v Value) (Value, error) {
	if v.IsSym() {
		return mrb.symbolProc(v.Sym()).Value(), nil
	}
	r, err := mrb.convertType(v, MrbTTProc, "Proc", "to_proc")
	if err != nil {
		return nilValue, mrb.errorf(mrb.typeError, "wrong argument type %s (expected Proc)", mrb.ClassName(mrb.ObjClass(v)))
	}
	return r, nil
}

// symbolProc is Symbol#to_proc: a proc calling the method on its argument.
func (mrb *MrbState) symbolProc(mid MrbSym) *RProc {
	return mrb.ProcNewFunc(func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if len(args) == 0 {
			return mrb.Raise(mrb.argumentError, "no receiver given")
		}
		v, err := mrb.FuncallArgv(args[0], mid, args[1:], nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	})
}

// CallProcUnder calls p with a different self and target class (the
// "given class" of instance_exec/class_eval blocks).
func (mrb *MrbState) CallProcUnder(p *RProc, self Value, tc *RClass, args []Value) (Value, error) {
	if p.irep == nil {
		if p.aot != nil {
			// a compiled block: it reads the given class from its frame's proc
			q := *p
			q.flags |= procScope
			q.tc = tc
			return mrb.CallProc(&q, self, args, nil)
		}
		return mrb.CallProc(p, self, args, nil)
	}
	// a copy of the proc whose scope is tc: `def` inside defines there
	q := *p
	q.flags |= procScope
	q.tc = tc
	return mrb.CallProc(&q, self, args, nil)
}
