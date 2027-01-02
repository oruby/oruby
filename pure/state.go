// MrbState: the interpreter.
// Port of: include/mruby.h (struct mrb_state), src/state.c

package pure

import (
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

// MrbState is an interpreter (struct mrb_state). It is not goroutine-safe.
type MrbState struct {
	*SymbolTable
	// the characters of the last long Strings indexed (strCharSpan), and the
	// buffers of the last Arrays unshift made room in (aryUnshift)
	strSpans    [4]strSpan
	aryRooms    [4]aryRoom
	strSpanNext uint8
	aryRoomNext uint8
	shared      *SharedRuntime
	worker      *Worker // the worker it runs in (workers.go)
	atClose     []func()
	nextIrepID  uint32
	irepCodes   []*code
	irepGCGen   []uint32
	mu          sync.Mutex
	orbs        []*OrbFile
	// aotLastErr is the AotError of the exception compiled code last
	// returned (AotErr), reused while that exception is in flight
	aotLastErr *AotError
	// idiomSiteBuf: pickIdiom's site (idiomSiteBusy while in use)
	idiomSiteBuf  idiomSite
	idiomSiteBusy bool
	// orbAppRoot overrides the real-filesystem app root for externalized
	// Rails subdirectories (tmp, log, public, storage) under /@orb/<n>/.
	orbAppRoot string
	// orbAppRootCwd and orbAppRootAt cache orbAppRootDir's answer for one
	// working directory: it probes the executable's directory and the cwd
	// with stats, and Rails asks for it several times a request.
	orbAppRootCwd, orbAppRootAt string
	// orbSourcePaths maps the file name a mounted bundle's code was compiled
	// under (relative) to its virtual path, for absolute_path, __dir__ and
	// require_relative (cgo: Kernel's @__oruby_source_paths)
	orbSourcePaths map[string]string
	// autoloading are the autoloads whose file is loading (triggerAutoload)
	autoloading map[autoloadKey]bool
	// atExit are the at_exit handlers, in registration order (exit.go)
	atExit []Value
	// ffState tracks flip-flop sites (__oruby_ff__), endSeen tracks END { } sites (__oruby_end__)
	ffState map[int64]bool
	endSeen map[int64]bool
	// finalizers are ObjectSpace.define_finalizer's procs and the object
	// ids they get, run at exit after the at_exit handlers (exit.go)
	finalizers   []Value
	finalizerIDs []int
	// constLocs are where constants were set from Ruby code (or autoloaded
	// from), for Module#const_source_location
	constLocs map[constLocKey]srcLoc

	threads threadScheduler
	// intr asks the running thread to stop at its next safepoint (a
	// backward jump, a return, a compiled loop's back edge: safepoint in
	// thread.go): its time slice ended, a Timeout deadline passed
	intr     atomic.Uint32
	fibers   map[*RFiber]struct{}
	c, rootC *Context
	exc      *RBasic // pending exception or RBreak
	topSelf  Value
	// numEqActive: the Integer/Float == other pairs being asked (num_equal)
	numEqActive [][2]Value
	// warningModule is Warning, warningOn its categories turned on (warning.go)
	warningModule *RClass
	warningOn     map[MrbSym]bool
	globals       ivTable
	// rootShape is the empty shape all variable tables start from.
	rootShape *shape
	// sym holds the names the interpreter uses while running.
	sym knownSyms
	// fl is the frameless Go method call in progress, if any (args.go)
	fl framelessCall
	// constSerial changes whenever a constant lookup could answer
	// differently (a constant set, a module included); GETCONST caches
	// compare it.
	constSerial     uint32
	defaultExtFlags uint32
	inspecting      []*RBasic
	inFrozenInspect bool
	calleeNames     map[*RProc]MrbSym // the names of aliases of methods that use __callee__

	basicObjectClass *RClass
	objectClass      *RClass
	moduleClass      *RClass
	classClass       *RClass
	procClass        *RClass
	bindingClass     *RClass
	stringClass      *RClass
	arrayClass       *RClass
	hashClass        *RClass
	rangeClass       *RClass
	floatClass       *RClass
	integerClass     *RClass
	intClassID       uint32
	floatClassID     uint32
	strClassID       uint32
	aryClassID       uint32
	hashClassID      uint32
	numericClass     *RClass
	rationalClass    *RClass
	trueClass        *RClass
	falseClass       *RClass
	nilClass         *RClass
	symbolClass      *RClass
	kernelModule     *RClass
	comparableModule *RClass
	enumerableModule *RClass
	exceptionClass   *RClass
	standardError    *RClass
	runtimeError     *RClass
	argumentError    *RClass
	typeError        *RClass
	nameError        *RClass
	noMethodError    *RClass
	localJumpError   *RClass
	zeroDivError     *RClass
	rangeError       *RClass
	indexError       *RClass
	keyError         *RClass
	frozenError      *RClass
	stopIteration    *RClass
	fiberError       *RClass
	notImpError      *RClass
	scriptError      *RClass
	syntaxError      *RClass
	loadError        *RClass
	floatDomainError *RClass
	mathDomainError  *RClass
	btLocClass       *RClass
	symPath          MrbSym
	symLineno        MrbSym
	symLabel         MrbSym

	features map[string]interface{}
	// loading: the thread running the file of a feature, from its require to
	// its end (loadFeature)
	loading map[string]*rubyThread

	// classSerial hands out RClass.serial values (methodsChanged).
	classSerial uint32

	// Stdout and Stderr receive Kernel#puts/print/p and warnings.
	Stdout io.Writer
	Stderr io.Writer

	// OpHooks are extension opcodes (bytes >= NumOpcodes): see RegisterOpcode.
	opHooks map[Opcode]extOp
	// DebugHook receives OP_DEBUG instructions whose tag no extension claims.
	debugHooks map[uint16]DebugHook

	// bopRedefined turns the arithmetic/index fast paths off once a core
	// operator is redefined (mrb->bop_redefined, one bit here).
	bopRedefined bool
	// bopIntBits: an Integer operator compiled code also runs inline
	// (% & | ^ << >> ** <=>) was redefined; bopAryPush: Array#<< was
	bopIntBits, bopAryPush bool
	// bopInt is bopRedefined || bopIntBits: one test in compiled code
	bopInt bool
	// aryArefID and hashArefID are the ids of Array and Hash while their []
	// is known to be the builtin (arefOK), else 0
	aryArefID, hashArefID uint32
	// hasRefinements is set once `using` activates a refinement module in this state.
	hasRefinements bool
	// bopOrRefined is bopRedefined || hasRefinements, checked in one branch
	// on the interpreter's arithmetic, compare, and index fast paths.
	bopOrRefined     bool
	strUminusSerial  uint32
	strUminusBuiltin bool
	strFreezeSerial  uint32
	strFreezeBuiltin bool
	intToSSerial     uint32
	intToSBuiltin    bool

	// aot is the state of AOT-compiled code (aot.go), nil until it runs
	aot *aotState

	// evalCompiler compiles Ruby source strings to RITE bytecode for eval/class_eval/instance_eval
	evalCompiler EvalCompiler

	// fstrings holds the state's frozen Strings by content (string.go
	// fstring): frozen literals (opFString), Symbol#name, Module#name, as
	// MRI's fstring table; bounded by the program's names and literals.
	fstrings map[string]Value
	// fstrLit caches AotFStringLiteral's answer by the literal's proto (a
	// package-table String that lives as long as the program): the frozen
	// String, which fstrings keeps alive, without hashing the bytes.
	fstrLit [512]fstrLitEntry
	// symStrs is Symbol#name by symbol, 0 where none was asked for; fstrings
	// keeps them alive (symString)
	symStrs []Value
	// symProcs holds Symbol#to_proc's Proc per method name: one per
	// symbol, as MRI's (`&:name` blocks make none per call)
	symProcs map[MrbSym]*RProc
	// emptyKw is the frozen empty Hash an anonymous **rest parameter
	// (`**`, `...`) gets when no keywords are given: only forwarding,
	// which copies it, can read it (vm_enter)
	emptyKw Value
	// emptyRest is the frozen empty Array an anonymous *rest parameter
	// (`*`, `...`) gets when no arguments fill it (as emptyKw)
	emptyRest Value
	// definedStrs caches the fstrings defined? answers with (definedStr)
	definedStrs [numDefinedKinds]Value
	// weakFstrings interns other plain Strings (String#-@), held weakly
	// (purged on sweep in FullGC / MinorGC).
	weakFstrings map[string]Value
	// weakTables are the live WeakMaps and WeakKeyMaps (weak_map.go)
	weakTables []Value

	// compiledEvals are the string evals a compiled bundle carries, by
	// AotEvalKey (AotSetCompiledEvals)
	compiledEvals map[uint64]AotFunc
	compiledERB   map[string]AotFunc

	// kwScratch carries unpacked keyword pairs from vmSendFrom to the new
	// frame (CallInfo.kwbuf)
	kwScratch []Value
	// argScratch is a LIFO bump stack for temporary argument slices so hot
	// Go call sites (objSendVis, yield1, yield2, objInstanceEval) avoid
	// escaping small arrays to the Go heap.
	argScratch []Value

	classmap  map[reflect.Type]*RClass
	autoloads map[*RClass]map[MrbSym]string

	stateID  uint16
	objs     []*RBasic
	errToken *errToken
	// enumStop is the class of the exception enumEach stops an #each with;
	// enumEachSym is :each (enum_fast.go)
	enumStop    *RClass
	enumEachSym MrbSym
	gcFree      []uint32
	gcArena     []uint32
	// timeouts are the running thread's Timeout.timeout deadlines,
	// innermost last (timeout.go); another thread's are on its rubyThread
	timeouts       []timeoutEntry
	timeoutNext    int64
	gcReg          map[uint32]int
	gcLive         int
	gcAllocSinceGC int
	gcThreshold    int
	// gcNanos is the time spent in FullGC and MinorGC, gcMajor and gcMinor
	// their counts (GC.stat :time, :major_gc_count, :minor_gc_count)
	gcNanos          int64
	gcMajor, gcMinor int
	// minor collections in a row that found many survivors, and how many it
	// takes until they are promoted (promoteSurvivors)
	gcSurvived, gcPromoteAfter int
	// rngMT is the default random generator (Kernel#rand, Random.rand,
	// Array#shuffle/#sample; random.go), its seed Random's hidden __seed
	rngMT *mt19937
	// objectIDs are the object_ids handed out: MRI's sequential ids (8,
	// 16, ...), never reused; the sweep drops a freed object's (hasID)
	objectIDs  map[*RBasic]int64
	genericIVs map[uint32]*ivTable
	// parkedStacks are the saved scratch of fibers that resumed another
	// (fiberResume): GC roots until it returns
	parkedStacks        map[*fiberStack]struct{}
	lastObjectID        int64
	gcDisabled          bool
	gcGen               uint32
	gcMarks             []uint64
	gcGray              []uint32
	nurseryBase         uint32
	nurseryStart        uint32
	nurseryFree         []uint32
	nurseryWeakFstrings []string
	oldDataMarker       []uint32
	oldDataReflect      []oldDataReflectEntry
	oldAotEnvs          []*AotEnv
	gcReflectSeen       map[uintptr]bool
	remembered          []uint32
	rememberedSet       map[uint32]bool
	nurseryPinned       []uint32
	dirtyCallCaches     []*callCache
	dirtySiteExts       []*siteExt
	dirtyAotEntries     []*aotEntry
	dirtyAotSlots       []*aotSlot
	freeEnts            [4][][]hashEntry // dead Hashes' entries: room for 8, 16, 32, 64
	freeProcs           []*RProc
	freeEnvs            []*REnv
	freePE              []*procEnv
	pendingFreePE       []*procEnv
	objSlabs            []*[objSlabSize]RObject
	objLen              uint32
	objFree             []uint32
	objGCMarks          []uint64
	objNurseryStart     uint32
	objNurseryFree      []uint32
	objIVExt            [][]Value
	objIVExtFree        []uint32
	strSlabs            []*[strSlabSize]RString
	strLen              uint32
	strFree             []uint32
	strGCMarks          []uint64
	strNurseryStart     uint32
	strNurseryFree      []uint32
	strBufs             [][]byte
	strBufFree          []uint32
	freeStrBufs         [][]byte
	arySlabs            []*[arySlabSize]RArray
	aryLen              uint32
	aryFree             []uint32
	aryGCMarks          []uint64
	aryNurseryStart     uint32
	aryNurseryFree      []uint32
	aryBufs             [][]Value
	aryBufFree          []uint32
	freeAryBufs         [][]Value
	hashSlabs           []*[hashSlabSize]RHash
	hashLen             uint32
	hashFree            []uint32
	hashGCMarks         []uint64
	hashNurseryStart    uint32
	hashNurseryFree     []uint32
	hashEnts            [][]hashEntry
	hashEntsFree        []uint32
	hashIxs             []*hashIndex
	hashIxsFree         []uint32
	freeObjSlabs        []*[objSlabSize]RObject
	// what dropEmptySlabs leaves in the place of a slab: all dead slots,
	// never written
	noObjSlab     *[objSlabSize]RObject
	noStrSlab     *[strSlabSize]RString
	noArySlab     *[arySlabSize]RArray
	noHashSlab    *[hashSlabSize]RHash
	freeStrSlabs  []*[strSlabSize]RString
	freeArySlabs  []*[arySlabSize]RArray
	freeHashSlabs []*[hashSlabSize]RHash
	freeStrHashIx []*hashIndex
	freeNumHashIx []*hashIndex

	erbFast          erbFastState
	erbSpare         erbSpares
	findCache        [findCacheSize]findCacheEntry
	arel             arelState
	url              urlState
	tr               trState
	rel              relState
	res              resState
	pluck            pluckState
	record           recordState
	asset            assetState
	cookies          cookieState
	idiomCur         int32 // the call-site idiom running, with ORUBY_IDIOM_STATS (idioms.go)
	relitVals        []Value
	relitTab         Value // the Hash of relit ids past 65536 (Kernel's @__oruby_relit)
	ibisHooksRan     bool
	initializingCore bool
	// methodAddedHooks: some method_added / singleton_method_added hook was
	// defined in Ruby, so definitions look for it (methodAdded)
	methodAddedHooks bool
}

func (mrb *MrbState) EStandardErrorClass() *RClass { return mrb.standardError }

func (mrb *MrbState) ESystemCallError() *RClass {
	if c := mrb.constGetOpt(mrb.objectClass, mrb.Intern("SystemCallError")).Class(); c != nil {
		return c
	}
	return mrb.DefineClass("SystemCallError", mrb.standardError)
}

func (mrb *MrbState) FiberScheduler() Value { return nilValue }

func (mrb *MrbState) NilP(v Value) bool { return v.IsNil() }

func (mrb *MrbState) GetMID() MrbSym {
	if mrb.c == nil {
		return 0
	}
	if mrb.frameless() && mrb.fl.mid != 0 {
		return mrb.fl.mid
	}
	return mrb.c.cis[mrb.c.ci].mid
}

// maxCallDepth bounds frames per context (MRB_CALL_LEVEL_MAX).
const maxCallDepth = 100000

// Open creates an interpreter with the core classes (mrb_open).
func Open() *MrbState {
	return openWithShared(nil)
}

func openWithShared(shared *SharedRuntime) *MrbState {
	syms := newSymbolTable()
	if shared != nil {
		syms = shared.syms
	}
	mrb := &MrbState{
		SymbolTable: syms,
		shared:      shared,
		Stdout:      os.Stdout,
		Stderr:      os.Stderr,
		features:    make(map[string]interface{}),
	}
	mrb.initHeap()
	if shared != nil {
		mrb.rootShape = shared.rootShape
		mrb.sym = shared.knownSyms
	} else {
		mrb.rootShape = newRootShape()
		mrb.sym.intern(mrb.SymbolTable)
	}
	mrb.constSerial = 1
	mrb.rootC = newContext()
	mrb.c = mrb.rootC
	mrb.initializingCore = true
	mrb.initCore()
	mrb.initializingCore = false
	lf := mrb.AryNew()
	mrb.SetGV("$LOADED_FEATURES", lf)
	mrb.SetGV("$\"", lf)
	lp := mrb.AryNew()
	mrb.SetGV("$LOAD_PATH", lp)
	mrb.SetGV("$:", lp)
	mrb.initGems()
	return mrb
}

func (mrb *MrbState) allocIrepID() uint32 {
	if mrb.shared != nil {
		return mrb.shared.nextIrepID.Add(1)
	}
	mrb.nextIrepID++
	return mrb.nextIrepID
}

func (mrb *MrbState) irepCode(ir *Irep) *code {
	if ir == nil {
		return nil
	}
	id := ir.id
	if id == 0 || int(id) >= len(mrb.irepCodes) {
		return nil
	}
	return mrb.irepCodes[id]
}

func (mrb *MrbState) setIrepCode(ir *Irep, cd *code) {
	if ir == nil {
		return
	}
	id := ir.id
	if id == 0 {
		id = mrb.allocIrepID()
		ir.id = id
	}
	if int(id) >= len(mrb.irepCodes) {
		newLen := int(id) + 1
		if cap(mrb.irepCodes) >= newLen {
			mrb.irepCodes = mrb.irepCodes[:newLen]
		} else {
			grow := newLen * 2
			if grow < 256 {
				grow = 256
			}
			nb := make([]*code, newLen, grow)
			copy(nb, mrb.irepCodes)
			mrb.irepCodes = nb
		}
	}
	mrb.irepCodes[id] = cd
}

func (mrb *MrbState) clearIrepCode(ir *Irep) {
	if ir == nil {
		return
	}
	id := ir.id
	if id == 0 || int(id) >= len(mrb.irepCodes) {
		return
	}
	mrb.irepCodes[id] = nil
}

// TrimAfterBoot drops boot-only per-state decoded bytecode caches and class
// method-resolution caches once initialization is complete.
func (mrb *MrbState) TrimAfterBoot() {
	if mrb == nil {
		return
	}
	if mrb.c == nil || mrb.c.ci <= 0 {
		mrb.irepCodes = nil
		mrb.irepGCGen = nil
	}
	mrb.findCache = [findCacheSize]findCacheEntry{}
	for _, b := range mrb.objs {
		if b == nil {
			continue
		}
		if b.tt == MrbTTClass || b.tt == MrbTTModule || b.tt == MrbTTSClass || b.tt == MrbTTIClass {
			c := (*RClass)(unsafe.Pointer(b))
			c.resolved = nil
			if c.resolvedInlineLen > 0 {
				clear(c.resolvedInline[:c.resolvedInlineLen])
				c.resolvedInlineLen = 0
			}
		}
	}
}

// Close releases the interpreter (mrb_close), stopping parked fiber workers
// before dropping the execution contexts. Ruby objects are garbage-collected.
func (mrb *MrbState) Close() {
	for _, fn := range mrb.atClose {
		fn()
	}
	mrb.atClose = nil
	if idiomStatsPath != "" {
		writeIdiomStats()
	}
	mrb.signalRelease()
	mrb.closeThreads()
	mrb.closeFibers()
	mrb.closeData()
	mrb.c, mrb.rootC = nil, nil
	mrb.closeHeap()
	releaseShapes(mrb.rootShape)
}

// AtClose has fn run when the state closes: for Go packages that keep
// something for each state outside of it. Without that the state's memory
// stays in use after Close.
func (mrb *MrbState) AtClose(fn func()) { mrb.atClose = append(mrb.atClose, fn) }

// TopSelf is the top-level `main` object.
func (mrb *MrbState) TopSelf() Value { return mrb.topSelf }

// ObjectClass & co. return the core classes.
func (mrb *MrbState) ObjectClass() *RClass { return mrb.objectClass }

func (mrb *MrbState) ModuleClass() *RClass { return mrb.moduleClass }

func (mrb *MrbState) ClassClass() *RClass { return mrb.classClass }

func (mrb *MrbState) KernelModule() *RClass { return mrb.kernelModule }

func (mrb *MrbState) StringClass() *RClass { return mrb.stringClass }

func (mrb *MrbState) ArrayClass() *RClass { return mrb.arrayClass }

func (mrb *MrbState) HashClass() *RClass { return mrb.hashClass }

// Exception classes (E_* macros).
func (mrb *MrbState) EStandardError() *RClass { return mrb.standardError }

func (mrb *MrbState) ERuntimeError() *RClass { return mrb.runtimeError }

func (mrb *MrbState) EArgumentError() *RClass { return mrb.argumentError }

func (mrb *MrbState) ETypeError() *RClass { return mrb.typeError }

func (mrb *MrbState) ENameError() *RClass { return mrb.nameError }

func (mrb *MrbState) ENoMethodError() *RClass { return mrb.noMethodError }

func (mrb *MrbState) ERangeError() *RClass { return mrb.rangeError }

func (mrb *MrbState) EIndexError() *RClass { return mrb.indexError }

func (mrb *MrbState) EKeyError() *RClass { return mrb.keyError }

func (mrb *MrbState) Lock()   { mrb.mu.Lock() }
func (mrb *MrbState) Unlock() { mrb.mu.Unlock() }

func (mrb *MrbState) EFrozenError() *RClass { return mrb.frozenError }

func (mrb *MrbState) ENotImpError() *RClass { return mrb.notImpError }

// SetStdout redirects Kernel output.
func (mrb *MrbState) SetStdout(w io.Writer) { mrb.Stdout = w }

// MrbOpen is Open, under the cgo package's name.
func MrbOpen() *MrbState { return Open() }

// ReportException prints the exception that ended a program, as `ruby`
// does, and returns the exit status.
func (mrb *MrbState) ReportException(prog string, err error) (code int, done bool) {
	if err == nil {
		if mrb.exc == nil {
			return 0, false
		}
		err = mrb.takeError()
	}
	// exit: the status, quietly; then the at_exit handlers, as after an
	// error (exit.go)
	if status, ok := mrb.systemExitStatus(err); ok {
		return mrb.runAtExit(status), true
	}
	var re *RubyError
	if errors.As(err, &re) && re.exc != nil {
		mrb.GCProtect(re.Exception())
		// by a signal: only Interrupt is reported (MRI's error_handle)
		if status, ok := mrb.signalExit(re.Exception()); ok {
			mrb.runAtExit(status)
			if mrb.IsKindOf(re.Exception(), mrb.ClassGet("Interrupt")) {
				mrb.printError(prog, err)
			}
			return status, true
		}
	}
	mrb.workerFailed()
	defer func() { code = mrb.runAtExit(code) }()
	mrb.printError(prog, err)
	return 1, true
}

// printError is MRI's error printer (error_print): "<where>: <message>
// (<Class>)", then the backtrace's other frames as "\tfrom <frame>"; where is
// prog when the error has no backtrace.
func (mrb *MrbState) printError(prog string, err error) {
	if re, ok := err.(*RubyError); ok {
		if bt, e := mrb.Funcall(re.Exception(), "backtrace"); e == nil && bt.Type() == MrbTTArray && len(bt.ary().slice()) > 0 {
			frames := bt.ary().slice()
			fmt.Fprintf(mrb.Stderr, "%s: %v\n", frames[0].String(), err)
			for _, f := range frames[1:] {
				fmt.Fprintf(mrb.Stderr, "\tfrom %s\n", f.String())
			}
			return
		}
	}
	fmt.Fprintf(mrb.Stderr, "%s: %v\n", prog, err)
}

// Value converts a Go value to a Ruby value: nil, bool, integers, floats,
// strings, []string and []any, Values.
func (mrb *MrbState) Value(x any) Value {
	switch v := x.(type) {
	case nil:
		return nilValue
	case Value:
		return v
	case bool:
		return BoolValue(v)
	case MrbSym:
		return SymbolValue(v)
	case int:
		return mrb.IntValue(int64(v))
	case int64:
		return mrb.IntValue(v)
	case float64:
		return FloatValue(v)
	case string:
		return mrb.StrNew(v)
	case []byte:
		return mrb.StrNewBytes(v)
	case int8:
		return IntValue(int64(v))
	case int16:
		return IntValue(int64(v))
	case int32:
		return IntValue(int64(v))
	case uint8:
		return IntValue(int64(v))
	case uint16:
		return IntValue(int64(v))
	case uint32:
		return IntValue(int64(v))
	case uint:
		return mrb.Uint64Value(uint64(v))
	case uint64:
		return mrb.Uint64Value(v)
	case float32:
		return FloatValue(float64(v))
	case []int:
		vals := make([]Value, len(v))
		for i, n := range v {
			vals[i] = mrb.IntValue(int64(n))
		}
		return mrb.aryValue(vals)
	case []string:
		vals := make([]Value, len(v))
		for i, s := range v {
			vals[i] = mrb.StrNew(s)
		}
		return mrb.aryValue(vals)
	case []any:
		vals := make([]Value, len(v))
		for i, e := range v {
			vals[i] = mrb.Value(e)
		}
		return mrb.aryValue(vals)
	case time.Time:
		if cls := mrb.ClassGet("Time"); cls != nil {
			return mrb.DataWrapInterface(cls, v).Value()
		}
	case *time.Time:
		if cls := mrb.ClassGet("Time"); cls != nil && v != nil {
			return mrb.DataWrapInterface(cls, *v).Value()
		}
	case MrbValue:
		return v.Value()
	}
	if mrb.classmap != nil {
		t := reflect.TypeOf(x)
		if c, ok := mrb.classmap[t]; ok && c != nil {
			return mrb.DataWrapInterface(c, x).Value()
		}
		for kt, c := range mrb.classmap {
			if kt.Kind() == reflect.Interface && t.Implements(kt) && c != nil {
				return mrb.DataWrapInterface(c, x).Value()
			}
		}
	}
	return mrb.StrNew(fmt.Sprint(x))
}
