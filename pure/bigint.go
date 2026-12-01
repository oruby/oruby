// RBigint, Integers beyond int64 (math/big).
// Port of: mrbgems/mruby-bigint

// Integer methods serve both representations: toBig reads either.

package pure

import (
	"math"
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
	if z.IsInt64() {
		return IntValue(z.Int64())
	}
	b := &RBigint{b: z}
	b.tt, b.c = MrbTTBigInt, mrb.integerClass
	b.frozen = true
	return objValue(&b.RBasic)
}

// Uint64Value converts an unsigned 64-bit integer to Integer or BigInt.
func (mrb *MrbState) Uint64Value(v uint64) Value {
	if v <= math.MaxInt64 {
		return IntValue(int64(v))
	}
	return mrb.bigValue(new(big.Int).SetUint64(v))
}

func toBig(v Value) *big.Int {
	switch v.Type() {
	case MrbTTInteger:
		return big.NewInt(int64(v.n))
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
