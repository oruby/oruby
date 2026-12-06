package compiler

import (
	"fmt"
	"go/format"
	"slices"
	"strings"

	"github.com/oruby/oruby/pure"
)

// CompileSpecializedSnapshot compiles a Ruby method body into a frameless,
// type-specialized Go function SpecRun(mrb, self, args) (Value, bool) using
// warmed per-PC type feedback. Returning (_, false) side-exits to invokeIrep.
func CompileSpecializedSnapshot(pkg, owner string, mrb *pure.MrbState, body []byte, fb pure.MethodTypeFeedback) (code string, arity int, ok bool, err error) {
	image, err := pure.ReadIrep(mrb, body)
	if err != nil {
		return "", 0, false, err
	}
	ir := image.Irep
	if ir == nil || len(ir.Reps) != 0 || len(ir.Catch) != 0 {
		return "", 0, false, nil
	}
	var insns []pure.Insn
	for pc := 0; pc < len(ir.Iseq); {
		in := pure.Decode(ir.Iseq, pc)
		if in.Invalid {
			return "", 0, false, nil
		}
		insns = append(insns, in)
		pc = in.Next
	}
	if len(insns) < 2 || insns[0].Op != pure.OpENTER {
		return "", 0, false, nil
	}
	aspec := insns[0].A
	// Require fixed positional arity 0..3 with no opt/rest/post/kw/block.
	if aspec&^0x7c0001 != 0 {
		return "", 0, false, nil
	}
	arity = int((aspec >> 18) & 0x1f)
	if arity > 3 {
		return "", 0, false, nil
	}

	fbByPC := make(map[int]pure.SiteTypeFeedback, len(fb.Sites))
	for _, s := range fb.Sites {
		fbByPC[s.PC] = s
	}

	syms := make(map[string]int)
	var symList []string
	intern := func(name string) string {
		if idx, exists := syms[name]; exists {
			return fmt.Sprintf("sym_%d", idx)
		}
		idx := len(symList)
		syms[name] = idx
		symList = append(symList, name)
		return fmt.Sprintf("sym_%d", idx)
	}

	targets := make(map[int]bool)
	for _, ins := range insns {
		switch ins.Op {
		case pure.OpJMP, pure.OpJMPIF, pure.OpJMPNOT, pure.OpJMPNIL:
			targets[ins.Next+int(int16(ins.A))] = true
			if ins.Op != pure.OpJMP {
				targets[ins.Next+int(int16(ins.B))] = true
			}
		}
	}
	// Fix jump targets: for OpJMP target is Next+int16(A); for conditional jumps Next+int16(B).
	targets = make(map[int]bool)
	offsetToIdx := make(map[int]int, len(insns))
	for i, ins := range insns {
		offsetToIdx[ins.Addr] = i
	}
	for _, ins := range insns {
		switch ins.Op {
		case pure.OpJMP:
			targets[ins.Next+int(int16(ins.A))] = true
		case pure.OpJMPIF, pure.OpJMPNOT, pure.OpJMPNIL:
			targets[ins.Next+int(int16(ins.B))] = true
		}
	}

	ivcCount := 0
	cicCount := 0
	var b strings.Builder

	for idx, ins := range insns {
		if targets[ins.Addr] {
			fmt.Fprintf(&b, "L_%d:\n", idx)
		}
		if idx == 0 {
			continue // OpENTER already checked
		}
		a := ins.A
		switch ins.Op {
		case pure.OpNOP:
		case pure.OpMOVE:
			fmt.Fprintf(&b, "\tr[%d] = r[%d]\n", a, ins.B)
		case pure.OpLOADI_0, pure.OpLOADI_1, pure.OpLOADI_2, pure.OpLOADI_3,
			pure.OpLOADI_4, pure.OpLOADI_5, pure.OpLOADI_6, pure.OpLOADI_7, pure.OpLOADI__1:
			v := int64(ins.Op) - int64(pure.OpLOADI_0)
			if ins.Op == pure.OpLOADI__1 {
				v = -1
			}
			fmt.Fprintf(&b, "\tr[%d] = pure.IntValue(%d)\n", a, v)
		case pure.OpLOADI8:
			fmt.Fprintf(&b, "\tr[%d] = pure.IntValue(%d)\n", a, int64(ins.B))
		case pure.OpLOADINEG:
			fmt.Fprintf(&b, "\tr[%d] = pure.IntValue(%d)\n", a, -int64(ins.B))
		case pure.OpLOADI16:
			fmt.Fprintf(&b, "\tr[%d] = pure.IntValue(%d)\n", a, int64(int16(ins.B)))
		case pure.OpLOADI32:
			v := int64(int32(uint32(ins.B)<<16 | uint32(ins.C)))
			fmt.Fprintf(&b, "\tr[%d] = pure.IntValue(%d)\n", a, v)
		case pure.OpLOADL:
			if int(ins.B) >= len(ir.Pool) {
				return "", 0, false, nil
			}
			pv := ir.Pool[ins.B]
			switch pv.Type {
			case pure.PoolInt32, pure.PoolInt64:
				fmt.Fprintf(&b, "\tr[%d] = mrb.IntValue(%d)\n", a, pv.Int)
			case pure.PoolFloat:
				fmt.Fprintf(&b, "\tr[%d] = mrb.FloatValue(%g)\n", a, pv.Float)
			default:
				return "", 0, false, nil
			}
		case pure.OpLOADNIL:
			fmt.Fprintf(&b, "\tr[%d] = mrb.NilValue()\n", a)
		case pure.OpLOADSELF:
			fmt.Fprintf(&b, "\tr[%d] = self\n", a)
		case pure.OpLOADTRUE:
			fmt.Fprintf(&b, "\tr[%d] = mrb.TrueValue()\n", a)
		case pure.OpLOADFALSE:
			fmt.Fprintf(&b, "\tr[%d] = mrb.FalseValue()\n", a)
		case pure.OpLOADSYM:
			if int(ins.B) >= len(ir.Syms) {
				return "", 0, false, nil
			}
			fmt.Fprintf(&b, "\tr[%d] = pure.SymbolValue(%s)\n", a, intern(mrb.Name(ir.Syms[ins.B])))
		case pure.OpGETIV:
			if int(ins.B) >= len(ir.Syms) {
				return "", 0, false, nil
			}
			fmt.Fprintf(&b, "\tr[%d] = pure.SpecGetIV(mrb, self, %s, &ivc_%d)\n", a, intern(mrb.Name(ir.Syms[ins.B])), ivcCount)
			ivcCount++
		case pure.OpGETCONST:
			if int(ins.B) >= len(ir.Syms) {
				return "", 0, false, nil
			}
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecGetConst(mrb, %q, %s, &cic_%d); _ok { r[%d] = _v } else { return 0, false }\n",
				owner, intern(mrb.Name(ir.Syms[ins.B])), cicCount, a)
			cicCount++
		case pure.OpJMP:
			tIdx, okT := offsetToIdx[ins.Next+int(int16(ins.A))]
			if !okT {
				return "", 0, false, nil
			}
			fmt.Fprintf(&b, "\tgoto L_%d\n", tIdx)
		case pure.OpJMPIF:
			tIdx, okT := offsetToIdx[ins.Next+int(int16(ins.B))]
			if !okT {
				return "", 0, false, nil
			}
			fmt.Fprintf(&b, "\tif r[%d].Truthy() { goto L_%d }\n", a, tIdx)
		case pure.OpJMPNOT:
			tIdx, okT := offsetToIdx[ins.Next+int(int16(ins.B))]
			if !okT {
				return "", 0, false, nil
			}
			fmt.Fprintf(&b, "\tif !r[%d].Truthy() { goto L_%d }\n", a, tIdx)
		case pure.OpJMPNIL:
			tIdx, okT := offsetToIdx[ins.Next+int(int16(ins.B))]
			if !okT {
				return "", 0, false, nil
			}
			fmt.Fprintf(&b, "\tif r[%d].IsNil() { goto L_%d }\n", a, tIdx)
		case pure.OpADD, pure.OpSUB, pure.OpMUL:
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecIntArith(mrb, %d, r[%d], r[%d]); _ok { r[%d] = _v } else { return 0, false }\n", ins.Op, a, a+1, a)
		case pure.OpADDI, pure.OpSUBI:
			aop := pure.OpADD
			if ins.Op == pure.OpSUBI {
				aop = pure.OpSUB
			}
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecIntArith(mrb, %d, r[%d], pure.IntValue(%d)); _ok { r[%d] = _v } else { return 0, false }\n", aop, a, int64(ins.B), a)
		case pure.OpEQ, pure.OpLT, pure.OpLE, pure.OpGT, pure.OpGE:
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecIntCmp(mrb, %d, r[%d], r[%d]); _ok { r[%d] = _v } else { return 0, false }\n", ins.Op, a, a+1, a)
		case pure.OpGETIDX:
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecHashGet(mrb, r[%d], r[%d]); _ok { r[%d] = _v } else if _v, _ok := pure.SpecAryGet(mrb, r[%d], r[%d]); _ok { r[%d] = _v } else { return 0, false }\n", a, a+1, a, a, a+1, a)
		case pure.OpGETIDX0:
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecAryGet(mrb, r[%d], pure.IntValue(0)); _ok { r[%d] = _v } else { return 0, false }\n", ins.B, a)
		case pure.OpSEND, pure.OpSEND0, pure.OpSSEND, pure.OpSSEND0:
			if ins.C >= 15 || int(ins.B) >= len(ir.Syms) {
				return "", 0, false, nil
			}
			mid := mrb.Name(ir.Syms[ins.B])
			recvExpr := fmt.Sprintf("r[%d]", a)
			if ins.Op == pure.OpSSEND || ins.Op == pure.OpSSEND0 {
				recvExpr = "self"
			}
			argc := int(ins.C)
			if ins.Op == pure.OpSEND0 || ins.Op == pure.OpSSEND0 {
				argc = 0
			}
			fbSite, hasFB := fbByPC[idx]
			emitted := false
			switch {
			case mid == "nil?" && argc == 0:
				fmt.Fprintf(&b, "\tr[%d] = pure.BoolValue(%s.IsNil())\n", a, recvExpr)
				emitted = true
			case mid == "!" && argc == 0:
				fmt.Fprintf(&b, "\tr[%d] = pure.BoolValue(!%s.Truthy())\n", a, recvExpr)
				emitted = true
			case mid == "[]" && argc == 1 && hasFB && len(fbSite.RecvClasses) == 1:
				switch fbSite.RecvClasses[0] {
				case "Hash":
					fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecHashGet(mrb, %s, r[%d]); _ok { r[%d] = _v } else { return 0, false }\n", recvExpr, a+1, a)
					emitted = true
				case "Array":
					fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecAryGet(mrb, %s, r[%d]); _ok { r[%d] = _v } else { return 0, false }\n", recvExpr, a+1, a)
					emitted = true
				}
			case mid == "empty?" && argc == 0 && (!hasFB || slices.Contains(fbSite.RecvClasses, "String")):
				if hasFB && len(fbSite.RecvClasses) == 1 && fbSite.RecvClasses[0] == "String" {
					fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecStrEmpty(mrb, %s); _ok { r[%d] = _v } else { return 0, false }\n", recvExpr, a)
					emitted = true
				}
			case mid == "bytesize" && argc == 0 && hasFB && len(fbSite.RecvClasses) == 1 && fbSite.RecvClasses[0] == "String":
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecStrBytesize(mrb, %s); _ok { r[%d] = _v } else { return 0, false }\n", recvExpr, a)
				emitted = true
			case mid == "blank?" && argc == 0 && hasFB && len(fbSite.RecvClasses) == 1 && fbSite.RecvClasses[0] == "String":
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecStrBlank(mrb, %s); _ok { r[%d] = _v } else { return 0, false }\n", recvExpr, a)
				emitted = true
			case mid == "to_s" && argc == 0 && hasFB && len(fbSite.RecvClasses) == 1 && fbSite.RecvClasses[0] == "String":
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecStrToS(mrb, %s); _ok { r[%d] = _v } else { return 0, false }\n", recvExpr, a)
				emitted = true
			case mid == "==" && argc == 1 && hasFB && len(fbSite.RecvClasses) == 1 && fbSite.RecvClasses[0] == "String":
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecStrEq(mrb, %s, r[%d]); _ok { r[%d] = _v } else { return 0, false }\n", recvExpr, a+1, a)
				emitted = true
			}
			if !emitted {
				return "", 0, false, nil
			}
		case pure.OpRETURN:
			fmt.Fprintf(&b, "\treturn r[%d], true\n", a)
		case pure.OpRETSELF:
			b.WriteString("\treturn self, true\n")
		case pure.OpRETNIL:
			b.WriteString("\treturn mrb.NilValue(), true\n")
		case pure.OpRETTRUE:
			b.WriteString("\treturn mrb.TrueValue(), true\n")
		case pure.OpRETFALSE:
			b.WriteString("\treturn mrb.FalseValue(), true\n")
		default:
			return "", 0, false, nil
		}
	}

	var hdr strings.Builder
	fmt.Fprintf(&hdr, "// Code generated by orubyc. DO NOT EDIT.\n\npackage %s\n\nimport \"github.com/oruby/oruby/pure\"\n\n", pkg)
	if len(symList) > 0 {
		hdr.WriteString("var (\n")
		for i := range symList {
			fmt.Fprintf(&hdr, "\tsym_%d pure.MrbSym\n", i)
		}
		hdr.WriteString(")\n\n")
	}
	for i := 0; i < ivcCount; i++ {
		fmt.Fprintf(&hdr, "var ivc_%d pure.IVCache\n", i)
	}
	for i := 0; i < cicCount; i++ {
		fmt.Fprintf(&hdr, "var cic_%d pure.AotIC\n", i)
	}
	hdr.WriteString("\nfunc initSymbols(mrb *pure.MrbState) {\n")
	for i, s := range symList {
		fmt.Fprintf(&hdr, "\tsym_%d = mrb.Intern(%q)\n", i, s)
	}
	hdr.WriteString("}\n\n")

	nregs := int(ir.Nregs) + 2
	if nregs < arity+2 {
		nregs = arity + 2
	}
	fmt.Fprintf(&hdr, "func SpecRun(mrb *pure.MrbState, self pure.Value, args []pure.Value) (pure.Value, bool) {\n")
	fmt.Fprintf(&hdr, "\tvar r [%d]pure.Value\n", nregs)
	fmt.Fprintf(&hdr, "\tr[0] = self\n")
	for i := 0; i < arity; i++ {
		fmt.Fprintf(&hdr, "\tr[%d] = args[%d]\n", i+1, i)
	}
	hdr.WriteString(b.String())
	hdr.WriteString("\treturn mrb.NilValue(), true\n}\n")

	formatted, err := format.Source([]byte(hdr.String()))
	if err != nil {
		return "", 0, false, fmt.Errorf("formatting specialized snapshot: %w\n%s", err, hdr.String())
	}
	return string(formatted), arity, true, nil
}
