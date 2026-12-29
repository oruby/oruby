package compiler

import (
	"bytes"
	"fmt"
	"go/scanner"
	"go/token"
	"sort"
	"strconv"
	"strings"
)

// Code for the pure runtime that Go's compiler optimizes better: tagged
// Integer operations, instance variables through self's object, and Ruby's
// registers as Go variables.

// intPair is an if statement's header for two registers that hold Fixnums:
// _x and _y compare as the Integers do.
func (g *CodeGen) intPair(a, b uint32) string {
	if g.pure() {
		return fmt.Sprintf("_x, _y := r[%d].AotTagged(), r[%d].AotTagged(); _x&_y&1 != 0 && !mrb.AotIntOpsRedefined()", a, b)
	}
	return fmt.Sprintf("_x, _y, _ok := aotCmpII(mrb, r[%d], r[%d]); _ok", a, b)
}

// maxOpenBytes is how much Go source a method may become with its fast paths
// in the open. Go's compiler hardly inlines into a function of more than 5000
// nodes: there each step of a fast path is a call, and one call that does
// them all is faster (and keeps more functions below that size).
const maxOpenBytes = 18000

// compact reports whether instruction idx gets one call instead of its fast
// path in the open: the unit is too big, or it is not likely to run often. A
// Rails application has tens of thousands of such places, and the code they
// would take costs more than the calls.
func (e *unitEmitter) compact(idx int) bool {
	if !e.g.pure() {
		return false
	}
	if e.g.compact {
		return true
	}
	if e.loops == nil {
		e.loops = openAt(e.u, e.inline)
	}
	return idx >= len(e.loops) || !e.loops[idx]
}

// maxLeafIns is how many instructions a method may have to count as small.
const maxLeafIns = 40

// openAt is for each instruction of u whether its fast path goes in the open:
// in a loop, in a block that is inlined (into a loop), and in a small method
// that calls none but operators, whose call is what its caller pays for.
func openAt(u *IRepUnit, inlined bool) []bool {
	open := make([]bool, len(u.Instructions))
	all := inlined || len(u.Instructions) <= maxLeafIns
	at := make(map[int]int, len(u.Instructions))
	for i, ins := range u.Instructions {
		at[int(ins.Offset)] = i
		switch ins.Op {
		case OpSEND, OpSEND0, OpSENDB, OpSSEND, OpSSEND0, OpSSENDB, OpSUPER, OpBLKCALL, OpBLOCK, OpLAMBDA, OpMETHOD, OpDEF, OpTDEF, OpSDEF, OpEXEC, OpCLASS, OpMODULE:
			all = all && inlined
		}
	}
	for i, ins := range u.Instructions {
		if all {
			open[i] = true
			continue
		}
		if !ins.IsJump() || ins.Target < 0 {
			continue
		}
		if t, ok := at[int(ins.Target)]; ok && t <= i {
			for k := t; k <= i; k++ {
				open[k] = true
			}
		}
	}
	return open
}

// emitPureUnit is emitUnit for the pure runtime: a unit that got too big is
// written again without the fast paths.
func (g *CodeGen) emitPureUnit(out *bytes.Buffer, unit *IRepUnit) error {
	var b bytes.Buffer
	ics := g.icCount
	if err := g.emitUnitCode(&b, unit); err != nil {
		return err
	}
	if b.Len() > maxOpenBytes {
		b.Reset()
		g.icCount = ics
		g.compact = true
		err := g.emitUnitCode(&b, unit)
		g.compact = false
		if err != nil {
			return err
		}
	}
	out.WriteString(pureLocals(b.String()))
	return nil
}

// floOp is the first step of fastAdd, fastSub, fastMul and fastDiv on pure:
// two Fixnums, or two Floats kept in the value itself.
func (g *CodeGen) floOp(op string) string {
	if !g.pure() {
		return ""
	}
	return "\tif v, ok := mrb.Aot" + op + "Num(a, b); ok {\n\t\treturn v\n\t}\n"
}

// selfObjMark is where a function looks self's object up for its instance
// variables, if it has any.
const selfObjMark = "\t//oruby:selfobj\n"

// maxLocalRegs is how many registers at most become variables: with more,
// Go's compiler takes long and spills them anyway.
const maxLocalRegs = 64

// pureLocals finishes the generated functions in src.
func pureLocals(src string) string {
	// each function's own mark: src may hold several (optional arguments)
	parts := strings.Split(src, selfObjMark)
	for i := 1; i < len(parts); i++ {
		if strings.Contains(parts[i], "_so.") {
			parts[i] = "\t_so := mrb.AotSelfObj(self)\n" + parts[i]
		}
	}
	return regsToLocals(strings.Join(parts, ""))
}

type srcTok struct {
	pos, end int
	tok      token.Token
	lit      string
}

