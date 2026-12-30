// Array methods mruby keeps in C in mruby-array-ext (and core ones pure had
// not ported): at, slice, slice!, to_ary, values_at, fetch, fetch_values,
// insert, assoc, rassoc, rotate(!), fill, union, difference, intersection,
// sample, shuffle(!). Behavior and messages are MRI 4.1's.
// Port of: mrbgems/mruby-array-ext/src/array.c, MRI array.c (semantics)

package pure

import "slices"

// arySpan resolves [] style arguments against n elements: an index (single),
// start and length, or a Range. ok is false when they select nothing at all
// (an out-of-range start); a span past the end is cut to it.
func arySpan(mrb *MrbState, n int, a []Value) (start, length int, single, ok bool, err error) {
	switch {
	case len(a) == 1 && a[0].Type() == MrbTTRange:
		r := a[0].rng()
		b, e := 0, n
		if !r.beg.IsNil() {
			b = int(r.beg.Int())
		}
		if !r.end.IsNil() {
			e = int(r.end.Int())
			if e < 0 {
				e += n
			}
			if !r.excl {
				e++
			}
		}
		if b < 0 {
			b += n
		}
		if b < 0 || b > n {
			return 0, 0, false, false, nil
		}
		if e > n {
			e = n
		}
		if e < b {
			e = b
		}
		return b, e - b, false, true, nil
	case len(a) == 2:
		s, err := mrb.convertType(a[0], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return 0, 0, false, false, err
		}
		l, err := mrb.convertType(a[1], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return 0, 0, false, false, err
		}
		b, ln := int(s.Int()), int(l.Int())
		if b < 0 {
			b += n
		}
		if b < 0 || b > n || ln < 0 {
			return 0, 0, false, false, nil
		}
		if b+ln > n {
			ln = n - b
		}
		return b, ln, false, true, nil
	case len(a) == 1:
		s, err := mrb.convertType(a[0], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return 0, 0, false, false, err
		}
		b := int(s.Int())
		if b < 0 {
			b += n
		}
		if b < 0 || b >= n {
			return 0, 0, true, false, nil
		}
		return b, 1, true, true, nil
	}
	return 0, 0, false, false, mrb.errorf(mrb.argumentError, "wrong number of arguments (given %d, expected 1..2)", len(a))
}

func (mrb *MrbState) aryCheckFrozen(self Value) error {
	if self.basic().frozen {
		return mrb.frozenErr(self)
	}
	return nil
}

