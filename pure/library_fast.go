// Go versions of the few methods of oruby's own Ruby libraries (gem/stdlib,
// gem/uri) that Rails calls most. The Ruby code stays the reference and
// answers whatever the Go version does not take.
// Port of: (none; the Ruby files named below)

package pure

import "bytes"

// FastFunc answers a call, or returns false to leave it to the Ruby method
// it stands in front of. It must not have changed anything then.
type FastFunc func(mrb *MrbState, self Value, args []Value) (Value, bool)

// DefineFastMethod puts fn in front of c's own Ruby method name and its
// aliases in c: calls with keyword arguments and those fn declines go to the
// Ruby method. aspec is that method's.
func (mrb *MrbState) DefineFastMethod(c *RClass, name string, aspec MrbAspec, fn FastFunc) {
	mid := mrb.Intern(name)
	slow, ok := originClass(c).mt.get(mid)
	if !ok || slow.Proc == nil {
		panic("DefineFastMethod: no Ruby method " + mrb.ClassName(c) + "#" + name)
	}
	mrb.keepProc(c, slow.Proc)
	m := Method{Aspec: aspec, Vis: slow.Vis, name: slow.name, flags: methodFlagFramelessBlock}
	m.Func = func(mrb *MrbState, self Value) Value {
		kw := mrb.KeywordArgsValue()
		if kw.IsNil() {
			if v, ok := fn(mrb, self, mrb.GetArgs()); ok {
				return v
			}
		}
		if mrb.exc != nil {
			return nilValue
		}
		var blk *RProc
		if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
			blk = b.proc()
		}
		v, err := mrb.callFoundMethodKw(self, mid, slow, c, mrb.positionalArgs(), kw, blk)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	var names []MrbSym
	originClass(c).mt.each(func(n MrbSym, old Method) {
		if old.Proc == slow.Proc {
			names = append(names, n)
		}
	})
	for _, n := range names {
		old, _ := originClass(c).mt.get(n)
		m.Vis = old.Vis
		mrb.DefineMethodRaw(c, n, m)
		delete(c.replacedMethods, n) // the same method, not a program's own
	}
}

// keepProc keeps p alive as long as c: Go code holds it, which the
// collector does not see.
func (mrb *MrbState) keepProc(c *RClass, p *RProc) {
	key := mrb.Intern("__fast_procs")
	list := mrb.IVGet(c.Value(), key)
	if list.Type() != MrbTTArray {
		list = mrb.AryNew()
		_ = mrb.IVSet(c.Value(), key, list)
	}
	mrb.AryPush(list, p.Value())
}

// StrNewLike is a new String of s in the encoding of src (a String).
func (mrb *MrbState) StrNewLike(src Value, s []byte) Value {
	enc := src.str().flags & strEncodingMask
	v := mrb.StrNewBytes(s)
	v.str().flags = v.str().flags&^(strEncodingMask|strFlagCRMask) | enc
	return v
}

// DefineConcurrentMapFast is the hit of SynchronizedMapBackend#compute_if_absent
// (concurrent_sync_map.rb): a key that is there needs neither the monitor
// nor the block.
func (mrb *MrbState) DefineConcurrentMapFast(c *RClass) {
	symBackend := mrb.Intern("@backend")
	mrb.DefineFastMethod(c, "compute_if_absent", ArgsReq(1)|ArgsBlock(), func(mrb *MrbState, self Value, args []Value) (Value, bool) {
		h := mrb.IVGet(self, symBackend)
		if h.Type() != MrbTTHash || len(args) != 1 {
			return nilValue, false
		}
		return h.hash().get(mrb, args[0])
	})
}

// forwardCall sends mid to target with the arguments, keywords and block of
// the running Go method.
func (mrb *MrbState) forwardCall(target Value, mid MrbSym) Value {
	mark := len(mrb.argScratch)
	mrb.argScratch = append(append(mrb.argScratch, SymbolValue(mid)), mrb.positionalArgs()...)
	kw := mrb.KeywordArgsValue()
	if !kw.IsNil() && kw.hash().size() == 0 {
		kw = nilValue
	}
	v := objSendVisArgs(mrb, target, false, mrb.argScratch[mark:], kw)
	mrb.argScratch = mrb.argScratch[:mark]
	return v
}

