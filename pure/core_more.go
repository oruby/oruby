// Core methods beyond mruby's: Integer.sqrt, Float and Rational arithmetic,
// Hash#assoc, Module#included_modules, Encoding.list, Thread#fetch, ...
// Port of: numeric.c, rational.c, hash.c, class.c, encoding.c, thread.c,
// math.c of MRI 4.1.

package pure

import (
	"math"
	"math/big"
)

func (mrb *MrbState) initCoreMore() {
	mrb.initNumericMore()
	mrb.initRationalMore()

	hc := mrb.hashClass
	pairBy := func(at int) func(mrb *MrbState, self Value) Value {
		return func(mrb *MrbState, self Value) Value {
			want := mrb.GetArgsFirst()
			for _, kv := range RHashEntries(self) {
				eq, err := mrb.enumEq(kv[at], want)
				if err != nil {
					return mrb.RaiseError(err)
				}
				if eq {
					return mrb.AryNewFromValues(kv[0], kv[1])
				}
			}
			return nilValue
		}
	}
	mrb.DefineMethodV(hc, "assoc", pairBy(0), ArgsReq(1))
	mrb.DefineMethodV(hc, "rassoc", pairBy(1), ArgsReq(1))
	mrb.DefineMethodV(hc, "rehash", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		self.hash().rehash(mrb)
		return self
	}, ArgsNone())

	mc := mrb.moduleClass
	mrb.DefineMethodV(mc, "included_modules", func(mrb *MrbState, self Value) Value {
		var out []Value
		for _, c := range mrb.Ancestors(self.class()) {
			if v := c.Value(); v.Type() == MrbTTModule && v != self {
				out = append(out, v)
			}
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(mc, "remove_class_variable", func(mrb *MrbState, self Value) Value {
		k, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		c := self.class()
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		if v, ok := c.iv.del(mrb, k); ok {
			return v
		}
		return mrb.RaiseError(mrb.errorf(mrb.nameError, "class variable %s not defined for %s", mrb.Name(k), mrb.ClassName(c)))
	}, ArgsReq(1))
	mrb.DefineMethodV(mrb.procClass, "ruby2_keywords", func(mrb *MrbState, self Value) Value {
		self.proc().r2kw = true
		return self
	}, ArgsNone())
	mrb.DefineModuleFunctionV(mrb.kernelModule, "global_variables", func(mrb *MrbState, self Value) Value {
		var out []Value
		for _, k := range mrb.globals.keys() {
			out = append(out, SymbolValue(k))
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(mrb.symbolClass, "encoding", func(mrb *MrbState, self Value) Value {
		s := mrb.Name(self.Sym())
		name := "US-ASCII"
		for i := 0; i < len(s); i++ {
			if s[i] >= 0x80 {
				name = "UTF-8"
				break
			}
		}
		v, err := mrb.Funcall(mrb.ClassGet("Encoding").Value(), "find", mrb.StrNew(name))
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsNone())

	mm := mrb.DefineModule("Math")
	mrb.DefineModuleFunctionV(mm, "gamma", func(mrb *MrbState, self Value) Value {
		x, ok := mathArgFloat(mrb, mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		if x == 0 {
			return FloatValue(math.Copysign(math.Inf(1), x))
		}
		if math.IsInf(x, -1) || x < 0 && x == math.Floor(x) {
			return mathDomainError(mrb, "gamma")
		}
		if x == math.Floor(x) && x <= 23 { // exact, as MRI's table
			f := 1.0
			for i := 2.0; i < x; i++ {
				f *= i
			}
			return FloatValue(f)
		}
		return FloatValue(math.Gamma(x))
	}, ArgsReq(1))
	mrb.DefineModuleFunctionV(mm, "lgamma", func(mrb *MrbState, self Value) Value {
		x, ok := mathArgFloat(mrb, mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		if math.IsInf(x, -1) {
			return mathDomainError(mrb, "lgamma")
		}
		if x == 0 {
			sign := int64(1)
			if math.Signbit(x) {
				sign = -1
			}
			return mrb.AryNewFromValues(FloatValue(math.Inf(1)), IntValue(sign))
		}
		f, sign := math.Lgamma(x)
		return mrb.AryNewFromValues(FloatValue(f), IntValue(int64(sign)))
	}, ArgsReq(1))
}

// simplestBetween is the rational of the smallest denominator in [a, b],
// 0 < a <= b (nurat_rationalize_internal).
func simplestBetween(a, b *big.Rat) *big.Rat {
	one := big.NewRat(1, 1)
	c := new(big.Rat).SetInt(ratRound(a, "ceil"))
	if c.Cmp(b) <= 0 {
		return c
	}
	k := new(big.Rat).Sub(c, one)
	r := simplestBetween(
		new(big.Rat).Inv(new(big.Rat).Sub(b, k)),
		new(big.Rat).Inv(new(big.Rat).Sub(a, k)))
	return k.Add(k, r.Inv(r))
}

// ratNear is the simplest rational within e of x.
func ratNear(x, e *big.Rat) *big.Rat {
	if x.Sign() < 0 {
		r := ratNear(new(big.Rat).Neg(x), e)
		return r.Neg(r)
	}
	e = new(big.Rat).Abs(e)
	a, b := new(big.Rat).Sub(x, e), new(big.Rat).Add(x, e)
	switch {
	case a.Cmp(b) == 0:
		return x
	case a.Sign() <= 0:
		return new(big.Rat)
	}
	return simplestBetween(a, b)
}

// floatRationalize is the simplest rational that is f as a Float.
func floatRationalize(f float64) *big.Rat {
	if f < 0 {
		r := floatRationalize(-f)
		return r.Neg(r)
	}
	frac, exp := math.Frexp(f)
	m := new(big.Int).SetInt64(int64(math.Ldexp(frac, 53)))
	if exp -= 53; m.Sign() == 0 || exp >= 0 {
		return new(big.Rat).SetInt(m.Lsh(m, uint(max(exp, 0))))
	}
	two := new(big.Int).Lsh(m, 1)
	den := new(big.Int).Lsh(big.NewInt(1), uint(1-exp))
	return simplestBetween(
		new(big.Rat).SetFrac(new(big.Int).Sub(two, big.NewInt(1)), den),
		new(big.Rat).SetFrac(new(big.Int).Add(two, big.NewInt(1)), den))
}

func (mrb *MrbState) initNumericMore() {
	ic, fc := mrb.integerClass, mrb.floatClass
	mrb.DefineClassMethodV(ic, "sqrt", func(mrb *MrbState, self Value) Value {
		v, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		n := toBig(v)
		if n.Sign() < 0 {
			return mathDomainError(mrb, `"isqrt"`)
		}
		return mrb.bigValue(new(big.Int).Sqrt(n))
	}, ArgsReq(1))
	mrb.DefineClassMethodV(ic, "try_convert", func(mrb *MrbState, self Value) Value {
		v := mrb.GetArgsFirst()
		if v.IsInteger() {
			return v
		}
		r, ok, err := mrb.CheckFuncall(v, mrb.Intern("to_int"))
		if err == nil && !ok {
			return nilValue
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !r.IsInteger() && !r.IsNil() {
			return mrb.Raisef(mrb.typeError, "can't convert %s to Integer (%s#to_int gives %s)", mrb.typeNameForError(v), mrb.typeNameForError(v), mrb.typeNameForError(r))
		}
		return r
	}, ArgsReq(1))
	mrb.DefineMethodV(ic, "rationalize", func(mrb *MrbState, self Value) Value {
		r, _ := mrb.toRat(self)
		return mrb.rationalValue(r)
	}, ArgsOpt(1))

	// Range#bsearch over Floats: their order as Integers (range.c
	// double_as_int64, int64_as_double)
	mrb.DefineClassMethodV(mrb.rangeClass, "__float_ord", func(mrb *MrbState, self Value) Value {
		f := mrb.GetArgsFirst().Float()
		n := int64(math.Float64bits(math.Abs(f)))
		if f < 0 {
			n = -n
		}
		return mrb.bigValue(big.NewInt(n))
	}, ArgsReq(1))
	mrb.DefineClassMethodV(mrb.rangeClass, "__ord_float", func(mrb *MrbState, self Value) Value {
		n := toBig(mrb.GetArgsFirst()).Int64()
		if n < 0 {
			return FloatValue(-math.Float64frombits(uint64(-n)))
		}
		return FloatValue(math.Float64frombits(uint64(n)))
	}, ArgsReq(1))
	mrb.DefineMethodV(ic, "quo", func(mrb *MrbState, self Value) Value {
		recv := self
		if o := mrb.GetArgsFirst(); !o.IsFloat() {
			r, _ := mrb.toRat(self)
			recv = mrb.rationalValue(r)
		}
		v, err := mrb.Funcall(recv, "/", mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsReq(1))

	quo := func(mrb *MrbState, self Value) Value {
		v, err := mrb.Funcall(self, "/", mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	mrb.DefineMethodV(fc, "quo", quo, ArgsReq(1))
	mrb.DefineMethodV(fc, "fdiv", quo, ArgsReq(1))
	fc.DefineAlias("modulo", "%")
	mrb.DefineMethodV(fc, "coerce", func(mrb *MrbState, self Value) Value {
		if mrb.GetArgsFirst().IsNil() {
			return mrb.Raise(mrb.typeError, "can't convert nil into Float")
		}
		v, err := mrb.Funcall(mrb.kernelModule.Value(), "Float", mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.AryNewFromValues(v, self)
	}, ArgsReq(1))
	mrb.DefineMethodV(fc, "next_float", func(mrb *MrbState, self Value) Value {
		return FloatValue(math.Nextafter(self.Float(), math.Inf(1)))
	}, ArgsNone())
	mrb.DefineMethodV(fc, "prev_float", func(mrb *MrbState, self Value) Value {
		return FloatValue(math.Nextafter(self.Float(), math.Inf(-1)))
	}, ArgsNone())
	mrb.DefineMethodV(fc, "numerator", func(mrb *MrbState, self Value) Value {
		r, ok := mrb.toRat(self)
		if !ok {
			return self
		}
		return mrb.bigValue(new(big.Int).Set(r.Num()))
	}, ArgsNone())
	mrb.DefineMethodV(fc, "denominator", func(mrb *MrbState, self Value) Value {
		r, ok := mrb.toRat(self)
		if !ok {
			return IntValue(1)
		}
		return mrb.bigValue(new(big.Int).Set(r.Denom()))
	}, ArgsNone())
	mrb.DefineMethodV(fc, "rationalize", func(mrb *MrbState, self Value) Value {
		x, ok := mrb.toRat(self)
		if !ok {
			return mrb.Raise(mrb.floatDomainError, FloatToS(self.Float()))
		}
		if a := mrb.GetArgs(); len(a) > 0 {
			e, err := mrb.toRatArg(a[0])
			if err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.rationalValue(ratNear(x, e))
		}
		return mrb.rationalValue(floatRationalize(self.Float()))
	}, ArgsOpt(1))
}

func (mrb *MrbState) initRationalMore() {
	rc := mrb.rationalClass
	rc.DefineAlias("magnitude", "abs")
	mrb.DefineMethodV(rc, "rationalize", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if len(a) == 0 {
			return self
		}
		e, err := mrb.toRatArg(a[0])
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.rationalValue(ratNear(self.rat().r, e))
	}, ArgsOpt(1))
	mrb.DefineMethodV(rc, "fdiv", func(mrb *MrbState, self Value) Value {
		x, arg := self.rat().r, mrb.GetArgsFirst()
		y, ok := mrb.toRat(arg)
		if arg.Type() == MrbTTFloat || ok && y.Sign() == 0 {
			f, _ := x.Float64()
			d := 0.0
			if arg.Type() == MrbTTFloat {
				d = arg.Float()
			}
			return FloatValue(f / d)
		}
		if !ok {
			return mrb.Raisef(mrb.typeError, "%s can't be coerced into Rational", mrb.typeNameForError(arg))
		}
		f, _ := new(big.Rat).Quo(x, y).Float64()
		return FloatValue(f)
	}, ArgsReq(1))
	// divmod, % and remainder: of a Rational, or of Floats with a Float
	for _, op := range []string{"divmod", "%", "modulo", "remainder"} {
		mrb.DefineMethodV(rc, op, func(mrb *MrbState, self Value) Value {
			x, arg := self.rat().r, mrb.GetArgsFirst()
			if arg.Type() == MrbTTFloat {
				if arg.Float() == 0 {
					return mrb.Raise(mrb.zeroDivError, "divided by 0")
				}
				f, _ := x.Float64()
				v, err := mrb.Funcall(FloatValue(f), op, arg)
				if err != nil {
					return mrb.RaiseError(err)
				}
				return v
			}
			y, ok := mrb.toRat(arg)
			if !ok {
				return mrb.Raisef(mrb.typeError, "%s can't be coerced into Rational", mrb.typeNameForError(arg))
			}
			if y.Sign() == 0 {
				return mrb.Raise(mrb.zeroDivError, "divided by 0")
			}
			mode := "floor"
			if op == "remainder" {
				mode = "truncate"
			}
			q := ratRound(new(big.Rat).Quo(x, y), mode)
			rest := new(big.Rat).SetInt(q)
			rest.Sub(x, rest.Mul(rest, y))
			if op == "divmod" {
				return mrb.AryNewFromValues(mrb.bigValue(q), mrb.rationalValue(rest))
			}
			return mrb.rationalValue(rest)
		}, ArgsReq(1))
	}
	mrb.DefineMethodV(rc, "**", func(mrb *MrbState, self Value) Value {
		x, y := self.rat().r, mrb.GetArgsFirst()
		var n *big.Int
		switch y.Type() {
		case MrbTTInteger, MrbTTBigInt:
			n = toBig(y)
		case MrbTTRational:
			if y.rat().r.IsInt() {
				n = y.rat().r.Num()
			}
			if x.Sign() == 0 && n == nil {
				if y.rat().r.Sign() < 0 {
					return mrb.Raise(mrb.zeroDivError, "divided by 0")
				}
				return mrb.rationalValue(new(big.Rat))
			}
		case MrbTTFloat:
		default:
			// another Numeric does it (Complex)
			pair, err := mrb.Funcall(y, "coerce", self)
			if err != nil {
				return mrb.Raisef(mrb.typeError, "%s can't be coerced into Rational", mrb.typeNameForError(y))
			}
			v, err := mrb.Funcall(pair.ary().slice()[0], "**", pair.ary().slice()[1])
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		one := big.NewInt(1)
		switch {
		case n == nil:
			f, _ := x.Float64()
			v, err := mrb.Funcall(FloatValue(f), "**", FloatValue(mrb.ratFloat(y)))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		case n.Sign() == 0:
			return mrb.rationalValue(big.NewRat(1, 1))
		case x.Sign() == 0 && n.Sign() < 0:
			return mrb.Raise(mrb.zeroDivError, "divided by 0")
		case x.Sign() == 0:
			return mrb.rationalValue(new(big.Rat))
		case x.IsInt() && x.Num().CmpAbs(one) == 0:
			if x.Sign() < 0 && n.Bit(0) == 1 {
				return self
			}
			return mrb.rationalValue(big.NewRat(1, 1))
		case !n.IsInt64() || abs64(n.Int64()) > 1<<25:
			return mrb.Raise(mrb.argumentError, "exponent is too large")
		}
		e := big.NewInt(abs64(n.Int64()))
		num, den := new(big.Int).Exp(x.Num(), e, nil), new(big.Int).Exp(x.Denom(), e, nil)
		if n.Sign() < 0 {
			num, den = den, num
		}
		return mrb.rationalValue(new(big.Rat).SetFrac(num, den))
	}, ArgsReq(1))
}

func (mrb *MrbState) ratFloat(v Value) float64 {
	if v.Type() == MrbTTRational {
		f, _ := v.rat().r.Float64()
		return f
	}
	return v.Float()
}

// initCoreMoreFast installs Go implementations that override core_more.rb's
// slower Ruby versions (called after loadMrbgems).
func (mrb *MrbState) initCoreMoreFast() {
	symDig := mrb.Intern("dig")
	symAref := mrb.Intern("[]")
	digFn := func(mrb *MrbState, self Value) Value {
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
			case cur.Type() == MrbTTHash && mrb.ClassOf(cur) == mrb.hashClass:
				h := cur.hash()
				if h.defProc == nil {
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
				elems := cur.ary().slice()
				if idx < 0 {
					idx += int64(len(elems))
				}
				if idx < 0 || idx >= int64(len(elems)) {
					cur = nilValue
				} else {
					cur = elems[idx]
				}
			case i == 0:
				v, err := mrb.FuncallArgv(cur, symAref, args[0:1], nil)
				if err != nil {
					return mrb.RaiseError(err)
				}
				cur = v
			default:
				if !mrb.RespondTo(cur, symDig) {
					return mrb.Raisef(mrb.typeError, "%s does not have #dig method", mrb.ClassName(mrb.ObjClass(cur)))
				}
				v, err := mrb.FuncallArgv(cur, symDig, args[i:], nil)
				if err != nil {
					return mrb.RaiseError(err)
				}
				return v
			}
		}
		return cur
	}
	mrb.DefineMethodRaw(mrb.hashClass, symDig, Method{Func: digFn, Aspec: ArgsAny(), special: methodHashDig})
	mrb.DefineMethodRaw(mrb.arrayClass, symDig, Method{Func: digFn, Aspec: ArgsAny(), special: methodHashDig})

	mrb.DefineMethodV(mrb.arrayClass, "transpose", func(mrb *MrbState, self Value) Value {
		rows := self.ary().slice()
		if len(rows) == 0 {
			return mrb.AryNew()
		}
		mat := make([][]Value, len(rows))
		cols := -1
		for i, r := range rows {
			if r.Type() != MrbTTArray {
				var err error
				r, err = mrb.convertType(r, MrbTTArray, "Array", "to_ary")
				if err != nil {
					return mrb.RaiseError(err)
				}
			}
			el := r.ary().slice()
			if cols < 0 {
				cols = len(el)
			} else if len(el) != cols {
				return mrb.Raisef(mrb.indexError, "element size differs (%d should be %d)", len(el), cols)
			}
			mat[i] = el
		}
		out := make([]Value, cols)
		nrows := len(rows)
		for j := 0; j < cols; j++ {
			col := make([]Value, nrows)
			for i := 0; i < nrows; i++ {
				col[i] = mat[i][j]
			}
			out[j] = mrb.aryValue(col)
		}
		return mrb.aryValue(out)
	}, ArgsNone())

	scalarRangeHash := func(v Value) (uint64, bool) {
		switch {
		case v.IsInt():
			return uint64(v.Int()), true
		case v.IsFloat():
			f := v.Float()
			if f == 0 {
				f = 0
			}
			return math.Float64bits(f), true
		case v.IsSym():
			return uint64(v.Sym()), true
		case v.IsNil():
			return 0x517cc1b727220a95, true
		case v.Type() == MrbTTTrue:
			return 0x9e3779b97f4a7c15, true
		case v.Type() == MrbTTFalse:
			return 0x85ebca6b, true
		default:
			return 0, false
		}
	}
	mrb.DefineMethodRaw(mrb.rangeClass, mrb.Intern("min"), Method{Func: rangeMin, Aspec: ArgsOpt(1) | ArgsBlock(), special: methodRangeMin})
	mrb.DefineMethodV(mrb.arrayClass, "bsearch", func(mrb *MrbState, self Value) Value {
		return aryBsearch(mrb, self, false)
	}, ArgsNone())
	mrb.DefineMethodV(mrb.rangeClass, "bsearch", rangeBsearch, ArgsNone())
	mrb.DefineMethodV(mrb.stringClass, "each_byte", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.Type() != MrbTTProc {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("each_byte")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		s := self.str()
		if br, ok := mrb.newBlockRunner(blk); ok {
			if err := br.run(func() error {
				for i := 0; i < len(s.bytes()); i++ {
					if _, err := br.call1(IntValue(int64(s.bytes()[i]))); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		}
		for i := 0; i < len(s.bytes()); i++ {
			if _, ok := mrb.yieldOrRaise(blk, IntValue(int64(s.bytes()[i]))); !ok {
				return nilValue
			}
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(mrb.arrayClass, "bsearch_index", func(mrb *MrbState, self Value) Value {
		return aryBsearch(mrb, self, true)
	}, ArgsNone())
	mrb.DefineMethodV(mrb.rangeClass, "hash", func(mrb *MrbState, self Value) Value {
		r := self.rng()
		var excl uint64
		if r.excl {
			excl = 1
		}
		if bh, ok1 := scalarRangeHash(r.beg); ok1 {
			if eh, ok2 := scalarRangeHash(r.end); ok2 {
				h := uint64(0x9e3779b97f4a7c15) ^ excl
				h = (h ^ bh) * 0x100000001b3
				h = (h ^ eh) * 0x100000001b3
				h ^= h >> 33
				return IntValue(int64(h))
			}
		}
		entered, outer := mrb.c.hashEnter(self.basic())
		if !entered {
			return IntValue(0)
		}
		defer mrb.c.hashLeave(outer)
		h, err := mrb.elemsHashUint64([]Value{r.beg, r.end, BoolValue(r.excl)})
		if err != nil {
			return mrb.RaiseError(err)
		}
		if mrb.c.hashCycle {
			return IntValue(0)
		}
		return IntValue(int64(h))
	}, ArgsNone())
}

func rangeBsearch(mrb *MrbState, self Value) Value {
	r := self.rng()
	b, e := r.beg, r.end
	bOK := b.IsNil() || b.IsInteger() || b.IsFloat()
	eOK := e.IsNil() || e.IsInteger() || e.IsFloat()
	if !bOK || !eOK || (b.IsNil() && e.IsNil()) {
		t := b
		if t.IsNil() {
			t = e
		}
		return mrb.Raisef(mrb.typeError, "can't do binary search for %s", mrb.ClassName(mrb.ObjClass(t)))
	}
	blk := mrb.iterBlock()
	if blk.Type() != MrbTTProc {
		v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("bsearch")))
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	// Fast path for bounded Fixnum ranges with a bytecode/sym block.
	if b.IsInt() && e.IsInt() {
		lo := b.Int()
		hi := e.Int()
		if r.excl {
			hi--
		}
		if lo > hi {
			return nilValue
		}
		var found Value = nilValue
		runSearch := func(yieldFn func(Value) (Value, error)) error {
			for lo <= hi {
				mid := lo + (hi-lo)/2
				mv := IntValue(mid)
				v, err := yieldFn(mv)
				if err != nil {
					return err
				}
				switch {
				case v.Type() == MrbTTTrue:
					found = mv
					hi = mid - 1
				case v.Type() == MrbTTFalse:
					lo = mid + 1
				case v.IsInt():
					n := v.Int()
					if n == 0 {
						found = mv
						return nil
					}
					if n < 0 {
						hi = mid - 1
					} else {
						lo = mid + 1
					}
				case v.IsFloat():
					f := v.Float()
					if f == 0 {
						found = mv
						return nil
					}
					if f < 0 {
						hi = mid - 1
					} else {
						lo = mid + 1
					}
				case v.Type() == MrbTTBigInt:
					s := v.bigint().b.Sign()
					if s == 0 {
						found = mv
						return nil
					}
					if s < 0 {
						hi = mid - 1
					} else {
						lo = mid + 1
					}
				case v.Type() == MrbTTRational:
					s := v.rat().r.Sign()
					if s == 0 {
						found = mv
						return nil
					}
					if s < 0 {
						hi = mid - 1
					} else {
						lo = mid + 1
					}
				case mrb.ObjIsKindOf(v, mrb.numericClass):
					c, err := mrb.FuncallArgv(v, mrb.sym.cmp, []Value{IntValue(0)}, nil)
					if err != nil {
						return err
					}
					if !c.IsInt() {
						return mrb.errorf(mrb.typeError, "wrong argument type %s (must be numeric, true, false or nil)", mrb.ClassName(mrb.ObjClass(v)))
					}
					n := c.Int()
					if n == 0 {
						found = mv
						return nil
					}
					if n < 0 {
						hi = mid - 1
					} else {
						lo = mid + 1
					}
				default:
					return mrb.errorf(mrb.typeError, "wrong argument type %s (must be numeric, true, false or nil)", mrb.ClassName(mrb.ObjClass(v)))
				}
			}
			return nil
		}
		var err error
		if br, ok := mrb.newBlockRunner(blk); ok {
			err = br.run(func() error { return runSearch(br.call1) })
		} else {
			err = runSearch(func(mv Value) (Value, error) { return mrb.yield1(blk, mv) })
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		return found
	}
	// Float / BigInt / beginless / endless: use the general Ruby implementation logic via big.Int.
	isFloat := b.IsFloat() || e.IsFloat()
	var lo, hi *big.Int
	if isFloat {
		lf, hf := math.Inf(-1), math.Inf(1)
		if !b.IsNil() {
			lf = b.Float()
		}
		if !e.IsNil() {
			hf = e.Float()
		}
		if math.IsNaN(lf) || math.IsNaN(hf) {
			return nilValue
		}
		lo = big.NewInt(int64(floatToOrd(lf)))
		hi = big.NewInt(int64(floatToOrd(hf)))
		if r.excl {
			hi.Sub(hi, big.NewInt(1))
		}
	} else if b.IsNil() || e.IsNil() {
		step := big.NewInt(1)
		if e.IsNil() {
			lo = new(big.Int).Set(toBig(b))
			for {
				cand := new(big.Int).Add(lo, step)
				v, err := mrb.yield1(blk, mrb.bigValue(cand))
				if err != nil {
					return mrb.RaiseError(err)
				}
				if v.Type() == MrbTTTrue {
					break
				}
				if v.IsInt() {
					if v.Int() == 0 {
						return mrb.bigValue(cand)
					}
					if v.Int() < 0 {
						break
					}
				} else if v.IsFloat() {
					if v.Float() == 0 {
						return mrb.bigValue(cand)
					}
					if v.Float() < 0 {
						break
					}
				} else if v.Type() != MrbTTFalse && mrb.ObjIsKindOf(v, mrb.numericClass) {
					c, err := mrb.FuncallArgv(v, mrb.sym.cmp, []Value{IntValue(0)}, nil)
					if err != nil {
						return mrb.RaiseError(err)
					}
					if c.IsInt() && c.Int() <= 0 {
						if c.Int() == 0 {
							return mrb.bigValue(cand)
						}
						break
					}
				}
				lo = cand
				step = new(big.Int).Lsh(step, 1)
			}
			hi = new(big.Int).Add(lo, step)
		} else {
			hi = new(big.Int).Set(toBig(e))
			if r.excl {
				hi.Sub(hi, big.NewInt(1))
			}
			for {
				cand := new(big.Int).Sub(hi, step)
				v, err := mrb.yield1(blk, mrb.bigValue(cand))
				if err != nil {
					return mrb.RaiseError(err)
				}
				stop := false
				if v.Type() == MrbTTTrue {
					// continue
				} else if v.IsInt() && v.Int() < 0 {
					// continue
				} else if v.IsFloat() && v.Float() < 0 {
					// continue
				} else {
					stop = true
				}
				if stop {
					break
				}
				hi = cand
				step = new(big.Int).Lsh(step, 1)
			}
			lo = new(big.Int).Sub(hi, step)
		}
	} else {
		lo = new(big.Int).Set(toBig(b))
		hi = new(big.Int).Set(toBig(e))
		if r.excl {
			hi.Sub(hi, big.NewInt(1))
		}
	}
	found := nilValue
	one := big.NewInt(1)
	for lo.Cmp(hi) <= 0 {
		mid := new(big.Int).Add(lo, hi)
		mid.Rsh(mid, 1)
		var val Value
		if isFloat {
			val = FloatValue(ordToFloat(mid.Int64()))
		} else {
			val = mrb.bigValue(new(big.Int).Set(mid))
		}
		v, err := mrb.yield1(blk, val)
		if err != nil {
			return mrb.RaiseError(err)
		}
		switch {
		case v.Type() == MrbTTTrue:
			found = val
			hi = new(big.Int).Sub(mid, one)
		case v.Type() == MrbTTFalse:
			lo = new(big.Int).Add(mid, one)
		case v.IsInt():
			if v.Int() == 0 {
				return val
			}
			if v.Int() < 0 {
				hi = new(big.Int).Sub(mid, one)
			} else {
				lo = new(big.Int).Add(mid, one)
			}
		case v.IsFloat():
			if v.Float() == 0 {
				return val
			}
			if v.Float() < 0 {
				hi = new(big.Int).Sub(mid, one)
			} else {
				lo = new(big.Int).Add(mid, one)
			}
		case mrb.ObjIsKindOf(v, mrb.numericClass):
			c, err := mrb.FuncallArgv(v, mrb.sym.cmp, []Value{IntValue(0)}, nil)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !c.IsInt() {
				return mrb.Raisef(mrb.typeError, "wrong argument type %s (must be numeric, true, false or nil)", mrb.ClassName(mrb.ObjClass(v)))
			}
			if c.Int() == 0 {
				return val
			}
			if c.Int() < 0 {
				hi = new(big.Int).Sub(mid, one)
			} else {
				lo = new(big.Int).Add(mid, one)
			}
		default:
			return mrb.Raisef(mrb.typeError, "wrong argument type %s (must be numeric, true, false or nil)", mrb.ClassName(mrb.ObjClass(v)))
		}
	}
	return found
}

func floatToOrd(f float64) int64 {
	n := int64(math.Float64bits(math.Abs(f)))
	if f < 0 {
		n = -n
	}
	return n
}

func ordToFloat(o int64) float64 {
	if o < 0 {
		return -math.Float64frombits(uint64(-o))
	}
	return math.Float64frombits(uint64(o))
}

func aryBsearch(mrb *MrbState, self Value, returnIndex bool) Value {
	blk := mrb.iterBlock()
	if blk.Type() != MrbTTProc {
		name := "bsearch"
		if returnIndex {
			name = "bsearch_index"
		}
		v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern(name)))
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	ary := self.ary()
	low, high := 0, len(ary.slice())
	satisfied := false
	foundIdx := -1
	classify := func(v Value) (done, smaller bool, err error) {
		switch {
		case v.Type() == MrbTTTrue:
			satisfied = true
			return false, true, nil
		case v.Type() == MrbTTFalse:
			return false, false, nil
		case v.IsInt():
			n := v.Int()
			if n == 0 {
				return true, false, nil
			}
			return false, n < 0, nil
		case v.IsFloat():
			f := v.Float()
			if f == 0 {
				return true, false, nil
			}
			return false, f < 0, nil
		case v.Type() == MrbTTBigInt:
			s := v.bigint().b.Sign()
			if s == 0 {
				return true, false, nil
			}
			return false, s < 0, nil
		case v.Type() == MrbTTRational:
			s := v.rat().r.Sign()
			if s == 0 {
				return true, false, nil
			}
			return false, s < 0, nil
		case mrb.ObjIsKindOf(v, mrb.numericClass):
			c, err := mrb.FuncallArgv(v, mrb.sym.cmp, []Value{IntValue(0)}, nil)
			if err != nil {
				return false, false, err
			}
			if c.IsInt() {
				n := c.Int()
				if n == 0 {
					return true, false, nil
				}
				return false, n < 0, nil
			}
			return false, false, mrb.errorf(mrb.typeError, "wrong argument type %s (must be numeric, true, false or nil)", mrb.ClassName(mrb.ObjClass(v)))
		default:
			return false, false, mrb.errorf(mrb.typeError, "wrong argument type %s (must be numeric, true, false or nil)", mrb.ClassName(mrb.ObjClass(v)))
		}
	}
	step := func(yieldFn func(Value) (Value, error)) error {
		for low < high {
			mid := low + (high-low)/2
			if mid >= len(ary.slice()) {
				high = len(ary.slice())
				continue
			}
			v, err := yieldFn(ary.slice()[mid])
			if err != nil {
				return err
			}
			done, sm, err := classify(v)
			if err != nil {
				return err
			}
			if done {
				foundIdx = mid
				return nil
			}
			if sm {
				high = mid
			} else {
				low = mid + 1
			}
			if high > len(ary.slice()) {
				high = len(ary.slice())
			}
		}
		return nil
	}
	var err error
	if br, ok := mrb.newBlockRunner(blk); ok {
		err = br.run(func() error { return step(br.call1) })
	} else {
		err = step(func(x Value) (Value, error) { return mrb.yield1(blk, x) })
	}
	if err != nil {
		return mrb.RaiseError(err)
	}
	if foundIdx >= 0 {
		if returnIndex {
			return IntValue(int64(foundIdx))
		}
		if foundIdx < len(ary.slice()) {
			return ary.slice()[foundIdx]
		}
		return nilValue
	}
	if !satisfied || low >= len(ary.slice()) {
		return nilValue
	}
	if returnIndex {
		return IntValue(int64(low))
	}
	return ary.slice()[low]
}
