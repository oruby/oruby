// Runtime of the Go code the AOT compiler (compiler/) generates: types, state, definitions.
// Port of: none (oruby's goaot.go, the same API over this runtime instead of cgo)

package pure

import (
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"unsafe"
)

// Compiled methods and blocks are Go functions of type AotFunc. An exception
// stays pending in mrb.exc while compiled code returns it as a Go error
// (AotErr), frame by frame, until a rescue or ensure handler takes it or it
// reaches a method the VM called, which raises it there. This is the same
// protocol Go methods follow: `return mrb.Raise(...)`.
//
// The generated code is the cgo build's, with this package imported under the
// name oruby: every identifier it uses exists here with the same signature.

// AotFunc is the signature of a compiled irep (method, block or class body).
type AotFunc func(mrb *MrbState, self Value, args []Value, blk Value, cx *AotCtx, up *AotEnv) (Value, error)

// AotFunc0, AotFunc1, AotFunc2 are fixed-arity entry points of compiled
// methods with 0, 1 or 2 required positional arguments.
type AotFunc0 func(mrb *MrbState, self Value, blk Value, cx *AotCtx) (Value, error)
type AotFunc1 func(mrb *MrbState, self Value, blk Value, cx *AotCtx, a1 Value) (Value, error)
type AotFunc2 func(mrb *MrbState, self Value, blk Value, cx *AotCtx, a1, a2 Value) (Value, error)

// AotFastFuncs holds the optional fixed-arity entry points of a compiled method.
type AotFastFuncs struct {
	Fn0 AotFunc0
	Fn1 AotFunc1
	Fn2 AotFunc2
}

// AotPkgTables holds one compiled package's interned symbols, string literal
// prototypes and inline caches, per state.
type AotPkgTables struct {
	Syms []MrbSym
	Strs []Value
	ICs  []AotIC
	// fnICs are the inline caches by function, for packages of a grouped
	// build: a block (*[n]AotIC) made when the function first runs (FnICs).
	// icBlocks lists the blocks made, for the collector.
	fnICs    []unsafe.Pointer
	icBlocks [][]AotIC
}

var nextAotPkgID atomic.Int32

// AotNextPkgID allocates a process-wide id for a compiled Go package.
func AotNextPkgID() int { return int(nextAotPkgID.Add(1) - 1) }

// AotCref is the lexical class nesting used for constant lookup.
type AotCref struct {
	Class Value
	Up    *AotCref
	cls   *RClass // Class as a class, filled by class()
}

// class is Class as *RClass (nil when it is not a class or module),
// cached: a block made under this cref takes it as its target class.
func (cr *AotCref) class() *RClass {
	if cr.cls == nil {
		cr.cls = cr.Class.Class()
	}
	return cr.cls
}

// AotCtx is the method level context a method shares with its blocks.
type AotCtx struct {
	Cref      *AotCref
	DefTarget Value          // target class override (instance_exec/class_exec blocks, define_method)
	Mid       MrbSym         // method name, for super
	Super     unsafe.Pointer // *RClass the method was found in, for super
}

// AotEnv is the register file of a compiled frame that blocks capture. R is
// a plain Go slice: the Go collector keeps it alive as long as a block does.
type AotEnv struct {
	R      []Value
	Ary    Value
	Up     *AotEnv
	Root   unsafe.Pointer // *Context the frame runs in
	Active uint64         // block literal call sites (by child index) currently running
	Done   bool           // frame has returned
	ci     int            // c.ci when the frame began
	seq    uint64         // Context.aotSeq when the frame began
	// escaped: a block made with this env (or an inner one) may outlive the
	// frame (proc.go escapeProc); otherwise AotEnvRelease reuses the env
	escaped bool
	// blocks made with this env (AotBlockSig), reused with it; blocksBuf
	// holds the first few without a separate allocation
	blocks    []*aotBlockProc
	blocksBuf [4]*aotBlockProc
	// gcOld: in MrbState.oldAotEnvs, which minor collections scan as roots;
	// gcScan: the next one must scan it (its frame still runs, a nursery
	// value was stored in it since, or the last scan saw one)
	gcOld, gcScan bool
}

// aotBlockProc is a compiled block's Proc and state in one allocation.
type aotBlockProc struct {
	p  RProc
	bd aotBlock
}

// AotBlockCallBegin marks the call site passing block literal idx as running.
func (env *AotEnv) AotBlockCallBegin(idx int) {
	if idx < 64 {
		env.Active |= 1 << uint(idx)
	}
}

// AotBlockCallEnd marks the call site passing block literal idx as finished.
func (env *AotEnv) AotBlockCallEnd(idx int) {
	if idx < 64 {
		env.Active &^= 1 << uint(idx)
	}
}

// AotSig is the argument signature of a compiled method or block: its
// OP_ENTER aspec and the parameter list ("kind:name;kind:name").
type AotSig struct {
	Aspec  uint32
	KeyReq bool
	Params string
	Known  bool
	// Direct: no break and no non-local return, so proc.call may run it from Go
	Direct       bool
	KeywordPairs bool // the generated prologue can consume literal keyword pairs
	File         string
	Line         int
	// Body is the shape of a trivial method body the compiler saw (AotBody*),
	// for the idioms that check what a method returns (erb_fast.go); BodyIV
	// names the instance variable of AotBodyIvarNil and the method of
	// AotBodySelfCall
	Body   uint8
	BodyIV string
	// Capture is 1 + the outer frame's register the block's whole body reads
	// (`{ value }`), 0 for any other body (aotEntry.pickCaptured)
	Capture int
	// NoDef: a block in which nothing depends on where a def goes
	// (RProc.noDefs); false when that is not known
	NoDef bool
}

// Trivial method bodies (AotSig.Body), as irepReturnsConstBool,
// irepReturnsSelf and irepReturnsIvarNil recognize them in bytecode.
const (
	AotBodyNone     uint8 = iota
	AotBodyTrue           // only returns true
	AotBodyFalse          // only returns false
	AotBodySelf           // only returns self
	AotBodyIvarNil        // only returns @x.nil?
	AotBodySelfCall       // only returns a call of BodyIV on self, without arguments
)

