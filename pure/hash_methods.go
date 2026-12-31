// Ruby methods of Hash.
// Port of: src/hash.c, mrbgems/mruby-hash-ext

package pure

import (
	"slices"
	"strings"
)

const hashFlagRuby2Kw = 16

// mappedKey is k's entry in mapping (nil: none).
func mappedKey(mrb *MrbState, mapping *RHash, k Value) (Value, bool) {
	if mapping == nil {
		return nilValue, false
	}
	return mapping.get(mrb, k)
}

// transformKeysMapping is the Hash argument of transform_keys(!), nil when
// none was given; false after an exception.
func transformKeysMapping(mrb *MrbState) (*RHash, bool) {
	a := mrb.GetArgs()
	if len(a) == 0 {
		return nil, true
	}
	v, err := mrb.convertType(a[0], MrbTTHash, "Hash", "to_hash")
	if err != nil {
		mrb.RaiseError(err)
		return nil, false
	}
	mrb.GCProtect(v)
	return v.hash(), true
}

// hashLike is a new empty Hash that compares its keys as src does.
func hashLike(mrb *MrbState, src *RHash) Value {
	nh := newHashCap(mrb, int(src.nlive))
	if src.kind == hashIdent {
		nh.kind = hashIdent
	}
	return nh.Value()
}

// hashOwnDefault reports whether self is of a class with a #default of its
// own, which Hash#[] then asks for a missing key.
func (mrb *MrbState) hashOwnDefault(self Value) bool {
	c := mrb.ClassOf(self)
	if c == mrb.hashClass {
		return false
	}
	m, owner := mrb.FindMethod(c, mrb.Intern("default"))
	return m.Defined() && realOwner(owner) != mrb.hashClass
}

