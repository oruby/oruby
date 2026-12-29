// The internal methods mruby's Ruby library (mrblib and the mrbgems' mrblib,
// as embedded here) calls and defines in C.
// Port of: src/array.c, src/class.c, src/hash.c, src/numeric.c, src/string.c,
// mruby-array-ext, mruby-enum-ext, mruby-range-ext and mruby-string-ext
// (the __name methods)

package pure

import (
	"bytes"
	"math"
	"unicode/utf8"
)

// takesValues reports whether lambda blk takes several values one by one
// (mrb_proc_takes_values_p): with one parameter it gets them as an Array.
func takesValues(blk Value) bool {
	a, ok := lambdaAspec(blk)
	req := a.req() + a.post()
	return ok && (req+a.opt() >= 2 || req == 1 && a.rest() != 0)
}

// floatStepEpsilon is DBL_EPSILON.
const floatStepEpsilon = 2.220446049250313e-16

// floatStepCount is flo_step_count: how many steps of unit fit from beg to
// limit (nil for none), with the margin of MRI's ruby_float_step_size.
func (mrb *MrbState) floatStepCount(beg float64, limit, step Value) (float64, bool) {
	unit, ok := mrb.stepFloat(step)
	if !ok || !finite(beg) || !finite(unit) || unit == 0 {
		return 0, false
	}
	fin, isNum := mrb.stepFloat(limit)
	if limit.IsNil() || limit.IsFloat() && math.IsInf(fin, 0) {
		end := math.Copysign(math.MaxFloat64, unit)
		return math.Inf(1), finite(end - beg)
	}
	sum := math.Abs(beg) + math.Abs(fin) + math.Abs(fin-beg)
	if !isNum || !finite(sum) {
		return 0, false
	}
	return (fin-beg)/unit + min(sum/math.Abs(unit)*floatStepEpsilon, 0.5), true
}

func finite(f float64) bool { return !math.IsInf(f, 0) && !math.IsNaN(f) }

// stepFloat is the Float of a real number (step_float_p, mrb_as_float).
func (mrb *MrbState) stepFloat(v Value) (float64, bool) {
	switch v.Type() {
	case MrbTTInteger, MrbTTBigInt, MrbTTFloat:
		return numToF(v), true
	case MrbTTRational:
		return mrb.ratFloat(v), true
	}
	return 0, false
}

// floatStepSize is range_float_step_size: how many values
// Range#step yields from beg to fin by unit.
func floatStepSize(beg, fin, unit float64, excl bool) float64 {
	if math.IsInf(unit, 0) {
		if unit > 0 && beg <= fin || unit < 0 && fin <= beg {
			return 1
		}
		return 0
	}
	n := (fin - beg) / unit
	err := min((math.Abs(beg)+math.Abs(fin)+math.Abs(fin-beg))/math.Abs(unit)*floatStepEpsilon, 0.5)
	if !excl {
		if n < 0 {
			return 0
		}
		return math.Floor(n+err) + 1
	}
	if n <= 0 {
		return 0
	}
	if n < 1 {
		n = 0
	} else {
		n = math.Floor(n - err)
	}
	if d := float64((n+1)*unit) + beg; beg < fin && d < fin || fin < beg && fin < d {
		n++
	}
	return n + 1
}

