package pure

import (
	"fmt"
	"strings"
)

type unboundMethodData struct {
	owner *RClass
	mid   MrbSym
	m     Method
}

func (u *unboundMethodData) gcMark(mark func(Value)) {
	if u.owner != nil {
		mark(u.owner.Value())
	}
	if u.m.Proc != nil {
		mark(u.m.Proc.Value())
	}
}

type boundMethodData struct {
	recv  Value
	owner *RClass
	mid   MrbSym
	m     Method
}

func (b *boundMethodData) gcMark(mark func(Value)) {
	mark(b.recv)
	if b.owner != nil {
		mark(b.owner.Value())
	}
	if b.m.Proc != nil {
		mark(b.m.Proc.Value())
	}
}

func methodArity(m Method) int64 {
	var as MrbAspec
	if m.Proc != nil && m.Proc.irep != nil {
		ir := m.Proc.irep
		if len(ir.Iseq) < 4 || Opcode(ir.Iseq[0]) != OpENTER {
			return 0
		}
		as = MrbAspec(uint32(ir.Iseq[1])<<16 | uint32(ir.Iseq[2])<<8 | uint32(ir.Iseq[3]))
	} else {
		as = m.Aspec
	}
	req := as.req() + as.post()
	if as.rest() != 0 || as.opt() > 0 {
		return int64(-req - 1)
	}
	return int64(req)
}

// aotParameters is Method#parameters of a compiled method, from the
// compiler's list "kind:name;kind:name" (an empty name: an anonymous
// parameter, as [:rest]).
func aotParameters(mrb *MrbState, params string) Value {
	var out []Value
	for _, p := range strings.Split(params, ";") {
		if p == "" {
			continue
		}
		kind, name, _ := strings.Cut(p, ":")
		pair := []Value{SymbolValue(mrb.Intern(kind))}
		if name != "" {
			pair = append(pair, SymbolValue(mrb.Intern(name)))
		}
		out = append(out, mrb.aryValue(pair))
	}
	return mrb.AryNewFrom(out)
}

// irepKeywords are the keyword parameters of a method: the locals its
// OP_KARGs fill, [:key, name] when an OP_KEY_P tests the key first
// (optional), else [:keyreq, name]; required ones first, as MRI lists them.
func irepKeywords(mrb *MrbState, ir *Irep, n int) []Value {
	ins, ok := rawInsns(ir)
	if !ok {
		return nil
	}
	tested := map[MrbSym]bool{}
	var req, opt []Value
	for _, in := range ins {
		if len(req)+len(opt) >= n || int(in.B) >= len(ir.Syms) {
			if len(req)+len(opt) >= n {
				break
			}
			continue
		}
		sym := ir.Syms[in.B]
		switch in.Op {
		case OpKEY_P:
			tested[sym] = true
		case OpKARG:
			if tested[sym] {
				opt = append(opt, mrb.aryValue([]Value{SymbolValue(mrb.Intern("key")), SymbolValue(sym)}))
			} else {
				req = append(req, mrb.aryValue([]Value{SymbolValue(mrb.Intern("keyreq")), SymbolValue(sym)}))
			}
		}
	}
	return append(req, opt...)
}

func methodParameters(mrb *MrbState, m Method) Value {
	if m.aot != nil && m.aot.sigKnown {
		return aotParameters(mrb, m.aot.params)
	}
	var as MrbAspec
	var lv []MrbSym
	if m.Proc != nil && m.Proc.irep != nil {
		ir := m.Proc.irep
		lv = ir.Lv
		if len(ir.Iseq) < 4 || Opcode(ir.Iseq[0]) != OpENTER {
			return mrb.AryNew()
		}
		as = MrbAspec(uint32(ir.Iseq[1])<<16 | uint32(ir.Iseq[2])<<8 | uint32(ir.Iseq[3]))
	} else {
		as = m.Aspec
	}
	var out []Value
	idx := 0
	nextName := func() (Value, bool) {
		if idx < len(lv) && lv[idx] != 0 {
			s := SymbolValue(lv[idx])
			idx++
			return s, true
		}
		idx++
		return nilValue, false
	}
	add := func(kind string) {
		k := SymbolValue(mrb.Intern(kind))
		if name, ok := nextName(); ok {
			out = append(out, mrb.aryValue([]Value{k, name}))
		} else {
			out = append(out, mrb.aryValue([]Value{k}))
		}
	}
	for i := 0; i < as.req(); i++ {
		add("req")
	}
	for i := 0; i < as.opt(); i++ {
		add("opt")
	}
	if as.rest() != 0 {
		add("rest")
	}
	for i := 0; i < as.post(); i++ {
		add("req")
	}
	if as.key() != 0 && m.Proc != nil && m.Proc.irep != nil {
		out = append(out, irepKeywords(mrb, m.Proc.irep, as.key())...)
	}
	if as.key() != 0 || as.kdict() != 0 {
		// two slots: the keyword Hash (the **rest name, or "**") and an
		// unnamed one, then the block
		if as.kdict() != 0 {
			add("keyrest")
		} else {
			idx++
		}
		idx++
	}
	if !as.noblock() && m.Proc != nil && idx < len(lv) && lv[idx] != 0 {
		add("block")
	}
	return mrb.aryValue(out)
}

