// Ruby methods of BasicObject, Object (Kernel instance methods) and main.
// Port of: src/kernel.c, src/object.c

package pure

import "strings"

func (mrb *MrbState) initObject() {
	bo := mrb.basicObjectClass
	mrb.DefineMethodV(bo, "initialize", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsNone())
	mrb.DefineMethodV(bo, "==", objEqual, ArgsReq(1))
	mrb.DefineMethodV(bo, "equal?", objEqual, ArgsReq(1))
	mrb.DefineMethodV(bo, "!", func(mrb *MrbState, self Value) Value { return BoolValue(!self.Truthy()) }, ArgsNone())
	mrb.DefineMethodV(bo, "!=", objNotEqual, ArgsReq(1))
	mrb.DefineMethodV(bo, "__id__", objID, ArgsNone())
	mrb.DefineMethodV(bo, "__send__", objSend, ArgsAny())
	mrb.DefineMethodV(bo, "instance_eval", objInstanceEval, ArgsAny())
	mrb.DefineMethodV(bo, "__oruby_deconstructed", func(mrb *MrbState, self Value) Value {
		if self.Type() != MrbTTArray {
			return mrb.Raise(mrb.typeError, "deconstruct must return Array")
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(bo, "__oruby_case_equal", func(mrb *MrbState, self Value) Value {
		v, err := mrb.Funcall(self, "===", mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsReq(1))

	k := mrb.kernelModule
	mrb.DefineMethodV(k, "class", func(mrb *MrbState, self Value) Value { return mrb.ObjClass(self).Value() }, ArgsNone())
	mrb.DefineMethodV(k, "singleton_class", func(mrb *MrbState, self Value) Value {
		c, err := mrb.SingletonClass(self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return c.Value()
	}, ArgsNone())
	mrb.DefineMethodV(k, "define_singleton_method", func(mrb *MrbState, self Value) Value {
		sc, err := mrb.SingletonClass(self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return modDefineMethod(mrb, sc.Value())
	}, ArgsArg(1, 1))
	mrb.DefineMethodV(k, "eql?", objEqual, ArgsReq(1))
	mrb.DefineMethodV(k, "===", objCaseEq, ArgsReq(1))
	mrb.DefineMethodV(k, "=~", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsReq(1))
	mrb.DefineMethodV(k, "hash", objID, ArgsNone())
	mrb.DefineMethodV(k, "object_id", objID, ArgsNone())
	mrb.DefineMethodV(k, "send", objSend, ArgsAny())
	mrb.DefineMethodV(k, "public_send", objSend, ArgsAny())
	mrb.DefineMethodV(k, "nil?", func(mrb *MrbState, self Value) Value { return BoolValue(self.IsNil()) }, ArgsNone())
	mrb.DefineMethodV(k, "to_s", func(mrb *MrbState, self Value) Value { return mrb.StrNew(mrb.anyToS(self)) }, ArgsNone())
	mrb.DefineMethodV(k, "inspect", objInspect, ArgsNone())
	mrb.DefineMethodV(k, "is_a?", objIsA, ArgsReq(1))
	mrb.DefineMethodV(k, "kind_of?", objIsA, ArgsReq(1))
	mrb.DefineMethodV(k, "instance_of?", func(mrb *MrbState, self Value) Value {
		return BoolValue(mrb.ObjClass(self) == mrb.GetArgsFirst().Class())
	}, ArgsReq(1))
	mrb.DefineMethodV(k, "respond_to?", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgsFirst()
		var mid MrbSym
		if a.IsSym() {
			mid = a.Sym()
		} else {
			mid = mrb.InternBytes(a.Bytes())
		}
		m, _ := mrb.FindMethod(mrb.ClassOf(self), mid)
		return BoolValue(m.Defined() && m.Vis == VisPublic)
	}, ArgsArg(1, 1))
	mrb.DefineMethodV(k, "frozen?", func(mrb *MrbState, self Value) Value {
		return BoolValue(self.Immediate() || self.basic().frozen)
	}, ArgsNone())
	mrb.DefineMethodV(k, "freeze", func(mrb *MrbState, self Value) Value {
		if b := self.basic(); b != nil {
			b.frozen = true
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(k, "dup", objDup, ArgsNone())
	mrb.DefineMethodV(k, "clone", objDup, ArgsNone())
	mrb.DefineMethodV(k, "itself", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	mrb.DefineMethodV(k, "tap", func(mrb *MrbState, self Value) Value {
		if _, err := mrb.Yield(mrb.GetArgsBlock(), self); err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(k, "then", func(mrb *MrbState, self Value) Value {
		v, err := mrb.Yield(mrb.GetArgsBlock(), self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsNone())
	mrb.DefineMethodV(k, "instance_variable_get", func(mrb *MrbState, self Value) Value {
		return mrb.IVGet(self, mrb.symArg(mrb.GetArgsFirst()))
	}, ArgsReq(1))
	mrb.DefineMethodV(k, "instance_variable_set", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if err := mrb.IVSet(self, mrb.symArg(a[0]), a[1]); err != nil {
			return mrb.RaiseError(err)
		}
		return a[1]
	}, ArgsReq(2))
	mrb.DefineMethodV(k, "instance_variables", func(mrb *MrbState, self Value) Value {
		var out []Value
		if b := self.basic(); b != nil && b.iv != nil {
			for _, s := range b.iv.keys() {
				if strings.HasPrefix(mrb.Name(s), "@") {
					out = append(out, SymbolValue(s))
				}
			}
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(k, "method_missing", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		return mrb.RaiseError(mrb.noMethodErr(self, a[0].Sym()))
	}, ArgsAny())
	mrb.DefineMethodV(k, "extend", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		for i := len(args) - 1; i >= 0; i-- {
			m := args[i]
			if m.Type() != MrbTTModule {
				return mrb.Raise(mrb.typeError, "wrong argument type (expected Module)")
			}
			if _, err := mrb.Funcall(m, "extend_object", self); err != nil {
				return mrb.RaiseError(err)
			}
			if _, err := mrb.Funcall(m, "extended", self); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsAny())
	// BasicObject#method_missing is the default the VM recognises
	mrb.DefineMethodRaw(bo, mrb.Intern("method_missing"), Method{Func: func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		return mrb.RaiseError(mrb.noMethodErr(self, a[0].Sym()))
	}, Aspec: ArgsAny(), Vis: VisPrivate})
	mrb.UndefMethod(k, mrb.Intern("method_missing"))
	delete(k.mt.m, mrb.Intern("method_missing"))

	// main's to_s/inspect
	sc := mrb.singletonClassOf(mrb.topSelf.basic())
	mrb.DefineMethodV(sc, "to_s", func(mrb *MrbState, self Value) Value { return mrb.StrNew("main") }, ArgsNone())
	mrb.DefineMethodV(sc, "inspect", func(mrb *MrbState, self Value) Value { return mrb.StrNew("main") }, ArgsNone())

}

func objEqual(mrb *MrbState, self Value) Value {
	return BoolValue(self.Identical(mrb.GetArgsFirst()))
}

func objNotEqual(mrb *MrbState, self Value) Value {
	v, err := mrb.Funcall(self, "==", mrb.GetArgsFirst())
	if err != nil {
		return mrb.RaiseError(err)
	}
	return BoolValue(!v.Truthy())
}

func objCaseEq(mrb *MrbState, self Value) Value {
	v, err := mrb.Funcall(self, "==", mrb.GetArgsFirst())
	if err != nil {
		return mrb.RaiseError(err)
	}
	return BoolValue(v.Truthy())
}

func objID(mrb *MrbState, self Value) Value {
	if self.Immediate() {
		return IntValue(int64(self.n)*2 + int64(self.Type()))
	}
	return IntValue(int64(uintptr(self.p) >> 3))
}

func objSend(mrb *MrbState, self Value) Value {
	args := mrb.GetArgs()
	if len(args) == 0 {
		return mrb.Raise(mrb.argumentError, "no method name given")
	}
	var blk *RProc
	if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
		blk = b.proc()
	}
	v, err := mrb.FuncallArgv(self, mrb.symArg(args[0]), args[1:], blk)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}

// objInstanceEval runs the block or string with self as receiver and, for a
// class, as the definee (instance_eval / class_eval / module_eval).
func objInstanceEval(mrb *MrbState, self Value) Value {
	tc := self.Class()
	if tc == nil {
		if sc, err := mrb.SingletonClass(self); err == nil {
			tc = sc
		}
	}
	blk := mrb.GetArgsBlock()
	if blk.Type() == MrbTTProc {
		v, err := mrb.CallProcUnder(blk.proc(), self, tc, []Value{self})
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	args := mrb.GetArgs().Slice()
	if len(args) < 1 || len(args) > 3 {
		return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 1..3)", len(args))
	}
	src, filename, line, err := parseEvalArgs(mrb, args)
	if err != nil {
		return mrb.RaiseError(err)
	}
	v, err := mrb.EvalString(src, filename, line, self, tc)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}

func (mrb *MrbState) inspectPush(b *RBasic) bool {
	for _, x := range mrb.inspecting {
		if x == b {
			return false
		}
	}
	mrb.inspecting = append(mrb.inspecting, b)
	return true
}

func (mrb *MrbState) inspectPop() {
	mrb.inspecting = mrb.inspecting[:len(mrb.inspecting)-1]
}

func objInspect(mrb *MrbState, self Value) Value {
	b := self.basic()
	if b == nil || b.iv.len() == 0 || self.Type() != MrbTTObject {
		s, err := mrb.objAsString(self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.StrNewBytes(s)
	}
	if !mrb.inspectPush(b) {
		return mrb.StrNew("#<" + mrb.ClassName(mrb.ObjClass(self)) + ":0x" + hexPtr(self.p) + " ...>")
	}
	defer mrb.inspectPop()
	var sb strings.Builder
	sb.WriteString("#<")
	sb.WriteString(mrb.ClassName(mrb.ObjClass(self)))
	sb.WriteString(":0x")
	sb.WriteString(hexPtr(self.p))
	for i, k := range b.iv.keys() {
		if i == 0 {
			sb.WriteByte(' ')
		} else {
			sb.WriteString(", ")
		}
		sb.WriteString(mrb.Name(k))
		sb.WriteByte('=')
		sb.WriteString(mrb.inspectString(b.iv.vals[i]))
	}
	sb.WriteByte('>')
	return mrb.StrNew(sb.String())
}

func objIsA(mrb *MrbState, self Value) Value {
	c := mrb.GetArgsFirst().Class()
	if c == nil {
		return mrb.Raise(mrb.typeError, "class or module required")
	}
	return BoolValue(mrb.IsKindOf(self, c))
}

func objDup(mrb *MrbState, self Value) Value {
	switch self.Type() {
	case MrbTTString:
		return mrb.StrNewBytes(self.str().b)
	case MrbTTArray:
		return mrb.AryNewFrom(self.ary().a)
	case MrbTTHash:
		return mrb.hashDup(self)
	case MrbTTObject:
		src := self.basic().iv
		v := newObject(mrb.ObjClass(self), src.len())
		if src != nil {
			t := v.obj().iv
			t.shape = src.shape
			t.vals = append(t.vals, src.vals...)
		}
		return v
	}
	return self
}
