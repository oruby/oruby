// Ruby methods of Integer, Float and Numeric.
// Port of: src/numeric.c, mrbgems/mruby-numeric-ext

package pure

import (
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (mrb *MrbState) initNumeric() {
	ic, fc, nc := mrb.integerClass, mrb.floatClass, mrb.numericClass
	for _, op := range []Opcode{OpADD, OpSUB, OpMUL, OpDIV} {
		op := op
		f := func(mrb *MrbState, self Value) Value { return mrb.numArith(op, self, mrb.GetArgsFirst()) }
		mrb.DefineMethodV(ic, mrb.Name(arithSym(mrb, op)), f, ArgsReq(1))
		mrb.DefineMethodV(fc, mrb.Name(arithSym(mrb, op)), f, ArgsReq(1))
	}
	for _, op := range []Opcode{OpLT, OpLE, OpGT, OpGE} {
		op := op
		f := func(mrb *MrbState, self Value) Value {
			o := mrb.GetArgsFirst()
			if v, ok := mrb.numCompare(op, self, o); ok {
				return v
			}
			// rb_num_coerce_relop: the coerced pair compared
			a, b, ok, err := mrb.numCoerce(self, o)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !ok {
				return mrb.Raisef(mrb.argumentError, "comparison of %s with %s failed: coercion was not possible",
					mrb.ClassName(mrb.ObjClass(self)), mrb.cmpErrDesc(o))
			}
			r, err := mrb.FuncallArgv(a, arithSym(mrb, op), []Value{b}, nil)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if r.IsNil() {
				return mrb.Raisef(mrb.argumentError, "comparison of %s with %s failed: comparator returned nil",
					mrb.ClassName(mrb.ObjClass(self)), mrb.cmpErrDesc(o))
			}
			return r
		}
		mrb.DefineMethodV(ic, mrb.Name(arithSym(mrb, op)), f, ArgsReq(1))
		mrb.DefineMethodV(fc, mrb.Name(arithSym(mrb, op)), f, ArgsReq(1))
	}
	// == gets its own special so call sites (eqValue) can inline the builtin
	// comparison for plain Integers, whose Values are equal exactly when
	// identical; redefinitions replace the method and miss the guard.
	numEq := func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if v, ok := mrb.numCompare(OpEQ, self, o); ok {
			return v
		}
		// num_equal: another kind of number decides (o == self), once per
		// pair (a == that comes back here is false, as exec_recursive)
		if o.IsNil() || o.IsTrue() || o.IsFalse() || o.IsSym() || o.Type() == MrbTTString {
			return falseValue
		}
		for _, pr := range mrb.numEqActive {
			if pr[0] == self && pr[1] == o {
				return falseValue
			}
		}
		mrb.numEqActive = append(mrb.numEqActive, [2]Value{self, o})
		r, err := mrb.FuncallArgv(o, mrb.sym.eq, []Value{self}, nil)
		mrb.numEqActive = mrb.numEqActive[:len(mrb.numEqActive)-1]
		if err != nil {
			return mrb.RaiseError(err)
		}
		return BoolValue(r.Truthy())
	}
	mrb.DefineMethodRaw(ic, mrb.sym.eq, Method{Func: numEq, Aspec: ArgsReq(1), special: methodNumEqual})
	mrb.DefineMethodRaw(fc, mrb.sym.eq, Method{Func: numEq, Aspec: ArgsReq(1), special: methodNumEqual})
	cmp := func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		lt, ok1 := mrb.numCompare(OpLT, self, o)
		eq, ok2 := mrb.numCompare(OpEQ, self, o)
		if !ok1 || !ok2 {
			// rb_num_coerce_cmp: nil unless the coerced pair compares
			a, b, ok, err := mrb.numCoerce(self, o)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !ok {
				return nilValue
			}
			r, err := mrb.FuncallArgv(a, mrb.Intern("<=>"), []Value{b}, nil)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return r
		}
		switch {
		case lt.Truthy():
			return IntValue(-1)
		case eq.Truthy():
			return IntValue(0)
		}
		if self.IsFloat() && math.IsNaN(self.Float()) || o.IsFloat() && math.IsNaN(o.Float()) {
			return nilValue
		}
		return IntValue(1)
	}
	mrb.DefineMethodRaw(ic, mrb.Intern("<=>"), Method{Func: cmp, Aspec: ArgsReq(1), special: methodBuiltinCmp})
	mrb.DefineMethodV(ic, "div", intDiv, ArgsReq(1))
	// Integer#size: the machine word for one that fits it, else the bytes
	// its magnitude needs (MRI 4.1: (2**64).size == 9)
	mrb.DefineMethodV(ic, "size", func(mrb *MrbState, self Value) Value {
		if self.IsInt() {
			return IntValue(8)
		}
		z, err := mrb.BigInt(self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if n := (z.BitLen() + 7) / 8; n > 8 {
			return IntValue(int64(n))
		}
		return IntValue(8)
	}, ArgsNone())
	mrb.DefineMethodRaw(fc, mrb.Intern("<=>"), Method{Func: cmp, Aspec: ArgsReq(1), special: methodBuiltinCmp})
	mrb.DefineMethodV(ic, "eql?", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if self.IsInt() && o.IsInt() {
			return BoolValue(self == o)
		}
		if !o.IsInt() && o.Type() != MrbTTBigInt {
			return falseValue
		}
		return BoolValue(toBig(self).Cmp(toBig(o)) == 0)
	}, ArgsReq(1))
	mrb.DefineMethodV(ic, "%", intMod, ArgsReq(1))
	mrb.DefineMethodV(ic, "modulo", intMod, ArgsReq(1))
	mrb.DefineMethodV(ic, "**", intPow, ArgsReq(1))
	mrb.DefineMethodV(ic, "-@", func(mrb *MrbState, self Value) Value { return mrb.numArith(OpSUB, IntValue(0), self) }, ArgsNone())
	mrb.DefineMethodRaw(ic, mrb.Intern("&"), Method{Func: intBitop('&'), Aspec: ArgsReq(1), special: methodIntAnd})
	mrb.DefineMethodRaw(ic, mrb.Intern("|"), Method{Func: intBitop('|'), Aspec: ArgsReq(1), special: methodIntOr})
	mrb.DefineMethodRaw(ic, mrb.Intern("^"), Method{Func: intBitop('^'), Aspec: ArgsReq(1), special: methodIntXor})
	mrb.DefineMethodV(ic, "<<", intBitop('<'), ArgsReq(1))
	mrb.DefineMethodV(ic, ">>", intBitop('>'), ArgsReq(1))
	mrb.DefineMethodRaw(ic, mrb.Intern("to_s"), Method{Func: intToS, Aspec: ArgsOpt(1), special: methodIntToS})
	mrb.DefineMethodV(ic, "inspect", intToS, ArgsOpt(1))
	mrb.DefineMethodV(ic, "to_i", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	mrb.DefineMethodV(ic, "to_int", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	mrb.DefineMethodV(ic, "to_f", func(mrb *MrbState, self Value) Value {
		if self.IsInt() {
			return FloatValue(float64(self.Int()))
		}
		f, _ := new(big.Float).SetInt(toBig(self)).Float64()
		return FloatValue(f)
	}, ArgsNone())
	mrb.DefineMethodV(ic, "chr", integerChr, ArgsOpt(1))
	mrb.DefineMethodV(ic, "hash", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	mrb.DefineMethodRaw(ic, mrb.Intern("times"), Method{Func: func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.IsNil() {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("times")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		n := self.Int()
		if n <= 0 {
			return self
		}
		if br, ok := mrb.newBlockRunner(blk); ok {
			if err := br.run(func() error {
				arena := len(mrb.gcArena)
				for i := int64(0); i < n; i++ {
					if _, err := br.call1(IntValue(i)); err != nil {
						return err
					}
					if i&255 == 255 {
						if len(mrb.gcArena) != arena {
							mrb.gcArena = mrb.gcArena[:arena]
						}
						if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
							mrb.maybeGC()
						}
					}
				}
				if len(mrb.gcArena) != arena {
					mrb.gcArena = mrb.gcArena[:arena]
				}
				return nil
			}); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		}
		arena := len(mrb.gcArena)
		for i := int64(0); i < n; i++ {
			if _, err := mrb.yield1(blk, IntValue(i)); err != nil {
				return mrb.RaiseError(err)
			}
			if i&255 == 255 {
				if len(mrb.gcArena) != arena {
					mrb.gcArena = mrb.gcArena[:arena]
				}
				if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
					mrb.maybeGC()
				}
			}
		}
		if len(mrb.gcArena) != arena {
			mrb.gcArena = mrb.gcArena[:arena]
		}
		return self
	}, Aspec: ArgsNone(), special: methodIntTimes})
	mrb.DefineMethodV(ic, "upto", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		toArg := mrb.GetArgsFirst()
		if blk.IsNil() {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("upto")), toArg)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		if self.Type() == MrbTTBigInt || toArg.Type() == MrbTTBigInt {
			if err := mrb.bigUpDown(self, toArg, blk, true); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		}
		to, ok := mrb.stepLimit(self, toArg, math.Floor)
		if !ok {
			return nilValue
		}
		if br, ok := mrb.newBlockRunner(blk); ok {
			if err := br.run(func() error {
				arena := len(mrb.gcArena)
				for i := self.Int(); i <= to; i++ {
					if _, err := br.call1(mrb.FixnumValue(i)); err != nil {
						return err
					}
					if i&255 == 255 {
						if len(mrb.gcArena) != arena {
							mrb.gcArena = mrb.gcArena[:arena]
						}
						if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
							mrb.maybeGC()
						}
					}
				}
				if len(mrb.gcArena) != arena {
					mrb.gcArena = mrb.gcArena[:arena]
				}
				return nil
			}); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		}
		arena := len(mrb.gcArena)
		for i := self.Int(); i <= to; i++ {
			if _, err := mrb.Yield(blk, mrb.FixnumValue(i)); err != nil {
				return mrb.RaiseError(err)
			}
			if i&255 == 255 {
				if len(mrb.gcArena) != arena {
					mrb.gcArena = mrb.gcArena[:arena]
				}
				if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
					mrb.maybeGC()
				}
			}
		}
		if len(mrb.gcArena) != arena {
			mrb.gcArena = mrb.gcArena[:arena]
		}
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(ic, "downto", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		toArg := mrb.GetArgsFirst()
		if blk.IsNil() {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("downto")), toArg)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		if self.Type() == MrbTTBigInt || toArg.Type() == MrbTTBigInt {
			if err := mrb.bigUpDown(self, toArg, blk, false); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		}
		to, ok := mrb.stepLimit(self, toArg, math.Ceil)
		if !ok {
			return nilValue
		}
		if br, ok := mrb.newBlockRunner(blk); ok {
			if err := br.run(func() error {
				arena := len(mrb.gcArena)
				for i := self.Int(); i >= to; i-- {
					if _, err := br.call1(mrb.FixnumValue(i)); err != nil {
						return err
					}
					if i&255 == 255 {
						if len(mrb.gcArena) != arena {
							mrb.gcArena = mrb.gcArena[:arena]
						}
						if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
							mrb.maybeGC()
						}
					}
				}
				if len(mrb.gcArena) != arena {
					mrb.gcArena = mrb.gcArena[:arena]
				}
				return nil
			}); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		}
		arena := len(mrb.gcArena)
		for i := self.Int(); i >= to; i-- {
			if _, err := mrb.Yield(blk, mrb.FixnumValue(i)); err != nil {
				return mrb.RaiseError(err)
			}
			if i&255 == 255 {
				if len(mrb.gcArena) != arena {
					mrb.gcArena = mrb.gcArena[:arena]
				}
				if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
					mrb.maybeGC()
				}
			}
		}
		if len(mrb.gcArena) != arena {
			mrb.gcArena = mrb.gcArena[:arena]
		}
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(ic, "succ", func(mrb *MrbState, self Value) Value { return mrb.numArith(OpADD, self, IntValue(1)) }, ArgsNone())
	mrb.DefineMethodV(ic, "pred", func(mrb *MrbState, self Value) Value { return mrb.numArith(OpSUB, self, IntValue(1)) }, ArgsNone())
	mrb.DefineMethodV(ic, "even?", func(mrb *MrbState, self Value) Value {
		if self.IsInt() {
			return BoolValue(self.Int()&1 == 0)
		}
		return BoolValue(toBig(self).Bit(0) == 0)
	}, ArgsNone())
	mrb.DefineMethodV(ic, "odd?", func(mrb *MrbState, self Value) Value {
		if self.IsInt() {
			return BoolValue(self.Int()&1 != 0)
		}
		return BoolValue(toBig(self).Bit(0) == 1)
	}, ArgsNone())
	// the sign of a Fixnum or a Bignum (a Bignum is never zero)
	intSign := func(v Value) int {
		if v.IsInt() {
			switch i := v.Int(); {
			case i > 0:
				return 1
			case i < 0:
				return -1
			}
			return 0
		}
		return toBig(v).Sign()
	}
	mrb.DefineMethodV(ic, "zero?", func(mrb *MrbState, self Value) Value { return BoolValue(intSign(self) == 0) }, ArgsNone())
	mrb.DefineMethodV(ic, "positive?", func(mrb *MrbState, self Value) Value { return BoolValue(intSign(self) > 0) }, ArgsNone())
	mrb.DefineMethodV(ic, "negative?", func(mrb *MrbState, self Value) Value { return BoolValue(intSign(self) < 0) }, ArgsNone())
	// flo_abs: clears the sign bit, so (-0.0).abs is 0.0
	floAbs := func(mrb *MrbState, self Value) Value { return FloatValue(math.Abs(self.Float())) }
	mrb.DefineMethodV(fc, "abs", floAbs, ArgsNone())
	mrb.DefineMethodV(fc, "magnitude", floAbs, ArgsNone())
	mrb.DefineMethodV(fc, "positive?", func(mrb *MrbState, self Value) Value { return BoolValue(self.IsFloat() && self.Float() > 0) }, ArgsNone())
	mrb.DefineMethodV(fc, "negative?", func(mrb *MrbState, self Value) Value { return BoolValue(self.IsFloat() && self.Float() < 0) }, ArgsNone())
	mrb.DefineMethodV(ic, "abs", func(mrb *MrbState, self Value) Value {
		if self.IsInt() {
			n := self.Int()
			if n < 0 {
				n = -n
			}
			return mrb.IntValue(n)
		}
		return mrb.bigValue(new(big.Int).Abs(toBig(self)))
	}, ArgsNone())
	mrb.DefineMethodV(ic, "round", func(mrb *MrbState, self Value) Value { return intRound(mrb, self, 0) }, ArgsOpt(1)|ArgsKey(1, false))
	mrb.DefineMethodV(ic, "floor", func(mrb *MrbState, self Value) Value { return intRound(mrb, self, -1) }, ArgsOpt(1))
	mrb.DefineMethodV(ic, "ceil", func(mrb *MrbState, self Value) Value { return intRound(mrb, self, 1) }, ArgsOpt(1))

	mrb.DefineMethodV(fc, "to_s", func(mrb *MrbState, self Value) Value { return mrb.StrNew(FloatToS(self.Float())) }, ArgsNone())
	mrb.DefineMethodV(fc, "inspect", func(mrb *MrbState, self Value) Value { return mrb.StrNew(FloatToS(self.Float())) }, ArgsNone())
	mrb.DefineMethodV(nc, "__coerce_step_counter", func(mrb *MrbState, self Value) Value {
		if mrb.GetArgsFirst().IsFloat() {
			return FloatValue(numToF(self))
		}
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(nc, "coerce", func(mrb *MrbState, self Value) Value {
		other := mrb.GetArgsFirst()
		if mrb.ObjClass(self) == mrb.ObjClass(other) {
			return mrb.AryNewFromValues(other, self)
		}
		y, err := mrb.Funcall(mrb.kernelModule.Value(), "Float", other)
		if err != nil {
			return mrb.RaiseError(err)
		}
		x, err := mrb.Funcall(mrb.kernelModule.Value(), "Float", self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.AryNewFromValues(y, x)
	}, ArgsReq(1))
	mrb.DefineMethodV(fc, "to_f", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	mrb.DefineMethodV(fc, "to_i", floatToI, ArgsNone())
	mrb.DefineMethodV(fc, "to_int", floatToI, ArgsNone())
	mrb.DefineMethodV(fc, "truncate", func(mrb *MrbState, self Value) Value {
		if self.Float() < 0 {
			return mrb.floatRound(self, "ceil")
		}
		return mrb.floatRound(self, "floor")
	}, ArgsOpt(1))
	mrb.DefineMethodV(fc, "floor", func(mrb *MrbState, self Value) Value { return mrb.floatRound(self, "floor") }, ArgsOpt(1))
	mrb.DefineMethodV(fc, "ceil", func(mrb *MrbState, self Value) Value { return mrb.floatRound(self, "ceil") }, ArgsOpt(1))
	mrb.DefineMethodV(fc, "round", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		f := self.Float()
		if len(args) == 0 {
			return mrb.floatToInt(math.Round(f))
		}
		return mrb.floatRound(self, "round")
	}, ArgsOpt(1)|ArgsKey(1, false))
	mrb.DefineMethodV(fc, "hash", func(mrb *MrbState, self Value) Value {
		f := self.Float()
		if f == 0 {
			f = 0 // -0.0 eql? 0.0
		}
		bits := math.Float64bits(f)
		h := int64((bits ^ (bits >> 32)) & 0x3fffffffffffffff)
		return IntValue(h)
	}, ArgsNone())
	// Numeric#remainder: x - y * (x / y).truncate
	mrb.DefineMethodV(nc, "remainder", func(mrb *MrbState, self Value) Value {
		y := mrb.GetArgsFirst()
		z, err := mrb.Funcall(self, "%", y)
		if err != nil {
			return mrb.RaiseError(err)
		}
		zero, err := mrb.Funcall(z, "!=", IntValue(0))
		if err != nil || !zero.Truthy() {
			return z
		}
		selfNeg, err := mrb.Funcall(self, "<", IntValue(0))
		if err != nil {
			return mrb.RaiseError(err)
		}
		yNeg, err := mrb.Funcall(y, "<", IntValue(0))
		if err != nil {
			return mrb.RaiseError(err)
		}
		if selfNeg.Truthy() != yNeg.Truthy() {
			res, err := mrb.Funcall(z, "-", y)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return res
		}
		return z
	}, ArgsReq(1))
	mrb.DefineMethodV(fc, "remainder", func(mrb *MrbState, self Value) Value {
		y, err := mrb.floatArg(mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		if y == 0 {
			return mrb.Raise(mrb.zeroDivError, "divided by 0")
		}
		return FloatValue(math.Mod(self.Float(), y))
	}, ArgsReq(1))
	mrb.DefineMethodV(nc, "infinite?", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsNone())
	mrb.DefineMethodV(nc, "finite?", func(mrb *MrbState, self Value) Value { return trueValue }, ArgsNone())
	mrb.DefineMethodV(fc, "nan?", func(mrb *MrbState, self Value) Value { return BoolValue(math.IsNaN(self.Float())) }, ArgsNone())
	mrb.DefineMethodV(fc, "finite?", func(mrb *MrbState, self Value) Value {
		f := self.Float()
		return BoolValue(!math.IsNaN(f) && !math.IsInf(f, 0))
	}, ArgsNone())
	mrb.DefineMethodV(fc, "infinite?", func(mrb *MrbState, self Value) Value {
		f := self.Float()
		switch {
		case math.IsInf(f, 1):
			return IntValue(1)
		case math.IsInf(f, -1):
			return IntValue(-1)
		}
		return nilValue
	}, ArgsNone())
	mrb.DefineMethodV(fc, "-@", func(mrb *MrbState, self Value) Value { return FloatValue(-self.Float()) }, ArgsNone())
	mrb.DefineMethodV(fc, "%", func(mrb *MrbState, self Value) Value {
		y, err := mrb.floatArg(mrb.GetArgsFirst())
		if err != nil {
			return mrb.coerceOp(self, mrb.GetArgsFirst(), "%", "Float")
		}
		return mrb.floatMod(self.Float(), y)
	}, ArgsReq(1))
	mrb.DefineMethodRaw(fc, mrb.Intern("**"), Method{Func: func(mrb *MrbState, self Value) Value {
		y, err := mrb.floatArg(mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.floatPow(self.Float(), y)
	}, Aspec: ArgsReq(1), special: methodFloatPow, flags: methodFlagLeaf})
	mrb.DefineMethodV(fc, "eql?", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		return BoolValue(o.IsFloat() && o.Float() == self.Float())
	}, ArgsReq(1))
	mrb.DefineMethodV(nc, "integer?", func(mrb *MrbState, self Value) Value {
		return BoolValue(self.IsInt() || self.Type() == MrbTTBigInt)
	}, ArgsNone())
	mrb.DefineMethodV(ic, "divmod", intDivmod, ArgsReq(1))
	mrb.DefineMethodRaw(fc, mrb.Intern("divmod"), Method{Func: func(mrb *MrbState, self Value) Value {
		y := mrb.GetArgsFirst()
		switch y.Type() {
		case MrbTTFloat, MrbTTInteger, MrbTTBigInt:
			return mrb.floatDivmod(self.Float(), numToF(y))
		}
		return mrb.coerceOp(self, y, "divmod", "Float")
	}, Aspec: ArgsReq(1), special: methodFloatDivmod, flags: methodFlagLeaf})
	mrb.DefineMethodV(fc, "div", func(mrb *MrbState, self Value) Value {
		y := mrb.GetArgsFirst()
		switch y.Type() {
		case MrbTTFloat, MrbTTInteger, MrbTTBigInt, MrbTTRational:
			f, _ := mrb.floatArg(y)
			if f == 0 {
				return mrb.Raise(mrb.zeroDivError, "divided by 0")
			}
			v, err := mrb.Funcall(FloatValue(self.Float()/f), "floor")
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		return mrb.coerceOp(self, y, "div", "Float")
	}, ArgsReq(1))
	mrb.DefineMethodV(ic, "digits", intDigits, ArgsOpt(1))
	mrb.ConstSet(fc, mrb.Intern("INFINITY"), FloatValue(math.Inf(1)))
	mrb.ConstSet(fc, mrb.Intern("NAN"), FloatValue(math.NaN()))
	mrb.ConstSet(fc, mrb.Intern("EPSILON"), FloatValue(2.220446049250313e-16))
	// the IEEE 754 double's limits, as MRI's float.h-derived constants
	mrb.ConstSet(fc, mrb.Intern("MAX"), FloatValue(math.MaxFloat64))
	mrb.ConstSet(fc, mrb.Intern("MIN"), FloatValue(2.2250738585072014e-308))
	mrb.ConstSet(fc, mrb.Intern("DIG"), IntValue(15))
	mrb.ConstSet(fc, mrb.Intern("MANT_DIG"), IntValue(53))
	mrb.ConstSet(fc, mrb.Intern("RADIX"), IntValue(2))
	mrb.ConstSet(fc, mrb.Intern("MAX_EXP"), IntValue(1024))
	mrb.ConstSet(fc, mrb.Intern("MIN_EXP"), IntValue(-1021))
	mrb.ConstSet(fc, mrb.Intern("MAX_10_EXP"), IntValue(308))
	mrb.ConstSet(fc, mrb.Intern("MIN_10_EXP"), IntValue(-307))
}

func integerChr(mrb *MrbState, self Value) Value {
	if self.Type() == MrbTTBigInt {
		return mrb.Raisef(mrb.rangeError, "bignum out of char range")
	}
	n := self.Int()
	rangeError := func() Value {
		return mrb.Raisef(mrb.rangeError, "%d out of char range", n)
	}
	if n < 0 || n > utf8.MaxRune {
		return rangeError()
	}
	encoding := ""
	if args := mrb.GetArgs(); len(args) != 0 {
		value := args[0]
		if mrb.ClassOf(value) == mrb.ClassGet("Encoding") {
			value = mrb.GetIV(value, "@name")
		}
		name, err := mrb.convertType(value, MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		encoding = strings.ToUpper(name.String())
	}
	switch encoding {
	case "UTF-8", "UTF8":
		if !utf8.ValidRune(rune(n)) {
			return rangeError()
		}
		return mrb.StrNew(string(rune(n)))
	case "US-ASCII", "ASCII":
		if n > 127 {
			return rangeError()
		}
	case "", "ASCII-8BIT", "BINARY":
		if n > 255 {
			return rangeError()
		}
	default:
		return mrb.Raisef(mrb.argumentError, "unsupported encoding: %s", encoding)
	}
	str := mrb.StrNewBytes([]byte{byte(n)})
	if encoding == "US-ASCII" || encoding == "ASCII" || (encoding == "" && n <= 127) {
		str.basic().flags |= strFlagUSASCII
	} else if encoding == "ASCII-8BIT" || encoding == "BINARY" || n > 127 {
		str.basic().flags |= strFlagBinary
	}
	return str
}

func intMod(mrb *MrbState, self Value) Value {
	y := mrb.GetArgsFirst()
	if self.IsInt() && y.IsInt() {
		b := y.Int()
		if b == 0 {
			return mrb.Raise(mrb.zeroDivError, "divided by 0")
		}
		m := self.Int() % b
		if m != 0 && (m < 0) != (b < 0) {
			m += b
		}
		return IntValue(m)
	}
	if y.IsFloat() {
		return mrb.floatMod(numToF(self), y.Float())
	}
	yb := toBig(y)
	if yb == nil {
		return mrb.coerceOp(self, y, "%", "Integer")
	}
	if yb.Sign() == 0 {
		return mrb.Raise(mrb.zeroDivError, "divided by 0")
	}
	m := new(big.Int).Mod(toBig(self), yb) // Euclidean, >= 0
	if m.Sign() != 0 && yb.Sign() < 0 {
		m.Add(m, yb)
	}
	return mrb.bigValue(m)
}

// intDivmod is Integer#divmod: [quotient, modulo], both floored toward -inf
// (flodivmod for a Float divisor).
func intDivmod(mrb *MrbState, self Value) Value {
	y := mrb.GetArgsFirst()
	switch y.Type() {
	case MrbTTFloat:
		return mrb.floatDivmod(numToF(self), y.Float())
	case MrbTTInteger, MrbTTBigInt:
	default:
		return mrb.coerceOp(self, y, "divmod", "Integer")
	}
	if self.IsInt() && y.IsInt() && !(self.Int() == fixnumMin && y.Int() == -1) {
		a, b := self.Int(), y.Int()
		if b == 0 {
			return mrb.Raise(mrb.zeroDivError, "divided by 0")
		}
		q := floorDiv(a, b)
		return mrb.aryValue([]Value{IntValue(q), IntValue(a - q*b)})
	}
	x, yb := toBig(self), toBig(y)
	if yb.Sign() == 0 {
		return mrb.Raise(mrb.zeroDivError, "divided by 0")
	}
	q, m := new(big.Int), new(big.Int)
	q.DivMod(x, yb, m) // Euclidean: 0 <= m < |y|
	if m.Sign() != 0 && yb.Sign() < 0 {
		q.Sub(q, big.NewInt(1))
		m.Add(m, yb)
	}
	return mrb.aryValue([]Value{mrb.bigValue(q), mrb.bigValue(m)})
}

// floatArg is a number o as the other operand of a Float.
func (mrb *MrbState) floatArg(o Value) (float64, error) {
	switch o.Type() {
	case MrbTTFloat, MrbTTInteger, MrbTTBigInt:
		return numToF(o), nil
	case MrbTTRational:
		return mrb.ratFloat(o), nil
	}
	return 0, mrb.errorf(mrb.typeError, "%s can't be coerced into Float", mrb.cmpErrDesc(o))
}

// floatMod is x % y with y's sign (flodivmod_mod); as of 4.1 zero raises.
func (mrb *MrbState) floatMod(x, y float64) Value {
	if y == 0 {
		return mrb.Raise(mrb.zeroDivError, "divided by 0")
	}
	m := math.Mod(x, y)
	if m != 0 && (m < 0) != (y < 0) {
		m += y
	}
	return FloatValue(m)
}

// floatDivmod is flodivmod: [the floored quotient as an Integer, the
// modulo with the divisor's sign].
func (mrb *MrbState) floatDivmod(x, y float64) Value {
	if y == 0 {
		return mrb.Raise(mrb.zeroDivError, "divided by 0")
	}
	var div, mod float64
	switch {
	case math.IsNaN(y):
		div, mod = y, y
	default:
		if x == 0 || math.IsInf(y, 0) && !math.IsInf(x, 0) {
			mod = x
		} else {
			mod = math.Mod(x, y)
		}
		if math.IsInf(x, 0) && !math.IsInf(y, 0) {
			div = x
		} else {
			div = math.Round((x - mod) / y)
		}
		if y*mod < 0 {
			mod += y
			div--
		}
	}
	var q Value
	if div >= -4e18 && div <= 4e18 {
		q = IntValue(int64(div))
	} else {
		q = mrb.floatToInt(div)
		if mrb.exc != nil {
			return nilValue
		}
	}
	return mrb.aryNew2(q, FloatValue(mod))
}

// intDigits is Integer#digits(base = 10): the digits, least significant
// first.
func intDigits(mrb *MrbState, self Value) Value {
	base := IntValue(10)
	if a := mrb.GetArgs(); len(a) > 0 {
		base = a[0]
		if !base.IsInt() && base.Type() != MrbTTBigInt {
			v, err := mrb.convertType(base, MrbTTInteger, "Integer", "to_int")
			if err != nil {
				return mrb.RaiseError(err)
			}
			base = v
		}
	}
	x := toBig(self)
	if x.Sign() < 0 {
		return mrb.Raise(mrb.mathDomainError, "out of domain")
	}
	bb := toBig(base)
	if bb.Sign() < 0 {
		return mrb.Raise(mrb.argumentError, "negative radix")
	}
	if bb.Cmp(big.NewInt(2)) < 0 {
		return mrb.Raisef(mrb.argumentError, "invalid radix %s", bb.String())
	}
	if x.Sign() == 0 {
		return mrb.aryValue([]Value{IntValue(0)})
	}
	var out []Value
	if self.IsInt() && base.IsInt() {
		n, b := self.Int(), base.Int()
		for n > 0 {
			out = append(out, IntValue(n%b))
			n /= b
		}
		return mrb.aryValue(out)
	}
	n := new(big.Int).Set(x)
	for n.Sign() > 0 {
		m := new(big.Int)
		n.DivMod(n, bb, m)
		out = append(out, mrb.bigValue(m))
	}
	return mrb.aryValue(out)
}

const maxIntBits = uint64(1 << 29) // 536,870,912 bits (~64 MiB): allows Ruby 3.4+ 40M-bit specs, guards OOM/hangs

// fixPow is x**y in int64; false when that does not hold it.
func fixPow(x, y int64) (int64, bool) {
	mul := func(a, b int64) (int64, bool) {
		if a == 0 || b == 0 {
			return 0, true
		}
		c := a * b
		return c, c/b == a && !(a == -1 && b == math.MinInt64) && !(b == -1 && a == math.MinInt64)
	}
	z, ok := int64(1), true
	for {
		if y&1 != 0 {
			if z, ok = mul(z, x); !ok {
				return 0, false
			}
		}
		if y >>= 1; y == 0 {
			return z, true
		}
		if x, ok = mul(x, x); !ok {
			return 0, false
		}
	}
}

func intPow(mrb *MrbState, self Value) Value {
	y := mrb.GetArgsFirst()
	switch y.Type() {
	case MrbTTFloat:
		return mrb.floatPow(numToF(self), y.Float())
	case MrbTTInteger, MrbTTBigInt:
		if self.IsInt() && y.IsInt() && y.Int() >= 0 {
			if n, ok := fixPow(self.Int(), y.Int()); ok {
				return mrb.IntValue(n)
			}
		}
		e := toBig(y)
		if e.Sign() == 0 {
			return IntValue(1)
		}
		x := toBig(self)
		if x.Sign() == 0 {
			if e.Sign() < 0 {
				return mrb.Raise(mrb.zeroDivError, "divided by 0")
			}
			return IntValue(0)
		}
		one := big.NewInt(1)
		if x.CmpAbs(one) == 0 {
			if x.Sign() < 0 && e.Bit(0) == 1 {
				return IntValue(-1)
			}
			return IntValue(1)
		}
		absE := e
		negExp := e.Sign() < 0
		if negExp {
			absE = new(big.Int).Neg(e)
		}
		if !absE.IsUint64() {
			return mrb.Raise(mrb.argumentError, "exponent is too large")
		}
		eu := absE.Uint64()
		minLog2 := uint64(x.BitLen() - 1) // |x| >= 2 so BitLen >= 2, minLog2 >= 1
		if eu > maxIntBits/minLog2 {
			return mrb.Raise(mrb.argumentError, "exponent is too large")
		}
		// Factor out trailing zero bits so powers of 2 (e.g. 2**40_000_000) use Lsh.
		var res *big.Int
		absX := new(big.Int).Abs(x)
		if tz := absX.TrailingZeroBits(); tz > 0 {
			shiftBits := uint64(tz) * eu
			if shiftBits > maxIntBits {
				return mrb.Raise(mrb.argumentError, "exponent is too large")
			}
			odd := new(big.Int).Rsh(absX, tz)
			if odd.Cmp(one) == 0 {
				res = new(big.Int).Lsh(one, uint(shiftBits))
			} else {
				res = new(big.Int).Exp(odd, absE, nil)
				res.Lsh(res, uint(shiftBits))
			}
			if x.Sign() < 0 && (eu&1) == 1 {
				res.Neg(res)
			}
		} else {
			res = new(big.Int).Exp(x, absE, nil)
		}
		if negExp {
			return mrb.rationalValue(new(big.Rat).SetFrac(one, res))
		}
		return mrb.bigValue(res)
	case MrbTTRational:
		v, err := mrb.Funcall(mrb.rationalValue(new(big.Rat).SetInt(toBig(self))), "**", y)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	return mrb.coerceOp(self, y, "**", "Integer")
}

func intShift(mrb *MrbState, self, y Value, left bool) Value {
	if !y.IsInteger() {
		v, err := mrb.convertType(y, MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		y = v
	}
	if self.IsInt() && y.IsInt() {
		x, s := self.Int(), y.Int()
		if x == 0 || s == 0 {
			return self
		}
		dirLeft := left
		if s < 0 {
			dirLeft = !dirLeft
			s = -s // safe: y is Fixnum (<= 2^62-1, >= -2^62)
		}
		if !dirLeft {
			if s >= 63 {
				if x < 0 {
					return IntValue(-1)
				}
				return IntValue(0)
			}
			return IntValue(x >> uint(s))
		}
		if s <= 30 && x >= -(1<<30) && x < (1<<30) {
			return IntValue(x << uint(s))
		}
	}
	x := toBig(self)
	n := toBig(y)
	if n.Sign() < 0 {
		left = !left
		n = new(big.Int).Neg(n)
	}
	if x.Sign() == 0 {
		return IntValue(0)
	}
	if n.Sign() == 0 {
		return self
	}
	if !left {
		if !n.IsUint64() || n.Uint64() >= uint64(x.BitLen()) {
			if x.Sign() < 0 {
				return IntValue(-1)
			}
			return IntValue(0)
		}
		return mrb.bigValue(new(big.Int).Rsh(x, uint(n.Uint64())))
	}
	if !n.IsUint64() || n.Uint64() > maxIntBits || uint64(x.BitLen())+n.Uint64() > maxIntBits {
		return mrb.Raise(mrb.rangeError, "shift width too big")
	}
	return mrb.bigValue(new(big.Int).Lsh(x, uint(n.Uint64())))
}

func intBitop(op byte) MrbFuncV {
	if op == '<' || op == '>' {
		left := op == '<'
		return func(mrb *MrbState, self Value) Value {
			return intShift(mrb, self, mrb.GetArgsFirst(), left)
		}
	}
	return func(mrb *MrbState, self Value) Value {
		y := mrb.GetArgsFirst()
		yb := toBig(y)
		if yb == nil {
			return mrb.Raisef(mrb.typeError, "%s can't be coerced into Integer", mrb.cmpErrDesc(y))
		}
		x := toBig(self)
		z := new(big.Int)
		switch op {
		case '&':
			z.And(x, yb)
		case '|':
			z.Or(x, yb)
		case '^':
			z.Xor(x, yb)
		}
		return mrb.bigValue(z)
	}
}

func intToS(mrb *MrbState, self Value) Value {
	base := 10
	if a := mrb.GetArgs(); len(a) > 0 {
		v, err := mrb.convertType(a[0], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !v.IsInt() {
			return mrb.Raise(mrb.rangeError, "bignum too big to convert into 'long'")
		}
		base = int(v.Int())
		if base < 2 || base > 36 {
			return mrb.Raisef(mrb.argumentError, "invalid radix %d", base)
		}
	}
	if self.IsInt() {
		return mrb.StrNew(strconv.FormatInt(self.Int(), base))
	}
	return mrb.StrNew(bigIntToString(toBig(self), base))
}

func floatToI(mrb *MrbState, self Value) Value { return mrb.floatToInt(math.Trunc(self.Float())) }

func intRound(mrb *MrbState, self Value, mode int) Value {
	a := mrb.positionalArgs()
	half := "up"
	if kw := mrb.KeywordArgsValue(); mode == 0 && kw.IsHash() {
		var err error
		if half, err = mrb.roundHalf(kw); err != nil {
			return mrb.RaiseError(err)
		}
	}
	if len(a) == 0 {
		return self
	}
	nd, err := mrb.convertType(a[0], MrbTTInteger, "Integer", "to_int")
	if err != nil {
		return mrb.RaiseError(err)
	}
	n := nd.Int()
	if n >= 0 {
		return self
	}
	pow := new(big.Int).Exp(big.NewInt(10), big.NewInt(-n), nil)
	x := toBig(self)
	q, r := new(big.Int), new(big.Int)
	q.QuoRem(x, pow, r)
	if r.Sign() == 0 {
		return self
	}
	switch mode {
	case -1: // floor
		if x.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		}
	case 1: // ceil
		if x.Sign() > 0 {
			q.Add(q, big.NewInt(1))
		}
	default: // round half away from zero, unless half: says otherwise
		absR := new(big.Int).Abs(r)
		absR.Lsh(absR, 1)
		if c := absR.Cmp(pow); c > 0 || c == 0 && (half == "up" || half == "even" && q.Bit(0) == 1) {
			if x.Sign() >= 0 {
				q.Add(q, big.NewInt(1))
			} else {
				q.Sub(q, big.NewInt(1))
			}
		}
	}
	return mrb.bigValue(q.Mul(q, pow))
}

func intDiv(mrb *MrbState, self Value) Value {
	o := mrb.GetArgsFirst()
	switch o.Type() {
	case MrbTTInteger:
		b := o.Int()
		if b == 0 {
			return mrb.Raise(mrb.zeroDivError, "divided by 0")
		}
		if self.IsInt() {
			a := self.Int()
			if a == fixnumMin && b == -1 {
				return mrb.bigValue(new(big.Int).Neg(big.NewInt(fixnumMin)))
			}
			return IntValue(floorDiv(a, b))
		}
		q, rem := new(big.Int), new(big.Int)
		q.QuoRem(toBig(self), big.NewInt(b), rem)
		if rem.Sign() != 0 && (rem.Sign() < 0) != (b < 0) {
			q.Sub(q, big.NewInt(1))
		}
		return mrb.bigValue(q)
	case MrbTTBigInt:
		y := o.bigint().b
		if y.Sign() == 0 {
			return mrb.Raise(mrb.zeroDivError, "divided by 0")
		}
		q, rem := new(big.Int), new(big.Int)
		q.QuoRem(toBig(self), y, rem)
		if rem.Sign() != 0 && (rem.Sign() < 0) != (y.Sign() < 0) {
			q.Sub(q, big.NewInt(1))
		}
		return mrb.bigValue(q)
	case MrbTTFloat:
		f := o.Float64()
		if f == 0 {
			return mrb.Raise(mrb.zeroDivError, "divided by 0")
		}
		fv, _ := mrb.Float(self)
		q := math.Floor(fv.Float64() / f)
		if math.IsNaN(q) || math.IsInf(q, 0) {
			return mrb.Raise(mrb.floatDomainError, "Infinity or NaN")
		}
		if q >= -9223372036854775808 && q < 9223372036854775808 {
			return mrb.IntValue(int64(q))
		}
		bf, _ := new(big.Float).SetFloat64(q).Int(nil)
		return mrb.bigValue(bf)
	case MrbTTRational:
		a, _ := mrb.toRat(self)
		b := o.rat().r
		if b.Sign() == 0 {
			return mrb.Raise(mrb.zeroDivError, "divided by 0")
		}
		qRat := new(big.Rat).Quo(a, b)
		q, rem := new(big.Int), new(big.Int)
		q.QuoRem(qRat.Num(), qRat.Denom(), rem)
		if rem.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		}
		return mrb.bigValue(q)
	}
	return mrb.coerceOp(self, o, "div", "Integer")
}

// coerceOp is x op y for a y that x's class (into) does not know: y's coerce
// has the pair to do it with (rb_num_coerce_bin).
func (mrb *MrbState) coerceOp(x, y Value, op, into string) Value {
	a, b, ok, err := mrb.numCoerce(x, y)
	if err == nil && !ok {
		return mrb.Raisef(mrb.typeError, "%s can't be coerced into %s", mrb.cmpErrDesc(y), into)
	}
	if err == nil {
		a, err = mrb.Funcall(a, op, b)
	}
	if err != nil {
		return mrb.RaiseError(err)
	}
	return a
}

// numCoerce is do_coerce without raising: y.coerce(x) as the pair [a, b],
// ok false when y has no coerce or it gives no pair; an error it raises is
// returned.
func (mrb *MrbState) numCoerce(x, y Value) (a, b Value, ok bool, err error) {
	r, ok, err := mrb.CheckFuncall(y, mrb.sym.coerce, x)
	if err != nil || !ok {
		return nilValue, nilValue, false, err
	}
	if r.Type() != MrbTTArray || len(r.ary().slice()) != 2 {
		return nilValue, nilValue, false, nil
	}
	return r.ary().slice()[0], r.ary().slice()[1], true, nil
}

// cmpErrDesc is how rb_cmperr names the other operand: special constants
// and Floats by inspect, other objects by class.
func (mrb *MrbState) cmpErrDesc(v Value) string {
	if v.IsNil() || v.IsTrue() || v.IsFalse() || v.IsSym() || v.IsInt() || v.IsFloat() {
		return mrb.inspectString(v)
	}
	return mrb.ClassName(mrb.ObjClass(v))
}

// stepLimit is the limit of Integer#upto and #downto as an Integer; false
// after raising.
func (mrb *MrbState) stepLimit(self, to Value, round func(float64) float64) (int64, bool) {
	switch to.Type() {
	case MrbTTInteger:
		return to.Int(), true
	case MrbTTFloat:
		switch f := round(to.Float()); {
		case f >= math.MaxInt64:
			return math.MaxInt64 - 1, true
		case f <= math.MinInt64:
			return math.MinInt64 + 1, true
		case !math.IsNaN(f):
			return int64(f), true
		}
	case MrbTTRational:
		return int64(round(mrb.ratFloat(to))), true
	case MrbTTBigInt:
		if toBig(to).Sign() > 0 {
			return math.MaxInt64 - 1, true
		}
		return math.MinInt64 + 1, true
	}
	mrb.RaiseError(mrb.enumCmpFailed(self, to))
	return 0, false
}

// roundHalf is the half: of round's keywords kw: up, even or down.
func (mrb *MrbState) roundHalf(kw Value) (string, error) {
	switch h := mrb.String(mrb.HashGet(kw, SymbolValue(mrb.Intern("half")))); h {
	case "":
		return "up", nil
	case "up", "even", "down":
		return h, nil
	default:
		return "", mrb.errorf(mrb.argumentError, "invalid rounding mode: %s", h)
	}
}

// floatRound is Float#floor, #ceil and #round (mode) with ndigits and, for
// round, half:. Port of: numeric.c (flo_floor, flo_ceil, flo_round) of MRI 4.1.
func (mrb *MrbState) floatRound(self Value, mode string) Value {
	x := self.Float()
	if mode == "round" {
		if kw := mrb.KeywordArgsValue(); kw.IsHash() {
			h, err := mrb.roundHalf(kw)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if h != "up" {
				mode = h
			}
		}
	}
	whole := func(x float64) float64 {
		switch mode {
		case "floor":
			return math.Floor(x)
		case "ceil":
			return math.Ceil(x)
		case "even":
			return math.RoundToEven(x)
		case "down":
			if t := math.Trunc(x); math.Abs(x-t) == 0.5 {
				return t
			}
		}
		return math.Round(x)
	}
	nd := int64(0)
	if a := mrb.positionalArgs(); len(a) > 0 && !a[0].IsNil() {
		v, err := mrb.implicitInt(a[0])
		if err != nil {
			return mrb.RaiseError(err)
		}
		nd = v
	}
	if nd == 0 {
		return mrb.floatToInt(whole(x))
	}
	finite := !math.IsNaN(x) && !math.IsInf(x, 0)
	if nd > 0 {
		_, exp := math.Frexp(x)
		over, under := exp/3-1, -(exp / 4)
		if exp > 0 {
			over, under = exp/4, -(exp/3 + 1)
		}
		switch {
		case !finite || x == 0 || nd >= int64(17-over):
			return self
		case nd < int64(under):
			if x < 0 && mode == "floor" || x > 0 && mode == "ceil" {
				break
			}
			return FloatValue(0)
		}
		if nd <= 14 {
			s := math.Pow10(int(nd))
			f := whole(x * s)
			switch mode { // the product may have been rounded past a step
			case "floor":
				if (f+1)/s <= x {
					f++
				}
			case "ceil":
				if (f-1)/s >= x {
					f--
				}
			case "round":
				if x > 0 && (f+0.5)/s <= x {
					f++
				} else if x < 0 && (f-0.5)/s >= x {
					f--
				}
			}
			return FloatValue(f / s)
		}
	}
	if !finite {
		return mrb.Raise(mrb.floatDomainError, FloatToS(x))
	}
	if nd < -400 {
		return IntValue(0)
	}
	r, _ := mrb.toRat(self)
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(abs64(nd)), nil)
	q := new(big.Rat)
	if nd > 0 {
		q.Mul(r, new(big.Rat).SetInt(scale))
	} else {
		q.Quo(r, new(big.Rat).SetInt(scale))
	}
	// floor, then one more where the mode says so
	n := new(big.Int).Div(q.Num(), q.Denom())
	if rest := new(big.Rat).Sub(q, new(big.Rat).SetInt(n)); rest.Sign() != 0 {
		c := rest.Cmp(big.NewRat(1, 2))
		if mode == "ceil" || mode != "floor" && (c > 0 || c == 0 &&
			(mode == "round" && x > 0 || mode == "down" && x < 0 || mode == "even" && n.Bit(0) == 1)) {
			n.Add(n, big.NewInt(1))
		}
	}
	if nd > 0 {
		f, _ := new(big.Rat).SetFrac(n, scale).Float64()
		return FloatValue(f)
	}
	return mrb.bigValue(n.Mul(n, scale))
}

// floatPow is x ** y; a Complex for a negative x with a fraction.
func (mrb *MrbState) floatPow(x, y float64) Value {
	if x >= 0 || y == math.Trunc(y) || math.IsNaN(y) || math.IsInf(x, 0) {
		return FloatValue(math.Pow(x, y))
	}
	c, err := mrb.Funcall(mrb.kernelModule.Value(), "Complex", FloatValue(x), IntValue(0))
	if err == nil {
		c, err = mrb.Funcall(c, "**", FloatValue(y))
	}
	if err != nil {
		if mrb.ObjIsKindOf(objValue(mrb.errExc(err)), mrb.noMethodError) {
			return FloatValue(math.NaN()) // without the standard library
		}
		return mrb.RaiseError(err)
	}
	return c
}

// bigUpDown is upto (or downto) with an Integer beyond the Fixnum range at
// either end.
func (mrb *MrbState) bigUpDown(from, to, blk Value, up bool) error {
	step, past := OpADD, ">"
	if !up {
		step, past = OpSUB, "<"
	}
	arena := mrb.GCArenaSave()
	for v := from; ; {
		done, err := mrb.Funcall(v, past, to)
		if err != nil {
			return err
		}
		if done.Truthy() {
			return nil
		}
		if _, err := mrb.Yield(blk, v); err != nil {
			return err
		}
		mrb.GCArenaRestore(arena)
		v = mrb.numArith(step, v, IntValue(1))
		mrb.GCProtect(v)
	}
}
