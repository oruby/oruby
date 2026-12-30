// Integer methods pure had not ported (MRI 4.1 semantics): truncate,
// magnitude, ord, ~, [], bit_length, gcd, lcm, gcdlcm, pow, remainder,
// fdiv, coerce, numerator, denominator, allbits?, anybits?, nobits?,
// ceildiv. mruby's extension gems' Ruby (mrbgems.mrb) relies on some of them
// (Array#bsearch_index calls Integer#truncate).
// Port of: none (MRI numeric.c, bignum.c semantics)

package pure

import (
	"math/big"
	"math/bits"
)

func (mrb *MrbState) initIntegerExt() {
	ic := mrb.integerClass
	bigOf := func(mrb *MrbState, v Value) (*big.Int, error) { return mrb.BigInt(v) }
	norm := func(mrb *MrbState, z *big.Int) Value {
		if z.IsInt64() {
			return mrb.IntValue(z.Int64())
		}
		return mrb.BigIntValue(z)
	}
	intArg := func(mrb *MrbState, v Value) (*big.Int, error) {
		iv, err := mrb.convertType(v, MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return nil, err
		}
		return mrb.BigInt(iv)
	}
	mrb.DefineMethodV(ic, "truncate", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if len(args) == 0 {
			return self
		}
		nd, err := intArg(mrb, args[0])
		if err != nil {
			return mrb.RaiseError(err)
		}
		if nd.Sign() >= 0 {
			return self
		}
		z, _ := bigOf(mrb, self)
		p := new(big.Int).Exp(big.NewInt(10), new(big.Int).Neg(nd), nil)
		q := new(big.Int).Quo(z, p) // toward zero
		return norm(mrb, q.Mul(q, p))
	}, ArgsOpt(1))
	mrb.DefineMethodV(ic, "magnitude", func(mrb *MrbState, self Value) Value {
		if self.IsInt() {
			n := self.Int()
			if n < 0 {
				n = -n
			}
			return mrb.IntValue(n)
		}
		z, _ := bigOf(mrb, self)
		return norm(mrb, z.Abs(z))
	}, ArgsNone())
	mrb.DefineMethodV(ic, "ord", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	mrb.DefineMethodV(ic, "numerator", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	mrb.DefineMethodV(ic, "denominator", func(mrb *MrbState, self Value) Value { return IntValue(1) }, ArgsNone())
	mrb.DefineMethodV(ic, "~", func(mrb *MrbState, self Value) Value {
		if self.IsInt() {
			return IntValue(^self.Int())
		}
		z, _ := bigOf(mrb, self)
		return norm(mrb, z.Not(z))
	}, ArgsNone())
	mrb.DefineMethodV(ic, "[]", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if len(a) == 2 || a[0].Type() == MrbTTRange {
			return intBits(mrb, self, a)
		}
		n, err := intArg(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		z, _ := bigOf(mrb, self)
		if n.Sign() < 0 {
			return IntValue(0)
		}
		if !n.IsInt64() || n.Int64() > 1<<30 {
			if z.Sign() < 0 {
				return IntValue(1)
			}
			return IntValue(0)
		}
		// two's complement bit, as MRI's Integer#[]
		if z.Sign() >= 0 {
			return IntValue(int64(z.Bit(int(n.Int64()))))
		}
		t := new(big.Int).Not(z) // -z-1 >= 0: bit of z is the inverse
		return IntValue(int64(1 - t.Bit(int(n.Int64()))))
	}, ArgsArg(1, 1))
	mrb.DefineMethodV(ic, "bit_length", func(mrb *MrbState, self Value) Value {
		if self.IsInt() {
			v := self.Int()
			if v < 0 {
				v = ^v
			}
			return IntValue(int64(bits.Len64(uint64(v))))
		}
		z, _ := bigOf(mrb, self)
		if z.Sign() < 0 {
			z.Not(z)
		}
		return IntValue(int64(z.BitLen()))
	}, ArgsNone())
	gcd := func(mrb *MrbState, self Value) (*big.Int, *big.Int, *big.Int, error) {
		o, err := mrb.BigInt(mrb.GetArgsFirst())
		if err != nil || mrb.GetArgsFirst().Type() != MrbTTInteger && mrb.GetArgsFirst().Type() != MrbTTBigInt {
			return nil, nil, nil, mrb.errorf(mrb.typeError, "not an integer")
		}
		z, _ := bigOf(mrb, self)
		g := new(big.Int).GCD(nil, nil, new(big.Int).Abs(z), new(big.Int).Abs(o))
		return z, o, g, nil
	}
	lcmOf := func(z, o, g *big.Int) *big.Int {
		if g.Sign() == 0 {
			return new(big.Int)
		}
		l := new(big.Int).Mul(new(big.Int).Abs(z), new(big.Int).Abs(o))
		return l.Quo(l, g)
	}
	mrb.DefineMethodV(ic, "gcd", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if self.IsInt() && o.IsInt() {
			a, b := self.Int(), o.Int()
			if a < 0 {
				a = -a
			}
			if b < 0 {
				b = -b
			}
			g := gcdU64(uint64(a), uint64(b))
			if g <= uint64(fixnumMax) {
				return IntValue(int64(g))
			}
			return norm(mrb, new(big.Int).SetUint64(g))
		}
		_, _, g, err := gcd(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return norm(mrb, g)
	}, ArgsReq(1))
	mrb.DefineMethodV(ic, "lcm", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if self.IsInt() && o.IsInt() {
			a, b := self.Int(), o.Int()
			if a < 0 {
				a = -a
			}
			if b < 0 {
				b = -b
			}
			ua, ub := uint64(a), uint64(b)
			if ua == 0 || ub == 0 {
				return IntValue(0)
			}
			g := gcdU64(ua, ub)
			q := ua / g
			if q <= uint64(fixnumMax)/ub {
				return IntValue(int64(q * ub))
			}
		}
		z, o2, g, err := gcd(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return norm(mrb, lcmOf(z, o2, g))
	}, ArgsReq(1))
	mrb.DefineMethodV(ic, "gcdlcm", func(mrb *MrbState, self Value) Value {
		z, o, g, err := gcd(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.aryValue([]Value{norm(mrb, g), norm(mrb, lcmOf(z, o, g))})
	}, ArgsReq(1))
	mrb.DefineMethodV(ic, "pow", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if len(args) < 2 {
			v, err := mrb.Funcall(self, "**", args...)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		if !args[0].IsInteger() {
			return mrb.Raise(mrb.typeError, "Integer#pow() 2nd argument not allowed unless a 1st argument is integer")
		}
		if !args[1].IsInteger() {
			return mrb.Raise(mrb.typeError, "Integer#pow() 2nd argument not allowed unless all arguments are integers")
		}
		if self.IsInt() && args[0].IsInt() && args[1].IsInt() {
			b, e, mod := self.Int(), args[0].Int(), args[1].Int()
			if e < 0 {
				return mrb.Raise(mrb.rangeError, "Integer#pow() 1st argument cannot be negative when 2nd argument specified")
			}
			if mod == 0 {
				return mrb.Raise(mrb.zeroDivError, "divided by 0")
			}
			mabs := uint64(mod)
			if mod < 0 {
				mabs = uint64(-mod)
			}
			r := modPowU64(b, uint64(e), mabs)
			if r != 0 && mod < 0 {
				return IntValue(int64(r) + mod)
			}
			return IntValue(int64(r))
		}
		e, err := intArg(mrb, args[0])
		if err != nil {
			return mrb.RaiseError(err)
		}
		m, err := intArg(mrb, args[1])
		if err != nil {
			return mrb.RaiseError(err)
		}
		if e.Sign() < 0 {
			return mrb.Raise(mrb.rangeError, "Integer#pow() 1st argument cannot be negative when 2nd argument specified")
		}
		if m.Sign() == 0 {
			return mrb.Raise(mrb.zeroDivError, "divided by 0")
		}
		z, _ := bigOf(mrb, self)
		r := new(big.Int).Exp(z, e, new(big.Int).Abs(m))
		// the result has the modulus's sign, as MRI's
		if r.Sign() != 0 && m.Sign() < 0 {
			r.Add(r, m)
		}
		return norm(mrb, r)
	}, ArgsArg(1, 1))
	mrb.DefineMethodV(ic, "remainder", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if self.IsInt() && o.IsInt() {
			b := o.Int()
			if b == 0 {
				return mrb.Raise(mrb.zeroDivError, "divided by 0")
			}
			return IntValue(self.Int() % b)
		}
		switch o.Type() {
		case MrbTTInteger, MrbTTBigInt:
		default:
			return mrb.coerceOp(self, o, "remainder", "Integer")
		case MrbTTFloat:
			v, err := mrb.Funcall(FloatValue(numToF(self)), "remainder", o)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		ob, _ := mrb.BigInt(o)
		if ob.Sign() == 0 {
			return mrb.Raise(mrb.zeroDivError, "divided by 0")
		}
		z, _ := bigOf(mrb, self)
		return norm(mrb, new(big.Int).Rem(z, ob))
	}, ArgsReq(1))
	mrb.DefineMethodV(ic, "fdiv", func(mrb *MrbState, self Value) Value {
		switch o := mrb.GetArgsFirst(); o.Type() {
		case MrbTTInteger, MrbTTBigInt, MrbTTFloat:
		default:
			return mrb.coerceOp(self, o, "fdiv", "Integer")
		}
		if o := mrb.GetArgsFirst(); o.Type() != MrbTTFloat && (o.Type() == MrbTTBigInt || self.Type() == MrbTTBigInt) && !(o.IsInt() && o.Int() == 0) {
			// one rounding, and no Infinity on the way
			f, _ := new(big.Rat).SetFrac(IntegerBig(self), IntegerBig(o)).Float64()
			return FloatValue(f)
		}
		v, err := mrb.Funcall(FloatValue(numToF(self)), "/", mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsReq(1))
	mrb.DefineMethodV(ic, "coerce", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if o.Type() == MrbTTInteger || o.Type() == MrbTTBigInt {
			return mrb.aryValue([]Value{o, self})
		}
		if o.IsNil() {
			return mrb.Raise(mrb.typeError, "can't convert nil into Float")
		}
		f, err := mrb.Funcall(mrb.kernelModule.Value(), "Float", o)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.aryValue([]Value{f, FloatValue(numToF(self))})
	}, ArgsReq(1))
	bitsTest := func(test func(z, m *big.Int) bool) MrbFuncV {
		return func(mrb *MrbState, self Value) Value {
			m, err := intArg(mrb, mrb.GetArgsFirst())
			if err != nil {
				return mrb.RaiseError(err)
			}
			z, _ := bigOf(mrb, self)
			return BoolValue(test(z, m))
		}
	}
	and := func(z, m *big.Int) *big.Int { return new(big.Int).And(z, m) }
	mrb.DefineMethodV(ic, "allbits?", bitsTest(func(z, m *big.Int) bool { return and(z, m).Cmp(m) == 0 }), ArgsReq(1))
	mrb.DefineMethodV(ic, "anybits?", bitsTest(func(z, m *big.Int) bool { return and(z, m).Sign() != 0 }), ArgsReq(1))
	mrb.DefineMethodV(ic, "nobits?", bitsTest(func(z, m *big.Int) bool { return and(z, m).Sign() == 0 }), ArgsReq(1))
	mrb.DefineMethodV(ic, "ceildiv", func(mrb *MrbState, self Value) Value {
		// -(-self).div(other), as MRI's Integer#ceildiv
		n, err := mrb.Funcall(self, "-@")
		if err != nil {
			return mrb.RaiseError(err)
		}
		q, err := mrb.Funcall(n, "div", mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		r, err := mrb.Funcall(q, "-@")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return r
	}, ArgsReq(1))
}

// intBits is int[at, len] and int[range]: those bits as an Integer.
// Port of: numeric.c (int_aref2, rb_int_aref1) of MRI 4.1.
func intBits(mrb *MrbState, self Value, a []Value) Value {
	x, count, open := new(big.Int).Set(toBig(self)), int64(0), false
	var at int64
	var err error
	if len(a) == 2 {
		if at, err = mrb.implicitInt(a[0]); err == nil {
			count, err = mrb.implicitInt(a[1])
		}
	} else {
		r := a[0].rng()
		end := int64(0)
		if !r.end.IsNil() {
			if end, err = mrb.implicitInt(r.end); r.excl {
				end--
			}
		}
		switch {
		case err != nil:
		case r.beg.IsNil():
			mask := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(max(end+1, 0))), big.NewInt(1))
			if mask.And(mask, x).Sign() != 0 {
				return mrb.Raise(mrb.argumentError, "The beginless range for Integer#[] results in infinity")
			}
			return IntValue(0)
		default:
			at, err = mrb.implicitInt(r.beg)
			count, open = end-at+1, r.end.IsNil() || end < at
		}
	}
	if err != nil {
		return mrb.RaiseError(err)
	}
	if at < 0 {
		x.Lsh(x, uint(-at))
	} else {
		x.Rsh(x, uint(at))
	}
	if !open && count >= 0 {
		x.And(x, new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(count)), big.NewInt(1)))
	}
	return mrb.bigValue(x)
}

func gcdU64(a, b uint64) uint64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

func modPowU64(base int64, exp, mod uint64) uint64 {
	if mod == 1 {
		return 0
	}
	var b uint64
	if base >= 0 {
		b = uint64(base) % mod
	} else {
		rem := uint64(-base) % mod
		if rem != 0 {
			b = mod - rem
		}
	}
	res := uint64(1)
	for exp > 0 {
		if exp&1 != 0 {
			hi, lo := bits.Mul64(res, b)
			_, res = bits.Div64(hi, lo, mod)
		}
		exp >>= 1
		if exp > 0 {
			hi, lo := bits.Mul64(b, b)
			_, b = bits.Div64(hi, lo, mod)
		}
	}
	return res
}
