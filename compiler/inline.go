package compiler

// Block inlining for the typed pipeline.
//
// The typed analysis (types.go) is straight-line register code: it has no
// blocks. A call such as `n.times { |i| a << i * i }` is BLOCK + SENDB with the
// body in a child irep that reaches the method's locals through GETUPVAR. Here
// a method whose every block is a call of a core iterator with a block the
// typed code can run (times, upto, downto, Array#each) is rewritten, for the
// typed analysis only, into the loop the iterator is: the body's registers move
// into a fresh range of the method's, GETUPVAR/SETUPVAR of level 0 become MOVEs
// to the method's own registers, and the iterator becomes a counter loop. The
// generic code for the method is untouched, and the typed function keeps its
// entry guards (the iterator must still be the core method, see the guards
// returned) and its bail-out to the generic code.

// OpHGETDEF is a synthetic instruction of the typed analysis only (it never
// reaches generic code): `h[k] || literal` read as one step: the value of key
// k (in A+1) of the Hash in A, or the Integer literal in B when k is missing.
const OpHGETDEF Opcode = 250

// foldHashDefaults rewrites GETIDX; JMPIF; LOADI literal into OpHGETDEF and two
// NOPs (the instruction count, and so every jump, stays as it is) when nothing
// else jumps into the pair. Reports whether it changed anything.
func foldHashDefaults(u *IRepUnit) bool {
	ins := u.Instructions
	targets := map[int]bool{}
	for _, in := range ins {
		if in.IsJump() {
			targets[in.Target] = true
		}
	}
	changed := false
	for i := 0; i+3 < len(ins); i++ {
		g, j, l := ins[i], ins[i+1], ins[i+2]
		if g.Op != OpGETIDX || j.Op != OpJMPIF || j.A != g.A || l.A != g.A || j.Target != ins[i+3].Offset {
			continue
		}
		if targets[j.Offset] || targets[l.Offset] {
			continue
		}
		var lit int
		switch l.Op {
		case OpLOADI_0, OpLOADI_1, OpLOADI_2, OpLOADI_3, OpLOADI_4, OpLOADI_5, OpLOADI_6, OpLOADI_7:
			lit = int(l.Op - OpLOADI_0)
		case OpLOADI8:
			lit = int(l.B)
		case OpLOADINEG:
			lit = -int(l.B)
		case OpLOADI__1:
			lit = -1
		case OpLOADI16:
			lit = int(int16(l.B))
		default:
			continue
		}
		ins[i].Op = OpHGETDEF
		ins[i].B = uint16(int16(lit))
		ins[i+1].Op, ins[i+1].A, ins[i+1].Target = OpNOP, 0, -1
		ins[i+2].Op, ins[i+2].A = OpNOP, 0
		changed = true
	}
	return changed
}

// inlineIterators are the iterator calls that become loops: name -> the number
// of arguments before the block.
var inlineIterators = map[string]int{"times": 0, "each": 0, "upto": 1, "downto": 1, "map": 0, "collect": 0, "select": 0, "each_with_index": 0, "inject": 1}

// inlineIteratorGuard is the AotCoreID a typed function checks at entry for
// each inlined iterator.
var inlineIteratorGuard = map[string]string{
	"times":           "oruby.AotCoreIntTimes",
	"upto":            "oruby.AotCoreIntUpto",
	"downto":          "oruby.AotCoreIntDownto",
	"each":            "oruby.AotCoreAryEach",
	"map":             "oruby.AotCoreAryMap",
	"collect":         "oruby.AotCoreAryCollect",
	"select":          "oruby.AotCoreArySelect",
	"range":           "oruby.AotCoreRangeEach",
	"each_with_index": "oruby.AotCoreAryEachWithIndex",
	"inject":          "oruby.AotCoreAryInject",
}

// deadAfter reports whether register reg is certainly overwritten, not read, by
// the instruction at k (the one after a statement whose value is not used).
func deadAfter(insns []Instruction, k int, reg uint32) bool {
	if k >= len(insns) {
		return false
	}
	n := insns[k]
	switch n.Op {
	case OpLOADI_0, OpLOADI_1, OpLOADI_2, OpLOADI_3, OpLOADI_4, OpLOADI_5, OpLOADI_6, OpLOADI_7,
		OpLOADI8, OpLOADINEG, OpLOADI__1, OpLOADI16, OpLOADI32, OpLOADL, OpLOADTRUE, OpLOADFALSE,
		OpLOADSYM, OpSTRING, OpGETIV, OpGETCONST, OpGETUPVAR:
		return n.A == reg
	case OpMOVE:
		return n.A == reg && uint32(n.B) != reg
	case OpARRAY:
		return n.A == reg && n.B == 0
	case OpRETURN:
		return n.A != reg
	}
	return false
}

