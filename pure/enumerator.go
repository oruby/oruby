package pure

type enumeratorData struct {
	obj  Value
	mid  MrbSym
	args []Value
	gen  *RProc
}

func (e *enumeratorData) gcMark(mark func(Value)) {
	mark(e.obj)
	for _, a := range e.args {
		mark(a)
	}
	if e.gen != nil {
		mark(e.gen.Value())
	}
}

func (mrb *MrbState) initEnumerator() {
	enumCls := mrb.DefineClass("Enumerator", mrb.objectClass)
	mrb.IncludeModule(enumCls, mrb.enumerableModule)
	MrbSetInstanceTT(enumCls, MrbTTCData)

	yielderCls := mrb.DefineClassUnder(enumCls, "Yielder", mrb.objectClass)
	yieldFn := func(mrb *MrbState, self Value) Value {
		blk := mrb.GetIV(self, "@blk")
		if blk.IsNil() {
			return nilValue
		}
		v, err := mrb.Yield(blk, mrb.GetArgs()...)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	yielderCls.DefineMethodV("yield", yieldFn, ArgsAny())
	mrb.AliasMethod(yielderCls, mrb.Intern("<<"), mrb.Intern("yield"))

	enumCls.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		blk := mrb.GetArgsBlock()
		d := &enumeratorData{}
		if blk.Type() == MrbTTProc {
			d.gen = blk.proc()
		} else if len(args) >= 1 {
			d.obj = args[0]
			d.mid = mrb.Intern("each")
			if len(args) >= 2 {
				d.mid = mrb.symArg(args[1])
			}
			if len(args) > 2 {
				d.args = append([]Value(nil), args[2:]...)
			}
		}
		mrb.DataSetInterface(self, d)
		return self
	}, ArgsAny())

	getEnum := func(self Value) *enumeratorData {
		d, _ := mrb.DataGetInterface(self).(*enumeratorData)
		return d
	}

	enumEach := func(mrb *MrbState, self Value, blk Value) Value {
		d := getEnum(self)
		if d == nil {
			return self
		}
		if d.gen != nil {
			y := mrb.allocObject(yielderCls)
			_ = mrb.SetIV(y, "@blk", blk)
			if _, err := mrb.CallProc(d.gen, y, []Value{y}, nil); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		}
		var bp *RProc
		if blk.Type() == MrbTTProc {
			bp = blk.proc()
		}
		v, err := mrb.FuncallArgv(d.obj, d.mid, d.args, bp)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}

	enumCls.DefineMethodV("each", func(mrb *MrbState, self Value) Value {
		blk := mrb.GetArgsBlock()
		if blk.Type() != MrbTTProc {
			return self
		}
		return enumEach(mrb, self, blk)
	}, ArgsNone())

	enumCls.DefineMethodV("with_index", func(mrb *MrbState, self Value) Value {
		idx := int64(0)
		if a := mrb.GetArgs(); len(a) > 0 && a[0].IsInt() {
			idx = a[0].Int()
		}
		blk := mrb.GetArgsBlock()
		if blk.Type() != MrbTTProc {
			obj := mrb.allocObject(enumCls)
			mrb.DataSetInterface(obj, &enumeratorData{
				obj:  self,
				mid:  mrb.Intern("with_index"),
				args: []Value{IntValue(idx)},
			})
			return obj
		}
		cb := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
			args := mrb.GetArgs()
			var item Value
			if len(args) == 1 {
				item = args[0]
			} else {
				item = mrb.aryValue(args)
			}
			r, err := mrb.Yield(blk, item, IntValue(idx))
			idx++
			if err != nil {
				return mrb.RaiseError(err)
			}
			return r
		})
		return enumEach(mrb, self, cb.Value())
	}, ArgsOpt(1))

	toEnum := func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		mid := mrb.Intern("each")
		var rest []Value
		if len(args) >= 1 {
			mid = mrb.symArg(args[0])
		}
		if len(args) > 1 {
			rest = append([]Value(nil), args[1:]...)
		}
		obj := mrb.allocObject(enumCls)
		mrb.DataSetInterface(obj, &enumeratorData{obj: self, mid: mid, args: rest})
		return obj
	}
	mrb.DefineMethodV(mrb.kernelModule, "to_enum", toEnum, ArgsAny())
	mrb.DefineMethodV(mrb.kernelModule, "enum_for", toEnum, ArgsAny())

	// iterators called without a block return an Enumerator over the same
	// call, as MRI's, so chains such as each_with_index.map work; the Hash
	// ones only without arguments (transform_keys(mapping) needs no block)
	enumWithoutBlock := func(c *RClass, withArgs bool, names ...string) {
		for _, name := range names {
			mid := mrb.Intern(name)
			m, ok := c.mt.m[mid]
			if !ok || m.Func == nil {
				continue
			}
			inner := m.Func
			m.Func = func(mrb *MrbState, self Value) Value {
				if mrb.iterBlock().Type() != MrbTTProc {
					args := mrb.GetArgs()
					if withArgs || len(args) == 0 {
						obj := mrb.allocObject(enumCls)
						mrb.DataSetInterface(obj, &enumeratorData{obj: self, mid: mid, args: append([]Value(nil), args...)})
						return obj
					}
				}
				return inner(mrb, self)
			}
			mrb.DefineMethodRaw(c, mid, m)
		}
	}
	// initialize_copy, private as in MRI: Kernel's does nothing; String's,
	// Array's and Hash's replace the contents, for a subclass's
	// initialize_copy that calls super (ActiveSupport::SafeBuffer). dup
	// copies the contents itself and skips the built-in ones.
	mrb.DefineMethodRaw(mrb.kernelModule, mrb.sym.initializeCopy, Method{
		Func: func(mrb *MrbState, self Value) Value { return self }, Aspec: ArgsReq(1),
		Vis: VisPrivate, special: methodInitCopyNop})
	mrb.DefineMethodRaw(mrb.kernelModule, mrb.Intern("initialize_dup"), Method{
		Func: func(mrb *MrbState, self Value) Value {
			other := mrb.GetArgsFirst()
			if m, _ := mrb.FindMethod(mrb.ClassOf(self), mrb.sym.initializeCopy); m.Defined() && m.special != methodInitCopyNop {
				if _, err := mrb.FuncallArgv(self, mrb.sym.initializeCopy, []Value{other}, nil); err != nil {
					return mrb.RaiseError(err)
				}
			}
			return self
		}, Aspec: ArgsReq(1), Vis: VisPrivate, special: methodInitCopyNop})
	mrb.DefineMethodRaw(mrb.kernelModule, mrb.Intern("initialize_clone"), Method{
		Func: func(mrb *MrbState, self Value) Value {
			other := mrb.GetArgsFirst()
			if m, _ := mrb.FindMethod(mrb.ClassOf(self), mrb.sym.initializeCopy); m.Defined() && m.special != methodInitCopyNop {
				if _, err := mrb.FuncallArgv(self, mrb.sym.initializeCopy, []Value{other}, nil); err != nil {
					return mrb.RaiseError(err)
				}
			}
			return self
		}, Aspec: ArgsReq(1) | ArgsKey(1, false), Vis: VisPrivate, special: methodInitCopyNop})
	for _, c := range []*RClass{mrb.stringClass, mrb.arrayClass, mrb.hashClass} {
		if m, ok := c.mt.m[mrb.Intern("replace")]; ok {
			m.Vis = VisPrivate
			m.special = methodInitCopyNop
			mrb.DefineMethodRaw(c, mrb.sym.initializeCopy, m)
		}
	}
	enumWithoutBlock(mrb.arrayClass, true, "each_with_index", "map", "collect", "flat_map", "filter_map",
		"group_by", "sort_by", "sort_by!", "reverse_each")
	enumWithoutBlock(mrb.hashClass, false, "each", "each_pair", "transform_keys", "transform_keys!", "transform_values",
		"transform_values!", "reject!")
	enumWithoutBlock(mrb.integerClass, true, "times", "upto", "downto")
	enumWithoutBlock(mrb.rangeClass, true, "each")
	mrb.initEnumeratorLazy(enumCls, yielderCls)
}
