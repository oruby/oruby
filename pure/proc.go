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
	// procLazy: a block (OP_BLOCK) handed straight to the call after it.
	// Until something captures it (procEscaped) it cannot outlive the frame
	// that made it, which may then reuse it and its env (see escapeProc).
	procLazy       = 1 << 17
	procEscaped    = 1 << 18
	procEvalTarget = 1 << 19 // class_eval/instance_eval block: changes def target, not lexical scope
	// procBindingEval: code eval'd in a Binding or by Kernel#eval; its $~ is the binding's
	// frame's (svarFrame), as MRI's svars live in the binding's local env
	procBindingEval = 1 << 20
	// procBindingScope: no code, the scope of a Binding's own variables
	procBindingScope = 1 << 22
	// procNesting marks a proc that opens a lexical class/module nesting entry
	// (class/module/class<<obj via OpEXEC, or class_eval/instance_eval with a string).
	procNesting = 1 << 23
	// procShareSvar: a method that uses its caller's $~ (__share_svar)
	procShareSvar = 1 << 24
	// procNoDef: a block instance_exec or instance_eval runs that defines no
	// methods, so that its object got no singleton class for them (noDefs);
	// a String it evals may (defTargetFor)
	procNoDef = 1 << 25
	// procInPE marks an RProc embedded in a procEnv (recycled with its REnv
	// as a pair into freePE rather than freeProcs).
	procInPE = 1 << 21
	// procDead marks a poisoned lazy block, and its env (pure_lazycheck
	// only: lazycheck_on.go). A bit no proc or env flag uses.
	procDead = 1 << 30
)

// envEscaped marks an REnv that may outlive its frame: a proc using it
// escaped. envInPE marks an REnv embedded in a procEnv.
const (
	envEscaped = 1 << 17
	envInPE    = 1 << 18
)

type curriedProc struct {
	orig  *RProc
	given []Value
	arity int
}

// RProc is a Proc: a bytecode body (irep) or a Go function, its lexically
// enclosing proc, and either a captured environment or a target class
// (struct RProc; mruby keeps env and target class in one union).
type RProc struct {
	RBasic
	irep        *Irep
	fn          MrbFuncV
	upper       *RProc
	env         *REnv
	refinements []*RClass
	tc          *RClass
	// aot is the compiled block behind fn (aot_call.go)
	aot      *aotBlock
	snapshot *snapshotLeaf
	curry    *curriedProc
	r2kw     bool
	// refined: a copy Proc#refined made
	refined bool
	// symMid is the method a Symbol#to_proc proc calls (CallProcKw calls
	// it without the proc's frame)
	symMid MrbSym
}

func (p *RProc) Value() Value { return objValue(&p.RBasic) }

