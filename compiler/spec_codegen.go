package compiler

import (
	"fmt"
	"go/format"
	"strings"

	"github.com/oruby/oruby/pure"
)

// CompileSpecializedSnapshot compiles a Ruby method body into a frameless,
// type-specialized Go function SpecRun(mrb, self, args, kw, blk) (Value, bool) using
// warmed per-PC type feedback. Returning (_, false) side-exits to invokeIrep.
func CompileSpecializedSnapshot(pkg, owner, methodName string, isSingleton bool, mrb *pure.MrbState, body []byte, fb pure.MethodTypeFeedback) (code string, minArity, maxArity int, acceptsKw, acceptsBlock, ok bool, err error) {
	image, err := pure.ReadIrep(mrb, body)
	if err != nil {
		return "", 0, 0, false, false, false, err
	}
	ir := image.Irep
	if ir == nil {
		return "", 0, 0, false, false, false, nil
	}
	repMaxLocal := make([]int, len(ir.Reps))
	repMutable := make([]bool, len(ir.Reps))
	for i, rep := range ir.Reps {
		okRep, maxLoc, mut := repCaptureMode(rep, int(ir.Nlocals))
		if !okRep {
			return "", 0, 0, false, false, false, nil
		}
		repMaxLocal[i] = maxLoc
		repMutable[i] = mut
	}
	var insns []pure.Insn
	for pc := 0; pc < len(ir.Iseq); {
		in := pure.Decode(ir.Iseq, pc)
		if in.Invalid {
			return "", 0, 0, false, false, false, nil
		}
		insns = append(insns, in)
		pc = in.Next
	}
	if len(insns) < 2 || insns[0].Op != pure.OpENTER {
		return "", 0, 0, false, false, false, nil
	}
	aspec := insns[0].A
	// Require req, opt, rest, key, kdict, block (no post args).
	if aspec&^0x7ff07f != 0 {
		return "", 0, 0, false, false, false, nil
	}
	req := int((aspec >> 18) & 0x1f)
	opt := int((aspec >> 13) & 0x1f)
	rest := int((aspec >> 12) & 1)
	key := int((aspec >> 2) & 0x1f)
	kdict := int((aspec >> 1) & 1)
	minArity = req
	maxArity = req + opt
	if rest != 0 {
		maxArity = 14
	}
	acceptsKw = key > 0 || kdict != 0
	acceptsBlock = true
	if req+opt > 8 || len(insns) < 1+opt {
		return "", 0, 0, false, false, false, nil
	}
	kwpos := 1 + req + opt + rest

	fbByPC := make(map[int]pure.SiteTypeFeedback, len(fb.Sites))
	for _, s := range fb.Sites {
		fbByPC[s.PC] = s
	}

	syms := make(map[string]int)
	var symList []string
	intern := func(name string) string {
		if idx, exists := syms[name]; exists {
			return fmt.Sprintf("s.sym_%d", idx)
		}
		idx := len(symList)
		syms[name] = idx
		symList = append(symList, name)
		return fmt.Sprintf("s.sym_%d", idx)
	}

	targets := make(map[int]bool)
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
	if opt > 0 {
		for k := 0; k <= opt; k++ {
			targets[insns[1+k].Addr] = true
		}
	}
	for _, ch := range ir.Catch {
		if _, okT := offsetToIdx[int(ch.Target)]; !okT {
			return "", 0, 0, false, false, false, nil
		}
		targets[int(ch.Target)] = true
	}
	catchTarget := func(addr int) (int, bool) {
		for i := len(ir.Catch) - 1; i >= 0; i-- {
			ch := ir.Catch[i]
			if uint32(addr) >= ch.Begin && uint32(addr) < ch.End {
				return offsetToIdx[int(ch.Target)], true
			}
		}
		return 0, false
	}
	excAction := func(addr int) string {
		if tIdx, hasCatch := catchTarget(addr); hasCatch {
			return fmt.Sprintf("goto L_%d", tIdx)
		}
		return "return 0, true"
	}

	ivcCount := 0
	cicCount := 0
	ccCount := 0
	dirty := false
	var b strings.Builder

	emitSpecSend := func(addr, dstReg int, recvExpr, mid string, argStart, argc int, allowPrivate bool) {
		ccIdx := ccCount
		ccCount++
		sym := intern(mid)
		ex := excAction(addr)
		if argc == 0 {
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecSend(mrb, %s, %s, nil, %v, &s.cc_%d); _ok { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n",
				recvExpr, sym, allowPrivate, ccIdx, ex, dstReg)
		} else {
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecSend(mrb, %s, %s, r[%d:%d], %v, &s.cc_%d); _ok { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n",
				recvExpr, sym, argStart, argStart+argc, allowPrivate, ccIdx, ex, dstReg)
		}
		dirty = true
	}

	emitSpecSendKw := func(addr, dstReg int, recvExpr, mid string, argStart, n, nk int, hasBlock, allowPrivate bool) {
		ccIdx := ccCount
		ccCount++
		sym := intern(mid)
		ex := excAction(addr)
		posRegs := n
		if n == 15 {
			posRegs = 1
		}
		kidx := argStart + posRegs
		kwExpr := "pure.Value(0)"
		bidx := kidx
		if nk == 15 {
			kwExpr = fmt.Sprintf("r[%d]", kidx)
			bidx = kidx + 1
		} else if nk > 0 {
			kwExpr = fmt.Sprintf("pure.SpecHash(mrb, r[%d:%d]...)", kidx, kidx+2*nk)
			bidx = kidx + 2*nk
		}
		blkExpr := "pure.Value(0)"
		if hasBlock {
			blkExpr = fmt.Sprintf("r[%d]", bidx)
		}
		if n == 15 {
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecSendSplat(mrb, %s, %s, r[%d], %s, %s, %v, &s.cc_%d); _ok { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n",
				recvExpr, sym, argStart, kwExpr, blkExpr, allowPrivate, ccIdx, ex, dstReg)
		} else {
			argsExpr := "nil"
			if n > 0 {
				argsExpr = fmt.Sprintf("r[%d:%d]", argStart, argStart+n)
			}
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecSendKw(mrb, %s, %s, %s, %s, %s, %v, &s.cc_%d); _ok { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n",
				recvExpr, sym, argsExpr, kwExpr, blkExpr, allowPrivate, ccIdx, ex, dstReg)
		}
		dirty = true
	}

	sharedEnvSize := 0
	for idx, ins := range insns {
		if ins.Op != pure.OpBLOCK && ins.Op != pure.OpLAMBDA {
			continue
		}
		repIdx := int(ins.B)
		if repIdx < 0 || repIdx >= len(repMaxLocal) {
			continue
		}
		maxLoc := repMaxLocal[repIdx]
		if maxLoc < 0 {
			continue
		}
		needShared := repMutable[repIdx]
		if !needShared {
			for _, later := range insns[idx+1:] {
				if int(later.A) <= maxLoc && later.Op != pure.OpJMP && later.Op != pure.OpJMPIF && later.Op != pure.OpJMPNOT &&
					later.Op != pure.OpJMPUW && later.Op != pure.OpRETURN && later.Op != pure.OpRETSELF &&
					later.Op != pure.OpRETNIL && later.Op != pure.OpRETTRUE && later.Op != pure.OpRETFALSE {
					needShared = true
					break
				}
			}
		}
		if needShared && maxLoc+1 > sharedEnvSize {
			sharedEnvSize = maxLoc + 1
		}
	}

	for idx, ins := range insns {
		if targets[ins.Addr] {
			fmt.Fprintf(&b, "L_%d:\n", idx)
		}
		if idx == 0 {
			continue // OpENTER already checked
		}
		a := ins.A
		switch ins.Op {
		case pure.OpNOP, pure.OpDEBUG:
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
				return "", 0, 0, false, false, false, nil
			}
			pv := ir.Pool[ins.B]
			switch pv.Type {
			case pure.PoolInt32, pure.PoolInt64:
				fmt.Fprintf(&b, "\tr[%d] = mrb.IntValue(%d)\n", a, pv.Int)
			case pure.PoolFloat:
				fmt.Fprintf(&b, "\tr[%d] = mrb.FloatValue(%g)\n", a, pv.Float)
			default:
				return "", 0, 0, false, false, false, nil
			}
		case pure.OpSTRING:
			if int(ins.B) >= len(ir.Pool) || (ir.Pool[ins.B].Type != pure.PoolStr && ir.Pool[ins.B].Type != pure.PoolSStr) {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tr[%d] = pure.SpecString(mrb, %q)\n", a, string(ir.Pool[ins.B].Str))
		case pure.OpBLOCK, pure.OpLAMBDA:
			isLambda := ins.Op == pure.OpLAMBDA
			repIdx := int(ins.B)
			if repIdx < 0 || repIdx >= len(repMaxLocal) {
				return "", 0, 0, false, false, false, nil
			}
			maxLoc := repMaxLocal[repIdx]
			if maxLoc < 0 {
				fmt.Fprintf(&b, "\tr[%d] = pure.SpecMakeBlock(mrb, self, proc, %d, %v)\n", a, repIdx, isLambda)
			} else if sharedEnvSize > 0 {
				fmt.Fprintf(&b, "\tr[%d] = pure.SpecMakeSharedBlock(mrb, proc, %d, %v, r[:%d], &_env)\n", a, repIdx, isLambda, sharedEnvSize)
			} else {
				fmt.Fprintf(&b, "\tr[%d] = pure.SpecMakeBlockEnv(mrb, proc, %d, %v, r[:%d])\n", a, repIdx, isLambda, maxLoc+1)
			}
		case pure.OpSTRCAT:
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecStrCat(mrb, r[%d], r[%d]); _ok { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n", a, a+1, excAction(ins.Addr), a)
			dirty = true
		case pure.OpARRAY:
			fmt.Fprintf(&b, "\tr[%d] = pure.SpecArray(mrb, r[%d:%d]...)\n", a, a, int(a)+int(ins.B))
		case pure.OpARRAY2:
			fmt.Fprintf(&b, "\tr[%d] = pure.SpecArray(mrb, r[%d:%d]...)\n", a, ins.B, int(ins.B)+int(ins.C))
		case pure.OpARYCAT:
			fmt.Fprintf(&b, "\tr[%d] = pure.SpecAryCat(mrb, r[%d], r[%d]); if pure.SpecHasExc(mrb) { %s }\n", a, a, int(a)+1, excAction(ins.Addr))
			dirty = true
		case pure.OpHASH:
			fmt.Fprintf(&b, "\tr[%d] = pure.SpecHash(mrb, r[%d:%d]...)\n", a, a, int(a)+2*int(ins.B))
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
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tr[%d] = pure.SymbolValue(%s)\n", a, intern(mrb.Name(ir.Syms[ins.B])))
		case pure.OpKEY_P:
			if !acceptsKw || int(ins.B) >= len(ir.Syms) {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tr[%d] = pure.SpecKwHas(mrb, _kw, %s)\n", a, intern(mrb.Name(ir.Syms[ins.B])))
		case pure.OpKARG:
			if !acceptsKw || int(ins.B) >= len(ir.Syms) {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecKwTake(mrb, _kw, %s); _ok { r[%d] = _v } else { %s }\n", intern(mrb.Name(ir.Syms[ins.B])), a, excAction(ins.Addr))
		case pure.OpKEYEND:
			if !acceptsKw {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tif !pure.SpecKwEnd(mrb, _kw, %v) { %s }\n", kdict != 0, excAction(ins.Addr))
		case pure.OpEXCEPT:
			fmt.Fprintf(&b, "\tr[%d] = pure.SpecPopExc(mrb)\n", a)
		case pure.OpRESCUE:
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecRescueMatch(mrb, r[%d], r[%d]); _ok { r[%d] = _v } else { %s }\n", a, ins.B, ins.B, excAction(ins.Addr))
		case pure.OpRAISEIF:
			fmt.Fprintf(&b, "\tif pure.SpecRaiseIf(mrb, r[%d]) { %s }\n", a, excAction(ins.Addr))
		case pure.OpBLKPUSH:
			if ins.B&0xf != 0 {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tr[%d] = pure.SpecBlkPush(blk)\n", a)
		case pure.OpBLKCALL:
			argc := int(ins.B)
			ex := excAction(ins.Addr)
			if argc == 0 {
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecBlkCall(mrb, r[%d], nil); _ok { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n", a, ex, a)
			} else {
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecBlkCall(mrb, r[%d], r[%d:%d]); _ok { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n", a, a+1, int(a)+1+argc, ex, a)
			}
			dirty = true
		case pure.OpGETIV:
			if int(ins.B) >= len(ir.Syms) {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tr[%d] = pure.SpecGetIV(mrb, self, %s, &s.ivc_%d)\n", a, intern(mrb.Name(ir.Syms[ins.B])), ivcCount)
			ivcCount++
		case pure.OpSETIV:
			if int(ins.B) >= len(ir.Syms) || dirty {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tif !pure.SpecSetIV(mrb, self, %s, r[%d], &s.ivc_%d) { return 0, false }\n", intern(mrb.Name(ir.Syms[ins.B])), a, ivcCount)
			ivcCount++
			dirty = true
		case pure.OpGETGV:
			if int(ins.B) >= len(ir.Syms) {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tr[%d] = pure.SpecGetGV(mrb, %s)\n", a, intern(mrb.Name(ir.Syms[ins.B])))
		case pure.OpSETGV:
			if int(ins.B) >= len(ir.Syms) {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tpure.SpecSetGV(mrb, %s, r[%d])\n", intern(mrb.Name(ir.Syms[ins.B])), a)
			dirty = true
		case pure.OpGETCV:
			if int(ins.B) >= len(ir.Syms) {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecGetCV(mrb, %q, %s); _ok { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n",
				owner, intern(mrb.Name(ir.Syms[ins.B])), excAction(ins.Addr), a)
		case pure.OpSETCV:
			if int(ins.B) >= len(ir.Syms) {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tif !pure.SpecSetCV(mrb, %q, %s, r[%d]) { return 0, false }; if pure.SpecHasExc(mrb) { %s }\n",
				owner, intern(mrb.Name(ir.Syms[ins.B])), a, excAction(ins.Addr))
			dirty = true
		case pure.OpGETCONST:
			if int(ins.B) >= len(ir.Syms) {
				return "", 0, 0, false, false, false, nil
			}
			if dirty {
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecGetConstOrRaise(mrb, %q, %s, &s.cic_%d); _ok { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n",
					owner, intern(mrb.Name(ir.Syms[ins.B])), cicCount, excAction(ins.Addr), a)
			} else {
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecGetConst(mrb, %q, %s, &s.cic_%d); _ok { r[%d] = _v } else { return 0, false }\n",
					owner, intern(mrb.Name(ir.Syms[ins.B])), cicCount, a)
			}
			cicCount++
		case pure.OpGETMCNST:
			if int(ins.B) >= len(ir.Syms) {
				return "", 0, 0, false, false, false, nil
			}
			if dirty {
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecGetMCnstOrRaise(mrb, r[%d], %s); _ok { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n",
					a, intern(mrb.Name(ir.Syms[ins.B])), excAction(ins.Addr), a)
			} else {
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecGetMCnst(mrb, r[%d], %s); _ok { r[%d] = _v } else { return 0, false }\n",
					a, intern(mrb.Name(ir.Syms[ins.B])), a)
			}
		case pure.OpJMP:
			tIdx, okT := offsetToIdx[ins.Next+int(int16(ins.A))]
			if !okT {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tgoto L_%d\n", tIdx)
		case pure.OpJMPIF:
			tIdx, okT := offsetToIdx[ins.Next+int(int16(ins.B))]
			if !okT {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tif r[%d].Truthy() { goto L_%d }\n", a, tIdx)
		case pure.OpJMPNOT:
			tIdx, okT := offsetToIdx[ins.Next+int(int16(ins.B))]
			if !okT {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tif !r[%d].Truthy() { goto L_%d }\n", a, tIdx)
		case pure.OpJMPNIL:
			tIdx, okT := offsetToIdx[ins.Next+int(int16(ins.B))]
			if !okT {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tif r[%d].IsNil() { goto L_%d }\n", a, tIdx)
		case pure.OpADD, pure.OpSUB, pure.OpMUL:
			opSym := "+"
			if ins.Op == pure.OpSUB {
				opSym = "-"
			} else if ins.Op == pure.OpMUL {
				opSym = "*"
			}
			if dirty {
				ccIdx := ccCount
				ccCount++
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecIntArith(mrb, %d, r[%d], r[%d]); _ok { r[%d] = _v } else if _v, _ok2 := pure.SpecSend(mrb, r[%d], %s, r[%d:%d], false, &s.cc_%d); _ok2 { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n",
					ins.Op, a, a+1, a, a, intern(opSym), a+1, a+2, ccIdx, excAction(ins.Addr), a)
			} else {
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecIntArith(mrb, %d, r[%d], r[%d]); _ok { r[%d] = _v } else { return 0, false }\n", ins.Op, a, a+1, a)
			}
		case pure.OpADDI, pure.OpSUBI:
			aop := pure.OpADD
			opSym := "+"
			if ins.Op == pure.OpSUBI {
				aop = pure.OpSUB
				opSym = "-"
			}
			if dirty {
				ccIdx := ccCount
				ccCount++
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecIntArith(mrb, %d, r[%d], pure.IntValue(%d)); _ok { r[%d] = _v } else { _imm := pure.IntValue(%d); if _v, _ok2 := pure.SpecSend(mrb, r[%d], %s, []pure.Value{_imm}, false, &s.cc_%d); _ok2 { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false } }\n",
					aop, a, int64(ins.B), a, int64(ins.B), a, intern(opSym), ccIdx, excAction(ins.Addr), a)
			} else {
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecIntArith(mrb, %d, r[%d], pure.IntValue(%d)); _ok { r[%d] = _v } else { return 0, false }\n", aop, a, int64(ins.B), a)
			}
		case pure.OpEQ, pure.OpLT, pure.OpLE, pure.OpGT, pure.OpGE:
			opSym := "=="
			switch ins.Op {
			case pure.OpLT:
				opSym = "<"
			case pure.OpLE:
				opSym = "<="
			case pure.OpGT:
				opSym = ">"
			case pure.OpGE:
				opSym = ">="
			}
			if dirty {
				ccIdx := ccCount
				ccCount++
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecIntCmp(mrb, %d, r[%d], r[%d]); _ok { r[%d] = _v } else if _v, _ok2 := pure.SpecSend(mrb, r[%d], %s, r[%d:%d], false, &s.cc_%d); _ok2 { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n",
					ins.Op, a, a+1, a, a, intern(opSym), a+1, a+2, ccIdx, excAction(ins.Addr), a)
			} else {
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecIntCmp(mrb, %d, r[%d], r[%d]); _ok { r[%d] = _v } else { return 0, false }\n", ins.Op, a, a+1, a)
			}
		case pure.OpGETIDX:
			if dirty {
				ccIdx := ccCount
				ccCount++
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecHashGet(mrb, r[%d], r[%d]); _ok { r[%d] = _v } else if _v, _ok := pure.SpecAryGet(mrb, r[%d], r[%d]); _ok { r[%d] = _v } else if _v, _ok := pure.SpecSend(mrb, r[%d], %s, r[%d:%d], false, &s.cc_%d); _ok { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n",
					a, a+1, a, a, a+1, a, a, intern("[]"), a+1, a+2, ccIdx, excAction(ins.Addr), a)
			} else {
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecHashGet(mrb, r[%d], r[%d]); _ok { r[%d] = _v } else if _v, _ok := pure.SpecAryGet(mrb, r[%d], r[%d]); _ok { r[%d] = _v } else { return 0, false }\n", a, a+1, a, a, a+1, a)
			}
		case pure.OpGETIDX0:
			if dirty {
				return "", 0, 0, false, false, false, nil
			}
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecAryGet(mrb, r[%d], pure.IntValue(0)); _ok { r[%d] = _v } else { return 0, false }\n", ins.B, a)
		case pure.OpSETIDX:
			ccIdx := ccCount
			ccCount++
			fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecHashSet(mrb, r[%d], r[%d], r[%d]); _ok { r[%d] = _v } else if _v, _ok := pure.SpecSend(mrb, r[%d], %s, r[%d:%d], false, &s.cc_%d); _ok { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n",
				a, a+1, a+2, a, a, intern("[]="), a+1, a+3, ccIdx, excAction(ins.Addr), a)
			dirty = true
		case pure.OpSUPER:
			argc := int(ins.B & 0xf)
			nk := int((ins.B >> 4) & 0xf)
			ccIdx := ccCount
			ccCount++
			posRegs := argc
			if argc == 15 {
				posRegs = 1
			}
			kidx := int(a) + 1 + posRegs
			kwExpr := "pure.Value(0)"
			bidx := kidx
			if nk == 15 {
				kwExpr = fmt.Sprintf("r[%d]", kidx)
				bidx = kidx + 1
			} else if nk > 0 {
				kwExpr = fmt.Sprintf("pure.SpecHash(mrb, r[%d:%d]...)", kidx, kidx+2*nk)
				bidx = kidx + 2*nk
			}
			if argc == 15 {
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecSuperSplat(mrb, self, %q, %q, %v, r[%d], %s, r[%d], &s.cc_%d); _ok { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n",
					owner, methodName, isSingleton, int(a)+1, kwExpr, bidx, ccIdx, excAction(ins.Addr), a)
			} else {
				argsExpr := "nil"
				if argc > 0 {
					argsExpr = fmt.Sprintf("r[%d:%d]", int(a)+1, int(a)+1+argc)
				}
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecSuper(mrb, self, %q, %q, %v, %s, %s, r[%d], &s.cc_%d); _ok { if pure.SpecHasExc(mrb) { %s }; r[%d] = _v } else { return 0, false }\n",
					owner, methodName, isSingleton, argsExpr, kwExpr, bidx, ccIdx, excAction(ins.Addr), a)
			}
			dirty = true
		case pure.OpSEND, pure.OpSEND0, pure.OpSSEND, pure.OpSSEND0, pure.OpSENDB, pure.OpSSENDB:
			if int(ins.B) >= len(ir.Syms) {
				return "", 0, 0, false, false, false, nil
			}
			hasBlock := ins.Op == pure.OpSENDB || ins.Op == pure.OpSSENDB
			isSelf := ins.Op == pure.OpSSEND || ins.Op == pure.OpSSEND0 || ins.Op == pure.OpSSENDB
			recvExpr := fmt.Sprintf("r[%d]", a)
			if isSelf {
				recvExpr = "self"
			}
			argc := int(ins.C & 0xf)
			nk := int((ins.C >> 4) & 0xf)
			if ins.Op == pure.OpSEND0 || ins.Op == pure.OpSSEND0 {
				argc = 0
				nk = 0
			}
			mid := mrb.Name(ir.Syms[ins.B])
			if hasBlock || nk > 0 || argc == 15 {
				emitSpecSendKw(ins.Addr, int(a), recvExpr, mid, int(a)+1, argc, nk, hasBlock, isSelf)
				break
			}
			fbSite, hasFB := fbByPC[idx]
			emitted := false
			fallback := "return 0, false"
			switch {
			case (mid == "block_given?" || mid == "iterator?") && argc == 0 && isSelf:
				fmt.Fprintf(&b, "\tr[%d] = pure.BoolValue(blk != nil)\n", a)
				emitted = true
			case mid == "nil?" && argc == 0:
				// guarded: a class may redefine nil? (Arel's nodes do)
				fmt.Fprintf(&b, "\tif _v, _ok := mrb.AotNilP(%s); _ok { r[%d] = _v } else { %s }\n", recvExpr, a, fallback)
				emitted = true
			case mid == "!" && argc == 0:
				fmt.Fprintf(&b, "\tr[%d] = pure.BoolValue(!%s.Truthy())\n", a, recvExpr)
				emitted = true
			case !dirty && mid == "[]" && argc == 1 && hasFB && len(fbSite.RecvClasses) == 1:
				switch fbSite.RecvClasses[0] {
				case "Hash":
					fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecHashGet(mrb, %s, r[%d]); _ok { r[%d] = _v } else { %s }\n", recvExpr, a+1, a, fallback)
					emitted = true
				case "Array":
					fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecAryGet(mrb, %s, r[%d]); _ok { r[%d] = _v } else { %s }\n", recvExpr, a+1, a, fallback)
					emitted = true
				}
			case !dirty && mid == "empty?" && argc == 0 && hasFB && len(fbSite.RecvClasses) == 1 && fbSite.RecvClasses[0] == "String":
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecStrEmpty(mrb, %s); _ok { r[%d] = _v } else { %s }\n", recvExpr, a, fallback)
				emitted = true
			case !dirty && mid == "bytesize" && argc == 0 && hasFB && len(fbSite.RecvClasses) == 1 && fbSite.RecvClasses[0] == "String":
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecStrBytesize(mrb, %s); _ok { r[%d] = _v } else { %s }\n", recvExpr, a, fallback)
				emitted = true
			case !dirty && mid == "blank?" && argc == 0 && hasFB && len(fbSite.RecvClasses) == 1 && fbSite.RecvClasses[0] == "String":
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecStrBlank(mrb, %s); _ok { r[%d] = _v } else { %s }\n", recvExpr, a, fallback)
				emitted = true
			case !dirty && mid == "to_s" && argc == 0 && hasFB && len(fbSite.RecvClasses) == 1 && fbSite.RecvClasses[0] == "String":
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecStrToS(mrb, %s); _ok { r[%d] = _v } else { %s }\n", recvExpr, a, fallback)
				emitted = true
			case !dirty && mid == "==" && argc == 1 && hasFB && len(fbSite.RecvClasses) == 1 && fbSite.RecvClasses[0] == "String":
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecStrEq(mrb, %s, r[%d]); _ok { r[%d] = _v } else { %s }\n", recvExpr, a+1, a, fallback)
				emitted = true
			case !dirty && (mid == "length" || mid == "size") && argc == 0 && hasFB && len(fbSite.RecvClasses) == 1 && fbSite.RecvClasses[0] == "Array":
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecAryLen(mrb, %s); _ok { r[%d] = _v } else { %s }\n", recvExpr, a, fallback)
				emitted = true
			case !dirty && mid == "downcase" && argc == 0 && hasFB && len(fbSite.RecvClasses) == 1 && fbSite.RecvClasses[0] == "String":
				fmt.Fprintf(&b, "\tif _v, _ok := pure.SpecStrDowncase(mrb, %s); _ok { r[%d] = _v } else { %s }\n", recvExpr, a, fallback)
				emitted = true
			}
			if !emitted {
				emitSpecSend(ins.Addr, int(a), recvExpr, mid, int(a)+1, argc, isSelf)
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
		case pure.OpSTOP:
			b.WriteString("\treturn mrb.NilValue(), true\n")
		default:
			return "", 0, 0, false, false, false, nil
		}
	}

	var hdr strings.Builder
	fmt.Fprintf(&hdr, "// Code generated by orubyc. DO NOT EDIT.\n\npackage %s\n\nimport \"github.com/oruby/oruby/pure\"\n\n", pkg)
	hdr.WriteString("type specState struct {\n")
	for i := range symList {
		fmt.Fprintf(&hdr, "\tsym_%d pure.MrbSym\n", i)
	}
	for i := 0; i < ivcCount; i++ {
		fmt.Fprintf(&hdr, "\tivc_%d pure.IVCache\n", i)
	}
	for i := 0; i < cicCount; i++ {
		fmt.Fprintf(&hdr, "\tcic_%d pure.AotIC\n", i)
	}
	for i := 0; i < ccCount; i++ {
		fmt.Fprintf(&hdr, "\tcc_%d pure.SpecCallCache\n", i)
	}
	hdr.WriteString("}\n\nfunc NewSpecRun(mrb *pure.MrbState) pure.SnapshotSpecFunc {\n")
	hdr.WriteString("\ts := &specState{}\n")
	for i, s := range symList {
		fmt.Fprintf(&hdr, "\ts.sym_%d = mrb.Intern(%q)\n", i, s)
	}
	hdr.WriteString("\treturn s.SpecRun\n}\n\n")

	nregs := int(ir.Nregs) + 2
	if nregs < kwpos+3 {
		nregs = kwpos + 3
	}
	fmt.Fprintf(&hdr, "func (s *specState) SpecRun(mrb *pure.MrbState, proc *pure.RProc, self pure.Value, args []pure.Value, kw pure.Value, blk *pure.RProc) (pure.Value, bool) {\n")
	fmt.Fprintf(&hdr, "\t_ = proc\n")
	fmt.Fprintf(&hdr, "\t_ = blk\n")
	fmt.Fprintf(&hdr, "\tvar r [%d]pure.Value\n", nregs)
	if sharedEnvSize > 0 {
		fmt.Fprintf(&hdr, "\tvar _env *pure.REnv\n")
	}
	fmt.Fprintf(&hdr, "\tr[0] = self\n")
	if acceptsKw {
		fmt.Fprintf(&hdr, "\t_kw := pure.SpecCloneKw(mrb, kw)\n")
		if kdict != 0 {
			fmt.Fprintf(&hdr, "\tif _kw.IsNil() { r[%d] = pure.SpecHash(mrb) } else { r[%d] = _kw }\n", kwpos, kwpos)
		}
	}
	blkpos := kwpos
	if acceptsKw {
		blkpos++
	}
	fmt.Fprintf(&hdr, "\tr[%d] = pure.SpecBlkPush(blk)\n", blkpos)
	if rest == 0 {
		if opt == 0 {
			for i := 0; i < req; i++ {
				fmt.Fprintf(&hdr, "\tr[%d] = args[%d]\n", i+1, i)
			}
		} else {
			fmt.Fprintf(&hdr, "\tfor _i := 0; _i < len(args); _i++ {\n\t\tr[_i+1] = args[_i]\n\t}\n")
			fmt.Fprintf(&hdr, "\tswitch len(args) {\n")
			for k := 0; k <= opt; k++ {
				fmt.Fprintf(&hdr, "\tcase %d:\n\t\tgoto L_%d\n", req+k, 1+k)
			}
			fmt.Fprintf(&hdr, "\tdefault:\n\t\treturn 0, false\n\t}\n")
		}
	} else {
		posLim := req + opt
		fmt.Fprintf(&hdr, "\t_posLim := %d\n\tif len(args) < _posLim { _posLim = len(args) }\n", posLim)
		fmt.Fprintf(&hdr, "\tfor _i := 0; _i < _posLim; _i++ {\n\t\tr[_i+1] = args[_i]\n\t}\n")
		fmt.Fprintf(&hdr, "\tif len(args) > %d {\n\t\tr[%d] = pure.SpecArray(mrb, args[%d:]...)\n\t} else {\n\t\tr[%d] = pure.SpecArray(mrb)\n\t}\n",
			posLim, 1+posLim, posLim, 1+posLim)
		if opt > 0 {
			fmt.Fprintf(&hdr, "\tswitch _posLim {\n")
			for k := 0; k <= opt; k++ {
				fmt.Fprintf(&hdr, "\tcase %d:\n\t\tgoto L_%d\n", req+k, 1+k)
			}
			fmt.Fprintf(&hdr, "\tdefault:\n\t\treturn 0, false\n\t}\n")
		}
	}
	hdr.WriteString(b.String())
	hdr.WriteString("\treturn mrb.NilValue(), true\n}\n")

	formatted, err := format.Source([]byte(hdr.String()))
	if err != nil {
		return "", 0, 0, false, false, false, fmt.Errorf("formatting specialized snapshot: %w\n%s", err, hdr.String())
	}
	return string(formatted), minArity, maxArity, acceptsKw, acceptsBlock, true, nil
}

func repCaptureMode(rep *pure.Irep, nlocals int) (bool, int, bool) {
	if rep == nil {
		return false, -1, false
	}
	maxLocal := -1
	mutable := false
	for pc := 0; pc < len(rep.Iseq); {
		in := pure.Decode(rep.Iseq, pc)
		if in.Invalid {
			return false, -1, false
		}
		switch in.Op {
		case pure.OpRETURN_BLK, pure.OpBREAK, pure.OpARGARY, pure.OpSUPER:
			return false, -1, false
		case pure.OpGETUPVAR:
			if in.C != 0 || int(in.B) >= nlocals {
				return false, -1, false
			}
			if int(in.B) > maxLocal {
				maxLocal = int(in.B)
			}
		case pure.OpSETUPVAR:
			if in.C != 0 || int(in.B) >= nlocals {
				return false, -1, false
			}
			if int(in.B) > maxLocal {
				maxLocal = int(in.B)
			}
			mutable = true
		case pure.OpBLKPUSH:
			if in.B&0xf != 0 {
				return false, -1, false
			}
		}
		pc = in.Next
	}
	for _, child := range rep.Reps {
		if repCapturesOuter(child) {
			return false, -1, false
		}
	}
	return true, maxLocal, mutable
}

func repCapturesOuter(rep *pure.Irep) bool {
	if rep == nil {
		return true
	}
	for pc := 0; pc < len(rep.Iseq); {
		in := pure.Decode(rep.Iseq, pc)
		if in.Invalid {
			return true
		}
		switch in.Op {
		case pure.OpGETUPVAR, pure.OpSETUPVAR, pure.OpRETURN_BLK, pure.OpBREAK, pure.OpARGARY, pure.OpSUPER:
			return true
		case pure.OpBLKPUSH:
			if in.B&0xf != 0 {
				return true
			}
		}
		pc = in.Next
	}
	for _, child := range rep.Reps {
		if repCapturesOuter(child) {
			return true
		}
	}
	return false
}
