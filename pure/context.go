// Context and CallInfo: value stack and call frames.
// Port of: include/mruby.h (mrb_context, mrb_callinfo), src/vm.c (cipush, cipop)

package pure

import "slices"

// CallInfo is one call frame (mrb_callinfo).
type CallInfo struct {
	n  uint8 // positional argument count; 15 = packed in an Array
	kw bool  // keyword arguments are present (a Hash after the positionals)
	// kwFresh: that Hash was packed for this call from literal k: v pairs
	// (vmSendFrom), so nothing else holds it and the callee may consume it
	kwFresh bool
	// nkw keyword pairs passed without a Hash (vmSendFrom kwUnpackTarget):
	// kwbuf holds key, value, key, value ...; kwUsed marks the pairs
	// OP_KARG took. kwbuf keeps its capacity from frame to frame.
	nkw        uint8
	kwUsed     uint16
	kwbuf      []Value
	cci        uint8 // how the frame was entered (cinfo*)
	vis        uint8
	inlineIter bool // blockRunner frame standing in for vmInlineIntTimes/vmInlineAryEach
	mid        MrbSym
	proc       *RProc
	// cd: proc's decoded code in this state, filled by the interpreter
	// loop the first time it switches to the frame (nil: not yet); every
	// assignment to proc resets it
	cd  *code
	blk *RProc
	// lazyP is the last lazy block this frame made (makeProc): the next
	// OP_BLOCK of the same literal reuses it while nothing captured it
	lazyP *RProc
	base  int // stack index of R0 (self)
	pc    int
	env   *REnv
	tc    *RClass // target class: where the method was found (for super)
	acc   int     // register of the caller that receives the result
	svar  svarSlot
	using []*RClass
}

// How a frame was entered (CINFO_*).
const (
	cinfoNone    = 0 // a call from bytecode, in the same VM loop
	cinfoSkip    = 1 // a new top-level run on an existing stack
	cinfoDirect  = 2 // a call from Go (Funcall, Yield): the VM loop returns to Go
	cinfoResumed = 3
	// cinfoNew: initialize run by Class#new from bytecode (invokeNew), in
	// the same VM loop as cinfoNone; its caller gets self, not the result
	cinfoNew = 4
)

// callMaxArgs is CALL_MAXARGS: n or k == 15 means "packed".
const callMaxArgs = 15

// Context is an execution context: a value stack and a frame stack
// (struct mrb_context). The root context runs the program; each Fiber has
// its own.
type Context struct {
	// keyBufs are keyOfSeen's scratch buffers for Array keys, per depth
	keyBufs [][]byte
	stack   []Value
	cis     []*CallInfo // frames; pointers stay valid when the slice grows
	freePE  []*procEnv  // lazy blocks' procEnvs to reuse (proc.go releaseEnv)
	// compiled frames' envs to reuse, by register count (AotEnvRelease),
	// and the blocks made with them
	freeAotEnv [64][]*AotEnv
	aotSeq     uint64 // compiled frames begun (AotEnv.seq)
	freeAotBlk []*aotBlockProc
	aotFrames  []aotSourceFrame
	// values Go code keeps between the steps of an #each it walks
	// (enum_fast.go): roots that an #each's own arena restore does not drop
	enumRoots []Value
	// masgn holds the Hash of the values of this thread's or fiber's
	// multiple assignments in progress, by site (kernelMasgnTable): one
	// per Context, as another thread may run the same assignment between
	// its two steps
	masgn      [1]Value
	ci         int // index of the current frame
	prev       *Context
	status     FiberState
	vmexec     bool
	fib        *RFiber
	thread     *rubyThread
	catchDepth int
	eqStack    [8]eqPair
	eqOverflow []eqPair
	eqDepth    int // Array/Hash/Struct/Data ==, eql?, <=> calls under way
	hashCycle  bool
	hashingObj []*RBasic // Arrays, Hashes, Structs and Data being hashed
}

type eqPair struct {
	a, b Value
	op   byte
}

// hashEnter starts the #hash of b (or nil for an anonymous array literal);
// entered is false when b is under way already (b contains itself), in which
// case hashCycle is set and hashLeave must not be called.
func (c *Context) hashEnter(b *RBasic) (entered, outer bool) {
	if b != nil && slices.Contains(c.hashingObj, b) {
		c.hashCycle = true
		return false, false
	}
	outer = len(c.hashingObj) == 0
	c.hashingObj = append(c.hashingObj, b)
	return true, outer
}

func (c *Context) hashLeave(outer bool) {
	n := len(c.hashingObj) - 1
	c.hashingObj[n] = nil
	c.hashingObj = c.hashingObj[:n]
	if outer {
		c.hashCycle = false
	}
}

func newContext() *Context {
	c := &Context{stack: make([]Value, 128), cis: make([]*CallInfo, 32)}
	for i := range c.cis {
		c.cis[i] = &CallInfo{}
	}
	return c
}

// CI returns the current frame.
func (c *Context) CI() *CallInfo { return c.cis[c.ci] }

// stackExtend makes room for n registers above the current frame's base
// (stack_extend). Registers are index-addressed, so growing moves nothing
// that needs fixing.
func (c *Context) stackExtend(base, n int) {
	if base+n > len(c.stack) {
		c.stackGrow(base + n)
	}
}

//go:noinline
func (c *Context) stackGrow(need int) {
	size := len(c.stack) * 2
	for size < need {
		size *= 2
	}
	ns := make([]Value, size)
	copy(ns, c.stack)
	c.stack = ns
}