// ProcNewCFunc wraps a Go MrbFuncT as a Proc (mrb_proc_new_cfunc).
func (mrb *MrbState) ProcNewCFunc(f MrbFuncT) *RProc {
	p := &RProc{fn: adaptFuncT(f)}
	p.tt = MrbTTProc
	p.setClass(mrb.procClass)
	mrb.registerObj(&p.RBasic)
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
	c          *Context // nil once closed
	cxt        *Context // the context the env was made in (kept after closing)
	base       int      // stack index of R0 while on the stack
	n          int      // number of slots (irep nlocals)
	heap       []Value  // the slots after the frame has gone
	inlineHeap [4]Value // inline storage for small closed envs (0..4 slots)
	mid        MrbSym
	tc         *RClass
	ciIndex    int // frame index while on the stack
	// bidx is the block's slot, kept when the frame returns (mruby's
	// MRB_ENV_SET_BIDX): block_given? in a block that outlived its method
	bidx int
	// pe is the procEnv this env shares with a lazy block, if any: the
	// pair is reused when its frame returns and neither escaped (cipop)
	pe *procEnv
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

func (e *REnv) set(mrb *MrbState, i int, v Value) {
	if i < 0 || i >= e.n {
		return
	}
	if e.c != nil {
		e.c.stack[e.base+i] = v
		return
	}
	e.heap[i] = v
	mrb.wb(&e.RBasic, v)
}

// unshare copies the slots off the stack (mrb_env_unshare).
func (e *REnv) unshare() {
	if e.c == nil {
		return
	}
	if e.n <= len(e.inlineHeap) {
		e.heap = e.inlineHeap[:e.n]
	} else {
		e.heap = make([]Value, e.n)
	}
	copy(e.heap, e.c.stack[e.base:e.base+e.n])
	e.c = nil
}

// escapeProc records that p may outlive the frame that made it: something
// other than the call it was handed to holds it (an &blk parameter, a Go
// method that is not a plain iterator, proc/Proc.new, ...). What p reaches
// must then outlive its frame too: its env, the procs in that env's slots
// (a method's block slot holds the block it was given) and the procs it is
// nested in.
func escapeProc(p *RProc) {
	for ; p != nil && p.flags&procEscaped == 0; p = p.upper {
		p.flags |= procEscaped
		escapeEnv(p.env)
		if p.aot != nil {
			escapeAotEnv(p.aot.env) // a compiled block: its frame's env
		}
	}
}

// escapeAotEnv is escapeEnv for a compiled frame's env and the ones it is
// nested in: they are not reused (AotEnvRelease), and the procs in their
// registers (a method's block) escape too.
func escapeAotEnv(e *AotEnv) {
	if callProfEnabled && e != nil && !e.escaped {
		callProfNote("env escaped by " + callProfCaller())
	}
	for ; e != nil && !e.escaped; e = e.Up {
		e.escaped = true
		for _, v := range e.R {
			if v.Type() == MrbTTProc {
				escapeProc(v.proc())
			}
		}
	}
}

func escapeEnv(e *REnv) {
	if e == nil || e.flags&envEscaped != 0 {
		return
	}
	e.flags |= envEscaped
	for i := 0; i < e.n; i++ {
		if v := e.get(i); v.Type() == MrbTTProc {
			escapeProc(v.proc())
		}
	}
}

// escapeValue is escapeProc for a block argument (nil or a Proc).
func escapeValue(v Value) {
	if v.Type() == MrbTTProc {
		escapeProc(v.proc())
	}
}

// AotEscapeBlock marks the block a compiled method binds to its &blk
// parameter as escaped (the fixed-arity entry's part of AotEnter).
func AotEscapeBlock(blk Value) {
	if callProfEnabled && blk.Type() == MrbTTProc {
		if p := blk.proc(); p.flags&(procLazy|procEscaped) == procLazy {
			callProfNote("escape: compiled &blk param")
		}
	}
	escapeValue(blk)
}

// noteEscape counts, in a -tags pure_callprof build, why a still-lazy
// block escapes (call it before escapeValue).
func (mrb *MrbState) noteEscape(v Value, why string, mid MrbSym) {
	if callProfEnabled && v.Type() == MrbTTProc {
		if p := v.proc(); p.flags&(procLazy|procEscaped) == procLazy {
			callProfNote("escape: " + why + " " + mrb.Name(mid))
		}
	}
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
	if lazyCheck {
		checkLive(p)
		checkLiveEnv(p.env)
	}
	return p.env
}

// procEnv is a closure and the env of the frame it is made in, allocated
// together: a frame's first block (the common case: one block per frame)
// costs one allocation, not two.
type procEnv struct {
	p RProc
	e REnv
}

// newProcEnv takes a procEnv from the context's free list (filled by
// cipop with lazy blocks that did not escape), then the state's nursery
// pool (freePE), or allocates one.
func (c *Context) newProcEnv(mrb *MrbState) *procEnv {
	if n := len(c.freePE); n > 0 {
		pe := c.freePE[n-1]
		c.freePE = c.freePE[:n-1]
		return pe
	}
	if n := len(mrb.freePE); n > 0 {
		pe := mrb.freePE[n-1]
		mrb.freePE[n-1] = nil
		mrb.freePE = mrb.freePE[:n-1]
		return pe
	}
	return &procEnv{}
}

// maxFreePE bounds a context's free list of procEnvs.
const maxFreePE = 64

// releaseEnv ends env e when its frame returns: a lazy block's procEnv that
// nothing captured is cleared and kept for reuse (no copy of the slots);
// any other env keeps its slots (unshare).
func (c *Context) releaseEnv(mrb *MrbState, e *REnv) {
	pe := e.pe
	if pe == nil || e.flags&envEscaped != 0 || pe.p.flags&procEscaped != 0 {
		e.unshare()
		mrb.wbSlice(&e.RBasic, e.heap)
		return
	}
	if lazyCheck {
		poisonProcEnv(pe)
		return
	}
	pval, eval := pe.p.val, pe.e.val
	*pe = procEnv{}
	pe.p.val, pe.e.val = pval, eval
	pe.p.tt, pe.e.tt = MrbTTProc, MrbTTEnv
	if len(c.freePE) < maxFreePE {
		c.freePE = append(c.freePE, pe)
	}
}

// makeProc builds the proc of OP_LAMBDA/OP_BLOCK/OP_METHOD/OP_TDEF; lazy:
// an OP_BLOCK whose proc goes straight to the call after it (procLazy).
func (mrb *MrbState) makeProc(ci *CallInfo, ir *Irep, flags int, lazy bool) *RProc {
	capture := flags&opLCapture != 0
	if lazy && !lazyCheck {
		if p := ci.lazyP; p != nil && p.reusableLazy(ci) {
			// the call it went to has returned and kept nothing of it:
			// it stands for this block, the same literal or another one
			// of the frame (a method's second block makes no Proc)
			p.irep = ir
			p.flags &^= procOrphan | procStrict
			if flags&opLStrict != 0 {
				p.flags |= procStrict
			}
			return p
		}
	}
	var p *RProc
	if capture && ci.env == nil {
		// the frame's first closure: with its env in one allocation
		pe := mrb.c.newProcEnv(mrb)
		p = &pe.p
		mrb.procInit(p, ir)
		p.env = mrb.envInit(ci, &pe.e)
		p.flags |= procInPE
		pe.e.flags |= envInPE
		if p.val == 0 {
			mrb.registerObj(&p.RBasic)
			mrb.registerObj(&pe.e.RBasic)
		}
		if lazy {
			pe.e.pe = pe
		}
	} else {
		p = mrb.procAlloc(ir)
		if capture {
			p.env = ci.env
		}
	}
	p.upper = ci.proc
	p.refinements = ci.refinementScope()
	if !capture {
		// a method body: its class is the scope it is written in
		p.tc = mrb.lexicalClass(ci)
		p.flags |= procScope | procCref
	}
	if flags&opLStrict != 0 {
		p.flags |= procStrict
	}
	if lazy {
		p.flags |= procLazy
		ci.lazyP = p
	} else {
		// a closure Ruby code can keep (a lambda, a block not handed
		// straight to a call), or a method body that names its enclosing
		// procs (cref, constants): what it reaches outlives its frame
		escapeProc(p)
	}
	return p
}

// reusableLazy reports whether lazy block p, which frame ci made earlier,
// can stand for a new closure of a block of the frame: still in the state
// makeProc left it (orphan and strict marks aside), and not captured. The
// frame runs OP_BLOCK only once the call p went to has returned.
func (p *RProc) reusableLazy(ci *CallInfo) bool {
	scope := ci.refinementScope()
	return p.flags&^(procOrphan|procInPE|procStrict) == procLazy && p.env == ci.env && p.env != nil &&
		p.env.flags&envEscaped == 0 && p.upper == ci.proc && p.tc == nil && p.fn == nil && p.aot == nil &&
		p.snapshot == nil && !p.r2kw && len(p.refinements) == len(scope) && (len(scope) == 0 || &p.refinements[0] == &scope[0])
}

func (mrb *MrbState) allocProc() *RProc {
	if n := len(mrb.freeProcs); n > 0 {
		p := mrb.freeProcs[n-1]
		mrb.freeProcs[n-1] = nil
		mrb.freeProcs = mrb.freeProcs[:n-1]
		return p
	}
	return &RProc{}
}

func (mrb *MrbState) allocEnv() *REnv {
	if n := len(mrb.freeEnvs); n > 0 {
		e := mrb.freeEnvs[n-1]
		mrb.freeEnvs[n-1] = nil
		mrb.freeEnvs = mrb.freeEnvs[:n-1]
		return e
	}
	return &REnv{}
}

func (mrb *MrbState) procAlloc(ir *Irep) *RProc {
	p := mrb.allocProc()
	mrb.procInit(p, ir)
	mrb.registerObj(&p.RBasic)
	return p
}

func (mrb *MrbState) procInit(p *RProc, ir *Irep) {
	p.irep = ir
	p.tt = MrbTTProc
	p.setClass(mrb.procClass)
}

// ciEnv returns the frame's env, creating it (closure_setup).
func (mrb *MrbState) ciEnv(ci *CallInfo) *REnv {
	if ci.env != nil {
		return ci.env
	}
	e := mrb.envInit(ci, mrb.allocEnv())
	mrb.registerObj(&e.RBasic)
	return e
}

// envInit sets e up as the frame's env.
func (mrb *MrbState) envInit(ci *CallInfo, e *REnv) *REnv {
	c := mrb.c
	n := 0
	if ci.proc != nil && ci.proc.irep != nil {
		n = int(ci.proc.irep.Nlocals)
	}
	e.c, e.cxt, e.base, e.n, e.mid, e.tc = c, c, ci.base, n, ci.mid, ci.tc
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
	p := mrb.allocProc()
	p.fn = f
	p.tt = MrbTTProc
	p.setClass(mrb.procClass)
	mrb.registerObj(&p.RBasic)
	return p
}

// toProc converts a block argument (&obj) with #to_proc.
func (mrb *MrbState) toProc(v Value) (Value, error) {
	if v.IsSym() {
		if mrb.hasRefinements {
			return mrb.symbolProcIn(mrb.c.cis[mrb.c.ci].refinementScope(), v.Sym()).Value(), nil
		}
		return mrb.symbolProc(v.Sym()).Value(), nil
	}
	r, err := mrb.convertType(v, MrbTTProc, "Proc", "to_proc")
	if err != nil {
		return nilValue, mrb.errorf(mrb.typeError, "wrong argument type %s (expected Proc)", mrb.ClassName(mrb.ObjClass(v)))
	}
	return r, nil
}

// symbolProc is Symbol#to_proc: a proc calling the method on its argument,
// the same one each time for a symbol (MRI's sym_proc_cache).
func (mrb *MrbState) symbolProc(mid MrbSym) *RProc {
	if p := mrb.symProcs[mid]; p != nil {
		return p
	}
	p := mrb.newSymbolProc(nil, mid)
	if mrb.symProcs == nil {
		mrb.symProcs = make(map[MrbSym]*RProc)
	}
	mrb.symProcs[mid] = p
	mrb.pinNursery(p.Value())
	return p
}

// symbolProcIn is symbolProc made where the refinements of scope are active:
// its call sees them.
func (mrb *MrbState) symbolProcIn(scope []*RClass, mid MrbSym) *RProc {
	if len(scope) == 0 {
		return mrb.symbolProc(mid)
	}
	p := mrb.newSymbolProc(scope, mid)
	p.refinements = scope
	return p
}

func (mrb *MrbState) newSymbolProc(scope []*RClass, mid MrbSym) *RProc {
	p := mrb.ProcNewFunc(func(mrb *MrbState, self Value) Value {
		args, kw := mrb.positionalArgs(), mrb.KeywordArgsValue()
		if len(args) == 0 {
			return mrb.Raise(mrb.argumentError, "no receiver given")
		}
		var blk *RProc
		if b := mrb.iterBlock(); b.Type() == MrbTTProc {
			blk = b.proc()
		}
		v, err := mrb.symProcCall(scope, mid, args[0], args[1:], kw, blk)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	})
	p.symMid = mid
	return p
}

// symProcCall is what &:mid does with its arguments: recv.mid(*args), a
// call from outside, so a private or protected method raises as for
// public_send (unless a Ruby method_missing takes it).
func (mrb *MrbState) symProcCall(scope []*RClass, mid MrbSym, recv Value, args []Value, kw Value, blk *RProc) (Value, error) {
	var m Method
	var owner *RClass
	if len(scope) != 0 {
		m, owner = lookupRefinedMethod(scope, mrb.ClassOf(recv), mid, nil)
	} else {
		m, owner = mrb.FindMethod(mrb.ClassOf(recv), mid)
	}
	if m.Defined() && m.Vis != VisPublic {
		if mm, _ := mrb.FindMethod(mrb.ClassOf(recv), mrb.sym.methodMissing); mm.Defined() && mm.rubyCode() {
			m = Method{}
		} else {
			return nilValue, mrb.visibilityErr(recv, mid, m.Vis, args)
		}
	}
	return mrb.callFoundMethodKw(recv, mid, m, owner, args, kw, blk)
}

// CallProcUnder calls p with a different self and target class (the
// "given class" of instance_exec/class_eval blocks).
func (mrb *MrbState) CallProcUnder(p *RProc, self Value, tc *RClass, args []Value) (Value, error) {
	return mrb.CallProcUnderKw(p, self, tc, args, nilValue)
}

// CallProcUnderKw is CallProcUnder with keyword arguments kw (a Hash, or
// nil for none), as instance_exec(*args, **kw) passes them.
func (mrb *MrbState) CallProcUnderKw(p *RProc, self Value, tc *RClass, args []Value, kw Value) (Value, error) {
	return mrb.callProcUnder(p, self, tc, args, kw, false)
}

// callProcOn is CallProcUnderKw for class_exec (inClass: what the block
// defines goes to self) and instance_exec, where it goes to self's singleton
// class. That class is made only for a block that can define something, as MRI does:
// with it self has a class of its own, which no call site has seen. (Rails
// runs its callbacks, scopes and direct routes this way, on the controller,
// the view and the records.)
func (mrb *MrbState) callProcOn(p *RProc, self Value, inClass bool, args []Value, kw Value) (Value, error) {
	if tc := self.Class(); inClass && tc != nil {
		return mrb.callProcUnder(p, self, tc, args, kw, false)
	}
	if self.basic() != nil && p.noDefs(mrb) {
		return mrb.callProcUnder(p, self, mrb.ClassOf(self), args, kw, true)
	}
	tc, _ := mrb.SingletonClass(self) // nil: self can have none
	return mrb.callProcUnder(p, self, tc, args, kw, false)
}

// noDefs reports whether block p and the blocks in it have nothing that
// depends on where a def goes.
func (p *RProc) noDefs(mrb *MrbState) bool {
	if p.irep == nil {
		return p.aot == nil || p.aot.sig != nil && p.aot.sig.NoDef
	}
	cd := p.irep.decoded(mrb)
	if cd.noDefs == 0 {
		cd.noDefs = -1
		if irepNoDefs(p.irep, mrb.Name) {
			cd.noDefs = 1
		}
	}
	return cd.noDefs > 0
}

func irepNoDefs(ir *Irep, name func(MrbSym) string) bool {
	ins, ok := rawInsns(ir)
	if !ok {
		return false
	}
	for _, in := range ins {
		switch in.Op {
		case OpDEF, OpTDEF, OpSDEF, OpTCLASS, OpSCLASS, OpCLASS, OpMODULE, OpEXEC, OpALIAS, OpUNDEF, OpSUPER, OpARGARY:
			return false
		}
	}
	for _, s := range ir.Syms {
		if n := name(s); evalLikeName(n) || n == "__defined_super?" {
			return false
		}
	}
	for _, r := range ir.Reps {
		if !irepNoDefs(r, name) {
			return false
		}
	}
	return true
}

// defTargetFor gives the block around frame ci the singleton class that it
// was run without, before code is evaluated in it.
func (mrb *MrbState) defTargetFor(ci *CallInfo) {
	for p := ci.proc; p != nil; p = p.upper {
		if p.flags&procNoDef != 0 {
			if sc, err := mrb.SingletonClass(mrb.c.stack[ci.base]); err == nil {
				if ci.tc == p.tc {
					ci.tc = sc
				}
				p.tc = sc
				p.flags &^= procNoDef
				mrb.wb(&p.RBasic, sc.val)
			}
			return
		}
		if p.isScope() {
			return
		}
	}
}

func (mrb *MrbState) callProcUnder(p *RProc, self Value, tc *RClass, args []Value, kw Value, noDef bool) (Value, error) {
	if p.irep == nil && p.aot == nil {
		return mrb.CallProcKw(p, self, args, kw, nil)
	}
	// a pooled copy of the proc whose scope is tc: `def` inside defines there
	q := mrb.allocProc()
	*q = *p
	q.flags &^= procEscaped | procLazy | procInPE
	q.flags |= procScope
	if p.irep != nil && !p.isScope() {
		q.flags |= procEvalTarget
	}
	q.tc = tc
	if noDef {
		q.flags |= procNoDef
	}
	var sc *AotScope
	if q.aot != nil && tc != nil && self.Class() == tc {
		// class_eval, Class.new & co. of a compiled block: a body of tc, with
		// a default visibility of its own (a bare private, module_function);
		// it runs in the frame the call pushes
		sc = mrb.AotScopePush(self, false)
		sc.ci++
	}
	v, err := mrb.CallProcKw(q, self, args, kw, nil)
	mrb.AotScopePop(sc)
	if q.flags&procEscaped == 0 && len(mrb.freeProcs) < 512 {
		*q = RProc{}
		mrb.freeProcs = append(mrb.freeProcs, q)
	}
	return v, err
}
