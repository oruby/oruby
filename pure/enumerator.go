package pure

type enumeratorData struct {
	obj  Value
	mid  MrbSym
	args []Value
	gen  *RProc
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
}
