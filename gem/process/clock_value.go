//go:build !oruby_pure

package process

import "github.com/oruby/oruby"

func clockValue(mrb *oruby.MrbState, ns int64, unit oruby.Value) oruby.MrbValue {
	name := "float_second"
	if !unit.IsNil() {
		if unit.Type() != oruby.MrbTTSymbol {
			return mrb.EArgumentError().Raisef("unexpected unit: %v", mrb.Inspect(unit))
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
		return mrb.FixnumValue(int(floorDiv(ns, 1e9)))
	case "millisecond":
		return mrb.FixnumValue(int(floorDiv(ns, 1e6)))
	case "microsecond":
		return mrb.FixnumValue(int(floorDiv(ns, 1e3)))
	case "nanosecond":
		return mrb.FixnumValue(int(ns))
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
