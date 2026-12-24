package compiler

import (
	"fmt"
	"os"
	"sort"

	"github.com/oruby/oruby"
)

// regFlowType is the lattice value used during forward register type inference.
type regFlowType uint8

const (
	flowUnvisited regFlowType = iota
	flowInt64
	flowFloat64
	flowBool
	flowString // a String parameter: its bytes are read, never written (the caller owns it)
	flowArrayInt64
	flowArrayFloat64
	flowConst // constant class/module tracked via constName[] (e.g. Math, Calc)
	flowSym   // a Symbol: its id lives in the Integer bank (only used as a local Hash key)
	flowLHash // Go-owned local Hash; its allocation site is tracked in the const slot ("@<insn>")
	flowLStr  // Go-owned local String (a []byte in the typed function)
	flowLArr  // Go-owned local array; its allocation site is tracked in the const slot ("@<insn>")
	flowUnknown
)

func primToFlow(p PrimType) regFlowType {
	switch p {
	case TypeInt64:
		return flowInt64
	case TypeFloat64:
		return flowFloat64
	case TypeBool:
		return flowBool
	case TypeString:
		return flowString
	case TypeArrayInt64:
		return flowArrayInt64
	case TypeArrayFloat64:
		return flowArrayFloat64
	case TypeLocalArr:
		return flowLArr
	case TypeLocalStr:
		return flowLStr
	case TypeSym:
		return flowSym
	case TypeLocalHash:
		return flowLHash
	default:
		return flowUnknown
	}
}

func flowToPrim(f regFlowType) PrimType {
	switch f {
	case flowInt64:
		return TypeInt64
	case flowFloat64:
		return TypeFloat64
	case flowBool:
		return TypeBool
	case flowString:
		return TypeString
	case flowArrayInt64:
		return TypeArrayInt64
	case flowArrayFloat64:
		return TypeArrayFloat64
	case flowLArr:
		return TypeLocalArr
	case flowLStr:
		return TypeLocalStr
	case flowSym:
		return TypeSym
	case flowLHash:
		return TypeLocalHash
	default:
		return TypeUnknown
	}
}

func mergeFlow(a, b regFlowType) regFlowType {
	if a == flowUnvisited {
		return b
	}
	if b == flowUnvisited {
		return a
	}
	if a == b {
		return a
	}
	return flowUnknown
}

// typedCallRef identifies a direct compiled callee invoked by a TypedPlan.
type typedCallRef struct {
	constClass string // empty for self-call (OpSSEND), class/module name for explicit Const.method (OpSEND)
	sym        string
	targetFn   string
	target     *IRepUnit
}

// mathCoreGuard maps a Math module method name to its AotCoreID expression and arity.
type mathOpSpec struct {
	coreID  string
	helper  string
	arity   int
	canFail bool
}

var typedMathOps = map[string]mathOpSpec{
	"sqrt":  {coreID: "oruby.AotCoreMathSqrt", helper: "aotMathSqrt", arity: 1, canFail: true},
	"sin":   {coreID: "oruby.AotCoreMathSin", helper: "aotMathSin", arity: 1, canFail: false},
	"cos":   {coreID: "oruby.AotCoreMathCos", helper: "aotMathCos", arity: 1, canFail: false},
	"tan":   {coreID: "oruby.AotCoreMathTan", helper: "aotMathTan", arity: 1, canFail: false},
	"log":   {coreID: "oruby.AotCoreMathLog", helper: "aotMathLog", arity: 1, canFail: true},
	"log2":  {coreID: "oruby.AotCoreMathLog2", helper: "aotMathLog2", arity: 1, canFail: true},
	"log10": {coreID: "oruby.AotCoreMathLog10", helper: "aotMathLog10", arity: 1, canFail: true},
	"exp":   {coreID: "oruby.AotCoreMathExp", helper: "aotMathExp", arity: 1, canFail: false},
	"hypot": {coreID: "oruby.AotCoreMathHypot", helper: "aotMathHypot", arity: 2, canFail: false},
}

// hashKinds is what the typed analysis knows of one local Hash: Key is
// TypeInt64 or TypeSym, Val TypeInt64 or TypeFloat64, HasDef a Hash.new default.
type hashKinds struct {
	Key, Val PrimType
	HasDef   bool
}

// TypedPlan holds the verified type-inference result for a compiled method
// eligible for guarded pure-Go unboxed codegen (`func <fn>_typed(...)`).
type TypedPlan struct {
	Unit              *IRepUnit
	FnName            string
	Params            []PrimType
	Return            PrimType
	InTypes           [][]PrimType // InTypes[insIdx][reg] = inferred PrimType on entry to insIdx
	InConsts          [][]string   // InConsts[insIdx][reg] = constant class/module name on entry to insIdx
	NeedsIntGuard     bool
	NeedsFloatGuard   bool
	NeedsSelf         bool                 // true if unit or a self-callee reads/writes @ivars
	NeedsSelfNilGuard bool                 // true if unit calls self.nil? (guards !self.IsNil() && AotCoreObjNilP)
	HasCalls          bool                 // true if unit makes direct calls (needs local _depth int)
	HasIvarWrites     bool                 // true if unit executes OpSETIV
	WritesAry         bool                 // true if unit executes OpSETIDX on a typed Array[T]
	LArrKinds         map[string]PrimType  // allocation site ("@<insn>") -> element type (TypeInt64/TypeFloat64) of a Go-owned local array
	LHashKinds        map[string]hashKinds // allocation site -> key/value types (and default) of a Go-owned local Hash
	ReturnsLHash      bool                 // the return value is a local Hash, boxed at OpRETURN
	NeedsHashNew      bool                 // Hash.new of a local Hash: guard Hash.new / Hash#initialize
	NeedsHashAref     bool                 // local Hash []: guard Hash#[] armed
	NeedsHashAset     bool                 // local Hash []=: guard Hash#[]= armed
	NeedsStrEq        bool                 // String ==: guard String#== armed
	NeedsStrAdd       bool                 // String +: guard String#+ armed
	ReturnsLStr       bool                 // the return value is a local String, boxed at OpRETURN (Return is TypeLocalStr)
	ReturnsLArr       bool                 // the return value is a local array, boxed into an mruby Array at OpRETURN (Return is Array[Integer]/Array[Float])
	NeedsAryNew       bool                 // Array.new(n, v) of a local array: guard Array.new / Array#initialize
	NeedsAryShl       bool                 // local array << : guard Array#<< not redefined
	NeedsAryAset      bool                 // local array []=: guard Array#[]= armed
	Ivars             []string             // sorted deduplicated @ivar symbols accessed by this unit
	IvarsRead         map[string]bool
	IvarsWritten      map[string]bool
	CoreGuards        []string       // AotCoreID expressions checked via AotCoreClassOK
	IdxGuards         []string       // AotIdxSlot expressions checked via AotIdxOK on Array[T] params
	MathGuards        []string       // Math AotCoreID expressions checked via AotCoreOK(..., Math)
	DirectCalls       []typedCallRef // direct callees inside this unit
	GuardCalls        []typedCallRef // transitive deduplicated callees to guard at entry
	FromRBS           bool
	RBSNote           string
}

// RBSDiagnostic describes a static type or arity mismatch found between an RBS
// signature and the compiled Ruby bytecode.
type RBSDiagnostic struct {
	File    string
	Method  string
	Message string
}

func (d RBSDiagnostic) String() string {
	if d.File != "" {
		return fmt.Sprintf("%s (%s): %s", d.File, d.Method, d.Message)
	}
	return fmt.Sprintf("%s: %s", d.Method, d.Message)
}

