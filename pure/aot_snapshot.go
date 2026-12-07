package pure

import (
	"bytes"
	"slices"
)

// AotInstallSnapshotMethod installs a generated body only when it matches the
// live method from a normal boot. The initial implementation supports public
// zero-argument methods without closures, refinements, or nested bytecode.
// The caller explicitly chooses which zero-argument self sends are eligible.
// A failed match leaves the live method in place.
func (mrb *MrbState) AotInstallSnapshotMethod(cls *RClass, name MrbSym, captured []byte, fn AotFunc, allowedCalls ...MrbSym) (bool, error) {
	if cls == nil || cls.frozen || fn == nil {
		return false, nil
	}
	live, owner := mrb.FindMethod(cls, name)
	proc := live.Proc
	if owner != cls || live.Vis != VisPublic || live.name != name ||
		proc == nil || proc.irep == nil || proc.env != nil || len(proc.refinements) != 0 {
		return false, nil
	}
	image, err := ReadIrep(mrb, captured)
	if err != nil {
		return false, err
	}
	if !mrb.snapshotMethodSupported(image.Irep, allowedCalls) ||
		!bytes.Equal(DumpIrep(mrb, proc.irep, DumpNoLvar, ""), DumpIrep(mrb, image.Irep, DumpNoLvar, "")) {
		return false, nil
	}
	mrb.AotDefineMethodSig(cls.Value(), name, nil, true,
		func(mrb *MrbState, self Value, args []Value, blk Value, cx *AotCtx, up *AotEnv) (Value, error) {
			if len(args) != 0 {
				return nilValue, mrb.aotPend(mrb.argnumError(len(args), 0))
			}
			return fn(mrb, self, args, blk, cx, up)
		}, AotSig{Known: true})
	return true, nil
}

func (mrb *MrbState) snapshotMethodSupported(ir *Irep, allowedCalls []MrbSym) bool {
	const chilledLiteralTag = 0xce // ORUBY_CHILLED_DEBUG_TAG in oruby-vm-compat.h
	if len(ir.Reps) != 0 || len(ir.Catch) != 0 {
		return false
	}
	insns, ok := rawInsns(ir)
	if !ok || len(insns) == 0 || insns[0].Op != OpENTER || insns[0].A != 0 {
		return false
	}
	for _, ins := range insns[1:] {
		switch ins.Op {
		case OpLOADNIL, OpLOADTRUE, OpLOADFALSE, OpLOADSELF, OpLOADSYM, OpMOVE,
			OpSTRING, OpEQ, OpRETURN, OpSTOP:
		case OpSSEND, OpSSEND0:
			if ins.C != 0 || int(ins.B) >= len(ir.Syms) || !slices.Contains(allowedCalls, ir.Syms[ins.B]) {
				return false
			}
		case OpDEBUG:
			if ins.B != chilledLiteralTag || ins.C > 1 || mrb.debugHooks[ins.B] != nil {
				return false
			}
		default:
			return false
		}
	}
	return true
}