// blockBodyOps are the instructions a block body may contain: the ones the
// typed analysis understands, whose registers renumber by the rules in
// mapBlockIns. Anything else (a nested block, break, a call the typed code does
// not know) keeps the method on the generic path.
var blockBodyOps = map[Opcode]bool{
	OpNOP: true, OpMOVE: true, OpLOADL: true, OpLOADTRUE: true, OpLOADFALSE: true,
	OpLOADI8: true, OpLOADINEG: true, OpLOADI__1: true, OpLOADI16: true, OpLOADI32: true,
	OpLOADI_0: true, OpLOADI_1: true, OpLOADI_2: true, OpLOADI_3: true,
	OpLOADI_4: true, OpLOADI_5: true, OpLOADI_6: true, OpLOADI_7: true,
	OpGETCONST: true, OpGETIV: true, OpSETIV: true,
	OpGETIDX: true, OpGETIDX0: true, OpSETIDX: true,
	OpADD: true, OpSUB: true, OpMUL: true, OpDIV: true,
	OpADDI: true, OpADDILV: true, OpSUBI: true, OpSUBILV: true,
	OpEQ: true, OpLT: true, OpLE: true, OpGT: true, OpGE: true,
	OpJMP: true, OpJMPIF: true, OpJMPNOT: true,
	OpSEND: true, OpSEND0: true, OpSSEND: true, OpSSEND0: true,
	OpARRAY: true, OpARRAY2: true,
	OpSTRING: true, OpSTRCAT: true, OpDEBUG: true, OpLOADSYM: true, OpHASH: true,
	OpGETUPVAR: true, OpSETUPVAR: true, OpRETURN: true, OpENTER: true,
}

// inlineBlocks returns u with its blocks inlined, and the core-method guards
// that inlining relies on; nil when u has no block or one that can not be.
func inlineBlocks(u *IRepUnit) (*IRepUnit, []string) {
	if len(u.Catch) > 0 {
		return nil, nil
	}
	b := &inliner{
		src:    u,
		out:    &IRepUnit{Index: u.Index, Name: u.Name, File: u.File, NLocals: u.NLocals, Flags: u.Flags, Locals: u.Locals, Children: u.Children},
		nregs:  u.NRegs,
		oldIdx: map[int]int{},
		guards: map[string]bool{},
	}
	b.out.Pool = append([]interface{}(nil), u.Pool...)
	b.out.Syms = append([]string(nil), u.Syms...)
	ok := b.run()
	if !ok {
		return nil, nil
	}
	if folded := foldHashDefaults(b.out); !b.inlined && !folded {
		return nil, nil
	}
	b.out.NRegs = b.nregs
	return b.out, sortedKeys(b.guards)
}

type inliner struct {
	src     *IRepUnit
	out     *IRepUnit
	nregs   int
	oldIdx  map[int]int // source instruction offset -> index of its first emitted instruction
	fixups  []int       // emitted jumps of the source whose Target is still a source offset
	guards  map[string]bool
	inlined bool
	// sawBreak: the block just inlined can leave its loop early, so the value of
	// the call (nil then, not the receiver) must not be used afterwards
	sawBreak bool
}

func (b *inliner) emit(ins Instruction) int {
	idx := len(b.out.Instructions)
	ins.Offset = idx
	ins.Next = idx + 1
	b.out.Instructions = append(b.out.Instructions, ins)
	return idx
}

func (b *inliner) sym(name string) uint16 {
	for i, s := range b.out.Syms {
		if s == name {
			return uint16(i)
		}
	}
	b.out.Syms = append(b.out.Syms, name)
	return uint16(len(b.out.Syms) - 1)
}