// lookupCallTarget resolves a receiver-less OpSSEND/OpSSEND0 call from caller
// to a uniquely defined compiled unit (same class scope first, then top-level).
func (g *CodeGen) lookupCallTarget(caller *unitInfo, sym string, numArgs int) (*IRepUnit, bool) {
	if caller == nil {
		return nil, false
	}
	tryKey := func(cls string, singleton bool) (*IRepUnit, bool) {
		k := rbsMethodKey{className: normalizeRBSClass(cls), method: sym, singleton: singleton}
		if g.scopedDefCount[k] != 1 {
			return nil, false
		}
		u := g.scopedDefs[k]
		if u == nil {
			return nil, false
		}
		inf := g.info[u]
		if inf == nil || inf.needCtx {
			return nil, false
		}
		arity, ok := g.typedArityOf(u)
		if !ok || arity != numArgs {
			return nil, false
		}
		return u, true
	}
	if caller.className != "" || caller.singleton {
		if u, ok := tryKey(caller.className, caller.singleton); ok {
			return u, true
		}
	}
	if u, ok := tryKey("", false); ok {
		return u, true
	}
	var match *IRepUnit
	matches := 0
	for k, u := range g.scopedDefs {
		if k.method != sym || k.singleton || g.scopedDefCount[k] != 1 {
			continue
		}
		inf := g.info[u]
		if inf == nil || inf.needCtx {
			continue
		}
		arity, ok := g.typedArityOf(u)
		if !ok || arity != numArgs {
			continue
		}
		match = u
		matches++
		if matches > 1 {
			return nil, false
		}
	}
	return match, matches == 1
}

// lookupSingletonCallTarget resolves an explicit Class.method call (e.g. Calc.mix).
func (g *CodeGen) lookupSingletonCallTarget(className, sym string, numArgs int) (*IRepUnit, bool) {
	k := rbsMethodKey{className: normalizeRBSClass(className), method: sym, singleton: true}
	if g.scopedDefCount[k] != 1 {
		return nil, false
	}
	u := g.scopedDefs[k]
	if u == nil {
		return nil, false
	}
	inf := g.info[u]
	if inf == nil || inf.needCtx {
		return nil, false
	}
	arity, ok := g.typedArityOf(u)
	if !ok || arity != numArgs {
		return nil, false
	}
	return u, true
}

func unitHasFloatLiteral(u *IRepUnit) bool {
	for _, p := range u.Pool {
		if _, ok := p.(float64); ok {
			return true
		}
	}
	return false
}

// typedUnitFor is the unit the typed analysis works on: u itself, or u with its
// blocks inlined as loops (inline.go) when it has blocks and every one inlines.
func (g *CodeGen) typedUnitFor(u *IRepUnit) *IRepUnit {
	if f, ok := g.flatOf[u]; ok {
		return f
	}
	if g.flatOf == nil {
		g.flatOf = map[*IRepUnit]*IRepUnit{}
		g.flatOrig = map[*IRepUnit]*IRepUnit{}
		g.inlineGuards = map[*IRepUnit][]string{}
	}
	flat, guards := inlineBlocks(u)
	if flat == nil {
		g.flatOf[u] = u
		return u
	}
	g.info[flat] = g.info[u]
	g.flatOf[u] = flat
	g.flatOrig[flat] = u
	g.inlineGuards[flat] = guards
	return flat
}

// typedArityOf is the number of required arguments of a method the typed
// analysis may specialize: a method with a fixed-arity entry point, or one
// whose blocks inline (it has no such entry: its generic code keeps the
// variable-arity one, which then carries the typed entry guard).
func (g *CodeGen) typedArityOf(u *IRepUnit) (int, bool) {
	inf := g.info[u]
	if inf == nil {
		return 0, false
	}
	if a, ok := g.compiledArity[inf.fn]; ok && !g.fixedBlockParam[inf.fn] && !g.fixedClosure[inf.fn] {
		return a, true
	}
	if inf.kind != kindMethod || inf.vmMethod || len(u.Instructions) == 0 || g.typedUnitFor(u) == u {
		return 0, false
	}
	first := u.Instructions[0]
	if first.Op != OpENTER {
		return 0, false
	}
	req := int((first.A >> 18) & 0x1f)
	if first.A == uint32(req)<<18 && req <= 6 {
		return req, true
	}
	return 0, false
}

// sameUnit reports whether a and b are one method (b may be its block-inlined copy).
func (g *CodeGen) sameUnit(a, b *IRepUnit) bool {
	return a == b || g.flatOrig[b] == a
}