var hashBuiltinAref = func(mrb *MrbState, self Value) Value {
	k := mrb.GetArgsFirst()
	h := self.hash()
	if v, ok := h.get(mrb, k); ok {
		return v
	}
	if mrb.exc != nil {
		return nilValue
	}
	if mrb.hashOwnDefault(self) {
		v, err := mrb.Funcall(self, "default", k)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	if h.defProcID != 0 {
		v, err := mrb.Yield(h.defProcVal(mrb), self, k)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	return h.ifnone
}

func (mrb *MrbState) initHash() {
	hc := mrb.hashClass
	// __pat_values(keys): the values of keys in order, or false when one is
	// missing (the key check of a hash pattern, which the compiler emits)
	// Port of: src/hash.c (mrb_hash_pat_values)
	mrb.DefineMethodV(hc, "__pat_values", func(mrb *MrbState, self Value) Value {
		keys := mrb.GetArgsFirst()
		if keys.Type() != MrbTTArray {
			return mrb.Raise(mrb.typeError, "expected Array")
		}
		h := self.hash()
		out := make([]Value, 0, len(keys.ary().slice()))
		// a key's #hash or #eql? can replace keys: read it afresh each time
		for i := 0; i < len(keys.ary().slice()); i++ {
			v, ok := h.get(mrb, keys.ary().slice()[i])
			if !ok {
				return falseValue
			}
			out = append(out, v)
		}
		return mrb.AryNewFromValues(out...)
	}, ArgsReq(1))
	// __except(keys): a new hash without keys (a hash pattern's **rest)
	// Port of: src/hash.c (mrb_hash_except_keys)
	mrb.DefineMethodV(hc, "__except", func(mrb *MrbState, self Value) Value {
		keys := mrb.GetArgsFirst()
		if keys.Type() != MrbTTArray {
			return mrb.Raise(mrb.typeError, "expected Array")
		}
		var entries [][2]Value
		self.hash().each(func(k, v Value) bool {
			entries = append(entries, [2]Value{k, v})
			return true
		})
		result := mrb.HashNew()
		for _, e := range entries {
			found := false
			for i := 0; i < len(keys.ary().slice()); i++ {
				eq, err := mrb.Funcall(e[0], "==", keys.ary().slice()[i])
				if err != nil {
					return mrb.RaiseError(err)
				}
				if eq.Truthy() {
					found = true
					break
				}
			}
			if !found {
				mrb.HashSet(result, e[0], e[1])
			}
		}
		return result
	}, ArgsReq(1))
	// what a hash pattern reads from a #deconstruct_keys that answered no
	// Hash: CRuby's TypeError
	// Port of: src/kernel.c (obj_pat_values)
	mrb.DefineMethodV(mrb.kernelModule, "__pat_values", func(mrb *MrbState, self Value) Value {
		return mrb.Raise(mrb.typeError, "deconstruct_keys must return Hash")
	}, ArgsReq(1))
	// __value_eq(key, val): whether hsh[key] is val (identity, then a
	// builtin ==), false without the key, :send when a Ruby == must decide
	// (the helper of mruby-hash-ext's <, <=, >, >=)
	// Port of: mrbgems/mruby-hash-ext/src/hash_ext.c (hash_value_eq)
	mrb.DefineMethodV(hc, "__value_eq", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		v, ok := self.hash().get(mrb, a[0])
		if !ok {
			return falseValue
		}
		if v == a[1] {
			return trueValue
		}
		return SymbolValue(mrb.Intern("send"))
	}, ArgsReq(2))
	mrb.DefineClassMethodV(hc, "ruby2_keywords_hash", func(mrb *MrbState, _ Value) Value {
		h := mrb.GetArgsFirst()
		if h.Type() != MrbTTHash {
			return mrb.Raise(mrb.typeError, "no implicit conversion into Hash")
		}
		dup, err := mrb.Funcall(h, "dup")
		if err != nil {
			return mrb.RaiseError(err)
		}
		dup.basic().flags |= hashFlagRuby2Kw
		return dup
	}, ArgsReq(1))
	mrb.DefineClassMethodV(hc, "ruby2_keywords_hash?", func(mrb *MrbState, _ Value) Value {
		h := mrb.GetArgsFirst()
		if h.Type() != MrbTTHash {
			return mrb.Raise(mrb.typeError, "no implicit conversion into Hash")
		}
		return BoolValue(h.basic().flags&hashFlagRuby2Kw != 0)
	}, ArgsReq(1))
	mrb.DefineClassMethodV(hc, "try_convert", func(mrb *MrbState, _ Value) Value {
		return mrb.tryConvert(mrb.GetArgsFirst(), MrbTTHash, "Hash", "to_hash")
	}, ArgsReq(1))
	// Hash.[]: a Hash of a Hash, of [key, value] pairs or of keys and values
	bracket := func(mrb *MrbState) Value {
		args := mrb.GetArgs()
		if len(args) == 0 {
			return mrb.HashNew()
		}
		if len(args) == 1 {
			a := args[0]
			if a.Type() != MrbTTHash && a.Type() != MrbTTArray {
				for _, c := range []struct {
					tt           Type
					name, method string
				}{{MrbTTHash, "Hash", "to_hash"}, {MrbTTArray, "Array", "to_ary"}} {
					v := mrb.tryConvert(a, c.tt, c.name, c.method)
					if mrb.exc != nil {
						return nilValue
					}
					if !v.IsNil() {
						a = v
						break
					}
				}
			}
			if a.Type() == MrbTTHash {
				if a.hash().kind == hashIdent {
					// the new Hash compares by eql?
					h := mrb.HashNew()
					for _, e := range slices.Clone(mrb.hashEntries(a.hash())) {
						if !e.k.IsUndef() {
							mrb.HashSet(h, e.k, e.v)
						}
					}
					return h
				}
				h := mrb.hashDup(a)
				h.hash().ifnone, h.hash().defProcID = nilValue, 0
				return h
			}
			if a.Type() == MrbTTArray {
				h := mrb.HashNew()
				for _, elem := range a.ary().live() {
					if elem.Type() != MrbTTArray {
						return mrb.Raise(mrb.argumentError, "wrong element type in Hash[]")
					}
					pair := slices.Clone(elem.ary().slice()) // #hash of a key may change it
					switch len(pair) {
					case 1:
						mrb.HashSet(h, pair[0], nilValue)
					case 2:
						mrb.HashSet(h, pair[0], pair[1])
					default:
						return mrb.Raisef(mrb.argumentError, "invalid number of elements (%d for 1..2)", len(pair))
					}
				}
				return h
			}
		}
		if len(args)%2 != 0 {
			return mrb.Raise(mrb.argumentError, "odd number of arguments for Hash")
		}
		h := mrb.HashNew()
		for i := 0; i < len(args); i += 2 {
			mrb.HashSet(h, args[i], args[i+1])
		}
		return h
	}
	mrb.DefineClassMethodV(hc, "[]", func(mrb *MrbState, self Value) Value {
		h := bracket(mrb)
		// a subclass's [] makes one of it
		if c := self.class(); c != nil && c != mrb.hashClass && h.Type() == MrbTTHash {
			h.basic().setClass(c)
		}
		return h
	}, ArgsAny())
	mrb.DefineMethodV(hc, "initialize", func(mrb *MrbState, self Value) Value {
		h := self.hash()
		a, b := mrb.positionalArgs(), mrb.GetArgsBlock()
		if kw := mrb.KeywordArgsValue(); !kw.IsNil() {
			var unknown []Value
			for _, k := range hashKeysOf(kw) {
				if !k.IsSym() || mrb.Name(k.Sym()) != "capacity" {
					unknown = append(unknown, k)
					continue
				}
				// only checked: a Hash grows as it fills
				v, _ := kw.hash().get(mrb, k)
				if _, err := mrb.convertType(v, MrbTTInteger, "Integer", "to_int"); err != nil {
					return mrb.RaiseError(err)
				}
			}
			if len(unknown) > 0 {
				names := make([]string, len(unknown))
				for i, k := range unknown {
					names[i] = mrb.inspectString(k)
				}
				return mrb.Raisef(mrb.argumentError, "%s", keywordsMessage("unknown", names))
			}
		}
		if len(a) > 1 {
			return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 0..1)", len(a))
		}
		if len(a) > 0 {
			if b.Type() == MrbTTProc {
				return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 0)", len(a))
			}
			h.ifnone = a[0]
			mrb.wb(&h.RBasic, h.ifnone)
		}
		if b.Type() == MrbTTProc {
			mrb.setHashDefProc(h, b.proc())
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodV(hc, "default", func(mrb *MrbState, self Value) Value {
		h := self.hash()
		if args := mrb.GetArgs(); len(args) > 0 && h.defProcID != 0 {
			v, err := mrb.Yield(h.defProcVal(mrb), self, args[0])
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		return h.ifnone
	}, ArgsOpt(1))
	mrb.DefineMethodV(hc, "default=", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		v := mrb.GetArgsFirst()
		h := self.hash()
		h.ifnone = v
		h.defProcID = 0
		mrb.wb(&h.RBasic, v)
		return v
	}, ArgsReq(1))
	mrb.DefineMethodV(hc, "default_proc", func(mrb *MrbState, self Value) Value {
		if h := self.hash(); h.defProcID != 0 {
			return h.defProcVal(mrb)
		}
		return nilValue
	}, ArgsNone())
	mrb.DefineMethodV(hc, "default_proc=", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		v := mrb.GetArgsFirst()
		h := self.hash()
		if v.IsNil() {
			h.defProcID, h.ifnone = 0, nilValue
			return nilValue
		}
		if v.Type() != MrbTTProc {
			return mrb.Raise(mrb.typeError, "wrong default_proc type (expected Proc)")
		}
		h.ifnone = nilValue
		mrb.setHashDefProc(h, v.proc())
		return v
	}, ArgsReq(1))
	mrb.DefineMethodRaw(hc, mrb.sym.aref, Method{Func: hashBuiltinAref, Aspec: ArgsReq(1), special: methodHashAref})
	mrb.DefineMethodV(hc, "clear", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		self.hash().clear(mrb)
		return self
	}, ArgsNone())
	mrb.DefineMethodV(hc, "[]=", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		a := mrb.GetArgs()
		h := self.hash()
		if h.iter > 0 {
			if err := h.addErr(mrb, a[0]); err != nil {
				return mrb.RaiseError(err)
			}
			if mrb.exc != nil {
				return nilValue
			}
		}
		h.set(mrb, a[0], a[1])
		if mrb.exc != nil {
			return nilValue
		}
		return a[1]
	}, ArgsReq(2))
	mrb.DefineMethodV(hc, "fetch", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if len(a) > 1 && !mrb.iterBlock().IsNil() && !mrb.warnBlockSupersedes() {
			return nilValue
		}
		if v, ok := self.hash().get(mrb, a[0]); ok {
			return v
		}
		if mrb.exc != nil {
			return nilValue
		}
		if b := mrb.iterBlock(); !b.IsNil() {
			v, _ := mrb.yieldOrRaise(b, a[0])
			return v
		}
		if len(a) > 1 {
			return a[1]
		}
		return mrb.RaiseError(mrb.keyErr(self, a[0]))
	}, ArgsArg(1, 1))
	mrb.DefineMethodRaw(hc, mrb.Intern("key?"), Method{Func: func(mrb *MrbState, self Value) Value {
		_, ok := self.hash().get(mrb, mrb.GetArgsFirst())
		return BoolValue(ok)
	}, Aspec: ArgsReq(1), special: methodHashKeyP})
	mrb.Funcall(hc.Value(), "alias_method", SymbolValue(mrb.Intern("has_key?")), SymbolValue(mrb.Intern("key?")))
	mrb.Funcall(hc.Value(), "alias_method", SymbolValue(mrb.Intern("include?")), SymbolValue(mrb.Intern("key?")))
	mrb.Funcall(hc.Value(), "alias_method", SymbolValue(mrb.Intern("member?")), SymbolValue(mrb.Intern("key?")))
	hasVal := func(mrb *MrbState, self Value) Value {
		target := mrb.GetArgsFirst()
		found := false
		var err error
		self.hash().each(func(k, v Value) bool {
			if v.Identical(target) {
				found = true
				return false
			}
			var r Value
			r, err = mrb.Funcall(v, "==", target)
			if err != nil {
				return false
			}
			if r.Truthy() {
				found = true
				return false
			}
			return true
		})
		if err != nil {
			return mrb.RaiseError(err)
		}
		return BoolValue(found)
	}
	// Hash#key(value): the first key whose value == value, or nil (rb_hash_key)
	mrb.DefineMethodV(hc, "key", func(mrb *MrbState, self Value) Value {
		target := mrb.GetArgsFirst()
		key := nilValue
		var err error
		self.hash().each(func(k, v Value) bool {
			if !v.Identical(target) {
				var r Value
				if r, err = mrb.Funcall(v, "==", target); err != nil || !r.Truthy() {
					return err == nil
				}
			}
			key = k
			return false
		})
		if err != nil {
			return mrb.RaiseError(err)
		}
		return key
	}, ArgsReq(1))
	mrb.DefineMethodV(hc, "value?", hasVal, ArgsReq(1))
	mrb.DefineMethodV(hc, "has_value?", hasVal, ArgsReq(1))
	// Hash#delete in Go (mrblib's is a Ruby wrapper around __delete: one
	// bytecode frame per call; it is a single C function in MRI).
	mrb.DefineMethodV(hc, "delete", func(mrb *MrbState, self Value) Value {
		key := mrb.GetArgsFirst()
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		v, found := self.hash().delete(mrb, key)
		if found {
			return mrb.takenOut(v)
		}
		if mrb.exc != nil {
			return nilValue
		}
		if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
			r, err := mrb.Yield(b, key)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return r
		}
		return nilValue
	}, ArgsReq(1))
	mrb.DefineMethodV(hc, "__delete", func(mrb *MrbState, self Value) Value {
		v, _ := self.hash().delete(mrb, mrb.GetArgsFirst())
		return mrb.takenOut(v)
	}, ArgsReq(1))
	mrb.DefineMethodV(hc, "shift", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		h := self.hash()
		var fk, fv Value
		found := false
		h.each(func(k, v Value) bool {
			fk, fv = k, v
			found = true
			return false
		})
		if !found {
			return nilValue // not the default, since Ruby 3.2
		}
		h.delete(mrb, fk)
		return mrb.aryValue([]Value{fk, fv})
	}, ArgsNone())
	mrb.DefineMethodV(hc, "__merge", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		h := self.hash()
		for _, other := range mrb.GetArgs() {
			if other.Type() != MrbTTHash {
				return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into Hash", mrb.typeNameForError(other))
			}
			other.hash().each(func(k, v Value) bool {
				h.set(mrb, k, v)
				return true
			})
		}
		return self
	}, ArgsAny())
	hashMergeInto := func(mrb *MrbState, self Value, args []Value, blk Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		h := self.hash()
		var err error
		for _, other := range args {
			if other.Type() != MrbTTHash {
				other, err = mrb.convertType(other, MrbTTHash, "Hash", "to_hash")
				if err != nil {
					return mrb.RaiseError(err)
				}
			}
			other.hash().each(func(k, v Value) bool {
				if !blk.IsNil() {
					if old, ok := h.get(mrb, k); ok {
						v, err = mrb.Yield(blk, k, old, v)
						if err != nil {
							return false
						}
					}
				}
				h.set(mrb, k, v)
				return true
			})
			if err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}
	mrb.DefineMethodV(hc, "merge!", func(mrb *MrbState, self Value) Value {
		return hashMergeInto(mrb, self, mrb.GetArgs(), mrb.iterBlock())
	}, ArgsAny())
	mrb.AliasMethod(hc, mrb.Intern("update"), mrb.Intern("merge!"))
	mrb.DefineMethodV(hc, "merge", func(mrb *MrbState, self Value) Value {
		dup := mrb.hashDup(self)
		dup.basic().classID = self.basic().classID // a subclass's own (rb_hash_dup)
		return hashMergeInto(mrb, dup, mrb.GetArgs(), mrb.iterBlock())
	}, ArgsAny())
	mrb.DefineMethodV(hc, "replace", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		other, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTHash, "Hash", "to_hash")
		if err != nil {
			return mrb.RaiseError(err)
		}
		h := self.hash()
		h.kind = hashEmpty
		h.clear(mrb)
		oh := other.hash()
		if oh.kind == hashIdent {
			h.kind = hashIdent
		}
		h.ifnone = oh.ifnone
		h.defProcID = oh.defProcID
		mrb.wb(&h.RBasic, h.ifnone)
		if h.defProcID != 0 {
			mrb.wbBasic(&h.RBasic, mrb.objs[h.defProcID])
		}
		oh.each(func(k, v Value) bool {
			h.set(mrb, k, v)
			return mrb.exc == nil
		})
		return self
	}, ArgsReq(1))
	mrb.AliasMethod(hc, mrb.Intern("store"), mrb.Intern("[]="))
	size := func(mrb *MrbState, self Value) Value { return IntValue(int64(self.hash().size())) }
	mrb.DefineMethodRaw(hc, mrb.Intern("size"), Method{Func: size, Aspec: ArgsNone(), special: methodHashSize})
	mrb.DefineMethodRaw(hc, mrb.Intern("length"), Method{Func: size, Aspec: ArgsNone(), special: methodHashSize})
	// what the compiler calls for `[1, **h]`: no hash in it when h is empty
	mrb.DefineMethodRaw(hc, mrb.Intern("__empty?"), Method{Func: func(mrb *MrbState, self Value) Value { return BoolValue(self.hash().size() == 0) }, Aspec: ArgsNone()})
	mrb.DefineMethodRaw(hc, mrb.Intern("empty?"), Method{Func: func(mrb *MrbState, self Value) Value { return BoolValue(self.hash().size() == 0) }, Aspec: ArgsNone(), special: methodHashEmptyP})
	mrb.DefineMethodV(hc, "compare_by_identity", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		h := self.hash()
		if h.kind != hashIdent {
			h.kind = hashIdent
			h.reindex(mrb)
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(hc, "compare_by_identity?", func(mrb *MrbState, self Value) Value {
		return BoolValue(self.hash().kind == hashIdent)
	}, ArgsNone())
	mrb.DefineMethodV(hc, "keys", func(mrb *MrbState, self Value) Value {
		out := mrb.aryBuf(self.hash().size())
		self.hash().each(func(k, v Value) bool { out = append(out, k); return true })
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(hc, "values", func(mrb *MrbState, self Value) Value {
		out := mrb.aryBuf(self.hash().size())
		self.hash().each(func(k, v Value) bool { out = append(out, v); return true })
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(hc, "values_at", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		out := make([]Value, len(args))
		h := self.hash()
		for i, k := range args {
			if v, ok := h.get(mrb, k); ok {
				out[i] = v
				continue
			}
			v, err := mrb.Funcall(self, "default", k)
			if err != nil {
				return mrb.RaiseError(err)
			}
			mrb.GCProtect(v)
			out[i] = v
		}
		return mrb.aryValue(out)
	}, ArgsAny())
	mrb.DefineMethodV(hc, "slice", func(mrb *MrbState, self Value) Value {
		h := self.hash()
		nh := mrb.HashNew()
		if h.kind == hashIdent {
			nh.hash().kind = hashIdent
		}
		for _, k := range mrb.GetArgs() {
			if v, ok := h.get(mrb, k); ok {
				mrb.HashSet(nh, k, v)
			}
		}
		return nh
	}, ArgsAny())
	mrb.DefineMethodV(hc, "except", func(mrb *MrbState, self Value) Value {
		nh := mrb.hashDup(self)
		h := nh.hash()
		h.ifnone, h.defProcID = nilValue, 0
		for _, k := range mrb.GetArgs() {
			h.delete(mrb, k)
		}
		return nh
	}, ArgsAny())
	mrb.DefineMethodV(hc, "invert", func(mrb *MrbState, self Value) Value {
		nh := mrb.HashNew()
		self.hash().each(func(k, v Value) bool { mrb.HashSet(nh, v, k); return true })
		return nh
	}, ArgsNone())
	mrb.DefineMethodV(hc, "transform_keys", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		mapping, ok := transformKeysMapping(mrb)
		if !ok {
			return nilValue
		}
		nh := mrb.HashNew()
		var err error
		self.hash().each(func(k, v Value) bool {
			nk := k
			if m, ok := mappedKey(mrb, mapping, k); ok {
				nk = m // a mapping (Ruby 3.0) wins over the block
			} else if !blk.IsNil() {
				nk, err = mrb.Yield(blk, k)
				if err != nil {
					return false
				}
			}
			mrb.HashSet(nh, nk, v)
			return true
		})
		if err != nil {
			return mrb.RaiseError(err)
		}
		return nh
	}, ArgsOpt(1))
	mrb.DefineMethodV(hc, "transform_keys!", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		blk := mrb.iterBlock()
		mapping, ok := transformKeysMapping(mrb)
		if !ok {
			return nilValue
		}
		var keys, vals []Value
		var err error
		self.hash().each(func(k, v Value) bool {
			nk := k
			if m, ok := mappedKey(mrb, mapping, k); ok {
				nk = m // a mapping (Ruby 3.0) wins over the block
			} else if !blk.IsNil() {
				nk, err = mrb.Yield(blk, k)
				if err != nil {
					return false
				}
			}
			keys = append(keys, nk)
			vals = append(vals, v)
			return true
		})
		h := self.hash()
		if err != nil {
			// the pairs before the one that raised have moved
			made := mrb.HashNew()
			i := 0
			var old []Value
			h.each(func(k, _ Value) bool {
				if i++; i > len(keys) {
					return false
				}
				old = append(old, k)
				return true
			})
			for i, k := range old {
				if _, ok := made.hash().get(mrb, k); !ok {
					h.delete(mrb, k)
				}
				h.set(mrb, keys[i], vals[i])
				made.hash().set(mrb, keys[i], trueValue)
			}
			return mrb.RaiseError(err)
		}
		h.clear(mrb)
		for i := range keys {
			h.set(mrb, keys[i], vals[i])
			if mrb.exc != nil {
				return nilValue
			}
		}
		return self
	}, ArgsOpt(1))
	mrb.DefineMethodV(hc, "transform_values", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		h := self.hash()
		if !blk.IsNil() {
			if br, ok := mrb.newBlockRunner(blk); ok {
				if h.dead == 0 && h.head == 0 {
					nh := mrb.hashDup(self)
					nhp := nh.hash()
					nhp.ifnone = nilValue
					nhp.defProcID = 0
					h.iter++
					defer func() { h.iter-- }()
					if err := br.run(func() error {
						hents := mrb.hashEntries(h)
						nhents := mrb.hashEntries(nhp)
						for i := 0; i < len(hents); i++ {
							nv, err := br.call1(hents[i].v)
							if err != nil {
								return err
							}
							nhents[i].v = nv
							mrb.wb(&nhp.RBasic, nv)
						}
						return nil
					}); err != nil {
						return mrb.RaiseError(err)
					}
					return nh
				}
				nh := hashLike(mrb, h)
				nhp := nh.hash()
				h.iter++
				defer func() { h.iter-- }()
				if err := br.run(func() error {
					hents := mrb.hashEntries(h)
					for i := int(h.head); i < len(hents); i++ {
						e := hents[i]
						if e.k.IsUndef() {
							continue
						}
						nv, err := br.call1(e.v)
						if err != nil {
							return err
						}
						nhp.set(mrb, e.k, nv)
					}
					return nil
				}); err != nil {
					return mrb.RaiseError(err)
				}
				return nh
			}
		}
		nh := hashLike(mrb, h)
		var err error
		h.each(func(k, v Value) bool {
			nv := v
			if !blk.IsNil() {
				nv, err = mrb.Yield(blk, v)
				if err != nil {
					return false
				}
			}
			mrb.HashSet(nh, k, nv)
			return true
		})
		if err != nil {
			return mrb.RaiseError(err)
		}
		return nh
	}, ArgsNone())
	mrb.DefineMethodV(hc, "transform_values!", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		blk := mrb.iterBlock()
		var err error
		h := self.hash()
		h.each(func(k, v Value) bool {
			if !blk.IsNil() {
				var nv Value
				nv, err = mrb.Yield(blk, v)
				if err != nil {
					return false
				}
				h.set(mrb, k, nv)
			}
			return true
		})
		if err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}, ArgsNone())
	hashFilterInPlace := func(mrb *MrbState, self Value, name string, keep, nilIfUnchanged bool) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		blk := mrb.iterBlock()
		if blk.Type() != MrbTTProc {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern(name)))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		h := self.hash()
		var toDelete []Value
		var err error
		h.each(func(k, v Value) bool {
			r, yErr := mrb.Yield(blk, k, v)
			if yErr != nil {
				err = yErr
				return false
			}
			if r.Truthy() != keep {
				toDelete = append(toDelete, k)
			}
			return true
		})
		// also when the block raised: what it chose before that is gone
		for _, k := range toDelete {
			h.delete(mrb, k)
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		if len(toDelete) == 0 && nilIfUnchanged {
			return nilValue
		}
		return self
	}
	mrb.DefineMethodV(hc, "keep_if", func(mrb *MrbState, self Value) Value {
		return hashFilterInPlace(mrb, self, "keep_if", true, false)
	}, ArgsNone())
	mrb.DefineMethodV(hc, "delete_if", func(mrb *MrbState, self Value) Value {
		return hashFilterInPlace(mrb, self, "delete_if", false, false)
	}, ArgsNone())
	mrb.DefineMethodV(hc, "select!", func(mrb *MrbState, self Value) Value {
		return hashFilterInPlace(mrb, self, "select!", true, true)
	}, ArgsNone())
	mrb.DefineMethodV(hc, "reject!", func(mrb *MrbState, self Value) Value {
		return hashFilterInPlace(mrb, self, "reject!", false, true)
	}, ArgsNone())
	mrb.DefineMethodV(hc, "compact", func(mrb *MrbState, self Value) Value {
		src := self.hash()
		out := hashLike(mrb, src).hash()
		out.ifnone, out.defProcID = src.ifnone, src.defProcID
		if mrb.nurseryStart != 0 {
			mrb.wb(&out.RBasic, out.ifnone)
			if out.defProcID != 0 {
				mrb.wbBasic(&out.RBasic, mrb.objs[out.defProcID])
			}
		}
		src.each(func(k, v Value) bool {
			if !v.IsNil() {
				out.set(mrb, k, v)
			}
			return true
		})
		return out.Value()
	}, ArgsNone())
	mrb.DefineMethodV(hc, "compact!", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		var keys []Value
		h := self.hash()
		h.each(func(k, v Value) bool {
			if v.IsNil() {
				keys = append(keys, k)
			}
			return true
		})
		if len(keys) == 0 {
			return nilValue
		}
		for _, k := range keys {
			h.delete(mrb, k)
		}
		return self
	}, ArgsNone())
	each := func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		h := self.hash()
		h.iter++
		defer func() { h.iter-- }()
		if hashBlockDestructuresPair(blk) {
			if br, ok := mrb.newBlockRunner(blk); ok {
				if err := br.run(func() error {
					for i := int(h.head); i < len(mrb.hashEntries(h)); i++ {
						e := mrb.hashEntries(h)[i]
						if e.k.IsUndef() {
							continue
						}
						if _, err := br.call2(e.k, e.v); err != nil {
							return err
						}
					}
					return nil
				}); err != nil {
					return mrb.RaiseError(err)
				}
				return self
			}
			var pair [2]Value
			for i := int(h.head); i < len(mrb.hashEntries(h)); i++ {
				e := mrb.hashEntries(h)[i]
				if e.k.IsUndef() {
					continue
				}
				pair[0], pair[1] = e.k, e.v
				if _, err := mrb.YieldArgv(blk, pair[:]); err != nil {
					return mrb.RaiseError(err)
				}
			}
		} else {
			if br, ok := mrb.newBlockRunner(blk); ok {
				if err := br.run(func() error {
					for i := int(h.head); i < len(mrb.hashEntries(h)); i++ {
						e := mrb.hashEntries(h)[i]
						if e.k.IsUndef() {
							continue
						}
						if _, err := br.call1(mrb.AryNewFromValues(e.k, e.v)); err != nil {
							return err
						}
					}
					return nil
				}); err != nil {
					return mrb.RaiseError(err)
				}
				return self
			}
			var one [1]Value
			for i := int(h.head); i < len(mrb.hashEntries(h)); i++ {
				e := mrb.hashEntries(h)[i]
				if e.k.IsUndef() {
					continue
				}
				one[0] = mrb.AryNewFromValues(e.k, e.v)
				if _, err := mrb.YieldArgv(blk, one[:]); err != nil {
					return mrb.RaiseError(err)
				}
			}
		}
		return self
	}
	mrb.DefineMethodV(hc, "each", each, ArgsNone())
	mrb.DefineMethodV(hc, "each_pair", each, ArgsNone())
	mrb.DefineMethodV(hc, "to_h", hashToH, ArgsNone())
	mrb.DefineMethodV(hc, "to_hash", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	inspect := func(mrb *MrbState, self Value) Value {
		if !mrb.inspectPush(self.basic()) {
			return mrb.StrNew("{...}")
		}
		defer mrb.inspectPop()
		var sb strings.Builder
		sb.WriteByte('{')
		first := true
		var err error
		self.hash().each(func(k, v Value) bool {
			if !first {
				sb.WriteString(", ")
			}
			first = false
			if k.IsSym() && symbolLabel(mrb.Name(k.Sym())) {
				sb.WriteString(mrb.Name(k.Sym()) + ": ")
			} else if k.IsSym() {
				sb.WriteString(StrInspect([]byte(mrb.Name(k.Sym()))) + ": ")
			} else {
				var s string
				if s, err = mrb.Inspect(k); err != nil {
					return false
				}
				sb.WriteString(s + " => ")
			}
			var s string
			if s, err = mrb.Inspect(v); err != nil {
				return false
			}
			sb.WriteString(s)
			return true
		})
		if err != nil {
			return mrb.RaiseError(err)
		}
		sb.WriteByte('}')
		return mrb.StrNew(sb.String())
	}
	mrb.DefineMethodV(hc, "inspect", inspect, ArgsNone())
	mrb.DefineMethodV(hc, "to_s", inspect, ArgsNone())
	mrb.DefineMethodRaw(hc, mrb.sym.eqlP, Method{Func: hashEqlMethod, Aspec: ArgsReq(1), special: methodHashEql})
	mrb.DefineMethodRaw(hc, mrb.sym.hash, Method{Func: hashDigestMethod, Aspec: ArgsNone(), special: methodHashDigest})
	mrb.DefineMethodV(hc, "==", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if self.Identical(o) {
			return trueValue
		}
		if o.Type() != MrbTTHash {
			return mrb.eqOther(self, o, "to_hash")
		}
		if o.hash().size() != self.hash().size() {
			return falseValue
		}
		if mrb.eqEnter(self, o) {
			return trueValue
		}
		defer mrb.eqLeave()
		eq := true
		var err error
		self.hash().each(func(k, v Value) bool {
			w, ok := o.hash().get(mrb, k)
			if !ok {
				eq = false
				return false
			}
			var r Value
			if r, err = mrb.eqValue(v, w); err != nil || !r.Truthy() {
				eq = false
				return false
			}
			return true
		})
		if err != nil {
			return mrb.RaiseError(err)
		}
		return BoolValue(eq)
	}, ArgsReq(1))
}

