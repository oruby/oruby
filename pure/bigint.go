// RBigint, Integers beyond int64 (math/big).
// Port of: mrbgems/mruby-bigint

// Integer methods serve both representations: toBig reads either.

package pure

import (
	"math/big"
)

// RBigint is an Integer beyond int64 (mruby-bigint's struct RBigint).
type RBigint struct {
	RBasic
	b *big.Int
}

// bigValue normalizes a big.Int: an int64 when it fits, else a Bigint.
func (mrb *MrbState) bigValue(z *big.Int) Value {
	if z == nil {
		return nilValue
	}
	if z.IsInt64() && fitsFixnum(z.Int64()) {
		return IntValue(z.Int64())
	}
	b := &RBigint{b: z}
	b.tt = MrbTTBigInt
	b.setClass(mrb.integerClass)
	b.frozen = true
	return mrb.registerObj(&b.RBasic)
}

// Uint64Value converts an unsigned 64-bit integer to Integer or BigInt.
func (mrb *MrbState) Uint64Value(v uint64) Value {
	if v <= uint64(fixnumMax) {
		return IntValue(int64(v))
	}
	return mrb.bigValue(new(big.Int).SetUint64(v))
}

// IntegerBig returns a copy of an Integer as a big.Int.
func IntegerBig(v Value) *big.Int {
	if n := toBig(v); n != nil {
		return new(big.Int).Set(n)
	}
	return nil
}

// IntValueBig creates a Ruby Integer from a copy of z.
func (mrb *MrbState) IntValueBig(z *big.Int) Value {
	if z == nil {
		return nilValue
	}
	return mrb.bigValue(new(big.Int).Set(z))
}

func toBig(v Value) *big.Int {
	switch v.Type() {
	case MrbTTInteger:
		return big.NewInt(v.Int())
	case MrbTTBigInt:
		return v.bigint().b
	}
	return nil
}

func (mrb *MrbState) bigArith(op Opcode, x, y *big.Int) Value {
	z := new(big.Int)
	switch op {
	case OpADD:
		z.Add(x, y)
	case OpSUB:
		z.Sub(x, y)
	case OpMUL:
		z.Mul(x, y)
	case OpDIV:
		if y.Sign() == 0 {
			mrb.exc = mrb.newExc(mrb.zeroDivError, "divided by 0").basic()
			return nilValue
		}
		var m big.Int
		z.DivMod(x, y, &m)
		// DivMod is Euclidean (0 <= m < |y|); Ruby floors toward -inf: for a
		// negative divisor and a remainder, the quotient is one less
		if m.Sign() != 0 && y.Sign() < 0 {
			z.Sub(z, big.NewInt(1))
		}
	}
	return mrb.bigValue(z)
}

// Int64Value wraps an int64 as an Integer Value.
func (mrb *MrbState) Int64Value(n int64) Value {
	return mrb.IntValue(n)
}

// BigIntValue wraps a *big.Int as an Integer (Fixnum or Bigint) Value.
func (mrb *MrbState) BigIntValue(z *big.Int) Value {
	return mrb.bigValue(z)
}

// AsInt64 extracts an int64 from an Integer Value.
func (mrb *MrbState) AsInt64(v Value) (int64, error) {
	switch v.Type() {
	case MrbTTInteger:
		return v.Int(), nil
	case MrbTTBigInt:
		if v.bigint().b.IsInt64() {
			return v.bigint().b.Int64(), nil
		}
		return 0, ERangeError("bignum too big to convert into `int64'")
	}
	return 0, ETypeError("no implicit conversion of %s into Integer", mrb.typeNameForError(v))
}

func (mrb *MrbState) BigInt(v Value) (*big.Int, error) {
	switch v.Type() {
	case MrbTTInteger:
		return big.NewInt(v.Int()), nil
	case MrbTTBigInt:
		return new(big.Int).Set(v.bigint().b), nil
	}
	return nil, ETypeError("expected Integer")
}
