// Ruby methods of Range.
// Port of: src/range.c, mrbgems/mruby-range-ext

package pure

import (
	"math"
	"math/big"
	"slices"
)

func (mrb *MrbState) initRange() {
	rc := mrb.rangeClass
	mrb.DefineClassMethodV(rc, "new", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if self.Type() == MrbTTClass && self.class() != rc { // a subclass may have its own initialize
			obj := mrb.allocObject(self.class())
			var blk *RProc
			if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
				blk = b.proc()
			}
			if _, err := mrb.FuncallArgv(obj, mrb.Intern("initialize"), a, blk); err != nil {
				return mrb.RaiseError(err)
			}
			return obj
		}
		if len(a) < 2 || len(a) > 3 {
			return mrb.RaiseError(mrb.argnumErrorRange(len(a), 2, 3))
		}
		excl := len(a) > 2 && a[2].Truthy()
		if err := mrb.rangeCheck(a[0], a[1]); err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.RangeNew(a[0], a[1], excl)
	}, ArgsAny())
	mrb.DefineMethodV(rc, "initialize", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if self.Type() == MrbTTRange {
			if err := mrb.rangeCheck(a[0], a[1]); err != nil {
				return mrb.RaiseError(err)
			}
			r := self.rng()
			r.beg = a[0]
			r.end = a[1]
			r.excl = len(a) > 2 && a[2].Truthy()
		}
		return self
	}, ArgsArg(2, 1))
	// __empty_range?(b, e, excl): whether such a range is empty, the helper
	// of mruby-range-ext's overlap? (range.c range_empty_p)
	mrb.DefineMethodV(rc, "__empty_range?", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		b, e, excl := a[0], a[1], a[2].Truthy()
		if b.IsNil() || e.IsNil() {
			return falseValue
		}
		c, err := mrb.FuncallArgv(b, mrb.sym.cmp, []Value{e}, nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !c.IsInt() { // incomparable (mrb_cmp's -2)
			return trueValue
		}
		n := c.Int()
		return BoolValue(n > 0 || n == 0 && excl)
	}, ArgsReq(3))
	// first and last, with a count: Port of: mruby-range-ext (range.rb)
	mrb.DefineMethodV(rc, "first", func(mrb *MrbState, self Value) Value {
		r := self.rng()
		if r.beg.IsNil() {
			return mrb.Raise(mrb.rangeError, "cannot get the first element of beginless range")
		}
		args := mrb.GetArgs()
		if len(args) == 0 {
			return r.beg
		}
		n, ok := rangeCountArg(mrb, args[0])
		if !ok {
			return nilValue
		}
		if !r.beg.IsInteger() && !mrb.RespondTo(r.beg, mrb.Intern("succ")) {
			return mrb.Raisef(mrb.typeError, "can't iterate from %s", mrb.ClassName(mrb.ObjClass(r.beg)))
		}
		var out []Value
		if n == 0 {
			return mrb.aryValue(out)
		}
		if r.beg.IsInt() && (r.end.IsInt() || r.end.IsNil()) {
			for i := r.beg.Int(); int64(len(out)) < n && (r.end.IsNil() || i < r.end.Int() || i == r.end.Int() && !r.excl); i++ {
				out = append(out, IntValue(i))
			}
			return mrb.aryValue(out)
		}
		if r.beg.Type() == MrbTTString && (r.end.IsNil() || r.end.Type() == MrbTTString) {
			binary := StrBinary(r.beg)
			strUptoEach(r.beg.String(), !r.end.IsNil(), func() string { return r.end.String() }, binary, r.excl, func(s string) bool {
				if binary {
					out = append(out, mrb.StrNewBinaryOwned([]byte(s)))
				} else {
					out = append(out, mrb.StrNew(s))
				}
				return int64(len(out)) < n
			})
			return mrb.aryValue(out)
		}
		if r.beg.IsSym() && (r.end.IsNil() || r.end.IsSym()) {
			strUptoEach(mrb.Name(r.beg.Sym()), !r.end.IsNil(), func() string { return mrb.Name(r.end.Sym()) }, false, r.excl, func(s string) bool {
				out = append(out, SymbolValue(mrb.Intern(s)))
				return int64(len(out)) < n
			})
			return mrb.aryValue(out)
		}
		if !mrb.rangeEachSucc(r, func(v Value) bool {
			out = append(out, v)
			return int64(len(out)) < n
		}) && mrb.exc != nil {
			return nilValue
		}
		return mrb.aryValue(out)
	}, ArgsOpt(1))
	mrb.DefineMethodV(rc, "begin", func(mrb *MrbState, self Value) Value { return self.rng().beg }, ArgsNone())
	mrb.DefineMethodV(rc, "last", func(mrb *MrbState, self Value) Value {
		r := self.rng()
		if r.end.IsNil() {
			return mrb.Raise(mrb.rangeError, "cannot get the last element of endless range")
		}
		args := mrb.GetArgs()
		if len(args) == 0 {
			return r.end
		}
		n, ok := rangeCountArg(mrb, args[0])
		if !ok {
			return nilValue
		}
		if r.end.IsInt() && (r.beg.IsNil() || r.beg.IsInt()) {
			// from the end, without the elements before (rb_int_range_last)
			var out []Value
			i := r.end.Int()
			if r.excl {
				i--
			}
			for ; int64(len(out)) < n && (r.beg.IsNil() || i >= r.beg.Int()); i-- {
				out = append(out, mrb.IntValue(i))
			}
			slices.Reverse(out)
			return mrb.aryValue(out)
		}
		all, err := mrb.Funcall(self, "to_a")
		if err != nil {
			return mrb.RaiseError(err)
		}
		a := all.ary().slice()
		return mrb.aryValue(append([]Value(nil), a[int64(len(a))-min(int64(len(a)), n):]...))
	}, ArgsOpt(1))
	mrb.DefineMethodV(rc, "end", func(mrb *MrbState, self Value) Value { return self.rng().end }, ArgsNone())
	mrb.DefineMethodV(rc, "exclude_end?", func(mrb *MrbState, self Value) Value { return BoolValue(self.rng().excl) }, ArgsNone())
	rangeEql := func(mrb *MrbState, self Value) Value {
		other := mrb.GetArgsFirst()
		if other.Type() != MrbTTRange || self.rng().excl != other.rng().excl {
			return falseValue
		}
		a, b := self.rng(), other.rng()
		for _, p := range [][2]Value{{a.beg, b.beg}, {a.end, b.end}} {
			eq, err := mrb.Funcall(p[0], "eql?", p[1])
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !eq.Truthy() {
				return falseValue
			}
		}
		return trueValue
	}
	rangeEq := func(mrb *MrbState, self Value) Value {
		other := mrb.GetArgsFirst()
		if other.Type() != MrbTTRange {
			return FalseValue()
		}
		a, b := self.rng(), other.rng()
		if a.excl != b.excl {
			return FalseValue()
		}
		eq1, err := mrb.Funcall(a.beg, "==", b.beg)
		if err != nil || !eq1.Truthy() {
			return FalseValue()
		}
		eq2, err := mrb.Funcall(a.end, "==", b.end)
		if err != nil || !eq2.Truthy() {
			return FalseValue()
		}
		return TrueValue()
	}
	mrb.DefineMethodV(rc, "==", rangeEq, ArgsReq(1))
	mrb.DefineMethodV(rc, "eql?", rangeEql, ArgsReq(1))
	mrb.DefineMethodV(rc, "each", func(mrb *MrbState, self Value) Value {
		r := self.rng()
		blk := mrb.iterBlock()
		if r.beg.Type() == MrbTTString && (r.end.IsNil() || r.end.Type() == MrbTTString) {
			if !mrb.strUpto(r.beg, r.end, r.excl, blk) {
				return nilValue
			}
			return self
		}
		if r.beg.IsSym() && (r.end.IsNil() || r.end.IsSym()) {
			if !mrb.symUpto(r.beg, r.end, r.excl, blk) {
				return nilValue
			}
			return self
		}
		if !r.beg.IsInt() || (!r.end.IsInt() && !r.end.IsNil()) {
			if !mrb.rangeEachSucc(r, func(v Value) bool { _, ok := mrb.yieldOrRaise(blk, v); return ok }) {
				return nilValue
			}
			return self
		}
		end := r.end.Int()
		if r.excl {
			end--
		}
		if br, ok := mrb.newBlockRunner(blk); ok {
			if err := br.run(func() error {
				for i := r.beg.Int(); r.end.IsNil() || i <= end; i++ {
					if _, err := br.call1(mrb.FixnumValue(i)); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		}
		for i := r.beg.Int(); r.end.IsNil() || i <= end; i++ {
			if _, ok := mrb.yieldOrRaise(blk, mrb.FixnumValue(i)); !ok {
				return nilValue
			}
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(rc, "include?", rangeMember, ArgsReq(1))
	mrb.DefineMethodV(rc, "member?", rangeMember, ArgsReq(1))
	mrb.DefineMethodV(rc, "cover?", rangeCover, ArgsReq(1))
	mrb.DefineMethodV(rc, "===", rangeInclude, ArgsReq(1))
	inspect := func(mrb *MrbState, self Value) Value {
		r := self.rng()
		dots := ".."
		if r.excl {
			dots = "..."
		}
		b, e := "", ""
		both := r.beg.IsNil() && r.end.IsNil() // nil..nil
		if !r.beg.IsNil() || both {
			b = mrb.inspectString(r.beg)
		}
		if !r.end.IsNil() || both {
			e = mrb.inspectString(r.end)
		}
		return mrb.StrNew(b + dots + e)
	}
	mrb.DefineMethodV(rc, "inspect", inspect, ArgsNone())
	mrb.DefineMethodV(rc, "to_s", func(mrb *MrbState, self Value) Value {
		r := self.rng()
		dots := ".."
		if r.excl {
			dots = "..."
		}
		out := mrb.StrNew("")
		for i, v := range []Value{r.beg, r.end} {
			if i == 1 {
				mrb.strAppendString(mrb.str(out), dots)
			}
			if err := mrb.strCatValue(out.str(), v); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return out
	}, ArgsNone())
	mrb.DefineMethodV(rc, "__num_to_a", rangeNumToA, ArgsNone())
	mrb.DefineMethodV(rc, "size", rangeSize, ArgsNone())
	mrb.DefineMethodV(rc, "reverse_each", rangeReverseEach, ArgsNone())
	mrb.DefineMethodV(rc, "max", rangeMax, ArgsOpt(1))
	mrb.DefineMethodV(rc, "to_set", rangeToSet, ArgsNone())
}

func rangeToSet(mrb *MrbState, self Value) Value {
	if self.rng().end.IsNil() {
		return mrb.Raise(mrb.rangeError, "cannot convert endless range to a set")
	}
	var blk *RProc
	if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
		blk = b.proc()
	}
	setCls := mrb.ClassGet("Set")
	s, err := mrb.FuncallArgv(setCls.Value(), mrb.Intern("new"), []Value{self}, blk)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return s
}

func rangeReverseEachSize(mrb *MrbState, self Value) Value {
	r := self.rng()
	b, e := r.beg, r.end
	if e.IsNil() {
		return mrb.Raise(mrb.typeError, "can't iterate from NilClass")
	}
	if e.IsInteger() && b.IsNil() {
		return FloatValue(math.Inf(1))
	}
	if !b.IsNil() && b.IsInteger() && (e.IsInteger() || e.IsFloat() || mrb.ObjIsKindOf(e, mrb.numericClass)) {
		return rangeSize(mrb, self)
	}
	if b.IsNil() || !mrb.RespondTo(b, mrb.Intern("succ")) {
		return mrb.Raisef(mrb.typeError, "can't iterate from %s", mrb.ClassName(mrb.ObjClass(e)))
	}
	return nilValue
}

func rangeReverseEach(mrb *MrbState, self Value) Value {
	blk := mrb.GetArgsBlock()
	if blk.IsNil() {
		v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("reverse_each")))
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	r := self.rng()
	b, e := r.beg, r.end
	if e.IsNil() {
		return mrb.Raise(mrb.typeError, "can't iterate from NilClass")
	}
	if e.IsInteger() && (b.IsNil() || b.IsInteger()) {
		if e.IsInt() && (b.IsNil() || b.IsInt()) {
			cur := e.Int()
			if r.excl {
				if cur == fixnumMin {
					goto bigIntRev
				}
				cur--
			}
			hasBeg := !b.IsNil()
			beg := int64(0)
			if hasBeg {
				beg = b.Int()
				if cur < beg {
					return self
				}
			}
			for {
				if _, ok := mrb.yieldOrRaise(blk, IntValue(cur)); !ok {
					return nilValue
				}
				if hasBeg && cur == beg {
					return self
				}
				if cur == fixnumMin {
					// transition seamlessly to BigInt downward iteration
					cb := big.NewInt(cur)
					one := big.NewInt(1)
					for {
						cb.Sub(cb, one)
						if _, ok := mrb.yieldOrRaise(blk, mrb.bigValue(new(big.Int).Set(cb))); !ok {
							return nilValue
						}
					}
				}
				cur--
			}
		}
	bigIntRev:
		cur := new(big.Int).Set(toBig(e))
		one := big.NewInt(1)
		if r.excl {
			cur.Sub(cur, one)
		}
		var beg *big.Int
		if !b.IsNil() {
			beg = toBig(b)
			if cur.Cmp(beg) < 0 {
				return self
			}
		}
		for {
			if _, ok := mrb.yieldOrRaise(blk, mrb.bigValue(new(big.Int).Set(cur))); !ok {
				return nilValue
			}
			if beg != nil && cur.Cmp(beg) == 0 {
				return self
			}
			cur.Sub(cur, one)
		}
	}
	if b.IsNil() {
		return mrb.Raise(mrb.typeError, "can't iterate from NilClass")
	}
	// Collect via Range#each (which checks #succ / handles String, Symbol, Int..Float, etc.) and yield reversed.
	all, err := mrb.Funcall(self, "to_a")
	if err != nil {
		return mrb.RaiseError(err)
	}
	a := all.ary().slice()
	for i := len(a) - 1; i >= 0; i-- {
		if _, ok := mrb.yieldOrRaise(blk, all.ary().at(i)); !ok {
			return nilValue
		}
	}
	return self
}

func rangeMin(mrb *MrbState, self Value) Value {
	r := self.rng()
	b, e, excl := r.beg, r.end, r.excl
	args := mrb.GetArgs()
	blk := mrb.GetArgsBlock()
	if b.IsNil() {
		return mrb.Raise(mrb.rangeError, "cannot get the minimum of beginless range")
	}
	if e.IsNil() {
		if !blk.IsNil() {
			return mrb.Raise(mrb.rangeError, "cannot get the minimum of endless range with custom comparison method")
		}
		if len(args) > 0 {
			v, err := mrb.FuncallArgv(self, mrb.Intern("first"), args, nil)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		return b
	}
	if !blk.IsNil() {
		var bp *RProc
		if blk.Type() == MrbTTProc {
			bp = blk.proc()
		}
		mid := mrb.Intern("min")
		m, owner := mrb.FindMethod(mrb.enumerableModule, mid)
		v, err := mrb.callFoundMethod(self, mid, m, owner, args, bp)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	if len(args) > 0 {
		v, err := mrb.FuncallArgv(self, mrb.Intern("first"), args, nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	if b.IsInt() && e.IsInt() {
		if b.Int() > e.Int() || (b.Int() == e.Int() && excl) {
			return nilValue
		}
		return b
	}
	if b.IsFloat() && e.IsFloat() {
		bf, ef := b.Float(), e.Float()
		if bf == bf && ef == ef {
			if bf > ef || (bf == ef && excl) {
				return nilValue
			}
			return b
		}
	}
	c, ok, err := mrb.rangeCmp(b, e)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if !ok || c > 0 || (c == 0 && excl) {
		return nilValue
	}
	return b
}

func rangeMax(mrb *MrbState, self Value) Value {
	r := self.rng()
	b, e, excl := r.beg, r.end, r.excl
	args := mrb.GetArgs()
	blk := mrb.GetArgsBlock()
	if e.IsNil() {
		return mrb.Raise(mrb.rangeError, "cannot get the maximum of endless range")
	}
	callEnumMax := func() Value {
		var bp *RProc
		if blk.Type() == MrbTTProc {
			bp = blk.proc()
		}
		mid := mrb.Intern("max")
		m, owner := mrb.FindMethod(mrb.enumerableModule, mid)
		v, err := mrb.callFoundMethod(self, mid, m, owner, args, bp)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	// as range_max: a block, a count or an excluded end that is no number
	// takes Enumerable#max
	if !blk.IsNil() || excl && !mrb.ObjIsKindOf(e, mrb.numericClass) {
		if b.IsNil() {
			return mrb.Raise(mrb.rangeError, "cannot get the maximum of beginless range with custom comparison method")
		}
		return callEnumMax()
	}
	if len(args) > 0 {
		iv, err := mrb.convertType(args[0], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if iv.Type() == MrbTTBigInt {
			if iv.bigint().b.Sign() < 0 {
				return mrb.Raise(mrb.argumentError, "negative size")
			}
			return mrb.Raise(mrb.rangeError, "bignum too big to convert into 'long'")
		}
		n := iv.Int()
		if n < 0 {
			return mrb.Raise(mrb.argumentError, "negative array size (or size too big)")
		}
		if e.IsInteger() && (b.IsNil() || b.IsInteger()) {
			cur := new(big.Int).Set(toBig(e))
			one := big.NewInt(1)
			if excl {
				cur.Sub(cur, one)
			}
			var beg *big.Int
			if !b.IsNil() {
				beg = toBig(b)
				if cur.Cmp(beg) < 0 {
					return mrb.AryNew()
				}
			}
			out := make([]Value, 0, min(n, 64))
			for i := int64(0); i < n; i++ {
				out = append(out, mrb.bigValue(new(big.Int).Set(cur)))
				if beg != nil && cur.Cmp(beg) == 0 {
					break
				}
				cur.Sub(cur, one)
			}
			return mrb.aryValue(out)
		}
		if b.IsNil() {
			return mrb.Raise(mrb.typeError, "can't iterate from NilClass")
		}
		return callEnumMax()
	}
	if excl {
		if !b.IsNil() && b.IsInt() && e.IsInt() && !mrb.bopRedefined {
			bi, ei := b.Int(), e.Int()
			if bi >= ei {
				return nilValue
			}
			return IntValue(ei - 1)
		}
		c := -1
		if !b.IsNil() {
			var ok bool
			var err error
			if c, ok, err = mrb.rangeCmp(b, e); err != nil {
				return mrb.RaiseError(err)
			} else if !ok || c > 0 {
				return nilValue
			}
		}
		if !e.IsInteger() {
			return mrb.Raise(mrb.typeError, "cannot exclude non Integer end value")
		}
		if c == 0 {
			return nilValue
		}
		if !b.IsNil() && !b.IsInteger() {
			return mrb.Raise(mrb.typeError, "cannot exclude end value with non Integer begin value")
		}
		if e.IsInt() && e.Int() > fixnumMin {
			return IntValue(e.Int() - 1)
		}
		return mrb.bigValue(new(big.Int).Sub(toBig(e), big.NewInt(1)))
	}
	if !b.IsNil() {
		if b.IsInt() && e.IsInt() && !mrb.bopRedefined {
			if b.Int() > e.Int() {
				return nilValue
			}
			return e
		}
		c, ok, err := mrb.rangeCmp(b, e)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !ok || c > 0 {
			return nilValue
		}
	}
	return e
}

// rangeSize is Range#size as MRI 4.1 has it (range.c range_size): an
// Integer begin counts up to a numeric end (Infinity when endless), another
// discrete begin (one with #succ) gives nil, anything else raises.
func rangeSize(mrb *MrbState, self Value) Value {
	r := self.rng()
	b, e := r.beg, r.end
	if b.IsInteger() {
		switch {
		case e.IsNil():
			return FloatValue(math.Inf(1))
		case e.IsInteger():
			if b.IsInt() && e.IsInt() {
				a, z := b.Int(), e.Int()
				if a > z {
					return IntValue(0)
				}
				diff := z - a
				if !r.excl {
					if (z >= 0) == (a < 0) && diff < 0 {
						// overflow
					} else if diff < fixnumMax {
						return IntValue(diff + 1)
					}
				} else if (z >= 0) != (a < 0) || diff >= 0 {
					if fitsFixnum(diff) {
						return IntValue(diff)
					}
				}
			}
			bb, err := mrb.BigInt(b)
			if err != nil {
				return mrb.RaiseError(err)
			}
			eb, err := mrb.BigInt(e)
			if err != nil {
				return mrb.RaiseError(err)
			}
			n := new(big.Int).Sub(eb, bb)
			if !r.excl {
				n.Add(n, big.NewInt(1))
			}
			if n.Sign() < 0 {
				return IntValue(0)
			}
			return mrb.BigIntValue(n)
		case e.IsFloat():
			bf, err := mrb.Funcall(b, "to_f")
			if err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.floatStepSize(bf.Float(), e.Float(), r.excl)
		case mrb.ObjIsKindOf(e, mrb.numericClass):
			// Rational and the like: count by Float, as MRI's num_step_size
			ef, err := mrb.Funcall(e, "to_f")
			if err != nil {
				return mrb.RaiseError(err)
			}
			bf, err := mrb.Funcall(b, "to_f")
			if err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.floatStepSize(bf.Float(), ef.Float(), r.excl)
		}
	}
	if !mrb.RespondTo(b, mrb.Intern("succ")) {
		return mrb.Raisef(mrb.ETypeError(), "can't iterate from %s", mrb.ClassName(mrb.ObjClass(b)))
	}
	return nilValue
}

// floatStepSize is MRI's ruby_float_step_size with a unit step.
func (mrb *MrbState) floatStepSize(beg, end float64, excl bool) Value {
	n := end - beg
	if math.IsInf(n, 1) {
		return FloatValue(math.Inf(1))
	}
	err := (math.Abs(beg) + math.Abs(end) + math.Abs(n)) * 2.220446049250313e-16
	if err > 0.5 {
		err = 0.5
	}
	if excl {
		if n <= 0 {
			return IntValue(0)
		}
		if n < 1 {
			n = 0
		} else {
			n = math.Floor(n - err)
		}
		if beg+(n+1) < end {
			n++
		}
	} else {
		if n < 0 {
			return IntValue(0)
		}
		n = math.Floor(n + err)
	}
	return mrb.floatToInt(n + 1)
}

func rangeNumToA(mrb *MrbState, self Value) Value {
	r := self.rng()
	beg, end, excl := r.beg, r.end, r.excl
	if end.IsNil() {
		return mrb.Raise(mrb.rangeError, "cannot convert endless range to an array")
	}
	if beg.IsInt() {
		if end.IsFloat() {
			var f float64
			if excl {
				f = math.Ceil(end.Float())
			} else {
				f = math.Floor(end.Float())
			}
			const top = -float64(math.MinInt64)
			if f < float64(math.MinInt64) {
				return mrb.AryNew()
			}
			if excl && f == top {
				end = mrb.IntValue(math.MaxInt64)
				excl = false
			} else if f < top {
				end = mrb.IntValue(int64(f))
			} else {
				return mrb.Raise(mrb.rangeError, "integer range too long")
			}
		}
		if end.IsInt() {
			a, b := beg.Int(), end.Int()
			if a > b {
				return mrb.AryNew()
			}
			diff, ok := intAddSub(OpSUB, b, a)
			if !ok {
				return mrb.Raise(mrb.rangeError, "integer range too long")
			}
			if !excl {
				if diff == math.MaxInt64 {
					return mrb.Raise(mrb.rangeError, "integer range too long")
				}
				diff++
			}
			out := make([]Value, diff)
			for i := int64(0); i < diff; i++ {
				out[i] = IntValue(a + i)
			}
			return mrb.aryValue(out)
		}
	}
	return nilValue
}

// rangeCover is Range#cover?: a value, or a Range that lies within self.
// Port of: range.c (r_cover_range_p) of MRI 4.1.
func rangeCover(mrb *MrbState, self Value) Value {
	v := mrb.GetArgsFirst()
	if v.Type() != MrbTTRange {
		return rangeInclude(mrb, self)
	}
	r, o := self.rng(), v.rng()
	fail := func(err error) Value {
		if err != nil {
			return mrb.RaiseError(err)
		}
		return falseValue
	}
	if !o.beg.IsNil() && !o.end.IsNil() { // an empty Range is in none
		if c, ok, err := mrb.rangeCmp(o.beg, o.end); err != nil || !ok || c > 0 || c == 0 && o.excl {
			return fail(err)
		}
	}
	if !r.beg.IsNil() {
		if o.beg.IsNil() {
			return falseValue
		}
		if c, ok, err := mrb.rangeCmp(r.beg, o.beg); err != nil || !ok || c > 0 {
			return fail(err)
		}
	}
	if r.end.IsNil() {
		return BoolValue(!r.excl || !o.end.IsNil())
	}
	if o.end.IsNil() {
		return falseValue
	}
	c, ok, err := mrb.rangeCmp(o.end, r.end)
	if err != nil || !ok {
		return fail(err)
	}
	if c < 0 || c == 0 && (!r.excl || o.excl) {
		return trueValue
	}
	// (1..5) covers (1...6): the last Integer decides
	if o.excl && o.end.IsInt() && o.beg.IsInt() {
		c, ok, err := mrb.rangeCmp(IntValue(o.end.Int()-1), r.end)
		if err != nil || !ok {
			return fail(err)
		}
		return BoolValue(c < 0 || c == 0 && !r.excl)
	}
	return falseValue
}

// Port of: range.c (range_include) of MRI 4.1: numbers and Times by their
// ends, Strings and other objects by walking the Range.
func rangeMember(mrb *MrbState, self Value) Value {
	r, v := self.rng(), mrb.GetArgsFirst()
	linear := func(e Value) bool {
		return e.IsInteger() || e.IsFloat() || !e.Immediate() && e.Type() != MrbTTString &&
			(mrb.ObjIsKindOf(e, mrb.numericClass) || mrb.ObjIsKindOf(e, mrb.ClassGet("Time")) || mrb.RespondTo(e, mrb.Intern("to_int")))
	}
	if linear(r.beg) || linear(r.end) {
		return rangeInclude(mrb, self)
	}
	if r.beg.IsNil() && r.end.IsNil() {
		if !linear(v) {
			return mrb.Raise(mrb.typeError, "cannot determine inclusion in beginless/endless ranges")
		}
		return trueValue
	}
	if r.beg.IsNil() || r.end.IsNil() {
		return mrb.Raise(mrb.typeError, "cannot determine inclusion in beginless/endless ranges")
	}
	if r.beg.Type() == MrbTTString && r.end.Type() == MrbTTString {
		if v.Type() != MrbTTString {
			if !mrb.RespondTo(v, mrb.Intern("to_str")) {
				return falseValue
			}
			var err error
			if v, err = mrb.convertType(v, MrbTTString, "String", "to_str"); err != nil {
				return mrb.RaiseError(err)
			}
		}
		if b, e, s := r.beg.str().bytes(), r.end.str().bytes(), v.str().bytes(); len(b) == 1 && len(e) == 1 && b[0] < 0x80 && e[0] < 0x80 {
			return BoolValue(len(s) == 1 && b[0] <= s[0] && (s[0] < e[0] || s[0] == e[0] && !r.excl))
		}
	}
	found := false
	if err := mrb.enumEachFast(self, nilValue, func(ea []Value) (bool, error) {
		eq, err := mrb.eqValue(mrb.enumSvalue(ea), v)
		found = err == nil && eq.Truthy()
		return !found, err
	}); err != nil {
		return mrb.RaiseError(err)
	}
	return BoolValue(found)
}

func rangeInclude(mrb *MrbState, self Value) Value {
	r := self.rng()
	v := mrb.GetArgsFirst()
	if !r.beg.IsNil() {
		c, ok, err := mrb.rangeCmp(r.beg, v)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !ok || c > 0 {
			return falseValue
		}
	}
	if r.end.IsNil() {
		return trueValue
	}
	c, ok, err := mrb.rangeCmp(v, r.end)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return BoolValue(ok && (c < 0 || c == 0 && !r.excl))
}

// rangeCmp is a <=> b as an int; ok is false when they do not compare (<=>
// returns nil), which makes a cover test false, as in MRI. Port of: range.c
// (r_less) of MRI 4.1.
func (mrb *MrbState) rangeCmp(a, b Value) (int, bool, error) {
	if !mrb.bopRedefined {
		if a.IsInt() && b.IsInt() {
			ai, bi := a.Int(), b.Int()
			if ai < bi {
				return -1, true, nil
			}
			if ai > bi {
				return 1, true, nil
			}
			return 0, true, nil
		}
		if (a.IsFloat() || a.IsInt()) && (b.IsFloat() || b.IsInt()) {
			af, bf := a.Float(), b.Float()
			if math.IsNaN(af) || math.IsNaN(bf) {
				return 0, false, nil
			}
			if af < bf {
				return -1, true, nil
			}
			if af > bf {
				return 1, true, nil
			}
			return 0, true, nil
		}
	}
	v, err := mrb.FuncallArgv(a, mrb.sym.cmp, []Value{b}, nil)
	if err != nil || v.IsNil() {
		return 0, false, err
	}
	if !v.IsInt() {
		return 0, false, nil
	}
	switch n := v.Int(); {
	case n < 0:
		return -1, true, nil
	case n > 0:
		return 1, true, nil
	}
	return 0, true, nil
}

// rangeEachSucc calls fn with each value from #succ, comparing with <=> (a
// Date, a Time-like value, an Integer up to a Float), while fn returns true;
// false when fn stopped or a method raised. Port of: range.c
// (range_each_func) of MRI 4.1.
func (mrb *MrbState) rangeEachSucc(r *RRange, fn func(Value) bool) bool {
	v := r.beg
	if !mrb.RespondTo(v, mrb.Intern("succ")) {
		mrb.Raisef(mrb.typeError, "can't iterate from %s", mrb.ClassName(mrb.ClassOf(v)))
		return false
	}
	succ := func() bool {
		n, err := mrb.Funcall(v, "succ")
		if err != nil {
			mrb.RaiseError(err)
			return false
		}
		v = n
		return true
	}
	cmp := func() (int64, bool) {
		c, err := mrb.Funcall(v, "<=>", r.end)
		if err != nil {
			mrb.RaiseError(err)
			return 0, false
		}
		if !c.IsInt() {
			return 1, true // incomparable: stop
		}
		return c.Int(), true
	}
	for {
		if !r.end.IsNil() {
			c, ok := cmp()
			if !ok {
				return false
			}
			if c > 0 || c == 0 && r.excl {
				return true
			}
			if !fn(v) {
				return false
			}
			if c == 0 {
				return true
			}
		} else if !fn(v) {
			return false
		}
		if !succ() {
			return false
		}
	}
}

func rangeCountArg(mrb *MrbState, v Value) (int64, bool) {
	iv, err := mrb.convertType(v, MrbTTInteger, "Integer", "to_int")
	if err != nil {
		mrb.RaiseError(err)
		return 0, false
	}
	if iv.Int() < 0 {
		mrb.Raise(mrb.argumentError, "negative array size (or size too big)")
		return 0, false
	}
	return iv.Int(), true
}