// AotScope is the method definition scope saved by AotScopePush.
type AotScope struct {
	private bool
	prev    *AotScope // the enclosing compiled body's scope
	// the class body: its class, the frame it runs above and the default
	// visibility of its defs (a bare private & co., setDefaultVis)
	class Value
	ctx   *Context
	ci    int
	vis   uint8
	// the body itself is calling define_method or attr_* (AotBodyDef)
	defining bool
}

// aotMethod is a compiled method: what a Method of kind "compiled" calls.
type aotMethod struct {
	body   uint8 // AotSig.Body
	bodyIV MrbSym
	// ctxc is the last AotCtx made for a call (needCtx): reused while the
	// method name and owner are the same (an AotCtx is never written)
	ctxc *AotCtx
	// params is the compiler's parameter list ("req:name;opt:x;block:b"),
	// for Method#parameters; sigKnown when it was given
	params       string
	sigKnown     bool
	file         string
	line         int
	fn           AotFunc
	fn0          AotFunc0
	fn1          AotFunc1
	fn2          AotFunc2
	cx           *AotCtx
	needCtx      bool
	acceptsKw    bool
	keywordPairs bool
	r2kw         bool
	mid          MrbSym
	defClass     *RClass
}

// aotBlock is the state of a compiled block Proc (RProc.aot).
type aotBlock struct {
	fn   AotFunc
	self Value
	cx   *AotCtx
	env  *AotEnv
	sig  *AotSig
	// the context last derived for a define_method body or instance_exec
	// (read-only, reused while its class and method name match)
	bodyCx *AotCtx
}

// aotSlot is a compiled method a typed fast path relies on (AotCompiledMethodOK):
// the method, and the receiver class and serial it was last confirmed for.
type aotSlot struct {
	m      *aotMethod
	cls    *RClass
	serial uint32
}

// aotUnwind is the exception object of a break or non-local return crossing
// compiled frames; its class is one of aotState.breakClass/returnClass.
type aotUnwind struct {
	RException
	tag unsafe.Pointer
	idx int
	val Value
	// err is the AotError compiled frames return for it (one allocation
	// for both; exceptions are never recycled)
	err AotError
}

type aotState struct {
	breakClass, returnClass *RClass
	// unwindMsg is the frozen message every aotUnwind shares
	unwindMsg    Value
	topCx        *AotCtx
	scopePrivate bool      // the definition scope: top level defs are private
	defPublic    bool      // AotDefPublic
	scope        *AotScope // the innermost compiled body running
	// enterLast and enterKw: the call into a compiled method that is about
	// to run (setEnterKw), so that its OP_ENTER knows whether the trailing
	// Hash is keywords; matched by the address of the last argument
	enterLast           *Value
	enterKw             bool
	vcall               vcallSite // see vcallSite
	intDisabled         int
	depth               int
	pkgTables           []*AotPkgTables
	slots               []aotSlot
	core                [aotCoreCount]aotCoreSlot
	idx                 [aotIdxCount]aotCoreSlot
	consts              [aotConstCacheSize]aotConstEntry
	symSend, symSend2   MrbSym
	symPubSend, symCall MrbSym
	symToProc           MrbSym
	mcache              [aotMcacheSize]aotEntry
	argBuf              []Value
	// kwPairs are the literal keyword pairs of the call being made, in
	// argBuf (AotCallKw to AotTakeKeywordPairs)
	kwPairs      []Value
	directStrict []aotStrictFrame
	// ownedKw is a keyword Hash a call made from literal pairs for the
	// compiled method it calls: that method's **rest may take it uncopied
	// (the first aotEnter takes or drops it)
	ownedKw Value
}

type aotStrictFrame struct {
	p   *RProc
	ci  int
	seq uint64 // Context.aotSeq when the lambda was called
}

// aotMaxDepth bounds nested direct Go calls between compiled methods; deeper
// calls raise SystemStackError as the VM does at its frame limit.
const aotMaxDepth = 10000

// AotPending marks a return or jump pending through an ensure clause (never a
// regular Ruby value).
var AotPending = undefValue

// AotCallerDir is the directory of the Ruby file that called the running
// Go method ("" when unknown): a compiled require_relative hook called
// from bytecode resolves against it.
func (mrb *MrbState) AotCallerDir() string {
	start := mrb.c.ci - 1
	if mrb.frameless() {
		start = mrb.c.ci // no frame of its own: the current one is the caller's
	}
	if f := callerFileFrom(mrb, start); f != "" {
		return filepath.Dir(f)
	}
	return ""
}

// AotInit prepares the state for compiled code. It can be called many times.
func (mrb *MrbState) AotInit() {
	if mrb.aot != nil {
		return
	}
	st := &aotState{topCx: &AotCtx{}}
	st.breakClass = mrb.newClass(mrb.exceptionClass)
	st.breakClass.name = "ORubyAotBreak"
	st.returnClass = mrb.newClass(mrb.exceptionClass)
	st.returnClass.name = "ORubyAotReturn"
	st.symSend = mrb.Intern("send")
	st.symSend2 = mrb.Intern("__send__")
	st.symPubSend = mrb.Intern("public_send")
	st.symCall = mrb.Intern("call")
	st.symToProc = mrb.Intern("to_proc")
	mrb.aot = st
	mrb.aotInitCore()
}

// AotTopCtx returns the context of top-level code.
func (mrb *MrbState) AotTopCtx() *AotCtx {
	mrb.AotInit()
	return mrb.aot.topCx
}

// AotInitPkg makes the per-state tables of compiled package pkgID.
func (mrb *MrbState) AotInitPkg(pkgID int, syms []string, strs []string, numICs int) *AotPkgTables {
	mrb.AotInit()
	st := mrb.aot
	if pkgID >= len(st.pkgTables) {
		grown := make([]*AotPkgTables, pkgID+4)
		copy(grown, st.pkgTables)
		st.pkgTables = grown
	}
	var tSyms []MrbSym
	if mrb.shared != nil {
		tSyms = mrb.shared.getOrInternPkgSyms(pkgID, syms)
	} else {
		tSyms = make([]MrbSym, len(syms))
		for i, s := range syms {
			tSyms[i] = mrb.Intern(s)
		}
	}
	t := &AotPkgTables{Syms: tSyms, Strs: make([]Value, len(strs)), ICs: make([]AotIC, numICs)}
	for i, s := range strs {
		t.Strs[i] = mrb.StrNew(s)
		mrb.pinNursery(t.Strs[i])
	}
	st.pkgTables[pkgID] = t
	return t
}