func (b *inliner) run() bool {
	insns := b.src.Instructions
	for i := 0; i < len(insns); i++ {
		ins := insns[i]
		switch ins.Op {
		case OpBLOCK:
			if i+1 >= len(insns) || insns[i+1].Op != OpSENDB {
				return false
			}
			send := insns[i+1]
			if int(send.B) >= len(b.src.Syms) {
				return false
			}
			name := b.src.Syms[send.B]
			nargs, known := inlineIterators[name]
			n := int(send.C & 0xf)
			if !known || n != nargs || (send.C>>4)&0xf != 0 || send.A+uint32(n)+1 != ins.A || int(ins.B) >= len(b.src.Children) {
				return false
			}
			b.oldIdx[ins.Offset] = len(b.out.Instructions)
			b.sawBreak = false
			if !b.inlineLoop(name, send.A, b.src.Children[ins.B], ins.Line) {
				return false
			}
			if b.sawBreak && !deadAfter(insns, i+2, send.A) {
				return false
			}
			b.oldIdx[send.Offset] = len(b.out.Instructions)
			b.guards[inlineIteratorGuard[name]] = true
			b.inlined = true
			i++ // the SENDB is part of the loop
		case OpRANGE_INC, OpRANGE_EXC:
			// (lo..hi).each { } whose Range value is not used again
			if i+2 < len(insns) && insns[i+1].Op == OpBLOCK && insns[i+2].Op == OpSENDB &&
				insns[i+2].A == ins.A && insns[i+1].A == ins.A+1 && insns[i+2].C == 0 &&
				int(insns[i+2].B) < len(b.src.Syms) && b.src.Syms[insns[i+2].B] == "each" &&
				int(insns[i+1].B) < len(b.src.Children) && deadAfter(insns, i+3, ins.A) {
				b.oldIdx[ins.Offset] = len(b.out.Instructions)
				name := "range_inc"
				if ins.Op == OpRANGE_EXC {
					name = "range_exc"
				}
				if !b.inlineLoop(name, ins.A, b.src.Children[insns[i+1].B], ins.Line) {
					return false
				}
				b.oldIdx[insns[i+1].Offset] = len(b.out.Instructions)
				b.oldIdx[insns[i+2].Offset] = len(b.out.Instructions)
				b.guards[inlineIteratorGuard["range"]] = true
				b.inlined = true
				i += 2
				continue
			}
			b.oldIdx[ins.Offset] = len(b.out.Instructions)
			b.emit(ins)
		case OpSENDB, OpLAMBDA, OpBLKPUSH, OpBREAK, OpRETURN_BLK:
			return false
		default:
			b.oldIdx[ins.Offset] = len(b.out.Instructions)
			idx := b.emit(ins)
			if ins.IsJump() {
				b.fixups = append(b.fixups, idx)
			}
		}
	}
	// the source's jumps still name source offsets
	for _, idx := range b.fixups {
		t, ok := b.oldIdx[b.out.Instructions[idx].Target]
		if !ok {
			return false
		}
		b.out.Instructions[idx].Target = t
	}
	return true
}

