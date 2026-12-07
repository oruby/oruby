package pure

import "fmt"

func (mrb *MrbState) initStruct() {
	sc := mrb.DefineClass("Struct", mrb.objectClass)
	mrb.IncludeModule(sc, mrb.enumerableModule)
	membersSym := mrb.Intern("__members__")

	sc.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		memberList, err := mrb.ConstGet(mrb.ObjClass(self), membersSym)
		if err != nil {
			return mrb.RaiseError(err)
		}
		members := RArraySlice(memberList)
		vals := mrb.GetArgs()
		if len(vals) > len(members) {
			return mrb.Raise(mrb.argumentError, "struct size differs")
		}
		for i, name := range members {
			val := nilValue
			if i < len(vals) {
				val = vals[i]
			}
			_ = mrb.IVSet(self, mrb.symArg(name), val)
		}
		return self
	}, ArgsAny())

	sc.DefineClassMethodV("new", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		var className string
		start := 0
		if len(args) > 0 && args[0].IsString() {
			className = args[0].String()
			start = 1
		}
		members := make([]MrbSym, 0, len(args)-start)
		memberVals := make([]Value, 0, len(args)-start)
		for _, a := range args[start:] {
			sym := mrb.symArg(a)
			members = append(members, sym)
			memberVals = append(memberVals, SymbolValue(sym))
		}

		// a subclass of the receiver: Struct, or a Struct subclass whose
		// class methods the new class inherits (Faraday::Options)
		parent := self.class()
		if parent == nil {
			parent = sc
		}
		sub := mrb.newClass(parent)
		mrb.DefineMethodRaw(mrb.singletonClassOf(&sub.RBasic), mrb.Intern("new"), Method{Func: classNew, Aspec: ArgsAny(), special: methodClassNew, flags: methodFlagNeedsFrame})
		if className != "" {
			mrb.ConstSet(parent, mrb.Intern(className), sub.Value())
		}
		mrb.ConstSet(sub, membersSym, mrb.AryNewFromValues(memberVals...))

		sub.DefineClassMethodV("members", func(mrb *MrbState, self Value) Value {
			v, _ := mrb.ConstGet(self.class(), membersSym)
			return mrb.AryNewFromValues(RArraySlice(v)...)
		}, ArgsNone())

		for _, sym := range members {
			s := sym
			name := mrb.Name(s)
			sub.DefineMethodV(name, func(mrb *MrbState, self Value) Value {
				return mrb.IVGet(self, s)
			}, ArgsNone())
			sub.DefineMethodV(name+"=", func(mrb *MrbState, self Value) Value {
				v := mrb.GetArgsFirst()
				_ = mrb.IVSet(self, s, v)
				return v
			}, ArgsReq(1))
		}

		sub.DefineMethodV("members", func(mrb *MrbState, self Value) Value {
			return mrb.AryNewFromValues(memberVals...)
		}, ArgsNone())

		sub.DefineMethodV("[]", func(mrb *MrbState, self Value) Value {
			k := mrb.GetArgsFirst()
			if k.IsInt() {
				idx := int(k.Int())
				if idx < 0 {
					idx += len(members)
				}
				if idx < 0 || idx >= len(members) {
					return mrb.Raisef(mrb.indexError, "offset %d too large for struct(size:%d)", idx, len(members))
				}
				return mrb.IVGet(self, members[idx])
			}
			return mrb.IVGet(self, mrb.symArg(k))
		}, ArgsReq(1))

		sub.DefineMethodV("[]=", func(mrb *MrbState, self Value) Value {
			k, v := mrb.GetArgs2()
			if k.IsInt() {
				idx := int(k.Int())
				if idx < 0 {
					idx += len(members)
				}
				if idx < 0 || idx >= len(members) {
					return mrb.Raisef(mrb.indexError, "offset %d too large for struct(size:%d)", idx, len(members))
				}
				_ = mrb.IVSet(self, members[idx], v)
				return v
			}
			_ = mrb.IVSet(self, mrb.symArg(k), v)
			return v
		}, ArgsReq(2))

		sub.DefineMethodV("to_a", func(mrb *MrbState, self Value) Value {
			out := make([]Value, len(members))
			for i, sym := range members {
				out[i] = mrb.IVGet(self, sym)
			}
			return mrb.AryNewFromValues(out...)
		}, ArgsNone())

		sub.DefineMethodV("to_h", func(mrb *MrbState, self Value) Value {
			h := mrb.HashNew()
			for _, sym := range members {
				mrb.HashSet(h, SymbolValue(sym), mrb.IVGet(self, sym))
			}
			return h
		}, ArgsNone())

		sub.DefineMethodV("each", func(mrb *MrbState, self Value) Value {
			blk := mrb.GetArgsBlock()
			for _, sym := range members {
				if _, err := mrb.Yield(blk, mrb.IVGet(self, sym)); err != nil {
					return mrb.RaiseError(err)
				}
			}
			return self
		}, ArgsNone())

		sub.DefineMethodV("==", func(mrb *MrbState, self Value) Value {
			other := mrb.GetArgsFirst()
			if self.Class() != other.Class() {
				return FalseValue()
			}
			for _, sym := range members {
				eq, err := mrb.Funcall(mrb.IVGet(self, sym), "==", mrb.IVGet(other, sym))
				if err != nil || !eq.Truthy() {
					return FalseValue()
				}
			}
			return TrueValue()
		}, ArgsReq(1))

		sub.DefineMethodV("inspect", func(mrb *MrbState, self Value) Value {
			return mrb.StrNew(fmt.Sprintf("#<struct %s>", mrb.ClassName(self.Class())))
		}, ArgsNone())

		if blk := mrb.GetArgsBlock(); !blk.IsNil() {
			if _, err := mrb.CallProcUnder(blk.proc(), sub.Value(), sub, []Value{sub.Value()}); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return sub.Value()
	}, ArgsAny())
}