// AotInitPkgFns is AotInitPkg for a package whose functions take their
// inline caches from FnICs, numFns of them.
func (mrb *MrbState) AotInitPkgFns(pkgID int, syms []string, strs []string, numFns int) *AotPkgTables {
	t := mrb.AotInitPkg(pkgID, syms, strs, 0)
	t.fnICs = make([]unsafe.Pointer, numFns)
	return t
}

// FnICs is the block of n inline caches (*[n]AotIC) of the package's
// function fn, which calls this at entry.
func (t *AotPkgTables) FnICs(fn, n int) unsafe.Pointer {
	if p := t.fnICs[fn]; p != nil {
		return p
	}
	return t.newFnICs(fn, n)
}

//go:noinline
func (t *AotPkgTables) newFnICs(fn, n int) unsafe.Pointer {
	b := make([]AotIC, n)
	t.icBlocks = append(t.icBlocks, b)
	p := unsafe.Pointer(unsafe.SliceData(b))
	t.fnICs[fn] = p
	return p
}

// eachIC calls f with every inline cache there is.
func (t *AotPkgTables) eachIC(f func(*AotIC)) {
	for i := range t.ICs {
		f(&t.ICs[i])
	}
	for _, b := range t.icBlocks {
		for i := range b {
			f(&b[i])
		}
	}
}

// AotPkg returns the tables of compiled package pkgID.
func (mrb *MrbState) AotPkg(pkgID int) *AotPkgTables { return mrb.aot.pkgTables[pkgID] }

// InternSymbols interns names into the symbols ptrs point at.
func (mrb *MrbState) InternSymbols(names []string, ptrs []*MrbSym) {
	for i, n := range names {
		*ptrs[i] = mrb.Intern(n)
	}
}

// --- errors -----------------------------------------------------------------

// AotError is a Ruby exception in flight through compiled Go frames.
type AotError struct {
	mrb *MrbState
	Exc Value
}

func (e *AotError) Error() string {
	if e.mrb == nil || e.Exc.IsNil() {
		return "ruby exception"
	}
	return (&RubyError{mrb: e.mrb, exc: e.Exc.basic()}).Error()
}

// HasExc reports whether an exception is pending.
func (mrb *MrbState) HasExc() bool { return mrb.exc != nil }

// ExcClear drops the pending exception.
func (mrb *MrbState) ExcClear() { mrb.exc = nil }

// AotErr returns the pending exception as an error (it stays pending).
func (mrb *MrbState) AotErr() error {
	if mrb.exc == nil {
		return &AotError{mrb, nilValue}
	}
	mrb.aotCaptureBacktrace()
	// every compiled frame the exception passes returns it again: one
	// AotError per exception (it is never changed)
	// compared by value: the cached exception may since have been collected
	// (its id then indexes nothing, or another object of the same value,
	// for which this AotError is the same)
	if l := mrb.aotLastErr; l != nil && l.Exc == objValue(mrb.exc) {
		return l
	}
	l := &AotError{mrb, objValue(mrb.exc)}
	mrb.aotLastErr = l
	return l
}

// aotCaptureBacktrace gives a raised exception its backtrace when compiled
// code first takes it up (returns it, AotErr, or tests it for a rescue,
// AotExcIsUnwind), as vmUnwindRaise does for the VM: the raising compiled
// frame is still on aotFrames then.
func (mrb *MrbState) aotCaptureBacktrace() {
	if mrb.exc.tt != MrbTTException {
		return
	}
	e := (*RException)(unsafePointer(mrb.exc))
	if !e.noBacktrace && e.backtrace.IsNil() && len(e.rawBT) == 0 {
		e.rawBT = mrb.captureRawBacktrace()
	}
}

// AotBoundaryErr takes the pending exception at the boundary of a compiled
// program: the error Run returns.
func (mrb *MrbState) AotBoundaryErr() error {
	if err := mrb.takeError(); err != nil {
		return err
	}
	return errors.New("compiled Ruby call failed without a pending exception")
}

// aotPend makes err the pending exception (an error from Funcall & co. has
// taken it) and returns the error compiled code passes on.
func (mrb *MrbState) aotPend(err error) error {
	if mrb.exc == nil {
		mrb.exc = mrb.errExc(err) // also an AotError's exception
	}
	return mrb.AotErr()
}

// AotRaiseValue makes the error compiled code returned pending again, for a
// Go method returning to the VM.
func (mrb *MrbState) AotRaiseValue(err error) Value {
	mrb.aotPend(err)
	return nilValue
}

// AotSetExc raises exception object exc (pending) and returns the error.
func (mrb *MrbState) AotSetExc(exc Value) error {
	if exc.IsNil() {
		mrb.exc = nil
	} else {
		mrb.exc = exc.basic()
	}
	return mrb.AotErr()
}

// AotExcept implements OP_EXCEPT: takes the pending exception.
func (mrb *MrbState) AotExcept() Value {
	v := objValue(mrb.exc)
	mrb.exc = nil
	mrb.GCProtect(v) // as aotCatchUnwind: a compiled register is no GC root
	return v
}

// AotArgnumError raises ArgumentError for a wrong argument count.
func (mrb *MrbState) AotArgnumError(argc, min, max int) error {
	mrb.exc = mrb.errExc(mrb.argnumErrorRange(argc, min, max))
	return mrb.AotErr()
}

// --- unwinding: break and non-local return across compiled frames ---------------