// A non-lambda block with exactly two required parameters will destructure
// the Array that Hash iteration yields, so it can receive k and v directly.
// hashToH is Hash#to_h: self (a Hash of a subclass copied into a Hash), or
// with a block the Hash of the [key, value] pairs it makes of each key and
// value, which it gets as two values (rb_hash_to_h_block).
func hashToH(mrb *MrbState, self Value) Value {
	blk := mrb.GetArgsBlock()
	if blk.IsNil() {
		if mrb.ObjClass(self) == mrb.hashClass {
			return self
		}
		return mrb.hashDup(self) // a Hash with the same default
	}
	h := mrb.HashNew()
	var err error
	self.hash().each(func(k, v Value) bool {
		var r Value
		if r, err = mrb.Yield(blk, k, v); err != nil {
			return false
		}
		pv := r
		if r.Type() != MrbTTArray {
			var ok bool
			if pv, ok, err = mrb.CheckFuncall(r, mrb.Intern("to_ary")); err != nil {
				return false
			}
			if !ok {
				pv = r
			}
			if pv.Type() != MrbTTArray {
				err = mrb.errorf(mrb.typeError, "wrong element type %s (expected array)", mrb.typeNameForError(r))
				return false
			}
		}
		if pa := pv.ary().slice(); len(pa) != 2 {
			err = mrb.errorf(mrb.argumentError, "element has wrong array length (expected 2, was %d)", len(pa))
			return false
		}
		h.hash().set(mrb, pv.ary().slice()[0], pv.ary().slice()[1])
		return true
	})
	if err != nil {
		return mrb.RaiseError(err)
	}
	return h
}

