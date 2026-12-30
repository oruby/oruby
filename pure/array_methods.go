// Ruby methods of Array.
// Port of: src/array.c, mrbgems/mruby-array-ext

package pure

import (
	"cmp"
	"math"
	"math/big"
	"slices"
	"sort"
	"strings"
)

func aryAllImm(xs []Value) bool {
	for _, v := range xs {
		if !v.IsInt() && !v.IsSym() {
			return false
		}
	}
	return true
}

func (mrb *MrbState) initArray() {
	ac := mrb.arrayClass
	mrb.DefineClassMethodV(ac, "try_convert", func(mrb *MrbState, _ Value) Value {
		return mrb.tryConvert(mrb.GetArgsFirst(), MrbTTArray, "Array", "to_ary")
	}, ArgsReq(1))
	mrb.DefineClassMethodV(ac, "[]", func(mrb *MrbState, self Value) Value {
		cls := self.Class()
		if cls == nil {
			cls = mrb.arrayClass
		}
		args := mrb.GetArgs()
		a := mrb.allocAryWithClass(classIDOf(cls))
		mrb.arySetCopy(a, args)
		return a.val
	}, ArgsAny())
	mrb.DefineMethodV(ac, "compact", func(mrb *MrbState, self Value) Value {
		a := self.ary().slice()
		n := 0
		for _, v := range a {
			if !v.IsNil() {
				n++
			}
		}
		if n == 0 {
			return mrb.aryValue(nil)
		}
		out := make([]Value, n)
		if n == len(a) {
			copy(out, a)
			return mrb.aryValue(out)
		}
		j := 0
		for _, v := range a {
			if !v.IsNil() {
				out[j] = v
				j++
			}
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(ac, "compact!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		a := mrb.ary(self)
		s := mrb.arySlice(a)
		n := 0
		for _, v := range s {
			if !v.IsNil() {
				s[n] = v
				n++
			}
		}
		if n == len(s) {
			return nilValue
		}
		mrb.aryTruncate(a, n)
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
		out, _, err := aryFlatten(mrb, self.ary(), depth, map[*RArray]bool{self.ary(): true})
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
		out, changed, err := aryFlatten(mrb, self.ary(), depth, map[*RArray]bool{self.ary(): true})
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !changed {
			return nilValue
		}
		mrb.arySetOwned(mrb.ary(self), out)
		return self
	}, ArgsOpt(1))
	mrb.DefineMethodV(ac, "initialize", func(mrb *MrbState, self Value) Value {
		// rb_ary_initialize: (), (array) copies, (size, fill = nil), (size) { }
		a := mrb.GetArgs()
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		if len(a) == 0 {
			mrb.aryClear(mrb.ary(self))
			return self
		}
		if len(a) == 1 && !a[0].IsInt() {
			src := a[0]
			if src.Type() != MrbTTArray {
				v, ok, err := mrb.CheckFuncall(src, mrb.Intern("to_ary"))
				if err != nil {
					return mrb.RaiseError(err)
				}
				if ok {
					src = v
				}
			}
			if src.Type() == MrbTTArray {
				mrb.arySetCopy(mrb.ary(self), mrb.arySlice(mrb.ary(src)))
				return self
			}
		}
		size := a[0]
		if !size.IsInt() {
			v, ok, err := mrb.CheckFuncall(size, mrb.Intern("to_int"))
			if err != nil {
				return mrb.RaiseError(err)
			}
			if ok {
				size = v
			}
		}
		if size.Type() == MrbTTBigInt || size.IsInt() && size.Int() > 1<<60 {
			return mrb.Raise(mrb.argumentError, "array size too big")
		}
		if !size.IsInt() {
			return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into Integer", mrb.typeNameForError(a[0]))
		}
		if size.Int() < 0 {
			return mrb.Raise(mrb.argumentError, "negative array size")
		}
		n := int(size.Int())
		fill := nilValue
		if len(a) > 1 {
			fill = a[1]
		}
		blk := mrb.iterBlock()
		if len(a) > 1 && !blk.IsNil() && !mrb.warnBlockSupersedes() {
			return nilValue
		}
		if n == 0 {
			mrb.aryClear(mrb.ary(self))
			return self
		}
		var small [aryInlineCap]Value
		var out []Value
		inline := n <= aryInlineCap
		if inline {
			out = small[:n]
		} else {
			out = make([]Value, n)
		}
		if !blk.IsNil() {
			if br, ok := mrb.newBlockRunner(blk); ok {
				if err := br.run(func() error {
					for i := range out {
						v, err := br.call1(IntValue(int64(i)))
						if err != nil {
							return err
						}
						out[i] = v
					}
					return nil
				}); err != nil {
					return mrb.RaiseError(err)
				}
			} else {
				for i := range out {
					v, err := mrb.yield1(blk, IntValue(int64(i)))
					if err != nil {
						return mrb.RaiseError(err)
					}
					out[i] = v
				}
			}
		} else {
			for i := range out {
				out[i] = fill
			}
		}
		if inline {
			mrb.arySetCopy(mrb.ary(self), out)
		} else {
			mrb.arySetOwned(mrb.ary(self), out)
		}
		return self
	}, ArgsOpt(2))
	push := func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		mrb.aryPushSlice(mrb.ary(self), mrb.GetArgs())
		return self
	}
	mrb.DefineMethodRaw(ac, mrb.Intern("<<"), Method{Func: push, Aspec: ArgsReq(1), special: methodAryPush})
	mrb.DefineMethodV(ac, "push", push, ArgsAny())
	mrb.DefineMethodV(ac, "append", push, ArgsAny())
	mrb.DefineMethodV(ac, "pop", func(mrb *MrbState, self Value) Value {
		a := mrb.ary(self)
		if a.frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		args := mrb.GetArgs()
		if len(args) == 0 {
			v, ok := mrb.aryPopVal(a)
			if !ok {
				return nilValue
			}
			return mrb.takenOut(v)
		}
		n, err := mrb.implicitInt(args[0])
		if err != nil {
			return mrb.RaiseError(err)
		}
		if n < 0 {
			return mrb.Raise(mrb.argumentError, "negative array size")
		}
		if int(n) > int(a.alen) {
			n = int64(a.alen)
		}
		split := int(a.alen) - int(n)
		out := append([]Value(nil), mrb.arySlice(a)[split:]...)
		mrb.aryTruncate(a, split)
		return mrb.AryNewFromValues(out...)
	}, ArgsOpt(1))
	mrb.DefineMethodV(ac, "shift", func(mrb *MrbState, self Value) Value {
		a := mrb.ary(self)
		if a.frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		args := mrb.GetArgs()
		if len(args) == 0 {
			if a.alen == 0 {
				return nilValue
			}
			s := mrb.arySlice(a)
			v := s[0]
			if a.bufIdx == 0 {
				copy(a.inline[:], a.inline[1:a.alen])
				a.alen--
				a.inline[a.alen] = nilValue
			} else {
				mrb.aryBufs[a.bufIdx] = s[1:]
				a.alen--
			}
			return mrb.takenOut(v)
		}
		n, err := mrb.implicitInt(args[0])
		if err != nil {
			return mrb.RaiseError(err)
		}
		if n < 0 {
			return mrb.Raise(mrb.argumentError, "negative array size")
		}
		if int(n) > int(a.alen) {
			n = int64(a.alen)
		}
		s := mrb.arySlice(a)
		out := append([]Value(nil), s[:int(n)]...)
		if a.bufIdx == 0 {
			copy(a.inline[:], a.inline[int(n):a.alen])
			rem := int(a.alen) - int(n)
			clear(a.inline[rem:a.alen])
			a.alen = uint32(rem)
		} else {
			mrb.aryBufs[a.bufIdx] = s[int(n):]
			a.alen -= uint32(n)
		}
		return mrb.AryNewFromValues(out...)
	}, ArgsOpt(1))
	mrb.DefineMethodV(ac, "unshift", func(mrb *MrbState, self Value) Value {
		a := self.ary()
		if a.frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		args := mrb.GetArgs()
		mrb.aryUnshift(a, args)
		mrb.wbSlice(&a.RBasic, args)
		return self
	}, ArgsAny())
	mrb.AliasMethod(ac, mrb.Intern("prepend"), mrb.Intern("unshift"))
	mrb.AliasMethod(ac, mrb.Intern("append"), mrb.Intern("push"))
	size := func(mrb *MrbState, self Value) Value { return IntValue(int64(len(self.ary().slice()))) }
	mrb.DefineMethodRaw(ac, mrb.Intern("size"), Method{Func: size, Aspec: ArgsNone(), special: methodArySize})
	mrb.DefineMethodRaw(ac, mrb.Intern("length"), Method{Func: size, Aspec: ArgsNone(), special: methodArySize})
	mrb.DefineMethodRaw(ac, mrb.Intern("empty?"), Method{Func: func(mrb *MrbState, self Value) Value { return BoolValue(len(self.ary().slice()) == 0) }, Aspec: ArgsNone(), special: methodAryEmptyP})
	mrb.DefineMethodRaw(ac, mrb.sym.aref, Method{Func: aryAref, Aspec: ArgsArg(1, 1), special: methodAryAref})
	mrb.DefineMethodV(ac, "[]=", aryAset, ArgsArg(2, 1))
	mrb.DefineMethodV(ac, "first", func(mrb *MrbState, self Value) Value { return aryFirstLast(mrb, self, false) }, ArgsOpt(1))
	mrb.DefineMethodV(ac, "last", func(mrb *MrbState, self Value) Value { return aryFirstLast(mrb, self, true) }, ArgsOpt(1))
	mrb.DefineMethodRaw(ac, mrb.Intern("each"), Method{Func: func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.Type() != MrbTTProc {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("each")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		ary := self.ary()
		if len(ary.slice()) == 0 {
			return self
		}
		if br, ok := mrb.newBlockRunner(blk); ok {
			if err := br.run(func() error {
				arena := len(mrb.gcArena)
				for i := 0; i < len(ary.slice()); i++ {
					if _, err := br.call1(ary.slice()[i]); err != nil {
						return err
					}
					if i&255 == 255 {
						if len(mrb.gcArena) != arena {
							mrb.gcArena = mrb.gcArena[:arena]
						}
						if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
							mrb.maybeGC()
						}
					}
				}
				if len(mrb.gcArena) != arena {
					mrb.gcArena = mrb.gcArena[:arena]
				}
				return nil
			}); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		}
		arena := len(mrb.gcArena)
		for i := 0; i < len(ary.slice()); i++ {
			if _, ok := mrb.yield1OrRaise(blk, ary.slice()[i]); !ok {
				return nilValue
			}
			if i&255 == 255 {
				if len(mrb.gcArena) != arena {
					mrb.gcArena = mrb.gcArena[:arena]
				}
				if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
					mrb.maybeGC()
				}
			}
		}
		if len(mrb.gcArena) != arena {
			mrb.gcArena = mrb.gcArena[:arena]
		}
		return self
	}, Aspec: ArgsNone(), special: methodAryEach})
	mrb.DefineMethodV(ac, "reverse_each", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.Type() != MrbTTProc {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("reverse_each")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		ary := self.ary()
		if len(ary.slice()) == 0 {
			return self
		}
		if br, ok := mrb.newBlockRunner(blk); ok {
			if err := br.run(func() error {
				arena := len(mrb.gcArena)
				for i := len(ary.slice()) - 1; i >= 0; i-- {
					if _, err := br.call1(ary.slice()[i]); err != nil {
						return err
					}
					if i&255 == 255 {
						if len(mrb.gcArena) != arena {
							mrb.gcArena = mrb.gcArena[:arena]
						}
						if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
							mrb.maybeGC()
						}
					}
				}
				if len(mrb.gcArena) != arena {
					mrb.gcArena = mrb.gcArena[:arena]
				}
				return nil
			}); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		}
		arena := len(mrb.gcArena)
		for i := len(self.ary().slice()) - 1; i >= 0; i-- {
			if _, ok := mrb.yieldOrRaise(blk, self.ary().slice()[i]); !ok {
				return nilValue
			}
			if i&255 == 255 {
				if len(mrb.gcArena) != arena {
					mrb.gcArena = mrb.gcArena[:arena]
				}
				if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
					mrb.maybeGC()
				}
			}
		}
		if len(mrb.gcArena) != arena {
			mrb.gcArena = mrb.gcArena[:arena]
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(ac, "__case_eqq", func(mrb *MrbState, self Value) Value {
		target := mrb.GetArgsFirst()
		for _, elem := range self.ary().live() {
			res, err := mrb.Funcall(elem, "===", target)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if res.Truthy() {
				return trueValue
			}
		}
		return falseValue
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "zip", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		blk := mrb.iterBlock()
		others := make([]*RArray, len(args))
		for i, a := range args {
			if a.Type() == MrbTTArray {
				others[i] = a.ary()
				continue
			}
			conv, err := mrb.zipArg(a, len(self.ary().slice()))
			if err != nil {
				return mrb.RaiseError(err)
			}
			mrb.GCProtect(conv)
			others[i] = conv.ary()
		}
		if blk.Type() == MrbTTProc {
			for i, v := range self.ary().live() {
				row := make([]Value, 1+len(others))
				row[0] = v
				for j, o := range others {
					row[1+j] = o.at(i)
				}
				if _, ok := mrb.yieldOrRaise(blk, mrb.aryValue(row)); !ok {
					return nilValue
				}
			}
			return nilValue
		}
		src := self.ary().slice() // no Ruby code runs from here on
		out := make([]Value, len(src))
		for i, v := range src {
			row := make([]Value, 1+len(others))
			row[0] = v
			for j, o := range others {
				row[1+j] = o.at(i)
			}
			out[i] = mrb.aryValue(row)
		}
		return mrb.aryValue(out)
	}, ArgsAny())
	mrb.DefineMethodV(ac, "each_with_index", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		ary := self.ary()
		if br, ok := mrb.newBlockRunner(blk); ok {
			if err := br.run(func() error {
				for i := 0; i < len(ary.slice()); i++ {
					if _, err := br.call2(ary.slice()[i], IntValue(int64(i))); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		}
		for i := 0; i < len(self.ary().slice()); i++ {
			if _, ok := mrb.yieldOrRaise(blk, self.ary().slice()[i], IntValue(int64(i))); !ok {
				return nilValue
			}
		}
		return self
	}, ArgsNone())
	mapf := func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		ary := self.ary()
		if br, ok := mrb.newBlockRunner(blk); ok {
			out := make([]Value, 0, len(ary.slice()))
			if err := br.run(func() error {
				for i := 0; i < len(ary.slice()); i++ {
					v, err := br.call1(ary.slice()[i])
					if err != nil {
						return err
					}
					out = append(out, v)
				}
				return nil
			}); err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.aryValue(out)
		}
		var out []Value
		for i := 0; i < len(self.ary().slice()); i++ {
			v, ok := mrb.yieldOrRaise(blk, self.ary().slice()[i])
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
			blk := mrb.iterBlock()
			if blk.IsNil() {
				return mrb.enumFor(self, map[bool]string{true: "select", false: "reject"}[keep])
			}
			ary := self.ary()
			if br, ok := mrb.newBlockRunner(blk); ok {
				var out []Value
				if err := br.run(func() error {
					for i := 0; i < len(ary.slice()); i++ {
						e := ary.slice()[i]
						v, err := br.call1(e)
						if err != nil {
							return err
						}
						if v.Truthy() == keep {
							out = append(out, e)
						}
					}
					return nil
				}); err != nil {
					return mrb.RaiseError(err)
				}
				return mrb.aryValue(out)
			}
			var out []Value
			for i := 0; i < len(self.ary().slice()); i++ {
				e := self.ary().slice()[i]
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
		blk := mrb.iterBlock()
		a := self.ary().slice()
		args := mrb.GetArgs()
		if len(args) == 0 && blk.IsNil() {
			return mrb.Raise(mrb.argumentError, "wrong number of arguments (given 0, expected 1..2)")
		}
		args = mrb.injectOp(args, blk)
		var acc Value
		i := 0
		if len(args) > 0 && (!args[0].IsSym() || len(args) == 2 || !blk.IsNil()) {
			acc = args[0]
		} else if len(a) > 0 {
			acc = a[0]
			i = 1
		}
		var op MrbSym
		if len(args) > 0 && args[len(args)-1].IsSym() && (len(args) == 2 || blk.IsNil()) {
			op = args[len(args)-1].Sym()
		}
		for ; i < len(self.ary().slice()); i++ {
			e := self.ary().slice()[i]
			var v Value
			var err error
			if op != 0 {
				v, err = mrb.injectSend(acc, op, e)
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
		var sepb []byte
		var sepStr *RString
		if a := mrb.GetArgs(); len(a) > 0 && !a[0].IsNil() {
			v, err := mrb.convertType(a[0], MrbTTString, "String", "to_str")
			if err != nil {
				return mrb.RaiseError(err)
			}
			mrb.GCProtect(v)
			sepStr = mrb.str(v)
			sepb = mrb.strBytes(sepStr)
		}
		if v, ok := mrb.joinStrings(self.ary().slice(), sepb, sepStr); ok {
			return v
		}
		var encFlags uint32 // the joined String's encoding, as far as known
		var encSample []byte
		sep := string(sepb)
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
			for _, e := range ary.live() {
				if e.Type() >= MrbTTObject && e.Type() != MrbTTString && e.Type() != MrbTTArray {
					// to_str, to_ary, and only then to_s (MRI's ary_join_1)
					v := mrb.tryConvert(e, MrbTTString, "String", "to_str")
					if mrb.exc == nil && v.IsNil() {
						v = mrb.tryConvert(e, MrbTTArray, "Array", "to_ary")
					}
					if mrb.exc != nil {
						return mrb.takeError()
					}
					if !v.IsNil() {
						e = v
					}
				}
				if e.Type() == MrbTTArray {
					if err := join(e); err != nil {
						return err
					}
					continue
				}
				if !first {
					if sepStr != nil {
						if err := mrb.strJoinTakeBytes(&encFlags, &encSample, sepStr.flags, sepb); err != nil {
							return err
						}
					}
					sb.WriteString(sep)
				}
				s, e2, err := mrb.objAsStringEnc(e)
				if err != nil {
					return err
				}
				if first {
					encFlags = e2
				}
				first = false
				if err := mrb.strJoinTakeBytes(&encFlags, &encSample, e2, s); err != nil {
					return err
				}
				sb.Write(s)
			}
			return nil
		}
		if err := join(self); err != nil {
			return mrb.RaiseError(err)
		}
		v := mrb.StrNew(sb.String())
		v.str().flags |= encFlags & strEncodingMask
		return v
	}, ArgsOpt(1))
	inspect := func(mrb *MrbState, self Value) Value {
		if !mrb.inspectPush(self.basic()) {
			return mrb.StrNew("[...]")
		}
		defer mrb.inspectPop()
		var sb strings.Builder
		sb.WriteByte('[')
		for i, e := range self.ary().live() {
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
	mrb.DefineMethodV(ac, "to_a", func(mrb *MrbState, self Value) Value {
		if mrb.ObjClass(self) != mrb.arrayClass {
			return mrb.AryNewFrom(self.ary().slice()) // a subclass's: a plain Array
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(ac, "to_h", func(mrb *MrbState, self Value) Value {
		h := mrb.HashNew()
		blk := mrb.iterBlock()
		for i, elem := range self.ary().live() {
			pair := elem
			if !blk.IsNil() {
				var err error
				pair, err = mrb.Yield(blk, elem)
				if err != nil {
					return mrb.RaiseError(err)
				}
			}
			pv := mrb.tryConvert(pair, MrbTTArray, "Array", "to_ary")
			if mrb.exc != nil {
				return nilValue
			}
			if pv.IsNil() {
				return mrb.Raisef(mrb.typeError, "wrong element type %s at %d (expected array)", mrb.ClassName(mrb.ObjClass(pair)), i)
			}
			pa := pv.ary().slice()
			if len(pa) != 2 {
				return mrb.Raisef(mrb.argumentError, "wrong array length at %d (expected 2, was %d)", i, len(pa))
			}
			mrb.HashSet(h, pa[0], pa[1])
		}
		return h
	}, ArgsNone())
	mrb.DefineMethodV(mrb.enumerableModule, "entries", func(mrb *MrbState, self Value) Value {
		var out []Value
		defer mrb.enumRootsMark().release()
		k := mrb.enumKeeper()
		cb := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
			args := mrb.GetArgs()
			if len(args) == 1 {
				out = append(out, k.keep(args[0]))
			} else {
				out = append(out, k.keep(mrb.AryNewFrom(args)))
			}
			return nilValue
		})
		if _, err := mrb.FuncallArgv(self, mrb.Intern("each"), mrb.GetArgs(), cb); err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.aryValue(out)
	}, ArgsAny())
	mrb.DefineMethodV(mrb.enumerableModule, "group_by", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.Type() != MrbTTProc {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("group_by")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		h := mrb.HashNew()
		rh := h.hash()
		if self.Type() == MrbTTArray && mrb.builtinEach(self, ac) {
			a := self.ary()
			if br, ok := mrb.newBlockRunner(blk); ok {
				if err := br.run(func() error {
					for i := 0; i < len(a.slice()); i++ {
						item := a.slice()[i]
						key, err := br.call1(item)
						if err != nil {
							return err
						}
						bucket, ok := rh.get(mrb, key)
						if !ok {
							if mrb.exc != nil {
								return mrb.takeError()
							}
							bucket = mrb.AryNew()
							rh.set(mrb, key, bucket)
						}
						mrb.AryPush(bucket, item)
					}
					return nil
				}); err != nil {
					return mrb.RaiseError(err)
				}
				return h
			}
		}
		cb := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
			args := mrb.GetArgs()
			var item Value
			if len(args) == 1 {
				item = args[0]
			} else {
				item = mrb.AryNewFrom(args)
			}
			key, err := mrb.enumYield(blk, args)
			if err != nil {
				return mrb.RaiseError(err)
			}
			bucket, ok := rh.get(mrb, key)
			if !ok {
				if mrb.exc != nil {
					return nilValue
				}
				bucket = mrb.AryNew()
				rh.set(mrb, key, bucket)
			}
			mrb.AryPush(bucket, item)
			return nilValue
		})
		if _, err := mrb.FuncallArgv(self, mrb.Intern("each"), nil, cb); err != nil {
			return mrb.RaiseError(err)
		}
		return h
	}, ArgsNone())
	mrb.DefineMethodV(mrb.enumerableModule, "each_with_object", func(mrb *MrbState, self Value) Value {
		memo := mrb.GetArgsFirst()
		blk := mrb.iterBlock()
		if blk.Type() != MrbTTProc {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("each_with_object")), memo)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		if self.Type() == MrbTTArray && mrb.builtinEach(self, mrb.arrayClass) {
			a := self.ary()
			var pair [2]Value
			pair[1] = memo
			for i := 0; i < len(a.slice()); i++ {
				pair[0] = a.slice()[i]
				if _, err := mrb.YieldArgv(blk, pair[:]); err != nil {
					return mrb.RaiseError(err)
				}
			}
			return memo
		}
		if self.Type() == MrbTTHash && mrb.builtinEach(self, mrb.hashClass) {
			h := self.hash()
			var pair [2]Value
			pair[1] = memo
			hents := mrb.hashEntries(h)
			for i := int(h.head); i < len(hents); i++ {
				e := hents[i]
				if e.k.IsUndef() {
					continue
				}
				pair[0] = mrb.AryNewFromValues(e.k, e.v)
				if _, err := mrb.YieldArgv(blk, pair[:]); err != nil {
					return mrb.RaiseError(err)
				}
			}
			return memo
		}
		cb := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
			args := mrb.GetArgs()
			var item Value
			if len(args) == 1 {
				item = args[0]
			} else {
				item = mrb.AryNewFrom(args)
			}
			if _, err := mrb.Yield(blk, item, memo); err != nil {
				return mrb.RaiseError(err)
			}
			return nilValue
		})
		if _, err := mrb.FuncallArgv(self, mrb.Intern("each"), nil, cb); err != nil {
			return mrb.RaiseError(err)
		}
		return memo
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "none?", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		blk := mrb.iterBlock()
		if len(args) == 0 && !blk.IsNil() {
			if br, ok := mrb.newBlockRunner(blk); ok {
				ary := self.ary()
				found := false
				if err := br.run(func() error {
					for i := 0; i < len(ary.slice()); i++ {
						r, err := br.call1(ary.slice()[i])
						if err != nil {
							return err
						}
						if r.Truthy() {
							found = true
							return nil
						}
					}
					return nil
				}); err != nil {
					return mrb.RaiseError(err)
				}
				return BoolValue(!found)
			}
		}
		for _, v := range self.ary().live() {
			var match bool
			if len(args) > 0 {
				r, err := mrb.Funcall(args[0], "===", v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				match = r.Truthy()
			} else if !blk.IsNil() {
				r, err := mrb.Yield(blk, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				match = r.Truthy()
			} else {
				match = v.Truthy()
			}
			if match {
				return falseValue
			}
		}
		return trueValue
	}, ArgsOpt(1))
	mrb.DefineMethodV(ac, "all?", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		blk := mrb.iterBlock()
		if len(args) == 0 && !blk.IsNil() {
			if br, ok := mrb.newBlockRunner(blk); ok {
				ary := self.ary()
				all := true
				if err := br.run(func() error {
					for i := 0; i < len(ary.slice()); i++ {
						r, err := br.call1(ary.slice()[i])
						if err != nil {
							return err
						}
						if !r.Truthy() {
							all = false
							return nil
						}
					}
					return nil
				}); err != nil {
					return mrb.RaiseError(err)
				}
				return BoolValue(all)
			}
		}
		for _, v := range self.ary().live() {
			var match bool
			if len(args) > 0 {
				r, err := mrb.Funcall(args[0], "===", v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				match = r.Truthy()
			} else if !blk.IsNil() {
				r, err := mrb.Yield(blk, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				match = r.Truthy()
			} else {
				match = v.Truthy()
			}
			if !match {
				return falseValue
			}
		}
		return trueValue
	}, ArgsOpt(1))
	mrb.DefineMethodV(ac, "any?", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		blk := mrb.iterBlock()
		if len(args) == 0 && !blk.IsNil() {
			if br, ok := mrb.newBlockRunner(blk); ok {
				ary := self.ary()
				found := false
				if err := br.run(func() error {
					for i := 0; i < len(ary.slice()); i++ {
						r, err := br.call1(ary.slice()[i])
						if err != nil {
							return err
						}
						if r.Truthy() {
							found = true
							return nil
						}
					}
					return nil
				}); err != nil {
					return mrb.RaiseError(err)
				}
				return BoolValue(found)
			}
		}
		for _, v := range self.ary().live() {
			var match bool
			if len(args) > 0 {
				r, err := mrb.Funcall(args[0], "===", v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				match = r.Truthy()
			} else if !blk.IsNil() {
				r, err := mrb.Yield(blk, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				match = r.Truthy()
			} else {
				match = v.Truthy()
			}
			if match {
				return trueValue
			}
		}
		return falseValue
	}, ArgsOpt(1))
	mrb.DefineMethodV(ac, "product", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		lists := make([][]Value, 1+len(args))
		for i, a := range args {
			av, err := mrb.convertType(a, MrbTTArray, "Array", "to_ary")
			if err != nil {
				return mrb.RaiseError(err)
			}
			mrb.GCProtect(av)
			lists[i+1] = av.ary().slice()
		}
		lists[0] = self.ary().slice()
		if !mrb.iterBlock().IsNil() {
			// the block may change them: each is read from a copy
			for i, l := range lists {
				lists[i] = mrb.AryNewFrom(l).ary().slice()
			}
		}
		total := 1
		for _, l := range lists {
			total *= len(l)
		}
		blk := mrb.iterBlock()
		var res []Value
		if blk.IsNil() {
			res = make([]Value, 0, total)
		}
		if total > 0 {
			idx := make([]int, len(lists))
			for {
				tuple := make([]Value, len(lists))
				for i, l := range lists {
					tuple[i] = l[idx[i]]
				}
				tv := mrb.aryValue(tuple)
				if blk.IsNil() {
					res = append(res, tv)
				} else if _, err := mrb.Yield(blk, tv); err != nil {
					return mrb.RaiseError(err)
				}
				pos := len(lists) - 1
				for pos >= 0 {
					idx[pos]++
					if idx[pos] < len(lists[pos]) {
						break
					}
					idx[pos] = 0
					pos--
				}
				if pos < 0 {
					break
				}
			}
		}
		if !blk.IsNil() {
			return self
		}
		return mrb.aryValue(res)
	}, ArgsAny())
	mrb.DefineMethodV(ac, "==", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if o.Type() != MrbTTArray {
			return mrb.eqOther(self, o, "to_ary")
		}
		if self.Identical(o) {
			return trueValue
		}
		if len(self.ary().slice()) != len(o.ary().slice()) {
			return falseValue
		}
		if mrb.eqEnter(self, o) {
			return trueValue
		}
		defer mrb.eqLeave()
		// both are read again each step: == may be Ruby code that changes them
		for i := 0; i < len(self.ary().slice()); i++ {
			x, y := self.ary().slice(), o.ary().slice()
			if len(x) != len(y) {
				return falseValue
			}
			if x[i].Identical(y[i]) {
				continue
			}
			v, err := mrb.eqValue(x[i], y[i])
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !v.Truthy() {
				return falseValue
			}
		}
		return trueValue
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "<=>", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if self.Identical(o) {
			return IntValue(0)
		}
		if o.Type() != MrbTTArray {
			if o = mrb.tryConvert(o, MrbTTArray, "Array", "to_ary"); o.IsNil() {
				return nilValue
			}
		}
		if mrb.pairEnter('c', self, o) {
			// under way already: by the lengths (recursive_cmp)
			return IntValue(int64(cmp.Compare(len(self.ary().slice()), len(o.ary().slice()))))
		}
		defer mrb.pairLeave()
		for i := 0; ; i++ {
			x, y := self.ary().slice(), o.ary().slice()
			if i >= len(x) || i >= len(y) {
				if len(x) < len(y) {
					return IntValue(-1)
				}
				if len(x) > len(y) {
					return IntValue(1)
				}
				return IntValue(0)
			}
			v, err := mrb.Funcall(x[i], "<=>", y[i])
			if err != nil {
				return mrb.RaiseError(err)
			}
			if v.IsNil() {
				return nilValue
			}
			if !v.IsInt() || v.Int() != 0 {
				return v
			}
		}
	}, ArgsReq(1))
	mrb.DefineMethodRaw(ac, mrb.sym.eqlP, Method{Func: func(mrb *MrbState, self Value) Value {
		eq, err := mrb.aryEql(self, mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return BoolValue(eq)
	}, Aspec: ArgsReq(1), special: methodAryEql})
	mrb.DefineMethodRaw(ac, mrb.sym.hash, Method{Func: func(mrb *MrbState, self Value) Value { return mrb.aryHash(self.ary()) }, Aspec: ArgsNone(), special: methodAryHash})
	mrb.DefineMethodV(ac, "include?", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if !mrb.bopRedefined {
			if o.IsInt() || o.IsSym() || o.IsNil() || o.IsTrue() || o.IsFalse() {
				for i := 0; i < len(self.ary().slice()); i++ {
					e := self.ary().slice()[i]
					if e == o {
						return trueValue
					}
					if e.IsInt() || e.IsSym() || e.IsNil() || e.IsTrue() || e.IsFalse() {
						continue
					}
					v, err := mrb.eqValue(e, o)
					if err != nil {
						return mrb.RaiseError(err)
					}
					if v.Truthy() {
						return trueValue
					}
				}
				return falseValue
			}
			strClsID := classIDOf(mrb.stringClass)
			if o.Type() == MrbTTString && o.str().classID == strClsID {
				os := o.str()
				for i := 0; i < len(self.ary().slice()); i++ {
					e := self.ary().slice()[i]
					if e == o {
						return trueValue
					}
					if e.IsInt() || e.IsSym() || e.IsNil() || e.IsTrue() || e.IsFalse() {
						continue
					}
					if e.Type() == MrbTTString && e.str().classID == strClsID {
						if strEqual(e.str(), os) {
							return trueValue
						}
						continue
					}
					v, err := mrb.eqValue(e, o)
					if err != nil {
						return mrb.RaiseError(err)
					}
					if v.Truthy() {
						return trueValue
					}
				}
				return falseValue
			}
		}
		// rb_equal: an identical element matches without a call; an element
		// whose == is BasicObject's (Symbols, nil, plain objects) needs no
		// call either, looked up once per run of one class. The length is
		// read each time round, as MRI's, for an == that changes the Array.
		var lastCls *RClass
		var lastSerial uint32
		identOnly := false
		for i := 0; i < len(self.ary().slice()); i++ {
			e := self.ary().slice()[i]
			// Floats are immediates here: two NaNs, distinct objects in MRI,
			// would be identical, so they go through Float#==
			if e.Identical(o) && e.Type() != MrbTTFloat {
				return trueValue
			}
			cls := mrb.classOfInline(e)
			if cls == nil {
				cls = mrb.ClassOf(e)
			}
			if cls != lastCls || cls.serial != lastSerial {
				lastCls, lastSerial = cls, cls.serial
				m, _ := mrb.FindMethod(cls, mrb.sym.eq)
				identOnly = m.special == methodObjEqual
			}
			if identOnly {
				continue
			}
			v, err := mrb.eqValue(e, o)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if v.Truthy() {
				return trueValue
			}
		}
		return falseValue
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "filter_map", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.IsNil() {
			return mrb.enumFor(self, "filter_map")
		}
		ary := self.ary()
		if br, ok := mrb.newBlockRunner(blk); ok {
			var out []Value
			if err := br.run(func() error {
				for i := 0; i < len(ary.slice()); i++ {
					r, err := br.call1(ary.slice()[i])
					if err != nil {
						return err
					}
					if r.Truthy() {
						out = append(out, r)
					}
				}
				return nil
			}); err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.aryValue(out)
		}
		var out []Value
		for _, v := range self.ary().live() {
			r, err := mrb.Yield(blk, v)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if r.Truthy() {
				out = append(out, r)
			}
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(mrb.enumerableModule, "filter_map", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.IsNil() {
			return mrb.enumFor(self, "filter_map")
		}
		var out []Value
		defer mrb.enumRootsMark().release()
		k := mrb.enumKeeper()
		cb := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
			r, err := mrb.Yield(blk, mrb.GetArgs()...)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if r.Truthy() {
				out = append(out, k.keep(r))
			}
			return nilValue
		})
		if _, err := mrb.FuncallArgv(self, mrb.Intern("each"), nil, cb); err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	flatAppend := func(mrb *MrbState, out *[]Value, r Value) error {
		if r.Type() == MrbTTArray {
			*out = append(*out, r.ary().slice()...)
			return nil
		}
		if av, ok, err := mrb.CheckFuncall(r, mrb.Intern("to_ary")); ok || err != nil {
			if err != nil {
				return err
			}
			if !av.IsNil() && av.Type() == MrbTTArray {
				*out = append(*out, av.ary().slice()...)
				return nil
			}
		}
		*out = append(*out, r)
		return nil
	}
	mrb.DefineMethodV(ac, "flat_map", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.IsNil() {
			return mrb.enumFor(self, "flat_map")
		}
		var out []Value
		for _, v := range self.ary().live() {
			r, err := mrb.Yield(blk, v)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if err := flatAppend(mrb, &out, r); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.AliasMethod(ac, mrb.Intern("collect_concat"), mrb.Intern("flat_map"))
	mrb.DefineMethodV(mrb.enumerableModule, "flat_map", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.IsNil() {
			return mrb.enumFor(self, "flat_map")
		}
		var out []Value
		defer mrb.enumRootsMark().release()
		k := mrb.enumKeeper()
		cb := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
			r, err := mrb.Yield(blk, mrb.GetArgs()...)
			if err != nil {
				return mrb.RaiseError(err)
			}
			// r roots what flatAppend copies out of it
			if err := flatAppend(mrb, &out, k.keep(r)); err != nil {
				return mrb.RaiseError(err)
			}
			return nilValue
		})
		if _, err := mrb.FuncallArgv(self, mrb.Intern("each"), nil, cb); err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.AliasMethod(mrb.enumerableModule, mrb.Intern("collect_concat"), mrb.Intern("flat_map"))
	mrb.DefineMethodV(mrb.enumerableModule, "to_h", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		h := mrb.HashNew()
		cb := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
			args := mrb.GetArgs()
			var item Value
			if len(args) == 1 {
				item = args[0]
			} else {
				item = mrb.AryNewFrom(args)
			}
			pair := item
			if !blk.IsNil() {
				var err error
				pair, err = mrb.Yield(blk, args...)
				if err != nil {
					return mrb.RaiseError(err)
				}
			}
			pv, err := mrb.convertType(pair, MrbTTArray, "Array", "to_ary")
			if err != nil {
				return mrb.Raisef(mrb.typeError, "wrong element type %s (expected array)", mrb.ClassName(mrb.ObjClass(pair)))
			}
			pa := pv.ary().slice()
			if len(pa) != 2 {
				return mrb.Raisef(mrb.argumentError, "element has wrong array length (expected 2, was %d)", len(pa))
			}
			mrb.HashSet(h, pa[0], pa[1])
			return nilValue
		})
		if _, err := mrb.FuncallArgv(self, mrb.Intern("each"), nil, cb); err != nil {
			return mrb.RaiseError(err)
		}
		return h
	}, ArgsNone())
	mrb.DefineMethodV(mrb.enumerableModule, "reverse_each", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.Type() != MrbTTProc {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("reverse_each")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		defer mrb.enumRootsMark().release()
		elems, k := []Value{}, mrb.enumKeeper()
		if err := mrb.enumEachFast(self, nilValue, func(ea []Value) (bool, error) {
			elems = append(elems, k.keep(mrb.enumSvalue(ea)))
			return true, nil
		}); err != nil {
			return mrb.RaiseError(err)
		}
		for i := len(elems) - 1; i >= 0; i-- {
			if _, ok := mrb.yieldOrRaise(blk, elems[i]); !ok {
				return nilValue
			}
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(mrb.enumerableModule, "first", func(mrb *MrbState, self Value) Value {
		// by #each, not #to_a: that may be the class's own (CSV::Table), and
		// the walk ends where it has enough
		n, one := int64(1), true
		if args := mrb.GetArgs(); len(args) > 0 {
			v, err := mrb.convertType(args[0], MrbTTInteger, "Integer", "to_int")
			if err != nil {
				return mrb.RaiseError(err)
			}
			if n, one = v.Int(), false; n < 0 {
				return mrb.Raise(mrb.argumentError, "attempt to take negative size")
			}
		}
		defer mrb.enumRootsMark().release()
		res, k := []Value{}, mrb.enumKeeper()
		if n > 0 {
			if err := mrb.enumEachFast(self, nilValue, func(ea []Value) (bool, error) {
				res = append(res, k.keep(mrb.enumSvalue(ea)))
				return int64(len(res)) < n, nil
			}); err != nil {
				return mrb.RaiseError(err)
			}
		}
		switch {
		case !one:
			return mrb.aryValue(res)
		case len(res) > 0:
			return res[0]
		}
		return nilValue
	}, ArgsOpt(1))
	mrb.DefineMethodV(mrb.enumerableModule, "one?", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		blk := mrb.iterBlock()
		count := 0
		if err := mrb.enumEachFast(self, blk, func(ea []Value) (bool, error) {
			var item Value
			if len(ea) == 1 {
				item = ea[0]
			} else {
				item = mrb.AryNewFrom(ea)
			}
			var match bool
			if len(args) > 0 {
				r, err := mrb.Funcall(args[0], "===", item)
				if err != nil {
					return false, err
				}
				match = r.Truthy()
			} else if blk.Type() == MrbTTProc {
				r, err := mrb.Yield(blk, ea...)
				if err != nil {
					return false, err
				}
				match = r.Truthy()
			} else {
				match = item.Truthy()
			}
			if match {
				count++
			}
			return count < 2, nil // a second one settles it: each may be endless
		}); err != nil {
			return mrb.RaiseError(err)
		}
		return BoolValue(count == 1)
	}, ArgsOpt(1))
	mrb.DefineMethodV(mrb.enumerableModule, "count", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		blk := mrb.iterBlock()
		if len(args) == 0 && blk.Type() != MrbTTProc && self.Type() == MrbTTArray {
			return IntValue(int64(len(self.ary().slice())))
		}
		if len(args) == 0 && blk.Type() != MrbTTProc && self.Type() == MrbTTRange {
			// Port of: range.c (range_count)
			switch r := self.rng(); {
			case r.beg.IsNil() || r.end.IsNil():
				return FloatValue(math.Inf(1))
			case r.beg.IsInteger() && (r.end.IsInteger() || r.end.IsFloat() || mrb.ObjIsKindOf(r.end, mrb.numericClass)):
				return rangeSize(mrb, self)
			}
		}
		if len(args) == 0 && blk.Type() == MrbTTProc && self.Type() == MrbTTArray && mrb.ClassOf(self) == mrb.arrayClass {
			ary := self.ary()
			if br, ok := mrb.newBlockRunner(blk); ok {
				var n int64
				if err := br.run(func() error {
					for i := 0; i < len(ary.slice()); i++ {
						r, err := br.call1(ary.slice()[i])
						if err != nil {
							return err
						}
						if r.Truthy() {
							n++
						}
					}
					return nil
				}); err != nil {
					return mrb.RaiseError(err)
				}
				return IntValue(n)
			}
		}
		var n int64
		cb := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
			ea := mrb.GetArgs()
			var item Value
			if len(ea) == 1 {
				item = ea[0]
			} else {
				item = mrb.AryNewFrom(ea)
			}
			if len(args) > 0 {
				eq, err := mrb.eqValue(item, args[0])
				if err != nil {
					return mrb.RaiseError(err)
				}
				if eq.Truthy() {
					n++
				}
			} else if blk.Type() == MrbTTProc {
				r, err := mrb.Yield(blk, ea...)
				if err != nil {
					return mrb.RaiseError(err)
				}
				if r.Truthy() {
					n++
				}
			} else {
				n++
			}
			return nilValue
		})
		if _, err := mrb.FuncallArgv(self, mrb.Intern("each"), nil, cb); err != nil {
			return mrb.RaiseError(err)
		}
		return IntValue(n)
	}, ArgsOpt(1))
	mrb.DefineMethodV(mrb.enumerableModule, "sort_by", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.Type() != MrbTTProc {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("sort_by")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		type pair struct {
			key  Value
			item Value
		}
		var pairs []pair
		defer mrb.enumRootsMark().release()
		keep := mrb.enumKeeper()
		cb := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
			ea := mrb.GetArgs()
			var item Value
			if len(ea) == 1 {
				item = ea[0]
			} else {
				item = mrb.aryValue(append([]Value(nil), ea...))
			}
			k, err := mrb.enumYield(blk, ea)
			if err != nil {
				return mrb.RaiseError(err)
			}
			pairs = append(pairs, pair{key: keep.keep(k), item: keep.keep(item)})
			return nilValue
		})
		if _, err := mrb.FuncallArgv(self, mrb.Intern("each"), nil, cb); err != nil {
			return mrb.RaiseError(err)
		}
		keys := make([]Value, len(pairs))
		items := make([]Value, len(pairs))
		for i := range pairs {
			keys[i], items[i] = pairs[i].key, pairs[i].item
		}
		out, err := mrb.sortByKeys(keys, items)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	// Array#sort_by in Go: without it mruby-enum-ext's Ruby Array#sort_by
	// (mrbgems.mrb) wins over Enumerable#sort_by above, and it sorts
	// [key, index] pairs with Array#<=>, a <=> send per comparison.
	mrb.DefineMethodV(ac, "sort_by", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.Type() != MrbTTProc {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("sort_by")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		if !mrb.builtinEach(self, ac) {
			// a subclass with its own #each: Enumerable's
			m, _ := mrb.FindMethod(mrb.enumerableModule, mrb.Intern("sort_by"))
			return m.Func(mrb, self)
		}
		a := self.ary()
		keys := make([]Value, 0, len(a.slice()))
		items := make([]Value, 0, len(a.slice()))
		// a.a is read again each time: the block may change the array
		if br, ok := mrb.newBlockRunner(blk); ok {
			if err := br.run(func() error {
				for i := 0; i < len(a.slice()); i++ {
					e := a.slice()[i]
					k, err := br.call1(e)
					if err != nil {
						return err
					}
					keys = append(keys, k)
					items = append(items, e)
				}
				return nil
			}); err != nil {
				return mrb.RaiseError(err)
			}
		} else {
			for i := 0; i < len(a.slice()); i++ {
				e := a.slice()[i]
				k, err := mrb.Yield(blk, e)
				if err != nil {
					return mrb.RaiseError(err)
				}
				keys = append(keys, k)
				items = append(items, e)
			}
		}
		out, err := mrb.sortByKeys(keys, items)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(ac, "sort_by!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		blk := mrb.iterBlock()
		if blk.Type() != MrbTTProc {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("sort_by!")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		res, err := mrb.FuncallArgv(self, mrb.Intern("sort_by"), nil, blk.proc())
		if err != nil {
			return mrb.RaiseError(err)
		}
		// copied: res's buffer is reused once res is garbage
		mrb.arySetCopy(mrb.ary(self), mrb.arySlice(mrb.ary(res)))
		return self
	}, ArgsNone())
	mrb.DefineMethodV(ac, "replace", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		o, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTArray, "Array", "to_ary")
		if err != nil {
			return mrb.RaiseError(err)
		}
		mrb.arySetCopy(mrb.ary(self), mrb.arySlice(mrb.ary(o)))
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "+", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if o.Type() != MrbTTArray {
			// an object with to_ary (an ActiveRecord relation) as MRI's rb_ary_plus
			v, err := mrb.convertType(o, MrbTTArray, "Array", "to_ary")
			if err != nil {
				return mrb.RaiseError(err)
			}
			o = v
		}
		x, y := self.ary().slice(), o.ary().slice()
		v := mrb.AryNewCapa(len(x) + len(y))
		r := mrb.ary(v)
		mrb.aryPushSlice(r, x)
		mrb.aryPushSlice(r, y)
		return v
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "|", func(mrb *MrbState, self Value) Value {
		ov, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTArray, "Array", "to_ary")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if x, y := self.ary().slice(), ov.ary().slice(); mrb.arySmallPlain(x, y) {
			return mrb.arySmallUnion(x, y)
		} else if len(x)+len(y) <= arySmallLen {
			return mrb.arySetOpEql(self.ary(), ov.ary(), '|')
		} else if !mrb.bopRedefined && aryAllImm(x) && aryAllImm(y) {
			seen := make(map[Value]struct{}, len(x)+len(y))
			out := make([]Value, 0, len(x)+len(y))
			for _, v := range x {
				if _, ok := seen[v]; !ok {
					seen[v] = struct{}{}
					out = append(out, v)
				}
			}
			for _, v := range y {
				if _, ok := seen[v]; !ok {
					seen[v] = struct{}{}
					out = append(out, v)
				}
			}
			return mrb.aryValue(out)
		}
		seen := mrb.HashNew().hash()
		var out []Value
		for _, a := range [2]*RArray{self.ary(), ov.ary()} {
			for _, v := range a.live() {
				if seen.add(mrb, v) {
					out = append(out, v)
				} else if mrb.exc != nil {
					return nilValue
				}
			}
		}
		return mrb.aryValue(out)
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "&", func(mrb *MrbState, self Value) Value {
		ov, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTArray, "Array", "to_ary")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if x, y := self.ary().slice(), ov.ary().slice(); mrb.arySmallPlain(x, y) {
			return mrb.arySmallAnd(x, y)
		} else if len(x) <= arySmallLen && len(y) <= arySmallLen {
			return mrb.arySetOpEql(self.ary(), ov.ary(), '&')
		} else if !mrb.bopRedefined && aryAllImm(x) && aryAllImm(y) {
			other := make(map[Value]struct{}, len(y))
			for _, v := range y {
				other[v] = struct{}{}
			}
			seen := make(map[Value]struct{}, min(len(x), len(y)))
			var out []Value
			for _, v := range x {
				if _, ok := other[v]; ok {
					if _, dup := seen[v]; !dup {
						seen[v] = struct{}{}
						out = append(out, v)
					}
				}
			}
			return mrb.aryValue(out)
		}
		other := mrb.HashNew().hash()
		for _, v := range ov.ary().live() {
			other.set(mrb, v, TrueValue())
			if mrb.exc != nil {
				return nilValue
			}
		}
		seen := mrb.HashNew().hash()
		var out []Value
		for _, v := range self.ary().live() {
			_, ok := other.get(mrb, v)
			if mrb.exc != nil {
				return nilValue
			}
			if ok {
				if seen.add(mrb, v) {
					out = append(out, v)
				} else if mrb.exc != nil {
					return nilValue
				}
			}
		}
		return mrb.aryValue(out)
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "-", func(mrb *MrbState, self Value) Value {
		ov, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTArray, "Array", "to_ary")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if x, y := self.ary().slice(), ov.ary().slice(); mrb.arySmallPlain(x, y) {
			return mrb.arySmallDiff(x, y)
		} else if len(x) <= arySmallLen || len(y) <= arySmallLen {
			return mrb.arySetOpEql(self.ary(), ov.ary(), '-')
		}
		excl := mrb.HashNew().hash()
		for _, v := range ov.ary().live() {
			excl.set(mrb, v, TrueValue())
			if mrb.exc != nil {
				return nilValue
			}
		}
		var out []Value
		for _, v := range self.ary().live() {
			_, ok := excl.get(mrb, v)
			if mrb.exc != nil {
				return nilValue
			}
			if !ok {
				out = append(out, v)
			}
		}
		return mrb.aryValue(out)
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "intersect?", func(mrb *MrbState, self Value) Value {
		ov, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTArray, "Array", "to_ary")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if x, y := self.ary().slice(), ov.ary().slice(); len(x) <= arySmallLen && len(y) <= arySmallLen {
			for _, v := range self.ary().live() {
				if ok, err := mrb.aryHasEql(ov.ary(), v); err != nil {
					return mrb.RaiseError(err)
				} else if ok {
					return trueValue
				}
			}
			return falseValue
		}
		other := mrb.HashNew().hash()
		for _, v := range ov.ary().live() {
			other.set(mrb, v, TrueValue())
			if mrb.exc != nil {
				return nilValue
			}
		}
		for _, v := range self.ary().live() {
			if _, ok := other.get(mrb, v); ok {
				return trueValue
			} else if mrb.exc != nil {
				return nilValue
			}
		}
		return falseValue
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "reverse", func(mrb *MrbState, self Value) Value {
		a := self.ary().slice()
		out := make([]Value, len(a))
		for i, e := range a {
			out[len(a)-1-i] = e
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(ac, "reverse!", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		a := self.ary().slice()
		for i, j := 0, len(a)-1; i < j; i, j = i+1, j-1 {
			a[i], a[j] = a[j], a[i]
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(ac, "sort", func(mrb *MrbState, self Value) Value {
		out := append([]Value(nil), self.ary().slice()...)
		if err := mrb.arySortSlice(out, mrb.iterBlock()); err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(ac, "sort!", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		a, blk := self.ary(), mrb.iterBlock()
		if blk.IsNil() && mrb.sortTyped(a.slice()) {
			return self
		}
		// <=> and the block may change self: a copy is sorted (in an Array
		// of its own, which keeps the elements alive) and then put in
		tmp := mrb.AryNewFrom(a.slice())
		if err := mrb.arySortSlice(tmp.ary().slice(), blk); err != nil {
			return mrb.RaiseError(err)
		}
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		mrb.arySetCopy(a, tmp.ary().slice())
		return self
	}, ArgsNone())
	mrb.DefineMethodV(ac, "dup", func(mrb *MrbState, self Value) Value {
		if b := self.basic(); b.classID != classIDOf(mrb.arrayClass) || b.hasGenericIV {
			return objDup(mrb, self) // a subclass's or one with ivars: Kernel#dup
		}
		return mrb.AryNewFrom(self.ary().slice())
	}, ArgsNone())
	mrb.DefineMethodV(ac, "concat", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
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
			add = append(add, v.ary().slice()...)
		}
		mrb.aryPushSlice(mrb.ary(self), add)
		return self
	}, ArgsAny())
	for _, name := range []string{"index", "find_index"} {
		mrb.DefineMethodV(ac, name, func(mrb *MrbState, self Value) Value {
			return mrb.aryIndex(self, name)
		}, ArgsOpt(1)|ArgsKey(1, false))
	}
	mrb.DefineMethodV(ac, "rindex", func(mrb *MrbState, self Value) Value {
		return mrb.aryIndex(self, "rindex")
	}, ArgsOpt(1)|ArgsKey(1, false))
	mrb.DefineMethodV(ac, "*", func(mrb *MrbState, self Value) Value {
		arg := mrb.GetArgsFirst()
		if arg.Type() == MrbTTString || arg.Type() >= MrbTTObject && mrb.RespondTo(arg, mrb.Intern("to_str")) {
			v, err := mrb.Funcall(self, "join", arg)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		n, err := mrb.implicitInt(arg)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if n < 0 {
			return mrb.Raise(mrb.argumentError, "negative argument")
		}
		a := self.ary().slice()
		if len(a) > 0 && n > (1<<60)/int64(len(a)) {
			return mrb.Raise(mrb.argumentError, "argument too big")
		}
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
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		mrb.aryClear(mrb.ary(self))
		return self
	}, ArgsNone())
	mrb.DefineMethodV(ac, "delete_at", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		iv, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		ary := mrb.ary(self)
		i := int(iv.Int())
		if i < 0 {
			i += int(ary.alen)
		}
		if i < 0 || i >= int(ary.alen) {
			return nilValue
		}
		s := mrb.arySlice(ary)
		v := s[i]
		copy(s[i:], s[i+1:])
		mrb.aryTruncate(ary, len(s)-1)
		return mrb.takenOut(v)
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "delete", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		target := mrb.GetArgsFirst()
		ary := mrb.ary(self)
		deleted := nilValue
		found := false
		n := 0
		for i, v := range ary.live() {
			eq := v.Identical(target)
			if !eq {
				res, err := mrb.eqValue(v, target)
				if err != nil {
					return mrb.RaiseError(err)
				}
				eq = res.Truthy()
			}
			if eq {
				// the compaction below overwrites its slot while == of the
				// later elements runs Ruby code: keep it alive for the
				// return (ActiveRecord's merge_target_lists returns it)
				mrb.GCProtect(v)
				deleted = v
				found = true
				continue
			}
			if n != i {
				if err := mrb.aryStoreBack(ary, n, v); err != nil {
					return mrb.RaiseError(err)
				}
			}
			n++
		}
		mrb.aryTruncate(ary, n)
		if found {
			return deleted
		}
		if blk := mrb.iterBlock(); !blk.IsNil() {
			res, err := mrb.Yield(blk, target)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return res
		}
		return nilValue
	}, ArgsReq(1))
	aryFilterInPlace := func(keep bool, returnNilIfUnchanged bool) func(*MrbState, Value) Value {
		return func(mrb *MrbState, self Value) Value {
			if err := mrb.CheckFrozen(self); err != nil {
				return mrb.RaiseError(err)
			}
			blk := mrb.iterBlock()
			if blk.IsNil() {
				return mrb.enumFor(self, map[[2]bool]string{{true, true}: "select!", {true, false}: "keep_if",
					{false, true}: "reject!", {false, false}: "delete_if"}[[2]bool{keep, returnNilIfUnchanged}])
			}
			ary := mrb.ary(self)
			// select_bang_i / select_bang_ensure: i elements were looked at,
			// n of them stay, and so do those that were not looked at
			i, n := 0, 0
			finish := func() {
				if s := mrb.arySlice(ary); n < i {
					tail := 0
					if i < len(s) {
						tail = copy(s[n:], s[i:])
					}
					mrb.aryTruncate(ary, n+tail)
				}
			}
			for ; i < int(ary.alen); i++ {
				v := mrb.arySlice(ary)[i]
				r, err := mrb.Yield(blk, v)
				if err != nil {
					finish()
					return mrb.RaiseError(err)
				}
				if r.Truthy() == keep {
					if n != i {
						if err := mrb.aryStoreBack(ary, n, v); err != nil {
							finish()
							return mrb.RaiseError(err)
						}
					}
					n++
				}
			}
			changed := n != i
			finish()
			if returnNilIfUnchanged && !changed {
				return nilValue
			}
			return self
		}
	}
	mrb.DefineMethodV(ac, "reject!", aryFilterInPlace(false, true), ArgsNone())
	mrb.DefineMethodV(ac, "delete_if", aryFilterInPlace(false, false), ArgsNone())
	mrb.DefineMethodV(ac, "select!", aryFilterInPlace(true, true), ArgsNone())
	mrb.DefineMethodV(ac, "keep_if", aryFilterInPlace(true, false), ArgsNone())
	aryUniq := func(mrb *MrbState, a *RArray, blk Value) ([]Value, error) {
		items := a.slice()
		if blk.IsNil() && len(items) <= 1 {
			return append([]Value(nil), items...), nil
		}
		if blk.IsNil() && !mrb.bopRedefined && aryAllImm(items) {
			seen := make(map[Value]struct{}, len(items))
			out := make([]Value, 0, len(items))
			for _, v := range items {
				if _, ok := seen[v]; !ok {
					seen[v] = struct{}{}
					out = append(out, v)
				}
			}
			return out, nil
		}
		seen := mrb.HashNew().hash()
		out := make([]Value, 0, len(items))
		for _, v := range a.live() {
			key := v
			if !blk.IsNil() {
				var err error
				key, err = mrb.Yield(blk, v)
				if err != nil {
					return nil, err
				}
			}
			if seen.add(mrb, key) {
				out = append(out, v)
			} else if err := mrb.takeError(); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	mrb.DefineMethodV(ac, "uniq", func(mrb *MrbState, self Value) Value {
		out, err := aryUniq(mrb, self.ary(), mrb.iterBlock())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(ac, "uniq!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		out, err := aryUniq(mrb, self.ary(), mrb.iterBlock())
		if err != nil {
			return mrb.RaiseError(err)
		}
		if len(out) == mrb.ary(self).len() { // the block may have changed self
			return nilValue
		}
		mrb.arySetOwned(mrb.ary(self), out)
		return self
	}, ArgsNone())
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
					return BoolValue(strEqual(v.str(), other.str()))
				}
			}
		}
		return SymbolValue(mrb.Intern("send"))
	}, ArgsReq(1))
}

// aryStoreBack is a[i] = v in a loop that compacts a while it runs Ruby code:
// that code may have frozen or shortened a.
func (mrb *MrbState) aryStoreBack(a *RArray, i int, v Value) error {
	if a.frozen {
		return mrb.frozenErr(a.val)
	}
	mrb.arySet(a, i, v)
	return nil
}

func (mrb *MrbState) arySortSlice(out []Value, blk Value) error {
	if blk.IsNil() && mrb.sortTyped(out) {
		return nil
	}
	var ferr error
	if blk.IsNil() && len(out) > 1 {
		if cr, ok := mrb.newCmpRunner(out[0]); ok {
			err := cr.run(func() error {
				slices.SortStableFunc(out, func(a, b Value) int {
					if ferr != nil {
						return 0
					}
					r, e := cr.cmp(a, b)
					if e != nil {
						ferr = e
						return 0
					}
					if r.IsNil() {
						ferr = mrb.enumCmpFailed(b, a) // b comes first: MRI names it first
						return 0
					}
					if r.IsInt() {
						n := r.Int()
						if n < 0 {
							return -1
						}
						if n > 0 {
							return 1
						}
						return 0
					}
					if lt, e := mrb.enumSign(r, OpLT); e != nil {
						ferr = e
						return 0
					} else if lt {
						return -1
					}
					if gt, e := mrb.enumSign(r, OpGT); e != nil {
						ferr = e
						return 0
					} else if gt {
						return 1
					}
					return 0
				})
				return ferr
			})
			return err
		}
	}
	if !blk.IsNil() {
		if br, ok := mrb.newBlockRunner(blk); ok {
			err := br.run(func() error {
				slices.SortStableFunc(out, func(a, b Value) int {
					if ferr != nil {
						return 0
					}
					r, e := br.call2(a, b)
					if e != nil {
						ferr = e
						return 0
					}
					if r.IsNil() {
						ferr = mrb.enumCmpFailed(b, a) // b comes first: MRI names it first
						return 0
					}
					if r.IsInt() {
						n := r.Int()
						if n < 0 {
							return -1
						}
						if n > 0 {
							return 1
						}
						return 0
					}
					return int(r.Int())
				})
				return ferr
			})
			return err
		}
	}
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
			// j is the one before i in the insertion steps: MRI names it first
			ferr = mrb.enumCmpFailed(out[j], out[i])
		}
		return r.Int() < 0
	})
	return ferr
}

// aryIndex is index, find_index and rindex (name), with offset: where the
// search starts.
func (mrb *MrbState) aryIndex(self Value, name string) Value {
	rev := name == "rindex"
	args := mrb.positionalArgs()
	blk := mrb.iterBlock()
	a := self.ary()
	from, kw := 0, mrb.KeywordArgsValue()
	if len(args) > 0 && !blk.IsNil() {
		up := mrb.HashNew()
		mrb.HashSet(up, SymbolValue(mrb.Intern("uplevel")), IntValue(0))
		if _, err := mrb.FuncallArgvKw(mrb.kernelModule.Value(), mrb.Intern("warn"), []Value{mrb.StrNew("given block not used")}, up, nil); err != nil {
			return mrb.RaiseError(err)
		}
	}
	if kwPassed(kw) {
		bad, offset := undefValue, undefValue
		kw.hash().each(func(k, v Value) bool {
			if k.IsSym() && mrb.Name(k.Sym()) == "offset" {
				offset = v
			} else if bad.IsUndef() {
				bad = k
			}
			return true
		})
		if !bad.IsUndef() {
			return mrb.Raisef(mrb.argumentError, "unknown keyword: %s", mrb.inspectString(bad))
		}
		if !offset.IsUndef() && (len(args) > 0 || !blk.IsNil()) {
			if offset.IsNil() {
				return mrb.Raise(mrb.typeError, "no implicit conversion of nil into Integer")
			}
			n, err := mrb.implicitInt(offset)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if n < 0 {
				if n += int64(a.len()); n < 0 {
					return nilValue
				}
			}
			from = int(min(n, int64(a.len())))
			if rev { // steps from the end
				from = max(a.len()-1-from, 0)
			}
		}
	}
	// at is the element k steps from the start (from the end for rindex),
	// read again each time: == or the block may change the Array
	n := a.len()
	at := func(k int) (int, Value, bool) {
		k += from
		if !rev {
			if k >= a.len() {
				return 0, nilValue, false
			}
			return k, a.slice()[k], true
		}
		i := n - 1 - k
		if i >= a.len() {
			i = a.len() - 1
			n = i + 1 + k
		}
		if i < 0 {
			return 0, nilValue, false
		}
		return i, a.slice()[i], true
	}
	if len(args) > 0 {
		target := args[0]
		// elements that compare without Ruby code are looked at in place; the
		// first one that needs a call sends the search to the loop below
		strID := classIDOf(mrb.stringClass)
		imm := target.IsInt() || target.IsSym() || target.IsNil() || target.IsTrue() || target.IsFalse()
		if str := target.Type() == MrbTTString && target.str().classID == strID; !mrb.bopRedefined && (imm || str) {
			var ts *RString
			if str {
				ts = target.str()
			}
			s, plain := a.slice(), true
			for k := from; k < len(s) && plain; k++ {
				i := k
				if rev {
					i = len(s) - 1 - k
				}
				e := s[i]
				switch {
				case e == target:
					return IntValue(int64(i))
				case e.IsInt() || e.IsSym() || e.IsNil() || e.IsTrue() || e.IsFalse():
				case str && e.Type() == MrbTTString && e.str().classID == strID:
					if strEqual(e.str(), ts) {
						return IntValue(int64(i))
					}
				default:
					plain = false
				}
			}
			if plain {
				return nilValue
			}
		}
		for k := 0; ; k++ {
			i, e, ok := at(k)
			if !ok {
				break
			}
			if e.Identical(target) {
				return IntValue(int64(i))
			}
			r, err := mrb.eqValue(e, target)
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
		v, err := mrb.FuncallArgvKw(self, mrb.Intern("to_enum"), []Value{SymbolValue(mrb.Intern(name))}, kw, nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	if br, ok := mrb.newBlockRunner(blk); ok {
		res := nilValue
		if err := br.run(func() error {
			for k := 0; ; k++ {
				i, e, ok := at(k)
				if !ok {
					break
				}
				r, err := br.call1(e)
				if err != nil {
					return err
				}
				if r.Truthy() {
					res = IntValue(int64(i))
					return nil
				}
			}
			return nil
		}); err != nil {
			return mrb.RaiseError(err)
		}
		return res
	}
	for k := 0; ; k++ {
		i, e, ok := at(k)
		if !ok {
			break
		}
		r, err := mrb.Yield(blk, e)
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
	a := self.ary().slice()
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
	blk := mrb.iterBlock()
	i := 0
	var pending Value // an element read but not yet added
	have := false
	if blk.IsNil() && v.IsInt() && !mrb.bopRedefined {
		els := self.ary().slice()
		sum := v.Int()
		for ; i < len(els); i++ {
			e := els[i]
			if !e.IsInt() {
				break
			}
			z := sum + e.Int()
			if !fitsFixnum(z) {
				break
			}
			sum = z
		}
		if i == len(els) {
			return IntValue(sum)
		}
		v = IntValue(sum)
		pending, have = els[i], true
		i++
	}
	next := func() (Value, bool) {
		if have {
			have = false
			return pending, true
		}
		a := self.ary().slice() // the block may change the Array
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
			case MrbTTRational:
				x = mrb.ratFloat(e)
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
	a := self.ary().slice()
	args := mrb.GetArgs()
	if len(args) == 0 {
		if last {
			return aryEntry(a, -1)
		}
		return aryEntry(a, 0)
	}
	n, err := mrb.implicitInt(args[0])
	if err != nil {
		return mrb.RaiseError(err)
	}
	a = self.ary().slice() // #to_int may have changed it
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
	ary := self.ary().slice()
	switch {
	case len(a) == 1 && a[0].IsInt():
		return aryEntry(ary, int(a[0].Int()))
	case len(a) == 2 && a[0].IsInt() && a[1].IsInt():
		return arySlice(mrb, ary, int(a[0].Int()), int(a[1].Int()))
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
	// a Float or an object with #to_int
	if len(a) == 1 && a[0].Type() >= MrbTTObject && mrb.ClassName(mrb.ObjClass(a[0])) == "Enumerator::ArithmeticSequence" {
		v, err := mrb.Funcall(self, "__aref_seq", a[0])
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	i, err := mrb.implicitInt(a[0])
	n := int64(0)
	if err == nil && len(a) > 1 {
		n, err = mrb.implicitInt(a[1])
	}
	if err != nil {
		return mrb.RaiseError(err)
	}
	ary = self.ary().slice()
	if len(a) == 1 {
		return aryEntry(ary, int(i))
	}
	return arySlice(mrb, ary, int(i), int(n))
}

// arySlice is ary[i, n].
func arySlice(mrb *MrbState, ary []Value, i, n int) Value {
	if i < 0 {
		i += len(ary)
	}
	if i < 0 || i > len(ary) || n < 0 {
		return nilValue
	}
	return mrb.AryNewFrom(ary[i : i+min(n, len(ary)-i)])
}

// implicitInt is v as an Integer for an argument: an Integer, a Float
// truncated, or #to_int's answer (rb_num2long).
func (mrb *MrbState) implicitInt(v Value) (int64, error) {
	if v.IsInt() {
		return v.Int(), nil
	}
	if v.IsNil() {
		return 0, mrb.errorf(mrb.typeError, "no implicit conversion of nil into Integer")
	}
	v, err := mrb.convertType(v, MrbTTInteger, "Integer", "to_int")
	if err != nil {
		return 0, err
	}
	if n := toBig(v); !n.IsInt64() {
		return 0, mrb.errorf(mrb.rangeError, "bignum too big to convert into 'long'")
	} else {
		return n.Int64(), nil
	}
}

// ImplicitInt is implicitInt for Go code building on the package.
func (mrb *MrbState) ImplicitInt(v Value) (int64, error) { return mrb.implicitInt(v) }

// aryAset is Array#[]= (rb_ary_aset): ary[i] = v, ary[start, len] = v and
// ary[range] = v, the last two replacing that slice by v's elements
// (v.to_ary) or by v.
func aryAset(mrb *MrbState, self Value) Value {
	a := mrb.GetArgs()
	if len(a) < 2 || len(a) > 3 {
		return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 2..3)", len(a))
	}
	if self.basic().frozen {
		return mrb.RaiseError(mrb.frozenErr(self))
	}
	toInt := func(v Value) (int, error) {
		n, err := mrb.convertType(v, MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return 0, err
		}
		if !n.IsInt() {
			return 0, mrb.errorf(mrb.rangeError, "bignum too big to convert into 'long'")
		}
		return int(n.Int()), nil
	}
	ary := self.ary()
	val := a[len(a)-1]
	if len(a) == 3 {
		beg, err := toInt(a[0])
		if err != nil {
			return mrb.RaiseError(err)
		}
		n, err := toInt(a[1])
		if err != nil {
			return mrb.RaiseError(err)
		}
		if err := mrb.arySplice(ary, beg, n, val); err != nil {
			return mrb.RaiseError(err)
		}
		return val
	}
	if a[0].Type() == MrbTTRange {
		r := a[0].rng()
		olen := len(ary.slice())
		beg, end := 0, olen
		var err error
		if !r.beg.IsNil() {
			if beg, err = toInt(r.beg); err != nil {
				return mrb.RaiseError(err)
			}
		}
		if !r.end.IsNil() {
			if end, err = toInt(r.end); err != nil {
				return mrb.RaiseError(err)
			}
		}
		if beg < 0 {
			if beg += olen; beg < 0 {
				return mrb.Raisef(mrb.rangeError, "%s out of range", mrb.inspectString(a[0]))
			}
		}
		if end < 0 {
			end += olen
		}
		if !r.end.IsNil() && !r.excl {
			end++
		}
		n := end - beg
		if n < 0 {
			n = 0
		}
		if err := mrb.arySplice(ary, beg, n, val); err != nil {
			return mrb.RaiseError(err)
		}
		return val
	}
	i, err := toInt(a[0])
	if err != nil {
		return mrb.RaiseError(err)
	}
	if i < 0 {
		if i += int(ary.alen); i < 0 {
			return mrb.RaiseError(mrb.aryIndexTooSmall(int64(i-int(ary.alen)), int(ary.alen)))
		}
	}
	mrb.arySet(ary, i, val)
	return val
}

// arySplice replaces n elements of a from beg by val's elements (rb_ary_splice
// with rb_ary_to_ary): beyond the end, a is padded with nil.
func (mrb *MrbState) arySplice(a *RArray, beg, n int, val Value) error {
	if n < 0 {
		return mrb.errorf(mrb.indexError, "negative length (%d)", n)
	}
	olen := int(a.alen)
	if beg < 0 {
		if beg += olen; beg < 0 {
			return mrb.aryIndexTooSmall(int64(beg-olen), olen)
		}
	}
	if olen < n || olen < beg+n {
		n = olen - beg
	}
	var rpl []Value
	switch {
	case val.Type() == MrbTTArray:
		rpl = append([]Value(nil), val.ary().slice()...)
	default:
		rpl = []Value{val}
		r := mrb.tryConvert(val, MrbTTArray, "Array", "to_ary")
		if mrb.exc != nil {
			return mrb.takeError()
		}
		if !r.IsNil() {
			rpl = append([]Value(nil), r.ary().slice()...)
		}
	}
	cur := mrb.arySlice(a)
	if beg >= olen {
		out := make([]Value, beg, beg+len(rpl))
		copy(out, cur)
		mrb.arySetOwned(a, append(out, rpl...))
	} else {
		out := make([]Value, 0, olen-n+len(rpl))
		out = append(out, cur[:beg]...)
		out = append(out, rpl...)
		mrb.arySetOwned(a, append(out, cur[beg+n:]...))
	}
	return nil
}

func aryFlatten(mrb *MrbState, items *RArray, depth int, seen map[*RArray]bool) ([]Value, bool, error) {
	if depth == 0 {
		return append([]Value(nil), items.slice()...), false, nil
	}
	out := make([]Value, 0, items.len())
	changed := false
	for _, v := range items.live() {
		var sub *RArray
		if v.Type() == MrbTTArray {
			sub = v.ary()
		} else if res, ok, err := mrb.CheckFuncall(v, mrb.Intern("to_ary")); ok || err != nil {
			if err != nil {
				return nil, false, err
			}
			if !res.IsNil() {
				if res.Type() != MrbTTArray {
					return nil, false, mrb.errorf(mrb.typeError, "can't convert %s into Array (%s#to_ary gives %s)",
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
		flat, _, err := aryFlatten(mrb, sub, nextDepth, seen)
		delete(seen, sub)
		if err != nil {
			return nil, false, err
		}
		out = append(out, flat...)
		changed = true
	}
	return out, changed, nil
}

// joinStrings is Array#join of elements that are all Strings: the result
// is built once at its size, with no builder, closure or seen list.
func (mrb *MrbState) joinStrings(elems []Value, sep []byte, sepStr *RString) (Value, bool) {
	n, odd := 0, uint32(0)
	if sepStr != nil {
		odd = sepStr.flags
	}
	for _, e := range elems {
		if e.Type() != MrbTTString {
			return nilValue, false
		}
		es := mrb.str(e)
		odd |= es.flags
		n += int(es.slen)
	}
	if odd&strEncodingMask != 0 {
		return nilValue, false // Array#join works out the encoding
	}
	if len(elems) > 1 {
		n += len(sep) * (len(elems) - 1)
	}
	s := mrb.allocStr()
	if n <= strInlineCap {
		pos := 0
		for i, e := range elems {
			if i > 0 {
				pos += copy(s.inline[pos:], sep)
			}
			pos += copy(s.inline[pos:], mrb.strBytes(mrb.str(e)))
		}
		s.slen = uint32(pos)
		return s.val, true
	}
	buf := mrb.takeStrBuf(n)
	for i, e := range elems {
		if i > 0 {
			buf = append(buf, sep...)
		}
		buf = append(buf, mrb.strBytes(mrb.str(e))...)
	}
	s.bufIdx = mrb.allocStrBuf(buf)
	s.slen = uint32(len(buf))
	return s.val, true
}

// arySmallPlain reports whether x and y are few elements that compare
// without calling a method (nil, true, false, Symbols, small Integers, plain
// Strings of one encoding): Array#|, #& and #- then scan (arySmallHas)
// instead of filling a Hash.
func (mrb *MrbState) arySmallPlain(x, y []Value) bool {
	if len(x)+len(y) > 16 {
		return false
	}
	str, enc := classIDOf(mrb.stringClass), int64(-1)
	for _, vs := range [2][]Value{x, y} {
		for _, v := range vs {
			switch v.Type() {
			case MrbTTFalse, MrbTTTrue, MrbTTSymbol, MrbTTInteger:
			case MrbTTString:
				e := int64(v.str().flags & strEncodingMask)
				if v.basic().classID != str || (enc >= 0 && enc != e) {
					return false
				}
				enc = e
			default:
				return false
			}
		}
	}
	return true
}

// arySmallLen is up to how many elements Array's set operations compare by
// eql? alone, without #hash (SMALL_ARRAY_LEN of array.c).
const arySmallLen = 16

// plainEql reports whether v's #hash and #eql? are known without a call.
func (mrb *MrbState) plainEql(v Value) bool {
	switch v.Type() {
	case MrbTTFalse, MrbTTTrue, MrbTTSymbol, MrbTTInteger, MrbTTFloat:
		return true
	case MrbTTString:
		return v.basic().classID == classIDOf(mrb.stringClass)
	}
	return false
}

// aryHasEql reports whether v.eql? of an element of vs
// (rb_ary_includes_by_eql).
func (mrb *MrbState) aryHasEql(a *RArray, v Value) (bool, error) {
	vt, plain := v.Type(), mrb.plainEql(v)
	for i := 0; i < int(a.alen); i++ { // eql? may be Ruby code that changes a
		o := a.slice()[i]
		if o == v {
			return true, nil
		}
		if plain {
			if vt == MrbTTString || vt == MrbTTFloat {
				if o.Type() == vt && mrb.eql(v, o) {
					return true, nil
				}
			}
			continue
		}
		if ok, err := mrb.callEql(v, o); ok || err != nil {
			return ok, err
		}
	}
	return false, nil
}

// arySetOpEql is x op y (one of | & -) by eql?, for small Arrays.
func (mrb *MrbState) arySetOpEql(x, y *RArray, op byte) Value {
	out := mrb.AryNewCapa(min(x.len(), 16))
	r := mrb.ary(out)
	add := func(v Value, unless *RArray) error {
		has, err := mrb.aryHasEql(unless, v)
		if err == nil && !has {
			mrb.aryPushVal(r, v)
		}
		return err
	}
	// a long Array less a short one of plain values: a Hash finds those
	// without asking anything of them
	var excl *RHash
	if op == '-' && x.len()*y.len() > 64 {
		excl = mrb.HashNew().hash()
		for _, v := range y.live() {
			if !mrb.plainEql(v) {
				excl = nil
				break
			}
			excl.set(mrb, v, trueValue)
		}
	}
	for _, v := range x.live() {
		if excl != nil && mrb.plainEql(v) {
			if excl.find(mrb, v) < 0 {
				mrb.aryPushVal(r, v)
			}
			continue
		}
		var err error
		switch op {
		case '|':
			err = add(v, r)
		case '-':
			err = add(v, y)
		default:
			var has bool
			if has, err = mrb.aryHasEql(y, v); has {
				err = add(v, r)
			}
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
	}
	if op == '|' {
		for _, v := range y.live() {
			if err := add(v, r); err != nil {
				return mrb.RaiseError(err)
			}
		}
	}
	return out
}

// arySmallHas reports whether vs has an element eql to v (arySmallPlain).
func arySmallHas(vs []Value, v Value) bool {
	for _, o := range vs {
		if o == v || v.Type() == MrbTTString && o.Type() == MrbTTString && strEqual(o.str(), v.str()) {
			return true
		}
	}
	return false
}

// arySmallUnion is x | y, arySmallAnd x & y and arySmallDiff x - y for
// arrays that arySmallPlain accepts.
func (mrb *MrbState) arySmallUnion(x, y []Value) Value {
	out := mrb.AryNewCapa(len(x) + len(y))
	r := mrb.ary(out)
	for _, vs := range [2][]Value{x, y} {
		for _, v := range vs {
			if !arySmallHas(mrb.arySlice(r), v) {
				mrb.aryPushVal(r, v)
			}
		}
	}
	return out
}

func (mrb *MrbState) arySmallAnd(x, y []Value) Value {
	out := mrb.AryNewCapa(min(len(x), len(y)))
	r := mrb.ary(out)
	for _, v := range x {
		if arySmallHas(y, v) && !arySmallHas(mrb.arySlice(r), v) {
			mrb.aryPushVal(r, v)
		}
	}
	return out
}

func (mrb *MrbState) arySmallDiff(x, y []Value) Value {
	out := mrb.AryNewCapa(len(x))
	r := mrb.ary(out)
	for _, v := range x {
		if !arySmallHas(y, v) {
			mrb.aryPushVal(r, v)
		}
	}
	return out
}

// zipArg is an argument of Array#zip as an Array of at most n elements:
// #to_ary's, else the first n of #each (which may be endless).
func (mrb *MrbState) zipArg(a Value, n int) (Value, error) {
	if mrb.RespondTo(a, mrb.Intern("to_ary")) {
		return mrb.convertType(a, MrbTTArray, "Array", "to_ary")
	}
	if !mrb.RespondTo(a, mrb.Intern("each")) {
		return nilValue, mrb.errorf(mrb.typeError, "wrong argument type %s (must respond to :each)", mrb.ClassName(mrb.ObjClass(a)))
	}
	if !mrb.RespondTo(a, mrb.Intern("first")) {
		var err error
		if a, err = mrb.Funcall(a, "to_enum"); err != nil {
			return nilValue, err
		}
	}
	return mrb.Funcall(a, "first", IntValue(int64(n)))
}

// enumFor is self.to_enum(name, *args), what a method answers without a block.
func (mrb *MrbState) enumFor(self Value, name string, args ...Value) Value {
	v, err := mrb.FuncallArgv(self, mrb.Intern("to_enum"), append([]Value{SymbolValue(mrb.Intern(name))}, args...), nil)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}

// injectSend is inject's acc.op(v): a public method, as MRI calls it.
func (mrb *MrbState) injectSend(acc Value, op MrbSym, v Value) (Value, error) {
	if m, _ := mrb.FindMethod(mrb.ClassOf(acc), op); m.Defined() && m.Vis != VisPublic {
		return nilValue, mrb.visibilityErr(acc, op, m.Vis, []Value{v})
	}
	return mrb.FuncallArgv(acc, op, []Value{v}, nil)
}

// injectOp is inject's arguments with an operator given as a String made a
// Symbol: inject("+"), inject(1, "+").
func (mrb *MrbState) injectOp(args []Value, blk Value) []Value {
	if n := len(args); n > 0 && args[n-1].Type() == MrbTTString && (n == 2 || blk.IsNil()) {
		args = append([]Value(nil), args...)
		args[n-1] = SymbolValue(mrb.InternBytes(args[n-1].str().bytes()))
	}
	return args
}
