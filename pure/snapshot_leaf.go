package pure

import (
	"bytes"
	"strings"
)

func init() {
	LazyGem("ibis/snapshot", func(mrb *MrbState) any {
		snapshot := mrb.DefineModule("IbisSnapshot")
		mrb.DefineClassMethodV(snapshot, "class_object?", func(m *MrbState, _ Value) Value {
			return BoolValue(m.GetArgsFirst().Type() == MrbTTClass)
		}, ArgsReq(1))
		mrb.DefineClassMethodV(snapshot, "method_body", func(m *MrbState, _ Value) Value {
			v := m.GetArgsFirst()
			if v.Type() != MrbTTCData {
				return m.Raise(m.typeError, "expected an UnboundMethod")
			}
			um, ok := v.data().Data.(*unboundMethodData)
			if !ok {
				return m.Raise(m.typeError, "expected an UnboundMethod")
			}
			p := um.m.Proc
			if p == nil || p.irep == nil {
				return nilValue
			}
			b := DumpIrep(m, p.irep, DumpDebugInfo, "")
			return m.AryNewFromValues(m.StrNewBytes(b), BoolValue(p.env != nil))
		}, ArgsReq(1))
		mrb.DefineClassMethodV(snapshot, "dump_type_feedback", func(m *MrbState, _ Value) Value {
			path := m.GetArgsFirst().String()
			if err := m.DumpTypeFeedback(path); err != nil {
				return m.RaiseError(err)
			}
			return trueValue
		}, ArgsReq(1))
		return nil
	})
}

type snapshotLeaf struct {
	name         string
	run          AotFunc
	chain        *snapshotChain
	spec         SnapshotSpecFunc
	minArity     int
	maxArity     int
	acceptsKw    bool
	acceptsBlock bool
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
// instance method when the live definition matches the captured bytecode.
func (mrb *MrbState) AotAttachSnapshotMethod(owner, name string, captured []byte, fn AotFunc) (bool, error) {
	cls, cref := resolveSnapshotOwner(mrb, owner)
	if cls == nil {
		return false, nil
	}
	return mrb.attachSnapshotMethodOnClass(cls, cref, name, captured, fn)
}

// AotAttachSnapshotSingletonMethod attaches a compiled AOT body for a general
// Ruby singleton/class method when the live definition matches the captured bytecode.
func (mrb *MrbState) AotAttachSnapshotSingletonMethod(owner, name string, captured []byte, fn AotFunc) (bool, error) {
	cls, cref := resolveSnapshotOwner(mrb, owner)
	if cls == nil {
		return false, nil
	}
	sc, err := mrb.SingletonClass(cls.Value())
	if err != nil || sc == nil {
		return false, err
	}
	return mrb.attachSnapshotMethodOnClass(sc, cref, name, captured, fn)
}

func resolveSnapshotOwner(mrb *MrbState, owner string) (*RClass, *AotCref) {
	cls := mrb.objectClass
	var cref *AotCref
	for part := range strings.SplitSeq(owner, "::") {
		v, ok := cls.iv.get(mrb.Intern(part))
		if !ok || (v.Type() != MrbTTClass && v.Type() != MrbTTModule) {
			return nil, nil
		}
		cls = v.Class()
		cref = &AotCref{Class: cls.Value(), Up: cref}
	}
	return cls, cref
}

func irepNeedsFrame(ir *Irep) bool {
	if ir == nil || len(ir.Reps) != 0 {
		return true
	}
	for pc := 0; pc < len(ir.Iseq); {
		in := Decode(ir.Iseq, pc)
		if in.Invalid {
			return true
		}
		switch in.Op {
		case OpENTER:
			asp := MrbAspec(in.A)
			if asp.key() > 0 || asp.kdict() != 0 || in.A&1 != 0 {
				return true
			}
		case OpSUPER, OpBLKPUSH, OpBLKCALL:
			return true
		}
		pc = in.Next
	}
	return false
}

func (mrb *MrbState) attachSnapshotMethodOnClass(cls *RClass, cref *AotCref, name string, captured []byte, fn AotFunc) (bool, error) {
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
	if cref == nil {
		cref = &AotCref{Class: cls.Value()}
	}
	needsFrame := irepNeedsFrame(image.Irep)
	cx := &AotCtx{Cref: cref, DefTarget: cls.Value()}
	am := &aotMethod{fn: fn, cx: cx, needCtx: needsFrame, mid: mid, defClass: cls}
	if f := proc.irep.debugFile(0); f != nil {
		am.file = f.Filename
		if l := proc.irep.Line(0); l > 0 {
			am.line = l
		}
	}
	var mFlags uint8
	if needsFrame {
		mFlags |= methodFlagNeedsFrame
	}
	m := Method{Func: am.trampoline, Aspec: ArgsAny(), Vis: live.Vis, aot: am, flags: mFlags}
	mrb.DefineMethodRaw(cls, mid, m)
	mrb.noteRedefinition(cls, mid)
	return true, nil
}

// AotAttachSnapshotSpec attaches a frameless, type-specialized Go body to a live
// Ruby method's Proc without replacing the Proc. Side-exits fall back to invokeIrep.
func (mrb *MrbState) AotAttachSnapshotSpec(owner, name string, singleton bool, minArity, maxArity int, acceptsKw, acceptsBlock bool, captured []byte, fn SnapshotSpecFunc) (bool, error) {
	cls, _ := resolveSnapshotOwner(mrb, owner)
	if cls == nil {
		return false, nil
	}
	if singleton {
		sc, err := mrb.SingletonClass(cls.Value())
		if err != nil || sc == nil {
			return false, err
		}
		cls = sc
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
	label := owner + "#" + name
	if singleton {
		label = owner + "." + name
	}
	proc.snapshot = &snapshotLeaf{
		name:         label,
		spec:         fn,
		minArity:     minArity,
		maxArity:     maxArity,
		acceptsKw:    acceptsKw,
		acceptsBlock: acceptsBlock,
	}
	cls.serial++
	return true, nil
}
