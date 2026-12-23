package compiler

import (
	"strings"
	"testing"

	"github.com/oruby/oruby"
)

func TestSSABraunDiamondAndLoopPhis(t *testing.T) {
	// Diamond CFG:
	//   R1 = 1
	//   if R2 -> then (R1 = 2) else (R1 = 3)
	//   return R1
	u := &IRepUnit{
		Name:    "diamond",
		NLocals: 2,
		NRegs:   4,
		Instructions: []Instruction{
			{Offset: 0, Op: OpLOADI_1, A: 1, Next: 2},
			{Offset: 2, Op: OpJMPIF, A: 2, Target: 10, Next: 6},
			{Offset: 6, Op: OpLOADI_3, A: 1, Next: 8},
			{Offset: 8, Op: OpJMP, Target: 12, Next: 10},
			{Offset: 10, Op: OpLOADI_2, A: 1, Next: 12},
			{Offset: 12, Op: OpRETURN, A: 1, Next: 14},
		},
	}

	f := BuildSSA(u)
	if len(f.Blocks) != 4 {
		t.Fatalf("expected 4 basic blocks for diamond, got %d", len(f.Blocks))
	}
	merge := f.Blocks[3]
	if len(merge.Phis) == 0 {
		t.Fatalf("expected phi at merge block for R1")
	}
	if merge.Phis[0].Reg != 1 || len(merge.Phis[0].Args) != 2 {
		t.Fatalf("unexpected phi: reg=%d args=%d", merge.Phis[0].Reg, len(merge.Phis[0].Args))
	}

	// Trivial phi case: both branches assign R1 = R3 (same value) -> phi removed
	uTrivial := &IRepUnit{
		Name:    "trivial",
		NLocals: 3,
		NRegs:   4,
		Instructions: []Instruction{
			{Offset: 0, Op: OpJMPIF, A: 2, Target: 8, Next: 4},
			{Offset: 4, Op: OpMOVE, A: 1, B: 3, Next: 6},
			{Offset: 6, Op: OpJMP, Target: 10, Next: 8},
			{Offset: 8, Op: OpMOVE, A: 1, B: 3, Next: 10},
			{Offset: 10, Op: OpRETURN, A: 1, Next: 12},
		},
	}
	fTrivial := BuildSSA(uTrivial)
	for _, phi := range fTrivial.Blocks[3].Phis {
		if !phi.Removed {
			t.Fatalf("expected trivial phi to be removed")
		}
	}
}

func TestSSAOptimizeCopyForwarding(t *testing.T) {
	u := &IRepUnit{
		Name:    "const_forward",
		NLocals: 2,
		NRegs:   4,
		Instructions: []Instruction{
			{Offset: 0, Op: OpLOADI8, A: 1, B: 42, Next: 3},
			{Offset: 3, Op: OpMOVE, A: 2, B: 1, Next: 6},
			{Offset: 6, Op: OpMOVE, A: 3, B: 2, Next: 9},
			{Offset: 9, Op: OpRETURN, A: 3, Next: 11},
		},
	}

	n := OptimizeUnitSSA(u)
	if n != 2 {
		t.Fatalf("OptimizeUnitSSA simplified %d insns, want 2", n)
	}
	if u.Instructions[1].Op != OpLOADI8 || u.Instructions[1].B != 42 {
		t.Fatalf("expected R2 = LOADI8 42, got %v", u.Instructions[1])
	}
	if u.Instructions[2].Op != OpLOADI8 || u.Instructions[2].B != 42 {
		t.Fatalf("expected R3 = LOADI8 42, got %v", u.Instructions[2])
	}
}

func TestSSAWithAOTCodegen(t *testing.T) {
	src := `
def ssa_calc(n)
  x = 10
  y = x
  z = y
  i = 0
  sum = z
  while i < n
    sum += 1
    i += 1
  end
  sum
end
ssa_calc(5)
`
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	c := New(Options{PackageName: "main"})
	goSrc, err := c.CompileRuby(mrb, src)
	if err != nil {
		t.Fatalf("CompileRuby failed: %v", err)
	}
	if !strings.Contains(goSrc, "ssa_calc") {
		t.Fatalf("expected ssa_calc in generated Go code")
	}
}

func TestSSAFoldTypedConstants(t *testing.T) {
	u := &IRepUnit{
		Name:    "fold_const",
		NLocals: 2,
		NRegs:   6,
		Instructions: []Instruction{
			{Offset: 0, Op: OpLOADI8, A: 1, B: 10, Next: 3},
			{Offset: 3, Op: OpLOADI8, A: 2, B: 20, Next: 6},
			{Offset: 6, Op: OpLOADI_2, A: 3, Next: 8},
			{Offset: 8, Op: OpMUL, A: 2, Next: 10},  // R2 = 20 * 2 = 40
			{Offset: 10, Op: OpADD, A: 1, Next: 12}, // R1 = 10 + 40 = 50
			{Offset: 12, Op: OpRETURN, A: 1, Next: 14},
		},
	}
	n := FoldTypedConstantsSSA(u)
	if n != 2 {
		t.Fatalf("FoldTypedConstantsSSA folded %d insns, want 2", n)
	}
	if u.Instructions[3].Op != OpLOADI8 || u.Instructions[3].B != 40 {
		t.Fatalf("expected R2 = LOADI8 40, got %v", u.Instructions[3])
	}
	if u.Instructions[4].Op != OpLOADI8 || u.Instructions[4].B != 50 {
		t.Fatalf("expected R1 = LOADI8 50, got %v", u.Instructions[4])
	}
}

func TestInheritedCalleeAndNilPTypedAOT(t *testing.T) {
	src := `
module Helpers
  def helper(x) = x + 1
end
class Base
  include Helpers
end
class A < Base; end
class B < A; end
class C < B
  def run(n)
    i = 0
    s = 0
    while i < n
      s = helper(s)
      s += 1 if nil?
      i += 1
    end
    s
  end
end
C.new.run(10)
`
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	c := New(Options{PackageName: "main"})
	goSrc, err := c.CompileRuby(mrb, src)
	if err != nil {
		t.Fatalf("CompileRuby failed: %v", err)
	}
	if !strings.Contains(goSrc, "_typed(") || len(c.TypedMethods) < 2 {
		t.Fatalf("expected typed functions for helper and run, got TypedMethods=%v", c.TypedMethods)
	}
}

// TestSSAKeepsMovesAfterAryCat: ARYCAT, ARYSPLAT and HASHCAT replace R[a],
// so a MOVE from it after them is not the LOADNIL before ([*a] was nil).
func TestSSAKeepsMovesAfterAryCat(t *testing.T) {
	for _, op := range []Opcode{OpARYCAT, OpARYSPLAT, OpHASHCAT} {
		u := &IRepUnit{
			Name: "cat", NLocals: 3, NRegs: 5,
			Instructions: []Instruction{
				{Offset: 0, Op: OpLOADNIL, A: 3, Next: 2},
				{Offset: 2, Op: OpMOVE, A: 4, B: 1, Next: 5},
				{Offset: 5, Op: op, A: 3, Next: 7},
				{Offset: 7, Op: OpMOVE, A: 2, B: 3, Next: 10},
				{Offset: 10, Op: OpRETURN, A: 2, Next: 12},
			},
		}
		OptimizeUnitSSA(u)
		if in := u.Instructions[3]; in.Op != OpMOVE || in.B != 3 {
			t.Fatalf("%v: the MOVE after it became %v", op, in)
		}
	}
}
