package pure

import (
	"slices"
	"strings"
)

func (mrb *MrbState) initStruct() {
	sc := mrb.DefineClass("Struct", mrb.objectClass)
	mrb.IncludeModule(sc, mrb.enumerableModule)
	membersSym := mrb.Intern("__members__")
	kwInitSym := mrb.Intern("__keyword_init__")

	sc.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		memberList, err := mrb.ConstGet(mrb.ObjClass(self), membersSym)
		if err != nil {
			return mrb.RaiseError(err)
		}
		members := RArraySlice(memberList)
		vals := mrb.GetArgs()
		kw := mrb.GetArgsKw()
		kwInit := mrb.constGetOpt(mrb.ObjClass(self), kwInitSym)
		if kwInit.IsTrue() && !kw.IsHash() && len(vals) == 1 && vals[0].IsHash() {
			kw = vals[0] // the members in a Hash
		}
		if kwInit.IsTrue() && !(kw.IsHash() && len(vals) == 1) && len(vals) > 0 {
			return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 0)", len(vals))
		}
		// keywords: keyword_init: true, or (keyword_init unset) the only
		// arguments, as MRI's rb_struct_initialize_m
		if kw.IsHash() && len(vals) == 1 && (kwInit.IsTrue() || kwInit.IsNil()) {
			for _, name := range members {
				_ = mrb.IVSet(self, mrb.symArg(name), nilValue)
			}
			var unknown []string
			for _, k := range RArraySlice(mrb.HashKeys(kw)) {
				sym := mrb.symArg(k)
				known := false
				for _, name := range members {
					if mrb.symArg(name) == sym {
						known = true
						break
					}
				}
				if !known {
					unknown = append(unknown, mrb.Name(sym))
					continue
				}
				_ = mrb.IVSet(self, sym, mrb.HashGet(kw, k))
			}
			if len(unknown) > 0 {
				return mrb.Raisef(mrb.argumentError, "unknown keywords: %s", strings.Join(unknown, ", "))
			}
			return self
		}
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

	mrb.initStructMethods(sc)

	sc.DefineClassMethodV("new", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		keywordInit := nilValue
		if kw := mrb.GetArgsKw(); kw.IsHash() {
			args = args[:len(args)-1]
			for _, k := range RArraySlice(mrb.HashKeys(kw)) {
				if !k.IsSym() || mrb.Name(k.Sym()) != "keyword_init" {
					return mrb.Raisef(mrb.argumentError, "unknown keyword: %s", mrb.inspectString(k))
				}
				if v := mrb.HashGet(kw, k); !v.IsNil() {
					keywordInit = BoolValue(v.Truthy())
				}
			}
		}
		var className string
		start := 0
		if len(args) > 0 && args[0].IsNil() {
			start = 1 // no name
		} else if len(args) > 0 && !args[0].IsSym() {
			name, err := mrb.convertType(args[0], MrbTTString, "String", "to_str")
			if err != nil {
				return mrb.RaiseError(err)
			}
			if className = name.String(); !isConstName(className) {
				return mrb.RaiseError(mrb.errorf(mrb.nameError, "identifier %s needs to be constant", className))
			}
			start = 1
		}
		members := make([]MrbSym, 0, len(args)-start)
		memberVals := make([]Value, 0, len(args)-start)
		for _, a := range args[start:] {
			sym, ok := mrb.nameArg(a)
			if !ok {
				return nilValue
			}
			if slices.Contains(members, sym) {
				return mrb.Raisef(mrb.argumentError, "duplicate member: %s", mrb.Name(sym))
			}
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
		mrb.DefineMethodRaw(mrb.singletonClassOf(&sub.RBasic), mrb.Intern("[]"), Method{Func: classNew, Aspec: ArgsAny(), flags: methodFlagNeedsFrame})
		if className != "" {
			mrb.ConstSet(parent, mrb.Intern(className), sub.Value())
		}
		mrb.ConstSet(sub, membersSym, mrb.AryNewFromValues(memberVals...))
		mrb.ConstSet(sub, kwInitSym, keywordInit)
		sub.structMembers = members
		// the class has only its accessors: the rest is Struct's, which a
		// superclass (Faraday::Options#[]) overrides, as MRI's rb_struct_s_def
		for _, sym := range members {
			s := sym
			name := mrb.Name(s)
			mrb.DefineMethodRaw(sub, mrb.Intern(name), Method{
				Func: func(mrb *MrbState, self Value) Value {
					return mrb.IVGet(self, s)
				},
				Aspec:   ArgsNone(),
				attr:    s,
				special: methodAttrReader,
			})
			mrb.DefineMethodRaw(sub, mrb.Intern(name+"="), Method{
				Func: func(mrb *MrbState, self Value) Value {
					v := mrb.GetArgsFirst()
					if err := mrb.IVSet(self, s, v); err != nil {
						return mrb.RaiseError(err)
					}
					return v
				},
				Aspec:   ArgsReq(1),
				attr:    s,
				special: methodAttrWriter,
			})
		}

		if parent != sc {
			if _, err := mrb.Funcall(parent.Value(), "inherited", sub.Value()); err != nil {
				return mrb.RaiseError(err)
			}
		}
		if blk := mrb.GetArgsBlock(); !blk.IsNil() {
			if _, err := mrb.CallProcUnder(blk.proc(), sub.Value(), sub, []Value{sub.Value()}); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return sub.Value()
	}, ArgsAny())
}