func (mrb *MrbState) aotUnwind(cls *RClass, val Value, tag unsafe.Pointer, idx int) error {
	if opStatEnabled {
		opStatPaths[pathUnwind]++
	}
	mrb.AotInit()
	e := &aotUnwind{tag: tag, idx: idx, val: val}
	e.tt = MrbTTException
	e.setClass(cls)
	// one frozen message for all unwinds (aotState.unwindMsg)
	st := mrb.aot
	if st.unwindMsg.IsNil() {
		st.unwindMsg = mrb.StrNew("unexpected break or return")
		st.unwindMsg.basic().frozen = true
	}
	e.mesg = st.unwindMsg
	// control flow, not an error: no backtrace (a LocalJumpError made of
	// one that finds no target gets its own)
	e.noBacktrace = true
	mrb.registerObj(&e.RBasic)
	mrb.exc = &e.RBasic
	e.err = AotError{mrb, objValue(&e.RBasic)}
	mrb.aotLastErr = &e.err
	return &e.err
}

func (mrb *MrbState) aotCatchUnwind(cls *RClass, tag unsafe.Pointer, idx int) (Value, bool) {
	if mrb.exc == nil || mrb.aot == nil || mrb.exc.classID != classIDOf(cls) {
		return nilValue, false
	}
	u := (*aotUnwind)(unsafe.Pointer(mrb.exc))
	if u.tag != tag || u.idx != idx {
		return nilValue, false
	}
	mrb.exc = nil
	// Only the unwind held the value once a VM loop it passed trimmed the
	// arena, and the compiled frame that gets it is no GC root.
	mrb.GCProtect(u.val)
	return u.val, true
}

// AotBreak raises a break from block idx created in frame env. When the call
// that received the block has returned, it is a LocalJumpError.
func (mrb *MrbState) AotBreak(val Value, env *AotEnv, idx int) error {
	mrb.AotInit()
	if env != nil && (env.Root != unsafe.Pointer(mrb.c) || (idx < 64 && env.Active&(1<<uint(idx)) == 0)) {
		return mrb.AotSetExc(mrb.newExc(mrb.localJumpError, "break from proc-closure"))
	}
	return mrb.aotUnwind(mrb.aot.breakClass, val, unsafe.Pointer(env), idx)
}

// AotCatchBreak takes a pending break from block idx of frame env.
func (mrb *MrbState) AotCatchBreak(env *AotEnv, idx int) (Value, bool) {
	if mrb.aot == nil {
		return nilValue, false
	}
	return mrb.aotCatchUnwind(mrb.aot.breakClass, unsafe.Pointer(env), idx)
}

// AotReturn raises a non-local return to method frame home.
func (mrb *MrbState) AotReturn(val Value, home *AotEnv) error {
	mrb.AotInit()
	st := mrb.aot
	// A running lambda is the target only when it began after the return's
	// home method frame: one that was already running when home was called
	// (an ActiveSupport callback lambda calling the method) is not inside it.
	live := home != nil && !home.Done && home.Root == unsafe.Pointer(mrb.c)
	if n := len(st.directStrict); n > 0 {
		sf := st.directStrict[n-1]
		if mrb.c.ci == sf.ci && (!live || sf.seq > home.seq) {
			return mrb.aotUnwind(st.returnClass, val, unsafe.Pointer(sf.p), 0)
		}
	}
	for i := mrb.c.ci; i >= 0 && (!live || i > home.ci); i-- {
		p := mrb.c.cis[i].proc
		if p == nil {
			continue
		}
		if p.strict() && p.aot != nil && p.flags&procScope == 0 {
			return mrb.aotUnwind(st.returnClass, val, unsafe.Pointer(p), 0)
		}
		if p.flags&procScope != 0 {
			break
		}
	}
	if home == nil || home.Done || home.Root != unsafe.Pointer(mrb.c) {
		return mrb.AotSetExc(mrb.newExc(mrb.localJumpError, "unexpected return"))
	}
	return mrb.aotUnwind(st.returnClass, val, unsafe.Pointer(home), 0)
}

// AotCatchReturn takes a pending return to frame home.
func (mrb *MrbState) AotCatchReturn(home *AotEnv) (Value, bool) {
	if mrb.aot == nil {
		return nilValue, false
	}
	return mrb.aotCatchUnwind(mrb.aot.returnClass, unsafe.Pointer(home), 0)
}

// AotExcIsUnwind reports whether the pending exception is a break or return,
// which rescue clauses must not catch.
func (mrb *MrbState) AotExcIsUnwind() bool {
	if mrb.exc == nil {
		return false
	}
	mrb.aotCaptureBacktrace()
	if mrb.exc.tt == MrbTTBreak {
		return true
	}
	return mrb.aot != nil && (mrb.exc.classID == classIDOf(mrb.aot.breakClass) || mrb.exc.classID == classIDOf(mrb.aot.returnClass))
}

// AotIsUnwindValue reports whether v is a break or return in flight.
func (mrb *MrbState) AotIsUnwindValue(v Value) bool {
	if v.Type() == MrbTTBreak {
		return true
	}
	if mrb.aot == nil || v.Type() != MrbTTException {
		return false
	}
	cid := v.basic().classID
	return cid == classIDOf(mrb.aot.breakClass) || cid == classIDOf(mrb.aot.returnClass)
}

// AotLocalJumpCheck turns a break or return that found no target into a
// LocalJumpError (at the top level).
func (mrb *MrbState) AotLocalJumpCheck() {
	if mrb.exc != nil && mrb.exc.tt != MrbTTBreak && mrb.AotExcIsUnwind() {
		mrb.exc = mrb.newExc(mrb.localJumpError, "break from proc-closure").basic()
	}
}

// --- definition scope and lexical context ------------------------------------------

// AotScopePush starts a method definition scope: a class body (private
// false) or the top level (private true: methods defined there are private).
func (mrb *MrbState) AotScopePush(class Value, private bool) *AotScope {
	mrb.AotInit()
	s := &AotScope{private: mrb.aot.scopePrivate, prev: mrb.aot.scope, class: class, ctx: mrb.c, ci: mrb.c.ci}
	mrb.aot.scopePrivate = private
	mrb.aot.scope = s
	return s
}

// AotBodyDef says that the compiled body of class is about to call
// define_method or attr_*, whose methods take the body's default visibility
// (callerDefaultVis); AotBodyDefEnd that the call is over.
func (mrb *MrbState) AotBodyDef(class Value) {
	if s := mrb.aot.scope; s != nil && s.class.Identical(class) {
		s.defining = true
	}
}