func (mrb *MrbState) initMrblibHelpers() {
	ac, sc := mrb.arrayClass, mrb.stringClass

	// __share_svar: the methods the module has now use their caller's $~,
	// as the C methods they stand in for
	mrb.DefineMethodRaw(mrb.moduleClass, mrb.Intern("__share_svar"), Method{Func: func(mrb *MrbState, self Value) Value {
		self.class().mt.each(func(_ MrbSym, m Method) {
			if m.Proc != nil && m.Proc.irep != nil {
				m.Proc.flags |= procShareSvar
			}
		})
		return nilValue
	}, Aspec: ArgsNone(), Vis: VisPrivate})
	mrb.DefineMethodV(mrb.kernelModule, "__public_send", objPublicSend, ArgsAny())
	mrb.DefineMethodRaw(mrb.kernelModule, mrb.Intern("instance_variables_to_inspect"), Method{Func: func(mrb *MrbState, self Value) Value {
		return nilValue
	}, Aspec: ArgsNone(), Vis: VisPrivate})

	mrb.DefineMethodV(ac, "__svalue_args", func(mrb *MrbState, self Value) Value {
		if self.ary().len() < 2 || takesValues(mrb.GetArgsFirst()) {
			return self
		}
		return mrb.aryValue([]Value{self})
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "__remove_range", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		args := mrb.GetArgs()
		cur, beg, n := self.ary().slice(), int(args[0].Int()), int(args[1].Int())
		if beg < 0 || n < 0 || beg >= len(cur) {
			return self
		}
		end := min(beg+n, len(cur))
		out := append(append(make([]Value, 0, len(cur)-(end-beg)), cur[:beg]...), cur[end:]...)
		mrb.arySetOwned(self.ary(), out)
		return self
	}, ArgsReq(2))
	mrb.DefineMethodV(ac, "__store", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		args := mrb.GetArgs()
		v := args[1]
		mrb.arySet(self.ary(), int(args[0].Int()), v)
		return v
	}, ArgsReq(2))

	// Enumerable#sum keeps [sum, what rounding lost]: __sum_add adds x where
	// both are Integers or one is a Float, or answers false
	mrb.DefineMethodV(ac, "__sum_add", func(mrb *MrbState, self Value) Value {
		x := mrb.GetArgsFirst()
		a := self.ary()
		if a.len() != 2 {
			return falseValue
		}
		v, lost := a.slice()[0], a.slice()[1]
		if v.IsInt() && x.IsInt() {
			mrb.arySet(a, 0, mrb.FixnumValue(v.Int()+x.Int())) // two Fixnums: no int64 overflow
			return trueValue
		}
		f, ok := mrb.stepFloat(v)
		y, ok2 := mrb.stepFloat(x)
		if !ok || !ok2 || !v.IsFloat() && !x.IsFloat() {
			return falseValue
		}
		c := 0.0
		if lost.IsFloat() {
			c = lost.Float()
		}
		t := f + y
		switch {
		case !finite(t):
			c = 0
		case math.Abs(f) >= math.Abs(y):
			d := f - t
			c += d + y
		default:
			d := y - t
			c += d + f
		}
		mrb.arySet(a, 0, FloatValue(t))
		mrb.arySet(a, 1, FloatValue(c))
		return trueValue
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "__sum_value", func(mrb *MrbState, self Value) Value {
		a := self.ary().slice()
		if len(a) == 0 {
			return nilValue
		}
		if len(a) > 1 && a[0].IsFloat() && a[1].IsFloat() {
			return FloatValue(a[0].Float() + a[1].Float())
		}
		return a[0]
	}, ArgsNone())

	mrb.DefineMethodV(mrb.hashClass, "__pair_hash", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		k, v := args[0], args[1]
		h := uint64(14695981039346656037)
		for _, e := range []Value{k, v} {
			c, err := mrb.FuncallArgv(e, mrb.sym.hash, nil, nil)
			if err != nil {
				return mrb.RaiseError(err)
			}
			h = (h ^ uint64(c.Int())) * 1099511628211
			h ^= h >> 32
		}
		return IntValue(int64(h >> 3))
	}, ArgsReq(2))

	mrb.DefineMethodV(mrb.floatClass, "__step_count", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if n, ok := mrb.floatStepCount(self.Float(), args[0], args[1]); ok {
			return FloatValue(n)
		}
		return nilValue
	}, ArgsReq(2))
	mrb.DefineMethodV(mrb.rangeClass, "__float_step_size", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		var f [3]float64
		for i := range f {
			x, ok := mrb.stepFloat(args[i])
			if !ok {
				return mrb.Raisef(mrb.typeError, "can't convert %s into Float", mrb.typeNameForError(args[i]))
			}
			f[i] = x
		}
		return FloatValue(floatStepSize(f[0], f[1], f[2], args[3].Truthy()))
	}, ArgsReq(4))

	// byteindex without the check that the offset is at a character
	mrb.DefineMethodV(sc, "__byteindex_unchecked", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if !args[0].IsString() {
			return strIndex(mrb, self, true)
		}
		b, off := self.str().bytes(), 0
		if len(args) > 1 {
			if off = int(args[1].Int()); off < 0 {
				off += len(b)
			}
		}
		if off < 0 || off > len(b) {
			return nilValue
		}
		if i := bytes.Index(b[off:], args[0].str().bytes()); i >= 0 {
			return IntValue(int64(off + i))
		}
		return nilValue
	}, ArgsArg(1, 1))
	// the character at byte pos
	mrb.DefineMethodV(sc, "__char_at", func(mrb *MrbState, self Value) Value {
		b, pos := self.str().bytes(), mrb.GetArgsFirst().Int()
		if pos < 0 || pos >= int64(len(b)) {
			return nilValue
		}
		n := 1
		if !strPlain7(self.str()) && self.str().flags&strEncodingMask == 0 {
			_, n = utf8.DecodeRune(b[pos:])
		}
		return mrb.strDerive(self, b[pos:int(pos)+n])
	}, ArgsReq(1))
}
