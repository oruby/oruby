// Ruby methods of Array.
// Port of: src/array.c, mrbgems/mruby-array-ext

package pure

import (
	"bytes"
	"math"
	"math/big"
	"sort"
	"strings"
)

func (mrb *MrbState) initArray() {
	ac := mrb.arrayClass
	mrb.DefineMethodV(ac, "compact", func(mrb *MrbState, self Value) Value {
		var out []Value
		for _, v := range self.ary().a {
			if !v.IsNil() {
				out = append(out, v)
			}
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(ac, "compact!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		a := self.ary()
		n := 0
		for _, v := range a.a {
			if !v.IsNil() {
				a.a[n] = v
				n++
			}
		}
		if n == len(a.a) {
			return nilValue
		}
		a.a = a.a[:n]
		return self
	}, ArgsNone())
	flattenDepth := func(mrb *MrbState) (int, error) {
		args := mrb.GetArgs()
		if len(args) == 0 || args[0].IsNil() {
			return -1, nil
		}
		iv, err := mrb.convertType(args[0], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return 0, err
		}
		return int(iv.Int()), nil
	}
	mrb.DefineMethodV(ac, "flatten", func(mrb *MrbState, self Value) Value {
		depth, err := flattenDepth(mrb)
		if err != nil {
			return mrb.RaiseError(err)
		}
		out, _, err := aryFlatten(mrb, self.ary().a, depth, map[*RArray]bool{self.ary(): true})
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.aryValue(out)
	}, ArgsOpt(1))
	mrb.DefineMethodV(ac, "flatten!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		depth, err := flattenDepth(mrb)
		if err != nil {
			return mrb.RaiseError(err)
		}
		out, changed, err := aryFlatten(mrb, self.ary().a, depth, map[*RArray]bool{self.ary(): true})
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !changed {
			return nilValue
		}
		self.ary().a = out
		return self
	}, ArgsOpt(1))
	mrb.DefineMethodV(ac, "initialize", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if len(a) == 0 {
			return self
		}
		n := int(a[0].Int())
		fill := nilValue
		if len(a) > 1 {
			fill = a[1]
		}
		blk := mrb.GetArgsBlock()
		out := make([]Value, n)
		for i := range out {
			if !blk.IsNil() {
				v, ok := mrb.yieldOrRaise(blk, IntValue(int64(i)))
				if !ok {
					return nilValue
				}
				out[i] = v
			} else {
				out[i] = fill
			}
		}
		self.ary().a = out
		return self
	}, ArgsOpt(2))
	push := func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		a := self.ary()
		a.a = aryCat(a.a, mrb.GetArgs())
		return self
	}
	mrb.DefineMethodRaw(ac, mrb.Intern("<<"), Method{Func: push, Aspec: ArgsReq(1), special: methodAryPush})
	mrb.DefineMethodV(ac, "push", push, ArgsAny())
	mrb.DefineMethodV(ac, "append", push, ArgsAny())
	mrb.DefineMethodV(ac, "pop", func(mrb *MrbState, self Value) Value {
		a := self.ary()
		if len(a.a) == 0 {
			return nilValue
		}
		v := a.a[len(a.a)-1]
		a.a = a.a[:len(a.a)-1]
		return v
	}, ArgsNone())
	mrb.DefineMethodV(ac, "shift", func(mrb *MrbState, self Value) Value {
		a := self.ary()
		if len(a.a) == 0 {
			return nilValue
		}
		v := a.a[0]
		a.a = append([]Value(nil), a.a[1:]...)
		return v
	}, ArgsNone())
	mrb.DefineMethodV(ac, "unshift", func(mrb *MrbState, self Value) Value {
		a := self.ary()
		a.a = append(append([]Value(nil), mrb.GetArgs()...), a.a...)
		return self
	}, ArgsAny())
	mrb.AliasMethod(ac, mrb.Intern("prepend"), mrb.Intern("unshift"))
	mrb.AliasMethod(ac, mrb.Intern("append"), mrb.Intern("push"))
	size := func(mrb *MrbState, self Value) Value { return IntValue(int64(len(self.ary().a))) }
	mrb.DefineMethodV(ac, "size", size, ArgsNone())
	mrb.DefineMethodV(ac, "length", size, ArgsNone())
	mrb.DefineMethodV(ac, "empty?", func(mrb *MrbState, self Value) Value { return BoolValue(len(self.ary().a) == 0) }, ArgsNone())
	mrb.DefineMethodV(ac, "[]", aryAref, ArgsArg(1, 1))
	mrb.DefineMethodV(ac, "[]=", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if len(a) != 2 || !a[0].IsInt() {
			return mrb.Raise(mrb.notImpError, "Array#[]= with a range or length is not ported yet")
		}
		i := int(a[0].Int())
		if i < 0 {
			i += len(self.ary().a)
			if i < 0 {
				return mrb.RaiseError(mrb.aryIndexTooSmall(a[0].Int(), len(self.ary().a)))
			}
		}
		mrb.arySet(self.ary(), i, a[1])
		return a[1]
	}, ArgsAny())
	mrb.DefineMethodV(ac, "first", func(mrb *MrbState, self Value) Value { return aryFirstLast(mrb, self, false) }, ArgsOpt(1))
	mrb.DefineMethodV(ac, "last", func(mrb *MrbState, self Value) Value { return aryFirstLast(mrb, self, true) }, ArgsOpt(1))
	mrb.DefineMethodV(ac, "each", func(mrb *MrbState, self Value) Value {
		blk := mrb.GetArgsBlock()
		for i := 0; i < len(self.ary().a); i++ {
			if _, ok := mrb.yieldOrRaise(blk, self.ary().a[i]); !ok {
				return nilValue
			}
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(ac, "each_with_index", func(mrb *MrbState, self Value) Value {
		blk := mrb.GetArgsBlock()
		for i := 0; i < len(self.ary().a); i++ {
			if _, ok := mrb.yieldOrRaise(blk, self.ary().a[i], IntValue(int64(i))); !ok {
				return nilValue
			}
		}
		return self
	}, ArgsNone())
	mapf := func(mrb *MrbState, self Value) Value {
		blk := mrb.GetArgsBlock()
		var out []Value
		for i := 0; i < len(self.ary().a); i++ {
			v, ok := mrb.yieldOrRaise(blk, self.ary().a[i])
			if !ok {
				return nilValue
			}
			out = append(out, v)
		}
		return mrb.aryValue(out)
	}
	mrb.DefineMethodV(ac, "map", mapf, ArgsNone())
	mrb.DefineMethodV(ac, "collect", mapf, ArgsNone())
	sel := func(keep bool) MrbFuncV {
		return func(mrb *MrbState, self Value) Value {
			blk := mrb.GetArgsBlock()
			var out []Value
			for i := 0; i < len(self.ary().a); i++ {
				e := self.ary().a[i]
				v, ok := mrb.yieldOrRaise(blk, e)
				if !ok {
					return nilValue
				}
				if v.Truthy() == keep {
					out = append(out, e)
				}
			}
			return mrb.aryValue(out)
		}
	}
	mrb.DefineMethodV(ac, "select", sel(true), ArgsNone())
	mrb.DefineMethodV(ac, "filter", sel(true), ArgsNone())
	mrb.DefineMethodV(ac, "reject", sel(false), ArgsNone())
	mrb.DefineMethodV(ac, "sum", arySum, ArgsOpt(1))
	mrb.DefineMethodV(ac, "inject", func(mrb *MrbState, self Value) Value {
		blk := mrb.GetArgsBlock()
		a := self.ary().a
		args := mrb.GetArgs()
		var acc Value
		i := 0
		if len(args) > 0 && !args[0].IsSym() {
			acc = args[0]
		} else if len(a) > 0 {
			acc = a[0]
			i = 1
		}
		var op MrbSym
		if len(args) > 0 && args[len(args)-1].IsSym() {
			op = args[len(args)-1].Sym()
		}
		for ; i < len(self.ary().a); i++ {
			e := self.ary().a[i]
			var v Value
			var err error
			if op != 0 {
				v, err = mrb.FuncallArgv(acc, op, []Value{e}, nil)
			} else {
				v, err = mrb.Yield(blk, acc, e)
			}
			if err != nil {
				return mrb.RaiseError(err)
			}
			acc = v
		}
		return acc
	}, ArgsOpt(2))
	mrb.Funcall(ac.Value(), "alias_method", SymbolValue(mrb.Intern("reduce")), SymbolValue(mrb.Intern("inject")))
	mrb.DefineMethodV(ac, "join", func(mrb *MrbState, self Value) Value {
		sep := ""
		if a := mrb.GetArgs(); len(a) > 0 && a[0].Type() == MrbTTString {
			sep = a[0].String()
		}
		var sb strings.Builder
		var seen []*RArray
		var join func(v Value) error
		first := true
		join = func(v Value) error {
			ary := v.ary()
			for _, s := range seen {
				if s == ary {
					return mrb.errorf(mrb.argumentError, "recursive array join")
				}
			}
			seen = append(seen, ary)
			defer func() { seen = seen[:len(seen)-1] }()
			for _, e := range ary.a {
				if e.Type() == MrbTTArray {
					if err := join(e); err != nil {
						return err
					}
					continue
				}
				if !first {
					sb.WriteString(sep)
				}
				first = false
				s, err := mrb.objAsString(e)
				if err != nil {
					return err
				}
				sb.Write(s)
			}
			return nil
		}
		if err := join(self); err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.StrNew(sb.String())
	}, ArgsOpt(1))
	inspect := func(mrb *MrbState, self Value) Value {
		if !mrb.inspectPush(self.basic()) {
			return mrb.StrNew("[...]")
		}
		defer mrb.inspectPop()
		var sb strings.Builder
		sb.WriteByte('[')
		for i, e := range self.ary().a {
			if i > 0 {
				sb.WriteString(", ")
			}
			s, err := mrb.Inspect(e)
			if err != nil {
				return mrb.RaiseError(err)
			}
			sb.WriteString(s)
		}
		sb.WriteByte(']')
		return mrb.StrNew(sb.String())
	}
	mrb.DefineMethodV(ac, "inspect", inspect, ArgsNone())
	mrb.DefineMethodV(ac, "to_s", inspect, ArgsNone())
	mrb.DefineMethodV(ac, "to_a", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	mrb.DefineMethodV(ac, "==", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if o.Type() != MrbTTArray {
			return falseValue
		}
		x, y := self.ary().a, o.ary().a
		if len(x) != len(y) {
			return falseValue
		}
		for i := range x {
			v, err := mrb.Funcall(x[i], "==", y[i])
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !v.Truthy() {
				return falseValue
			}
		}
		return trueValue
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "eql?", func(mrb *MrbState, self Value) Value { return BoolValue(mrb.eql(self, mrb.GetArgsFirst())) }, ArgsReq(1))
	mrb.DefineMethodV(ac, "hash", func(mrb *MrbState, self Value) Value {
		k, _ := mrb.keyOf(self)
		var h uint64 = 14695981039346656037
		for _, c := range []byte(k.s) {
			h ^= uint64(c)
			h *= 1099511628211
		}
		return IntValue(int64(h >> 2))
	}, ArgsNone())
	mrb.DefineMethodV(ac, "include?", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		for _, e := range self.ary().a {
			v, err := mrb.Funcall(e, "==", o)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if v.Truthy() {
				return trueValue
			}
		}
		return falseValue
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "+", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if o.Type() != MrbTTArray {
			return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into Array", mrb.typeNameForError(o))
		}
		return mrb.aryValue(append(append([]Value(nil), self.ary().a...), o.ary().a...))
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "reverse", func(mrb *MrbState, self Value) Value {
		a := self.ary().a
		out := make([]Value, len(a))
		for i, e := range a {
			out[len(a)-1-i] = e
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(ac, "reverse!", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.Raise(mrb.frozenError, "can't modify frozen Array")
		}
		a := self.ary().a
		for i, j := 0, len(a)-1; i < j; i, j = i+1, j-1 {
			a[i], a[j] = a[j], a[i]
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(ac, "sort", func(mrb *MrbState, self Value) Value {
		out := append([]Value(nil), self.ary().a...)
		if err := mrb.arySortSlice(out, mrb.GetArgsBlock()); err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(ac, "sort!", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.Raise(mrb.frozenError, "can't modify frozen Array")
		}
		if err := mrb.arySortSlice(self.ary().a, mrb.GetArgsBlock()); err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(ac, "dup", func(mrb *MrbState, self Value) Value { return mrb.AryNewFrom(self.ary().a) }, ArgsNone())
	mrb.DefineMethodV(ac, "concat", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.Raise(mrb.frozenError, "can't modify frozen Array")
		}
		args := mrb.GetArgs()
		if len(args) == 0 {
			return self
		}
		var add []Value
		for _, a := range args {
			v, err := mrb.convertType(a, MrbTTArray, "Array", "to_ary")
			if err != nil {
				return mrb.RaiseError(err)
			}
			add = append(add, v.ary().a...)
		}
		ary := self.ary()
		ary.a = aryCat(ary.a, add)
		return self
	}, ArgsAny())
	mrb.DefineMethodV(ac, "index", func(mrb *MrbState, self Value) Value {
		return mrb.aryIndex(self, false)
	}, ArgsOpt(1))
	mrb.DefineMethodV(ac, "rindex", func(mrb *MrbState, self Value) Value {
		return mrb.aryIndex(self, true)
	}, ArgsOpt(1))
	mrb.DefineMethodV(ac, "*", func(mrb *MrbState, self Value) Value {
		arg := mrb.GetArgsFirst()
		if arg.Type() == MrbTTString {
			v, err := mrb.Funcall(self, "join", arg)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		iv, err := mrb.convertType(arg, MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		n := iv.Int()
		if n < 0 {
			return mrb.Raise(mrb.argumentError, "negative argument")
		}
		a := self.ary().a
		if n == 0 || len(a) == 0 {
			return mrb.AryNew()
		}
		out := make([]Value, 0, int(n)*len(a))
		for i := int64(0); i < n; i++ {
			out = append(out, a...)
		}
		return mrb.aryValue(out)
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "clear", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.Raise(mrb.frozenError, "can't modify frozen Array")
		}
		self.ary().a = self.ary().a[:0]
		return self
	}, ArgsNone())
	mrb.DefineMethodV(ac, "delete_at", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.Raise(mrb.frozenError, "can't modify frozen Array")
		}
		iv, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		ary := self.ary()
		i := int(iv.Int())
		if i < 0 {
			i += len(ary.a)
		}
		if i < 0 || i >= len(ary.a) {
			return nilValue
		}
		v := ary.a[i]
		ary.a = append(ary.a[:i], ary.a[i+1:]...)
		return v
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "delete", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.Raise(mrb.frozenError, "can't modify frozen Array")
		}
		target := mrb.GetArgsFirst()
		ary := self.ary()
		deleted := nilValue
		found := false
		out := ary.a[:0]
		for _, v := range ary.a {
			eq := v.Identical(target)
			if !eq {
				res, err := mrb.Funcall(v, "==", target)
				if err != nil {
					return mrb.RaiseError(err)
				}
				eq = res.Truthy()
			}
			if eq {
				deleted = v
				found = true
				continue
			}
			out = append(out, v)
		}
		ary.a = out
		if found {
			return deleted
		}
		if blk := mrb.GetArgsBlock(); !blk.IsNil() {
			res, err := mrb.Yield(blk)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return res
		}
		return nilValue
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "__svalue", func(mrb *MrbState, self Value) Value {
		return arySvalue(self)
	}, ArgsNone())
	mrb.DefineMethodV(ac, "__svalue_eq", func(mrb *MrbState, self Value) Value {
		v := arySvalue(self)
		other := mrb.GetArgsFirst()
		if v.Identical(other) {
			return trueValue
		}
		switch v.Type() {
		case MrbTTFalse, MrbTTTrue, MrbTTSymbol:
			return falseValue
		case MrbTTInteger, MrbTTFloat:
			if other.IsInt() || other.IsFloat() {
				r, ok := mrb.numCompare(OpEQ, v, other)
				if ok {
					return r
				}
			}
		case MrbTTString:
			if other.Type() == MrbTTString {
				m, _ := mrb.FindMethod(mrb.ClassOf(v), mrb.sym.eq)
				if !m.rubyCode() {
					return BoolValue(bytes.Equal(v.str().b, other.str().b))
				}
			}
		}
		return SymbolValue(mrb.Intern("send"))
	}, ArgsReq(1))
}

func (mrb *MrbState) arySortSlice(out []Value, blk Value) error {
	var ferr error
	sort.SliceStable(out, func(i, j int) bool {
		if ferr != nil {
			return false
		}
		var r Value
		if blk.IsNil() {
			r, ferr = mrb.Funcall(out[i], "<=>", out[j])
		} else {
			r, ferr = mrb.Yield(blk, out[i], out[j])
		}
		if ferr == nil && r.IsNil() {
			ferr = mrb.errorf(mrb.argumentError, "comparison of %s with %s failed",
				mrb.ClassName(mrb.ObjClass(out[i])), mrb.inspectString(out[j]))
		}
		return r.Int() < 0
	})
	return ferr
}

func (mrb *MrbState) aryIndex(self Value, rev bool) Value {
	args := mrb.GetArgs()
	blk := mrb.GetArgsBlock()
	a := self.ary().a
	if len(args) > 0 {
		target := args[0]
		for k := 0; k < len(a); k++ {
			i := k
			if rev {
				i = len(a) - 1 - k
			}
			if a[i].Identical(target) {
				return IntValue(int64(i))
			}
			r, err := mrb.Funcall(a[i], "==", target)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if r.Truthy() {
				return IntValue(int64(i))
			}
		}
		return nilValue
	}
	if blk.IsNil() {
		return mrb.Raise(mrb.notImpError, "Enumerator is not ported yet")
	}
	for k := 0; k < len(a); k++ {
		i := k
		if rev {
			i = len(a) - 1 - k
		}
		r, err := mrb.Yield(blk, a[i])
		if err != nil {
			return mrb.RaiseError(err)
		}
		if r.Truthy() {
			return IntValue(int64(i))
		}
	}
	return nilValue
}

func arySvalue(self Value) Value {
	a := self.ary().a
	switch len(a) {
	case 0:
		return nilValue
	case 1:
		return a[0]
	default:
		return self
	}
}

// arySum is Array#sum(init = 0) { |e| ... } as MRI's rb_ary_sum: Integers
// are added exactly while the sum and the elements are Integers; from the
// first Float (or a Float init) on, Floats and Integers are added with
// Kahan-Babuska compensated summation; anything else is added with #+.
func arySum(mrb *MrbState, self Value) Value {
	v := IntValue(0)
	if a := mrb.GetArgs(); len(a) > 0 {
		v = a[0]
	}
	blk := mrb.GetArgsBlock()
	i := 0
	var pending Value // an element read but not yet added
	have := false
	next := func() (Value, bool) {
		if have {
			have = false
			return pending, true
		}
		a := self.ary().a // the block may change the Array
		if i >= len(a) {
			return nilValue, false
		}
		e := a[i]
		i++
		if !blk.IsNil() {
			r, err := mrb.Yield(blk, e)
			if err != nil {
				mrb.RaiseError(err)
				return nilValue, false
			}
			e = r
		}
		return e, true
	}
	isInt := func(x Value) bool { return x.IsInt() || x.Type() == MrbTTBigInt }
	if isInt(v) {
		for {
			e, ok := next()
			if !ok {
				if mrb.exc != nil {
					return nilValue
				}
				return v
			}
			if !isInt(e) {
				pending, have = e, true
				break
			}
			if v.IsInt() && e.IsInt() {
				if z, ok := intAddSub(OpADD, v.Int(), e.Int()); ok {
					v = IntValue(z)
					continue
				}
			}
			v = mrb.bigValue(new(big.Int).Add(toBig(v), toBig(e)))
		}
	}
	if v.IsFloat() || have && pending.IsFloat() {
		f, c := numToF(v), 0.0
		for {
			e, ok := next()
			if !ok {
				if mrb.exc != nil {
					return nilValue
				}
				return FloatValue(f + c)
			}
			var x float64
			switch e.Type() {
			case MrbTTFloat, MrbTTInteger, MrbTTBigInt:
				x = numToF(e)
			default:
				pending, have = e, true
				v = FloatValue(f) // as MRI: the compensation is dropped here
			}
			if have {
				break
			}
			switch {
			case math.IsNaN(f):
			case math.IsNaN(x):
				f = x
			case math.IsInf(x, 0):
				if math.IsInf(f, 0) && math.Signbit(x) != math.Signbit(f) {
					f = math.NaN()
				} else {
					f = x
				}
			case math.IsInf(f, 0):
			default:
				t := f + x
				if math.Abs(f) >= math.Abs(x) {
					c += (f - t) + x
				} else {
					c += (x - t) + f
				}
				f = t
			}
		}
	}
	for {
		e, ok := next()
		if !ok {
			if mrb.exc != nil {
				return nilValue
			}
			return v
		}
		r, err := mrb.FuncallArgv(v, mrb.sym.add, []Value{e}, nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		v = r
	}
}

// aryFirstLast is Array#first / #last: the element, or with a count n a new
// Array of the first (last) n elements.
func aryFirstLast(mrb *MrbState, self Value, last bool) Value {
	a := self.ary().a
	args := mrb.GetArgs()
	if len(args) == 0 {
		if last {
			return aryEntry(a, -1)
		}
		return aryEntry(a, 0)
	}
	if !args[0].IsInt() {
		return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into Integer", mrb.typeNameForError(args[0]))
	}
	n := args[0].Int()
	if n < 0 {
		return mrb.Raise(mrb.argumentError, "negative array size")
	}
	if n > int64(len(a)) {
		n = int64(len(a))
	}
	if last {
		return mrb.AryNewFrom(a[len(a)-int(n):])
	}
	return mrb.AryNewFrom(a[:n])
}

func aryAref(mrb *MrbState, self Value) Value {
	a := mrb.GetArgs()
	ary := self.ary().a
	switch {
	case len(a) == 1 && a[0].IsInt():
		return aryEntry(ary, int(a[0].Int()))
	case len(a) == 2 && a[0].IsInt():
		i, n := int(a[0].Int()), int(a[1].Int())
		if i < 0 {
			i += len(ary)
		}
		if i < 0 || i > len(ary) || n < 0 {
			return nilValue
		}
		if i+n > len(ary) {
			n = len(ary) - i
		}
		return mrb.AryNewFrom(ary[i : i+n])
	case len(a) == 1 && a[0].Type() == MrbTTRange:
		r := a[0].rng()
		i, j := int(r.beg.Int()), int(r.end.Int())
		if r.end.IsNil() {
			j = len(ary) - 1
		} else {
			if j < 0 {
				j += len(ary)
			}
			if r.excl {
				j--
			}
		}
		if i < 0 {
			i += len(ary)
		}
		if i < 0 || i > len(ary) {
			return nilValue
		}
		if j >= len(ary) {
			j = len(ary) - 1
		}
		if j < i {
			return mrb.AryNew()
		}
		return mrb.AryNewFrom(ary[i : j+1])
	}
	return mrb.Raise(mrb.typeError, "no implicit conversion into Integer")
}

func aryFlatten(mrb *MrbState, items []Value, depth int, seen map[*RArray]bool) ([]Value, bool, error) {
	if depth == 0 {
		out := make([]Value, len(items))
		copy(out, items)
		return out, false, nil
	}
	out := make([]Value, 0, len(items))
	changed := false
	for _, v := range items {
		var sub *RArray
		if v.Type() == MrbTTArray {
			sub = v.ary()
		} else if mrb.RespondTo(v, mrb.Intern("to_ary")) {
			res, err := mrb.Funcall(v, "to_ary")
			if err != nil {
				return nil, false, err
			}
			if !res.IsNil() {
				if res.Type() != MrbTTArray {
					return nil, false, mrb.errorf(mrb.typeError, "can't convert %s to Array (%s#to_ary gives %s)",
						mrb.typeNameForError(v), mrb.typeNameForError(v), mrb.typeNameForError(res))
				}
				sub = res.ary()
			}
		}
		if sub == nil {
			out = append(out, v)
			continue
		}
		if seen[sub] {
			return nil, false, mrb.errorf(mrb.argumentError, "tried to flatten recursive array")
		}
		seen[sub] = true
		nextDepth := depth
		if nextDepth > 0 {
			nextDepth--
		}
		flat, _, err := aryFlatten(mrb, sub.a, nextDepth, seen)
		delete(seen, sub)
		if err != nil {
			return nil, false, err
		}
		out = append(out, flat...)
		changed = true
	}
	return out, changed, nil
}