// hashLambdaSpreadsPair reports whether Hash#map and #find give lambda blk
// a [key, value] pair as two values: one requiring two or more (MRI's
// rb_block_call2 with min_argc). Other methods pass a lambda the pair.
func hashLambdaSpreadsPair(blk Value) bool {
	a, ok := lambdaAspec(blk)
	return ok && a.req()+a.post() >= 2
}

// lambdaAspec is the parameters of blk; false when it is no lambda, or its
// parameters are not known.
func lambdaAspec(blk Value) (MrbAspec, bool) {
	if blk.Type() != MrbTTProc {
		return 0, false
	}
	p := blk.proc()
	if !p.strict() {
		return 0, false
	}
	switch {
	case p.aot != nil:
		return MrbAspec(p.aot.sig.Aspec), p.aot.sig.Known
	case p.irep != nil && len(p.irep.Iseq) >= 4:
		enter := Decode(p.irep.Iseq, 0)
		return MrbAspec(enter.A), !enter.Invalid && enter.Op == OpENTER
	}
	return 0, false
}

// enumYield passes blk the values ea of one #each step as MRI's enum_yield
// does: several make one Array, which a lambda of more than one parameter
// gets spread (rb_yield_force_blockarg).
func (mrb *MrbState) enumYield(blk Value, ea []Value) (Value, error) {
	if len(ea) > 1 && !hashBlockDestructuresPair(blk) {
		if !takesValues(blk) {
			return mrb.Yield(blk, mrb.enumSvalue(ea))
		}
	}
	return mrb.Yield(blk, ea...)
}

