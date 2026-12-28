package pure

// AotSnapshotChainSpec describes two small method shapes. An index method
// reads an ivar and returns ivar[arg]. A caller reads a lexical constant,
// sends it to self, and can convert the result with to_s.
type AotSnapshotChainSpec struct {
	IVar, Constant, Send string
	Stringify            bool
}

type snapshotChain struct {
	spec     AotSnapshotChainSpec
	index    func(*MrbState, Value, Value) (Value, bool)
	call     callCache
	constant constCache
}

// AotReadSnapshotChain recognizes supported bodies for the Ibis generator.
func (mrb *MrbState) AotReadSnapshotChain(captured []byte) (AotSnapshotChainSpec, error) {
	image, err := ReadIrep(mrb, captured)
	if err != nil {
		return AotSnapshotChainSpec{}, err
	}
	return mrb.snapshotChainSpec(image.Irep), nil
}

func (mrb *MrbState) snapshotChainSpec(ir *Irep) AotSnapshotChainSpec {
	if len(ir.Reps) != 0 || len(ir.Catch) != 0 {
		return AotSnapshotChainSpec{}
	}
	ops, ok := rawInsns(ir)
	if !ok || len(ops) < 4 || len(ops) > 5 || ops[0].Op != OpENTER {
		return AotSnapshotChainSpec{}
	}
	load, send := ops[1], ops[2]
	ret := ops[len(ops)-1]
	if ret.Op != OpRETURN || int(load.B) >= len(ir.Syms) {
		return AotSnapshotChainSpec{}
	}
	if len(ops) == 5 && ops[0].A == uint32(ArgsReq(1)) && load.Op == OpGETIV &&
		load.A >= 3 && load.A+1 < uint32(ir.Nregs) &&
		send.Op == OpMOVE && send.A == load.A+1 && send.B == 1 &&
		ops[3].Op == OpGETIDX && ops[3].A == load.A && ret.A == load.A {
		return AotSnapshotChainSpec{IVar: mrb.Name(ir.Syms[load.B])}
	}
	if ops[0].A != 0 || load.Op != OpGETCONST || send.Op != OpSSEND ||
		send.C != 1 || send.A < 2 || load.A != send.A+1 || load.A >= uint32(ir.Nregs) ||
		ret.A != send.A || int(send.B) >= len(ir.Syms) {
		return AotSnapshotChainSpec{}
	}
	spec := AotSnapshotChainSpec{Constant: mrb.Name(ir.Syms[load.B]), Send: mrb.Name(ir.Syms[send.B])}
	if len(ops) == 5 {
		convert := ops[3]
		if convert.Op != OpSEND0 || convert.A != ret.A || int(convert.B) >= len(ir.Syms) ||
			ir.Syms[convert.B] != mrb.Intern("to_s") {
			return AotSnapshotChainSpec{}
		}
		spec.Stringify = true
	}
	return spec
}

// AotAttachSnapshotChain attaches a generated method to an exact live
// bytecode match. The optional index function is safe to call without a frame
// and may decline a receiver or key that requires Ruby execution.
func (mrb *MrbState) AotAttachSnapshotChain(owner, name string, captured []byte, spec AotSnapshotChainSpec, run AotFunc, index func(*MrbState, Value, Value) (Value, bool)) (bool, error) {
	if spec == (AotSnapshotChainSpec{}) {
		return false, nil
	}
	return mrb.attachSnapshotBody(owner, name, captured, run, &snapshotChain{spec: spec, index: index})
}

// AotSnapshotConst looks up a constant using the live Proc's lexical scope.
func (mrb *MrbState) AotSnapshotConst(sym MrbSym) (Value, error) {
	ci := mrb.c.CI()
	cache := &ci.proc.snapshot.chain.constant
	scope := scopeProc(ci)
	if cache.serial == mrb.constSerial && cache.scope == scope && scope != nil {
		return cache.val, nil
	}
	v, err := mrb.vmConstGet(ci, sym)
	if err == nil {
		cache.serial, cache.scope, cache.val = mrb.constSerial, scope, v
	}
	return v, err
}

// AotSnapshotCall1 tries the live method's generated index body before
// falling back to ordinary Ruby dispatch.
func (mrb *MrbState) AotSnapshotCall1(self Value, mid MrbSym, key Value) (Value, error) {
	ci := mrb.c.CI()
	chain := ci.proc.snapshot.chain
	method, owner := mrb.lookupAt(&chain.call, mrb.ClassOf(self), mid)
	if p := method.Proc; method.Vis == VisPublic && method.name == mid && p != nil && p.snapshot != nil {
		leaf := p.snapshot
		if leaf.chain != nil && leaf.chain.index != nil {
			if val, ok := leaf.chain.index(mrb, self, key); ok {
				if callProfEnabled {
					callProfNote("snapshot direct: " + leaf.name)
				}
				return val, nil
			}
		}
	}
	return mrb.aotDispatch(self, self, mid, method, owner, []Value{key}, nilValue, true, false)
}

// AotSnapshotStringIndex is the callback-free case of Hash#[].
// The exact Hash class and builtin method must still be in force.
func (mrb *MrbState) AotSnapshotStringIndex(recv, key Value) (Value, bool) {
	if recv.Type() != MrbTTHash || key.Type() != MrbTTString {
		return nilValue, false
	}
	h := recv.hash()
	if h.kind != hashStrs || h.classID != classIDOf(mrb.hashClass) {
		return nilValue, false
	}
	method, _ := mrb.FindMethod(mrb.hashClass, Sym_aref(mrb))
	if method.Vis != VisPublic || methodIdentity(method) != methodIdentity(Method{Func: hashBuiltinAref}) {
		return nilValue, false
	}
	if i := h.findStr(mrb, key); i >= 0 {
		return mrb.hashEntries(h)[i].v, true
	}
	return h.ifnone, h.defProcID == 0
}
