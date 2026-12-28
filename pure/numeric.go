// Integer and Float arithmetic shared by the VM and the methods.
// Port of: src/numeric.c, src/numops.c

package pure

import (
	"math"
	"math/big"
	"strconv"
	"strings"
)

func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// Float converts v to a Float Value (mrb_Float).
func (mrb *MrbState) Float(v Value) (Value, error) {
	switch v.Type() {
	case MrbTTFloat:
		return v, nil
	case MrbTTInteger:
		return mrb.FloatValue(float64(v.Int())), nil
	case MrbTTBigInt:
		f, _ := new(big.Float).SetInt(v.bigint().b).Float64()
		return mrb.FloatValue(f), nil
	}
	if r, ok, err := mrb.CheckFuncall(v, mrb.Intern("to_f")); ok || err != nil {
		if err != nil {
			return nilValue, err
		}
		if r.Type() == MrbTTFloat {
			return r, nil
		}
	}
	return nilValue, ETypeError("can't convert %s into Float", mrb.typeNameForError(v))
}

// FloatToS formats a Float as Ruby's Float#to_s does (flo_to_s).
func FloatToS(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		if math.Signbit(f) {
			return "-0.0"
		}
		return "0.0"
	}
	e := strconv.FormatFloat(f, 'e', -1, 64) // d.ddde±XX
	neg := e[0] == '-'
	if neg {
		e = e[1:]
	}
	ep := strings.IndexByte(e, 'e')
	mant := strings.Replace(e[:ep], ".", "", 1)
	exp, _ := strconv.Atoi(e[ep+1:])
	decpt := exp + 1
	var s string
	switch {
	case decpt > 0 && decpt <= 15: // DBL_DIG: 1e15 is already 1.0e+15
		if len(mant) <= decpt {
			s = mant + strings.Repeat("0", decpt-len(mant)) + ".0"
		} else {
			s = mant[:decpt] + "." + mant[decpt:]
		}
	case decpt <= 0 && decpt > -4:
		s = "0." + strings.Repeat("0", -decpt) + mant
	default:
		frac := mant[1:]
		if frac == "" {
			frac = "0"
		}
		sign := "+"
		if decpt-1 < 0 {
			sign = "-"
		}
		x := decpt - 1
		if x < 0 {
			x = -x
		}
		xs := strconv.Itoa(x)
		if len(xs) < 2 {
			xs = "0" + xs
		}
		s = mant[:1] + "." + frac + "e" + sign + xs
	}
	if neg {
		return "-" + s
	}
	return s
}

// numArith is Integer#+ & co. with Bigint and Float promotion.
func (mrb *MrbState) numArith(op Opcode, x, y Value) Value {
	saved := mrb.bopRedefined
	mrb.bopRedefined = false
	mrb.bopOrRefined = mrb.hasRefinements
	v, ok := mrb.fastArith(op, x, y)
	mrb.bopRedefined = saved
	mrb.bopOrRefined = saved || mrb.hasRefinements
	if ok {
		return v
	}
	if (x.IsInt() || x.Type() == MrbTTBigInt) && (y.IsInt() || y.Type() == MrbTTBigInt) {
		return mrb.bigArith(op, toBig(x), toBig(y))
	}
	if x.Type() == MrbTTBigInt || y.Type() == MrbTTBigInt {
		if y.IsFloat() || x.IsFloat() {
			return mrb.numArith(op, FloatValue(numToF(x)), FloatValue(numToF(y)))
		}
	}
	if !y.IsInt() && !y.IsFloat() && y.Type() != MrbTTBigInt {
		// coerce
		if pair, ok, err := mrb.CheckFuncall(y, mrb.sym.coerce, x); ok || err != nil {
			if err != nil {
				return mrb.RaiseError(err)
			}
			if pair.Type() == MrbTTArray && len(pair.ary().slice()) == 2 {
				r, err := mrb.FuncallArgv(pair.ary().slice()[0], arithSym(mrb, op), []Value{pair.ary().slice()[1]}, nil)
				if err != nil {
					return mrb.RaiseError(err)
				}
				return r
			}
		}
		what := mrb.cmpErrDesc(y)
		if y.Type() == MrbTTString || y.Type() == MrbTTArray {
			return mrb.Raisef(mrb.typeError, "%s can't be coerced into %s", what, mrb.ClassName(mrb.ObjClass(x)))
		}
		return mrb.Raisef(mrb.typeError, "%s can't be coerced into %s", what, mrb.ClassName(mrb.ObjClass(x)))
	}
	return nilValue
}

func numToF(v Value) float64 {
	switch v.Type() {
	case MrbTTBigInt:
		f, _ := new(big.Float).SetInt(v.bigint().b).Float64()
		return f
	}
	return v.Float()
}

// intFloatCompare is x op y for an Integer and a Float by their exact values
// (rb_integer_float_cmp): 2**53 + 1 is not 9007199254740992.0.
func intFloatCompare(op Opcode, x, y Value) bool {
	c := 0
	if y.IsFloat() {
		if math.IsNaN(y.Float()) {
			return false
		}
		c = new(big.Float).SetInt(toBig(x)).Cmp(big.NewFloat(y.Float()))
	} else {
		if math.IsNaN(x.Float()) {
			return false
		}
		c = big.NewFloat(x.Float()).Cmp(new(big.Float).SetInt(toBig(y)))
	}
	switch op {
	case OpEQ:
		return c == 0
	case OpLT:
		return c < 0
	case OpLE:
		return c <= 0
	case OpGT:
		return c > 0
	}
	return c >= 0
}

func (mrb *MrbState) numCompare(op Opcode, x, y Value) (Value, bool) {
	saved := mrb.bopRedefined
	mrb.bopRedefined = false
	mrb.bopOrRefined = mrb.hasRefinements
	v, ok := mrb.fastCompare(op, x, y)
	mrb.bopRedefined = saved
	mrb.bopOrRefined = saved || mrb.hasRefinements
	if ok {
		return v, true
	}
	if (x.Type() == MrbTTBigInt || y.Type() == MrbTTBigInt) && (x.IsInt() || x.Type() == MrbTTBigInt) && (y.IsInt() || y.Type() == MrbTTBigInt) {
		c := toBig(x).Cmp(toBig(y))
		switch op {
		case OpEQ:
			return BoolValue(c == 0), true
		case OpLT:
			return BoolValue(c < 0), true
		case OpLE:
			return BoolValue(c <= 0), true
		case OpGT:
			return BoolValue(c > 0), true
		case OpGE:
			return BoolValue(c >= 0), true
		}
	}
	if x.Type() == MrbTTBigInt || y.Type() == MrbTTBigInt {
		if x.IsFloat() && y.IsInteger() || x.IsInteger() && y.IsFloat() {
			return BoolValue(intFloatCompare(op, x, y)), true
		}
	}
	return nilValue, false
}

func (mrb *MrbState) floatToInt(f float64) Value {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return mrb.Raise(mrb.floatDomainError, FloatToS(f))
	}
	if f >= float64(fixnumMin) && f < -float64(fixnumMin) {
		return IntValue(int64(f))
	}
	z, _ := new(big.Float).SetFloat64(f).Int(nil)
	return mrb.bigValue(z)
}