// regsToLocals turns each `var r [N]oruby.Value` into one variable per
// register, where every use of r in its scope is r[constant]. Go keeps such
// variables in machine registers; an array's elements it never does. The
// collector does not read them either way (a frame's objects are in the
// arena).
func regsToLocals(src string) string {
	if !strings.Contains(src, "var r [") {
		return src
	}
	src = strings.ReplaceAll(src, "mrb.AotProtectRegs(_ai, r[:])", "mrb.AotProtectRegs(_ai, nil)")
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(src))
	var sc scanner.Scanner
	sc.Init(file, []byte(src), nil, 0)
	var toks []srcTok
	for {
		pos, tok, lit := sc.Scan()
		if tok == token.EOF {
			break
		}
		off := file.Offset(pos)
		if tok == token.SEMICOLON && lit == "\n" {
			continue
		}
		toks = append(toks, srcTok{off, off + max(len(lit), len(tok.String())), tok, lit})
	}
	type edit struct {
		pos, end int
		text     string
	}
	var edits []edit
	// frame is a block that declares r
	type frame struct {
		depth    int
		decl     [2]int // of the declaration's text; no array when zero
		uses     []edit
		regs     map[int]bool
		n        int
		declared bool // r is an array here, which may become variables
		ok       bool
	}
	stack := []*frame{{}}
	depth := 0
	closeFrame := func(f *frame) {
		if !f.declared || !f.ok || f.n > maxLocalRegs {
			return
		}
		var regs []int
		for r := range f.regs {
			regs = append(regs, r)
		}
		sort.Ints(regs)
		var names, blanks []string
		for _, r := range regs {
			names, blanks = append(names, "r_"+strconv.Itoa(r)), append(blanks, "_")
		}
		decl := ""
		if len(regs) > 0 {
			l := strings.Join(names, ", ")
			decl = "var " + l + " oruby.Value; " + strings.Join(blanks, ", ") + " = " + l
		}
		edits = append(append(edits, edit{f.decl[0], f.decl[1], decl}), f.uses...)
	}
	at := func(i int) srcTok {
		if i < len(toks) && i >= 0 {
			return toks[i]
		}
		return srcTok{}
	}
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		switch t.tok {
		case token.LBRACE:
			depth++
		case token.RBRACE:
			for len(stack) > 1 && stack[len(stack)-1].depth == depth {
				closeFrame(stack[len(stack)-1])
				stack = stack[:len(stack)-1]
			}
			depth--
		case token.IDENT:
			if t.lit != "r" || at(i-1).tok == token.PERIOD {
				continue
			}
			if at(i-1).tok == token.VAR && at(i+1).tok == token.LBRACK && at(i+2).tok == token.INT && at(i+3).tok == token.RBRACK &&
				at(i+4).lit == "oruby" && at(i+6).lit == "Value" {
				n, _ := strconv.Atoi(at(i + 2).lit)
				stack = append(stack, &frame{depth: depth, decl: [2]int{at(i - 1).pos, at(i + 6).end}, regs: map[int]bool{}, n: n, declared: true, ok: true})
				i += 6
				continue
			}
			if at(i+1).tok == token.DEFINE {
				stack = append(stack, &frame{depth: depth}) // r := env.R
				continue
			}
			f := stack[len(stack)-1]
			if at(i+1).tok != token.LBRACK || at(i+2).tok != token.INT || at(i+3).tok != token.RBRACK {
				f.ok = false
				continue
			}
			n, _ := strconv.Atoi(at(i + 2).lit)
			if f.regs != nil {
				f.regs[n] = true
			}
			f.uses = append(f.uses, edit{t.pos, at(i + 3).end, "r_" + strconv.Itoa(n)})
		}
	}
	if len(edits) == 0 {
		return src
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].pos < edits[j].pos })
	var b strings.Builder
	last := 0
	for _, e := range edits {
		b.WriteString(src[last:e.pos])
		b.WriteString(e.text)
		last = e.end
	}
	b.WriteString(src[last:])
	return b.String()
}

func isIdentByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// getIdxStart is the first step of fastGetIdx on pure.
func (g *CodeGen) getIdxStart() string {
	if !g.pure() {
		return ""
	}
	return "\tif v, ok := mrb.AotGetIdx(recv, key); ok {\n\t\tif mrb.HasExc() {\n\t\t\treturn mrb.NilValue(), mrb.AotErr()\n\t\t}\n\t\treturn v, nil\n\t}\n"
}

// getIdx is r[a] = recv[key]. On pure an element of an Array is read in the
// open, unless the key is a literal no Array takes.
func (e *unitEmitter) getIdx(idx int, a uint32, recv, key string) {
	call := fmt.Sprintf("r[%d], err = fastGetIdx(mrb, self, %s, %s)\n\t%s\n", a, recv, key, e.errChk(idx))
	if !e.g.pure() || e.compact(idx) || e.literalKey(idx, a+1) {
		e.w("\t%s", call)
		return
	}
	e.w("\tif _v, _ok := mrb.AotAry(%s).At(mrb, %s); _ok {\n\t\tr[%d] = _v\n\t} else {\n\t\t%s\t}\n", recv, key, a, call)
}

// literalKey reports whether instruction idx-1 puts a Symbol or String in r.
func (e *unitEmitter) literalKey(idx int, r uint32) bool {
	if idx == 0 || e.targets[e.u.Instructions[idx].Offset] {
		return false
	}
	p := e.u.Instructions[idx-1]
	return p.A == r && (p.Op == OpLOADSYM || p.Op == OpSTRING)
}