func hashBlockDestructuresPair(blk Value) bool {
	if blk.Type() != MrbTTProc {
		return false
	}
	p := blk.proc()
	if p.strict() {
		return false
	}
	if p.aot != nil {
		return p.aot.sig.Known && MrbAspec(p.aot.sig.Aspec) == ArgsReq(2)
	}
	if p.irep == nil || len(p.irep.Iseq) < 4 {
		return false
	}
	enter := Decode(p.irep.Iseq, 0)
	return !enter.Invalid && enter.Op == OpENTER && MrbAspec(enter.A) == ArgsReq(2)
}

func hashEqlMethod(mrb *MrbState, self Value) Value {
	o := mrb.GetArgsFirst()
	if o.Type() >= MrbTTObject && o.Type() != MrbTTHash {
		// an object with to_hash decides (MRI's hash_equal)
		ok, err := mrb.respondsTo(o, mrb.Intern("to_hash"))
		if err == nil && ok {
			o, err = mrb.FuncallArgv(o, mrb.sym.eqlP, []Value{self}, nil)
			ok = err == nil && o.Truthy()
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		return BoolValue(ok)
	}
	equal, err := mrb.hashEql(self, o)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return BoolValue(equal)
}

func hashDigestMethod(mrb *MrbState, self Value) Value {
	digest, err := mrb.hashDigest(self.hash())
	if err != nil {
		return mrb.RaiseError(err)
	}
	return IntValue(digest)
}

// warnBlockSupersedes warns, at the caller's line, of a default given beside
// a block; false when warn raised.
func (mrb *MrbState) warnBlockSupersedes() bool {
	kw := mrb.HashNew()
	mrb.HashSet(kw, SymbolValue(mrb.Intern("uplevel")), IntValue(0))
	if _, err := mrb.FuncallArgvKw(mrb.kernelModule.Value(), mrb.Intern("warn"), []Value{mrb.StrNew("block supersedes default value argument")}, kw, nil); err != nil {
		mrb.RaiseError(err)
		return false
	}
	return true
}
