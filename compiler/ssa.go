package compiler

import (
	"fmt"
	"sort"
)

// SSAOp identifies the high-level IR operation of an SSAValue.
type SSAOp uint8

const (
	SSAParam SSAOp = iota
	SSAConstInt
	SSAConstBool
	SSAConstNil
	SSAPhi
	SSACopy
	SSAInsn // general bytecode instruction producing a value
)

// SSAValue is one SSA value in Braun et al. (2013) SSA form.
type SSAValue struct {
	ID      int
	Op      SSAOp
	Block   *SSABlock
	Reg     uint32 // original mruby virtual register
	InsnIdx int    // index in IRepUnit.Instructions (-1 for Param/Phi)
	ByteOp  Opcode // original mruby opcode for SSAInsn
	IntVal  int64
	HasInt  bool
	BoolVal bool
	HasBool bool
	Args    []*SSAValue
	Users   []*SSAValue
	Removed bool
}

// SSABlock is one basic block in the CFG of an IRepUnit.
type SSABlock struct {
	ID         int
	StartInsn  int
	EndInsn    int // exclusive
	Preds      []*SSABlock
	Succs      []*SSABlock
	Sealed     bool
	Phis       []*SSAValue
	Values     []*SSAValue
	currentDef map[uint32]*SSAValue
	incomplete map[uint32]*SSAValue
}

// SSAFunc is the Braun SSA CFG representation of an IRepUnit.
type SSAFunc struct {
	Unit   *IRepUnit
	Entry  *SSABlock
	Blocks []*SSABlock
	Moves  []ssaMove
	nextID int
}

type ssaMove struct {
	Block   *SSABlock
	InsnIdx int
	Src     *SSAValue
}

// BuildSSA constructs a Braun et al. (2013) SSA CFG for u.
func BuildSSA(u *IRepUnit) *SSAFunc {
	f := &SSAFunc{Unit: u}
	if u == nil || len(u.Instructions) == 0 {
		b := f.newBlock(0, 0)
		b.Sealed = true
		f.Entry = b
		return f
	}

	insns := u.Instructions
	offsetToIdx := make(map[int]int, len(insns))
	for i, ins := range insns {
		offsetToIdx[ins.Offset] = i
	}

	// Identify basic block leaders.
	leaders := make(map[int]bool, len(insns))
	leaders[0] = true
	for i, ins := range insns {
		if ins.IsJump() {
			if tgt, ok := offsetToIdx[ins.Target]; ok {
				leaders[tgt] = true
			}
			if i+1 < len(insns) {
				leaders[i+1] = true
			}
		} else if ins.IsReturn() || ins.Op == OpRAISEIF || ins.Op == OpSTOP {
			if i+1 < len(insns) {
				leaders[i+1] = true
			}
		}
	}

	starts := make([]int, 0, len(leaders))
	for idx := range leaders {
		starts = append(starts, idx)
	}
	sort.Ints(starts)

	startToBlock := make(map[int]*SSABlock, len(starts))
	for i, s := range starts {
		end := len(insns)
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		b := f.newBlock(s, end)
		startToBlock[s] = b
	}
	f.Entry = f.Blocks[0]

	// Wire CFG edges.
	for i, b := range f.Blocks {
		if b.EndInsn <= b.StartInsn {
			continue
		}
		last := insns[b.EndInsn-1]
		switch last.Op {
		case OpJMP, OpJMPUW:
			if tgt, ok := offsetToIdx[last.Target]; ok {
				if tb := startToBlock[tgt]; tb != nil {
					f.addEdge(b, tb)
				}
			}
		case OpJMPIF, OpJMPNOT, OpJMPNIL:
			if tgt, ok := offsetToIdx[last.Target]; ok {
				if tb := startToBlock[tgt]; tb != nil {
					f.addEdge(b, tb)
				}
			}
			if i+1 < len(f.Blocks) {
				f.addEdge(b, f.Blocks[i+1])
			}
		case OpRETURN, OpRETURN_BLK, OpRETSELF, OpRETNIL, OpRETTRUE, OpRETFALSE, OpRAISEIF, OpSTOP:
			// Terminator: no fallthrough edge.
		default:
			if i+1 < len(f.Blocks) {
				f.addEdge(b, f.Blocks[i+1])
			}
		}
	}

	// Count predecessors so we know when each block can be sealed.
	expectedPreds := make(map[*SSABlock]int, len(f.Blocks))
	for _, b := range f.Blocks {
		expectedPreds[b] = len(b.Preds)
	}
	seenPreds := make(map[*SSABlock]int, len(f.Blocks))

	// Initialize entry block parameters (R0 = self, R1..RN = args/locals).
	for r := 0; r < u.NRegs; r++ {
		p := f.newValue(SSAParam, f.Entry, uint32(r), -1, OpNOP)
		f.writeVariable(uint32(r), f.Entry, p)
	}
	f.sealBlock(f.Entry)

	// Walk blocks in RPO / program order and populate SSA values.
	for _, b := range f.Blocks {
		if b != f.Entry && seenPreds[b] == expectedPreds[b] && !b.Sealed {
			f.sealBlock(b)
		}
		for idx := b.StartInsn; idx < b.EndInsn; idx++ {
			ins := insns[idx]
			f.lowerInsn(b, idx, ins)
		}
		for _, succ := range b.Succs {
			seenPreds[succ]++
			if succ != f.Entry && seenPreds[succ] == expectedPreds[succ] && !succ.Sealed {
				f.sealBlock(succ)
			}
		}
	}
	// Seal any remaining blocks (e.g. loop headers with back edges).
	for _, b := range f.Blocks {
		if !b.Sealed {
			f.sealBlock(b)
		}
	}

	return f
}

