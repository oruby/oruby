package core_ext

import (
	"math"
	"sort"
	"unsafe"

	"github.com/oruby/oruby"
)

// Array#__oruby_order(keys): the indexes 0...keys.size, ordered by keys (stable:
// equal keys keep their order). Array#sort_by (ruby/06_array.rb) maps the
// elements to keys with the block and then calls this.
//
// mruby's own sort_by sorted [key, index] pairs with Array#<=>, a Ruby-level
// comparison per pair: about 3 µs each, 5 s for 100,000 elements. Keys that are
// all Integers, all Floats (no NaN) or all Strings are compared in Go; anything
// else goes through <=> as before (ArgumentError when it answers nil).
// The Go comparison stands in for a class's <=> only while that is still the
// builtin one: a program that redefines Integer#<=> gets its own order.
func initSortBy(mrb *oruby.MrbState) {
	builtin := func(c oruby.RClass) func() bool {
		orig := mrb.MethodSearchVM(c, oruby.OpSym_cmp)
		return func() bool { return mrb.MethodSearchVM(c, oruby.OpSym_cmp) == orig }
	}
	intCmp, floatCmp, strCmp := builtin(mrb.IntegerClass()), builtin(mrb.FloatClass()), builtin(mrb.StringClass())
	strClass := mrb.StringClass()
	mrb.DefineMethodV(mrb.ArrayClass(), "__oruby_order", func(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
		args := mrb.Args()
		if len(args) != 1 || !args[0].IsArray() {
			return mrb.Raise(mrb.ETypeError(), "__oruby_order: keys must be an Array")
		}
		// a copy: the comparison may run Ruby code
		keys := append([]oruby.Value(nil), oruby.RArraySlice(args[0])...)
		n := len(keys)
		idx := make([]int, n)
		for i := range idx {
			idx[i] = i
		}

		allInt, allFloat, allStr := true, true, true
		for _, k := range keys {
			switch k.Type() {
			case oruby.MrbTTInteger:
				allFloat, allStr = false, false
			case oruby.MrbTTFloat:
				allInt, allStr = false, false
				if math.IsNaN(k.Float64()) {
					allFloat = false
				}
			case oruby.MrbTTString:
				allInt, allFloat = false, false
				// a subclass may define its own <=>
				if mrb.ClassOf(k) != strClass {
					allStr = false
				}
			default:
				allInt, allFloat, allStr = false, false, false
			}
		}

		allInt = allInt && intCmp()
		allFloat = allFloat && floatCmp()
		allStr = allStr && strCmp()
		switch {
		case n < 2:
		case allInt:
			v := make([]int64, n)
			for i, k := range keys {
				v[i] = k.Int64()
			}
			sort.SliceStable(idx, func(a, b int) bool { return v[idx[a]] < v[idx[b]] })
		case allFloat:
			v := make([]float64, n)
			for i, k := range keys {
				v[i] = k.Float64()
			}
			sort.SliceStable(idx, func(a, b int) bool { return v[idx[a]] < v[idx[b]] })
		case allStr:
			v := make([]string, n)
			for i, k := range keys {
				p, l := oruby.RStringMem(k)
				v[i] = unsafe.String(p, l)
			}
			sort.SliceStable(idx, func(a, b int) bool { return v[idx[a]] < v[idx[b]] })
		default:
			var failed error
			failMsg := ""
			sort.SliceStable(idx, func(a, b int) bool {
				if failed != nil || failMsg != "" {
					return false
				}
				x, y := keys[idx[a]], keys[idx[b]]
				r, err := mrb.Funcall(x, oruby.OpSym_cmp, y)
				if err != nil {
					failed = err
					return false
				}
				if r.IsNil() || r.Type() != oruby.MrbTTInteger {
					failMsg = "comparison of " + mrb.ClassOf(x).Name() + " with " + mrb.Inspect(y).String() + " failed"
					return false
				}
				return r.Int64() < 0
			})
			if failed != nil {
				return mrb.RaiseError(failed)
			}
			if failMsg != "" {
				return mrb.Raise(mrb.EArgumentError(), failMsg)
			}
		}

		out := mrb.AryNewCapa(n)
		for _, i := range idx {
			mrb.AryPush(out, mrb.FixnumValue(i))
		}
		return out.Value()
	}, oruby.ArgsReq(1))
}
