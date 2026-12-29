package pure

import (
	"math"
	"math/big"
	"slices"
	"strings"
)

type enumeratorData struct {
	obj  Value
	mid  MrbSym
	args []Value
	kw   Value // the call's keyword arguments (a Hash), or nil
	gen  *RProc
	// size is Enumerator.new(size)'s (a value or a callable), sizeFn the
	// block of to_enum { size }
	size   Value
	sizeFn *RProc
}

func (e *enumeratorData) gcMark(mark func(Value)) {
	mark(e.obj)
	for _, a := range e.args {
		mark(a)
	}
	mark(e.kw)
	if e.gen != nil {
		mark(e.gen.Value())
	}
	mark(e.size)
	if e.sizeFn != nil {
		mark(e.sizeFn.Value())
	}
}

// enumArgsKw are the running method's positional arguments and its keyword
// Hash (nil when none), kept apart as an Enumerator calls the method again
// with them (to_enum(:each_line, sep, chomp: true)).
func (mrb *MrbState) enumArgsKw() ([]Value, Value) {
	args := mrb.GetArgs()
	kw := mrb.GetArgsKw()
	if kw.Type() != MrbTTHash {
		return args, nilValue
	}
	if n := len(args); n > 0 && args[n-1] == kw {
		args = args[:n-1]
	}
	return args, kw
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
		var v Value
		var err error
		if kw := mrb.KeywordArgsValue(); kw.IsHash() && kw.hash().size() > 0 && blk.Type() == MrbTTProc {
			v, err = mrb.CallProcKw(blk.proc(), procSelf(blk.proc()), slices.Clone(mrb.positionalArgs()), kw, nil)
		} else {
			v, err = mrb.Yield(blk, mrb.GetArgs()...)
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	yielderCls.DefineMethodV("yield", yieldFn, ArgsAny())
	yielderCls.DefineMethodV("<<", func(mrb *MrbState, self Value) Value {
		if v := yieldFn(mrb, self); mrb.exc != nil {
			return v
		}
		return self
	}, ArgsReq(1))
	yielderCls.DefineMethodV("to_proc", func(mrb *MrbState, self Value) Value {
		return mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value { return yieldFn(mrb, self) }).Value()
	}, ArgsNone())

	enumCls.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		args, kw := mrb.enumArgsKw()
		blk := mrb.GetArgsBlock()
		d := &enumeratorData{kw: kw}
		if blk.Type() == MrbTTProc {
			d.gen = blk.proc()
			if len(args) >= 1 {
				d.size = args[0]
			}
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
			// each returns what the generator block does, as MRI's
			v, err := mrb.CallProc(d.gen, procSelf(d.gen), []Value{y}, nil)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		var bp *RProc
		if blk.Type() == MrbTTProc {
			bp = blk.proc()
		}
		var v Value
		var err error
		if d.kw.Type() == MrbTTHash {
			v, err = mrb.FuncallArgvKw(d.obj, d.mid, d.args, d.kw, bp)
		} else {
			v, err = mrb.FuncallArgv(d.obj, d.mid, d.args, bp)
		}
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

	// Enumerator#size: Enumerator.new(size)'s (called when it is callable),
	// to_enum's block (called with the method's arguments), or for the
	// iterators of Array, Hash, Struct and Range that yield each element
	// once, the receiver's size, and Integer#times' self; otherwise nil.
	// Port of: enumerator.c (enumerator_size) of MRI 4.1, for those sizes.
	sizeOfEach := map[MrbSym]bool{}
	for _, name := range []string{"each", "map", "collect", "flat_map", "collect_concat", "each_with_index",
		"select", "filter", "reject", "filter_map", "each_entry", "each_index", "reverse_each", "each_key",
		"each_value", "each_pair", "sort_by", "min_by", "max_by", "group_by", "partition", "find_index",
		"select!", "filter!", "reject!", "map!", "collect!", "delete_if", "keep_if", "each_with_object",
		"with_index", "with_object", "find_all"} {
		sizeOfEach[mrb.Intern(name)] = true
	}
	structCls := mrb.DefineClass("Struct", mrb.objectClass)
	combinations := map[MrbSym]byte{mrb.Intern("combination"): 'c', mrb.Intern("permutation"): 'p',
		mrb.Intern("repeated_combination"): 'C', mrb.Intern("repeated_permutation"): 'P'}
	// Enumerator#rewind also calls the receiver's own (an IO's)
	enumCls.DefineMethodV("__rewind_receiver", func(mrb *MrbState, self Value) Value {
		d := getEnum(self)
		if d == nil || d.gen != nil || !mrb.RespondTo(d.obj, mrb.Intern("rewind")) {
			return nilValue
		}
		if _, err := mrb.Funcall(d.obj, "rewind"); err != nil {
			return mrb.RaiseError(err)
		}
		return nilValue
	}, ArgsNone())

	enumCls.DefineMethodV("size", func(mrb *MrbState, self Value) Value {
		d := getEnum(self)
		switch {
		case d == nil:
			return nilValue
		case d.gen != nil:
			if !d.size.IsNil() && mrb.RespondTo(d.size, mrb.Intern("call")) {
				v, err := mrb.Funcall(d.size, "call")
				if err != nil {
					return mrb.RaiseError(err)
				}
				return v
			}
			return d.size
		case d.sizeFn != nil:
			v, err := mrb.CallProc(d.sizeFn, d.obj, d.args, nil)
			if err != nil {
				return mrb.RaiseError(err)
			}
			// (mruby's Array#combination and the like answer nil: MRI counts)
			if v.IsNil() && combinations[d.mid] != 0 && d.obj.Type() == MrbTTArray && len(d.args) > 0 && d.args[0].IsInt() {
				return mrb.IntValueBig(combinationCount(combinations[d.mid], int64(len(d.obj.ary().slice())), d.args[0].Int()))
			}
			return v
		case d.mid == mrb.Intern("times") && d.obj.IsInteger():
			if d.obj.Int() < 0 {
				return IntValue(0)
			}
			return d.obj
		case (d.mid == mrb.Intern("upto") || d.mid == mrb.Intern("downto")) && d.obj.IsInt() && len(d.args) > 0:
			a, b := d.obj, d.args[0]
			if !b.IsInteger() && !b.IsFloat() {
				return nilValue
			}
			if b.IsFloat() {
				f := b.Float()
				if math.IsInf(f, 0) {
					if f > 0 == (d.mid == mrb.Intern("upto")) {
						return FloatValue(math.Inf(1))
					}
					return IntValue(0)
				}
				if d.mid == mrb.Intern("upto") {
					f = math.Floor(f)
				} else {
					f = math.Ceil(f)
				}
				if b = mrb.floatToInt(f); mrb.exc != nil {
					return nilValue
				}
			}
			if d.mid == mrb.Intern("downto") {
				a, b = b, a
			}
			n := new(big.Int).Sub(toBig(b), toBig(a))
			if n.Add(n, big.NewInt(1)); n.Sign() < 0 {
				return IntValue(0)
			}
			return mrb.IntValueBig(n)
		case combinations[d.mid] != 0 && d.obj.Type() == MrbTTArray && len(d.args) > 0 && d.args[0].IsInt():
			return mrb.IntValueBig(combinationCount(combinations[d.mid], int64(len(d.obj.ary().slice())), d.args[0].Int()))
		case d.mid == mrb.Intern("each_char") && d.obj.IsString():
			cs := mrb.strCharSpan(d.obj)
			return IntValue(int64(cs.n()))
		case d.mid == mrb.Intern("loop"):
			return FloatValue(math.Inf(1))
		case (d.mid == mrb.Intern("each_slice") || d.mid == mrb.Intern("each_cons")) && len(d.args) > 0 && d.args[0].IsInt() && d.args[0].Int() > 0:
			if !mrb.RespondTo(d.obj, mrb.Intern("size")) {
				return nilValue
			}
			v, err := mrb.Funcall(d.obj, "size")
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !v.IsInt() {
				return v
			}
			if n := d.args[0].Int(); d.mid == mrb.Intern("each_cons") {
				return IntValue(max(v.Int()-n+1, 0))
			} else {
				return IntValue((v.Int() + n - 1) / n)
			}
		case d.mid == mrb.Intern("find_index") && len(d.args) > 0:
			return nilValue
		case d.mid == mrb.Intern("reverse_each") && d.obj.Type() == MrbTTRange:
			return rangeReverseEachSize(mrb, d.obj)
		case sizeOfEach[d.mid]:
			switch d.obj.Type() {
			case MrbTTArray, MrbTTHash, MrbTTStruct, MrbTTRange:
				v, err := mrb.Funcall(d.obj, "size")
				if err != nil {
					return mrb.RaiseError(err)
				}
				return v
			}
			if mrb.ObjIsKindOf(d.obj, enumCls) || mrb.ObjIsKindOf(d.obj, structCls) {
				v, err := mrb.Funcall(d.obj, "size")
				if err != nil {
					return mrb.RaiseError(err)
				}
				return v
			}
		}
		return nilValue
	}, ArgsNone())

	enumCls.DefineMethodV("inspect", func(mrb *MrbState, self Value) Value {
		d := getEnum(self)
		name := mrb.ClassName(mrb.ObjClass(self))
		if d == nil {
			return mrb.StrNew("#<" + name + ": uninitialized>")
		}
		if !mrb.inspectPush(self.basic()) {
			return mrb.StrNew("#<" + name + ": ...>")
		}
		defer mrb.inspectPop()
		if d.gen != nil {
			addr := strings.TrimPrefix(mrb.anyToS(self), "#<"+name)
			return mrb.StrNew("#<" + name + ": #<Enumerator::Generator" + addr + ":each>")
		}
		var args []string
		for _, a := range d.args {
			args = append(args, mrb.inspectString(a))
		}
		if d.kw.IsHash() {
			for _, e := range RHashEntries(d.kw) {
				k := mrb.inspectString(e[0]) + " => "
				if e[0].IsSym() {
					k = strings.TrimPrefix(mrb.inspectString(e[0]), ":") + ": "
				}
				args = append(args, k+mrb.Call(e[1], "to_s").String()) // MRI: not inspected
			}
		}
		s := "#<" + name + ": " + mrb.inspectString(d.obj) + ":" + mrb.Name(d.mid)
		if len(args) > 0 {
			s += "(" + strings.Join(args, ", ") + ")"
		}
		return mrb.StrNew(s + ">")
	}, ArgsNone())

	enumCls.DefineMethodV("with_index", func(mrb *MrbState, self Value) Value {
		idx := int64(0)
		given := slices.Clone(mrb.GetArgs())
		if len(given) > 0 && given[0].IsInt() {
			idx = given[0].Int()
		}
		blk := mrb.GetArgsBlock()
		if blk.Type() != MrbTTProc {
			obj := mrb.allocObject(enumCls)
			mrb.DataSetInterface(obj, &enumeratorData{
				obj:  self,
				mid:  mrb.Intern("with_index"),
				args: given,
			})
			return obj
		}
		cb := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
			args := mrb.GetArgs()
			var item Value
			if len(args) == 1 {
				item = args[0]
			} else {
				item = mrb.AryNewFrom(args)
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

	// Enumerator#with_object(memo): each item with memo, then memo
	enumCls.DefineMethodV("with_object", func(mrb *MrbState, self Value) Value {
		memo := mrb.GetArgsFirst()
		blk := mrb.GetArgsBlock()
		if blk.Type() != MrbTTProc {
			obj := mrb.allocObject(enumCls)
			mrb.DataSetInterface(obj, &enumeratorData{
				obj:  self,
				mid:  mrb.Intern("with_object"),
				args: []Value{memo},
			})
			return obj
		}
		cb := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
			args := mrb.GetArgs()
			var item Value
			if len(args) == 1 {
				item = args[0]
			} else {
				item = mrb.AryNewFrom(args)
			}
			r, err := mrb.Yield(blk, item, memo)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return r
		})
		if v := enumEach(mrb, self, cb.Value()); mrb.HasExc() {
			return v
		}
		return memo
	}, ArgsReq(1))

	toEnum := func(mrb *MrbState, self Value) Value {
		args, kw := mrb.enumArgsKw()
		mid := mrb.Intern("each")
		var rest []Value
		if len(args) >= 1 {
			mid = mrb.symArg(args[0])
		}
		if len(args) > 1 {
			rest = append([]Value(nil), args[1:]...)
		}
		d := &enumeratorData{obj: self, mid: mid, args: rest, kw: kw}
		if blk := mrb.GetArgsBlock(); blk.Type() == MrbTTProc {
			d.sizeFn = blk.proc()
		}
		obj := mrb.allocObject(enumCls)
		mrb.DataSetInterface(obj, d)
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
			m, ok := c.mt.get(mid)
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
		if m, ok := c.mt.get(mrb.Intern("replace")); ok {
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

// combinationCount is how many Arrays Array#combination (kind c),
// #permutation (p) and their repeated_ forms (C, P) yield for n elements
// taken k at a time (rb_ary_combination_size and the others).
func combinationCount(kind byte, n, k int64) *big.Int {
	zero := new(big.Int)
	switch {
	case k < 0:
		return zero
	case k == 0:
		return big.NewInt(1)
	case kind == 'P':
		return zero.Exp(big.NewInt(n), big.NewInt(k), nil)
	case n == 0:
		return zero
	case kind == 'C':
		return zero.Binomial(n+k-1, k)
	case k > n:
		return zero
	case kind == 'c':
		return zero.Binomial(n, k)
	}
	return zero.MulRange(n-k+1, n)
}
