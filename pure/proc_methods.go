// Ruby methods of Proc.
// Port of: src/proc.c, mrbgems/mruby-proc-ext

package pure

import (
	"slices"
	"strings"
	"unsafe"
)

func (mrb *MrbState) initProc() {
	pc := mrb.procClass
	mrb.DefineClassMethodV(pc, "new", func(mrb *MrbState, self Value) Value {
		blk := mrb.GetArgsBlock()
		if blk.Type() != MrbTTProc {
			blk = callerBlock(mrb)
			escapeValue(blk)
		}
		if blk.Type() != MrbTTProc {
			return mrb.Raise(mrb.argumentError, "tried to create Proc object without a block")
		}
		if c := self.class(); c != pc { // a subclass: a copy of that class
			v := objCopyBasic(mrb, blk)
			v.basic().setClass(c)
			if m, _ := mrb.FindMethod(c, mrb.sym.initialize); m.rubyCode() {
				if _, err := mrb.FuncallArgvKw(v, mrb.sym.initialize, mrb.positionalArgs(), mrb.GetArgsKw(), blk.proc()); err != nil {
					return mrb.RaiseError(err)
				}
			}
			return v
		}
		return blk
	}, ArgsAny())
	// a dup or clone equals its original: the same code in the same env
	same := func(a, b *RProc) bool {
		return a == b || a.irep == b.irep && a.env == b.env && a.aot == b.aot && a.symMid == b.symMid && a.curry == b.curry && a.strict() == b.strict() && slices.Equal(a.refinements, b.refinements) &&
			*(*unsafe.Pointer)(unsafe.Pointer(&a.fn)) == *(*unsafe.Pointer)(unsafe.Pointer(&b.fn))
	}
	equal := func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		return BoolValue(o.Type() == MrbTTProc && same(self.proc(), o.proc()))
	}
	mrb.DefineMethodV(pc, "==", equal, ArgsReq(1))
	mrb.DefineMethodV(pc, "eql?", equal, ArgsReq(1))
	mrb.DefineMethodV(pc, "hash", func(mrb *MrbState, self Value) Value {
		p := self.proc()
		h := uintptr(unsafe.Pointer(p.irep))*31 ^ uintptr(unsafe.Pointer(p.env)) ^ uintptr(*(*unsafe.Pointer)(unsafe.Pointer(&p.fn)))*17 ^ uintptr(p.symMid)
		return IntValue(int64(h) & (1<<61 - 1))
	}, ArgsNone())
	// #<Proc:0x... file:line (lambda)>. Port of: proc.c (rb_block_to_s)
	inspect := func(mrb *MrbState, self Value) Value {
		p := self.proc()
		s := strings.TrimSuffix(mrb.anyToS(self), ">")
		if p.symMid != 0 {
			s += "(" + "&" + mrb.inspectString(SymbolValue(p.symMid)) + ")"
		} else if loc := methodSourceLocation(mrb, Method{Proc: p}); loc.Type() == MrbTTArray {
			s += " " + mrb.String(loc.ary().slice()[0]) + ":" + mrb.String(loc.ary().slice()[1])
		}
		if p.strict() || p.symMid != 0 {
			s += " (lambda)"
		}
		return mrb.StrNew(s + ">")
	}
	mrb.DefineMethodV(pc, "inspect", inspect, ArgsNone())
	mrb.DefineMethodV(pc, "to_s", inspect, ArgsNone())
	sc := mrb.singletonClassOf(&pc.RBasic)
	newSym := mrb.Intern("new")
	m, _ := sc.mt.get(newSym)
	m.flags |= methodFlagNeedsFrame
	mrb.DefineMethodRaw(sc, newSym, m)
	call := func(mrb *MrbState, self Value) Value {
		if self.Type() != MrbTTProc {
			return mrb.Raise(mrb.typeError, "wrong argument type (expected Proc)")
		}
		p := self.proc()
		var blk *RProc
		if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
			blk = b.proc()
		}
		// the arguments go to a new frame above this one: no copy needed
		v, err := mrb.CallProcKw(p, procSelf(p), mrb.positionalArgs(), mrb.KeywordArgsValue(), blk)
		if err != nil {
			// a break/return out of a lambda or targeting this frame ends here;
			// a non-local return targeting an enclosing frame must keep unwinding.
			if re, ok := err.(*RubyError); ok && re.exc.tt == MrbTTBreak {
				b := (*RBreak)(unsafePointer(re.exc))
				if p.strict() || b.ciIndex >= mrb.c.ci {
					return b.val
				}
			}
			return mrb.RaiseError(err)
		}
		return v
	}
	mrb.DefineMethodRaw(pc, mrb.Intern("call"), Method{Func: call, Aspec: ArgsAny(), special: methodProcCall})
	mrb.DefineMethodRaw(pc, mrb.Intern("[]"), Method{Func: call, Aspec: ArgsAny(), special: methodProcCall})
	mrb.DefineMethodRaw(pc, mrb.Intern("yield"), Method{Func: call, Aspec: ArgsAny(), special: methodProcCall})
	mrb.DefineMethodRaw(pc, mrb.Intern("==="), Method{Func: call, Aspec: ArgsAny(), special: methodProcCall})
	mrb.DefineMethodV(pc, "to_proc", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	// Proc#binding: the binding where the block was made (Kernel#binding of
	// that frame), so eval(code, blk.binding) sees its locals and self
	mrb.DefineMethodV(pc, "binding", func(mrb *MrbState, self Value) Value {
		escapeValue(self)
		obj := mrb.allocObject(mrb.bindingClass)
		mrb.DataSetInterface(obj, mrb.procBinding(self.proc()))
		return obj
	}, ArgsNone())
	mrb.DefineMethodV(pc, "lambda?", func(mrb *MrbState, self Value) Value {
		return BoolValue(self.proc().strict() || self.proc().symMid != 0)
	}, ArgsNone())
	procArity := func(mrb *MrbState, p *RProc) int64 {
		var a MrbAspec
		switch {
		case p.curry != nil:
			return -1
		case p.symMid != 0:
			return -2
		case p.aot != nil && p.aot.sig.Known:
			a = MrbAspec(p.aot.sig.Aspec)
		case p.irep != nil && len(p.irep.Iseq) >= 4 && Opcode(p.irep.Iseq[0]) == OpENTER:
			a = MrbAspec(uint32(p.irep.Iseq[1])<<16 | uint32(p.irep.Iseq[2])<<8 | uint32(p.irep.Iseq[3]))
		default:
			if m, ok := procMethod(mrb, p); ok {
				return methodArity(mrb, m)
			}
			return -1
		}
		req := a.req() + a.post()
		// a lambda's required keywords count as one more required argument,
		// optional ones (or **rest) alone make it variable: rb_proc_min_max_arity
		variable := a.rest() != 0 || (p.strict() && a.opt() > 0)
		if p.strict() && (a.key() != 0 || a.kdict() != 0) {
			if procHasKeyreq(mrb, p) {
				req++
			} else if none := p.aot != nil && p.aot.sig != nil && p.aot.sig.Known && strings.Contains(p.aot.sig.Params, "nokey:") ||
				p.irep != nil && irepNoKeywords(mrb, p.irep); !none {
				variable = true
			}
		}
		if variable {
			return int64(-req - 1)
		}
		return int64(req)
	}
	mrb.DefineMethodV(pc, "arity", func(mrb *MrbState, self Value) Value {
		return IntValue(procArity(mrb, self.proc()))
	}, ArgsNone())
	mrb.DefineMethodV(pc, "curry", func(mrb *MrbState, self Value) Value {
		p := self.proc()
		selfArity := int(procArity(mrb, p))
		absArity := func(a int) int {
			if a < 0 {
				return -a - 1
			}
			return a
		}
		n := absArity(selfArity)
		args := mrb.positionalArgs()
		if len(args) > 0 && !args[0].IsNil() {
			iv, err := mrb.convertType(args[0], MrbTTInteger, "Integer", "to_int")
			if err != nil {
				return mrb.RaiseError(err)
			}
			n = int(iv.Int())
		}
		isLambda := p.strict() || p.symMid != 0
		if isLambda {
			minReq := absArity(selfArity)
			if selfArity < 0 {
				maxArity := 0
				hasRest := false
				var params Value
				if p.symMid != 0 {
					hasRest = true
				} else if p.aot != nil && p.aot.sig.Known {
					params = aotParameters(mrb, p.aot.sig.Params)
				} else if m, ok := procMethod(mrb, p); ok {
					params = methodParameters(mrb, m)
				} else {
					params = methodParameters(mrb, Method{Proc: p})
				}
				if params.Type() == MrbTTArray {
					for _, pr := range params.ary().slice() {
						if pa := pr.ary().slice(); len(pa) > 0 {
							switch mrb.Name(pa[0].Sym()) {
							case "rest", "keyrest":
								hasRest = true
							case "req", "opt":
								maxArity++
							}
						}
					}
				}
				if n < minReq || (!hasRest && n > maxArity) {
					if !hasRest && maxArity != minReq {
						return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected %d..%d)", n, minReq, maxArity)
					}
					return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected %d)", n, minReq)
				}
			} else if n != selfArity {
				return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected %d)", n, selfArity)
			}
		} else if n < 0 {
			n = 0
		}
		return mrb.newCurriedProc(p, n, nil)
	}, ArgsOpt(1))
	mrb.DefineMethodV(pc, "parameters", func(mrb *MrbState, self Value) Value {
		p := self.proc()
		var out Value
		if p.symMid != 0 {
			pair := func(kind string) Value { return mrb.aryValue([]Value{SymbolValue(mrb.Intern(kind))}) }
			return mrb.aryValue([]Value{pair("req"), pair("rest")})
		}
		if p.aot != nil && p.aot.sig.Known {
			out = aotParameters(mrb, p.aot.sig.Params)
		} else if m, ok := procMethod(mrb, p); ok {
			out = methodParameters(mrb, m)
		} else {
			out = methodParameters(mrb, Method{Proc: p})
		}
		if !p.strict() {
			// a proc's required parameters are optional (MRI's rb_proc_parameters)
			req, opt := SymbolValue(mrb.Intern("req")), SymbolValue(mrb.Intern("opt"))
			for _, pair := range out.ary().slice() {
				if pa := pair.ary().slice(); len(pa) > 0 && pa[0] == req {
					pa[0] = opt
				}
			}
		}
		return out
	}, ArgsNone())
	mrb.DefineMethodV(pc, "source_location", func(mrb *MrbState, self Value) Value {
		return methodSourceLocation(mrb, Method{Proc: self.proc()})
	}, ArgsNone())
}

