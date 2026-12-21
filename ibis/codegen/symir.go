package codegen

import (
	"encoding/base64"
	"strconv"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

// SymKind classifies a symbolic value produced by abstract execution of mruby bytecode.
type SymKind uint8

const (
	SymUnknown SymKind = iota
	SymSelf
	SymArg
	SymNil
	SymBool
	SymInt
	SymFloat
	SymString
	SymSymbol
	SymConst
	SymIvar
	SymCall
	SymStrCat
	SymArray
	SymHash
)

// SymKWArg represents a keyword argument pair (symbol key -> symbolic value).
type SymKWArg struct {
	Key string
	Val *SymVal
}

// SymVal represents an abstract value in a register or expression tree.
type SymVal struct {
	Kind     SymKind
	Int      int64
	Float    float64
	Bool     bool
	Str      string
	ArgIndex int
	Recv     *SymVal
	Method   string
	Args     []*SymVal
	KWArgs   []SymKWArg
	Parts    []*SymVal
	Elems    []*SymVal
}

// SymGuard records a branch condition taken along an execution path.
type SymGuard struct {
	Cond     *SymVal
	Truthy   bool
	NilCheck bool
}

// SymPath summarizes one acyclic execution path through a method CFG.
type SymPath struct {
	Guards      []SymGuard
	IvarWrites  map[string]*SymVal
	SideEffects []*SymVal
	Return      *SymVal
}

// MethodEffects summarizes side effects and external dependencies observed across a method.
type MethodEffects struct {
	ReadsRequest bool
	ReadsIvar    bool
	WritesIvar   bool
	ReadsGlobal  bool
	HasUnknownOp bool
	Calls        map[string]bool
}

// RequestIndependent reports whether the method depends only on its explicit
// arguments and pure Ruby/helper state (no request, params, session, cookies,
// instance variables, globals, or unmodeled opcodes).
func (e MethodEffects) RequestIndependent() bool {
	return !e.ReadsRequest && !e.ReadsIvar && !e.WritesIvar && !e.ReadsGlobal && !e.HasUnknownOp
}

// SymBlock is a basic block in a decoded method's control-flow graph.
type SymBlock struct {
	ID       int
	StartIdx int
	EndIdx   int // exclusive index into CFG.Ops
	Ops      []pure.Insn
	Succs    []int
}

// SymCFG is the control-flow graph of a decoded mruby method.
type SymCFG struct {
	Ops    []pure.Insn
	Blocks []SymBlock
	ByAddr map[int]int // instruction Addr -> op index
}

// SymSummary holds the CFG, bounded symbolic paths, and effect summary for a method.
type SymSummary struct {
	Arity      int
	HasOptArgs bool
	Closure    bool
	CFG        *SymCFG
	Paths      []SymPath
	Effects    MethodEffects
	Truncated  bool
}

// SingleReturn returns the return expression if the method has exactly one
// unconditional execution path.
func (s *SymSummary) SingleReturn() (*SymVal, bool) {
	if s == nil || s.Truncated || s.HasOptArgs || s.Closure || len(s.Paths) != 1 {
		return nil, false
	}
	p := s.Paths[0]
	if len(p.Guards) != 0 || p.Return == nil {
		return nil, false
	}
	return p.Return, true
}

// IsPureStringExpr reports whether the method unconditionally returns a pure
// string concatenation/literal/argument expression over positional arguments 1..arity.
func (s *SymSummary) IsPureStringExpr(arity int) bool {
	if s == nil || !s.Effects.RequestIndependent() || s.Arity != arity {
		return false
	}
	ret, ok := s.SingleReturn()
	if !ok {
		return false
	}
	return isPureStringVal(ret, arity)
}

func isPureStringVal(v *SymVal, arity int) bool {
	if v == nil {
		return false
	}
	switch v.Kind {
	case SymString:
		return true
	case SymArg:
		return v.ArgIndex >= 1 && v.ArgIndex <= arity
	case SymStrCat:
		if len(v.Parts) == 0 {
			return false
		}
		for _, p := range v.Parts {
			if !isPureStringVal(p, arity) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// IsContentTagWrapper reports whether the method unconditionally returns a
// direct `content_tag` call on self with a valid symbol tag, literal/arg/nil body,
// and allowed keyword options.
func (s *SymSummary) IsContentTagWrapper(arity int) bool {
	if s == nil || !s.Effects.RequestIndependent() || s.Arity != arity {
		return false
	}
	ret, ok := s.SingleReturn()
	if !ok || ret.Kind != SymCall || ret.Method != "content_tag" {
		return false
	}
	if ret.Recv == nil || ret.Recv.Kind != SymSelf || len(ret.Args) != 2 || len(ret.KWArgs) > 14 {
		return false
	}
	tag := ret.Args[0]
	if tag == nil || tag.Kind != SymSymbol || !validTagName(tag.Str) {
		return false
	}
	if !isAllowedTagValue(ret.Args[1], arity) {
		return false
	}
	seen := map[string]bool{}
	for _, kw := range ret.KWArgs {
		if !helperOptionName(kw.Key) || seen[kw.Key] || !isAllowedTagValue(kw.Val, arity) {
			return false
		}
		seen[kw.Key] = true
	}
	return true
}

func isAllowedTagValue(v *SymVal, arity int) bool {
	if v == nil {
		return false
	}
	switch v.Kind {
	case SymString, SymNil:
		return true
	case SymArg:
		return v.ArgIndex >= 1 && v.ArgIndex <= arity
	default:
		return false
	}
}

// AnalyzeMethod decodes method.RITE and performs bounded symbolic/dataflow analysis.
func AnalyzeMethod(vm *pure.MrbState, method snapshot.Method) *SymSummary {
	if vm == nil || method.RITE == "" {
		return nil
	}
	if method.Closure {
		return &SymSummary{Closure: true, Effects: MethodEffects{HasUnknownOp: true}}
	}
	data, err := base64.StdEncoding.DecodeString(method.RITE)
	if err != nil {
		return nil
	}
	binary, err := pure.ReadIrep(vm, data)
	if err != nil || binary.Irep == nil || len(binary.Irep.Reps) != 0 || len(binary.Irep.Catch) != 0 {
		return nil
	}
	d := &decodedMethod{vm: vm, irep: binary.Irep}
	for pc := 0; pc < len(d.irep.Iseq); {
		op := pure.Decode(d.irep.Iseq, pc)
		if op.Invalid {
			return nil
		}
		if op.Op == pure.OpDEBUG && op.B == 0xce && op.C == 0 && len(d.ops) != 0 &&
			d.ops[len(d.ops)-1].Op == pure.OpSTRING && d.ops[len(d.ops)-1].A == op.A {
			pc = op.Next
			continue
		}
		d.ops = append(d.ops, op)
		pc = op.Next
	}
	return AnalyzeDecoded(d)
}

// AnalyzeDecoded builds a CFG and runs bounded symbolic execution on d.
func AnalyzeDecoded(d *decodedMethod) *SymSummary {
	if d == nil || len(d.ops) == 0 || d.ops[0].Op != pure.OpENTER {
		return nil
	}
	enter := d.ops[0]
	arity := int((enter.A >> 18) & 0x1f)
	hasOpt := (enter.A & ^(uint32(0x1f) << 18)) != 0

	cfg := BuildCFG(d.ops)
	summary := &SymSummary{
		Arity:      arity,
		HasOptArgs: hasOpt,
		CFG:        cfg,
		Effects: MethodEffects{
			Calls: map[string]bool{},
		},
	}

	initRegs := make(map[uint32]*SymVal, arity+1)
	initRegs[0] = &SymVal{Kind: SymSelf}
	for i := 1; i <= arity; i++ {
		initRegs[uint32(i)] = &SymVal{Kind: SymArg, ArgIndex: i}
	}

	visited := make([]bool, len(cfg.Blocks))
	const maxPaths = 64
	if len(cfg.Blocks) > 0 {
		evalBlock(d, summary, 0, initRegs, nil, nil, nil, visited, maxPaths)
	}
	return summary
}

// BuildCFG partitions ops into basic blocks at branch/jump targets and terminators.
func BuildCFG(ops []pure.Insn) *SymCFG {
	byAddr := make(map[int]int, len(ops))
	for i, op := range ops {
		byAddr[op.Addr] = i
	}
	leaders := map[int]bool{0: true}
	for i, op := range ops {
		switch op.Op {
		case pure.OpJMP:
			if target, ok := byAddr[op.Next+int(int16(op.A))]; ok {
				leaders[target] = true
			}
			if i+1 < len(ops) {
				leaders[i+1] = true
			}
		case pure.OpJMPIF, pure.OpJMPNOT, pure.OpJMPNIL:
			if target, ok := byAddr[branchTarget(op)]; ok {
				leaders[target] = true
			}
			if i+1 < len(ops) {
				leaders[i+1] = true
			}
		case pure.OpRETURN, pure.OpRETURN_BLK, pure.OpRETSELF, pure.OpRETNIL, pure.OpRETTRUE, pure.OpRETFALSE:
			if i+1 < len(ops) {
				leaders[i+1] = true
			}
		}
	}

	var starts []int
	for i := range ops {
		if leaders[i] {
			starts = append(starts, i)
		}
	}
	blockByStart := make(map[int]int, len(starts))
	blocks := make([]SymBlock, len(starts))
	for bIdx, s := range starts {
		e := len(ops)
		if bIdx+1 < len(starts) {
			e = starts[bIdx+1]
		}
		blockByStart[s] = bIdx
		blocks[bIdx] = SymBlock{
			ID:       bIdx,
			StartIdx: s,
			EndIdx:   e,
			Ops:      ops[s:e],
		}
	}
	for bIdx := range blocks {
		b := &blocks[bIdx]
		if len(b.Ops) == 0 {
			continue
		}
		last := b.Ops[len(b.Ops)-1]
		switch last.Op {
		case pure.OpRETURN, pure.OpRETURN_BLK, pure.OpRETSELF, pure.OpRETNIL, pure.OpRETTRUE, pure.OpRETFALSE:
			// terminal
		case pure.OpJMP:
			if target, ok := byAddr[last.Next+int(int16(last.A))]; ok {
				if sb, ok := blockByStart[target]; ok {
					b.Succs = append(b.Succs, sb)
				}
			}
		case pure.OpJMPIF, pure.OpJMPNOT, pure.OpJMPNIL:
			if b.EndIdx < len(ops) {
				if sb, ok := blockByStart[b.EndIdx]; ok {
					b.Succs = append(b.Succs, sb)
				}
			}
			if target, ok := byAddr[branchTarget(last)]; ok {
				if sb, ok := blockByStart[target]; ok {
					b.Succs = append(b.Succs, sb)
				}
			}
		default:
			if b.EndIdx < len(ops) {
				if sb, ok := blockByStart[b.EndIdx]; ok {
					b.Succs = append(b.Succs, sb)
				}
			}
		}
	}
	return &SymCFG{Ops: ops, Blocks: blocks, ByAddr: byAddr}
}

func cloneRegs(src map[uint32]*SymVal) map[uint32]*SymVal {
	dst := make(map[uint32]*SymVal, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func cloneIvars(src map[string]*SymVal) map[string]*SymVal {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]*SymVal, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func regOrUnknown(regs map[uint32]*SymVal, r uint32) *SymVal {
	if v, ok := regs[r]; ok && v != nil {
		return v
	}
	return &SymVal{Kind: SymUnknown}
}

func isRequestContextCall(name string) bool {
	switch name {
	case "request", "params", "session", "cookies", "headers", "flash",
		"controller", "url_for", "root_url", "form_authenticity_token",
		"request_forgery_protection_token", "protect_against_forgery?",
		"current_user", "authenticated?", "notice", "alert",
		"redirect_to", "render", "head":
		return true
	}
	return false
}

func evalBlock(
	d *decodedMethod,
	summary *SymSummary,
	blockID int,
	regs map[uint32]*SymVal,
	guards []SymGuard,
	ivarWrites map[string]*SymVal,
	sideEffects []*SymVal,
	visited []bool,
	maxPaths int,
) {
	if len(summary.Paths) >= maxPaths {
		summary.Truncated = true
		return
	}
	if blockID < 0 || blockID >= len(summary.CFG.Blocks) || visited[blockID] {
		summary.Truncated = true
		return
	}
	visited[blockID] = true
	defer func() { visited[blockID] = false }()

	blk := summary.CFG.Blocks[blockID]
	for _, op := range blk.Ops {
		switch op.Op {
		case pure.OpNOP, pure.OpENTER, pure.OpDEBUG:
		case pure.OpMOVE:
			regs[op.A] = regOrUnknown(regs, uint32(op.B))
		case pure.OpLOADSELF:
			regs[op.A] = &SymVal{Kind: SymSelf}
		case pure.OpLOADNIL:
			regs[op.A] = &SymVal{Kind: SymNil}
		case pure.OpLOADTRUE:
			regs[op.A] = &SymVal{Kind: SymBool, Bool: true}
		case pure.OpLOADFALSE:
			regs[op.A] = &SymVal{Kind: SymBool, Bool: false}
		case pure.OpLOADI__1, pure.OpLOADI_0, pure.OpLOADI_1, pure.OpLOADI_2,
			pure.OpLOADI_3, pure.OpLOADI_4, pure.OpLOADI_5, pure.OpLOADI_6, pure.OpLOADI_7:
			regs[op.A] = &SymVal{Kind: SymInt, Int: int64(op.Op) - int64(pure.OpLOADI_0)}
		case pure.OpLOADI8:
			regs[op.A] = &SymVal{Kind: SymInt, Int: int64(uint8(op.B))}
		case pure.OpLOADINEG:
			regs[op.A] = &SymVal{Kind: SymInt, Int: -int64(uint8(op.B))}
		case pure.OpLOADI16:
			regs[op.A] = &SymVal{Kind: SymInt, Int: int64(int16(op.B))}
		case pure.OpLOADI32:
			regs[op.A] = &SymVal{Kind: SymInt, Int: int64(int32(op.B)<<16 | int32(op.C))}
		case pure.OpLOADSYM:
			regs[op.A] = &SymVal{Kind: SymSymbol, Str: d.symbol(op.B)}
		case pure.OpLOADL:
			if int(op.B) < len(d.irep.Pool) {
				pv := d.irep.Pool[op.B]
				switch pv.Type {
				case pure.PoolInt32, pure.PoolInt64:
					regs[op.A] = &SymVal{Kind: SymInt, Int: pv.Int}
				case pure.PoolFloat:
					regs[op.A] = &SymVal{Kind: SymFloat, Float: pv.Float}
				case pure.PoolStr:
					regs[op.A] = &SymVal{Kind: SymString, Str: string(pv.Str)}
				default:
					regs[op.A] = &SymVal{Kind: SymUnknown}
				}
			} else {
				regs[op.A] = &SymVal{Kind: SymUnknown}
			}
		case pure.OpSTRING:
			if int(op.B) < len(d.irep.Pool) && d.irep.Pool[op.B].Type == pure.PoolStr {
				regs[op.A] = &SymVal{Kind: SymString, Str: string(d.irep.Pool[op.B].Str)}
			} else {
				regs[op.A] = &SymVal{Kind: SymUnknown}
			}
		case pure.OpSTRCAT:
			left := regOrUnknown(regs, op.A)
			right := regOrUnknown(regs, op.A+1)
			var parts []*SymVal
			if left.Kind == SymStrCat {
				parts = append(parts, left.Parts...)
			} else {
				parts = append(parts, left)
			}
			if right.Kind == SymStrCat {
				parts = append(parts, right.Parts...)
			} else {
				parts = append(parts, right)
			}
			regs[op.A] = &SymVal{Kind: SymStrCat, Parts: parts}
		case pure.OpGETIV:
			summary.Effects.ReadsIvar = true
			regs[op.A] = &SymVal{Kind: SymIvar, Str: d.symbol(op.B)}
		case pure.OpSETIV:
			summary.Effects.WritesIvar = true
			if ivarWrites == nil {
				ivarWrites = map[string]*SymVal{}
			}
			ivarWrites[d.symbol(op.B)] = regOrUnknown(regs, op.A)
		case pure.OpGETGV, pure.OpSETGV:
			summary.Effects.ReadsGlobal = true
			if op.Op == pure.OpGETGV {
				regs[op.A] = &SymVal{Kind: SymUnknown}
			}
		case pure.OpGETCONST:
			cname := d.symbol(op.B)
			if cname == "Current" || strings.HasSuffix(cname, "Current") {
				summary.Effects.ReadsRequest = true
			}
			regs[op.A] = &SymVal{Kind: SymConst, Str: cname}
		case pure.OpGETMCNST:
			regs[op.A] = &SymVal{Kind: SymConst, Recv: regOrUnknown(regs, op.A), Str: d.symbol(op.B)}
		case pure.OpSEND, pure.OpSEND0, pure.OpSSEND, pure.OpSSEND0:
			isSelf := op.Op == pure.OpSSEND || op.Op == pure.OpSSEND0
			hasArgs := op.Op == pure.OpSEND || op.Op == pure.OpSSEND
			n, k := 0, 0
			if hasArgs {
				n = int(op.C & 15)
				k = int(op.C >> 4)
				if n == 15 || k == 15 {
					summary.Effects.HasUnknownOp = true
				}
			}
			mname := d.symbol(op.B)
			summary.Effects.Calls[mname] = true
			recv := regOrUnknown(regs, op.A)
			if isSelf {
				recv = &SymVal{Kind: SymSelf}
			}
			if (isSelf || recv.Kind == SymSelf) && isRequestContextCall(mname) {
				summary.Effects.ReadsRequest = true
			}
			var args []*SymVal
			for i := 0; i < n; i++ {
				args = append(args, regOrUnknown(regs, op.A+1+uint32(i)))
			}
			var kwargs []SymKWArg
			for j := 0; j < k; j++ {
				keyVal := regOrUnknown(regs, op.A+1+uint32(n+2*j))
				val := regOrUnknown(regs, op.A+1+uint32(n+2*j+1))
				key := keyVal.Str
				if keyVal.Kind != SymSymbol {
					key = "?"
				}
				kwargs = append(kwargs, SymKWArg{Key: key, Val: val})
			}
			call := &SymVal{Kind: SymCall, Recv: recv, Method: mname, Args: args, KWArgs: kwargs}
			regs[op.A] = call
			if len(mname) > 0 && mname[len(mname)-1] == '=' {
				sideEffects = append(sideEffects, call)
			}
		case pure.OpADD, pure.OpSUB, pure.OpEQ:
			mname := "+"
			switch op.Op {
			case pure.OpSUB:
				mname = "-"
			case pure.OpEQ:
				mname = "=="
			}
			summary.Effects.Calls[mname] = true
			regs[op.A] = &SymVal{
				Kind:   SymCall,
				Recv:   regOrUnknown(regs, op.A),
				Method: mname,
				Args:   []*SymVal{regOrUnknown(regs, op.A+1)},
			}
		case pure.OpADDI, pure.OpSUBI:
			mname := "+"
			if op.Op == pure.OpSUBI {
				mname = "-"
			}
			summary.Effects.Calls[mname] = true
			regs[op.A] = &SymVal{
				Kind:   SymCall,
				Recv:   regOrUnknown(regs, op.A),
				Method: mname,
				Args:   []*SymVal{{Kind: SymInt, Int: int64(uint8(op.B))}},
			}
		case pure.OpARRAY:
			count := int(op.B)
			elems := make([]*SymVal, 0, count)
			for i := 0; i < count; i++ {
				elems = append(elems, regOrUnknown(regs, op.A+uint32(i)))
			}
			regs[op.A] = &SymVal{Kind: SymArray, Elems: elems}
		case pure.OpHASH:
			count := int(op.B) * 2
			elems := make([]*SymVal, 0, count)
			for i := 0; i < count; i++ {
				elems = append(elems, regOrUnknown(regs, op.A+uint32(i)))
			}
			regs[op.A] = &SymVal{Kind: SymHash, Elems: elems}
		case pure.OpRETURN, pure.OpRETURN_BLK:
			summary.Paths = append(summary.Paths, SymPath{
				Guards:      append([]SymGuard(nil), guards...),
				IvarWrites:  cloneIvars(ivarWrites),
				SideEffects: append([]*SymVal(nil), sideEffects...),
				Return:      regOrUnknown(regs, op.A),
			})
			return
		case pure.OpRETSELF, pure.OpRETNIL, pure.OpRETTRUE, pure.OpRETFALSE:
			var retVal *SymVal
			switch op.Op {
			case pure.OpRETSELF:
				retVal = &SymVal{Kind: SymSelf}
			case pure.OpRETNIL:
				retVal = &SymVal{Kind: SymNil}
			case pure.OpRETTRUE:
				retVal = &SymVal{Kind: SymBool, Bool: true}
			case pure.OpRETFALSE:
				retVal = &SymVal{Kind: SymBool, Bool: false}
			}
			summary.Paths = append(summary.Paths, SymPath{
				Guards:      append([]SymGuard(nil), guards...),
				IvarWrites:  cloneIvars(ivarWrites),
				SideEffects: append([]*SymVal(nil), sideEffects...),
				Return:      retVal,
			})
			return
		case pure.OpJMP:
			if len(blk.Succs) == 1 {
				evalBlock(d, summary, blk.Succs[0], cloneRegs(regs), guards, cloneIvars(ivarWrites), sideEffects, visited, maxPaths)
			}
			return
		case pure.OpJMPIF, pure.OpJMPNOT, pure.OpJMPNIL:
			cond := regOrUnknown(regs, op.A)
			if len(blk.Succs) == 2 {
				fallthroughGuard := SymGuard{Cond: cond, Truthy: op.Op != pure.OpJMPIF, NilCheck: op.Op == pure.OpJMPNIL}
				branchGuard := SymGuard{Cond: cond, Truthy: op.Op == pure.OpJMPIF, NilCheck: op.Op == pure.OpJMPNIL}
				if op.Op == pure.OpJMPNIL {
					fallthroughGuard.Truthy = false
					branchGuard.Truthy = true
				}
				evalBlock(d, summary, blk.Succs[0], cloneRegs(regs), append(append([]SymGuard(nil), guards...), fallthroughGuard), cloneIvars(ivarWrites), sideEffects, visited, maxPaths)
				evalBlock(d, summary, blk.Succs[1], cloneRegs(regs), append(append([]SymGuard(nil), guards...), branchGuard), cloneIvars(ivarWrites), sideEffects, visited, maxPaths)
			} else if len(blk.Succs) == 1 {
				evalBlock(d, summary, blk.Succs[0], cloneRegs(regs), guards, cloneIvars(ivarWrites), sideEffects, visited, maxPaths)
			}
			return
		default:
			summary.Effects.HasUnknownOp = true
		}
	}
	if len(blk.Succs) == 1 {
		evalBlock(d, summary, blk.Succs[0], cloneRegs(regs), guards, cloneIvars(ivarWrites), sideEffects, visited, maxPaths)
	}
}

func (v *SymVal) String() string {
	if v == nil {
		return "<nil>"
	}
	switch v.Kind {
	case SymSelf:
		return "self"
	case SymArg:
		return "arg" + strconv.Itoa(v.ArgIndex)
	case SymNil:
		return "nil"
	case SymBool:
		return strconv.FormatBool(v.Bool)
	case SymInt:
		return strconv.FormatInt(v.Int, 10)
	case SymString:
		return strconv.Quote(v.Str)
	case SymSymbol:
		return ":" + v.Str
	case SymConst:
		if v.Recv != nil {
			return v.Recv.String() + "::" + v.Str
		}
		return v.Str
	case SymIvar:
		return v.Str
	case SymCall:
		return v.Method + "(...)"
	case SymStrCat:
		return "strcat(...)"
	default:
		return "?"
	}
}
