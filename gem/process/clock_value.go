package process

import (
	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
)

// clockID is the clock v names: its number, or the Symbol of an emulated one.
func clockID(mrb *rt.MrbState, v rt.Value) (int32, rt.MrbValue) {
	if v.Type() == rt.MrbTTSymbol {
		if id, ok := clockSymbols[mrb.SymString(v.Symbol())]; ok {
			return id, nil
		}
		return 0, clockInvalid(mrb, v)
	}
	id, err := rb.Int(mrb, v)
	if err != nil {
		return 0, rb.TypeError(mrb, err)
	}
	return int32(id), nil
}

func clockInvalid(mrb *rt.MrbState, id rt.Value) rt.MrbValue {
	return mrb.Raise(rb.ClassPath(mrb, "Errno::EINVAL"), "Invalid argument - clock_gettime("+mrb.String(mrb.Call(id, "inspect"))+")")
}

func clockValue(mrb *rt.MrbState, ns int64, unit rt.Value) rt.MrbValue {
	name := "float_second"
	if !unit.IsNil() {
		if unit.Type() != rt.MrbTTSymbol {
			return mrb.EArgumentError().Raisef("unexpected unit: %v", mrb.String(mrb.Call(unit, "inspect")))
		}
		name = mrb.SymString(unit.Symbol())
	}
	switch name {
	case "float_second":
		return mrb.FloatValue(float64(ns) / 1e9)
	case "float_millisecond":
		return mrb.FloatValue(float64(ns) / 1e6)
	case "float_microsecond":
		return mrb.FloatValue(float64(ns) / 1e3)
	case "second":
		return rt.Int64(int64(floorDiv(ns, 1e9)))
	case "millisecond":
		return rt.Int64(int64(floorDiv(ns, 1e6)))
	case "microsecond":
		return rt.Int64(int64(floorDiv(ns, 1e3)))
	case "nanosecond":
		return rt.Int64(int64(ns))
	}
	return mrb.EArgumentError().Raisef("unexpected unit: %v", name)
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}