// defineForward defines the public method name of c that calls method on
// what target returns, as define_method would. It reports false, having
// done nothing, when define_method would raise.
func (mrb *MrbState) defineForward(cv, name, method Value, target func(mrb *MrbState, self Value) (Value, error)) bool {
	if t := cv.Type(); t != MrbTTClass && t != MrbTTModule && t != MrbTTSClass ||
		name.Type() != MrbTTSymbol || method.Type() != MrbTTSymbol || mrb.CheckFrozen(cv) != nil {
		return false
	}
	c, mid := cv.class(), method.Sym()
	mrb.DefineMethodRaw(c, name.Sym(), Method{Aspec: ArgsAny(), Func: func(mrb *MrbState, self Value) Value {
		t, err := target(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.forwardCall(t, mid)
	}})
	if err := mrb.methodAdded(c, name.Sym()); err != nil {
		mrb.RaiseError(err)
	}
	return true
}

// DefineDelegateFast makes the methods of a DelegateClass (delegate.rb) Go
// methods: Delegator.__def_forward(klass, method).
func (mrb *MrbState) DefineDelegateFast(delegator *RClass) {
	symGetobj, symObj := mrb.Intern("__getobj__"), mrb.Intern("@delegate_dc_obj")
	mrb.DefineFastMethod(mrb.singletonClassOf(&delegator.RBasic), "__def_forward", ArgsReq(2), func(mrb *MrbState, _ Value, args []Value) (Value, bool) {
		if args[0].Type() != MrbTTClass {
			return nilValue, false
		}
		klass := args[0].class()
		// DelegateClass's own __getobj__, which reads @delegate_dc_obj
		std, ok := originClass(klass).mt.get(symGetobj)
		if !ok || std.Proc == nil {
			return nilValue, false
		}
		if mrb.IVGet(args[0], mrb.Intern("__fast_procs")).IsNil() {
			mrb.keepProc(klass, std.Proc)
		}
		return args[1], mrb.defineForward(args[0], args[1], args[1], func(mrb *MrbState, self Value) (Value, error) {
			m, owner := mrb.FindMethod(mrb.ClassOf(self), symGetobj)
			if m.Proc == std.Proc {
				// nil is also what an unset variable gives: __getobj__ raises
				if obj := mrb.IVGet(self, symObj); !obj.IsNil() {
					return obj, nil
				}
			}
			return mrb.callFoundMethod(self, symGetobj, m, owner, nil, nil)
		})
	})
}

// DefineForwardableFast makes the methods def_delegator defines
// (forwardable.rb) Go methods: Forwardable.__def_forward(klass, name, get,
// accessor, method).
func (mrb *MrbState) DefineForwardableFast(forwardable *RClass) {
	mrb.DefineFastMethod(mrb.singletonClassOf(&forwardable.RBasic), "__def_forward", ArgsReq(5), func(mrb *MrbState, _ Value, args []Value) (Value, bool) {
		accessor := args[3]
		if accessor.Type() != MrbTTString || !isPlainIvarName(accessor.str().bytes()) {
			return nilValue, false
		}
		iv := mrb.InternBytes(accessor.str().bytes())
		return args[1], mrb.defineForward(args[0], args[1], args[4], func(mrb *MrbState, self Value) (Value, error) {
			return mrb.IVGet(self, iv), nil
		})
	})
}

// isPlainIvarName reports whether b is @ and an ASCII identifier.
func isPlainIvarName(b []byte) bool {
	if len(b) < 2 || b[0] != '@' || b[1] >= '0' && b[1] <= '9' {
		return false
	}
	for _, c := range b[1:] {
		if c != '_' && (c < '0' || c > '9') && (c|0x20 < 'a' || c|0x20 > 'z') {
			return false
		}
	}
	return true
}

// DefinePathnameFast is Pathname#to_s, #hash and #== (pathname.rb).
func (mrb *MrbState) DefinePathnameFast(c *RClass) {
	symPath := mrb.Intern("@path")
	path := func(mrb *MrbState, v Value) (Value, bool) {
		p := mrb.IVGet(v, symPath)
		return p, p.Type() == MrbTTString && mrb.ClassOf(p) == mrb.stringClass
	}
	mrb.DefineFastMethod(c, "to_s", ArgsNone(), func(mrb *MrbState, self Value, _ []Value) (Value, bool) {
		p, ok := path(mrb, self)
		if !ok {
			return nilValue, false
		}
		return mrb.StrNewLike(p, p.str().bytes()), true
	})
	mrb.DefineFastMethod(c, "hash", ArgsNone(), func(mrb *MrbState, self Value, _ []Value) (Value, bool) {
		p, ok := path(mrb, self)
		if !ok {
			return nilValue, false
		}
		v, err := mrb.FuncallArgv(p, mrb.sym.hash, nil, nil)
		if err != nil {
			mrb.RaiseError(err)
		}
		return v, err == nil
	})
	mrb.DefineFastMethod(c, "==", ArgsReq(1), func(mrb *MrbState, self Value, args []Value) (Value, bool) {
		if !mrb.ObjIsKindOf(args[0], c) {
			return falseValue, true
		}
		p, ok := path(mrb, self)
		q, ok2 := path(mrb, args[0])
		if !ok || !ok2 || (p.str().flags|q.str().flags)&strEncodingMask != 0 {
			return nilValue, false
		}
		return BoolValue(bytes.Equal(p.str().bytes(), q.str().bytes())), true
	})
}

// DefineTypeMapFast is PG::TypeMapByClass#lookup_coder (goext/pg/types.rb):
// the coder of the value's class, or of the first of its ancestors that has
// one.
func (mrb *MrbState) DefineTypeMapFast(byClass *RClass) {
	symCoders, symClass := mrb.Intern("@coders"), mrb.Intern("class")
	mrb.DefineFastMethod(byClass, "lookup_coder", ArgsReq(1), func(mrb *MrbState, self Value, args []Value) (Value, bool) {
		coders := mrb.IVGet(self, symCoders)
		if coders.Type() != MrbTTHash || len(args) != 1 {
			return nilValue, false
		}
		if m, _ := mrb.FindMethod(mrb.ClassOf(args[0]), symClass); m.special != methodObjClass {
			return nilValue, false
		}
		h, c := coders.hash(), mrb.ObjClass(args[0])
		if v, ok := h.get(mrb, c.Value()); ok {
			return v, true
		}
		for _, k := range mrb.Ancestors(c) {
			if v, ok := h.get(mrb, k.Value()); ok {
				return v, true
			}
		}
		return nilValue, true
	})
}