// AotBodyDefEnd ends AotBodyDef.
func (mrb *MrbState) AotBodyDefEnd() {
	if s := mrb.aot.scope; s != nil {
		s.defining = false
	}
}

// AotScopePop restores the definition scope.
func (mrb *MrbState) AotScopePop(s *AotScope) {
	if s != nil && mrb.aot != nil {
		mrb.aot.scopePrivate = s.private
		mrb.aot.scope = s.prev
	}
}

// AotDefPublic makes the definitions that follow public whatever the scope's
// default (`def obj.x`).
func (mrb *MrbState) AotDefPublic(on bool) {
	mrb.AotInit()
	mrb.aot.defPublic = on
}

// AotDefTarget returns the class a def defines in.
func (mrb *MrbState) AotDefTarget(cx *AotCtx) Value {
	if cx != nil {
		if !cx.DefTarget.IsNil() {
			return cx.DefTarget
		}
		if cx.Cref != nil {
			return cx.Cref.Class
		}
	}
	return mrb.objectClass.Value()
}

// AotCrefClass returns the innermost lexical class (Object at the top level).
func (mrb *MrbState) AotCrefClass(cx *AotCtx) Value {
	if cx != nil && cx.Cref != nil {
		return cx.Cref.Class
	}
	return mrb.objectClass.Value()
}

// AotClassCtx creates the context of a class body (OP_EXEC).
func (mrb *MrbState) AotClassCtx(cx *AotCtx, class Value) *AotCtx {
	var up *AotCref
	if cx != nil {
		up = cx.Cref
	}
	return &AotCtx{Cref: &AotCref{Class: class, Up: up}}
}

// --- method definition ------------------------------------------------------------

// AotDefineMethod defines compiled method fn on target.
func (mrb *MrbState) AotDefineMethod(target Value, mid MrbSym, cx *AotCtx, needCtx bool, fn AotFunc) {
	mrb.AotDefineMethodFastSig(target, mid, cx, needCtx, fn, AotFastFuncs{}, AotSig{})
}

// AotDefineMethodSig is AotDefineMethod with the method's signature.
func (mrb *MrbState) AotDefineMethodSig(target Value, mid MrbSym, cx *AotCtx, needCtx bool, fn AotFunc, sig AotSig, fast ...AotFastFuncs) {
	var f AotFastFuncs
	if len(fast) > 0 {
		f = fast[0]
	}
	mrb.AotDefineMethodFastSig(target, mid, cx, needCtx, fn, f, sig)
}

// AotDefineMethodTracked defines a compiled method and records it at slot for
// AotCompiledMethodOK.
func (mrb *MrbState) AotDefineMethodTracked(slot int, target Value, mid MrbSym, cx *AotCtx, needCtx bool, fn AotFunc) {
	mrb.AotDefineMethodTrackedFastSig(slot, target, mid, cx, needCtx, fn, AotFastFuncs{}, AotSig{})
}

// AotDefineMethodTrackedSig is AotDefineMethodTracked with the signature.
func (mrb *MrbState) AotDefineMethodTrackedSig(slot int, target Value, mid MrbSym, cx *AotCtx, needCtx bool, fn AotFunc, sig AotSig, fast ...AotFastFuncs) {
	var f AotFastFuncs
	if len(fast) > 0 {
		f = fast[0]
	}
	mrb.AotDefineMethodTrackedFastSig(slot, target, mid, cx, needCtx, fn, f, sig)
}

// AotDefineMethodTrackedFastSig is AotDefineMethodTrackedSig with fixed-arity entries.
func (mrb *MrbState) AotDefineMethodTrackedFastSig(slot int, target Value, mid MrbSym, cx *AotCtx, needCtx bool, fn AotFunc, fast AotFastFuncs, sig AotSig) {
	am := mrb.aotDefine(target, mid, cx, needCtx, fn, fast, sig)
	if slot < 0 || am == nil {
		return
	}
	st := mrb.aot
	if slot >= len(st.slots) {
		grown := make([]aotSlot, slot+8)
		copy(grown, st.slots)
		st.slots = grown
	}
	st.slots[slot] = aotSlot{m: am}
}

// AotDefineMethodFastSig is AotDefineMethodSig with fixed-arity entries.
func (mrb *MrbState) AotDefineMethodFastSig(target Value, mid MrbSym, cx *AotCtx, needCtx bool, fn AotFunc, fast AotFastFuncs, sig AotSig) {
	mrb.aotDefine(target, mid, cx, needCtx, fn, fast, sig)
}

func (mrb *MrbState) aotDefine(target Value, mid MrbSym, cx *AotCtx, needCtx bool, fn AotFunc, fast AotFastFuncs, sig AotSig) *aotMethod {
	mrb.AotInit()
	if cx == nil {
		cx = mrb.aot.topCx
	}
	cls := mrb.aotDefClass(target)
	if cls == nil {
		return nil
	}
	am, m := mrb.newAotMethodEntry(cls, mid, cx, needCtx, fn, fast, sig)
	vis := VisPublic
	if !mrb.aot.defPublic {
		if mrb.aot.scopePrivate && cls == mrb.objectClass {
			vis = VisPrivate
		}
		if mid == mrb.sym.initialize || mid == mrb.sym.initializeCopy || mid == mrb.sym.respondToMissing {
			vis = VisPrivate
		}
	}
	modFunc := false
	if sc := mrb.aot.scope; !mrb.aot.defPublic && sc != nil && sc.class.Class() == cls {
		switch sc.vis {
		case visModuleFunc:
			modFunc = true
		case VisPrivate, VisProtected:
			if vis == VisPublic {
				vis = sc.vis
			}
		}
	}
	m.Vis = vis
	if modFunc {
		// after a bare module_function: a public singleton method too, the
		// instance method private (as defineMethodVM)
		sm := m
		sm.Vis = VisPublic
		mrb.DefineMethodRaw(mrb.singletonClassOf(&cls.RBasic), mid, sm)
		m.Vis = VisPrivate
	}
	mrb.DefineMethodRaw(cls, mid, m)
	mrb.noteRedefinition(cls, mid)
	if err := mrb.methodAdded(cls, mid); err != nil {
		// compiled code checks mrb.HasExc() after a definition
		mrb.exc = mrb.errExc(err)
	}
	return am
}