func (f *SSAFunc) newBlock(start, end int) *SSABlock {
	b := &SSABlock{
		ID:         len(f.Blocks),
		StartInsn:  start,
		EndInsn:    end,
		currentDef: make(map[uint32]*SSAValue),
		incomplete: make(map[uint32]*SSAValue),
	}
	f.Blocks = append(f.Blocks, b)
	return b
}

func (f *SSAFunc) addEdge(from, to *SSABlock) {
	from.Succs = append(from.Succs, to)
	to.Preds = append(to.Preds, from)
}

func (f *SSAFunc) newValue(op SSAOp, b *SSABlock, reg uint32, insnIdx int, byteOp Opcode, args ...*SSAValue) *SSAValue {
	f.nextID++
	v := &SSAValue{
		ID:      f.nextID,
		Op:      op,
		Block:   b,
		Reg:     reg,
		InsnIdx: insnIdx,
		ByteOp:  byteOp,
		Args:    append([]*SSAValue(nil), args...),
	}
	for _, a := range v.Args {
		if a != nil {
			a.Users = append(a.Users, v)
		}
	}
	if op == SSAPhi {
		b.Phis = append(b.Phis, v)
	} else {
		b.Values = append(b.Values, v)
	}
	return v
}

func (f *SSAFunc) writeVariable(reg uint32, b *SSABlock, val *SSAValue) {
	b.currentDef[reg] = val
}

func (f *SSAFunc) readVariable(reg uint32, b *SSABlock) *SSAValue {
	if v, ok := b.currentDef[reg]; ok {
		return v
	}
	return f.readVariableRecursive(reg, b)
}

func (f *SSAFunc) readVariableRecursive(reg uint32, b *SSABlock) *SSAValue {
	var val *SSAValue
	if !b.Sealed {
		val = f.newValue(SSAPhi, b, reg, -1, OpNOP)
		b.incomplete[reg] = val
	} else if len(b.Preds) == 0 {
		val = f.newValue(SSAParam, b, reg, -1, OpNOP)
	} else if len(b.Preds) == 1 {
		val = f.readVariable(reg, b.Preds[0])
	} else {
		val = f.newValue(SSAPhi, b, reg, -1, OpNOP)
		f.writeVariable(reg, b, val)
		val = f.addPhiOperands(reg, val)
	}
	f.writeVariable(reg, b, val)
	return val
}

