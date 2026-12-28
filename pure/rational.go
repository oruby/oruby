package pure

import (
	"hash/maphash"
	"math"
	"math/big"
	"regexp"
	"strings"
	"unsafe"
)

const rationalDecimal = `(?:[0-9](?:_?[0-9])*(?:\.[0-9](?:_?[0-9])*)?|\.[0-9](?:_?[0-9])*)(?:[eE][+-]?[0-9](?:_?[0-9])*)?`

var rationalPrefix = regexp.MustCompile(`^[\t\n\v\f\r ]*([+-]?` + rationalDecimal + `)(?:/(` + rationalDecimal + `))?`)
var rationalStrict = regexp.MustCompile(`^[\t\n\v\f\r ]*([+-]?` + rationalDecimal + `)(?:/(` + rationalDecimal + `))?[\t\n\v\f\r ]*$`)
var rationalHashSeed = maphash.MakeSeed()

// RRational is a Rational number backed by *big.Rat.
type RRational struct {
	RBasic
	r *big.Rat
}

func (r *RRational) Value() Value { return objValue(&r.RBasic) }

func (v Value) rat() *RRational { return (*RRational)(unsafe.Pointer(v.objBasic())) }

func (mrb *MrbState) rationalValue(r *big.Rat) Value {
	rr := &RRational{r: new(big.Rat).Set(r)}
	rr.tt = MrbTTRational
	rr.setClass(mrb.rationalClass)
	return mrb.registerObj(&rr.RBasic)
}

func (mrb *MrbState) toRat(v Value) (*big.Rat, bool) {
	switch v.Type() {
	case MrbTTRational:
		return new(big.Rat).Set(v.rat().r), true
	case MrbTTInteger:
		return new(big.Rat).SetInt64(v.Int()), true
	case MrbTTBigInt:
		return new(big.Rat).SetInt(v.bigint().b), true
	case MrbTTFloat:
		f := v.Float64()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, false
		}
		return new(big.Rat).SetFloat64(f), true
	}
	return nil, false
}

func (mrb *MrbState) parseRationalString(v Value) (*big.Rat, error) {
	parts := rationalStrict.FindStringSubmatch(v.String())
	if parts == nil {
		return nil, mrb.errorf(mrb.argumentError, "invalid value for convert(): %s", mrb.inspectString(v))
	}
	r := new(big.Rat)
	if _, ok := r.SetString(strings.ReplaceAll(parts[1], "_", "")); !ok {
		return nil, mrb.errorf(mrb.rangeError, "rational exponent out of range")
	}
	if parts[2] != "" {
		d, ok := new(big.Rat).SetString(strings.ReplaceAll(parts[2], "_", ""))
		if !ok {
			return nil, mrb.errorf(mrb.rangeError, "rational exponent out of range")
		}
		if d.Sign() == 0 {
			return nil, mrb.errorf(mrb.zeroDivError, "divided by 0")
		}
		r.Quo(r, d)
	}
	return r, nil
}

func (mrb *MrbState) toRatArg(v Value) (*big.Rat, error) {
	if v.Type() == MrbTTString {
		return mrb.parseRationalString(v)
	}
	if r, ok := mrb.toRat(v); ok {
		return r, nil
	}
	if v.Type() == MrbTTFloat {
		return nil, mrb.errorf(mrb.floatDomainError, "%s", FloatToS(v.Float()))
	}
	return nil, mrb.errorf(mrb.typeError, "can't convert %s into Rational", mrb.typeNameForError(v))
}

