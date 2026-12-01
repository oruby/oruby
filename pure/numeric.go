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
	v, ok := mrb.fastArith(op, x, y)
	mrb.bopRedefined = saved
	if ok {
		return v
	}
	if (x.tt == MrbTTInteger || x.tt == MrbTTBigInt) && (y.tt == MrbTTInteger || y.tt == MrbTTBigInt) {
		return mrb.bigArith(op, toBig(x), toBig(y))
	}
	if x.tt == MrbTTBigInt || y.tt == MrbTTBigInt {
		if y.tt == MrbTTFloat || x.tt == MrbTTFloat {
			return mrb.numArith(op, FloatValue(numToF(x)), FloatValue(numToF(y)))
		}
	}
	if y.tt != MrbTTInteger && y.tt != MrbTTFloat && y.tt != MrbTTBigInt {
		// coerce
		if mrb.RespondTo(y, mrb.Intern("coerce")) {
			pair, err := mrb.Funcall(y, "coerce", x)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if pair.tt == MrbTTArray && len(pair.ary().a) == 2 {
				r, err := mrb.FuncallArgv(pair.ary().a[0], arithSym(mrb, op), []Value{pair.ary().a[1]}, nil)
				if err != nil {
					return mrb.RaiseError(err)
				}
				return r
			}
		}
		what := mrb.typeNameForError(y)
		if y.tt == MrbTTString || y.tt == MrbTTArray {
			return mrb.Raisef(mrb.typeError, "%s can't be coerced into %s", what, mrb.ClassName(mrb.ObjClass(x)))
		}
		return mrb.Raisef(mrb.typeError, "%s can't be coerced into %s", what, mrb.ClassName(mrb.ObjClass(x)))
	}
	return nilValue
}

func numToF(v Value) float64 {
	switch v.tt {
	case MrbTTBigInt:
		f, _ := new(big.Float).SetInt(v.bigint().b).Float64()
		return f
	}
	return v.Float()
}

func (mrb *MrbState) numCompare(op Opcode, x, y Value) (Value, bool) {
	saved := mrb.bopRedefined
	mrb.bopRedefined = false
	v, ok := mrb.fastCompare(op, x, y)
	mrb.bopRedefined = saved
	if ok {
		return v, true
	}
	if (x.tt == MrbTTBigInt || y.tt == MrbTTBigInt) && (x.tt == MrbTTInteger || x.tt == MrbTTBigInt) && (y.tt == MrbTTInteger || y.tt == MrbTTBigInt) {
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
	if x.tt == MrbTTBigInt || y.tt == MrbTTBigInt {
		if x.tt == MrbTTFloat || y.tt == MrbTTFloat {
			return mrb.numCompare(op, FloatValue(numToF(x)), FloatValue(numToF(y)))
		}
	}
	return nilValue, false
}

func (mrb *MrbState) floatToInt(f float64) Value {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return mrb.Raise(mrb.floatDomainError, FloatToS(f))
	}
	if f >= -9.2e18 && f <= 9.2e18 {
		return IntValue(int64(f))
	}
	z, _ := new(big.Float).SetFloat64(f).Int(nil)
	return mrb.bigValue(z)
}
