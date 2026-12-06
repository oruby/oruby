package pure

import (
	"bytes"
	"strings"
)

type snapshotLeaf struct {
	name  string
	run   AotFunc
	chain *snapshotChain
}

// AotSnapshotLeafSupported checks the straight-line subset that can execute
// in an existing Ruby frame without observable calls to Ruby code.
func (mrb *MrbState) AotSnapshotLeafSupported(captured []byte) (bool, error) {
	image, err := ReadIrep(mrb, captured)
	if err != nil {
		return false, err
	}
	return snapshotLeafSupported(image.Irep), nil
}

func snapshotLeafSupported(ir *Irep) bool {
	if len(ir.Reps) != 0 || len(ir.Catch) != 0 {
		return false
	}
	insns, ok := rawInsns(ir)
	if !ok || len(insns) < 2 || insns[0].Op != OpENTER || insns[0].A != 0 {
		return false
	}
	for _, ins := range insns[1 : len(insns)-1] {
		switch ins.Op {
		case OpGETIV, OpLOADSELF, OpLOADTRUE, OpLOADFALSE, OpLOADNIL, OpLOADSYM, OpMOVE:
		default:
			return false
		}
	}
	switch insns[len(insns)-1].Op {
	case OpRETURN, OpRETSELF, OpRETTRUE, OpRETFALSE, OpRETNIL:
		return true
	}
	return false
}

// AotAttachSnapshotLeaf attaches Go code to the live Ruby method's Proc.
// Dispatch, arity checks and reflection continue to use the Ruby definition.
// A redefinition creates a new Proc and therefore uses ordinary dispatch.
func (mrb *MrbState) AotAttachSnapshotLeaf(owner, name string, captured []byte, fn AotFunc) (bool, error) {
	return mrb.attachSnapshotBody(owner, name, captured, fn, nil)
}

func (mrb *MrbState) attachSnapshotBody(owner, name string, captured []byte, fn AotFunc, chain *snapshotChain) (bool, error) {
	cls := mrb.objectClass
	for part := range strings.SplitSeq(owner, "::") {
		v, ok := cls.iv.get(mrb.Intern(part))
		if !ok || (v.Type() != MrbTTClass && v.Type() != MrbTTModule) {
			return false, nil
		}
		cls = v.Class()
	}
	mid := mrb.Intern(name)
	live, found := mrb.FindMethod(cls, mid)
	proc := live.Proc
	if found != cls || live.Vis != VisPublic || live.name != mid ||
		proc == nil || proc.irep == nil || proc.env != nil || len(proc.refinements) != 0 || fn == nil {
		return false, nil
	}
	image, err := ReadIrep(mrb, captured)
	if err != nil {
		return false, err
	}
	supported := snapshotLeafSupported(image.Irep)
	if chain != nil {
		supported = mrb.snapshotChainSpec(image.Irep) == chain.spec
	}
	if !supported ||
		!bytes.Equal(DumpIrep(mrb, proc.irep, DumpNoLvar, ""), DumpIrep(mrb, image.Irep, DumpNoLvar, "")) {
		return false, nil
	}
	mrb.AotInit()
	proc.snapshot = &snapshotLeaf{name: owner + "#" + name, run: fn, chain: chain}
	return true, nil
}

// AotAttachSnapshotMethod attaches a compiled AOT body for a general Ruby
// method when the live definition matches the captured bytecode.
func (mrb *MrbState) AotAttachSnapshotMethod(owner, name string, captured []byte, fn AotFunc) (bool, error) {
	cls := mrb.objectClass
	for part := range strings.SplitSeq(owner, "::") {
		v, ok := cls.iv.get(mrb.Intern(part))
		if !ok || (v.Type() != MrbTTClass && v.Type() != MrbTTModule) {
			return false, nil
		}
		cls = v.Class()
	}
	mid := mrb.Intern(name)
	live, found := mrb.FindMethod(cls, mid)
	proc := live.Proc
	if found != cls || (live.Vis != VisPublic && live.Vis != VisPrivate) || live.name != mid ||
		proc == nil || proc.irep == nil || proc.env != nil || len(proc.refinements) != 0 || fn == nil {
		return false, nil
	}
	image, err := ReadIrep(mrb, captured)
	if err != nil {
		return false, err
	}
	if !bytes.Equal(DumpIrep(mrb, proc.irep, DumpNoLvar, ""), DumpIrep(mrb, image.Irep, DumpNoLvar, "")) {
		return false, nil
	}
	mrb.AotInit()
	cx := &AotCtx{Cref: &AotCref{Class: cls.Value()}, DefTarget: cls.Value()}
	am := &aotMethod{fn: fn, cx: cx, needCtx: true, mid: mid, defClass: cls}
	if f := proc.irep.debugFile(0); f != nil {
		am.file = f.Filename
		if l := proc.irep.Line(0); l > 0 {
			am.line = l
		}
	}
	m := Method{Func: am.trampoline, Aspec: ArgsAny(), Vis: live.Vis, aot: am, needsFrame: true}
	mrb.DefineMethodRaw(cls, mid, m)
	mrb.noteRedefinition(cls, mid)
	return true, nil
}