// newAotMethodEntry is the method table entry of compiled method fn, public.
func (mrb *MrbState) newAotMethodEntry(cls *RClass, mid MrbSym, cx *AotCtx, needCtx bool, fn AotFunc, fast AotFastFuncs, sig AotSig) (*aotMethod, Method) {
	am := &aotMethod{fn: fn, fn0: fast.Fn0, fn1: fast.Fn1, fn2: fast.Fn2, cx: cx, needCtx: needCtx,
		acceptsKw: sig.Known && sig.Aspec&0x7e != 0, keywordPairs: sig.KeywordPairs, mid: mid, defClass: cls}
	aspec := MrbAspec(sig.Aspec)
	if !sig.Known {
		aspec = ArgsAny()
	}
	am.params, am.sigKnown = sig.Params, sig.Known
	am.body = sig.Body
	if sig.BodyIV != "" {
		am.bodyIV = mrb.Intern(sig.BodyIV)
	}
	am.file, am.line = sig.File, sig.Line
	var mFlags uint16
	if needCtx {
		mFlags |= methodFlagNeedsFrame
	}
	return am, Method{Func: am.trampoline, Aspec: aspec, Vis: VisPublic, aot: am, flags: mFlags}
}

// aotDefClass is the class a definition goes to; nil with an exception
// pending when there is none or it is the singleton class of a frozen object
// (OP_SDEF).
func (mrb *MrbState) aotDefClass(target Value) *RClass {
	cls := target.Class()
	if cls == nil {
		mrb.Raise(mrb.typeError, "no class to add method to")
		return nil
	}
	if cls.tt == MrbTTSClass {
		if b := cls.attached.basic(); b != nil && b.frozen {
			mrb.exc = mrb.errExc(mrb.frozenErr(cls.attached))
			return nil
		}
	}
	return cls
}

// ctxFor is the AotCtx of a call of am as name, found in owner.
func (am *aotMethod) ctxFor(name MrbSym, owner unsafe.Pointer) *AotCtx {
	if c := am.ctxc; c != nil && c.Mid == name && c.Super == owner {
		return c
	}
	c := &AotCtx{Cref: am.cx.Cref, Mid: name, Super: owner}
	am.ctxc = c
	return c
}

// trampoline runs the compiled method when the VM or a Go caller calls it as
// a Go method.
func (am *aotMethod) trampoline(mrb *MrbState, self Value) Value {
	var args []Value
	mark, buffered := 0, false
	blk := nilValue
	cx := am.cx
	if mrb.frameless() {
		args = mrb.fl.args
		blk = mrb.GetArgsBlock()
	} else {
		// GetArgs, with the keyword Hash appended in the argument buffer
		// instead of a copy of the arguments per call (released below)
		ci := mrb.goFrame()
		args = mrb.frameArgs(ci)
		if ci.kw {
			if kwv := mrb.c.stack[ci.base+mrb.kwIndex(ci)]; kwv.Type() == MrbTTHash && kwv.hash().size() > 0 {
				st := mrb.aot
				mark = len(st.argBuf)
				st.argBuf = append(append(st.argBuf, args...), kwv)
				args = st.argBuf[mark:len(st.argBuf):len(st.argBuf)]
				buffered = true
			}
		}
		blk = mrb.GetArgsBlock()
		if am.needCtx {
			ci := mrb.goFrame()
			mid, tc := ci.mid, ci.tc
			if mid == 0 {
				mid = am.mid
			}
			if tc == nil {
				tc = am.defClass
			}
			cx = am.ctxFor(mid, unsafe.Pointer(tc))
		}
	}
	var res Value
	var err error
	// GetArgs gives the keyword Hash as the last argument
	kw := !mrb.frameless() && mrb.GetArgsKw().Type() == MrbTTHash
	if am.r2kw && kw && len(args) > 0 && args[len(args)-1].Type() == MrbTTHash {
		// ruby2_keywords: the keywords stay keywords when splatted on
		// (aotInvoke does the same for a compiled caller)
		args[len(args)-1].basic().flags |= hashFlagRuby2Kw
	}
	if blk.IsNil() {
		switch {
		case len(args) == 0 && am.fn0 != nil:
			res, err = am.fn0(mrb, self, nilValue, cx)
		case len(args) == 1 && am.fn1 != nil:
			res, err = am.fn1(mrb, self, nilValue, cx, args[0])
		case len(args) == 2 && am.fn2 != nil:
			res, err = am.fn2(mrb, self, nilValue, cx, args[0], args[1])
		default:
			mrb.setEnterKw(args, kw)
			res, err = am.fn(mrb, self, args, blk, cx, nil)
		}
	} else {
		mrb.setEnterKw(args, kw)
		res, err = am.fn(mrb, self, args, blk, cx, nil)
	}
	if buffered {
		mrb.aot.release(mark)
	}
	if err != nil {
		return mrb.AotRaiseValue(err)
	}
	return res
}

// AotDefineVMMethod defines a method whose body stays bytecode (RITE).
func (mrb *MrbState) AotDefineVMMethod(target Value, mid MrbSym, cx *AotCtx, codeBase64 string) {
	mrb.AotDefineVMMethodIn(target, mid, cx, codeBase64, "")
}

// relocateVMMethod makes __FILE__ and the frames of a bytecode method body
// name file, the bundle path its compiled neighbours use (AotRunVMMethods
// does it for a whole file).
func relocateVMMethod(ir *Irep, file string) {
	if file == "" {
		return
	}
	old := ir.FirstFilename()
	if old == "" {
		old = strings.TrimPrefix(file, orbVirtualFirst)
	}
	if old != file {
		relocateIrep(ir, old, file)
	}
}

const orbVirtualFirst = "/@orb/0/" // the bundle a compiled program carries

