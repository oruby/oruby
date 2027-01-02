// Ruby methods of BasicObject, Object (Kernel instance methods) and main.
// Port of: src/kernel.c, src/object.c

package pure

import (
	"slices"
	"strings"
)

func (mrb *MrbState) initObject() {
	bo := mrb.basicObjectClass
	mrb.DefineMethodV(bo, "initialize", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsNone())
	mrb.DefineMethodRaw(bo, mrb.sym.eq, Method{Func: objEqual, Aspec: ArgsReq(1), special: methodObjEqual})
	mrb.DefineMethodRaw(bo, mrb.Intern("equal?"), Method{Func: objEqual, Aspec: ArgsReq(1), special: methodObjEqual})
	mrb.DefineMethodRaw(bo, mrb.Intern("!"), Method{Func: func(mrb *MrbState, self Value) Value { return BoolValue(!self.Truthy()) }, Aspec: ArgsNone(), special: methodObjNot})
	mrb.DefineMethodRaw(bo, mrb.Intern("!="), Method{Func: objNotEqual, Aspec: ArgsReq(1), special: methodObjNotEqual})
	mrb.DefineMethodV(bo, "__id__", objectID, ArgsNone())
	mrb.DefineMethodRaw(bo, mrb.Intern("__send__"), Method{Func: objSend, Aspec: ArgsAny(), flags: methodFlagSend})
	mrb.DefineMethodV(bo, "instance_eval", objInstanceEval, ArgsAny())
	mrb.DefineMethodV(bo, "instance_exec", objInstanceExec, ArgsAny())
	mrb.DefineMethodV(bo, "__oruby_deconstructed", func(mrb *MrbState, self Value) Value {
		if self.Type() != MrbTTArray {
			return mrb.Raise(mrb.typeError, "deconstruct must return Array")
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(bo, "__oruby_case_equal", func(mrb *MrbState, self Value) Value {
		v, err := mrb.Funcall(self, "===", mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsReq(1))

	k := mrb.kernelModule
	mrb.DefineMethodRaw(k, mrb.Intern("class"), Method{Func: func(mrb *MrbState, self Value) Value { return mrb.ObjClass(self).Value() }, Aspec: ArgsNone(), special: methodObjClass})
	mrb.DefineMethodV(k, "singleton_class", func(mrb *MrbState, self Value) Value {
		c, err := mrb.SingletonClass(self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return c.Value()
	}, ArgsNone())
	mrb.DefineMethodV(k, "define_singleton_method", func(mrb *MrbState, self Value) Value {
		sc, err := mrb.SingletonClass(self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return modDefineMethod(mrb, sc.Value())
	}, ArgsArg(1, 1))
	mrb.DefineMethodRaw(k, mrb.sym.eqlP, Method{Func: objEqual, Aspec: ArgsReq(1), special: methodIdentityEql})
	mrb.DefineMethodRaw(k, mrb.sym.eqq, Method{Func: objCaseEq, Aspec: ArgsReq(1), special: methodObjCaseEq})
	mrb.DefineMethodV(k, "<=>", func(mrb *MrbState, self Value) Value {
		other := mrb.GetArgsFirst()
		if self.Identical(other) {
			return IntValue(0)
		}
		eq, err := mrb.Funcall(self, "==", other)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if eq.Truthy() {
			return IntValue(0)
		}
		return nilValue
	}, ArgsReq(1))
	mrb.DefineMethodV(k, "=~", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsReq(1))
	// Kernel#!~: !(self =~ other), with whatever #=~ self has
	mrb.DefineMethodV(k, "!~", func(mrb *MrbState, self Value) Value {
		r, err := mrb.FuncallArgv(self, mrb.Intern("=~"), []Value{mrb.GetArgsFirst()}, nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return BoolValue(!r.Truthy())
	}, ArgsReq(1))
	mrb.DefineMethodV(k, "hash", objID, ArgsNone())
	mrb.DefineMethodV(k, "object_id", objectID, ArgsNone())
	mrb.DefineMethodRaw(k, mrb.Intern("send"), Method{Func: objSend, Aspec: ArgsAny(), flags: methodFlagSend})
	mrb.DefineMethodRaw(k, mrb.Intern("public_send"), Method{Func: objPublicSend, Aspec: ArgsAny(), flags: methodFlagPublicSend})
	mrb.DefineMethodRaw(k, mrb.Intern("nil?"), Method{Func: func(mrb *MrbState, self Value) Value { return BoolValue(self.IsNil()) }, Aspec: ArgsNone(), special: methodObjNilP})
	mrb.DefineMethodV(k, "to_s", func(mrb *MrbState, self Value) Value { return mrb.StrNew(mrb.anyToS(self)) }, ArgsNone())
	mrb.DefineMethodV(k, "inspect", objInspect, ArgsNone())
	mrb.DefineMethodRaw(k, mrb.Intern("is_a?"), Method{Func: objIsA, Aspec: ArgsReq(1), special: methodObjIsA})
	mrb.DefineMethodRaw(k, mrb.Intern("kind_of?"), Method{Func: objIsA, Aspec: ArgsReq(1), special: methodObjIsA})
	mrb.DefineMethodRaw(k, mrb.Intern("instance_of?"), Method{Func: func(mrb *MrbState, self Value) Value {
		return BoolValue(mrb.ObjClass(self) == mrb.GetArgsFirst().Class())
	}, Aspec: ArgsReq(1), special: methodObjInstanceOf})
	mrb.DefineMethodV(k, "respond_to?", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		mid, ok := mrb.nameArg(args[0])
		if !ok {
			return nilValue
		}
		includeAll := len(args) > 1 && args[1].Truthy()
		cls := mrb.ClassOf(self)
		m, _ := mrb.FindMethod(cls, mid)
		if m.Defined() && m.special != methodNotImplement && (includeAll || m.Vis == VisPublic) {
			return trueValue
		}
		hook := mrb.sym.respondToMissing
		if rtm, owner := mrb.FindMethod(cls, hook); rtm.Defined() {
			if rtm.special == methodRespondMissingFalse && mrb.exc == nil {
				return falseValue
			}
			res, err := mrb.callFoundMethod(self, hook, rtm, owner, []Value{SymbolValue(mid), BoolValue(includeAll)}, nil)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return BoolValue(res.Truthy())
		}
		return falseValue
	}, ArgsArg(1, 1))
	mrb.DefineMethodRaw(k, mrb.sym.respondToMissing, Method{
		Func:  func(mrb *MrbState, self Value) Value { return falseValue },
		Aspec: ArgsArg(1, 1), special: methodRespondMissingFalse,
	})
	objMethods := func(mrb *MrbState, self Value, wantVis func(uint8) bool, singletonOnly bool) Value {
		includeSuper := true
		if a := mrb.GetArgs(); len(a) > 0 && a[0].IsFalse() {
			includeSuper = false
		}
		seen := map[MrbSym]bool{}
		var out []Value
		for c := mrb.ClassOf(self); c != nil; c = c.super {
			if singletonOnly && c.tt != MrbTTSClass && c.tt != MrbTTIClass {
				break
			}
			if c.mt != nil {
				c.mt.each(func(mid MrbSym, m Method) {
					if !seen[mid] {
						seen[mid] = true
						if m.Defined() && wantVis(m.Vis) {
							out = append(out, SymbolValue(mid))
						}
					}
				})
			}
			if !includeSuper && c.tt != MrbTTSClass && c.tt != MrbTTIClass {
				break
			}
			if !includeSuper && singletonOnly {
				break
			}
		}
		return mrb.aryValue(out)
	}
	mrb.DefineMethodV(k, "methods", func(mrb *MrbState, self Value) Value {
		return objMethods(mrb, self, func(v uint8) bool { return v != VisPrivate }, false)
	}, ArgsOpt(1))
	mrb.DefineMethodV(k, "public_methods", func(mrb *MrbState, self Value) Value {
		return objMethods(mrb, self, func(v uint8) bool { return v == VisPublic }, false)
	}, ArgsOpt(1))
	mrb.DefineMethodV(k, "private_methods", func(mrb *MrbState, self Value) Value {
		return objMethods(mrb, self, func(v uint8) bool { return v == VisPrivate }, false)
	}, ArgsOpt(1))
	mrb.DefineMethodV(k, "protected_methods", func(mrb *MrbState, self Value) Value {
		return objMethods(mrb, self, func(v uint8) bool { return v == VisProtected }, false)
	}, ArgsOpt(1))
	mrb.DefineMethodV(k, "singleton_methods", func(mrb *MrbState, self Value) Value {
		return objMethods(mrb, self, func(v uint8) bool { return v != VisPrivate }, true)
	}, ArgsOpt(1))
	mrb.DefineMethodV(k, "frozen?", func(mrb *MrbState, self Value) Value {
		if self.Immediate() || self.basic().frozen {
			return trueValue
		}
		// the singleton class of a frozen object is frozen with it
		if self.Type() == MrbTTSClass {
			if o := self.class().attached; !o.IsNil() && !o.Immediate() {
				return BoolValue(o.basic().frozen)
			}
		}
		return falseValue
	}, ArgsNone())
	mrb.DefineMethodRaw(k, mrb.Intern("__check_frozen"), Method{Func: func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		return nilValue
	}, Aspec: ArgsNone(), Vis: VisPrivate})
	mrb.DefineMethodV(k, "freeze", func(mrb *MrbState, self Value) Value {
		if b := self.basic(); b != nil {
			b.frozen = true
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(k, "dup", objDup, ArgsNone())
	mrb.DefineMethodV(k, "clone", objClone, ArgsKey(1, false))
	mrb.DefineMethodV(k, "itself", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	mrb.DefineMethodV(k, "tap", func(mrb *MrbState, self Value) Value {
		if _, err := mrb.Yield(mrb.iterBlock(), self); err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(k, "then", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.IsNil() {
			// as MRI: an Enumerator over the one value
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("then")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		v, err := mrb.Yield(blk, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsNone())
	mrb.DefineMethodV(k, "instance_variable_get", func(mrb *MrbState, self Value) Value {
		k, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		return mrb.IVGet(self, k)
	}, ArgsReq(1))
	mrb.DefineMethodV(k, "instance_variable_defined?", func(mrb *MrbState, self Value) Value {
		k, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		return BoolValue(mrb.IVDefined(self, k))
	}, ArgsReq(1))
	mrb.DefineMethodV(k, "remove_instance_variable", func(mrb *MrbState, self Value) Value {
		sym, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		if n := mrb.Name(sym); len(n) < 2 || n[0] != '@' || n[1] == '@' {
			return mrb.RaiseError(mrb.errorf(mrb.nameError, "'%s' is not allowed as an instance variable name", n))
		}
		if v, ok := mrb.basicIVDel(self.basic(), sym); ok {
			return mrb.takenOut(v)
		}
		return mrb.RaiseError(mrb.errorf(mrb.nameError, "instance variable %s not defined", mrb.Name(sym)))
	}, ArgsReq(1))
	mrb.DefineMethodV(k, "instance_variable_set", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		k, ok := mrb.nameArg(a[0])
		if !ok {
			return nilValue
		}
		if err := mrb.IVSet(self, k, a[1]); err != nil {
			return mrb.RaiseError(err)
		}
		return a[1]
	}, ArgsReq(2))
	mrb.DefineMethodV(k, "instance_variables", func(mrb *MrbState, self Value) Value {
		var out []Value
		if t := mrb.basicIV(self.basic()); t.shape != nil {
			for _, s := range t.keys() {
				if strings.HasPrefix(mrb.Name(s), "@") {
					out = append(out, SymbolValue(s))
				}
			}
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(k, "method_missing", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		return mrb.RaiseError(mrb.noMethodErr(self, a[0].Sym()))
	}, ArgsAny())
	mrb.DefineMethodV(k, "extend", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		for i := len(args) - 1; i >= 0; i-- {
			m := args[i]
			if m.Type() != MrbTTModule {
				return mrb.Raisef(mrb.typeError, "wrong argument type %s (expected Module)", mrb.typeNameForError(m))
			}
			if _, err := mrb.Funcall(m, "extend_object", self); err != nil {
				return mrb.RaiseError(err)
			}
			if _, err := mrb.Funcall(m, "extended", self); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsAny())
	// BasicObject#method_missing is the default the VM recognises
	mrb.DefineMethodRaw(bo, mrb.Intern("method_missing"), Method{Func: func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		mid := a[0].Sym()
		err := mrb.noMethodErrArgs(self, mid, a[1:])
		// a Ruby method_missing that calls super for a call that broke the
		// method's visibility
		if m, _ := mrb.FindMethod(mrb.ClassOf(self), mid); m.Defined() && m.Vis != VisPublic {
			err = mrb.visibilityErr(self, mid, m.Vis, a[1:])
		} else if e := mrb.vcallErr(self, mid); e != nil {
			err = e
		} else if e := mrb.aotVcallErr(self, mid); e != nil {
			err = e
		}
		return mrb.RaiseError(err)
	}, Aspec: ArgsAny(), Vis: VisPrivate})
	mrb.UndefMethod(k, mrb.Intern("method_missing"))
	k.mt.del(mrb.Intern("method_missing"))

	// main's to_s/inspect
	sc := mrb.singletonClassOf(mrb.topSelf.basic())
	mrb.DefineMethodV(sc, "to_s", func(mrb *MrbState, self Value) Value { return mrb.StrNew("main") }, ArgsNone())
	mrb.DefineMethodV(sc, "inspect", func(mrb *MrbState, self Value) Value { return mrb.StrNew("main") }, ArgsNone())
	// and its private methods, which are Object's
	object := func(name string, f func(mrb *MrbState, class Value) Value) {
		mrb.DefineMethodRaw(sc, mrb.Intern(name), Method{Func: func(mrb *MrbState, _ Value) Value {
			return f(mrb, mrb.objectClass.Value())
		}, Aspec: ArgsAny(), Vis: VisPrivate})
	}
	object("include", func(mrb *MrbState, class Value) Value {
		v, err := mrb.Funcall(class, "include", append([]Value(nil), mrb.GetArgs()...)...)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	})
	object("define_method", modDefineMethod)
	object("public", func(mrb *MrbState, class Value) Value { return modSetVis(mrb, class, VisPublic) })
	object("private", func(mrb *MrbState, class Value) Value { return modSetVis(mrb, class, VisPrivate) })
}

func objEqual(mrb *MrbState, self Value) Value {
	return BoolValue(self.Identical(mrb.GetArgsFirst()))
}

func objNotEqual(mrb *MrbState, self Value) Value {
	v, err := mrb.eqValue(self, mrb.GetArgsFirst())
	if err != nil {
		return mrb.RaiseError(err)
	}
	return BoolValue(!v.Truthy())
}

func objCaseEq(mrb *MrbState, self Value) Value {
	v, err := mrb.eqValue(self, mrb.GetArgsFirst())
	if err != nil {
		return mrb.RaiseError(err)
	}
	return BoolValue(v.Truthy())
}

func objID(mrb *MrbState, self Value) Value {
	if self.Immediate() {
		return mrb.IntValue(int64(self))
	}
	return mrb.IntValue(int64(uintptr(self.Ptr()) >> 3))
}

// objectID is Kernel#object_id: for an object, as MRI, a small integer
// from a counter assigned on first use (Rails stores one as a form's
// child_index, which can end up in an int4 column); never reused.
func objectID(mrb *MrbState, self Value) Value {
	if self.Immediate() {
		return objID(mrb, self)
	}
	b := self.basic()
	if !b.hasID {
		if mrb.objectIDs == nil {
			mrb.objectIDs = make(map[*RBasic]int64)
		}
		mrb.lastObjectID += 8
		mrb.objectIDs[b] = mrb.lastObjectID
		b.hasID = true
	}
	return mrb.IntValue(mrb.objectIDs[b])
}

// forgetObjectID drops a freed object's object_id.
func (mrb *MrbState) forgetObjectID(b *RBasic) {
	delete(mrb.objectIDs, b)
	b.hasID = false
}

// objPublicSend is Kernel#public_send: send for public methods only.
func objPublicSend(mrb *MrbState, self Value) Value {
	return objSendVis(mrb, self, true)
}

func objSend(mrb *MrbState, self Value) Value {
	return objSendVis(mrb, self, false)
}

func objSendVis(mrb *MrbState, self Value, public bool) Value {
	var args []Value
	kw := nilValue
	usedScratch := false
	scratchMark := 0
	if mrb.frameless() {
		args = mrb.fl.args
	} else if ci := mrb.goFrame(); ci != nil {
		fa := mrb.frameArgs(ci)
		scratchMark = len(mrb.argScratch)
		mrb.argScratch = append(mrb.argScratch, fa...)
		args = mrb.argScratch[scratchMark:]
		usedScratch = true
		if ci.kw {
			k := mrb.c.stack[ci.base+mrb.kwIndex(ci)]
			if kwPassed(k) {
				kw = k
			}
		}
	} else {
		args = mrb.GetArgs()
	}
	v := objSendVisArgs(mrb, self, public, args, kw)
	if usedScratch {
		mrb.argScratch = mrb.argScratch[:scratchMark]
	}
	return v
}

func objSendVisArgs(mrb *MrbState, self Value, public bool, args []Value, kw Value) Value {
	if len(args) == 0 {
		return mrb.Raise(mrb.argumentError, "no method name given")
	}
	var blk *RProc
	if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
		blk = b.proc()
	}
	mid, ok := mrb.nameArg(args[0])
	if !ok {
		return nilValue
	}
	callArgs := args[1:]
	m, owner := mrb.FindMethod(mrb.ClassOf(self), mid)
	if public && m.Defined() && m.Vis != VisPublic {
		if mm, _ := mrb.FindMethod(mrb.ClassOf(self), mrb.sym.methodMissing); mm.Defined() && mm.rubyCode() {
			m = Method{}
		} else {
			if !kw.IsNil() {
				callArgs = append(callArgs[:len(callArgs):len(callArgs)], kw)
			}
			return mrb.RaiseError(mrb.visibilityErr(self, mid, m.Vis, callArgs))
		}
	}
	if m.Defined() {
		if m.attr != 0 && kw.IsNil() && blk == nil {
			if len(callArgs) == 0 {
				var ic ivCache
				return mrb.getIV(&ic, self, m.attr)
			}
			if len(callArgs) == 1 {
				var ic ivCache
				if err := mrb.setIV(&ic, self, m.attr, callArgs[0]); err != nil {
					return mrb.RaiseError(err)
				}
				return callArgs[0]
			}
		}
		if m.Proc != nil && m.Proc.snapshot != nil && m.Proc.snapshot.spec != nil &&
			(kw.IsNil() || m.Proc.snapshot.acceptsKw) &&
			(blk == nil || m.Proc.snapshot.acceptsBlock) &&
			len(callArgs) >= m.Proc.snapshot.minArity && len(callArgs) <= m.Proc.snapshot.maxArity {
			if v, ok := m.Proc.snapshot.spec(mrb, m.Proc, self, callArgs, kw, blk); ok {
				if mrb.exc != nil {
					return nilValue
				}
				return v
			}
		}
		if kw.IsNil() && blk == nil {
			if v, err, ok := mrb.TryCallGoDirect(self, mid, m, callArgs); ok {
				if err != nil {
					return mrb.RaiseError(err)
				}
				return v
			}
		}
	}
	v, err := mrb.callFoundMethodKw(self, mid, m, owner, callArgs, kw, blk)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}

// objInstanceEval runs the block or string with self as receiver and, as the
// definee, self's singleton class.
func objInstanceEval(mrb *MrbState, self Value) Value { return objEval(mrb, self, false) }

// modEval is class_eval and module_eval: the definee is the class.
func modEval(mrb *MrbState, self Value) Value { return objEval(mrb, self, true) }

func objInstanceExec(mrb *MrbState, self Value) Value { return objExec(mrb, self, false) }

func modExec(mrb *MrbState, self Value) Value { return objExec(mrb, self, true) }

func objEval(mrb *MrbState, self Value, inClass bool) Value {
	blk := mrb.GetArgsBlock()
	if blk.Type() == MrbTTProc {
		mark := len(mrb.argScratch)
		mrb.argScratch = append(mrb.argScratch, self)
		v, err := mrb.callProcOn(blk.proc(), self, inClass, mrb.argScratch[mark:], nilValue)
		mrb.argScratch = mrb.argScratch[:mark]
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	args := mrb.GetArgs().Slice()
	if len(args) < 1 || len(args) > 3 {
		return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 1..3)", len(args))
	}
	src, filename, line, err := parseEvalArgs(mrb, args)
	if err != nil {
		return mrb.RaiseError(err)
	}
	tc := self.Class()
	if !inClass || tc == nil {
		tc, _ = mrb.SingletonClass(self) // nil: self can have none
	}
	var upper *RProc
	for i := mrb.c.ci; i >= 0; i-- {
		if mrb.c.cis[i].proc != nil && mrb.c.cis[i].proc.irep != nil {
			upper = mrb.c.cis[i].proc
			break
		}
	}
	// the caller's locals are visible, as MRI's (Faraday's memoized
	// class_evals a string reading the calling method's local)
	v, err := mrb.evalWithCallerLocals(src, filename, line, self, tc, upper)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}

func objExec(mrb *MrbState, self Value, inClass bool) Value {
	blk := mrb.GetArgsBlock()
	if blk.Type() != MrbTTProc {
		return mrb.Raise(mrb.localJumpError, "no block given")
	}
	// keywords stay keywords (Capybara's selector blocks take href: & co.)
	v, err := mrb.callProcOn(blk.proc(), self, inClass, mrb.positionalArgs(), mrb.GetArgsKw())
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}

func (mrb *MrbState) inspectPush(b *RBasic) bool {
	for _, x := range mrb.inspecting {
		if x == b {
			return false
		}
	}
	mrb.inspecting = append(mrb.inspecting, b)
	return true
}

func (mrb *MrbState) inspectPop() {
	mrb.inspecting = mrb.inspecting[:len(mrb.inspecting)-1]
}

// ivarsToInspect is what the object's instance_variables_to_inspect names:
// an Array, or nil for all its instance variables.
func (mrb *MrbState) ivarsToInspect(self Value) (Value, error) {
	mid := mrb.Intern("instance_variables_to_inspect")
	m, owner := mrb.FindMethod(mrb.ClassOf(self), mid)
	if !m.Defined() || owner == mrb.kernelModule || realOwner(owner) == mrb.kernelModule {
		return nilValue, nil
	}
	v, err := mrb.FuncallArgv(self, mid, nil, nil)
	if err != nil {
		return nilValue, err
	}
	if !v.IsNil() && v.Type() != MrbTTArray {
		return nilValue, mrb.errorf(mrb.typeError, "Expected #instance_variables_to_inspect to return an Array or nil, but it returned %s", mrb.ClassName(mrb.ObjClass(v)))
	}
	mrb.GCProtect(v)
	return v, nil
}

func objInspect(mrb *MrbState, self Value) Value {
	b := self.basic()
	if b == nil || self.Type() != MrbTTObject || mrb.obj(self).ivLen == 0 {
		// a class written in Go may have #to_s alone; #to_s of a Ruby one has
		// no say here
		if m, _ := mrb.FindMethod(mrb.ClassOf(self), mrb.Intern("to_s")); b != nil && self.Type() == MrbTTObject && (m.rubyCode() || !m.Defined()) {
			return mrb.StrNew(mrb.anyToS(self))
		}
		s, err := mrb.objAsString(self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.StrNewBytes(s)
	}
	if !mrb.inspectPush(b) {
		return mrb.StrNew("#<" + mrb.ClassName(mrb.ObjClass(self)) + ":0x" + hexPtr(self.Ptr()) + " ...>")
	}
	defer mrb.inspectPop()
	only, err := mrb.ivarsToInspect(self)
	if err != nil {
		return mrb.RaiseError(err)
	}
	var sb strings.Builder
	sb.WriteString("#<")
	sb.WriteString(mrb.ClassName(mrb.ObjClass(self)))
	sb.WriteString(":0x")
	sb.WriteString(hexPtr(self.Ptr()))
	o := mrb.obj(self)
	vals := mrb.objVals(o)
	sep := " "
	for i, k := range shapeByID(o.shapeID).keys() {
		if only.Type() == MrbTTArray && !slices.Contains(only.ary().slice(), SymbolValue(k)) {
			continue
		}
		sb.WriteString(sep)
		sep = ", "
		sb.WriteString(mrb.Name(k))
		sb.WriteByte('=')
		sb.WriteString(mrb.inspectString(vals[i]))
	}
	sb.WriteByte('>')
	return mrb.StrNew(sb.String())
}

func objIsA(mrb *MrbState, self Value) Value {
	c := mrb.GetArgsFirst().Class()
	if c == nil {
		return mrb.Raise(mrb.typeError, "class or module required")
	}
	return BoolValue(mrb.IsKindOf(self, c))
}

func objCopyBasic(mrb *MrbState, self Value) Value {
	var dup Value
	switch self.Type() {
	case MrbTTString:
		rs := mrb.str(self)
		rb := mrb.strBytes(rs)
		if len(rb) >= 256 {
			dup = mrb.strValue(rb[:len(rb):len(rb)])
			dup.str().flags |= strFlagShared | strDerivedFlags(rs)
			rs.flags |= strFlagShared
		} else {
			dup = mrb.StrNewBytes(rb)
		}
	case MrbTTArray:
		dup = mrb.AryNewFrom(self.ary().slice())
	case MrbTTHash:
		dup = mrb.hashDup(self)
	case MrbTTClass, MrbTTModule:
		src := self.class()
		clone := &RClass{
			RBasic: RBasic{tt: src.tt, classID: src.classID},
			mrb:    mrb,
			super:  src.super,
		}
		if src.mt != nil {
			clone.mt = src.mt.clone()
		}
		if src.iv != nil {
			clone.iv = &ivTable{shape: src.iv.shape, vals: append([]Value(nil), src.iv.vals...)}
		}
		dup = mrb.registerObj(&clone.RBasic)
	case MrbTTObject:
		src := mrb.obj(self)
		v := mrb.newObject(mrb.ObjClass(self), int(src.ivLen))
		dst := mrb.obj(v)
		mrb.objIVCopy(dst, src)
		mrb.wbSlice(&dst.RBasic, mrb.objVals(dst))
		dup = v
	case MrbTTCData:
		// a new object sharing the Go value: initialize_copy (Random's)
		// replaces it with a copy, as MRI's allocator and init_copy do
		src := self.data()
		d := &RData{Data: src.Data, Type: src.Type}
		d.tt = MrbTTCData
		d.setClass(mrb.ObjClass(self))
		dup = mrb.registerObj(&d.RBasic)
		if srcIV := mrb.basicIV(&src.RBasic); srcIV.shape != nil {
			mrb.setBasicIV(&d.RBasic, &ivTable{shape: srcIV.shape, vals: append([]Value(nil), srcIV.vals...)})
		}
	case MrbTTProc:
		escapeValue(self) // the copy shares its env
		src := self.proc()
		p := mrb.procCopy(src)
		p.flags = src.flags &^ (procLazy | procInPE)
		p.setClass(mrb.ObjClass(self))
		dup = p.Value()
		if srcIV := mrb.basicIV(&src.RBasic); srcIV.shape != nil {
			mrb.setBasicIV(&p.RBasic, &ivTable{shape: srcIV.shape, vals: append([]Value(nil), srcIV.vals...)})
		}
	case MrbTTException:
		src := self.exc()
		e := &RException{}
		*e = *src
		e.RBasic = RBasic{tt: MrbTTException}
		e.setClass(mrb.ObjClass(self))
		dup = mrb.registerObj(&e.RBasic)
		if srcIV := mrb.basicIV(&src.RBasic); srcIV.shape != nil {
			mrb.setBasicIV(&e.RBasic, &ivTable{shape: srcIV.shape, vals: append([]Value(nil), srcIV.vals...)})
		}
	default:
		return self
	}
	if t := self.Type(); t == MrbTTString || t == MrbTTArray || t == MrbTTHash {
		// the copy keeps a subclass's class, the instance variables and a
		// String's encoding flags
		b, sb := dup.basic(), self.basic()
		b.setClass(mrb.ObjClass(self))
		if t == MrbTTString {
			b.flags = sb.flags
		}
		if sbIV := mrb.basicIV(sb); sbIV.shape != nil {
			mrb.setBasicIV(b, &ivTable{shape: sbIV.shape, vals: append([]Value(nil), sbIV.vals...)})
		}
	}
	return dup
}

func objInvokeCopyHook(mrb *MrbState, dup, self Value, hookSym MrbSym, kw Value) error {
	find := mrb.FindMethod
	if mrb.aot != nil {
		find = mrb.aotFind // behind the method cache
	}
	cls := mrb.ClassOf(dup)
	if m, _ := find(cls, hookSym); m.Defined() && m.special != methodInitCopyNop {
		_, err := mrb.FuncallArgvKw(dup, hookSym, []Value{self}, kw, nil)
		return err
	} else if m.Defined() && !kw.IsNil() && m.Aspec.key() == 0 && m.Aspec.kdict() == 0 {
		// initialize_copy under the name initialize_clone takes no freeze:
		return mrb.argnumErrorRange(2, 1, 1)
	}
	if m, _ := find(cls, mrb.sym.initializeCopy); m.Defined() && m.special != methodInitCopyNop {
		_, err := mrb.FuncallArgv(dup, mrb.sym.initializeCopy, []Value{self}, nil)
		return err
	}
	return nil
}

func objDup(mrb *MrbState, self Value) Value {
	if self.Immediate() {
		return self
	}
	dup := objCopyBasic(mrb, self)
	if err := objInvokeCopyHook(mrb, dup, self, mrb.Intern("initialize_dup"), nilValue); err != nil {
		return mrb.RaiseError(err)
	}
	return dup
}

// emptySingleton reports whether sc, a singleton class of an instance of
// origClass, holds nothing a clone could see: no methods, no extended
// modules, no constants or class variables, no singleton of its own. pure
// makes one where MRI would not (instance_eval of a String, a block that may
// define methods: callProcOn), so clone leaves it behind as MRI has none to
// copy; the clone's own singleton class is made when something needs it.
func emptySingleton(mrb *MrbState, sc, origClass *RClass) bool {
	if sc.super != origClass || (sc.mt != nil && sc.mt.len() != 0) || (sc.iv != nil && sc.iv.len() != 0) || sc.frozen {
		return false
	}
	meta := mrb.basicClass(&sc.RBasic)
	return meta == nil || meta.tt != MrbTTSClass || meta.attached != sc.val
}

func objClone(mrb *MrbState, self Value) Value {
	freezeMode := 0 // 0=preserve, 1=true, -1=false
	if kw := mrb.GetArgsKw(); !kw.IsNil() && kw.Type() == MrbTTHash {
		h := kw.hash()
		freezeSym := SymbolValue(mrb.Intern("freeze"))
		v, hasFreeze := h.get(mrb, freezeSym)
		if hasFreeze && !v.IsNil() {
			switch v {
			case trueValue:
				freezeMode = 1
			case falseValue:
				freezeMode = -1
			default:
				return mrb.Raisef(mrb.argumentError, "unexpected value for freeze: %s", mrb.ClassName(mrb.ObjClass(v)))
			}
		}
		// Reject unknown keyword arguments
		expected := 0
		if hasFreeze {
			expected = 1
		}
		if h.size() > expected {
			unknown := slices.DeleteFunc(hashKeysOf(kw), func(k Value) bool { return k == freezeSym })
			return mrb.RaiseObj(mrb.keywordsExc("unknown", unknown))
		}
	}
	if self.Immediate() {
		if freezeMode == -1 {
			return mrb.Raisef(mrb.argumentError, "can't unfreeze %s", mrb.ClassName(mrb.ClassOf(self)))
		}
		return self
	}
	dup := objCopyBasic(mrb, self)
	sb := self.basic()
	db := dup.basic()
	// Clone singleton class and any extended modules (MrbTTIClass chain).
	if sb != nil && db != nil {
		if sc := mrb.basicClass(sb); sc != nil && sc.tt == MrbTTSClass && !emptySingleton(mrb, sc, mrb.ObjClass(self)) {
			origClass := mrb.ObjClass(self)
			newSC := mrb.allocClass(MrbTTSClass, mrb.basicClass(&sc.RBasic), origClass)
			newSC.attached = dup
			if sc.mt != nil {
				newSC.mt = sc.mt.clone()
			}
			// Reconstruct MrbTTIClass nodes in exact lookup order.
			ins := newSC
			for k := sc.super; k != nil && k != origClass; k = k.super {
				if k.tt != MrbTTIClass {
					break
				}
				kc := mrb.basicClass(&k.RBasic)
				ic := mrb.allocClass(MrbTTIClass, kc, ins.super)
				ic.mt = k.mt
				ic.iv = k.iv
				ins.super = ic
				mrb.wbBasic(&ins.RBasic, &ic.RBasic)
				if kc != nil {
					kc.addDependent(newSC)
				}
				ins = ic
			}
			db.setClass(newSC)
			mrb.wbBasic(db, &newSC.RBasic)
		}
	}
	kw := nilValue
	if freezeMode != 0 {
		kw = mrb.AotKwHash(SymbolValue(mrb.Intern("freeze")), BoolValue(freezeMode == 1))
	}
	if err := objInvokeCopyHook(mrb, dup, self, mrb.Intern("initialize_clone"), kw); err != nil {
		return mrb.RaiseError(err)
	}
	if db != nil {
		if freezeMode == 1 || (freezeMode == 0 && sb != nil && sb.frozen) {
			db.frozen = true
		}
	}
	return dup
}
