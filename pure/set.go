package pure

import (
	"strings"
	"sync"
)

var setGemOnce sync.Once

func (mrb *MrbState) initSet() {
	setGemOnce.Do(func() {
		LazyGem("set", func(_ *MrbState) any { return nil })
	})

	sc := mrb.DefineClass("Set", mrb.objectClass)
	mrb.IncludeModule(sc, mrb.enumerableModule)

	symHash := mrb.Intern("@hash")
	symAdd := mrb.Intern("add")
	getHash := func(mrb *MrbState, self Value) Value {
		h := mrb.IVGet(self, symHash)
		if h.Type() != MrbTTHash {
			h = mrb.HashNew()
			_ = mrb.IVSet(self, symHash, h)
		}
		return h
	}

	sc.DefineClassMethodV("[]", func(mrb *MrbState, self Value) Value {
		s, err := mrb.Funcall(self, "new", mrb.AryNewFrom(mrb.GetArgs()))
		if err != nil {
			return mrb.RaiseError(err)
		}
		return s
	}, ArgsAny())

	// a Set's changes check that it is not frozen
	mut := func(mrb *MrbState, self Value) (*RHash, bool) {
		if err := mrb.CheckFrozen(self); err != nil {
			mrb.RaiseError(err)
			return nil, false
		}
		return getHash(mrb, self).hash(), true
	}
	isSet := func(v Value) bool { return mrb.ObjIsKindOf(v, sc) }
	// items calls fn with each element of enumerable v
	items := func(mrb *MrbState, v Value, fn func(Value) error) error {
		switch {
		case isSet(v):
			var iterErr error
			getHash(mrb, v).hash().each(func(k, _ Value) bool {
				if err := fn(k); err != nil {
					iterErr = err
					return false
				}
				return true
			})
			return iterErr
		case v.Type() != MrbTTArray && v.Type() != MrbTTHash && !mrb.RespondTo(v, mrb.Intern("each")):
			return mrb.errorf(mrb.argumentError, "value must be enumerable")
		}
		return mrb.enumEachFast(v, nilValue, func(ea []Value) (bool, error) {
			return true, fn(mrb.enumSvalue(ea))
		})
	}
	// ownAdd: self's class has an #add of its own, which #initialize, #merge
	// and the operators then go through
	ownAdd := func(mrb *MrbState, self Value) bool {
		if self.basic().classID == classIDOf(sc) {
			return false
		}
		_, owner := mrb.FindMethod(mrb.ClassOf(self), symAdd)
		return owner != sc
	}
	// idle raises when an #each runs over self
	idle := func(mrb *MrbState, self Value, what string) bool {
		if getHash(mrb, self).hash().setIter > 0 {
			mrb.Raise(mrb.runtimeError, what+" during iteration")
			return false
		}
		return true
	}
	addOne := func(mrb *MrbState, self, h Value, own bool, v Value) error {
		if own {
			_, err := mrb.FuncallArgv(self, symAdd, []Value{v}, nil)
			return err
		}
		mrb.HashSet(h, v, trueValue)
		return mrb.takeError()
	}
	addAll := func(mrb *MrbState, self, from Value) error {
		h, own := getHash(mrb, self), ownAdd(mrb, self)
		return items(mrb, from, func(v Value) error { return addOne(mrb, self, h, own, v) })
	}
	// blank is a new Set of self's class with the elements of h
	blank := func(mrb *MrbState, self, h Value) Value {
		obj := mrb.allocObject(mrb.ObjClass(self))
		_ = mrb.IVSet(obj, symHash, h)
		return obj
	}
	// setArg is the argument as a Set's elements; it must be a Set
	setArg := func(mrb *MrbState) (*RHash, bool) {
		v := mrb.GetArgsFirst()
		if !isSet(v) {
			mrb.Raise(mrb.argumentError, "value must be a set")
			return nil, false
		}
		return getHash(mrb, v).hash(), true
	}
	within := func(mrb *MrbState, a, b *RHash) bool {
		if a.nlive > b.nlive {
			return false
		}
		in := true
		a.each(func(k, _ Value) bool {
			_, in = b.get(mrb, k)
			return in // also false when k's #hash raised
		})
		return in
	}
	def := func(aspec MrbAspec, fn func(mrb *MrbState, self Value) Value, names ...string) {
		for _, n := range names {
			sc.DefineMethodV(n, fn, aspec)
		}
	}
	// defBlock defines methods that take a block: without one, an Enumerator
	defBlock := func(fn func(mrb *MrbState, self, blk Value) Value, names ...string) {
		for _, n := range names {
			sc.DefineMethodV(n, func(mrb *MrbState, self Value) Value {
				blk := mrb.iterBlock()
				if blk.Type() == MrbTTProc {
					return fn(mrb, self, blk)
				}
				size := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
					return IntValue(int64(getHash(mrb, self).hash().nlive))
				})
				v, err := mrb.FuncallArgv(self, mrb.Intern("to_enum"), []Value{SymbolValue(mrb.Intern(n))}, size)
				if err != nil {
					return mrb.RaiseError(err)
				}
				return v
			}, ArgsNone())
		}
	}

	def(ArgsOpt(1), func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		h := mrb.HashNew()
		_ = mrb.SetIV(self, "@hash", h)
		args, blk := mrb.GetArgs(), mrb.GetArgsBlock()
		if len(args) == 0 || args[0].IsNil() {
			return self
		}
		own := ownAdd(mrb, self)
		if err := items(mrb, args[0], func(v Value) (err error) {
			if blk.Type() == MrbTTProc {
				if v, err = mrb.Yield(blk, v); err != nil {
					return err
				}
			}
			return addOne(mrb, self, h, own, v)
		}); err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}, "initialize")
	def(ArgsReq(1), func(mrb *MrbState, self Value) Value {
		_ = mrb.IVSet(self, symHash, mrb.hashDup(getHash(mrb, mrb.GetArgsFirst())))
		return self
	}, "initialize_copy")
	symDup := mrb.Intern("dup")
	origDup, dupOwner := mrb.FindMethod(mrb.objectClass, symDup)
	def(ArgsNone(), func(mrb *MrbState, self Value) Value {
		if self.Type() == MrbTTObject && self.basic().classID == classIDOf(sc) {
			o := mrb.obj(self)
			if s := shapeByID(o.shapeID); s != nil && s.n == 1 && s.key == symHash {
				hv := mrb.objGetSlot(o, 0)
				if hv.Type() == MrbTTHash {
					objVal := mrb.allocObject(sc)
					dst := mrb.obj(objVal)
					dst.shapeID = o.shapeID
					dst.ivLen = 1
					nh := mrb.hashDup(hv)
					dst.slots[0] = nh
					mrb.wb(&dst.RBasic, nh)
					return objVal
				}
			}
		}
		v, err := mrb.callFoundMethod(self, symDup, origDup, dupOwner, nil, nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, "dup")

	def(ArgsReq(1), func(mrb *MrbState, self Value) Value {
		h, ok := mut(mrb, self)
		if !ok {
			return nilValue
		}
		v := mrb.GetArgsFirst()
		if h.setIter > 0 {
			if _, ok := h.get(mrb, v); ok || mrb.exc != nil || !idle(mrb, self, "can't add a new item into set") {
				return self
			}
		}
		h.set(mrb, v, trueValue)
		return self
	}, "add", "<<")
	def(ArgsReq(1), func(mrb *MrbState, self Value) Value {
		h, ok := mut(mrb, self)
		if !ok {
			return nilValue
		}
		v := mrb.GetArgsFirst()
		if own := ownAdd(mrb, self); own || h.setIter > 0 {
			if _, ok := h.get(mrb, v); ok || mrb.exc != nil || !own && !idle(mrb, self, "can't add a new item into set") {
				return nilValue
			}
			if own {
				if err := addOne(mrb, self, nilValue, true, v); err != nil {
					return mrb.RaiseError(err)
				}
				return self
			}
		}
		if !h.add(mrb, v) {
			return nilValue
		}
		return self
	}, "add?")
	def(ArgsReq(1), func(mrb *MrbState, self Value) Value {
		if h, ok := mut(mrb, self); ok {
			h.delete(mrb, mrb.GetArgsFirst())
		}
		return self
	}, "delete")
	def(ArgsReq(1), func(mrb *MrbState, self Value) Value {
		if h, ok := mut(mrb, self); ok {
			if _, ok := h.delete(mrb, mrb.GetArgsFirst()); ok {
				return self
			}
		}
		return nilValue
	}, "delete?")
	sc.DefineMethodV("compare_by_identity", func(mrb *MrbState, self Value) Value {
		if _, ok := mut(mrb, self); !ok {
			return nilValue
		}
		if !idle(mrb, self, "compare_by_identity") {
			return nilValue
		}
		h := getHash(mrb, self)
		if _, err := mrb.Funcall(h, "compare_by_identity"); err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}, ArgsNone())
	sc.DefineMethodV("compare_by_identity?", func(mrb *MrbState, self Value) Value {
		h := getHash(mrb, self)
		v, err := mrb.Funcall(h, "compare_by_identity?")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsNone())

	incFn := func(mrb *MrbState, self Value) Value {
		_, ok := getHash(mrb, self).hash().get(mrb, mrb.GetArgsFirst())
		return BoolValue(ok)
	}
	sc.DefineMethodV("include?", incFn, ArgsReq(1))
	mrb.AliasMethod(sc, mrb.Intern("member?"), mrb.Intern("include?"))
	mrb.AliasMethod(sc, mrb.Intern("==="), mrb.Intern("include?"))

	sc.DefineMethodV("empty?", func(mrb *MrbState, self Value) Value {
		return BoolValue(getHash(mrb, self).hash().nlive == 0)
	}, ArgsNone())
	sc.DefineMethodV("size", func(mrb *MrbState, self Value) Value {
		return IntValue(int64(getHash(mrb, self).hash().nlive))
	}, ArgsNone())
	mrb.AliasMethod(sc, mrb.Intern("length"), mrb.Intern("size"))
	def(ArgsNone(), func(mrb *MrbState, self Value) Value {
		if h, ok := mut(mrb, self); ok {
			h.clear(mrb)
		}
		return self
	}, "clear")
	def(ArgsNone(), func(mrb *MrbState, self Value) Value {
		return mrb.HashKeys(getHash(mrb, self))
	}, "to_a")
	defBlock(func(mrb *MrbState, self, blk Value) Value {
		h := getHash(mrb, self).hash()
		h.setIter++
		defer func() { h.setIter-- }()
		if br, ok := mrb.newBlockRunner(blk); ok {
			if err := br.run(func() error {
				for i := int(h.head); i < len(mrb.hashEntries(h)); i++ {
					e := mrb.hashEntries(h)[i]
					if e.k.IsUndef() {
						continue
					}
					if _, err := br.call1(e.k); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		}
		for i := int(h.head); i < len(mrb.hashEntries(h)); i++ {
			e := mrb.hashEntries(h)[i]
			if e.k.IsUndef() {
				continue
			}
			if _, ok := mrb.yieldOrRaise(blk, e.k); !ok {
				return nilValue
			}
		}
		return self
	}, "each")

	def(ArgsAny(), func(mrb *MrbState, self Value) Value {
		if _, ok := mut(mrb, self); !ok {
			return nilValue
		}
		if !idle(mrb, self, "cannot add to set") {
			return nilValue
		}
		for _, a := range mrb.GetArgs() {
			if err := addAll(mrb, self, a); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, "merge")
	def(ArgsReq(1), func(mrb *MrbState, self Value) Value {
		h, ok := mut(mrb, self)
		if !ok {
			return nilValue
		}
		if err := items(mrb, mrb.GetArgsFirst(), func(v Value) error {
			h.delete(mrb, v)
			return nil
		}); err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}, "subtract")
	def(ArgsReq(1), func(mrb *MrbState, self Value) Value {
		if _, ok := mut(mrb, self); !ok {
			return nilValue
		}
		if !idle(mrb, self, "cannot replace set") {
			return nilValue
		}
		nh := mrb.HashNew()
		if v := mrb.GetArgsFirst(); ownAdd(mrb, self) {
			old := getHash(mrb, self)
			_ = mrb.SetIV(self, "@hash", nh)
			if err := addAll(mrb, self, v); err != nil {
				_ = mrb.SetIV(self, "@hash", old)
				return mrb.RaiseError(err)
			}
			return self
		} else if isSet(v) {
			nh = mrb.hashDup(getHash(mrb, v))
		} else if err := items(mrb, v, func(v Value) error {
			mrb.HashSet(nh, v, trueValue)
			return nil
		}); err != nil {
			return mrb.RaiseError(err)
		}
		_ = mrb.SetIV(self, "@hash", nh)
		return self
	}, "replace")
	def(ArgsNone(), func(mrb *MrbState, self Value) Value {
		if h, ok := mut(mrb, self); ok && idle(mrb, self, "reset") {
			h.rehash(mrb)
		}
		return self
	}, "reset")

	// filter deletes the elements whose block result is drop; the methods with
	// a bang answer nil when there were none
	filter := func(drop, bang bool) func(mrb *MrbState, self, blk Value) Value {
		return func(mrb *MrbState, self, blk Value) Value {
			h, ok := mut(mrb, self)
			if !ok {
				return nilValue
			}
			n := h.nlive
			h.setIter++
			defer func() { h.setIter-- }()
			for _, kv := range RHashEntries(h.Value()) {
				v, ok := mrb.yieldOrRaise(blk, kv[0])
				if !ok {
					return nilValue
				}
				if v.Truthy() == drop {
					h.delete(mrb, kv[0])
				}
			}
			if bang && h.nlive == n {
				return nilValue
			}
			return self
		}
	}
	defBlock(filter(true, false), "delete_if")
	defBlock(filter(true, true), "reject!")
	defBlock(filter(false, false), "keep_if")
	defBlock(filter(false, true), "select!", "filter!")
	defBlock(func(mrb *MrbState, self, blk Value) Value {
		if _, ok := mut(mrb, self); !ok {
			return nilValue
		}
		h := getHash(mrb, self).hash()
		h.setIter++
		defer func() { h.setIter-- }()
		nh := mrb.HashNew()
		for _, kv := range RHashEntries(getHash(mrb, self)) {
			v, ok := mrb.yieldOrRaise(blk, kv[0])
			if !ok {
				return nilValue
			}
			mrb.HashSet(nh, v, trueValue)
		}
		_ = mrb.SetIV(self, "@hash", nh)
		return self
	}, "map!", "collect!")
	defBlock(func(mrb *MrbState, self, blk Value) Value {
		groups := mrb.HashNew()
		for _, kv := range RHashEntries(getHash(mrb, self)) {
			k, ok := mrb.yieldOrRaise(blk, kv[0])
			if !ok {
				return nilValue
			}
			g, ok := groups.hash().get(mrb, k)
			if !ok {
				if mrb.exc != nil {
					return nilValue
				}
				g = blank(mrb, self, mrb.HashNew())
				mrb.HashSet(groups, k, g)
			}
			mrb.HashSet(getHash(mrb, g), kv[0], trueValue)
		}
		return groups
	}, "classify")
	// divide by a block of one argument groups by its value; of two, by the
	// connected parts of the relation it answers
	defBlock(func(mrb *MrbState, self, blk Value) Value {
		out := mrb.HashNew()
		if n, err := mrb.Funcall(blk, "arity"); err != nil {
			return mrb.RaiseError(err)
		} else if n.Int() != 2 {
			groups, err := mrb.FuncallArgv(self, mrb.Intern("classify"), nil, blk.proc())
			if err != nil {
				return mrb.RaiseError(err)
			}
			for _, kv := range RHashEntries(groups) {
				mrb.HashSet(out, kv[1], trueValue)
			}
			return blank(mrb, self, out)
		}
		ents := RHashEntries(getHash(mrb, self))
		root := make([]int, len(ents))
		for i := range root {
			root[i] = i
		}
		find := func(i int) int {
			for root[i] != i {
				i = root[i]
			}
			return i
		}
		for i := range ents {
			for j := range i {
				if find(i) == find(j) {
					continue
				}
				a, ok := mrb.yieldOrRaise(blk, ents[i][0], ents[j][0])
				if !ok {
					return nilValue
				}
				if !a.Truthy() {
					continue
				}
				b, ok := mrb.yieldOrRaise(blk, ents[j][0], ents[i][0])
				if !ok {
					return nilValue
				}
				if b.Truthy() {
					ri, rj := find(i), find(j)
					root[max(ri, rj)] = min(ri, rj)
				}
			}
		}
		parts := make(map[int]Value)
		order := mrb.AryNew()
		for i := range ents {
			r := find(i)
			g, ok := parts[r]
			if !ok {
				if mrb.exc != nil {
					return nilValue
				}
				g = blank(mrb, self, mrb.HashNew())
				parts[r] = g
				mrb.AryPush(order, g)
			}
			mrb.HashSet(getHash(mrb, g), ents[i][0], trueValue)
		}
		for _, g := range order.ary().slice() {
			mrb.HashSet(out, g, trueValue)
		}
		return blank(mrb, self, out)
	}, "divide")

	def(ArgsReq(1), func(mrb *MrbState, self Value) Value {
		obj := blank(mrb, self, mrb.hashDup(getHash(mrb, self)))
		if err := addAll(mrb, obj, mrb.GetArgsFirst()); err != nil {
			return mrb.RaiseError(err)
		}
		return obj
	}, "|", "+", "union")
	def(ArgsReq(1), func(mrb *MrbState, self Value) Value {
		shv := getHash(mrb, self)
		arg := mrb.GetArgsFirst()
		if isSet(arg) {
			sh, oh := shv.hash(), getHash(mrb, arg).hash()
			if oh.nlive > 0 && oh.nlive*2 >= sh.nlive {
				nh := newHashCap(mrb, int(sh.nlive))
				if sh.kind == hashIdent {
					nh.kind = hashIdent
				}
				shents := mrb.hashEntries(sh)
				for i := int(sh.head); i < len(shents); i++ {
					e := shents[i]
					if e.k.IsUndef() {
						continue
					}
					if _, found := oh.get(mrb, e.k); !found {
						if mrb.exc != nil {
							return nilValue
						}
						nh.set(mrb, e.k, trueValue)
						if mrb.exc != nil {
							return nilValue
						}
					} else if mrb.exc != nil {
						return nilValue
					}
				}
				return blank(mrb, self, nh.Value())
			}
		}
		nh := mrb.hashDup(shv)
		obj := blank(mrb, self, nh)
		if err := items(mrb, arg, func(v Value) error {
			nh.hash().delete(mrb, v)
			return mrb.takeError()
		}); err != nil {
			return mrb.RaiseError(err)
		}
		return obj
	}, "-", "difference")
	def(ArgsReq(1), func(mrb *MrbState, self Value) Value {
		nh := mrb.HashNew()
		obj := blank(mrb, self, nh)
		in, from := getHash(mrb, self).hash(), mrb.GetArgsFirst()
		// of two Sets the smaller is walked
		if isSet(from) && in.nlive < getHash(mrb, from).hash().nlive {
			in, from = getHash(mrb, from).hash(), self
		}
		own := ownAdd(mrb, obj)
		if err := items(mrb, from, func(v Value) error {
			if _, ok := in.get(mrb, v); ok {
				return addOne(mrb, obj, nh, own, v)
			}
			return mrb.takeError()
		}); err != nil {
			return mrb.RaiseError(err)
		}
		return obj
	}, "&", "intersection")
	def(ArgsReq(1), func(mrb *MrbState, self Value) Value {
		// self's elements first, then those only the argument has
		sh := getHash(mrb, self)
		nh := mrb.hashDup(sh)
		nhp := nh.hash()
		arg := mrb.GetArgsFirst()
		if isSet(arg) {
			getHash(mrb, arg).hash().each(func(k, _ Value) bool {
				if _, had := nhp.delete(mrb, k); !had && mrb.exc == nil {
					nhp.set(mrb, k, trueValue)
				}
				return mrb.exc == nil
			})
			if mrb.exc != nil {
				return nilValue
			}
			return blank(mrb, self, nh)
		}
		oh := mrb.HashNew().hash()
		if err := items(mrb, arg, func(v Value) error {
			oh.set(mrb, v, trueValue)
			return mrb.takeError()
		}); err != nil {
			return mrb.RaiseError(err)
		}
		oh.each(func(k, _ Value) bool {
			if _, had := nhp.delete(mrb, k); !had && mrb.exc == nil {
				nhp.set(mrb, k, trueValue)
			}
			return mrb.exc == nil
		})
		if mrb.exc != nil {
			return nilValue
		}
		return blank(mrb, self, nh)
	}, "^")

	compare := func(fn func(mrb *MrbState, a, b *RHash) bool, names ...string) {
		def(ArgsReq(1), func(mrb *MrbState, self Value) Value {
			b, ok := setArg(mrb)
			if !ok {
				return nilValue
			}
			return BoolValue(fn(mrb, getHash(mrb, self).hash(), b))
		}, names...)
	}
	compare(within, "<=", "subset?")
	compare(func(mrb *MrbState, a, b *RHash) bool { return within(mrb, b, a) }, ">=", "superset?")
	compare(func(mrb *MrbState, a, b *RHash) bool { return a.nlive < b.nlive && within(mrb, a, b) }, "<", "proper_subset?")
	compare(func(mrb *MrbState, a, b *RHash) bool { return b.nlive < a.nlive && within(mrb, b, a) }, ">", "proper_superset?")
	def(ArgsReq(1), func(mrb *MrbState, self Value) Value {
		v := mrb.GetArgsFirst()
		if !isSet(v) {
			return nilValue
		}
		a, b := getHash(mrb, self).hash(), getHash(mrb, v).hash()
		switch {
		case a.nlive < b.nlive && within(mrb, a, b):
			return IntValue(-1)
		case a.nlive > b.nlive && within(mrb, b, a):
			return IntValue(1)
		case a.nlive == b.nlive && within(mrb, a, b):
			return IntValue(0)
		}
		return nilValue
	}, "<=>")
	// intersect?(set or enumerable) and disjoint?
	for _, name := range []string{"intersect?", "disjoint?"} {
		def(ArgsReq(1), func(mrb *MrbState, self Value) Value {
			in, from := getHash(mrb, self).hash(), mrb.GetArgsFirst()
			switch {
			case isSet(from):
				if in.nlive < getHash(mrb, from).hash().nlive {
					in, from = getHash(mrb, from).hash(), self
				}
			case from.Type() != MrbTTArray && !mrb.ObjIsKindOf(from, mrb.enumerableModule):
				return mrb.Raise(mrb.argumentError, "value must be enumerable")
			}
			found := false
			var err error
			if isSet(from) {
				getHash(mrb, from).hash().each(func(k, _ Value) bool {
					_, found = in.get(mrb, k)
					return !found
				})
			} else {
				err = mrb.enumEachFast(from, nilValue, func(ea []Value) (bool, error) {
					_, found = in.get(mrb, mrb.enumSvalue(ea))
					return !found, nil
				})
			}
			if err != nil {
				return mrb.RaiseError(err)
			}
			return BoolValue(found == (name == "intersect?"))
		}, name)
	}
	def(ArgsReq(1), func(mrb *MrbState, self Value) Value {
		v := mrb.GetArgsFirst()
		if !isSet(v) {
			return falseValue
		}
		a, b := getHash(mrb, self).hash(), getHash(mrb, v).hash()
		return BoolValue(a == b || a.nlive == b.nlive && within(mrb, a, b))
	}, "==", "eql?")
	def(ArgsNone(), func(mrb *MrbState, self Value) Value {
		n, err := mrb.hashDigest(getHash(mrb, self).hash())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return IntValue(n)
	}, "hash")

	def(ArgsOpt(1), func(mrb *MrbState, self Value) Value {
		sep := nilValue
		if a := mrb.GetArgs(); len(a) > 0 {
			sep = a[0]
		}
		v, err := mrb.Funcall(mrb.HashKeys(getHash(mrb, self)), "join", sep)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, "join")
	// flatten replaces the Sets in a Set by their elements
	flatten := func(mrb *MrbState, self Value) (nh Value, had bool, err error) {
		nh = mrb.HashNew()
		k := mrb.enumRootsMark()
		defer k.release()
		mrb.enumKeeper().keep(nh)
		var walk func(set Value, up []*RHash) error
		walk = func(set Value, up []*RHash) error {
			h := getHash(mrb, set).hash()
			for _, u := range up {
				if u == h {
					return mrb.errorf(mrb.argumentError, "tried to flatten recursive Set")
				}
			}
			up = append(up, h)
			return items(mrb, set, func(v Value) error {
				if isSet(v) {
					had = true
					return walk(v, up)
				}
				mrb.HashSet(nh, v, trueValue)
				return nil
			})
		}
		err = walk(self, nil)
		return nh, had, err
	}
	def(ArgsNone(), func(mrb *MrbState, self Value) Value {
		nh, _, err := flatten(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return blank(mrb, self, nh)
	}, "flatten")
	def(ArgsNone(), func(mrb *MrbState, self Value) Value {
		if _, ok := mut(mrb, self); !ok {
			return nilValue
		}
		nh, had, err := flatten(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !had {
			return nilValue
		}
		_ = mrb.SetIV(self, "@hash", nh)
		return self
	}, "flatten!")

	def(ArgsNone(), func(mrb *MrbState, self Value) Value {
		h, name := getHash(mrb, self).hash(), mrb.ClassName(mrb.ObjClass(self))
		open, end := name+"[", "]"
		if mrb.ObjClass(self) != sc {
			open, end = "#<"+name+": {", "}>"
		}
		if !mrb.inspectPush(self.basic()) {
			return mrb.StrNew(open + "..." + end)
		}
		defer mrb.inspectPop()
		var b strings.Builder
		b.WriteString(open)
		for i, kv := range RHashEntries(h.Value()) {
			if i > 0 {
				b.WriteString(", ")
			}
			v, err := mrb.Inspect(kv[0])
			if err != nil {
				return mrb.RaiseError(err)
			}
			b.WriteString(v)
		}
		b.WriteString(end)
		return mrb.StrNew(b.String())
	}, "inspect", "to_s")

	mrb.DefineMethodV(mrb.enumerableModule, "to_set", func(mrb *MrbState, self Value) Value {
		var blk *RProc
		if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
			blk = b.proc()
		}
		s, err := mrb.FuncallArgv(sc.Value(), mrb.Intern("new"), []Value{self}, blk)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return s
	}, ArgsNone())
	def(ArgsNone(), func(mrb *MrbState, self Value) Value {
		if mrb.ObjClass(self) == sc && mrb.GetArgsBlock().IsNil() {
			return self
		}
		var blk *RProc
		if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
			blk = b.proc()
		}
		s, err := mrb.FuncallArgv(sc.Value(), mrb.Intern("new"), []Value{self}, blk)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return s
	}, "to_set")
}