func methodSourceLocation(mrb *MrbState, m Method) Value {
	if m.aot != nil && m.aot.file != "" {
		return mrb.aryValue([]Value{mrb.StrNew(m.aot.file), IntValue(int64(m.aot.line))})
	}
	if m.Proc != nil && m.Proc.irep != nil {
		f := m.Proc.irep.Filename(0)
		ln := m.Proc.irep.Line(0)
		if f != "" {
			return mrb.aryValue([]Value{mrb.StrNew(f), IntValue(int64(ln))})
		}
	}
	return nilValue
}

func (mrb *MrbState) initMethodObject() {
	umCls := mrb.DefineClass("UnboundMethod", mrb.objectClass)
	MrbSetInstanceTT(umCls, MrbTTCData)
	mCls := mrb.DefineClass("Method", mrb.objectClass)
	MrbSetInstanceTT(mCls, MrbTTCData)

	newUnbound := func(owner *RClass, mid MrbSym, m Method) Value {
		obj := mrb.allocObject(umCls)
		mrb.DataSetInterface(obj, &unboundMethodData{owner: owner, mid: mid, m: m})
		return obj
	}
	newBound := func(recv Value, owner *RClass, mid MrbSym, m Method) Value {
		obj := mrb.allocObject(mCls)
		mrb.DataSetInterface(obj, &boundMethodData{recv: recv, owner: owner, mid: mid, m: m})
		return obj
	}

	// Module#instance_method, Module#public_instance_method
	mc := mrb.moduleClass
	mrb.DefineMethodV(mc, "instance_method", func(mrb *MrbState, self Value) Value {
		mid := mrb.symArg(mrb.GetArgsFirst())
		m, owner := mrb.FindMethod(self.class(), mid)
		if !m.Defined() {
			return mrb.RaiseError(mrb.errorf(mrb.nameError, "undefined method '%s' for class '%s'", mrb.Name(mid), mrb.ClassName(self.class())))
		}
		return newUnbound(realOwner(owner), mid, m)
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "public_instance_method", func(mrb *MrbState, self Value) Value {
		mid := mrb.symArg(mrb.GetArgsFirst())
		m, owner := mrb.FindMethod(self.class(), mid)
		if !m.Defined() || m.Vis != VisPublic {
			return mrb.RaiseError(mrb.errorf(mrb.nameError, "undefined method '%s' for class '%s'", mrb.Name(mid), mrb.ClassName(self.class())))
		}
		return newUnbound(realOwner(owner), mid, m)
	}, ArgsReq(1))

	// Kernel#method, Kernel#public_method
	k := mrb.kernelModule
	mrb.DefineMethodV(k, "method", func(mrb *MrbState, self Value) Value {
		mid := mrb.symArg(mrb.GetArgsFirst())
		m, owner := mrb.FindMethod(mrb.ClassOf(self), mid)
		if !m.Defined() {
			return mrb.RaiseError(mrb.noMethodErr(self, mid))
		}
		return newBound(self, realOwner(owner), mid, m)
	}, ArgsReq(1))
	mrb.DefineMethodV(k, "public_method", func(mrb *MrbState, self Value) Value {
		mid := mrb.symArg(mrb.GetArgsFirst())
		m, owner := mrb.FindMethod(mrb.ClassOf(self), mid)
		if !m.Defined() || m.Vis != VisPublic {
			return mrb.RaiseError(mrb.noMethodErr(self, mid))
		}
		return newBound(self, realOwner(owner), mid, m)
	}, ArgsReq(1))

	// UnboundMethod methods
	getUM := func(self Value) *unboundMethodData {
		d, _ := mrb.DataGetInterface(self).(*unboundMethodData)
		return d
	}
	umCls.DefineMethodV("name", func(mrb *MrbState, self Value) Value {
		return SymbolValue(getUM(self).mid)
	}, ArgsNone())
	umCls.DefineMethodV("owner", func(mrb *MrbState, self Value) Value {
		if o := getUM(self).owner; o != nil {
			return o.Value()
		}
		return nilValue
	}, ArgsNone())
	umCls.DefineMethodV("arity", func(mrb *MrbState, self Value) Value {
		return IntValue(methodArity(getUM(self).m))
	}, ArgsNone())
	umCls.DefineMethodV("parameters", func(mrb *MrbState, self Value) Value {
		return methodParameters(mrb, getUM(self).m)
	}, ArgsNone())
	umCls.DefineMethodV("source_location", func(mrb *MrbState, self Value) Value {
		return methodSourceLocation(mrb, getUM(self).m)
	}, ArgsNone())
	umCls.DefineMethodV("bind", func(mrb *MrbState, self Value) Value {
		um := getUM(self)
		obj := mrb.GetArgsFirst()
		if um.owner != nil && um.owner.tt == MrbTTClass && !mrb.IsKindOf(obj, um.owner) {
			return mrb.Raisef(mrb.typeError, "bind argument must be an instance of %s", mrb.ClassName(um.owner))
		}
		return newBound(obj, um.owner, um.mid, um.m)
	}, ArgsReq(1))
	umCls.DefineMethodV("bind_call", func(mrb *MrbState, self Value) Value {
		um := getUM(self)
		args := mrb.GetArgs()
		obj := args[0]
		if um.owner != nil && um.owner.tt == MrbTTClass && !mrb.IsKindOf(obj, um.owner) {
			return mrb.Raisef(mrb.typeError, "bind argument must be an instance of %s", mrb.ClassName(um.owner))
		}
		var blk *RProc
		if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
			blk = b.proc()
		}
		v, err := mrb.callFoundMethod(obj, um.mid, um.m, um.owner, args[1:], blk)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsAny())
	umCls.DefineMethodV("inspect", func(mrb *MrbState, self Value) Value {
		um := getUM(self)
		return mrb.StrNew(fmt.Sprintf("#<UnboundMethod: %s#%s>", mrb.ClassName(um.owner), mrb.Name(um.mid)))
	}, ArgsNone())
	mrb.AliasMethod(umCls, mrb.Intern("to_s"), mrb.Intern("inspect"))

	// Method methods
	getM := func(self Value) *boundMethodData {
		d, _ := mrb.DataGetInterface(self).(*boundMethodData)
		return d
	}
	mCls.DefineMethodV("name", func(mrb *MrbState, self Value) Value {
		return SymbolValue(getM(self).mid)
	}, ArgsNone())
	mCls.DefineMethodV("owner", func(mrb *MrbState, self Value) Value {
		if o := getM(self).owner; o != nil {
			return o.Value()
		}
		return nilValue
	}, ArgsNone())
	mCls.DefineMethodV("receiver", func(mrb *MrbState, self Value) Value {
		return getM(self).recv
	}, ArgsNone())
	mCls.DefineMethodV("arity", func(mrb *MrbState, self Value) Value {
		return IntValue(methodArity(getM(self).m))
	}, ArgsNone())
	mCls.DefineMethodV("parameters", func(mrb *MrbState, self Value) Value {
		return methodParameters(mrb, getM(self).m)
	}, ArgsNone())
	mCls.DefineMethodV("source_location", func(mrb *MrbState, self Value) Value {
		return methodSourceLocation(mrb, getM(self).m)
	}, ArgsNone())
	mCls.DefineMethodV("unbind", func(mrb *MrbState, self Value) Value {
		bm := getM(self)
		return newUnbound(bm.owner, bm.mid, bm.m)
	}, ArgsNone())
	callBound := func(mrb *MrbState, self Value) Value {
		bm := getM(self)
		var blk *RProc
		if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
			blk = b.proc()
		}
		v, err := mrb.callFoundMethod(bm.recv, bm.mid, bm.m, bm.owner, mrb.GetArgs(), blk)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	mCls.DefineMethodV("call", callBound, ArgsAny())
	mrb.AliasMethod(mCls, mrb.Intern("[]"), mrb.Intern("call"))
	mrb.AliasMethod(mCls, mrb.Intern("==="), mrb.Intern("call"))
	mCls.DefineMethodV("to_proc", func(mrb *MrbState, self Value) Value {
		bm := getM(self)
		p := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
			var blk *RProc
			if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
				blk = b.proc()
			}
			v, err := mrb.callFoundMethod(bm.recv, bm.mid, bm.m, bm.owner, mrb.GetArgs(), blk)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		})
		return p.Value()
	}, ArgsNone())
	mCls.DefineMethodV("inspect", func(mrb *MrbState, self Value) Value {
		bm := getM(self)
		return mrb.StrNew(fmt.Sprintf("#<Method: %s#%s>", mrb.ClassName(bm.owner), mrb.Name(bm.mid)))
	}, ArgsNone())
	mrb.AliasMethod(mCls, mrb.Intern("to_s"), mrb.Intern("inspect"))
}