// structMembers are the member names of self's struct class
func (mrb *MrbState) structMembers(self Value) []MrbSym {
	for c := mrb.ObjClass(self); c != nil; c = c.super {
		if c.structMembers != nil {
			return c.structMembers
		}
	}
	v := mrb.constGetOpt(mrb.ObjClass(self), mrb.Intern("__members__"))
	ms := RArraySlice(v)
	out := make([]MrbSym, len(ms))
	for i, m := range ms {
		out[i] = m.Sym()
	}
	return out
}

// structIndex is the member a Struct#[] key names: an Integer offset, or a
// Symbol or String member name. Port of: struct.c (rb_struct_pos,
// invalid_struct_pos) of MRI 4.1.
func (mrb *MrbState) structIndex(self, k Value) (MrbSym, bool) {
	members := mrb.structMembers(self)
	if k.IsInt() {
		idx := int(k.Int())
		if idx < 0 {
			idx += len(members)
		}
		if idx < 0 || idx >= len(members) {
			if k.Int() < 0 {
				mrb.Raisef(mrb.indexError, "offset %d too small for struct(size:%d)", k.Int(), len(members))
			} else {
				mrb.Raisef(mrb.indexError, "offset %d too large for struct(size:%d)", k.Int(), len(members))
			}
			return 0, false
		}
		return members[idx], true
	}
	if !k.IsSym() && !k.IsString() {
		iv, err := mrb.convertType(k, MrbTTInteger, "Integer", "to_int")
		if err != nil {
			mrb.RaiseError(err)
			return 0, false
		}
		return mrb.structIndex(self, iv)
	}
	sym := mrb.symArg(k)
	for _, m := range members {
		if m == sym {
			return m, true
		}
	}
	if k.IsString() {
		mrb.Raisef(mrb.nameError, "no member '%s' in struct", k.String())
	} else {
		mrb.Raisef(mrb.nameError, "no member '%s' in struct", mrb.Name(sym))
	}
	return 0, false
}

// structOffset is the member at an Integer offset (or one to_int gives).
func (mrb *MrbState) structOffset(self, k Value) (MrbSym, bool) {
	iv, err := mrb.convertType(k, MrbTTInteger, "Integer", "to_int")
	if err != nil {
		mrb.RaiseError(err)
		return 0, false
	}
	return mrb.structIndex(self, iv)
}

func (mrb *MrbState) structValues(self Value) []Value {
	members := mrb.structMembers(self)
	out := make([]Value, len(members))
	for i, sym := range members {
		out[i] = mrb.IVGet(self, sym)
	}
	return out
}