// cipush pushes a frame whose R0 is the caller's R[a]
// (cipush(mrb, push_stacks, cci, target_class, proc, blk, mid, argc)).
func (mrb *MrbState) cipush(a int, cci uint8, tc *RClass, proc *RProc, blk *RProc, mid MrbSym, argc uint16) (*CallInfo, bool) {
	c := mrb.c
	prev := c.cis[c.ci]
	if c.ci+1 >= len(c.cis) {
		if len(c.cis) >= maxCallDepth {
			mrb.exc = mrb.newExc(mrb.makeSysStackError(), "stack level too deep").basic()
			return prev, false
		}
		n := len(c.cis)
		c.cis = append(c.cis, make([]*CallInfo, n)...)
		for i := n; i < len(c.cis); i++ {
			c.cis[i] = &CallInfo{}
		}
	}
	c.ci++
	ci := c.cis[c.ci]
	kwbuf := ci.kwbuf
	clear(kwbuf) // the old keyword values stay unreachable
	kwbuf = kwbuf[:0]
	*ci = CallInfo{
		mid:  mid,
		proc: proc,
		blk:  blk,
		base: prev.base + a,
		n:    uint8(argc & 0xf),
		kw:   argc>>4 != 0,
		cci:  cci,
		tc:   tc,
		acc:  a,
	}
	ci.kwbuf = kwbuf
	return ci, true
}

// kwFind is the index of the last pair passed for key k (unpacked
// keywords: a repeated key's last value wins, as in a Hash), or -1.
func (ci *CallInfo) kwFind(k Value) int {
	for i := int(ci.nkw) - 1; i >= 0; i-- {
		if ci.kwbuf[2*i].Identical(k) {
			return i
		}
	}
	return -1
}

// kwTake is OP_KARG on unpacked keywords: the value for k, marking every
// pair with that key as taken.
func (ci *CallInfo) kwTake(k Value) (Value, bool) {
	i := ci.kwFind(k)
	if i < 0 {
		return nilValue, false
	}
	for j := 0; j < int(ci.nkw); j++ {
		if ci.kwbuf[2*j].Identical(k) {
			ci.kwUsed |= 1 << j
		}
	}
	return ci.kwbuf[2*i+1], true
}

// kwUnused is the first unpacked keyword no OP_KARG took (OP_KEYEND).
func (ci *CallInfo) kwUnused() (Value, bool) {
	for j := 0; j < int(ci.nkw); j++ {
		if ci.kwUsed&(1<<j) == 0 {
			return ci.kwbuf[2*j], true
		}
	}
	return nilValue, false
}

// kwUnusedAll are the unpacked keywords no OP_KARG took.
func (ci *CallInfo) kwUnusedAll() []Value {
	var out []Value
	for j := 0; j < int(ci.nkw); j++ {
		if ci.kwUsed&(1<<j) == 0 {
			out = append(out, ci.kwbuf[2*j])
		}
	}
	return out
}

// cipop pops the current frame, closing its env (cipop).
func (mrb *MrbState) cipop() *CallInfo {
	c := mrb.c
	ci := c.cis[c.ci]
	if ci.env != nil {
		if callProfEnabled {
			callProfEnvPop(ci.env)
		}
		ci.env.bidx = ciBidx(ci)
		c.releaseEnv(mrb, ci.env)
	}
	if ci.blk != nil && c.ci > 0 {
		c.dropBlock(ci)
	}
	ci.env = nil
	ci.blk = nil
	ci.proc = nil
	ci.lazyP = nil
	c.ci--
	return c.cis[c.ci]
}

// dropBlock ends top frame ci's hold on its block: a block of the caller's
// frame is now an orphan (a later break from it has no call to leave).
func (c *Context) dropBlock(ci *CallInfo) {
	if b := ci.blk; !b.strict() && b.env != nil && b.env == c.cis[c.ci-1].env {
		b.flags |= procOrphan
	}
	ci.blk = nil
}

// bidxOf is mrb_bidx: the register of the block from n/k.
func bidxOf(n, k int) int {
	if n == callMaxArgs {
		n = 1
	}
	if k == callMaxArgs {
		n++
	} else {
		n += k * 2
	}
	return n + 1
}

// ciBidx is ci_bidx: the block register of a frame.
func ciBidx(ci *CallInfo) int {
	n := int(ci.n)
	if n == callMaxArgs {
		n = 1
	}
	if ci.kw {
		n++
	}
	return n + 1
}

// frameTop is the number of registers a frame uses (mrb_ci_nregs).
func frameTop(ci *CallInfo) int {
	if ci.proc != nil && ci.proc.irep != nil {
		n := int(ci.proc.irep.Nregs)
		if b := ciBidx(ci) + 1; b > n {
			n = b
		}
		return n
	}
	return ciBidx(ci) + 1
}

func (ci *CallInfo) selfValue(c *Context) Value { return c.stack[ci.base] }

func (mrb *MrbState) ciArgc(ci *CallInfo) int {
	if ci.n == callMaxArgs {
		v := mrb.c.stack[ci.base+1]
		if v.Type() == MrbTTArray {
			return len(v.ary().slice())
		}
		return 0
	}
	return int(ci.n)
}

// kwIndex is the register of the keyword hash of a frame (mrb_ci_kidx).
func (mrb *MrbState) kwIndex(ci *CallInfo) int {
	if ci.n == callMaxArgs {
		return 2
	}
	return int(ci.n) + 1
}

// frameArgs returns the positional arguments of a frame, unpacking a
// packed Array.
func (mrb *MrbState) frameArgs(ci *CallInfo) []Value {
	regs := mrb.c.stack[ci.base:]
	if ci.n == callMaxArgs {
		if regs[1].Type() == MrbTTArray {
			return regs[1].ary().slice()
		}
		return nil
	}
	return regs[1 : 1+int(ci.n)]
}