func (f *SSAFunc) addPhiOperands(reg uint32, phi *SSAValue) *SSAValue {
	for _, pred := range phi.Block.Preds {
		arg := f.readVariable(reg, pred)
		phi.Args = append(phi.Args, arg)
		arg.Users = append(arg.Users, phi)
	}
	return f.tryRemoveTrivialPhi(phi)
}

func (f *SSAFunc) tryRemoveTrivialPhi(phi *SSAValue) *SSAValue {
	var same *SSAValue
	for _, op := range phi.Args {
		if op == same || op == phi {
			continue
		}
		if same != nil {
			return phi
		}
		same = op
	}
	if same == nil {
		same = f.newValue(SSAConstNil, phi.Block, phi.Reg, -1, OpLOADNIL)
	}
	users := append([]*SSAValue(nil), phi.Users...)
	f.replaceBy(phi, same)
	phi.Removed = true
	for _, u := range users {
		if u.Op == SSAPhi && !u.Removed {
			f.tryRemoveTrivialPhi(u)
		}
	}
	return same
}

func (f *SSAFunc) replaceBy(oldVal, newVal *SSAValue) {
	for _, u := range oldVal.Users {
		for i, a := range u.Args {
			if a == oldVal {
				u.Args[i] = newVal
				newVal.Users = append(newVal.Users, u)
			}
		}
	}
	for _, b := range f.Blocks {
		for r, v := range b.currentDef {
			if v == oldVal {
				b.currentDef[r] = newVal
			}
		}
	}
}

func (f *SSAFunc) sealBlock(b *SSABlock) {
	if b.Sealed {
		return
	}
	for reg, phi := range b.incomplete {
		f.addPhiOperands(reg, phi)
	}
	b.incomplete = nil
	b.Sealed = true
}