// initStructMethods defines Struct's instance methods, which work on any
// struct class from its __members__. Port of: struct.c of MRI 4.1.
func (mrb *MrbState) initStructMethods(sc *RClass) {
	kwInitSym := mrb.Intern("__keyword_init__")
	sc.DefineClassMethodV("keyword_init?", func(mrb *MrbState, self Value) Value {
		return mrb.constGetOpt(self.class(), kwInitSym)
	}, ArgsNone())
	sc.DefineClassMethodV("members", func(mrb *MrbState, self Value) Value {
		v := mrb.constGetOpt(self.class(), mrb.Intern("__members__"))
		if v.IsNil() {
			return mrb.Raise(mrb.typeError, "uninitialized struct")
		}
		return mrb.AryNewFromValues(RArraySlice(v)...)
	}, ArgsNone())
	sc.DefineMethodV("members", func(mrb *MrbState, self Value) Value {
		ms := mrb.structMembers(self)
		out := make([]Value, len(ms))
		for i, m := range ms {
			out[i] = SymbolValue(m)
		}
		return mrb.AryNewFromValues(out...)
	}, ArgsNone())
	sc.DefineMethodV("[]", func(mrb *MrbState, self Value) Value {
		sym, ok := mrb.structIndex(self, mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		return mrb.IVGet(self, sym)
	}, ArgsReq(1))
	sc.DefineMethodV("[]=", func(mrb *MrbState, self Value) Value {
		k, v := mrb.GetArgs2()
		sym, ok := mrb.structIndex(self, k)
		if !ok {
			return nilValue
		}
		if err := mrb.IVSet(self, sym, v); err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsReq(2))
	sc.DefineMethodV("to_a", func(mrb *MrbState, self Value) Value { return mrb.aryValue(mrb.structValues(self)) }, ArgsNone())
	mrb.AliasMethod(sc, mrb.Intern("values"), mrb.Intern("to_a"))
	mrb.AliasMethod(sc, mrb.Intern("deconstruct"), mrb.Intern("to_a"))
	size := func(mrb *MrbState, self Value) Value { return IntValue(int64(len(mrb.structMembers(self)))) }
	sc.DefineMethodV("size", size, ArgsNone())
	sc.DefineMethodV("length", size, ArgsNone())
	sc.DefineMethodV("to_h", func(mrb *MrbState, self Value) Value {
		blk := mrb.GetArgsBlock()
		h := mrb.HashNew()
		for _, sym := range mrb.structMembers(self) {
			k, v := SymbolValue(sym), mrb.IVGet(self, sym)
			if !blk.IsNil() {
				pair, err := mrb.Yield(blk, k, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				pa := RArraySlice(pair)
				if pair.Type() != MrbTTArray || len(pa) != 2 {
					return mrb.Raisef(mrb.typeError, "wrong element type %s (expected array)", mrb.ClassName(mrb.ObjClass(pair)))
				}
				k, v = pa[0], pa[1]
			}
			mrb.HashSet(h, k, v)
		}
		return h
	}, ArgsNone())
	sc.DefineMethodV("each", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.IsNil() {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("each")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		members := mrb.structMembers(self)
		if br, ok := mrb.newBlockRunner(blk); ok {
			if err := br.run(func() error {
				for _, sym := range members {
					if _, err := br.call1(mrb.IVGet(self, sym)); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		}
		for _, sym := range members {
			if _, err := mrb.Yield(blk, mrb.IVGet(self, sym)); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsNone())
	sc.DefineMethodV("each_pair", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.IsNil() {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("each_pair")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		members := mrb.structMembers(self)
		if hashBlockDestructuresPair(blk) {
			if br, ok := mrb.newBlockRunner(blk); ok {
				if err := br.run(func() error {
					for _, sym := range members {
						if _, err := br.call2(SymbolValue(sym), mrb.IVGet(self, sym)); err != nil {
							return err
						}
					}
					return nil
				}); err != nil {
					return mrb.RaiseError(err)
				}
				return self
			}
			for _, sym := range members {
				if _, err := mrb.Yield(blk, SymbolValue(sym), mrb.IVGet(self, sym)); err != nil {
					return mrb.RaiseError(err)
				}
			}
			return self
		}
		if br, ok := mrb.newBlockRunner(blk); ok {
			if err := br.run(func() error {
				for _, sym := range members {
					if _, err := br.call1(mrb.AryNewFromValues(SymbolValue(sym), mrb.IVGet(self, sym))); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		}
		for _, sym := range members {
			if _, err := mrb.Yield(blk, mrb.aryValue([]Value{SymbolValue(sym), mrb.IVGet(self, sym)})); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsNone())
	equal := func(_ string, tag byte) MrbFuncV {
		isEql := tag == 'e'
		return func(mrb *MrbState, self Value) Value {
			other := mrb.GetArgsFirst()
			if self == other {
				return TrueValue()
			}
			if mrb.ObjClass(self) != mrb.ObjClass(other) {
				return FalseValue()
			}
			if mrb.pairEnter(tag, self, other) {
				return TrueValue()
			}
			defer mrb.pairLeave()
			members := mrb.structMembers(self)
			for _, sym := range members {
				va := mrb.IVGet(self, sym)
				vb := mrb.IVGet(other, sym)
				if va == vb && va.Type() != MrbTTFloat {
					continue
				}
				if isEql {
					eq := mrb.eql(va, vb)
					if mrb.exc != nil {
						return nilValue
					}
					if !eq {
						return FalseValue()
					}
				} else {
					eq, err := mrb.eqValue(va, vb)
					if err != nil {
						return mrb.RaiseError(err)
					}
					if !eq.Truthy() {
						return FalseValue()
					}
				}
			}
			return TrueValue()
		}
	}
	sc.DefineMethodV("==", equal("==", '='), ArgsReq(1))
	sc.DefineMethodV("eql?", equal("eql?", 'e'), ArgsReq(1))
	sc.DefineMethodV("hash", func(mrb *MrbState, self Value) Value {
		entered, outer := mrb.c.hashEnter(self.basic())
		if !entered {
			return IntValue(0)
		}
		defer mrb.c.hashLeave(outer)
		h, err := mrb.elemsHashUint64(append([]Value{mrb.ObjClass(self).Value()}, mrb.structValues(self)...))
		if err != nil {
			return mrb.RaiseError(err)
		}
		if mrb.c.hashCycle {
			return IntValue(0)
		}
		return IntValue(int64(h))
	}, ArgsNone())
	sc.DefineMethodV("values_at", func(mrb *MrbState, self Value) Value {
		members := mrb.structMembers(self)
		args := mrb.GetArgs()
		out := make([]Value, 0, len(args))
		for _, a := range args {
			if a.Type() != MrbTTRange {
				if a.IsInt() {
					idx := int(a.Int())
					if idx < 0 {
						idx += len(members)
					}
					if idx < 0 || idx >= len(members) {
						if a.Int() < 0 {
							mrb.Raisef(mrb.indexError, "offset %d too small for struct(size:%d)", a.Int(), len(members))
						} else {
							mrb.Raisef(mrb.indexError, "offset %d too large for struct(size:%d)", a.Int(), len(members))
						}
						return nilValue
					}
					out = append(out, mrb.IVGet(self, members[idx]))
					continue
				}
				sym, ok := mrb.structOffset(self, a)
				if !ok {
					return nilValue
				}
				out = append(out, mrb.IVGet(self, sym))
				continue
			}
			beg, n, ok, err := mrb.rangeSpan(a, int64(len(members)))
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !ok {
				return mrb.Raisef(mrb.rangeError, "%s out of range", mrb.inspectString(a))
			}
			for i := beg; i < beg+n; i++ {
				if i < int64(len(members)) {
					out = append(out, mrb.IVGet(self, members[i]))
				} else {
					out = append(out, nilValue)
				}
			}
		}
		return mrb.aryValue(out)
	}, ArgsAny())
	symDig := mrb.Intern("dig")
	symAref := mrb.Intern("[]")
	sc.DefineMethodV("dig", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if len(args) == 0 {
			return mrb.Raise(mrb.argumentError, "wrong number of arguments (given 0, expected 1+)")
		}
		cur := self
		for i := 0; i < len(args); i++ {
			if i > 0 && cur.IsNil() {
				return nilValue
			}
			key := args[i]
			switch {
			case mrb.ObjIsKindOf(cur, sc):
				sym, ok := mrb.structIndex(cur, key)
				if !ok {
					if mrb.exc != nil {
						if e := mrb.exc; mrb.ObjIsKindOf(objValue(e), mrb.nameError) && !mrb.ObjIsKindOf(objValue(e), mrb.noMethodError) {
							mrb.exc = nil
							return nilValue
						}
						return nilValue
					}
					return nilValue
				}
				cur = mrb.IVGet(cur, sym)
			case cur.Type() == MrbTTHash && mrb.ClassOf(cur) == mrb.hashClass:
				h := cur.hash()
				if h.defProcID == 0 {
					v, ok := h.get(mrb, key)
					if mrb.exc != nil {
						return nilValue
					}
					if ok {
						cur = v
					} else {
						cur = h.ifnone
					}
				} else {
					v, err := mrb.FuncallArgv(cur, symAref, args[i:i+1], nil)
					if err != nil {
						return mrb.RaiseError(err)
					}
					cur = v
				}
			case cur.Type() == MrbTTArray && mrb.ClassOf(cur) == mrb.arrayClass:
				var idx int64
				if key.IsInt() {
					idx = key.Int()
				} else {
					iv, err := mrb.convertType(key, MrbTTInteger, "Integer", "to_int")
					if err != nil {
						return mrb.RaiseError(err)
					}
					idx = iv.Int()
				}
				el := cur.ary().slice()
				if idx < 0 {
					idx += int64(len(el))
				}
				if idx < 0 || idx >= int64(len(el)) {
					cur = nilValue
				} else {
					cur = el[idx]
				}
			default:
				if !mrb.RespondTo(cur, symDig) {
					return mrb.Raisef(mrb.typeError, "%s does not have #dig method", mrb.ClassName(mrb.ObjClass(cur)))
				}
				r, err := mrb.FuncallArgv(cur, symDig, args[i:], nil)
				if err != nil {
					return mrb.RaiseError(err)
				}
				return r
			}
		}
		return cur
	}, ArgsAny())
	sc.DefineMethodV("deconstruct_keys", func(mrb *MrbState, self Value) Value {
		keys := mrb.GetArgsFirst()
		h := mrb.HashNew()
		members := mrb.structMembers(self)
		if keys.IsNil() {
			for _, sym := range members {
				mrb.HashSet(h, SymbolValue(sym), mrb.IVGet(self, sym))
			}
			return h
		}
		if keys.Type() != MrbTTArray {
			return mrb.Raisef(mrb.typeError, "wrong argument type %s (expected Array or nil)", mrb.ClassName(mrb.ObjClass(keys)))
		}
		ks := RArraySlice(keys)
		if len(ks) > len(members) {
			return h
		}
		for _, k := range ks {
			if !k.IsSym() && !k.IsString() && !k.IsInt() {
				return h
			}
			var sym MrbSym
			found := false
			if k.IsInt() {
				if i := int(k.Int()); i >= -len(members) && i < len(members) {
					if i < 0 {
						i += len(members)
					}
					sym, found = members[i], true
				}
			} else {
				ks := mrb.symArg(k)
				for _, m := range members {
					if m == ks {
						sym, found = m, true
						break
					}
				}
			}
			if !found {
				return h
			}
			mrb.HashSet(h, k, mrb.IVGet(self, sym))
		}
		return h
	}, ArgsReq(1))
	// #<struct Name a=1, b="x"> (rb_struct_inspect)
	inspect := func(mrb *MrbState, self Value) Value {
		var b strings.Builder
		b.WriteString("#<struct")
		name := mrb.ClassName(mrb.ObjClass(self))
		if !mrb.inspectPush(self.basic()) {
			return mrb.StrNew("#<struct " + name + ":...>")
		}
		defer mrb.inspectPop()
		if name != "" && !strings.HasPrefix(name, "#<") {
			b.WriteByte(' ')
			b.WriteString(name)
		}
		for i, sym := range mrb.structMembers(self) {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteByte(' ')
			b.WriteString(mrb.Name(sym))
			b.WriteByte('=')
			b.WriteString(mrb.inspectString(mrb.IVGet(self, sym)))
		}
		b.WriteByte('>')
		return mrb.StrNew(b.String())
	}
	sc.DefineMethodV("inspect", inspect, ArgsNone())
	sc.DefineMethodV("to_s", inspect, ArgsNone())
}