// analyzeTypedUnits runs RBS type validation and fixed-point type inference
// across all compiled methods, populating g.typedPlans and g.rbsDiagnostics.
func (g *CodeGen) analyzeTypedUnits() {
	g.optimizeUnitsSSA()
	// ORUBY_AOT_NO_TYPED=1 builds without typed (unboxed) functions: the same
	// program with and without them tells what a difference in behavior comes from
	if g.opts.Debug || os.Getenv("ORUBY_AOT_NO_TYPED") != "" {
		return
	}

	// Sort units deterministically by generated Go function name.
	units := make([]*IRepUnit, 0, len(g.info))
	for u, inf := range g.info {
		if inf.kind != kindMethod || inf.method == "" || len(u.Instructions) == 0 || len(u.Catch) > 0 {
			continue
		}
		arity, ok := g.typedArityOf(u)
		if !ok || arity < 0 || arity > 6 {
			continue
		}
		units = append(units, u)
	}
	sort.Slice(units, func(i, j int) bool { return g.info[units[i]].fn < g.info[units[j]].fn })

	// 1. Validate RBS parameter arity mismatches upfront.
	rbsSigs := make(map[*IRepUnit]*RBSMethodSig)
	if g.opts.RBS != nil {
		for _, u := range units {
			inf := g.info[u]
			sig := g.opts.RBS.LookupMethod(inf.className, inf.method, inf.singleton)
			if sig == nil {
				continue
			}
			arity, _ := g.typedArityOf(u)
			if len(sig.Params) != arity {
				g.rbsDiagnostics = append(g.rbsDiagnostics, RBSDiagnostic{
					File:    inf.file,
					Method:  formatMethodDisplay(inf),
					Message: fmt.Sprintf("RBS signature (%s) expects %d params, Ruby def has %d", sig.Source, len(sig.Params), arity),
				})
				continue
			}
			rbsSigs[u] = sig
		}
	}

	// 2. Fixed-point inference loop so mutually calling / helper methods specialize together.
	rbsReturnChecked := make(map[*IRepUnit]bool)
	changed := true
	for pass := 0; changed && pass < 16; pass++ {
		changed = false
		for _, u := range units {
			inf := g.info[u]
			if _, already := g.typedPlans[inf.fn]; already {
				continue
			}
			tu := g.typedUnitFor(u)
			arity, _ := g.typedArityOf(u)
			sig := rbsSigs[u]

			if sig != nil {
				allOK := true
				for _, p := range sig.Params {
					if !p.IsSpecializableParam() {
						allOK = false
						break
					}
				}
				if allOK {
					plan, mismatch := g.inferTypedPlan(tu, sig.Params, sig.Return, true, sig.Source)
					if mismatch != "" && !rbsReturnChecked[u] {
						rbsReturnChecked[u] = true
						g.rbsDiagnostics = append(g.rbsDiagnostics, RBSDiagnostic{
							File:    inf.file,
							Method:  formatMethodDisplay(inf),
							Message: mismatch,
						})
					}
					if plan != nil {
						g.typedPlans[inf.fn] = plan
						changed = true
					}
				}
				continue
			}

			// Automatic specialization (no RBS signature): require 1..3 params
			if arity < 1 || arity > 3 {
				continue
			}
			intParams := make([]PrimType, arity)
			for i := range intParams {
				intParams[i] = TypeInt64
			}
			// A self-recursive method (fib) has no return type to start from, as
			// the result of its own call is part of what it returns. Speculate
			// the return type: inferTypedPlan uses it for the self calls and
			// keeps the plan only if every return path is that type.
			if plan, _ := g.inferTypedPlan(tu, intParams, TypeUnknown, false, ""); plan != nil {
				g.typedPlans[inf.fn] = plan
				changed = true
				continue
			}
			if plan, _ := g.inferTypedPlan(tu, intParams, TypeInt64, false, ""); plan != nil {
				g.typedPlans[inf.fn] = plan
				changed = true
				continue
			}
			// a parameter that only a String fits: try each mix of Strings and Integers
			found := false
			for mask := 1; mask < 1<<arity && !found; mask++ {
				mixed := make([]PrimType, arity)
				for i := range mixed {
					mixed[i] = TypeInt64
					if mask>>i&1 == 1 {
						mixed[i] = TypeString
					}
				}
				if plan, _ := g.inferTypedPlan(tu, mixed, TypeUnknown, false, ""); plan != nil {
					g.typedPlans[inf.fn] = plan
					changed = true
					found = true
				}
			}
			if found {
				continue
			}
			if unitHasFloatLiteral(tu) {
				fltParams := make([]PrimType, arity)
				for i := range fltParams {
					fltParams[i] = TypeFloat64
				}
				if plan, _ := g.inferTypedPlan(tu, fltParams, TypeUnknown, false, ""); plan != nil {
					g.typedPlans[inf.fn] = plan
					changed = true
				} else if plan, _ := g.inferTypedPlan(tu, fltParams, TypeFloat64, false, ""); plan != nil {
					g.typedPlans[inf.fn] = plan
					changed = true
				}
			}
		}
	}

	// Fold constant integer arithmetic/comparisons in accepted TypedPlans
	// (safe because TypedPlan guards AotIntCanRun at entry).
	for _, plan := range g.typedPlans {
		if plan != nil && FoldTypedConstantsSSA(plan.Unit) > 0 {
			plan.NeedsIntGuard = true
		}
	}

	// the core iterators an inlined block relies on are guarded at entry too
	for _, u := range units {
		plan := g.typedPlans[g.info[u].fn]
		if plan == nil || len(g.inlineGuards[plan.Unit]) == 0 {
			continue
		}
		have := map[string]bool{}
		for _, cg := range plan.CoreGuards {
			have[cg] = true
		}
		for _, cg := range g.inlineGuards[plan.Unit] {
			have[cg] = true
		}
		plan.CoreGuards = sortedKeys(have)
	}

	// 3. Collect transitive direct-call, core, math, and NeedsSelf requirements,
	//    and assign tracked method slots.
	nextSlot := 0
	for _, u := range units {
		inf := g.info[u]
		plan := g.typedPlans[inf.fn]
		if plan == nil {
			continue
		}
		plan.HasCalls = len(plan.DirectCalls) > 0

		seenCall := make(map[string]bool)
		seenUnit := make(map[*IRepUnit]bool)
		coreSet := make(map[string]bool)
		idxSet := make(map[string]bool)
		mathSet := make(map[string]bool)
		for _, cg := range plan.CoreGuards {
			coreSet[cg] = true
		}
		for _, ig := range plan.IdxGuards {
			idxSet[ig] = true
		}
		for _, mg := range plan.MathGuards {
			mathSet[mg] = true
		}

		type stackItem struct {
			unit   *IRepUnit
			isSelf bool
		}
		var stack []stackItem
		addCall := func(dc typedCallRef, viaSelf bool) {
			key := dc.constClass + "#" + dc.sym + ":" + dc.targetFn
			if !seenCall[key] {
				seenCall[key] = true
				plan.GuardCalls = append(plan.GuardCalls, dc)
			}
			if !seenUnit[dc.target] {
				seenUnit[dc.target] = true
				stack = append(stack, stackItem{unit: dc.target, isSelf: viaSelf && dc.constClass == ""})
			}
		}
		for _, dc := range plan.DirectCalls {
			addCall(dc, true)
		}
		for len(stack) > 0 {
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			cplan := g.typedPlans[g.info[cur.unit].fn]
			if cplan == nil {
				continue
			}
			if cplan.NeedsIntGuard {
				plan.NeedsIntGuard = true
			}
			if cplan.NeedsFloatGuard {
				plan.NeedsFloatGuard = true
			}
			if cur.isSelf && cplan.NeedsSelf {
				plan.NeedsSelf = true
			}
			plan.NeedsAryNew = plan.NeedsAryNew || cplan.NeedsAryNew
			plan.NeedsAryShl = plan.NeedsAryShl || cplan.NeedsAryShl
			plan.NeedsAryAset = plan.NeedsAryAset || cplan.NeedsAryAset
			plan.NeedsStrEq = plan.NeedsStrEq || cplan.NeedsStrEq
			plan.NeedsStrAdd = plan.NeedsStrAdd || cplan.NeedsStrAdd
			plan.NeedsHashNew = plan.NeedsHashNew || cplan.NeedsHashNew
			plan.NeedsHashAref = plan.NeedsHashAref || cplan.NeedsHashAref
			plan.NeedsHashAset = plan.NeedsHashAset || cplan.NeedsHashAset
			for _, cg := range cplan.CoreGuards {
				coreSet[cg] = true
			}
			for _, ig := range cplan.IdxGuards {
				idxSet[ig] = true
			}
			for _, mg := range cplan.MathGuards {
				mathSet[mg] = true
			}
			for _, dc := range cplan.DirectCalls {
				addCall(dc, cur.isSelf)
			}
		}

		plan.CoreGuards = sortedKeys(coreSet)
		plan.IdxGuards = sortedKeys(idxSet)
		plan.MathGuards = sortedKeys(mathSet)
		sort.Slice(plan.GuardCalls, func(i, j int) bool {
			if plan.GuardCalls[i].constClass != plan.GuardCalls[j].constClass {
				return plan.GuardCalls[i].constClass < plan.GuardCalls[j].constClass
			}
			return plan.GuardCalls[i].targetFn < plan.GuardCalls[j].targetFn
		})
		for _, gc := range plan.GuardCalls {
			if _, ok := g.trackedSlots[gc.target]; !ok {
				g.trackedSlots[gc.target] = nextSlot
				nextSlot++
			}
		}
	}
}

