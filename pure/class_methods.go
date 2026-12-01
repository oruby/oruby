// Ruby methods of Module and Class.
// Port of: src/class.c

package pure

func (mrb *MrbState) initModuleAndClass() {
	// Module
	mc := mrb.moduleClass
	mrb.DefineMethodV(mc, "name", func(mrb *MrbState, self Value) Value {
		c := self.class()
		if c.name == "" {
			return nilValue
		}
		return mrb.StrNew(c.name)
	}, ArgsNone())
	mrb.DefineMethodV(mc, "to_s", modToS, ArgsNone())
	mrb.DefineMethodV(mc, "inspect", modToS, ArgsNone())
	mrb.DefineMethodV(mc, "===", func(mrb *MrbState, self Value) Value {
		return BoolValue(mrb.IsKindOf(mrb.GetArgsFirst(), self.class()))
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "==", objEqual, ArgsReq(1))
	mrb.DefineMethodV(mc, "<", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst().Class()
		if self.class() == o {
			return falseValue
		}
		return BoolValue(mrb.includes(self.class(), o))
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "<=", func(mrb *MrbState, self Value) Value {
		return BoolValue(mrb.includes(self.class(), mrb.GetArgsFirst().Class()))
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "include", func(mrb *MrbState, self Value) Value {
		for _, m := range mrb.GetArgs() {
			if m.Type() != MrbTTModule {
				return mrb.Raise(mrb.typeError, "wrong argument type (expected Module)")
			}
			mrb.IncludeModule(self.class(), m.class())
			if _, err := mrb.Funcall(m, "included", self); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodV(mc, "included", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsAny())
	mrb.DefineMethodV(mc, "prepend", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		for i := len(args) - 1; i >= 0; i-- {
			m := args[i]
			if m.Type() != MrbTTModule {
				return mrb.Raise(mrb.typeError, "wrong argument type (expected Module)")
			}
			if _, err := mrb.Funcall(m, "prepend_features", self); err != nil {
				return mrb.RaiseError(err)
			}
			if _, err := mrb.Funcall(m, "prepended", self); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodV(mc, "prepend_features", func(mrb *MrbState, self Value) Value {
		t := mrb.GetArgsFirst()
		if t.Type() != MrbTTClass && t.Type() != MrbTTModule && t.Type() != MrbTTSClass {
			return mrb.Raise(mrb.typeError, "wrong argument type (expected Class or Module)")
		}
		mrb.PrependModule(t.class(), self.class())
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "prepended", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsAny())
	mrb.DefineMethodV(mc, "extend_object", func(mrb *MrbState, self Value) Value {
		obj := mrb.GetArgsFirst()
		sc, err := mrb.SingletonClass(obj)
		if err != nil {
			return mrb.RaiseError(err)
		}
		mrb.IncludeModule(sc, self.class())
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "extended", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsAny())
	mrb.DefineMethodV(mc, "include?", func(mrb *MrbState, self Value) Value {
		m := mrb.GetArgsFirst().Class()
		return BoolValue(self.class() != m && mrb.includes(self.class(), m))
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "ancestors", func(mrb *MrbState, self Value) Value {
		var out []Value
		for _, c := range mrb.Ancestors(self.class()) {
			out = append(out, c.Value())
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(mc, "attr_reader", modAttrReader, ArgsAny())
	mrb.DefineMethodV(mc, "attr_writer", modAttrWriter, ArgsAny())
	mrb.DefineMethodV(mc, "attr_accessor", func(mrb *MrbState, self Value) Value {
		modAttrReader(mrb, self)
		return modAttrWriter(mrb, self)
	}, ArgsAny())
	mrb.DefineMethodV(mc, "attr", modAttrReader, ArgsAny())
	mrb.DefineMethodV(mc, "const_get", func(mrb *MrbState, self Value) Value {
		v, err := mrb.ConstGet(self.class(), mrb.symArg(mrb.GetArgsFirst()))
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsArg(1, 1))
	mrb.DefineMethodV(mc, "const_set", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		mrb.ConstSet(self.class(), mrb.symArg(a[0]), a[1])
		return a[1]
	}, ArgsReq(2))
	mrb.DefineMethodV(mc, "const_defined?", func(mrb *MrbState, self Value) Value {
		return BoolValue(!mrb.constGetOpt(self.class(), mrb.symArg(mrb.GetArgsFirst())).IsUndef())
	}, ArgsArg(1, 1))
	mrb.DefineMethodV(mc, "instance_methods", func(mrb *MrbState, self Value) Value {
		seen := map[MrbSym]bool{}
		var out []Value
		for k := self.class(); k != nil; k = k.super {
			if k.mt == nil {
				continue
			}
			for mid, m := range k.mt.m {
				if !seen[mid] {
					seen[mid] = true
					if m.Defined() && m.Vis != VisPrivate {
						out = append(out, SymbolValue(mid))
					}
				}
			}
			if a := mrb.GetArgsFirst(); a.IsFalse() {
				break
			}
		}
		return mrb.aryValue(out)
	}, ArgsOpt(1))
	mrb.DefineMethodV(mc, "method_defined?", func(mrb *MrbState, self Value) Value {
		m, _ := mrb.FindMethod(self.class(), mrb.symArg(mrb.GetArgsFirst()))
		return BoolValue(m.Defined() && m.Vis != VisPrivate)
	}, ArgsArg(1, 1))
	mrb.DefineMethodV(mc, "define_method", modDefineMethod, ArgsArg(1, 1))
	mrb.DefineMethodV(mc, "undef_method", func(mrb *MrbState, self Value) Value {
		for _, a := range mrb.GetArgs() {
			mid := mrb.symArg(a)
			if m, _ := mrb.FindMethod(self.class(), mid); !m.Defined() {
				return mrb.RaiseError(mrb.errorf(mrb.nameError, "undefined method '%s' for class '%s'", mrb.Name(mid), mrb.ClassName(self.class())))
			}
			mrb.UndefMethod(self.class(), mid)
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodV(mc, "remove_method", func(mrb *MrbState, self Value) Value {
		for _, a := range mrb.GetArgs() {
			if err := mrb.RemoveMethod(self.class(), mrb.symArg(a)); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodV(mc, "alias_method", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if err := mrb.AliasMethod(self.class(), mrb.symArg(a[0]), mrb.symArg(a[1])); err != nil {
			return mrb.RaiseError(err)
		}
		return a[0]
	}, ArgsReq(2))
	mrb.DefineMethodV(mc, "private", func(mrb *MrbState, self Value) Value { return modSetVis(mrb, self, VisPrivate) }, ArgsAny())
	mrb.DefineMethodV(mc, "public", func(mrb *MrbState, self Value) Value { return modSetVis(mrb, self, VisPublic) }, ArgsAny())
	mrb.DefineMethodV(mc, "protected", func(mrb *MrbState, self Value) Value { return modSetVis(mrb, self, VisProtected) }, ArgsAny())
	mrb.DefineMethodV(mc, "private_constant", func(mrb *MrbState, self Value) Value { return self }, ArgsAny())
	mrb.DefineMethodV(mc, "deprecate_constant", func(mrb *MrbState, self Value) Value { return self }, ArgsAny())
	mrb.DefineMethodV(mc, "autoload", func(mrb *MrbState, self Value) Value {
		name, file := mrb.GetArgs2()
		mrb.SetAutoload(self.class(), mrb.symArg(name), file.String())
		return nilValue
	}, ArgsReq(2))
	mrb.DefineMethodV(mc, "autoload?", func(mrb *MrbState, self Value) Value {
		if p, ok := mrb.GetAutoload(self.class(), mrb.symArg(mrb.GetArgsFirst())); ok {
			return mrb.StrNew(p)
		}
		return nilValue
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "private_class_method", func(mrb *MrbState, self Value) Value {
		sc := mrb.singletonClassOf(self.basic())
		for _, a := range mrb.GetArgs() {
			mid := mrb.symArg(a)
			m, _ := mrb.FindMethod(sc, mid)
			if m.undef && self.Type() == MrbTTModule {
				if im, ok := self.class().mt.m[mid]; ok && !im.undef {
					im.Vis = VisPrivate
					mrb.DefineMethodRaw(sc, mid, im)
					continue
				}
			}
			if m.undef {
				return mrb.RaiseError(mrb.errorf(mrb.nameError, "undefined method '%s' for class '%s'", mrb.Name(mid), mrb.ClassName(sc)))
			}
			m.Vis = VisPrivate
			mrb.DefineMethodRaw(sc, mid, m)
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodV(mc, "public_class_method", func(mrb *MrbState, self Value) Value {
		modSetVis(mrb, mrb.singletonClassOf(self.basic()).Value(), VisPublic)
		return self
	}, ArgsAny())
	mrb.DefineMethodV(mc, "module_function", func(mrb *MrbState, self Value) Value {
		for _, a := range mrb.GetArgs() {
			mid := mrb.symArg(a)
			m, _ := mrb.FindMethod(self.class(), mid)
			mrb.DefineMethodRaw(mrb.singletonClassOf(self.basic()), mid, m)
		}
		return nilValue
	}, ArgsAny())
	mrb.DefineMethodV(mc, "class_eval", objInstanceEval, ArgsAny())
	mrb.DefineMethodV(mc, "module_eval", objInstanceEval, ArgsAny())

	// Class
	cc := mrb.classClass
	mrb.DefineMethodRaw(cc, mrb.Intern("new"), Method{Func: classNew, Aspec: ArgsAny(), special: methodClassNew, needsFrame: true})
	mrb.DefineMethodV(cc, "allocate", func(mrb *MrbState, self Value) Value { return mrb.allocObject(self.class()) }, ArgsNone())
	mrb.DefineMethodV(cc, "superclass", func(mrb *MrbState, self Value) Value {
		s := realClass(self.class().super)
		if s == nil {
			return nilValue
		}
		return s.Value()
	}, ArgsNone())
	mrb.DefineMethodV(cc, "inherited", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsReq(1))
	mrb.DefineClassMethodV(cc, "new", func(mrb *MrbState, self Value) Value {
		super := mrb.objectClass
		if a := mrb.GetArgs(); len(a) > 0 {
			super = a[0].Class()
		}
		c := mrb.newClass(super)
		if blk := mrb.GetArgsBlock(); !blk.IsNil() {
			if _, err := mrb.CallProcUnder(blk.proc(), c.Value(), c, nil); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return c.Value()
	}, ArgsOpt(1))
	mrb.DefineClassMethodV(mc, "new", func(mrb *MrbState, self Value) Value {
		m := mrb.newModule()
		if blk := mrb.GetArgsBlock(); !blk.IsNil() {
			if _, err := mrb.CallProcUnder(blk.proc(), m.Value(), m, nil); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return m.Value()
	}, ArgsNone())

}

func modToS(mrb *MrbState, self Value) Value { return mrb.StrNew(mrb.ClassName(self.class())) }

func modAttrReader(mrb *MrbState, self Value) Value {
	c := self.class()
	for _, a := range mrb.GetArgs() {
		name := mrb.Name(mrb.symArg(a))
		iv := mrb.Intern("@" + name)
		mrb.DefineMethodRaw(c, mrb.Intern(name), Method{
			Func:    func(mrb *MrbState, self Value) Value { return mrb.IVGet(self, iv) },
			Aspec:   ArgsNone(),
			special: methodAttrReader, attr: iv,
		})
	}
	return nilValue
}

func modAttrWriter(mrb *MrbState, self Value) Value {
	c := self.class()
	for _, a := range mrb.GetArgs() {
		name := mrb.Name(mrb.symArg(a))
		iv := mrb.Intern("@" + name)
		mrb.DefineMethodRaw(c, mrb.Intern(name+"="), Method{
			Func: func(mrb *MrbState, self Value) Value {
				v := mrb.GetArgsFirst()
				if err := mrb.IVSet(self, iv, v); err != nil {
					return mrb.RaiseError(err)
				}
				return v
			},
			Aspec:   ArgsReq(1),
			special: methodAttrWriter, attr: iv,
		})
	}
	return nilValue
}

func modDefineMethod(mrb *MrbState, self Value) Value {
	a := mrb.GetArgs()
	mid := mrb.symArg(a[0])
	var body Value
	if len(a) > 1 {
		body = a[1]
	} else {
		body = mrb.GetArgsBlock()
	}
	if body.Type() != MrbTTProc {
		return mrb.Raise(mrb.argumentError, "tried to create Proc object without a block")
	}
	p := *body.proc()
	p.flags |= procStrict | procMethodBody
	mrb.DefineMethodRaw(self.class(), mid, Method{Proc: &p})
	return SymbolValue(mid)
}

func modSetVis(mrb *MrbState, self Value, vis uint8) Value {
	args := mrb.GetArgs()
	for _, a := range args {
		names := []Value{a}
		if a.Type() == MrbTTArray {
			names = a.ary().a
		}
		for _, n := range names {
			mid := mrb.symArg(n)
			m, _ := mrb.FindMethod(self.class(), mid)
			if !m.Defined() {
				return mrb.RaiseError(mrb.errorf(mrb.nameError, "undefined method '%s' for class '%s'", mrb.Name(mid), mrb.ClassName(self.class())))
			}
			m.Vis = vis
			mrb.DefineMethodRaw(self.class(), mid, m)
		}
	}
	// a bare `private` (default visibility for later defs) is not tracked
	// yet: see DESIGN.md
	if len(args) == 1 {
		return args[0]
	}
	return nilValue
}

func classNew(mrb *MrbState, self Value) Value {
	c := self.class()
	obj := mrb.allocObject(c)
	var blk *RProc
	if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
		blk = b.proc()
	}
	args := append([]Value(nil), mrb.frameArgs(mrb.goFrame())...)
	ci := mrb.goFrame()
	if ci.kw {
		kw := mrb.c.stack[ci.base+mrb.kwIndex(ci)]
		if kw.Type() == MrbTTHash && kw.hash().size() > 0 {
			args = append(args, kw)
		}
	}
	if _, err := mrb.FuncallArgv(obj, mrb.sym.initialize, args, blk); err != nil {
		return mrb.RaiseError(err)
	}
	return obj
}