// inlineLoop emits the loop of iterator name over receiver register recv (its
// argument, if any, in recv+1) around the body of block.
func (b *inliner) inlineLoop(name string, recv uint32, block *IRepUnit, line int) bool {
	if len(block.Catch) > 0 || len(block.Instructions) == 0 {
		return false
	}
	// the block takes none or one plain argument
	enter := block.Instructions[0]
	if enter.Op != OpENTER {
		return false
	}
	w := enter.A
	params := int(w >> 18 & 0x1f)
	if w&^(uint32(0x1f)<<18) != 0 || params > 2 {
		return false
	}
	// each_with_index and inject take |a, b|; the other iterators at most one
	if twoArg := name == "each_with_index" || name == "inject"; (params == 2) != twoArg {
		return false
	}
	// a two-parameter block starts with a destructuring check that is dead when
	// both arguments are given: the body starts after it
	bodyFrom := 0
	if params == 2 {
		offToIdx := make(map[int]int, len(block.Instructions))
		for i, in := range block.Instructions {
			offToIdx[in.Offset] = i
		}
		bodyFrom = skipPrismTwoArgPreamble(block, 1, offToIdx)
		if bodyFrom == 1 {
			return false // the preamble was not the one expected
		}
	}
	for k := bodyFrom; k < len(block.Instructions); k++ {
		ins := block.Instructions[k]
		switch ins.Op {
		case OpRETNIL, OpBREAK:
			continue
		case OpLOADNIL:
			if k+1 < len(block.Instructions) && block.Instructions[k+1].Op == OpBREAK && block.Instructions[k+1].A == ins.A {
				continue
			}
			return false
		}
		if !blockBodyOps[ins.Op] {
			return false
		}
	}

	// registers: counter, scratch pairs for compares and element reads, then
	// the body's own range (its register j is base+j; j == 0 is self)
	c := uint32(b.nregs)
	s := c + 1 // size
	l := c + 2 // compare pair l, l+1
	e := c + 4 // element read pair e, e+1
	o := c + 6 // the Array map / select build
	base := int(c + 7)
	arrayLoop := name == "each" || name == "map" || name == "collect" || name == "select" || name == "each_with_index" || name == "inject"
	producing := name == "map" || name == "collect" || name == "select"
	accumulating := name == "inject"
	b.nregs = base + block.NRegs + 1

	at := func(op Opcode, a uint32, bb, cc uint16) Instruction {
		return Instruction{Op: op, A: a, B: bb, C: cc, Target: -1, Line: line}
	}
	jmp := func(op Opcode, a uint32) int {
		return b.emit(Instruction{Op: op, A: a, Target: -1, Line: line})
	}

	var loopHead int
	var exitJmp int
	switch name {
	case "times":
		b.emit(at(OpLOADI_0, c, 0, 0))
		loopHead = len(b.out.Instructions)
		b.emit(at(OpMOVE, l, uint16(c), 0))
		b.emit(at(OpMOVE, l+1, uint16(recv), 0))
		b.emit(at(OpLT, l, 0, 0))
		exitJmp = jmp(OpJMPNOT, l)
	case "upto", "downto":
		b.emit(at(OpMOVE, c, uint16(recv), 0))
		loopHead = len(b.out.Instructions)
		b.emit(at(OpMOVE, l, uint16(c), 0))
		b.emit(at(OpMOVE, l+1, uint16(recv+1), 0))
		if name == "upto" {
			b.emit(at(OpLE, l, 0, 0))
		} else {
			b.emit(at(OpGE, l, 0, 0))
		}
		exitJmp = jmp(OpJMPNOT, l)
	case "range_inc", "range_exc":
		b.emit(at(OpMOVE, c, uint16(recv), 0))
		loopHead = len(b.out.Instructions)
		b.emit(at(OpMOVE, l, uint16(c), 0))
		b.emit(at(OpMOVE, l+1, uint16(recv+1), 0))
		if name == "range_inc" {
			b.emit(at(OpLE, l, 0, 0))
		} else {
			b.emit(at(OpLT, l, 0, 0))
		}
		exitJmp = jmp(OpJMPNOT, l)
	case "each", "map", "collect", "select", "each_with_index", "inject":
		if producing {
			b.emit(at(OpARRAY, o, 0, 0))
		}
		if accumulating {
			b.emit(at(OpMOVE, o, uint16(recv+1), 0)) // the accumulator starts as inject's argument
		}
		b.emit(at(OpLOADI_0, c, 0, 0))
		loopHead = len(b.out.Instructions)
		b.emit(at(OpMOVE, s, uint16(recv), 0))
		b.emit(at(OpSEND0, s, b.sym("size"), 0))
		b.emit(at(OpMOVE, l, uint16(c), 0))
		b.emit(at(OpMOVE, l+1, uint16(s), 0))
		b.emit(at(OpLT, l, 0, 0))
		exitJmp = jmp(OpJMPNOT, l)
		b.emit(at(OpMOVE, e, uint16(recv), 0))
		b.emit(at(OpMOVE, e+1, uint16(c), 0))
		b.emit(at(OpGETIDX, e, 0, 0))
	}
	switch {
	case params == 1:
		src := c
		if arrayLoop {
			src = e
		}
		b.emit(at(OpMOVE, uint32(base+1), uint16(src), 0))
	case params == 2 && name == "each_with_index":
		b.emit(at(OpMOVE, uint32(base+1), uint16(e), 0))
		b.emit(at(OpMOVE, uint32(base+2), uint16(c), 0))
	case params == 2 && name == "inject":
		b.emit(at(OpMOVE, uint32(base+1), uint16(o), 0))
		b.emit(at(OpMOVE, uint32(base+2), uint16(e), 0))
	}

	// the body
	symOff := len(b.out.Syms)
	poolOff := len(b.out.Pool)
	b.out.Syms = append(b.out.Syms, block.Syms...)
	b.out.Pool = append(b.out.Pool, block.Pool...)
	reg := func(r uint32) uint32 {
		if r == 0 {
			return 0
		}
		return uint32(base) + r
	}
	local := map[int]int{} // block offset -> emitted index
	var bodyJumps, returns, breaks []int
	for k := bodyFrom; k < len(block.Instructions); k++ {
		ins := block.Instructions[k]
		local[ins.Offset] = len(b.out.Instructions)
		switch ins.Op {
		case OpENTER, OpNOP:
			continue
		case OpLOADNIL:
			continue // the value of a `break`, which is not used
		case OpRETNIL:
			// `next`: the block's value is nil, only these iterators ignore it
			if producing || accumulating {
				return false
			}
			returns = append(returns, jmp(OpJMP, 0))
		case OpBREAK:
			if producing || accumulating {
				return false
			}
			b.sawBreak = true
			breaks = append(breaks, jmp(OpJMP, 0))
		case OpGETUPVAR:
			if ins.C != 0 {
				return false
			}
			b.emit(at(OpMOVE, reg(ins.A), ins.B, 0))
		case OpSETUPVAR:
			if ins.C != 0 {
				return false
			}
			b.emit(at(OpMOVE, uint32(ins.B), uint16(reg(ins.A)), 0))
		case OpRETURN:
			switch name {
			case "map", "collect":
				// the block's value is the next element of the result
				b.emit(at(OpMOVE, l, uint16(o), 0))
				b.emit(at(OpMOVE, l+1, uint16(reg(ins.A)), 0))
				b.emit(at(OpSEND, l, b.sym("<<"), 1))
			case "inject":
				b.emit(at(OpMOVE, o, uint16(reg(ins.A)), 0))
			case "select":
				// the element joins the result when the block's value is true
				returns = append(returns, jmp(OpJMPNOT, reg(ins.A)))
				b.emit(at(OpMOVE, l, uint16(o), 0))
				b.emit(at(OpMOVE, l+1, uint16(e), 0))
				b.emit(at(OpSEND, l, b.sym("<<"), 1))
			}
			// otherwise the value of the block is not used
			returns = append(returns, jmp(OpJMP, 0))
		default:
			n := ins
			n.A = reg(ins.A)
			switch ins.Op {
			case OpMOVE, OpGETIDX0:
				n.B = uint16(reg(uint32(ins.B)))
			case OpARRAY2:
				n.B = uint16(reg(uint32(ins.B)))
			case OpSEND, OpSEND0, OpSSEND, OpSSEND0, OpGETCONST, OpGETIV, OpSETIV:
				n.B = ins.B + uint16(symOff)
			case OpLOADL, OpSTRING:
				n.B = ins.B + uint16(poolOff)
			case OpLOADSYM:
				n.B = ins.B + uint16(symOff)
			case OpJMP:
				n.A = 0
			}
			idx := b.emit(n)
			if ins.IsJump() {
				bodyJumps = append(bodyJumps, idx)
			}
		}
	}
	local[block.Instructions[len(block.Instructions)-1].Next] = len(b.out.Instructions)
	for _, idx := range bodyJumps {
		t, ok := local[b.out.Instructions[idx].Target]
		if !ok {
			return false
		}
		b.out.Instructions[idx].Target = t
	}

	// continue: step the counter, loop
	cont := len(b.out.Instructions)
	for _, idx := range returns {
		b.out.Instructions[idx].Target = cont
	}
	if name == "downto" {
		b.emit(at(OpSUBI, c, 1, 0))
	} else {
		b.emit(at(OpADDI, c, 1, 0))
	}
	back := jmp(OpJMP, 0)
	b.out.Instructions[back].Target = loopHead
	b.out.Instructions[exitJmp].Target = len(b.out.Instructions)
	for _, idx := range breaks {
		b.out.Instructions[idx].Target = len(b.out.Instructions)
	}
	if producing || accumulating {
		// the call's value is the Array built
		b.emit(at(OpMOVE, recv, uint16(o), 0))
	}
	if len(b.out.Instructions) == 0 {
		return false
	}
	return true
}