func (mrb *MrbState) initRational() {
	mrb.DefineClass("Complex", mrb.numericClass)
	rc := mrb.DefineClass("Rational", mrb.numericClass)
	mrb.rationalClass = rc

	mrb.DefineModuleFunctionV(mrb.kernelModule, "Rational", func(mrb *MrbState, self Value) Value {
		a := mrb.positionalArgs()
		exception := true
		if kw := mrb.KeywordArgsValue(); kw.IsHash() {
			if v, ok := kw.hash().get(mrb, SymbolValue(mrb.sym.exception)); ok {
				exception = v.Truthy()
			}
		}
		if len(a) < 1 || len(a) > 2 {
			return mrb.RaiseError(mrb.argnumErrorRange(len(a), 1, 2))
		}
		num, err := mrb.toRatArg(a[0])
		if err != nil && !exception {
			mrb.ClearExc()
			return nilValue
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		if len(a) == 2 {
			den, err2 := mrb.toRatArg(a[1])
			if err2 != nil && !exception {
				mrb.ClearExc()
				return nilValue
			}
			if err2 != nil {
				return mrb.RaiseError(err2)
			}
			if den.Sign() == 0 {
				return mrb.Raise(mrb.zeroDivError, "divided by 0")
			}
			num.Quo(num, den)
		}
		return mrb.rationalValue(num)
	}, ArgsAny())

	mrb.DefineMethodV(mrb.integerClass, "to_r", func(mrb *MrbState, self Value) Value {
		r, _ := mrb.toRat(self)
		return mrb.rationalValue(r)
	}, ArgsNone())

	mrb.DefineMethodV(mrb.floatClass, "to_r", func(mrb *MrbState, self Value) Value {
		r, ok := mrb.toRat(self)
		if !ok {
			return mrb.Raise(mrb.floatDomainError, FloatToS(self.Float()))
		}
		return mrb.rationalValue(r)
	}, ArgsNone())

	mrb.DefineMethodV(mrb.stringClass, "to_r", func(mrb *MrbState, self Value) Value {
		r := new(big.Rat)
		parts := rationalPrefix.FindStringSubmatch(self.String())
		if parts == nil {
			return mrb.rationalValue(r)
		}
		if _, ok := r.SetString(strings.ReplaceAll(parts[1], "_", "")); !ok {
			return mrb.Raise(mrb.rangeError, "rational exponent out of range")
		}
		if parts[2] != "" {
			d, ok := new(big.Rat).SetString(strings.ReplaceAll(parts[2], "_", ""))
			if !ok {
				return mrb.Raise(mrb.rangeError, "rational exponent out of range")
			}
			if d.Sign() == 0 {
				return mrb.Raise(mrb.zeroDivError, "divided by 0")
			}
			r.Quo(r, d)
		}
		return mrb.rationalValue(r)
	}, ArgsNone())

	mrb.DefineMethodV(rc, "numerator", func(mrb *MrbState, self Value) Value {
		return mrb.bigValue(new(big.Int).Set(self.rat().r.Num()))
	}, ArgsNone())
	mrb.DefineMethodV(rc, "denominator", func(mrb *MrbState, self Value) Value {
		return mrb.bigValue(new(big.Int).Set(self.rat().r.Denom()))
	}, ArgsNone())
	mrb.DefineMethodV(rc, "to_r", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	mrb.DefineMethodV(rc, "to_i", func(mrb *MrbState, self Value) Value {
		r := self.rat().r
		q := new(big.Int).Quo(r.Num(), r.Denom())
		return mrb.bigValue(q)
	}, ArgsNone())
	rc.DefineAlias("to_int", "to_i")
	// floor, ceil, truncate and round([ndigits][, half:]): with ndigits > 0
	// a Rational, otherwise an Integer. Port of: rational.c (f_round_common,
	// nurat_round_half_up/_even/_down) of MRI 4.1.
	for _, name := range []string{"floor", "ceil", "truncate", "round"} {
		mode := name
		mrb.DefineMethodV(rc, name, func(mrb *MrbState, self Value) Value {
			args := mrb.positionalArgs()
			nd := int64(0)
			if len(args) > 0 {
				v, err := mrb.convertType(args[0], MrbTTInteger, "Integer", "to_int")
				if err != nil {
					return mrb.RaiseError(err)
				}
				nd = v.Int()
			}
			m := mode
			if mode == "round" {
				m = "up"
				if kw := mrb.KeywordArgsValue(); kw.Type() == MrbTTHash {
					if h, _ := kw.hash().get(mrb, SymbolValue(mrb.Intern("half"))); !h.IsNil() {
						name := ""
						if h.IsSym() {
							name = mrb.Name(h.Sym())
						} else if h.IsString() {
							name = h.String()
						}
						switch name {
						case "up":
						case "even", "down":
							m = name
						default:
							if name == "" {
								name = mrb.inspectString(h)
							}
							return mrb.Raisef(mrb.argumentError, "invalid rounding mode: %s", name)
						}
					}
				}
			}
			scale := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(abs64(nd)), nil))
			x := new(big.Rat).Set(self.rat().r)
			if nd >= 0 {
				x.Mul(x, scale)
			} else {
				x.Quo(x, scale)
			}
			q := ratRound(x, m)
			if nd < 1 {
				if nd < 0 {
					q.Mul(q, scale.Num())
				}
				return mrb.bigValue(q)
			}
			return mrb.rationalValue(new(big.Rat).Quo(new(big.Rat).SetInt(q), scale))
		}, ArgsOpt(1)|ArgsKey(0, true))
	}
	mrb.DefineMethodV(rc, "to_f", func(mrb *MrbState, self Value) Value {
		f, _ := self.rat().r.Float64()
		return FloatValue(f)
	}, ArgsNone())
	mrb.DefineMethodV(rc, "to_s", func(mrb *MrbState, self Value) Value {
		return mrb.StrNew(self.rat().r.String())
	}, ArgsNone())
	mrb.DefineMethodV(rc, "inspect", func(mrb *MrbState, self Value) Value {
		r := self.rat().r
		return mrb.StrNew("(" + r.Num().String() + "/" + r.Denom().String() + ")")
	}, ArgsNone())
	mrb.DefineMethodV(rc, "-@", func(mrb *MrbState, self Value) Value {
		return mrb.rationalValue(new(big.Rat).Neg(self.rat().r))
	}, ArgsNone())
	mrb.DefineMethodV(rc, "abs", func(mrb *MrbState, self Value) Value {
		return mrb.rationalValue(new(big.Rat).Abs(self.rat().r))
	}, ArgsNone())
	mrb.DefineMethodV(rc, "==", func(mrb *MrbState, self Value) Value {
		other, ok := mrb.toRat(mrb.GetArgsFirst())
		if !ok {
			return falseValue
		}
		return BoolValue(self.rat().r.Cmp(other) == 0)
	}, ArgsReq(1))
	mrb.DefineMethodV(rc, "eql?", func(mrb *MrbState, self Value) Value {
		other := mrb.GetArgsFirst()
		return BoolValue(other.Type() == MrbTTRational && self.rat().r.Cmp(other.rat().r) == 0)
	}, ArgsReq(1))
	mrb.DefineMethodV(rc, "hash", func(mrb *MrbState, self Value) Value {
		return IntValue(int64(maphash.String(rationalHashSeed, self.rat().r.RatString()) >> 2))
	}, ArgsNone())
	mrb.DefineMethodV(rc, "<=>", func(mrb *MrbState, self Value) Value {
		other, ok := mrb.toRat(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		return IntValue(int64(self.rat().r.Cmp(other)))
	}, ArgsReq(1))
	coerceBinOp := func(mrb *MrbState, self, rhs Value, op string) Value {
		if !mrb.RespondTo(rhs, mrb.Intern("coerce")) {
			return mrb.Raisef(mrb.typeError, "%s can't be coerced into Rational", mrb.typeNameForError(rhs))
		}
		pair, err := mrb.Funcall(rhs, "coerce", self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if pair.Type() != MrbTTArray || len(pair.ary().slice()) != 2 {
			return mrb.Raise(mrb.typeError, "coerce must return [x, y]")
		}
		v, err := mrb.Funcall(pair.ary().slice()[0], op, pair.ary().slice()[1])
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	for _, op := range []struct {
		name string
		fn   func(a, b *big.Rat) *big.Rat
	}{
		{"+", func(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }},
		{"-", func(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }},
		{"*", func(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }},
	} {
		opName, fn := op.name, op.fn
		mrb.DefineMethodV(rc, opName, func(mrb *MrbState, self Value) Value {
			rhs := mrb.GetArgsFirst()
			if rhs.Type() == MrbTTFloat {
				af, _ := self.rat().r.Float64()
				bf := rhs.Float64()
				switch opName {
				case "+":
					return FloatValue(af + bf)
				case "-":
					return FloatValue(af - bf)
				case "*":
					return FloatValue(af * bf)
				}
			}
			other, ok := mrb.toRat(rhs)
			if !ok {
				return coerceBinOp(mrb, self, rhs, opName)
			}
			return mrb.rationalValue(fn(self.rat().r, other))
		}, ArgsReq(1))
	}
	divFn := func(mrb *MrbState, self Value) Value {
		rhs := mrb.GetArgsFirst()
		if rhs.Type() == MrbTTFloat {
			af, _ := self.rat().r.Float64()
			return FloatValue(af / rhs.Float64())
		}
		other, ok := mrb.toRat(rhs)
		if !ok {
			return coerceBinOp(mrb, self, rhs, "/")
		}
		if other.Sign() == 0 {
			return mrb.Raise(mrb.zeroDivError, "divided by 0")
		}
		return mrb.rationalValue(new(big.Rat).Quo(self.rat().r, other))
	}
	mrb.DefineMethodV(rc, "/", divFn, ArgsReq(1))
	mrb.DefineMethodV(rc, "quo", divFn, ArgsReq(1))
	mrb.DefineMethodV(rc, "div", func(mrb *MrbState, self Value) Value {
		other, ok := mrb.toRat(mrb.GetArgsFirst())
		if !ok {
			return mrb.Raisef(mrb.typeError, "%s can't be coerced into Rational", mrb.typeNameForError(mrb.GetArgsFirst()))
		}
		if other.Sign() == 0 {
			return mrb.Raise(mrb.zeroDivError, "divided by 0")
		}
		qRat := new(big.Rat).Quo(self.rat().r, other)
		q, rem := new(big.Int), new(big.Int)
		q.QuoRem(qRat.Num(), qRat.Denom(), rem)
		if rem.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		}
		return mrb.bigValue(q)
	}, ArgsReq(1))
	mrb.DefineMethodV(rc, "coerce", func(mrb *MrbState, self Value) Value {
		if o := mrb.GetArgsFirst(); o.IsFloat() {
			return mrb.AryNewFromValues(o, FloatValue(mrb.ratFloat(self)))
		}
		other, ok := mrb.toRat(mrb.GetArgsFirst())
		if !ok {
			return mrb.Raisef(mrb.typeError, "%s can't be coerced into Rational", mrb.ClassName(mrb.ObjClass(mrb.GetArgsFirst())))
		}
		return mrb.AryNewFromValues(mrb.rationalValue(other), self)
	}, ArgsReq(1))
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// ratRound rounds r to an integer: floor, ceil, truncate, or the nearest
// with ties up (away from zero), even or down (toward zero)
func ratRound(r *big.Rat, mode string) *big.Int {
	num, den := r.Num(), r.Denom()
	q, rem := new(big.Int), new(big.Int)
	q.QuoRem(num, den, rem) // truncated toward zero
	switch mode {
	case "truncate":
		return q
	case "floor":
		if rem.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		}
		return q
	case "ceil":
		if rem.Sign() > 0 {
			q.Add(q, big.NewInt(1))
		}
		return q
	}
	// compare 2|rem| with den
	twice := new(big.Int).Abs(rem)
	twice.Lsh(twice, 1)
	c := twice.Cmp(den)
	away := c > 0 || c == 0 && (mode == "up" || mode == "even" && q.Bit(0) == 1)
	if away {
		if num.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	return q
}
