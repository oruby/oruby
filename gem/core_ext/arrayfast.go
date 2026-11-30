package core_ext

import (
	"math"
	"unsafe"

	"github.com/oruby/oruby"
)

// Go fast paths for Array methods that ruby/06_array.rb implements in Ruby with
// per-call bookkeeping (thread-local cycle guards, recursion through lambdas):
// ~20-100x slower than CRuby on a plain array of numbers or strings. Each
// helper answers for arrays of simple elements (Integer, Float, String, Symbol,
// nil, true, false) and says "not me" (nil / false) otherwise, and the Ruby code
// then runs as before.

func simpleElem(v oruby.Value) bool {
	switch v.Type() {
	case oruby.MrbTTInteger, oruby.MrbTTFloat, oruby.MrbTTString, oruby.MrbTTSymbol, oruby.MrbTTTrue:
		return true
	case oruby.MrbTTFalse: // false and nil
		return true
	}
	return false
}

// cmpSimple compares two simple elements as <=> does; false when Ruby has to
// decide (different kinds, NaN, integers beyond float precision, ...).
func cmpSimple(mrb *oruby.MrbState, a, b oruby.Value) (int, bool) {
	ta, tb := a.Type(), b.Type()
	switch {
	case ta == oruby.MrbTTInteger && tb == oruby.MrbTTInteger:
		x, y := a.Int64(), b.Int64()
		return cmp3(x < y, x > y), true
	case (ta == oruby.MrbTTInteger || ta == oruby.MrbTTFloat) && (tb == oruby.MrbTTInteger || tb == oruby.MrbTTFloat):
		var x, y float64
		if ta == oruby.MrbTTInteger {
			if i := a.Int64(); i > 1<<53 || i < -(1<<53) {
				return 0, false
			}
			x = float64(a.Int64())
		} else {
			x = a.Float64()
		}
		if tb == oruby.MrbTTInteger {
			if i := b.Int64(); i > 1<<53 || i < -(1<<53) {
				return 0, false
			}
			y = float64(b.Int64())
		} else {
			y = b.Float64()
		}
		if math.IsNaN(x) || math.IsNaN(y) {
			return 0, false
		}
		return cmp3(x < y, x > y), true
	case ta == oruby.MrbTTString && tb == oruby.MrbTTString:
		pa, na := oruby.RStringMem(a)
		pb, nb := oruby.RStringMem(b)
		x, y := unsafe.String(pa, na), unsafe.String(pb, nb)
		return cmp3(x < y, x > y), true
	case ta == oruby.MrbTTSymbol && tb == oruby.MrbTTSymbol:
		x, y := mrb.SymString(a.Symbol()), mrb.SymString(b.Symbol())
		return cmp3(x < y, x > y), true
	case a.IsNil() && b.IsNil(), ta == oruby.MrbTTTrue && tb == oruby.MrbTTTrue:
		return 0, true
	}
	return 0, false
}

func cmp3(less, greater bool) int {
	switch {
	case less:
		return -1
	case greater:
		return 1
	}
	return 0
}

// flattenSimple appends the elements of ary, descending into nested Arrays up
// to level (negative: all), to out. False when an element is neither simple nor
// an Array (it might answer to_ary), or nesting is deeper than any sane array
// (a cycle: Ruby raises for that).
func flattenSimple(out *[]oruby.Value, ary oruby.Value, level, depth int) bool {
	if depth > 200 {
		return false
	}
	for _, e := range oruby.RArraySlice(ary) {
		switch {
		case e.IsArray():
			if level == 0 {
				*out = append(*out, e)
			} else if !flattenSimple(out, e, level-1, depth+1) {
				return false
			}
		case simpleElem(e):
			*out = append(*out, e)
		default:
			return false
		}
	}
	return true
}

func initArrayFast(mrb *oruby.MrbState) {
	ary := mrb.ArrayClass()

	// Array#__oruby_cmp_fast(other) -> -1, 0, 1, or false when Ruby has to decide
	mrb.DefineMethodV(ary, "__oruby_cmp_fast", func(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
		args := mrb.Args()
		if len(args) != 1 || !args[0].IsArray() {
			return mrb.BoolValue(false)
		}
		a, b := oruby.RArraySlice(self), oruby.RArraySlice(args[0])
		n := len(a)
		if len(b) < n {
			n = len(b)
		}
		for i := 0; i < n; i++ {
			r, ok := cmpSimple(mrb, a[i], b[i])
			if !ok {
				return mrb.BoolValue(false)
			}
			if r != 0 {
				return mrb.FixnumValue(r)
			}
		}
		return mrb.FixnumValue(cmp3(len(a) < len(b), len(a) > len(b)))
	}, oruby.ArgsReq(1))

	// Array#__oruby_flatten_fast(level) -> a new Array, or false
	mrb.DefineMethodV(ary, "__oruby_flatten_fast", func(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
		args := mrb.Args()
		level := -1
		if len(args) == 1 {
			switch {
			case args[0].IsNil():
			case args[0].Type() == oruby.MrbTTInteger:
				level = int(args[0].Int64())
				if level == 0 {
					return mrb.BoolValue(false) // flatten(0) has its own answer
				}
			default:
				return mrb.BoolValue(false)
			}
		}
		out := make([]oruby.Value, 0, len(oruby.RArraySlice(self)))
		if !flattenSimple(&out, self, level, 0) {
			return mrb.BoolValue(false)
		}
		res := mrb.AryNewCapa(len(out))
		for _, v := range out {
			mrb.AryPush(res, v)
		}
		return res.Value()
	}, oruby.ArgsOpt(1))
}
