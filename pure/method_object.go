package pure

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unsafe"
)

type unboundMethodData struct {
	owner *RClass
	mid   MrbSym
	m     Method
	// from is the class the method was looked up in (instance_method's
	// receiver), where super_method continues; nil for unbind's
	from *RClass
	// table is the class that has the method, for an alias of an inherited
	// one; owner is then the class it is from
	table *RClass
	// at is the module's place among the ancestors that super_method found
	// it at (an iclass), or nil: a module can be there more than once
	at *RClass
}

func (u *unboundMethodData) gcMark(mark func(Value)) {
	if u.owner != nil {
		mark(u.owner.Value())
	}
	if u.table != nil {
		mark(u.table.Value())
	}
	if u.from != nil {
		mark(u.from.Value())
	}
	if u.at != nil {
		mark(u.at.Value())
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
	table *RClass // as unboundMethodData.table
	at    *RClass // as unboundMethodData.at
}

func (b *boundMethodData) gcMark(mark func(Value)) {
	mark(b.recv)
	if b.table != nil {
		mark(b.table.Value())
	}
	if b.owner != nil {
		mark(b.owner.Value())
	}
	if b.at != nil {
		mark(b.at.Value())
	}
	if b.m.Proc != nil {
		mark(b.m.Proc.Value())
	}
}

// methodPlace is where a super in a method of owner goes on from: at, if it
// is among recv's ancestors, else owner's first place there.
func (mrb *MrbState) methodPlace(recv Value, owner, at *RClass) *RClass {
	if owner == nil {
		return nil
	}
	if owner.tt != MrbTTModule {
		return originClass(owner)
	}
	var first *RClass
	for c := mrb.ClassOf(recv); c != nil; c = c.super {
		if at != nil && c == at {
			return at
		}
		if first == nil && c.tt == MrbTTIClass && c.Class() == owner {
			first = c
			if at == nil {
				break
			}
		}
	}
	if first == nil {
		return originClass(owner)
	}
	return first
}

// placeOf is owner, where a method lookup ended, if that is a module's place.
func placeOf(owner *RClass) *RClass {
	if owner != nil && owner.tt == MrbTTIClass {
		return owner
	}
	return nil
}

// procMethod is the method a Method#to_proc proc calls.
func procMethod(mrb *MrbState, p *RProc) (Method, bool) {
	if p.fn == nil || p.aot != nil || !p.hasGenericIV {
		return Method{}, false
	}
	v := mrb.IVGet(p.Value(), mrb.Intern("__method"))
	if v.IsNil() {
		return Method{}, false
	}
	bm, ok := mrb.DataGetInterface(v).(*boundMethodData)
	if !ok {
		return Method{}, false
	}
	return bm.m, true
}

// aotBodySig is the signature of a compiled define_method body, else nil.
func (m *Method) aotBodySig() *AotSig {
	if m.Proc == nil || m.Proc.aot == nil || m.Proc.aot.sig == nil || !m.Proc.aot.sig.Known {
		return nil
	}
	return m.Proc.aot.sig
}

func methodArity(mrb *MrbState, m Method) int64 {
	if m.Proc != nil {
		if of, ok := procMethod(mrb, m.Proc); ok {
			return methodArity(mrb, of) // define_method(name, &method.to_proc)
		}
	}
	var as MrbAspec
	body := m.aotBodySig()
	if m.Proc != nil && m.Proc.irep != nil {
		ir := m.Proc.irep
		if len(ir.Iseq) < 4 || Opcode(ir.Iseq[0]) != OpENTER {
			return 0
		}
		as = MrbAspec(uint32(ir.Iseq[1])<<16 | uint32(ir.Iseq[2])<<8 | uint32(ir.Iseq[3]))
	} else if body != nil {
		as = MrbAspec(body.Aspec)
	} else {
		as = m.Aspec
	}
	req := as.req() + as.post()
	variable := as.rest() != 0 || as.opt() > 0
	// required keywords count as one more required argument, optional ones
	// alone make it variable, as Proc#arity's
	if as.key() != 0 || as.kdict() != 0 {
		var required, none, known bool
		switch {
		case body != nil:
			known = true
			required = strings.Contains(body.Params, "keyreq:")
			none = strings.Contains(body.Params, "nokey:")
		case m.aot != nil && m.aot.sigKnown:
			known = true
			required = strings.Contains(m.aot.params, "keyreq:")
			none = strings.Contains(m.aot.params, "nokey:")
		case m.Proc != nil && m.Proc.irep != nil:
			known = true
			required = procHasKeyreq(mrb, m.Proc)
			none = irepNoKeywords(mrb, m.Proc.irep)
		}
		if required {
			req++
		} else if known && !none {
			variable = true
		}
	}
	if variable {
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
	if m.Proc != nil {
		if of, ok := procMethod(mrb, m.Proc); ok {
			return methodParameters(mrb, of)
		}
	}
	if m.aot != nil && m.aot.sigKnown {
		return aotParameters(mrb, m.aot.params)
	}
	if body := m.aotBodySig(); body != nil {
		return aotParameters(mrb, body.Params)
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
	// then, as mruby's mrb_proc_parameters reads OP_ENTER's registers: the
	// keyword dictionary (with keywords or **), the block, a named block's
	// copy of it, and the keywords
	kidx := -1
	if as.key() != 0 || as.kdict() != 0 {
		kidx = idx
		idx++
	}
	bidx := idx
	if as.kdict() != 0 {
		idx = kidx
		if kidx < len(lv) && mrb.Name(lv[kidx]) == "**nil" {
			out = append(out, mrb.aryValue([]Value{SymbolValue(mrb.Intern("nokey"))}))
		} else {
			add("keyrest")
		}
	}
	if as&1 != 0 && m.Proc != nil {
		idx = bidx + 1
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
	for _, c := range []*RClass{umCls, mCls} {
		mrb.UndefMethod(mrb.singletonClassOf(&c.RBasic), mrb.sym.new)
		c.DefineClassMethodV("allocate", func(mrb *MrbState, self Value) Value {
			return mrb.Raisef(mrb.typeError, "allocator undefined for %s", mrb.ClassName(self.class()))
		}, ArgsNone())
	}

	newUnboundFrom := func(owner *RClass, mid MrbSym, m Method, from *RClass) Value {
		obj := mrb.allocObject(umCls)
		mrb.DataSetInterface(obj, &unboundMethodData{owner: owner, mid: mid, m: m, from: from, table: from.aliasTable(owner, mid)})
		return obj
	}
	// getM and getUM are the data of a bound and an unbound method
	getM := func(self Value) *boundMethodData {
		d, _ := mrb.DataGetInterface(self).(*boundMethodData)
		return d
	}
	getUM := func(self Value) *unboundMethodData {
		d, _ := mrb.DataGetInterface(self).(*unboundMethodData)
		return d
	}
	// newUnboundAt and newBoundAt are a method that a lookup found in owner,
	// a class or a module's place, where its super goes on from
	newUnboundAt := func(owner *RClass, mid MrbSym, m Method, from *RClass) Value {
		u := newUnboundFrom(realOwner(owner), mid, m, from)
		getUM(u).at = placeOf(owner)
		return u
	}
	newUnbound := func(owner *RClass, mid MrbSym, m Method) Value {
		return newUnboundFrom(owner, mid, m, nil)
	}
	newBound := func(recv Value, owner *RClass, mid MrbSym, m Method) Value {
		obj := mrb.allocObject(mCls)
		mrb.DataSetInterface(obj, &boundMethodData{recv: recv, owner: owner, mid: mid, m: m, table: mrb.ClassOf(recv).aliasTable(owner, mid)})
		return obj
	}

	newBoundAt := func(recv Value, owner *RClass, mid MrbSym, m Method) Value {
		b := newBound(recv, realOwner(owner), mid, m)
		getM(b).at = placeOf(owner)
		return b
	}

	// Module#instance_method, Module#public_instance_method
	mc := mrb.moduleClass
	mrb.DefineMethodV(mc, "instance_method", func(mrb *MrbState, self Value) Value {
		mid, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		m, owner := mrb.FindMethod(self.class(), mid)
		if !m.Defined() {
			return mrb.RaiseError(mrb.undefinedMethodErr(self.class(), mid))
		}
		return newUnboundAt(owner, mid, m, self.class())
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "public_instance_method", func(mrb *MrbState, self Value) Value {
		mid, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		m, owner := mrb.FindMethod(self.class(), mid)
		if !m.Defined() {
			return mrb.RaiseError(mrb.undefinedMethodErr(self.class(), mid))
		}
		if m.Vis != VisPublic {
			return mrb.RaiseError(mrb.inaccessibleMethodErr(self.class(), mid, m.Vis))
		}
		return newUnboundAt(owner, mid, m, self.class())
	}, ArgsReq(1))

	// a method that only respond_to_missing? knows: calls go to method_missing
	namedClass := func(self Value) *RClass {
		c := mrb.ClassOf(self)
		if c.tt == MrbTTSClass && self.Type() != MrbTTClass && emptySingleton(mrb, c, mrb.ObjClass(self)) {
			return mrb.ObjClass(self) // MRI has no singleton class there
		}
		return c
	}
	missing := func(mrb *MrbState, self Value, mid MrbSym, all bool) Value {
		cls := mrb.ClassOf(self)
		if hook, _ := mrb.FindMethod(cls, mrb.sym.respondToMissing); hook.Defined() && hook.special != methodRespondMissingFalse {
			ok, err := mrb.FuncallArgv(self, mrb.sym.respondToMissing, []Value{SymbolValue(mid), BoolValue(all)}, nil)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if ok.Truthy() {
				return newBound(self, mrb.ObjClass(self), mid, Method{Func: func(mrb *MrbState, self Value) Value {
					var blk *RProc
					if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
						blk = b.proc()
					}
					args := append([]Value{SymbolValue(mid)}, mrb.positionalArgs()...)
					v, err := mrb.FuncallArgvKw(self, mrb.sym.methodMissing, args, mrb.GetArgsKw(), blk)
					if err != nil {
						return mrb.RaiseError(err)
					}
					return v
				}, Aspec: ArgsAny()})
			}
		}
		return mrb.RaiseError(mrb.undefinedMethodErr(namedClass(self), mid))
	}

	// Kernel#method, Kernel#public_method
	k := mrb.kernelModule
	mrb.DefineMethodV(k, "method", func(mrb *MrbState, self Value) Value {
		mid, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		m, owner := mrb.FindMethod(mrb.ClassOf(self), mid)
		if !m.Defined() {
			return missing(mrb, self, mid, true)
		}
		return newBoundAt(self, owner, mid, m)
	}, ArgsReq(1))
	mrb.DefineMethodV(k, "public_method", func(mrb *MrbState, self Value) Value {
		mid, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		m, owner := mrb.FindMethod(mrb.ClassOf(self), mid)
		if !m.Defined() {
			return missing(mrb, self, mid, false)
		}
		if m.Vis != VisPublic {
			return mrb.RaiseError(mrb.inaccessibleMethodErr(namedClass(self), mid, m.Vis))
		}
		return newBoundAt(self, owner, mid, m)
	}, ArgsReq(1))

	// Kernel#singleton_method: a method of the singleton class or of a module
	// the object was extended with, not a superclass's
	mrb.DefineMethodV(k, "singleton_method", func(mrb *MrbState, self Value) Value {
		mid, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		if sc := mrb.ClassOf(self); sc.tt == MrbTTSClass {
			m, owner := mrb.FindMethod(sc, mid)
			for c := sc; m.Defined() && c != nil && (c == sc || c.tt == MrbTTIClass); c = c.super {
				if c == owner {
					return newBoundAt(self, owner, mid, m)
				}
			}
		}
		return mrb.RaiseError(mrb.errorf(mrb.nameError, "undefined singleton method '%s' for '%s'", mrb.Name(mid), mrb.inspectString(self)))
	}, ArgsReq(1))

	// bindError is the TypeError of binding um to obj, or nil
	bindError := func(mrb *MrbState, um *unboundMethodData, obj Value) error {
		if um.owner == nil || um.owner.tt == MrbTTModule || mrb.IsKindOf(obj, um.owner) {
			return nil
		}
		if um.owner.tt == MrbTTSClass {
			return mrb.errorf(mrb.typeError, "singleton method called for a different object")
		}
		return mrb.errorf(mrb.typeError, "bind argument must be an instance of %s", mrb.ClassName(um.owner))
	}

	// UnboundMethod methods
	umCls.DefineMethodV("name", func(mrb *MrbState, self Value) Value {
		return SymbolValue(getUM(self).mid)
	}, ArgsNone())
	umCls.DefineMethodV("original_name", func(mrb *MrbState, self Value) Value {
		return SymbolValue(cmp.Or(getUM(self).m.name, getUM(self).mid))
	}, ArgsNone())
	umCls.DefineMethodV("owner", func(mrb *MrbState, self Value) Value {
		if o := cmp.Or(getUM(self).table, getUM(self).owner); o != nil {
			return o.Value()
		}
		return nilValue
	}, ArgsNone())
	umCls.DefineMethodV("arity", func(mrb *MrbState, self Value) Value {
		return IntValue(methodArity(mrb, getUM(self).m))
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
		if err := bindError(mrb, um, obj); err != nil {
			return mrb.RaiseError(err)
		}
		b := newBound(obj, um.owner, um.mid, um.m)
		getM(b).at = placeOf(mrb.methodPlace(obj, um.owner, um.at))
		return b
	}, ArgsReq(1))
	umCls.DefineMethodV("bind_call", func(mrb *MrbState, self Value) Value {
		um := getUM(self)
		args := mrb.positionalArgs()
		if len(args) == 0 {
			return mrb.RaiseError(mrb.argnumErrorRange(0, 1, -1))
		}
		obj := args[0]
		if err := bindError(mrb, um, obj); err != nil {
			return mrb.RaiseError(err)
		}
		var blk *RProc
		if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
			blk = b.proc()
		}
		// keywords stay keywords (GetArgs would make them a positional Hash)
		v, err := mrb.callFoundMethodKw(obj, um.mid, um.m, mrb.methodPlace(obj, um.owner, um.at), args[1:], mrb.GetArgsKw(), blk)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsAny())
	umCls.DefineMethodV("inspect", func(mrb *MrbState, self Value) Value {
		um := getUM(self)
		return mrb.StrNew(fmt.Sprintf("#<UnboundMethod: %s#%s>", mrb.ClassName(cmp.Or(um.table, um.owner)), mrb.Name(um.mid)))
	}, ArgsNone())
	mrb.AliasMethod(umCls, mrb.Intern("to_s"), mrb.Intern("inspect"))

	// Method methods

	// the same method: the same code, whatever name it was looked up by
	// (a Go function is its closure: the accessors of two attributes differ)
	codeOf := func(m Method) unsafe.Pointer {
		switch {
		case m.aot != nil:
			return unsafe.Pointer(m.aot)
		case m.Proc != nil && m.Proc.irep != nil:
			return unsafe.Pointer(m.Proc.irep)
		case m.Proc != nil:
			return unsafe.Pointer(m.Proc)
		}
		return *(*unsafe.Pointer)(unsafe.Pointer(&m.Func))
	}
	sameCode := func(a, b Method) bool { return codeOf(a) == codeOf(b) }
	bmEq := func(mrb *MrbState, self Value) Value {
		a, b := getM(self), getM(mrb.GetArgsFirst())
		return BoolValue(b != nil && a.recv.Identical(b.recv) && a.owner == b.owner && sameCode(a.m, b.m))
	}
	umEq := func(mrb *MrbState, self Value) Value {
		a, b := getUM(self), getUM(mrb.GetArgsFirst())
		return BoolValue(b != nil && a.owner == b.owner && sameCode(a.m, b.m))
	}
	for _, name := range []string{"==", "eql?"} {
		mCls.DefineMethodV(name, bmEq, ArgsReq(1))
		umCls.DefineMethodV(name, umEq, ArgsReq(1))
	}
	mHash := func(owner *RClass, m Method, recv Value) Value {
		h := int64(uintptr(codeOf(m)))*1000003 ^ int64(classIDOf(owner))<<20
		if b := recv.basic(); b != nil {
			h ^= int64(mrb.ObjID(recv)) * 31
		} else if recv.IsInt() {
			h ^= recv.Int() * 31
		}
		return IntValue(h & (1<<61 - 1))
	}
	mCls.DefineMethodV("hash", func(mrb *MrbState, self Value) Value {
		return mHash(getM(self).owner, getM(self).m, getM(self).recv)
	}, ArgsNone())
	umCls.DefineMethodV("hash", func(mrb *MrbState, self Value) Value {
		return mHash(getUM(self).owner, getUM(self).m, nilValue)
	}, ArgsNone())
	mCls.DefineMethodV("name", func(mrb *MrbState, self Value) Value {
		return SymbolValue(getM(self).mid)
	}, ArgsNone())
	mCls.DefineMethodV("original_name", func(mrb *MrbState, self Value) Value {
		return SymbolValue(cmp.Or(getM(self).m.name, getM(self).mid))
	}, ArgsNone())
	mCls.DefineMethodV("owner", func(mrb *MrbState, self Value) Value {
		if o := cmp.Or(getM(self).table, getM(self).owner); o != nil {
			return o.Value()
		}
		return nilValue
	}, ArgsNone())
	mCls.DefineMethodV("receiver", func(mrb *MrbState, self Value) Value {
		return getM(self).recv
	}, ArgsNone())
	mCls.DefineMethodV("arity", func(mrb *MrbState, self Value) Value {
		return IntValue(methodArity(mrb, getM(self).m))
	}, ArgsNone())
	mCls.DefineMethodV("parameters", func(mrb *MrbState, self Value) Value {
		return methodParameters(mrb, getM(self).m)
	}, ArgsNone())
	mCls.DefineMethodV("source_location", func(mrb *MrbState, self Value) Value {
		return methodSourceLocation(mrb, getM(self).m)
	}, ArgsNone())
	mCls.DefineMethodV("unbind", func(mrb *MrbState, self Value) Value {
		bm := getM(self)
		u := newUnbound(bm.owner, bm.mid, bm.m)
		getUM(u).at = bm.at
		return u
	}, ArgsNone())
	callBound := func(mrb *MrbState, self Value) Value {
		bm := getM(self)
		var blk *RProc
		if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
			blk = b.proc()
		}
		// keywords stay keywords (GetArgs would make them a positional Hash)
		v, err := mrb.callFoundMethodKw(bm.recv, bm.mid, bm.m, mrb.methodPlace(bm.recv, bm.owner, bm.at), mrb.positionalArgs(), mrb.GetArgsKw(), blk)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	mCls.DefineMethodV("call", callBound, ArgsAny())
	mrb.AliasMethod(mCls, mrb.Intern("[]"), mrb.Intern("call"))
	mrb.AliasMethod(mCls, mrb.Intern("==="), mrb.Intern("call"))
	// super_method: the method super would call from this one, or nil
	mCls.DefineMethodV("super_method", func(mrb *MrbState, self Value) Value {
		bm := getM(self)
		m, owner, ok := mrb.superMethodFrom(mrb.ClassOf(bm.recv), bm.owner, bm.at, bm.mid)
		if !ok {
			return nilValue
		}
		return newBoundAt(bm.recv, owner, bm.mid, m)
	}, ArgsNone())
	umCls.DefineMethodV("super_method", func(mrb *MrbState, self Value) Value {
		um := getUM(self)
		from := um.from
		if from == nil {
			from = um.owner
		}
		m, owner, ok := mrb.superMethodFrom(from, um.owner, um.at, um.mid)
		if !ok {
			return nilValue
		}
		return newUnboundAt(owner, um.mid, m, from)
	}, ArgsNone())
	// callM is the bound method called from Go
	callM := func(mrb *MrbState, bm *boundMethodData, args []Value, kw Value, blk *RProc) (Value, error) {
		return mrb.callFoundMethodKw(bm.recv, bm.mid, bm.m, mrb.methodPlace(bm.recv, bm.owner, bm.at), args, kw, blk)
	}
	argsBlock := func(mrb *MrbState) *RProc {
		if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
			return b.proc()
		}
		return nil
	}
	lambda := func(mrb *MrbState, keep []Value, f MrbFuncV) Value {
		p := mrb.ProcNewFunc(f)
		p.flags |= procStrict
		v := p.Value()
		// the GC does not see what a Go closure uses
		if err := mrb.IVSet(v, mrb.Intern("__held"), mrb.AryNewFrom(keep)); err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	mCls.DefineMethodV("to_proc", func(mrb *MrbState, self Value) Value {
		p := lambda(mrb, nil, func(mrb *MrbState, _ Value) Value {
			v, err := callM(mrb, getM(self), mrb.positionalArgs(), mrb.GetArgsKw(), argsBlock(mrb))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		})
		// Proc#arity and #parameters answer from it (procMethod)
		if err := mrb.IVSet(p, mrb.Intern("__method"), self); err != nil {
			return mrb.RaiseError(err)
		}
		return p
	}, ArgsNone())
	// Method#curry
	var curry func(mrb *MrbState, self Value, n int, given []Value) Value
	curry = func(mrb *MrbState, self Value, n int, given []Value) Value {
		return lambda(mrb, append([]Value{self}, given...), func(mrb *MrbState, _ Value) Value {
			args := append(slices.Clone(given), mrb.positionalArgs()...)
			if kw := mrb.GetArgsKw(); kw.Type() == MrbTTHash && kw.hash().size() > 0 {
				args = append(args, mrb.hashDup(kw)) // keywords arrive as a Hash
			}
			if len(args) < n {
				return curry(mrb, self, n, args)
			}
			v, err := callM(mrb, getM(self), args, nilValue, argsBlock(mrb))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		})
	}
	mCls.DefineMethodV("curry", func(mrb *MrbState, self Value) Value {
		m := getM(self).m
		arity := int(methodArity(mrb, m))
		n, lo, hi := arity, arity, arity
		if arity < 0 {
			lo = -arity - 1
			n, hi = lo, 0
			kw := 0 // keywords, as a Hash, are one more optional argument
			for _, p := range methodParameters(mrb, m).ary().slice() {
				switch mrb.Name(p.ary().slice()[0].Sym()) {
				case "rest":
					hi = -1
				case "req", "opt":
					if hi >= 0 {
						hi++
					}
				case "key", "keyreq", "keyrest":
					kw = 1
				}
			}
			if hi >= 0 {
				hi += kw
			}
		}
		if args := mrb.positionalArgs(); len(args) > 0 && !args[0].IsNil() {
			i, err := mrb.convertType(args[0], MrbTTInteger, "Integer", "to_int")
			if err != nil {
				return mrb.RaiseError(err)
			}
			if n = int(i.Int()); n < lo || hi >= 0 && n > hi {
				return mrb.RaiseError(mrb.argnumErrorRange(n, lo, hi))
			}
		}
		return curry(mrb, self, n, nil)
	}, ArgsOpt(1))
	// Method#>> and #<<: a lambda that calls first and gives its result to next
	compose := func(selfFirst bool) MrbFuncV {
		return func(mrb *MrbState, self Value) Value {
			g := mrb.GetArgsFirst()
			call := mrb.Intern("call")
			if g.Type() != MrbTTProc && !mrb.RespondTo(g, call) {
				return mrb.Raise(mrb.typeError, "callable object is expected")
			}
			callG := func(mrb *MrbState, args []Value, kw Value, blk *RProc) (Value, error) {
				return mrb.FuncallArgvKw(g, call, args, kw, blk)
			}
			return lambda(mrb, []Value{self, g}, func(mrb *MrbState, _ Value) Value {
				args, kw, blk := slices.Clone(mrb.positionalArgs()), mrb.GetArgsKw(), argsBlock(mrb)
				var v Value
				var err error
				if selfFirst {
					if v, err = callM(mrb, getM(self), args, kw, blk); err == nil {
						v, err = callG(mrb, []Value{v}, nilValue, nil)
					}
				} else if v, err = callG(mrb, args, kw, blk); err == nil {
					v, err = callM(mrb, getM(self), []Value{v}, nilValue, nil)
				}
				if err != nil {
					return mrb.RaiseError(err)
				}
				return v
			})
		}
	}
	mCls.DefineMethodV(">>", compose(true), ArgsReq(1))
	mCls.DefineMethodV("<<", compose(false), ArgsReq(1))
	mCls.DefineMethodV("inspect", func(mrb *MrbState, self Value) Value {
		bm := getM(self)
		return mrb.StrNew(fmt.Sprintf("#<Method: %s#%s>", mrb.ClassName(cmp.Or(bm.table, bm.owner)), mrb.Name(bm.mid)))
	}, ArgsNone())
	mrb.AliasMethod(mCls, mrb.Intern("to_s"), mrb.Intern("inspect"))
}

// aliasTable is the class in c's lookup chain that has mid as an alias of
// owner's method, or nil when there is none.
func (c *RClass) aliasTable(owner *RClass, mid MrbSym) *RClass {
	for k := c; k != nil; k = k.super {
		if k.mt != nil && k.mt.aliased[mid] == owner && owner != nil {
			return realOwner(k)
		}
	}
	return nil
}

// superMethodFrom finds, in from's lookup chain, the class or included
// module owner (at its place at, if known) and then mid above it
// (Method#super_method).
func (mrb *MrbState) superMethodFrom(from, owner, at *RClass, mid MrbSym) (Method, *RClass, bool) {
	if at != nil && at.super != nil {
		m, o := mrb.FindMethod(at.super, mid)
		return m, o, m.Defined()
	}
	for c := from; c != nil; c = c.super {
		if c != owner && realOwner(c) != owner {
			continue
		}
		if c == owner && owner.flags&classIsPrepended != 0 {
			// a prepended class's methods are in its origin, below the
			// prepended modules: lookup above the head would find them again
			continue
		}
		if c.super == nil {
			return Method{}, nil, false
		}
		m, o := mrb.FindMethod(c.super, mid)
		return m, o, m.Defined()
	}
	return Method{}, nil, false
}