// AotDefineVMMethodIn is AotDefineVMMethod for a method written in file.
func (mrb *MrbState) AotDefineVMMethodIn(target Value, mid MrbSym, cx *AotCtx, codeBase64, file string) {
	cls := mrb.aotDefClass(target)
	if cls == nil {
		return
	}
	var ir *Irep
	if mrb.shared != nil {
		var err error
		ir, err = mrb.shared.getOrLoadVMMethod(codeBase64, file)
		if err != nil {
			if err.Error() == "invalid VM method bytecode" {
				mrb.Raise(mrb.runtimeError, "invalid VM method bytecode")
			} else {
				mrb.RaiseError(err)
			}
			return
		}
	} else {
		code, err := base64.StdEncoding.DecodeString(codeBase64)
		if err != nil || len(code) == 0 {
			mrb.Raise(mrb.runtimeError, "invalid VM method bytecode")
			return
		}
		lb, err := ReadIrep(mrb.SymbolTable, code)
		if err != nil {
			mrb.RaiseError(err)
			return
		}
		ir = lb.Irep
		relocateVMMethod(ir, file)
	}
	p := mrb.procAlloc(ir)
	p.upper = mrb.aotScopeProcs(cx)
	p.tc = cls
	if cx != nil && !cx.DefTarget.IsNil() {
		p.tc = cx.DefTarget.Class()
	} else if cx != nil && cx.Cref != nil {
		p.tc = cx.Cref.class()
	}
	p.flags |= procScope | procStrict | procCref
	vis := VisPublic
	if mrb.aot != nil && !mrb.aot.defPublic && mrb.aot.scopePrivate && cls == mrb.objectClass {
		vis = VisPrivate
	}
	mrb.DefineMethodRaw(cls, mid, Method{Proc: p, Vis: vis})
	mrb.noteRedefinition(cls, mid)
}

// aotScopeProcs builds the chain of scope procs a bytecode body needs for
// lexical constant lookup: one per cref class, outermost last.
func (mrb *MrbState) aotScopeProcs(cx *AotCtx) *RProc {
	var classes []*RClass
	if cx != nil {
		for c := cx.Cref; c != nil; c = c.Up {
			if k := c.Class.Class(); k != nil {
				classes = append(classes, k)
			}
		}
	}
	root := mrb.procAlloc(nil)
	root.tc = mrb.objectClass
	root.flags |= procScope | procStrict
	up := root
	for i := len(classes) - 1; i >= 1; i-- {
		sp := mrb.procAlloc(nil)
		sp.upper = up
		sp.tc = classes[i]
		sp.flags |= procScope | procCref | procNesting
		up = sp
	}
	return up
}

// AotRunVM runs RITE bytecode at the top level, as a file loaded by require.
func (mrb *MrbState) AotRunVM(codeBase64, file string) (Value, error) {
	return mrb.AotRunVMMethods(codeBase64, file, nil)
}

// AotVMMethod is a method body of a bytecode file compiled to Go: Path
// leads from the file's irep to the method's through child indexes.
type AotVMMethod struct {
	Path    []uint16
	NeedCtx bool
	Fn      AotFunc
	Sig     AotSig
	Fast    AotFastFuncs
}

// aotVMBody is the compiled body the VM defines for an irep (OP_DEF).
type aotVMBody struct {
	needCtx bool
	fn      AotFunc
	sig     AotSig
	fast    AotFastFuncs
}

// AotRunVMMethods runs a file's bytecode as AotRunVM does; the methods it
// defines whose bodies are in methods are defined compiled. The file runs in
// the VM for a construct of its class bodies (a string class_eval), which
// its method bodies, with no locals of the file, do not depend on.
func (mrb *MrbState) AotRunVMMethods(codeBase64, file string, methods []AotVMMethod) (Value, error) {
	code, err := base64.StdEncoding.DecodeString(codeBase64)
	if err != nil {
		return nilValue, err
	}
	if len(code) == 0 {
		return nilValue, errors.New("empty bytecode")
	}
	lb, err := ReadIrep(mrb.SymbolTable, code)
	if err != nil {
		return nilValue, mrb.aotPend(err)
	}
	// its __FILE__ and frames name the file as a mounted bundle's do (the
	// string evals recorded at boot are keyed by that path)
	if old := lb.Irep.FirstFilename(); old != "" && file != "" && old != file {
		relocateIrep(lb.Irep, old, file)
	}
	for i := range methods {
		m := &methods[i]
		ir := lb.Irep
		for _, k := range m.Path {
			if ir == nil || int(k) >= len(ir.Reps) {
				ir = nil
				break
			}
			ir = ir.Reps[k]
		}
		if ir != nil {
			ir.aotBody = &aotVMBody{needCtx: m.NeedCtx, fn: m.Fn, sig: m.Sig, fast: m.Fast}
		}
	}
	v, err := mrb.RunIrep(lb.Irep)
	if err != nil {
		return nilValue, mrb.aotPend(err)
	}
	return v, nil
}

// vmCompiledMethod is the entry of method p defined by the VM when its body
// is compiled (AotRunVMMethods), with the lexical scope p runs in.
func (mrb *MrbState) vmCompiledMethod(cls *RClass, mid MrbSym, p *RProc) Method {
	b := p.irep.aotBody
	mrb.AotInit()
	// the classes vmConstGet searches from inside p, innermost first (p's
	// own class is that of the scope it was written in); Object ends it
	var classes []*RClass
	for q := p.upper; q != nil; q = q.upper {
		if !q.isScope() || q.flags&procEvalTarget != 0 {
			continue
		}
		tc := q.targetClass()
		if tc == nil {
			continue
		}
		if tc == mrb.objectClass {
			break
		}
		classes = append(classes, tc)
	}
	cx := mrb.aot.topCx
	if len(classes) > 0 {
		var cref *AotCref
		for i := len(classes) - 1; i >= 0; i-- {
			cref = &AotCref{Class: classes[i].Value(), Up: cref}
		}
		cx = &AotCtx{Cref: cref}
	}
	_, m := mrb.newAotMethodEntry(cls, mid, cx, b.needCtx, b.fn, b.fast, b.sig)
	return m
}

// --- shadow frames, GC and hooks: nothing to do in this runtime -------------------