func (f *SSAFunc) lowerInsn(b *SSABlock, idx int, ins Instruction) {
	switch ins.Op {
	case OpNOP, OpJMP, OpJMPUW, OpENTER, OpDEBUG:
		return
	case OpJMPIF, OpJMPNOT, OpJMPNIL:
		_ = f.readVariable(ins.A, b)
		return
	case OpMOVE:
		src := f.readVariable(uint32(ins.B), b)
		f.Moves = append(f.Moves, ssaMove{Block: b, InsnIdx: idx, Src: src})
		f.writeVariable(ins.A, b, src)
	case OpLOADI__1, OpLOADI_0, OpLOADI_1, OpLOADI_2, OpLOADI_3, OpLOADI_4, OpLOADI_5, OpLOADI_6, OpLOADI_7:
		imm := int64(ins.Op) - int64(OpLOADI_0)
		v := f.newValue(SSAConstInt, b, ins.A, idx, ins.Op)
		v.HasInt, v.IntVal = true, imm
		f.writeVariable(ins.A, b, v)
	case OpLOADI8:
		v := f.newValue(SSAConstInt, b, ins.A, idx, ins.Op)
		v.HasInt, v.IntVal = true, int64(ins.B)
		f.writeVariable(ins.A, b, v)
	case OpLOADINEG:
		v := f.newValue(SSAConstInt, b, ins.A, idx, ins.Op)
		v.HasInt, v.IntVal = true, -int64(ins.B)
		f.writeVariable(ins.A, b, v)
	case OpLOADI16:
		v := f.newValue(SSAConstInt, b, ins.A, idx, ins.Op)
		v.HasInt, v.IntVal = true, int64(int16(ins.B))
		f.writeVariable(ins.A, b, v)
	case OpLOADI32:
		v := f.newValue(SSAConstInt, b, ins.A, idx, ins.Op)
		v.HasInt, v.IntVal = true, int64(int32(uint32(ins.B)<<16|uint32(ins.C)))
		f.writeVariable(ins.A, b, v)
	case OpLOADTRUE:
		v := f.newValue(SSAConstBool, b, ins.A, idx, ins.Op)
		v.HasBool, v.BoolVal = true, true
		f.writeVariable(ins.A, b, v)
	case OpLOADFALSE:
		v := f.newValue(SSAConstBool, b, ins.A, idx, ins.Op)
		v.HasBool, v.BoolVal = true, false
		f.writeVariable(ins.A, b, v)
	case OpLOADNIL:
		v := f.newValue(SSAConstNil, b, ins.A, idx, ins.Op)
		f.writeVariable(ins.A, b, v)
	case OpADD, OpSUB, OpMUL, OpDIV, OpEQ, OpLT, OpLE, OpGT, OpGE:
		lhs := f.readVariable(ins.A, b)
		rhs := f.readVariable(ins.A+1, b)
		v := f.newValue(SSAInsn, b, ins.A, idx, ins.Op, lhs, rhs)
		if lhs.HasInt && rhs.HasInt {
			switch ins.Op {
			case OpADD:
				v.HasInt, v.IntVal = true, lhs.IntVal+rhs.IntVal
			case OpSUB:
				v.HasInt, v.IntVal = true, lhs.IntVal-rhs.IntVal
			case OpMUL:
				v.HasInt, v.IntVal = true, lhs.IntVal*rhs.IntVal
			case OpEQ:
				v.HasBool, v.BoolVal = true, lhs.IntVal == rhs.IntVal
			case OpLT:
				v.HasBool, v.BoolVal = true, lhs.IntVal < rhs.IntVal
			case OpLE:
				v.HasBool, v.BoolVal = true, lhs.IntVal <= rhs.IntVal
			case OpGT:
				v.HasBool, v.BoolVal = true, lhs.IntVal > rhs.IntVal
			case OpGE:
				v.HasBool, v.BoolVal = true, lhs.IntVal >= rhs.IntVal
			}
		}
		f.writeVariable(ins.A, b, v)
	case OpADDI, OpSUBI:
		lhs := f.readVariable(ins.A, b)
		v := f.newValue(SSAInsn, b, ins.A, idx, ins.Op, lhs)
		if lhs.HasInt {
			if ins.Op == OpADDI {
				v.HasInt, v.IntVal = true, lhs.IntVal+int64(ins.B)
			} else {
				v.HasInt, v.IntVal = true, lhs.IntVal-int64(ins.B)
			}
		}
		f.writeVariable(ins.A, b, v)
	case OpRETURN, OpRETURN_BLK, OpBREAK, OpRAISEIF:
		_ = f.readVariable(ins.A, b)
	default:
		if insWritesRegA(ins.Op) {
			v := f.newValue(SSAInsn, b, ins.A, idx, ins.Op)
			f.writeVariable(ins.A, b, v)
		}
	}
}

// ARYCAT (a new Array when R[a] is nil), ARYSPLAT and HASHCAT (AotKwSrc
// may put R[a+1] itself in R[a]) replace R[a]: a MOVE from it after them
// must not see the value before (a LOADNIL forwarded made [*a] nil).
func insWritesRegA(op Opcode) bool {
	switch op {
	case OpNOP, OpJMP, OpJMPIF, OpJMPNOT, OpJMPNIL, OpJMPUW,
		OpRETURN, OpRETURN_BLK, OpRETSELF, OpRETNIL, OpRETTRUE, OpRETFALSE,
		OpBREAK, OpRAISEIF, OpSTOP, OpENTER, OpDEBUG, OpERR,
		OpSETGV, OpSETSV, OpSETIV, OpSETCV, OpSETCONST, OpSETMCNST, OpSETUPVAR,
		OpSETIDX, OpARYPUSH, OpHASHADD,
		OpDEF, OpTDEF, OpSDEF, OpALIAS, OpUNDEF, OpCLASS, OpMODULE, OpEXEC, OpMETHOD:
		return false
	default:
		return true
	}
}

