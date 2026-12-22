package pure

import "sync"

var setGemOnce sync.Once

func (mrb *MrbState) initSet() {
	setGemOnce.Do(func() {
		LazyGem("set", func(_ *MrbState) any { return nil })
	})

	sc := mrb.DefineClass("Set", mrb.objectClass)
	mrb.IncludeModule(sc, mrb.enumerableModule)

	getHash := func(mrb *MrbState, self Value) Value {
		h := mrb.GetIV(self, "@hash")
		if h.Type() != MrbTTHash {
			h = mrb.HashNew()
			_ = mrb.SetIV(self, "@hash", h)
		}
		return h
	}

	sc.DefineClassMethodV("[]", func(mrb *MrbState, self Value) Value {
		s, err := mrb.Funcall(self, "new", mrb.AryNewFrom(mrb.GetArgs()))
		if err != nil {
			return mrb.RaiseError(err)
		}
		return s
	}, ArgsAny())

	sc.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		h := mrb.HashNew()
		_ = mrb.SetIV(self, "@hash", h)
		args := mrb.GetArgs()
		if len(args) > 0 && !args[0].IsNil() {
			blk := mrb.GetArgsBlock()
			_, err := mrb.Funcall(args[0], "each")
			_ = err
			var items []Value
			if args[0].Type() == MrbTTArray {
				items = args[0].ary().a
			} else {
				arr, err := mrb.Funcall(args[0], "to_a")
				if err != nil {
					return mrb.RaiseError(err)
				}
				items = RArraySlice(arr)
			}
			for _, it := range items {
				if !blk.IsNil() {
					var yerr error
					it, yerr = mrb.Yield(blk, it)
					if yerr != nil {
						return mrb.RaiseError(yerr)
					}
				}
				mrb.HashSet(h, it, TrueValue())
			}
		}
		return self
	}, ArgsOpt(1))

	addFn := func(mrb *MrbState, self Value) Value {
		mrb.HashSet(getHash(mrb, self), mrb.GetArgsFirst(), TrueValue())
		return self
	}
	sc.DefineMethodV("add", addFn, ArgsReq(1))
	mrb.AliasMethod(sc, mrb.Intern("<<"), mrb.Intern("add"))
	sc.DefineMethodV("add?", func(mrb *MrbState, self Value) Value {
		h := getHash(mrb, self)
		v := mrb.GetArgsFirst()
		if _, ok := h.hash().get(mrb, v); ok {
			return nilValue
		}
		mrb.HashSet(h, v, TrueValue())
		return self
	}, ArgsReq(1))

	sc.DefineMethodV("delete", func(mrb *MrbState, self Value) Value {
		getHash(mrb, self).hash().delete(mrb, mrb.GetArgsFirst())
		return self
	}, ArgsReq(1))
	sc.DefineMethodV("delete?", func(mrb *MrbState, self Value) Value {
		if _, ok := getHash(mrb, self).hash().delete(mrb, mrb.GetArgsFirst()); ok {
			return self
		}
		return nilValue
	}, ArgsReq(1))
	sc.DefineMethodV("compare_by_identity", func(mrb *MrbState, self Value) Value {
		h := getHash(mrb, self)
		if _, err := mrb.Funcall(h, "compare_by_identity"); err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}, ArgsNone())
	sc.DefineMethodV("compare_by_identity?", func(mrb *MrbState, self Value) Value {
		h := getHash(mrb, self)
		v, err := mrb.Funcall(h, "compare_by_identity?")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsNone())

	incFn := func(mrb *MrbState, self Value) Value {
		_, ok := getHash(mrb, self).hash().get(mrb, mrb.GetArgsFirst())
		return BoolValue(ok)
	}
	sc.DefineMethodV("include?", incFn, ArgsReq(1))
	mrb.AliasMethod(sc, mrb.Intern("member?"), mrb.Intern("include?"))
	mrb.AliasMethod(sc, mrb.Intern("==="), mrb.Intern("include?"))

	sc.DefineMethodV("empty?", func(mrb *MrbState, self Value) Value {
		return BoolValue(getHash(mrb, self).hash().nlive == 0)
	}, ArgsNone())
	sc.DefineMethodV("size", func(mrb *MrbState, self Value) Value {
		return IntValue(int64(getHash(mrb, self).hash().nlive))
	}, ArgsNone())
	mrb.AliasMethod(sc, mrb.Intern("length"), mrb.Intern("size"))
	sc.DefineMethodV("clear", func(mrb *MrbState, self Value) Value {
		getHash(mrb, self).hash().clear()
		return self
	}, ArgsNone())
	sc.DefineMethodV("to_a", func(mrb *MrbState, self Value) Value {
		return mrb.HashKeys(getHash(mrb, self))
	}, ArgsNone())
	sc.DefineMethodV("each", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		for _, kv := range RHashEntries(getHash(mrb, self)) {
			if _, err := mrb.Yield(blk, kv[0]); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsNone())
	sc.DefineMethodV("merge", func(mrb *MrbState, self Value) Value {
		h := getHash(mrb, self)
		arr, err := mrb.Funcall(mrb.GetArgsFirst(), "to_a")
		if err != nil {
			return mrb.RaiseError(err)
		}
		for _, it := range RArraySlice(arr) {
			mrb.HashSet(h, it, TrueValue())
		}
		return self
	}, ArgsReq(1))
	sc.DefineMethodV("subtract", func(mrb *MrbState, self Value) Value {
		h := getHash(mrb, self).hash()
		arr, err := mrb.Funcall(mrb.GetArgsFirst(), "to_a")
		if err != nil {
			return mrb.RaiseError(err)
		}
		for _, it := range RArraySlice(arr) {
			h.delete(mrb, it)
		}
		return self
	}, ArgsReq(1))
	sc.DefineMethodV("delete_if", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.Type() != MrbTTProc {
			return self
		}
		h := getHash(mrb, self).hash()
		for _, kv := range RHashEntries(getHash(mrb, self)) {
			v, err := mrb.Yield(blk, kv[0])
			if err != nil {
				return mrb.RaiseError(err)
			}
			if v.Truthy() {
				h.delete(mrb, kv[0])
			}
		}
		return self
	}, ArgsNone())
	mrb.AliasMethod(sc, mrb.Intern("reject!"), mrb.Intern("delete_if"))
	sc.DefineMethodV("keep_if", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.Type() != MrbTTProc {
			return self
		}
		h := getHash(mrb, self).hash()
		for _, kv := range RHashEntries(getHash(mrb, self)) {
			v, err := mrb.Yield(blk, kv[0])
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !v.Truthy() {
				h.delete(mrb, kv[0])
			}
		}
		return self
	}, ArgsNone())
	mrb.AliasMethod(sc, mrb.Intern("select!"), mrb.Intern("keep_if"))
	newSetFrom := func(mrb *MrbState, self Value) Value {
		obj := mrb.allocObject(sc)
		nh := mrb.hashDup(getHash(mrb, self))
		_ = mrb.SetIV(obj, "@hash", nh)
		return obj
	}
	sc.DefineMethodV("dup", newSetFrom, ArgsNone())
	mrb.AliasMethod(sc, mrb.Intern("clone"), mrb.Intern("dup"))
	setUnion := func(mrb *MrbState, self Value) Value {
		obj := newSetFrom(mrb, self)
		nh := getHash(mrb, obj)
		arr, err := mrb.Funcall(mrb.GetArgsFirst(), "to_a")
		if err != nil {
			return mrb.RaiseError(err)
		}
		for _, it := range RArraySlice(arr) {
			mrb.HashSet(nh, it, TrueValue())
		}
		return obj
	}
	sc.DefineMethodV("|", setUnion, ArgsReq(1))
	mrb.AliasMethod(sc, mrb.Intern("+"), mrb.Intern("|"))
	mrb.AliasMethod(sc, mrb.Intern("union"), mrb.Intern("|"))
	sc.DefineMethodV("-", func(mrb *MrbState, self Value) Value {
		obj := newSetFrom(mrb, self)
		nh := getHash(mrb, obj).hash()
		arr, err := mrb.Funcall(mrb.GetArgsFirst(), "to_a")
		if err != nil {
			return mrb.RaiseError(err)
		}
		for _, it := range RArraySlice(arr) {
			nh.delete(mrb, it)
		}
		return obj
	}, ArgsReq(1))
	mrb.AliasMethod(sc, mrb.Intern("difference"), mrb.Intern("-"))
	sc.DefineMethodV("&", func(mrb *MrbState, self Value) Value {
		obj := mrb.allocObject(sc)
		nh := mrb.HashNew()
		_ = mrb.SetIV(obj, "@hash", nh)
		sh := getHash(mrb, self).hash()
		arr, err := mrb.Funcall(mrb.GetArgsFirst(), "to_a")
		if err != nil {
			return mrb.RaiseError(err)
		}
		for _, it := range RArraySlice(arr) {
			if _, ok := sh.get(mrb, it); ok {
				mrb.HashSet(nh, it, TrueValue())
			}
		}
		return obj
	}, ArgsReq(1))
	mrb.AliasMethod(sc, mrb.Intern("intersection"), mrb.Intern("&"))
	sc.DefineMethodV("subset?", func(mrb *MrbState, self Value) Value {
		other := mrb.GetArgsFirst()
		if !mrb.ObjIsKindOf(other, sc) {
			return mrb.Raise(mrb.argumentError, "value must be a set")
		}
		oh := getHash(mrb, other).hash()
		sh := getHash(mrb, self).hash()
		if sh.nlive > oh.nlive {
			return FalseValue()
		}
		for _, kv := range RHashEntries(getHash(mrb, self)) {
			if _, ok := oh.get(mrb, kv[0]); !ok {
				return FalseValue()
			}
		}
		return TrueValue()
	}, ArgsReq(1))
	sc.DefineMethodV("superset?", func(mrb *MrbState, self Value) Value {
		other := mrb.GetArgsFirst()
		if !mrb.ObjIsKindOf(other, sc) {
			return mrb.Raise(mrb.argumentError, "value must be a set")
		}
		oh := getHash(mrb, other).hash()
		sh := getHash(mrb, self).hash()
		if sh.nlive < oh.nlive {
			return FalseValue()
		}
		for _, kv := range RHashEntries(getHash(mrb, other)) {
			if _, ok := sh.get(mrb, kv[0]); !ok {
				return FalseValue()
			}
		}
		return TrueValue()
	}, ArgsReq(1))
	sc.DefineMethodV("intersect?", func(mrb *MrbState, self Value) Value {
		other := mrb.GetArgsFirst()
		if !mrb.ObjIsKindOf(other, sc) {
			return mrb.Raise(mrb.argumentError, "value must be a set")
		}
		oh := getHash(mrb, other).hash()
		for _, kv := range RHashEntries(getHash(mrb, self)) {
			if _, ok := oh.get(mrb, kv[0]); ok {
				return TrueValue()
			}
		}
		return FalseValue()
	}, ArgsReq(1))
	sc.DefineMethodV("disjoint?", func(mrb *MrbState, self Value) Value {
		other := mrb.GetArgsFirst()
		if !mrb.ObjIsKindOf(other, sc) {
			return mrb.Raise(mrb.argumentError, "value must be a set")
		}
		oh := getHash(mrb, other).hash()
		for _, kv := range RHashEntries(getHash(mrb, self)) {
			if _, ok := oh.get(mrb, kv[0]); ok {
				return FalseValue()
			}
		}
		return TrueValue()
	}, ArgsReq(1))
	sc.DefineMethodV("==", func(mrb *MrbState, self Value) Value {
		other := mrb.GetArgsFirst()
		if !mrb.ObjIsKindOf(other, sc) {
			return FalseValue()
		}
		eq, err := mrb.Funcall(getHash(mrb, self), "==", getHash(mrb, other))
		if err != nil {
			return FalseValue()
		}
		return eq
	}, ArgsReq(1))

	// Enumerable#to_set
	mrb.DefineMethodV(mrb.enumerableModule, "to_set", func(mrb *MrbState, self Value) Value {
		s, err := mrb.Funcall(sc.Value(), "new", self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return s
	}, ArgsOpt(1))
}