func sortedKeys(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func formatMethodDisplay(inf *unitInfo) string {
	if inf.className == "" {
		if inf.singleton {
			return "self." + inf.method
		}
		return inf.method
	}
	if inf.singleton {
		return inf.className + "." + inf.method
	}
	return inf.className + "#" + inf.method
}

// inferTypedPlan runs forward dataflow type inference on unit seeded with
// paramTypes and expectedReturn (TypeUnknown if unspecified).
func (g *CodeGen) inferTypedPlan(unit *IRepUnit, paramTypes []PrimType, expectedReturn PrimType, fromRBS bool, rbsSource string) (*TypedPlan, string) {
	inf := g.info[unit]
	arity := len(paramTypes)
	nregs := unit.NRegs
	if nregs < arity+2 {
		nregs = arity + 2
	}
	insCount := len(unit.Instructions)
	offToIdx := make(map[int]int, insCount)
	for i, ins := range unit.Instructions {
		offToIdx[ins.Offset] = i
	}

	selfRetGuess := primToFlow(expectedReturn)
	if selfRetGuess == flowUnknown {
		selfRetGuess = flowUnvisited
	}

	// Local (Go-owned) arrays: the element type belongs to the allocation site,
	// not to a register (a push goes through a copy of the register that holds
	// the array), so it is recorded per site, flow-insensitively, and an array
	// whose type is needed before any element tells it makes the pass run again.
	var siteKind map[string]PrimType
	var hashK map[string]hashKinds
	var siteKindChanged, needKindRetry, lastAttempt bool
	// recordHash notes the key/value type of a local Hash site (TypeUnknown for
	// what the operation does not tell); false on a conflict
	recordHash := func(site string, key, val PrimType, hasDef bool) bool {
		cur, had := hashK[site]
		n := cur
		if key != TypeUnknown {
			if n.Key != TypeUnknown && n.Key != key {
				return false
			}
			n.Key = key
		}
		if val != TypeUnknown {
			if n.Val != TypeUnknown && n.Val != val {
				return false
			}
			n.Val = val
		}
		n.HasDef = n.HasDef || hasDef
		if !had || n != cur {
			hashK[site] = n
			siteKindChanged = true
		}
		return true
	}
	hashKeyKind := func(f regFlowType) PrimType {
		switch f {
		case flowInt64:
			return TypeInt64
		case flowSym:
			return TypeSym
		case flowLStr, flowString:
			return TypeString
		}
		return TypeUnknown
	}
	recordKind := func(site string, k PrimType) bool {
		if cur, ok := siteKind[site]; ok {
			return cur == k
		}
		siteKind[site] = k
		siteKindChanged = true
		return true
	}
	elemKind := func(f regFlowType) PrimType {
		if f == flowInt64 {
			return TypeInt64
		}
		if f == flowFloat64 {
			return TypeFloat64
		}
		if f == flowBool {
			return TypeBool
		}
		if f == flowLStr {
			return TypeLocalStr // an element of a local Array: the String itself, not a copy
		}
		return TypeUnknown
	}

	runPassOnce := func(selfRet regFlowType) (*TypedPlan, regFlowType, string) {
		in := make([][]regFlowType, insCount)
		inC := make([][]string, insCount)
		in[0] = make([]regFlowType, nregs)
		inC[0] = make([]string, nregs)
		for i, pt := range paramTypes {
			in[0][i+1] = primToFlow(pt)
		}

		var needsInt, needsFloat, needsSelf, needsSelfNilGuard, hasIvarWrites, writesAry bool
		var needsAryNew, needsAryShl, needsAryAset, needsStrEq, needsStrAdd bool
		returnsLStr := false
		retSites := map[string]bool{}
		var needsHashNew, needsHashAref, needsHashAset bool
		returnsLHash := false
		coreGuards := make(map[string]bool)
		idxGuards := make(map[string]bool)
		mathGuards := make(map[string]bool)
		ivarSet := make(map[string]bool)
		ivarReadSet := make(map[string]bool)
		ivarWriteSet := make(map[string]bool)
		var directCalls []typedCallRef
		directSeen := make(map[string]bool)
		retFlow := flowUnvisited

		mergeInto := func(targetIdx int, state []regFlowType, cstate []string) bool {
			if targetIdx < 0 || targetIdx >= insCount {
				return false
			}
			if in[targetIdx] == nil {
				in[targetIdx] = append([]regFlowType(nil), state...)
				inC[targetIdx] = append([]string(nil), cstate...)
				return true
			}
			changed := false
			for r := 0; r < nregs; r++ {
				m := mergeFlow(in[targetIdx][r], state[r])
				if m != in[targetIdx][r] {
					in[targetIdx][r] = m
					changed = true
				}
				if m == flowConst || m == flowLArr || m == flowLHash {
					if inC[targetIdx][r] != cstate[r] {
						in[targetIdx][r] = flowUnknown
						inC[targetIdx][r] = ""
						changed = true
					}
				} else if inC[targetIdx][r] != "" {
					inC[targetIdx][r] = ""
				}
			}
			return changed
		}

		for iter := 0; iter < insCount*4+16; iter++ {
			progress := false
			needsInt, needsFloat, needsSelf, needsSelfNilGuard, hasIvarWrites, writesAry = false, false, false, false, false, false
			needsAryNew, needsAryShl, needsAryAset = false, false, false
			needsStrEq, needsStrAdd = false, false
			returnsLStr = false
			clear(retSites)
			needsHashNew, needsHashAref, needsHashAset = false, false, false
			returnsLHash = false
			clear(coreGuards)
			clear(idxGuards)
			clear(mathGuards)
			clear(ivarSet)
			clear(ivarReadSet)
			clear(ivarWriteSet)
			retFlow = flowUnvisited
			directCalls = nil
			clear(directSeen)

			for idx := 0; idx < insCount; idx++ {
				if in[idx] == nil {
					continue
				}
				st := append([]regFlowType(nil), in[idx]...)
				cst := append([]string(nil), inC[idx]...)
				ins := unit.Instructions[idx]
				setReg := func(reg uint32, t regFlowType) bool {
					if int(reg) >= nregs {
						return false
					}
					st[reg] = t
					cst[reg] = ""
					return true
				}
				setConst := func(reg uint32, name string) bool {
					if int(reg) >= nregs {
						return false
					}
					st[reg] = flowConst
					cst[reg] = name
					return true
				}
				setHSite := func(reg uint32, site string) bool {
					if int(reg) >= nregs {
						return false
					}
					st[reg] = flowLHash
					cst[reg] = site
					return true
				}
				setSite := func(reg uint32, site string) bool {
					if int(reg) >= nregs {
						return false
					}
					st[reg] = flowLArr
					cst[reg] = site
					return true
				}
				getReg := func(reg uint32) regFlowType {
					if int(reg) >= nregs {
						return flowUnknown
					}
					return st[reg]
				}
				getConst := func(reg uint32) string {
					if int(reg) >= nregs {
						return ""
					}
					return cst[reg]
				}

				// hashGet / hashSet: the inference of recv[key] and recv[key] = val on a
				// local Hash whose site is site (key in key's register)
				hashGet := func(site string, keyReg uint32, orLiteral bool) (regFlowType, bool) {
					kk := hashKeyKind(getReg(keyReg))
					if kk == TypeUnknown || !recordHash(site, kk, TypeUnknown, false) {
						return flowUnknown, false
					}
					hk := hashK[site]
					if orLiteral && hk.Val == TypeUnknown {
						recordHash(site, TypeUnknown, TypeInt64, false)
						hk = hashK[site]
					}
					if hk.Val == TypeUnknown {
						needKindRetry = true
						return flowUnknown, false
					}
					needsHashAref = true
					return primToFlow(hk.Val), true
				}
				hashSet := func(site string, keyReg, valReg uint32) bool {
					kk, vk := hashKeyKind(getReg(keyReg)), elemKind(getReg(valReg))
					if kk == TypeUnknown || (vk != TypeInt64 && vk != TypeFloat64) || !recordHash(site, kk, vk, false) {
						return false
					}
					needsHashAset = true
					return true
				}
				fallthroughNext := true
				switch ins.Op {
				case OpNOP, OpENTER:
				case OpMOVE:
					bt := getReg(uint32(ins.B))
					if bt == flowConst {
						if !setConst(ins.A, getConst(uint32(ins.B))) {
							return nil, flowUnknown, ""
						}
					} else if bt == flowLArr {
						if !setSite(ins.A, getConst(uint32(ins.B))) {
							return nil, flowUnknown, ""
						}
					} else if bt == flowLHash {
						if !setHSite(ins.A, getConst(uint32(ins.B))) {
							return nil, flowUnknown, ""
						}
					} else if !setReg(ins.A, bt) {
						return nil, flowUnknown, ""
					}
				case OpLOADI8, OpLOADINEG, OpLOADI__1,
					OpLOADI_0, OpLOADI_1, OpLOADI_2, OpLOADI_3, OpLOADI_4, OpLOADI_5, OpLOADI_6, OpLOADI_7,
					OpLOADI16, OpLOADI32:
					if !setReg(ins.A, flowInt64) {
						return nil, flowUnknown, ""
					}
				case OpLOADTRUE, OpLOADFALSE:
					if !setReg(ins.A, flowBool) {
						return nil, flowUnknown, ""
					}
				case OpLOADL:
					if int(ins.B) >= len(unit.Pool) {
						return nil, flowUnknown, ""
					}
					switch unit.Pool[ins.B].(type) {
					case int32, int64:
						setReg(ins.A, flowInt64)
					case float64:
						setReg(ins.A, flowFloat64)
					default:
						return nil, flowUnknown, ""
					}
				case OpGETCONST:
					if int(ins.B) >= len(unit.Syms) {
						return nil, flowUnknown, ""
					}
					cname := unit.Syms[ins.B]
					if !setConst(ins.A, cname) {
						return nil, flowUnknown, ""
					}
				case OpGETIV:
					if g.opts.RBS == nil || inf.singleton || inf.className == "" || int(ins.B) >= len(unit.Syms) {
						return nil, flowUnknown, ""
					}
					ivName := unit.Syms[ins.B]
					ivType := g.opts.RBS.LookupIvar(inf.className, ivName)
					if !ivType.IsSpecializable() {
						return nil, flowUnknown, ""
					}
					needsSelf = true
					ivarSet[ivName] = true
					ivarReadSet[ivName] = true
					if !setReg(ins.A, primToFlow(ivType)) {
						return nil, flowUnknown, ""
					}
				case OpSETIV:
					if g.opts.RBS == nil || inf.singleton || inf.className == "" || int(ins.B) >= len(unit.Syms) {
						return nil, flowUnknown, ""
					}
					ivName := unit.Syms[ins.B]
					ivType := g.opts.RBS.LookupIvar(inf.className, ivName)
					if !ivType.IsSpecializable() || getReg(ins.A) != primToFlow(ivType) {
						return nil, flowUnknown, ""
					}
					needsSelf = true
					hasIvarWrites = true
					ivarSet[ivName] = true
					ivarWriteSet[ivName] = true
				case OpGETIDX:
					ta, tb := getReg(ins.A), getReg(ins.A+1)
					if tb != flowInt64 && !(ta == flowLHash && (tb == flowSym || tb == flowLStr || tb == flowString)) {
						return nil, flowUnknown, ""
					}
					switch ta {
					case flowArrayInt64:
						coreGuards["oruby.AotCoreAryIdx"] = true
						setReg(ins.A, flowInt64)
					case flowArrayFloat64:
						coreGuards["oruby.AotCoreAryIdx"] = true
						setReg(ins.A, flowFloat64)
					case flowLArr:
						k, ok := siteKind[getConst(ins.A)]
						if !ok {
							needKindRetry = true
							return nil, flowUnknown, ""
						}
						coreGuards["oruby.AotCoreAryIdx"] = true
						setReg(ins.A, primToFlow(k))
					case flowLHash:
						fl, ok := hashGet(getConst(ins.A), ins.A+1, false)
						if !ok {
							return nil, flowUnknown, ""
						}
						setReg(ins.A, fl)
					default:
						return nil, flowUnknown, ""
					}
				case OpGETIDX0:
					tb := getReg(uint32(ins.B))
					switch tb {
					case flowArrayInt64:
						coreGuards["oruby.AotCoreAryIdx"] = true
						setReg(ins.A, flowInt64)
					case flowArrayFloat64:
						coreGuards["oruby.AotCoreAryIdx"] = true
						setReg(ins.A, flowFloat64)
					case flowLArr:
						k, ok := siteKind[getConst(uint32(ins.B))]
						if !ok {
							needKindRetry = true
							return nil, flowUnknown, ""
						}
						coreGuards["oruby.AotCoreAryIdx"] = true
						setReg(ins.A, primToFlow(k))
					default:
						return nil, flowUnknown, ""
					}
				case OpSETIDX:
					ta, tb, tc := getReg(ins.A), getReg(ins.A+1), getReg(ins.A+2)
					if ta == flowLHash {
						if !hashSet(getConst(ins.A), ins.A+1, ins.A+2) {
							return nil, flowUnknown, ""
						}
						setReg(ins.A, tc)
						break
					}
					if tb != flowInt64 {
						return nil, flowUnknown, ""
					}
					switch ta {
					case flowArrayInt64:
						if tc != flowInt64 {
							return nil, flowUnknown, ""
						}
						idxGuards["oruby.AotIdxAryAset"] = true
						writesAry = true
						setReg(ins.A, flowInt64)
					case flowArrayFloat64:
						if tc != flowFloat64 {
							return nil, flowUnknown, ""
						}
						idxGuards["oruby.AotIdxAryAset"] = true
						writesAry = true
						setReg(ins.A, flowFloat64)
					case flowLArr:
						k := elemKind(tc)
						if k == TypeUnknown || !recordKind(getConst(ins.A), k) {
							return nil, flowUnknown, ""
						}
						needsAryAset = true
						setReg(ins.A, tc)
					default:
						return nil, flowUnknown, ""
					}
				case OpLOADSYM:
					if int(ins.B) >= len(unit.Syms) {
						return nil, flowUnknown, ""
					}
					setReg(ins.A, flowSym)
				case OpHASH:
					// a Hash literal of Integer/Symbol keys and Integer/Float values
					n := int(ins.B)
					site := fmt.Sprintf("@%d", idx)
					kk, vk := TypeUnknown, TypeUnknown
					for i := 0; i < n; i++ {
						k := hashKeyKind(getReg(ins.A + uint32(2*i)))
						v := elemKind(getReg(ins.A + uint32(2*i+1)))
						if i == 0 {
							kk, vk = k, v
						} else if k != kk || v != vk {
							kk = TypeUnknown
						}
					}
					if n > 0 && (kk == TypeUnknown || (vk != TypeInt64 && vk != TypeFloat64)) {
						return nil, flowUnknown, ""
					}
					if !recordHash(site, kk, vk, false) {
						return nil, flowUnknown, ""
					}
					if vk == TypeInt64 {
						needsInt = true
					} else if vk == TypeFloat64 {
						needsFloat = true
					}
					needsHashAset = needsHashAset || n > 0
					if !setHSite(ins.A, site) {
						return nil, flowUnknown, ""
					}
				case OpHGETDEF:
					// h[k] || literal (inline.go foldHashDefaults)
					if getReg(ins.A) != flowLHash {
						return nil, flowUnknown, ""
					}
					fl, ok := hashGet(getConst(ins.A), ins.A+1, true)
					if !ok || fl != flowInt64 {
						return nil, flowUnknown, ""
					}
					needsInt = true
					setReg(ins.A, fl)
				case OpDEBUG:
					// the marker that a literal is chilled: nothing to do for a local String
					if ins.B != oruby.AotChilledLiteralTag || ins.C > 1 {
						return nil, flowUnknown, ""
					}
				case OpSTRING:
					// A String literal is a Go-owned local String; it stays one only while
					// every use of it is an operation below (else the plan is rejected)
					if int(ins.B) >= len(unit.Pool) {
						return nil, flowUnknown, ""
					}
					if _, ok := unit.Pool[ins.B].(string); !ok {
						return nil, flowUnknown, ""
					}
					setReg(ins.A, flowLStr)
				case OpSTRCAT:
					// interpolation: a String, or an Integer as its digits, onto a local String
					if sr := getReg(ins.A + 1); getReg(ins.A) != flowLStr || (sr != flowLStr && sr != flowString && sr != flowInt64) {
						return nil, flowUnknown, ""
					}
				case OpARRAY, OpARRAY2:
					// An array literal of Integers or Floats is a Go-owned local
					// array; it stays one only while every use of it is an
					// operation below (anything else rejects the plan: it escaped).
					n, base := int(ins.B), ins.A // ARRAY A B: elements in A.., ARRAY2 A B C: C elements from B
					if ins.Op == OpARRAY2 {
						n, base = int(ins.C), uint32(ins.B)
					}
					site := fmt.Sprintf("@%d", idx)
					if n > 0 {
						k := elemKind(getReg(base))
						for i := 1; i < n; i++ {
							if elemKind(getReg(base+uint32(i))) != k {
								k = TypeUnknown
							}
						}
						if k == TypeUnknown || !recordKind(site, k) {
							return nil, flowUnknown, ""
						}
						switch k {
						case TypeInt64:
							needsInt = true
						case TypeFloat64:
							needsFloat = true
						}
					}
					if !setSite(ins.A, site) {
						return nil, flowUnknown, ""
					}
				case OpADD, OpSUB, OpMUL, OpDIV:
					ta, tb := getReg(ins.A), getReg(ins.A+1)
					if ins.Op == OpADD && (ta == flowLStr || ta == flowString) && (tb == flowLStr || tb == flowString) {
						needsStrAdd = true
						setReg(ins.A, flowLStr)
					} else if ta == flowInt64 && tb == flowInt64 {
						needsInt = true
						setReg(ins.A, flowInt64)
					} else if (ta == flowFloat64 || ta == flowInt64) && (tb == flowFloat64 || tb == flowInt64) {
						needsFloat = true
						setReg(ins.A, flowFloat64)
					} else {
						return nil, flowUnknown, ""
					}
				case OpADDI, OpADDILV, OpSUBI, OpSUBILV:
					ta := getReg(ins.A)
					switch ta {
					case flowInt64:
						needsInt = true
						setReg(ins.A, flowInt64)
					case flowFloat64:
						needsFloat = true
						setReg(ins.A, flowFloat64)
					default:
						return nil, flowUnknown, ""
					}
				case OpEQ, OpLT, OpLE, OpGT, OpGE:
					ta, tb := getReg(ins.A), getReg(ins.A+1)
					switch {
					case ins.Op == OpEQ && (ta == flowLStr || ta == flowString) && (tb == flowLStr || tb == flowString):
						needsStrEq = true
					case ta == flowInt64 && tb == flowInt64:
						needsInt = true
					case (ta == flowFloat64 || ta == flowInt64) && (tb == flowFloat64 || tb == flowInt64):
						needsFloat = true
					case ins.Op == OpEQ && ta == flowBool && tb == flowBool:
					default:
						return nil, flowUnknown, ""
					}
					setReg(ins.A, flowBool)
				case OpJMP:
					fallthroughNext = false
					tidx, ok := offToIdx[ins.Target]
					if !ok {
						return nil, flowUnknown, ""
					}
					if mergeInto(tidx, st, cst) {
						progress = true
					}
				case OpJMPIF, OpJMPNOT:
					if getReg(ins.A) != flowBool {
						return nil, flowUnknown, ""
					}
					tidx, ok := offToIdx[ins.Target]
					if !ok {
						return nil, flowUnknown, ""
					}
					if mergeInto(tidx, st, cst) {
						progress = true
					}
				case OpSEND, OpSEND0:
					if int(ins.B) >= len(unit.Syms) {
						return nil, flowUnknown, ""
					}
					sym := unit.Syms[ins.B]
					n := 0
					nk := 0
					if ins.Op == OpSEND {
						n = int(ins.C & 0xf)
						nk = int((ins.C >> 4) & 0xf)
					}
					if nk != 0 || n == 15 {
						return nil, flowUnknown, ""
					}
					ta := getReg(ins.A)

					// Case A: Constant receiver (Math.<fn> or Class.singleton_method)
					if ta == flowConst {
						cname := getConst(ins.A)
						if cname == "Math" {
							spec, ok := typedMathOps[sym]
							if !ok || spec.arity != n {
								return nil, flowUnknown, ""
							}
							for i := 0; i < n; i++ {
								at := getReg(ins.A + uint32(i+1))
								if at != flowInt64 && at != flowFloat64 {
									return nil, flowUnknown, ""
								}
							}
							mathGuards[spec.coreID] = true
							needsFloat = true
							setReg(ins.A, flowFloat64)
							break
						}
						if cname == "Hash" && sym == "new" && (n == 0 || n == 1) {
							site := fmt.Sprintf("@%d", idx)
							val := TypeUnknown
							if n == 1 {
								val = elemKind(getReg(ins.A + 1))
								if val != TypeInt64 && val != TypeFloat64 {
									return nil, flowUnknown, ""
								}
							}
							if !recordHash(site, TypeUnknown, val, n == 1) {
								return nil, flowUnknown, ""
							}
							needsHashNew = true
							coreGuards["oruby.AotCoreHashInit"] = true
							setHSite(ins.A, site)
							break
						}
						if cname == "Array" && sym == "new" && n == 2 && getReg(ins.A+1) == flowInt64 {
							// Array.new(size, value) of a number: a Go-owned local array
							k := elemKind(getReg(ins.A + 2))
							site := fmt.Sprintf("@%d", idx)
							if k == TypeUnknown || k == TypeLocalStr || !recordKind(site, k) {
								return nil, flowUnknown, ""
							}
							needsInt = true
							needsAryNew = true
							coreGuards["oruby.AotCoreAryInit"] = true
							setSite(ins.A, site)
							break
						}
						target, ok := g.lookupSingletonCallTarget(cname, sym, n)
						if !ok {
							return nil, flowUnknown, ""
						}
						targetFn := g.info[target].fn
						tp := g.typedPlans[targetFn]
						if tp == nil || len(tp.Params) != n || tp.NeedsSelf {
							return nil, flowUnknown, ""
						}
						for i := 0; i < n; i++ {
							if getReg(ins.A+uint32(i+1)) != primToFlow(tp.Params[i]) {
								return nil, flowUnknown, ""
							}
						}
						if !tp.Return.IsSpecializable() {
							return nil, flowUnknown, ""
						}
						if tp.NeedsIntGuard {
							needsInt = true
						}
						if tp.NeedsFloatGuard {
							needsFloat = true
						}
						setReg(ins.A, primToFlow(tp.Return))
						dkey := cname + "." + sym + ":" + targetFn
						if !directSeen[dkey] {
							directSeen[dkey] = true
							directCalls = append(directCalls, typedCallRef{
								constClass: cname,
								sym:        sym,
								targetFn:   targetFn,
								target:     target,
							})
						}
						break
					}

					// Case H: Go-owned local Hash methods
					if ta == flowLHash {
						site := getConst(ins.A)
						switch {
						case sym == "[]" && n == 1:
							fl, ok := hashGet(site, ins.A+1, false)
							if !ok {
								return nil, flowUnknown, ""
							}
							setReg(ins.A, fl)
						case sym == "[]=" && n == 2:
							if !hashSet(site, ins.A+1, ins.A+2) {
								return nil, flowUnknown, ""
							}
							setReg(ins.A, getReg(ins.A+2))
						case (sym == "key?" || sym == "has_key?" || sym == "include?" || sym == "member?") && n == 1:
							kk := hashKeyKind(getReg(ins.A + 1))
							if kk == TypeUnknown || !recordHash(site, kk, TypeUnknown, false) {
								return nil, flowUnknown, ""
							}
							coreGuards["oruby.AotCoreHashKeyP"] = true
							setReg(ins.A, flowBool)
						case (sym == "size" || sym == "length") && n == 0:
							coreGuards["oruby.AotCoreHashSize"] = true
							needsInt = true
							setReg(ins.A, flowInt64)
						case sym == "empty?" && n == 0:
							coreGuards["oruby.AotCoreHashEmpty"] = true
							setReg(ins.A, flowBool)
						default:
							return nil, flowUnknown, ""
						}
						break
					}

					// Case P: a String parameter (read-only)
					if ta == flowString {
						switch {
						case (sym == "length" || sym == "size") && n == 0:
							if sym == "length" {
								coreGuards["oruby.AotCoreStrLen"] = true
							} else {
								coreGuards["oruby.AotCoreStrSize"] = true
							}
							needsInt = true
							setReg(ins.A, flowInt64)
						case sym == "bytesize" && n == 0:
							coreGuards["oruby.AotCoreStrBytesize"] = true
							setReg(ins.A, flowInt64)
						case sym == "empty?" && n == 0:
							coreGuards["oruby.AotCoreStrEmpty"] = true
							setReg(ins.A, flowBool)
						case sym == "!=" && n == 1 && (getReg(ins.A+1) == flowLStr || getReg(ins.A+1) == flowString):
							coreGuards["oruby.AotCoreStrNeq"] = true
							setReg(ins.A, flowBool)
						default:
							return nil, flowUnknown, ""
						}
						break
					}

					// Case S: Go-owned local String methods
					if ta == flowLStr {
						switch {
						case (sym == "length" || sym == "size") && n == 0:
							if sym == "length" {
								coreGuards["oruby.AotCoreStrLen"] = true
							} else {
								coreGuards["oruby.AotCoreStrSize"] = true
							}
							setReg(ins.A, flowInt64)
						case sym == "bytesize" && n == 0:
							coreGuards["oruby.AotCoreStrBytesize"] = true
							setReg(ins.A, flowInt64)
						case sym == "empty?" && n == 0:
							coreGuards["oruby.AotCoreStrEmpty"] = true
							setReg(ins.A, flowBool)
						case sym == "+@" && n == 0:
							coreGuards["oruby.AotCoreStrPlus"] = true
						case sym == "<<" && n == 1 && (getReg(ins.A+1) == flowLStr || getReg(ins.A+1) == flowString):
							coreGuards["oruby.AotCoreStrConcat"] = true
						case sym == "!=" && n == 1 && (getReg(ins.A+1) == flowLStr || getReg(ins.A+1) == flowString):
							coreGuards["oruby.AotCoreStrNeq"] = true
							setReg(ins.A, flowBool)
						default:
							return nil, flowUnknown, ""
						}
						break
					}
					// Integer#to_s: the digits as a local String
					if sym == "to_s" && n == 0 && ta == flowInt64 {
						coreGuards["oruby.AotCoreIntToS"] = true
						setReg(ins.A, flowLStr)
						break
					}

					// Case B0: Go-owned local array methods
					if ta == flowLArr {
						site := getConst(ins.A)
						switch {
						case (sym == "length" || sym == "size") && n == 0:
							if sym == "length" {
								coreGuards["oruby.AotCoreAryLen"] = true
							} else {
								coreGuards["oruby.AotCoreArySize"] = true
							}
							needsInt = true
							setReg(ins.A, flowInt64)
						case sym == "empty?" && n == 0:
							coreGuards["oruby.AotCoreAryEmpty"] = true
							setReg(ins.A, flowBool)
						case (sym == "<<" || sym == "push") && n == 1:
							k := elemKind(getReg(ins.A + 1))
							if k == TypeUnknown || !recordKind(site, k) {
								return nil, flowUnknown, ""
							}
							if sym == "<<" {
								needsAryShl = true
							} else {
								coreGuards["oruby.AotCoreAryPush"] = true
							}
							switch k {
							case TypeInt64:
								needsInt = true
							case TypeFloat64:
								needsFloat = true
							}
							// the result of a push is the array itself
							setSite(ins.A, site)
						default:
							return nil, flowUnknown, ""
						}
						break
					}

					// Case B: Typed Array[Integer] / Array[Float] methods
					if ta == flowArrayInt64 || ta == flowArrayFloat64 {
						if (sym == "length" || sym == "size") && n == 0 {
							if sym == "length" {
								coreGuards["oruby.AotCoreAryLen"] = true
							} else {
								coreGuards["oruby.AotCoreArySize"] = true
							}
							setReg(ins.A, flowInt64)
							break
						}
						return nil, flowUnknown, ""
					}

					// Case C: Built-in numeric/bool methods
					switch {
					case sym == "%" && n == 1:
						tb := getReg(ins.A + 1)
						if ta == flowInt64 && tb == flowInt64 {
							needsInt = true
							setReg(ins.A, flowInt64)
						} else if (ta == flowFloat64 || ta == flowInt64) && (tb == flowFloat64 || tb == flowInt64) {
							needsFloat = true
							setReg(ins.A, flowFloat64)
						} else {
							return nil, flowUnknown, ""
						}
					case sym == "**" && n == 1:
						tb := getReg(ins.A + 1)
						if ta == flowInt64 && tb == flowInt64 {
							needsInt = true
							setReg(ins.A, flowInt64)
						} else if (ta == flowFloat64 || ta == flowInt64) && (tb == flowFloat64 || tb == flowInt64) {
							needsFloat = true
							setReg(ins.A, flowFloat64)
						} else {
							return nil, flowUnknown, ""
						}
					case (sym == "&" || sym == "|" || sym == "^" || sym == "<<" || sym == ">>") && n == 1:
						tb := getReg(ins.A + 1)
						if ta == flowInt64 && tb == flowInt64 {
							needsInt = true
							setReg(ins.A, flowInt64)
						} else {
							return nil, flowUnknown, ""
						}
					case sym == "~" && n == 0 && ta == flowInt64:
						needsInt = true
						setReg(ins.A, flowInt64)
					case sym == "!=" && n == 1:
						tb := getReg(ins.A + 1)
						if ta == flowInt64 && tb == flowInt64 {
							needsInt = true
						} else if (ta == flowFloat64 || ta == flowInt64) && (tb == flowFloat64 || tb == flowInt64) {
							needsFloat = true
						} else if ta == flowBool && tb == flowBool {
						} else {
							return nil, flowUnknown, ""
						}
						setReg(ins.A, flowBool)
					case (sym == "-@" || sym == "+@" || sym == "abs") && n == 0:
						if ta == flowInt64 {
							needsInt = true
							setReg(ins.A, flowInt64)
						} else if ta == flowFloat64 {
							needsFloat = true
							setReg(ins.A, flowFloat64)
						} else {
							return nil, flowUnknown, ""
						}
					case (sym == "zero?" || sym == "positive?" || sym == "negative?") && n == 0 && (ta == flowInt64 || ta == flowFloat64):
						if ta == flowInt64 {
							needsInt = true
						} else {
							needsFloat = true
						}
						setReg(ins.A, flowBool)
					case (sym == "even?" || sym == "odd?") && n == 0 && ta == flowInt64:
						needsInt = true
						setReg(ins.A, flowBool)
					case (sym == "floor" || sym == "ceil" || sym == "round") && n == 0 && (ta == flowInt64 || ta == flowFloat64):
						if ta == flowFloat64 {
							needsFloat = true
						}
						needsInt = true
						setReg(ins.A, flowInt64)
					case sym == "to_f" && n == 0 && (ta == flowInt64 || ta == flowFloat64):
						if ta == flowInt64 {
							needsInt = true
						}
						needsFloat = true
						setReg(ins.A, flowFloat64)
					case sym == "to_i" && n == 0 && (ta == flowInt64 || ta == flowFloat64):
						if ta == flowFloat64 {
							needsFloat = true
						}
						needsInt = true
						setReg(ins.A, flowInt64)
					default:
						return nil, flowUnknown, ""
					}
				case OpSSEND, OpSSEND0:
					if int(ins.B) >= len(unit.Syms) {
						return nil, flowUnknown, ""
					}
					sym := unit.Syms[ins.B]
					n := 0
					nk := 0
					if ins.Op == OpSSEND {
						n = int(ins.C & 0xf)
						nk = int((ins.C >> 4) & 0xf)
					}
					if nk != 0 || n == 15 {
						return nil, flowUnknown, ""
					}
					if sym == "nil?" && n == 0 {
						needsSelf = true
						needsSelfNilGuard = true
						setReg(ins.A, flowBool)
						break
					}
					target, ok := g.lookupCallTarget(inf, sym, n)
					if !ok {
						return nil, flowUnknown, ""
					}
					targetFn := g.info[target].fn
					var cParams []PrimType
					var cRet regFlowType
					if g.sameUnit(target, unit) {
						cParams = paramTypes
						cRet = selfRet
					} else if tp := g.typedPlans[targetFn]; tp != nil {
						cParams = tp.Params
						cRet = primToFlow(tp.Return)
						if tp.NeedsIntGuard {
							needsInt = true
						}
						if tp.NeedsFloatGuard {
							needsFloat = true
						}
						if tp.NeedsSelf {
							needsSelf = true
						}
						if tp.NeedsSelfNilGuard {
							needsSelfNilGuard = true
						}
					} else {
						return nil, flowUnknown, ""
					}
					if len(cParams) != n {
						return nil, flowUnknown, ""
					}
					for i := 0; i < n; i++ {
						if getReg(ins.A+uint32(i+1)) != primToFlow(cParams[i]) {
							return nil, flowUnknown, ""
						}
					}
					if cRet == flowUnvisited {
						return nil, retFlow, ""
					}
					if !flowToPrim(cRet).IsSpecializable() {
						return nil, flowUnknown, ""
					}
					setReg(ins.A, cRet)
					if !directSeen[targetFn] {
						directSeen[targetFn] = true
						directCalls = append(directCalls, typedCallRef{
							sym:      sym,
							targetFn: targetFn,
							target:   target,
						})
					}
				case OpRETURN:
					fallthroughNext = false
					rt := getReg(ins.A)
					if rt == flowUnvisited {
						return nil, flowUnknown, ""
					}
					if rt == flowLStr {
						returnsLStr = true
					}
					if rt == flowLHash {
						returnsLHash = true
						hk := hashK[getConst(ins.A)]
						if hk.Key == TypeUnknown || hk.Val == TypeUnknown {
							if !lastAttempt {
								needKindRetry = true
								return nil, flowUnknown, ""
							}
							recordHash(getConst(ins.A), TypeInt64, TypeInt64, false)
						}
					}
					if rt == flowLArr {
						// the array escapes here, as the result: it is boxed
						// into an mruby Array when the typed function returns
						site := getConst(ins.A)
						if _, ok := siteKind[site]; !ok {
							if !lastAttempt {
								needKindRetry = true
								return nil, flowUnknown, ""
							}
							recordKind(site, TypeInt64) // never filled: an empty array
						}
						retSites[site] = true
					}
					retFlow = mergeFlow(retFlow, rt)
				default:
					return nil, flowUnknown, ""
				}

				if fallthroughNext && idx+1 < insCount {
					if mergeInto(idx+1, st, cst) {
						progress = true
					}
				}
			}
			if !progress {
				break
			}
		}

		retPrim := flowToPrim(retFlow)
		returnsLArr := false
		if retFlow == flowLHash && returnsLHash {
			retPrim = TypeLocalHash
		} else if retFlow == flowLStr {
			retPrim = TypeLocalStr
		} else if retFlow == flowLArr {
			// one element type over every returned array
			var rk PrimType
			for site := range retSites {
				k := siteKind[site]
				if rk != TypeUnknown && k != rk {
					return nil, flowUnknown, ""
				}
				rk = k
			}
			switch rk {
			case TypeFloat64:
				retPrim = TypeArrayFloat64
			case TypeBool:
				retPrim = TypeArrayBool
			case TypeLocalStr:
				retPrim = TypeArrayStr
			default:
				retPrim = TypeArrayInt64
			}
			returnsLArr = true
		} else if !retPrim.IsSpecializable() {
			return nil, retFlow, ""
		}
		_ = returnsLStr
		if expectedReturn != TypeUnknown && expectedReturn != retPrim {
			return nil, retFlow, fmt.Sprintf("RBS return type mismatch (%s): declared %s, inferred %s", rbsSource, expectedReturn, retPrim)
		}

		inPrims := make([][]PrimType, insCount)
		for i := 0; i < insCount; i++ {
			if in[i] == nil {
				continue
			}
			row := make([]PrimType, nregs)
			for r := 0; r < nregs; r++ {
				row[r] = flowToPrim(in[i][r])
			}
			inPrims[i] = row
		}

		plan := &TypedPlan{
			Unit:              unit,
			FnName:            inf.fn,
			Params:            append([]PrimType(nil), paramTypes...),
			Return:            retPrim,
			InTypes:           inPrims,
			InConsts:          inC,
			NeedsIntGuard:     needsInt,
			NeedsFloatGuard:   needsFloat,
			NeedsSelf:         needsSelf,
			NeedsSelfNilGuard: needsSelfNilGuard,
			HasIvarWrites:     hasIvarWrites,
			WritesAry:         writesAry,
			ReturnsLArr:       returnsLArr,
			ReturnsLStr:       retFlow == flowLStr,
			ReturnsLHash:      retFlow == flowLHash,
			NeedsStrEq:        needsStrEq,
			NeedsStrAdd:       needsStrAdd,
			NeedsHashNew:      needsHashNew,
			NeedsHashAref:     needsHashAref,
			NeedsHashAset:     needsHashAset,
			NeedsAryNew:       needsAryNew,
			NeedsAryShl:       needsAryShl,
			NeedsAryAset:      needsAryAset,
			Ivars:             sortedKeys(ivarSet),
			IvarsRead:         ivarReadSet,
			IvarsWritten:      ivarWriteSet,
			CoreGuards:        sortedKeys(coreGuards),
			IdxGuards:         sortedKeys(idxGuards),
			MathGuards:        sortedKeys(mathGuards),
			DirectCalls:       directCalls,
			FromRBS:           fromRBS,
			RBSNote:           rbsSource,
		}
		if len(hashK) > 0 {
			plan.LHashKinds = make(map[string]hashKinds, len(hashK))
			for k, v := range hashK {
				plan.LHashKinds[k] = v
			}
		}
		if len(siteKind) > 0 {
			plan.LArrKinds = make(map[string]PrimType, len(siteKind))
			for k, v := range siteKind {
				plan.LArrKinds[k] = v
			}
		}
		return plan, retFlow, ""
	}

	// runPass runs the inference again while a local array's element type was
	// needed before it was known (a later push or store tells it).
	runPass := func(selfRet regFlowType) (*TypedPlan, regFlowType, string) {
		siteKind = map[string]PrimType{}
		hashK = map[string]hashKinds{}
		stalled := false
		for attempt := 0; ; attempt++ {
			lastAttempt = attempt >= 3 || stalled
			siteKindChanged, needKindRetry = false, false
			plan, ret, msg := runPassOnce(selfRet)
			if plan != nil || msg != "" || !needKindRetry || lastAttempt {
				return plan, ret, msg
			}
			stalled = !siteKindChanged
		}
	}

	plan, guessedRet, mismatch := runPass(selfRetGuess)
	if plan != nil || mismatch != "" {
		return plan, mismatch
	}
	if selfRetGuess == flowUnvisited && flowToPrim(guessedRet).IsSpecializable() {
		plan, _, mismatch = runPass(guessedRet)
		return plan, mismatch
	}
	return nil, ""
}