// procHasKeyreq: p has a required keyword parameter
func procHasKeyreq(mrb *MrbState, p *RProc) bool {
	if p.aot != nil && p.aot.sig.Known {
		return strings.Contains(p.aot.sig.Params, "keyreq:")
	}
	if p.irep == nil {
		return false
	}
	for _, kv := range irepKeywords(mrb, p.irep, 1<<30) {
		if kv.ary().slice()[0] == SymbolValue(mrb.Intern("keyreq")) {
			return true
		}
	}
	return false
}

// newCurriedProc allocates a native curried Proc wrapping orig with arity and
// already-supplied arguments given.
func (mrb *MrbState) newCurriedProc(orig *RProc, arity int, given []Value) Value {
	cp := &curriedProc{orig: orig, given: given, arity: arity}
	p := mrb.procAlloc(nil)
	p.curry = cp
	if orig.strict() || orig.symMid != 0 {
		p.flags |= procStrict
	}
	p.fn = func(mrb *MrbState, _ Value) Value {
		pos := mrb.positionalArgs()
		g := len(cp.given)
		args := make([]Value, g+len(pos))
		copy(args, cp.given)
		copy(args[g:], pos)
		if len(args) < cp.arity {
			return mrb.newCurriedProc(cp.orig, cp.arity, args)
		}
		var blk *RProc
		if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
			blk = b.proc()
		}
		v, err := mrb.CallProcKw(cp.orig, procSelf(cp.orig), args, mrb.KeywordArgsValue(), blk)
		if err != nil {
			if re, ok := err.(*RubyError); ok && re.exc.tt == MrbTTBreak {
				b := (*RBreak)(unsafePointer(re.exc))
				if cp.orig.strict() || b.ciIndex >= mrb.c.ci {
					return b.val
				}
			}
			return mrb.RaiseError(err)
		}
		return v
	}
	return p.Value()
}