// OptimizeUnitSSA builds Braun SSA for u and performs safe, semantics-preserving
// optimizations (copy propagation of OpMOVE chains and constant-load forwarding)
// in u.Instructions. Returns the number of instructions simplified.
func OptimizeUnitSSA(u *IRepUnit) int {
	if u == nil || len(u.Instructions) == 0 || len(u.Catch) > 0 || len(u.VMBytecode) > 0 || u.reflectiveEval {
		return 0
	}
	for _, ins := range u.Instructions {
		switch ins.Op {
		case OpGETUPVAR, OpSETUPVAR, OpLAMBDA, OpBLOCK, OpMETHOD:
			// Closures / upvars may alias frames: skip rewriting.
			return 0
		}
	}

	f := BuildSSA(u)
	changed := 0
	for _, mv := range f.Moves {
		if mv.InsnIdx < 0 || mv.InsnIdx >= len(u.Instructions) {
			continue
		}
		ins := &u.Instructions[mv.InsnIdx]
		if ins.Op != OpMOVE {
			continue
		}
		root := mv.Src
		if root == nil {
			continue
		}
		// Forward immediate constants through OpMOVE.
		if root.Op == SSAConstInt && root.HasInt {
			if rewriteToLoadI(ins, root.IntVal) {
				changed++
				continue
			}
		}
		if root.Op == SSAConstBool && root.HasBool {
			if root.BoolVal {
				ins.Op, ins.B, ins.C = OpLOADTRUE, 0, 0
			} else {
				ins.Op, ins.B, ins.C = OpLOADFALSE, 0, 0
			}
			changed++
			continue
		}
		if root.Op == SSAConstNil {
			ins.Op, ins.B, ins.C = OpLOADNIL, 0, 0
			changed++
			continue
		}
		// Self-move elimination.
		if uint32(ins.B) == ins.A {
			ins.Op = OpNOP
			changed++
		}
	}
	return changed
}

func rewriteToLoadI(ins *Instruction, imm int64) bool {
	switch {
	case imm >= -1 && imm <= 7:
		ins.Op = Opcode(int(OpLOADI_0) + int(imm))
		ins.B, ins.C = 0, 0
		return true
	case imm >= 0 && imm <= 255:
		ins.Op = OpLOADI8
		ins.B, ins.C = uint16(imm), 0
		return true
	case imm < 0 && imm >= -255:
		ins.Op = OpLOADINEG
		ins.B, ins.C = uint16(-imm), 0
		return true
	case imm >= -32768 && imm <= 32767:
		ins.Op = OpLOADI16
		ins.B, ins.C = uint16(int16(imm)), 0
		return true
	}
	return false
}

func (f *SSAFunc) String() string {
	return fmt.Sprintf("SSAFunc(%s, blocks=%d, values=%d)", f.Unit.Name, len(f.Blocks), f.nextID)
}

func (g *CodeGen) optimizeUnitsSSA() {
	for u := range g.info {
		OptimizeUnitSSA(u)
	}
}

// FoldTypedConstantsSSA folds constant integer arithmetic and comparisons in
// a TypedPlan's IRepUnit (safe because TypedPlan guards AotIntCanRun at entry).
// Returns the number of instructions folded.
func FoldTypedConstantsSSA(u *IRepUnit) int {
	if u == nil || len(u.Instructions) == 0 || len(u.Catch) > 0 || len(u.VMBytecode) > 0 || u.reflectiveEval {
		return 0
	}
	f := BuildSSA(u)
	changed := 0
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			if v.Op != SSAInsn || v.InsnIdx < 0 || v.InsnIdx >= len(u.Instructions) {
				continue
			}
			ins := &u.Instructions[v.InsnIdx]
			if v.HasInt {
				switch ins.Op {
				case OpADD, OpSUB, OpMUL, OpADDI, OpSUBI:
					if rewriteToLoadI(ins, v.IntVal) {
						changed++
					}
				}
			} else if v.HasBool {
				switch ins.Op {
				case OpEQ, OpLT, OpLE, OpGT, OpGE:
					if v.BoolVal {
						ins.Op, ins.B, ins.C = OpLOADTRUE, 0, 0
					} else {
						ins.Op, ins.B, ins.C = OpLOADFALSE, 0, 0
					}
					changed++
				}
			}
		}
	}
	return changed
}
