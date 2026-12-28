package compiler

import (
	"fmt"

	"github.com/oruby/oruby"
)

// oruby's rewrite of a source file (prism.go) puts calls of small helpers in
// it, ::Kernel.__oruby_*. The pure runtime's compiled code calls their Go
// functions directly (AotRelit, ...): no Kernel lookup, no method dispatch.

const literalFreeze = "__oruby_literal_freeze"

// directHelpers are the helpers with one argument that are called directly.
var directHelpers = map[string]bool{
	"__oruby_relit": true, "__oruby_ary_of": true, "__oruby_masgn_ary": true, "__oruby_kwsplat": true, literalFreeze: true,
}

// directHelper is the name of the helper ins calls directly, or "".
func (u *IRepUnit) directHelper(ins Instruction) string {
	if ins.Op != OpSEND || ins.C != 1 || int(ins.B) >= len(u.Syms) || !directHelpers[u.Syms[ins.B]] {
		return ""
	}
	return u.Syms[ins.B]
}

// lowerHelpers removes what a directly called helper does not need: the
// load of ::Kernel into its receiver, and the block of "lit".freeze (the
// call of a redefined String#freeze, which AotLitFreeze makes itself), and
// with it the variables' environment, if no other block needs one.
func lowerHelpers(u *IRepUnit) {
	insns := u.Instructions
	for i := 0; i+2 < len(insns); i++ {
		get := insns[i+1]
		if insns[i].Op != OpOCLASS || get.Op != OpGETMCNST || get.A != insns[i].A || int(get.B) >= len(u.Syms) || u.Syms[get.B] != "Kernel" {
			continue
		}
		// the arguments are computed above the receiver: the next
		// instruction on its register is its call
		j := i + 2
		for j < len(insns) && (insns[j].A != get.A || insns[j].IsJump() || insns[j].Op == OpNOP) {
			j++
		}
		if j == len(insns) {
			continue
		}
		send := insns[j]
		if send.Op == OpSENDB && send.C == 1 && int(send.B) < len(u.Syms) && u.Syms[send.B] == literalFreeze {
			if blk := insns[j-1]; blk.Op != OpBLOCK || blk.A != send.A+2 {
				continue
			}
			insns[j-1].Op = OpNOP
			insns[j].Op = OpSEND
		} else if u.directHelper(send) == "" || u.directHelper(send) == literalFreeze {
			continue
		}
		insns[i].Op, insns[i+1].Op = OpNOP, OpLOADNIL // the register stays defined
	}
}

// emitDirectHelper emits the call of helper name at idx.
func (e *unitEmitter) emitDirectHelper(idx int, ins Instruction, name string) {
	a := ins.A
	ic := func() string {
		n := e.g.icCount
		e.g.icCount++
		return fmt.Sprintf("&_ic_%d", n)
	}
	switch name {
	case "__oruby_relit":
		e.w("\tr[%d] = mrb.AotRelit(r[%d], %s)\n", a, a+1, ic())
		return
	case "__oruby_ary_of", "__oruby_masgn_ary":
		e.w("\tr[%d], err = mrb.AotAryOf(r[%d])\n", a, a+1)
	case "__oruby_kwsplat":
		e.w("\tr[%d], err = mrb.AotKwsplat(r[%d])\n", a, a+1)
	case literalFreeze:
		e.w("\tr[%d], err = mrb.AotLitFreeze(self, r[%d])\n", a, a+1)
	}
	e.w("\t%s\n", e.errChk(idx))
}

// foldLiteralFreeze recognizes "lit".freeze, STRING (and its chilled marker)
// then the call of __oruby_literal_freeze: with the builtin String#freeze it
// is the state's one frozen String for the literal, no copy made.
func (e *unitEmitter) foldLiteralFreeze(idx int, ins Instruction, proto string) bool {
	if !e.g.pure() {
		return false
	}
	insns := e.u.Instructions
	skip := []int{}
	j := idx + 1
	for ; j < len(insns) && !e.targets[insns[j].Offset]; j++ {
		in := insns[j]
		if in.Op != OpNOP && !(in.Op == OpDEBUG && in.A == ins.A && in.B == oruby.AotChilledLiteralTag && in.C <= 1) {
			break
		}
		skip = append(skip, j)
	}
	if j >= len(insns) || e.targets[insns[j].Offset] || insns[j].A+1 != ins.A || e.u.directHelper(insns[j]) != literalFreeze {
		return false
	}
	if e.skipIns == nil {
		e.skipIns = map[int]bool{}
	}
	for _, k := range append(skip, j) {
		e.skipIns[k] = true
	}
	e.w("\tr[%d], err = mrb.AotFrozenLiteral(self, %s)\n\t%s\n", insns[j].A, proto, e.errChk(j))
	return true
}