func (mrb *MrbState) initArrayExt() {
	ac := mrb.arrayClass
	mrb.initArrayCombination()
	mrb.DefineMethodV(ac, "at", func(mrb *MrbState, self Value) Value {
		i, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return aryEntry(self.ary().slice(), int(i.Int()))
	}, ArgsReq(1))
	mrb.DefineMethodV(ac, "slice", aryAref, ArgsArg(1, 1))
	mrb.DefineMethodV(ac, "to_ary", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	mrb.DefineMethodV(ac, "values_at", func(mrb *MrbState, self Value) Value {
		var out []Value
		for _, arg := range mrb.GetArgs() {
			if arg.Type() == MrbTTRange {
				// a Range selects its span; past the end the elements are nil
				b, n, ok, err := mrb.rangeSpan(arg, int64(self.ary().len()))
				if err != nil {
					return mrb.RaiseError(err)
				}
				if !ok {
					return mrb.Raisef(mrb.rangeError, "%s out of range", mrb.inspectString(arg))
				}
				for i := b; i < b+n; i++ {
					out = append(out, aryEntry(self.ary().slice(), int(i)))
				}
				continue
			}
			i, err := mrb.convertType(arg, MrbTTInteger, "Integer", "to_int")
			if err != nil {
				return mrb.RaiseError(err)
			}
			out = append(out, aryEntry(self.ary().slice(), int(i.Int())))
		}
		return mrb.aryValue(out)
	}, ArgsAny())
	fetch := func(mrb *MrbState, self Value, idx Value, def Value, hasDef bool, blk Value) (Value, error) {
		iv, err := mrb.convertType(idx, MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return nilValue, err
		}
		ary := self.ary().slice()
		i := int(iv.Int())
		j := i
		if j < 0 {
			j += len(ary)
		}
		if j >= 0 && j < len(ary) {
			return ary[j], nil
		}
		if blk.Type() == MrbTTProc {
			return mrb.Yield(blk, iv)
		}
		if hasDef {
			return def, nil
		}
		return nilValue, mrb.errorf(mrb.indexError, "index %d outside of array bounds: %d...%d", i, -len(ary), len(ary))
	}
	mrb.DefineMethodV(ac, "fetch", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if len(args) < 1 || len(args) > 2 {
			return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 1..2)", len(args))
		}
		def, hasDef := nilValue, len(args) == 2
		if hasDef {
			def = args[1]
			if !mrb.GetArgsBlock().IsNil() && !mrb.warnBlockSupersedes() {
				return nilValue
			}
		}
		v, err := fetch(mrb, self, args[0], def, hasDef, mrb.GetArgsBlock())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsArg(1, 1))
	mrb.DefineMethodV(ac, "fetch_values", func(mrb *MrbState, self Value) Value {
		blk := mrb.GetArgsBlock()
		var out []Value
		for _, idx := range mrb.GetArgs() {
			v, err := fetch(mrb, self, idx, nilValue, false, blk)
			if err != nil {
				return mrb.RaiseError(err)
			}
			out = append(out, v)
		}
		return mrb.aryValue(out)
	}, ArgsAny())
	mrb.DefineMethodV(ac, "insert", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if len(args) < 1 {
			return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given 0, expected 1+)")
		}
		if err := mrb.aryCheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		iv, err := mrb.convertType(args[0], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		objs := args[1:]
		if len(objs) == 0 {
			return self
		}
		ra := self.ary()
		n := len(ra.slice())
		i := int(iv.Int())
		if i < 0 {
			// -1 appends: the position after the element i counts from
			if i+n+1 < 0 {
				return mrb.RaiseError(mrb.errorf(mrb.indexError, "index %d too small for array; minimum: -%d", i, n+1))
			}
			i += n + 1
		}
		if i == 0 {
			mrb.aryUnshift(ra, objs)
		} else {
			cur := mrb.arySlice(ra)
			if len(cur) < i {
				nb := make([]Value, i+len(objs))
				copy(nb, cur)
				copy(nb[i:], objs)
				mrb.arySetOwned(ra, nb)
			} else {
				nb := slices.Insert(append([]Value(nil), cur...), i, objs...)
				mrb.arySetOwned(ra, nb)
			}
		}
		mrb.wbSlice(&ra.RBasic, objs)
		return self
	}, ArgsAny())
	assoc := func(pos int) MrbFuncV {
		return func(mrb *MrbState, self Value) Value {
			key := mrb.GetArgsFirst()
			for _, e := range self.ary().live() {
				if e.Type() != MrbTTArray {
					if e = mrb.tryConvert(e, MrbTTArray, "Array", "to_ary"); mrb.exc != nil {
						return nilValue
					}
				}
				if e.Type() != MrbTTArray || int(e.ary().alen) <= pos {
					continue
				}
				eq, err := mrb.Funcall(e.ary().slice()[pos], "==", key)
				if err != nil {
					return mrb.RaiseError(err)
				}
				if eq.Truthy() {
					return e
				}
			}
			return nilValue
		}
	}
	mrb.DefineMethodV(ac, "assoc", assoc(0), ArgsReq(1))
	mrb.DefineMethodV(ac, "rassoc", assoc(1), ArgsReq(1))
	rotated := func(mrb *MrbState, ary *RArray, args []Value) ([]Value, error) {
		k := 1
		if len(args) > 0 {
			n, err := mrb.implicitInt(args[0])
			if err != nil {
				return nil, err
			}
			k = int(n)
		}
		a := ary.slice() // after #to_int
		out := make([]Value, len(a))
		if len(a) == 0 {
			return out, nil
		}
		k %= len(a)
		if k < 0 {
			k += len(a)
		}
		copy(out, a[k:])
		copy(out[len(a)-k:], a[:k])
		return out, nil
	}
	mrb.DefineMethodV(ac, "rotate", func(mrb *MrbState, self Value) Value {
		out, err := rotated(mrb, self.ary(), mrb.GetArgs())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.aryValue(out)
	}, ArgsOpt(1))
	mrb.DefineMethodV(ac, "rotate!", func(mrb *MrbState, self Value) Value {
		if err := mrb.aryCheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		out, err := rotated(mrb, self.ary(), mrb.GetArgs())
		if err != nil {
			return mrb.RaiseError(err)
		}
		mrb.arySetOwned(mrb.ary(self), out)
		return self
	}, ArgsOpt(1))
	mrb.DefineMethodV(ac, "fill", func(mrb *MrbState, self Value) Value {
		if err := mrb.aryCheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		args := mrb.GetArgs()
		blk := mrb.GetArgsBlock()
		var obj Value
		if blk.Type() != MrbTTProc {
			if len(args) == 0 {
				return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given 0, expected 1..3)")
			}
			obj, args = args[0], args[1:]
		}
		ra := self.ary()
		start, end := 0, len(ra.slice())
		switch {
		case len(args) == 1 && args[0].Type() == MrbTTRange:
			// a Range may reach past the end: the Array grows to it
			r := args[0].rng()
			start, end = 0, len(ra.slice())
			if !r.beg.IsNil() {
				start = int(r.beg.Int())
				if start < 0 {
					start += len(ra.slice())
				}
			}
			if !r.end.IsNil() {
				end = int(r.end.Int())
				if end < 0 {
					end += len(ra.slice())
				}
				if !r.excl {
					end++
				}
			}
			if start < 0 {
				return mrb.RaiseError(mrb.errorf(mrb.rangeError, "%s out of range", mrb.inspectString(args[0])))
			}
		case len(args) >= 1:
			if !args[0].IsNil() {
				s, err := mrb.convertType(args[0], MrbTTInteger, "Integer", "to_int")
				if err != nil {
					return mrb.RaiseError(err)
				}
				start = int(s.Int())
				if start < 0 {
					start = max(start+len(ra.slice()), 0)
				}
			}
			end = len(ra.slice())
			if len(args) >= 2 && !args[1].IsNil() {
				l, err := mrb.convertType(args[1], MrbTTInteger, "Integer", "to_int")
				if err != nil {
					return mrb.RaiseError(err)
				}
				end = start + int(l.Int())
			}
		}
		for int(ra.alen) < end {
			mrb.aryPushVal(ra, nilValue)
		}
		for i := start; i < end; i++ {
			v := obj
			if blk.Type() == MrbTTProc {
				var err error
				if v, err = mrb.Yield(blk, IntValue(int64(i))); err != nil {
					return mrb.RaiseError(err)
				}
			}
			if i >= int(ra.alen) {
				break // the block shortened it
			}
			ra.slice()[i] = v
			mrb.wb(&ra.RBasic, v)
		}
		return self
	}, ArgsAny())
	setOp := func(op string) MrbFuncV {
		return func(mrb *MrbState, self Value) Value {
			acc := mrb.AryNewFrom(self.ary().slice())
			if op == "|" {
				// union of self alone is self without duplicates
				var err error
				if acc, err = mrb.Funcall(acc, "|", mrb.AryNew()); err != nil {
					return mrb.RaiseError(err)
				}
			}
			for _, other := range mrb.GetArgs() {
				var err error
				if acc, err = mrb.Funcall(acc, op, other); err != nil {
					return mrb.RaiseError(err)
				}
			}
			return acc
		}
	}
	mrb.DefineMethodV(ac, "union", setOp("|"), ArgsAny())
	mrb.DefineMethodV(ac, "difference", setOp("-"), ArgsAny())
	mrb.DefineMethodV(ac, "intersection", setOp("&"), ArgsAny())
	mrb.DefineMethodV(ac, "slice!", func(mrb *MrbState, self Value) Value {
		if err := mrb.aryCheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		ra := self.ary()
		start, l, single, ok, err := arySpan(mrb, len(ra.slice()), mrb.GetArgs())
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !ok {
			return nilValue
		}
		removed := append([]Value(nil), ra.slice()[start:start+l]...)
		cur := mrb.arySlice(ra)
		nb := append(append(make([]Value, 0, len(cur)-l), cur[:start]...), cur[start+l:]...)
		mrb.arySetOwned(ra, nb)
		if single {
			return removed[0]
		}
		return mrb.aryValue(removed)
	}, ArgsArg(1, 1))
	// shuffle(random: Random), shuffle!, sample(n = nil, random: Random):
	// MRI's algorithms and draws (random.go), so a seeded one is MRI's
	shuffleInto := func(mrb *MrbState, ary *RArray) error {
		_, randgen := mrb.randomArgs()
		n := int(ary.alen)
		return mrb.aryShuffle(randgen, ary, n)
	}
	mrb.DefineMethodV(ac, "shuffle", func(mrb *MrbState, self Value) Value {
		out := mrb.aryValue(append([]Value(nil), self.ary().slice()...))
		if err := shuffleInto(mrb, out.ary()); err != nil {
			return mrb.RaiseError(err)
		}
		return out
	}, ArgsAny())
	mrb.DefineMethodV(ac, "shuffle!", func(mrb *MrbState, self Value) Value {
		if err := mrb.aryCheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		if err := shuffleInto(mrb, self.ary()); err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodV(ac, "sample", func(mrb *MrbState, self Value) Value {
		args, randgen := mrb.randomArgs()
		if len(args) == 0 {
			a := self.ary().slice()
			if len(a) < 2 {
				if len(a) == 0 {
					return nilValue
				}
				return a[0]
			}
			i, err := mrb.randUptoLen(randgen, len(a))
			if err != nil {
				return mrb.RaiseError(err)
			}
			if a = self.ary().slice(); i >= len(a) {
				return nilValue
			}
			return a[i]
		}
		nv, err := mrb.convertType(args[0], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if nv.Int() < 0 {
			return mrb.Raise(mrb.argumentError, "negative sample number")
		}
		out, err := mrb.arySample(randgen, self.ary(), int(min(nv.Int(), int64(len(self.ary().slice())))))
		if err != nil {
			return mrb.RaiseError(err)
		}
		return out
	}, ArgsAny())
}

// combinationState is __combination_init's iterator over index tuples, for
// mruby-array-ext's permutation, combination and their repeated forms.
// Port of: mrbgems/mruby-array-ext/src/array.c (mrb_combination_state)
type combinationState struct {
	mode    int // combFinished .. combCombination
	n, k    int
	indices []int
}

const (
	combFinished = iota
	combRepeatedPermutation
	combRepeatedCombination
	combPermutation
	combCombination
)

func (st *combinationState) adjustPermutation(i int) {
	for j := i - 1; j >= 0; j-- {
		if st.indices[i] == st.indices[j] {
			st.indices[i]++
			j = i
		}
	}
}

// initArrayCombination defines __combination_init(mode, k) and
// __combination_next(state), the helpers of mrblib's __combination.
// Port of: mrbgems/mruby-array-ext/src/array.c (ary_combination_init,
// ary_combination_next)
func (mrb *MrbState) initArrayCombination() {
	ac := mrb.arrayClass
	mrb.DefineMethodV(ac, "__combination_init", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if a[0].Type() != MrbTTSymbol {
			return mrb.Raise(mrb.argumentError, "wrong mode")
		}
		kv, err := mrb.convertType(a[1], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		k, n := int(kv.Int()), len(self.ary().slice())
		if k < 1 || n < 1 {
			return nilValue
		}
		st := &combinationState{n: n, k: k}
		switch mrb.Name(a[0].Sym()) {
		case "repeated_permutation":
			st.mode = combRepeatedPermutation
		case "repeated_combination":
			st.mode = combRepeatedCombination
		case "permutation":
			if k > n {
				return nilValue
			}
			st.mode = combPermutation
		case "combination":
			if k > n {
				return nilValue
			}
			st.mode = combCombination
		default:
			return mrb.Raise(mrb.argumentError, "wrong mode")
		}
		st.indices = make([]int, k)
		if st.mode == combPermutation || st.mode == combCombination {
			for i := range st.indices {
				st.indices[i] = i
			}
		}
		return mrb.DataWrapInterface(mrb.objectClass, st).Value()
	}, ArgsReq(2))
	mrb.DefineMethodV(ac, "__combination_next", func(mrb *MrbState, self Value) Value {
		st, _ := mrb.DataGetInterface(mrb.GetArgsFirst()).(*combinationState)
		if st == nil {
			return mrb.Raise(mrb.typeError, "wrong argument type (expected combination state)")
		}
		if st.mode == combFinished {
			return nilValue
		}
		elems := self.ary().slice()
		if len(elems) != st.n {
			return mrb.Raise(mrb.runtimeError, "array modified during iteration")
		}
		for _, i := range st.indices {
			if i >= st.n {
				st.mode, st.indices = combFinished, nil
				return nilValue
			}
		}
		out := make([]Value, st.k)
		for i, j := range st.indices {
			out[i] = elems[j]
		}
		result := mrb.aryValue(out)
		ix := st.indices
		switch st.mode {
		case combRepeatedPermutation, combRepeatedCombination:
			for i := st.k - 1; i >= 0; i-- {
				ix[i]++
				if ix[i] < st.n {
					reset := 0
					if st.mode == combRepeatedCombination {
						reset = ix[i]
					}
					for i++; i < st.k; i++ {
						ix[i] = reset
					}
					return result
				}
			}
		case combPermutation:
			for i := st.k - 1; i >= 0; i-- {
				ix[i]++
				st.adjustPermutation(i)
				if ix[i] < st.n {
					for i++; i < st.k; i++ {
						ix[i] = 0
						st.adjustPermutation(i)
					}
					return result
				}
			}
		case combCombination:
			for i := st.k - 1; i >= 0; i-- {
				ix[i]++
				if ix[i] <= st.n-st.k+i {
					for i++; i < st.k; i++ {
						ix[i] = ix[i-1] + 1
					}
					return result
				}
			}
		}
		st.mode, st.indices = combFinished, nil
		return result
	}, ArgsReq(1))
}