// AotCFile names a source file for shadow frames (not kept here).
func (mrb *MrbState) AotCFile(path string) unsafe.Pointer { return nil }

// AotFramePush pushes a shadow frame for backtraces (not kept here).
func (mrb *MrbState) AotFramePush(cx *AotCtx, self Value, file unsafe.Pointer, line int32, mid MrbSym, depth uint32, kind uint8) int {
	return -1
}

// AotFrameLine updates a shadow frame's line.
func (mrb *MrbState) AotFrameLine(fp int, line int32) {}

// AotFramePop pops shadow frames back to fp.
func (mrb *MrbState) AotFramePop(fp int) {}

// AotProtect keeps v alive in the GC arena.
func (mrb *MrbState) AotProtect(v Value) {
	if v&7 == 0 && v != 0 {
		mrb.aotProtectObj(v)
	}
}

// aotProtectObj protects v unless it is among the arena's last entries: a
// loop reads the same captured variables again and again.
func (mrb *MrbState) aotProtectObj(v Value) {
	if !mrb.arenaTailHas(uint32(v >> 8)) {
		mrb.GCProtect(v)
	}
}

// AotKeep keeps v alive across a loop back edge (nothing to do).
func (mrb *MrbState) AotKeep(v Value) {}

// AotWB is the write barrier of an env register file (nothing to do).
func (mrb *MrbState) AotWB(env *AotEnv) {}

// AotWBVal is the write barrier of a store into an enclosing frame's
// env (SETUPVAR): a nursery value makes the next minor collection scan
// the env if it is old.
func (mrb *MrbState) AotWBVal(env *AotEnv, v Value) {
	if v&7 == 0 && v != 0 && uint32(v>>8) >= mrb.nurseryStart && mrb.nurseryStart != 0 {
		env.gcScan = true
	}
}

// AotHasHook is typed code's safepoint, polled at loop back edges: a time
// slice ends in place; true when the typed code must leave for the generic
// code, which raises (typedSafepoint).
func (mrb *MrbState) AotHasHook() bool { return mrb.intr.Load() != 0 && mrb.typedSafepoint() }

// AotHookPending is AotHasHook for typed block loops, which leave for the
// generic loop at the same iteration (deopt) when it returns true.
func (mrb *MrbState) AotHookPending() bool { return mrb.intr.Load() != 0 && mrb.typedSafepoint() }

// AotNeedBackEdge reports whether a loop back edge has work to do: a
// request for the running thread (safepoint in thread.go).
func (mrb *MrbState) AotNeedBackEdge(ai int32) bool { return mrb.intr.Load() != 0 }

// AotBackEdge services a loop back edge (the thread's safepoint); true when
// an exception is pending. The frame's objects stay alive through the
// thread's GC arena, where they were registered, while other threads run.
func (mrb *MrbState) AotBackEdge(ai int32, env *AotEnv) bool { return mrb.aotSafepoint() }

// AotProtectRegs is AotBackEdge for a frame without an env.
func (mrb *MrbState) AotProtectRegs(ai int32, r []Value) bool { return mrb.aotSafepoint() }

func (mrb *MrbState) aotSafepoint() bool {
	if err := mrb.safepoint(); err != nil {
		mrb.exc = mrb.errExc(err)
		return true
	}
	return mrb.exc != nil
}

// --- typed fast path guards ---------------------------------------------------------

// AotIntOpsRedefined reports whether an Integer operator compiled code
// evaluates inline was redefined.
func (mrb *MrbState) AotIntOpsRedefined() bool { return mrb.bopInt }

// AotIntBitOpsRedefined reports whether Integer#% & | ^ << >> was redefined.
func (mrb *MrbState) AotIntBitOpsRedefined() bool { return mrb.bopIntBits }

// AotAryPushRedefined reports whether Array#<< was redefined.
func (mrb *MrbState) AotAryPushRedefined() bool { return mrb.bopAryPush }

// AotFloatOpsRedefined is AotIntOpsRedefined for the Float operators.
func (mrb *MrbState) AotFloatOpsRedefined() bool { return mrb.bopRedefined }

// AotIntCanRun reports whether integer-specialized code may run.
func (mrb *MrbState) AotIntCanRun() bool {
	return (mrb.aot == nil || mrb.aot.intDisabled == 0) && !mrb.bopRedefined && !mrb.bopIntBits
}

// AotFloatCanRun reports whether float-specialized code may run.
func (mrb *MrbState) AotFloatCanRun() bool {
	return (mrb.aot == nil || mrb.aot.intDisabled == 0) && !mrb.bopRedefined
}

// AotIntDisable turns integer-specialized entry off while a fallback runs.
func (mrb *MrbState) AotIntDisable() {
	mrb.AotInit()
	mrb.aot.intDisabled++
}

// AotIntEnable turns it back on.
func (mrb *MrbState) AotIntEnable() {
	if mrb.aot != nil {
		mrb.aot.intDisabled--
	}
}

// AotCompiledMethodOK reports whether calling mid on recv still runs the
// compiled method recorded at slot.
func (mrb *MrbState) AotCompiledMethodOK(recv Value, mid MrbSym, slot int) bool {
	st := mrb.aot
	if st == nil || uint(slot) >= uint(len(st.slots)) {
		return false
	}
	s := &st.slots[slot]
	if s.m == nil {
		return false
	}
	cls := mrb.ClassOf(recv)
	if s.cls == cls && s.serial == cls.serial {
		return true
	}
	m, _ := mrb.FindMethod(cls, mid)
	if m.aot != s.m {
		return false
	}
	s.cls, s.serial = cls, cls.serial
	if mrb.isNurseryVal(cls.val) {
		mrb.noteDirtyAotSlot(s)
	}
	return true
}

// AotDepthEnter accounts a direct call between compiled methods; false at
// the depth limit.
func (mrb *MrbState) AotDepthEnter() bool {
	st := mrb.aot
	if st == nil || st.depth >= aotMaxDepth {
		return false
	}
	st.depth++
	return true
}

// AotDepthLeave ends a call accounted by AotDepthEnter.
func (mrb *MrbState) AotDepthLeave() { mrb.aot.depth-- }
