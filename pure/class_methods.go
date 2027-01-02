// Ruby methods of Module and Class.
// Port of: src/class.c

package pure

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

func (mrb *MrbState) initModuleAndClass() {
	// Module
	mrb.initRefinements()
	mc := mrb.moduleClass
	mrb.DefineMethodV(mc, "name", func(mrb *MrbState, self Value) Value {
		c := self.class()
		if c.name == "" {
			return nilValue
		}
		return mrb.fstring(c.name) // frozen and shared, as MRI's
	}, ArgsNone())
	// Module#set_temporary_name (rb_mod_set_temporary_name): a name for an
	// anonymous module until a constant names it
	mrb.DefineMethodV(mc, "set_temporary_name", func(mrb *MrbState, self Value) Value {
		c := self.class()
		if c.name != "" && !c.tmpName {
			return mrb.Raise(mrb.runtimeError, "can't change permanent name")
		}
		arg := mrb.GetArgsFirst()
		if arg.IsNil() {
			c.name, c.tmpName = "", false
			return self
		}
		if arg.Type() != MrbTTString {
			return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into String", mrb.typeNameForError(arg))
		}
		name := string(arg.str().bytes())
		if name == "" {
			return mrb.Raise(mrb.argumentError, "empty class/module name")
		}
		if constPathName(name) {
			return mrb.Raise(mrb.argumentError, "the temporary name must not be a constant path to avoid confusion")
		}
		c.name, c.tmpName = name, true
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "singleton_class?", func(mrb *MrbState, self Value) Value {
		return BoolValue(self.Type() == MrbTTSClass)
	}, ArgsNone())
	mrb.DefineMethodV(mc, "to_s", modToS, ArgsNone())
	mrb.DefineMethodV(mc, "inspect", modToS, ArgsNone())
	mrb.DefineMethodRaw(mc, mrb.sym.eqq, Method{Func: func(mrb *MrbState, self Value) Value {
		return BoolValue(mrb.IsKindOf(mrb.GetArgsFirst(), self.class()))
	}, Aspec: ArgsReq(1), special: methodModEqq})
	mrb.DefineMethodRaw(mc, mrb.sym.eq, Method{Func: objEqual, Aspec: ArgsReq(1), special: methodObjEqual})
	// Module#<, <=, >, >=, <=>: ancestry order; nil for unrelated modules
	// (rb_class_inherited_p, rb_mod_cmp)
	modArg := func(mrb *MrbState) (*RClass, bool) {
		o := mrb.GetArgsFirst()
		switch o.Type() {
		case MrbTTClass, MrbTTModule, MrbTTSClass:
			return o.Class(), true
		}
		return nil, false
	}
	modCompare := func(name string, strict, reverse bool) {
		mrb.DefineMethodV(mc, name, func(mrb *MrbState, self Value) Value {
			o, ok := modArg(mrb)
			if !ok {
				return mrb.Raise(mrb.typeError, "compared with non class/module")
			}
			a, b := self.class(), o
			if reverse {
				a, b = b, a
			}
			if a == b {
				return BoolValue(!strict)
			}
			if mrb.includes(a, b) {
				return trueValue
			}
			if mrb.includes(b, a) {
				return falseValue
			}
			return nilValue
		}, ArgsReq(1))
	}
	modCompare("<", true, false)
	modCompare("<=", false, false)
	modCompare(">", true, true)
	modCompare(">=", false, true)
	mrb.DefineMethodV(mc, "<=>", func(mrb *MrbState, self Value) Value {
		o, ok := modArg(mrb)
		switch {
		case !ok:
			return nilValue
		case self.class() == o:
			return IntValue(0)
		case mrb.includes(self.class(), o):
			return IntValue(-1)
		case mrb.includes(o, self.class()):
			return IntValue(1)
		}
		return nilValue
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "include", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		for i := len(args) - 1; i >= 0; i-- {
			m := args[i]
			if m.Type() != MrbTTModule {
				return mrb.Raisef(mrb.typeError, "wrong argument type %s (expected Module)", mrb.typeNameForError(m))
			}
			if _, err := mrb.Funcall(m, "append_features", self); err != nil {
				return mrb.RaiseError(err)
			}
			if _, err := mrb.Funcall(m, "included", self); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodV(mc, "append_features", func(mrb *MrbState, self Value) Value {
		t := mrb.GetArgsFirst()
		if t.Type() != MrbTTClass && t.Type() != MrbTTModule && t.Type() != MrbTTSClass {
			return mrb.Raise(mrb.typeError, "wrong argument type (expected Class or Module)")
		}
		if err := mrb.CheckFrozen(t); err != nil {
			return mrb.RaiseError(err)
		}
		if t.Identical(self) || mrb.includes(self.class(), t.class()) {
			return mrb.Raise(mrb.argumentError, "cyclic include detected")
		}
		mrb.IncludeModule(t.class(), self.class())
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "included", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsAny())
	mrb.DefineMethodV(mc, "prepend", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		for i := len(args) - 1; i >= 0; i-- {
			m := args[i]
			if m.Type() != MrbTTModule {
				return mrb.Raisef(mrb.typeError, "wrong argument type %s (expected Module)", mrb.typeNameForError(m))
			}
			if _, err := mrb.Funcall(m, "prepend_features", self); err != nil {
				return mrb.RaiseError(err)
			}
			if _, err := mrb.Funcall(m, "prepended", self); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodV(mc, "prepend_features", func(mrb *MrbState, self Value) Value {
		t := mrb.GetArgsFirst()
		if t.Type() != MrbTTClass && t.Type() != MrbTTModule && t.Type() != MrbTTSClass {
			return mrb.Raise(mrb.typeError, "wrong argument type (expected Class or Module)")
		}
		if err := mrb.CheckFrozen(t); err != nil {
			return mrb.RaiseError(err)
		}
		if t.Identical(self) || mrb.includes(self.class(), t.class()) {
			return mrb.Raise(mrb.argumentError, "cyclic prepend detected")
		}
		mrb.PrependModule(t.class(), self.class())
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "prepended", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsAny())
	mrb.DefineMethodV(mc, "extend_object", func(mrb *MrbState, self Value) Value {
		obj := mrb.GetArgsFirst()
		if err := mrb.CheckFrozen(obj); err != nil {
			return mrb.RaiseError(err)
		}
		sc, err := mrb.SingletonClass(obj)
		if err != nil {
			return mrb.RaiseError(err)
		}
		mrb.IncludeModule(sc, self.class())
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "extended", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsAny())
	mrb.DefineMethodV(mc, "include?", func(mrb *MrbState, self Value) Value {
		m := mrb.GetArgsFirst().Class()
		return BoolValue(self.class() != m && mrb.includes(self.class(), m))
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "ancestors", func(mrb *MrbState, self Value) Value {
		var out []Value
		for _, c := range mrb.Ancestors(self.class()) {
			out = append(out, c.Value())
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(mc, "attr_reader", modAttrReader, ArgsAny())
	mrb.DefineMethodV(mc, "attr_writer", modAttrWriter, ArgsAny())
	mrb.DefineMethodV(mc, "attr_accessor", func(mrb *MrbState, self Value) Value {
		return modAttrs(mrb, self, true, true)
	}, ArgsAny())
	mrb.DefineMethodV(mc, "attr", modAttrReader, ArgsAny())
	// Module#const_missing: the default raises NameError (a Ruby one, which
	// lookups call instead, may call it with super)
	mrb.DefineMethodV(mc, "const_missing", func(mrb *MrbState, self Value) Value {
		name := mrb.GetArgsFirst()
		if !name.IsSym() {
			return mrb.Raise(mrb.typeError, "not a symbol")
		}
		return mrb.RaiseError(mrb.uninitializedConstant(self.class(), name.Sym()))
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "const_get", func(mrb *MrbState, self Value) Value {
		arg := mrb.GetArgsFirst()
		get := mrb.ConstGet
		if a := mrb.GetArgs(); len(a) > 1 && !a[1].Truthy() {
			get = func(c *RClass, k MrbSym) (Value, error) { // c's own constants only
				if mrb.constHolder(c, k, false) == nil {
					return mrb.constMissing(c, k)
				}
				return mrb.ConstGet(c, k)
			}
		}
		if arg.Type() == MrbTTString && strings.Contains(arg.String(), "::") {
			path := strings.TrimPrefix(arg.String(), "::")
			cur := self.class()
			if strings.HasPrefix(arg.String(), "::") {
				cur = mrb.objectClass
			}
			var val Value
			for _, seg := range strings.Split(path, "::") {
				if err := mrb.checkConstName(arg, seg); err != nil {
					return mrb.RaiseError(err)
				}
				if cur == nil {
					return mrb.RaiseError(mrb.errorf(mrb.nameError, "uninitialized constant %s", arg.String()))
				}
				v, err := get(cur, mrb.Intern(seg))
				if err != nil {
					return mrb.RaiseError(err)
				}
				val = v
				cur = v.Class()
			}
			return val
		}
		name, err := mrb.constNameArg(arg)
		if err != nil {
			return mrb.RaiseError(err)
		}
		v, err := get(self.class(), mrb.Intern(name))
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsArg(1, 1))
	mrb.DefineMethodV(mc, "const_set", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		name, err := mrb.constNameArg(a[0])
		if err != nil {
			return mrb.RaiseError(err)
		}
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		mrb.ConstSet(self.class(), mrb.Intern(name), a[1])
		return a[1]
	}, ArgsReq(2))
	mrb.DefineMethodV(mc, "const_defined?", func(mrb *MrbState, self Value) Value {
		arg := mrb.GetArgsFirst()
		if arg.Type() == MrbTTString && strings.Contains(arg.String(), "::") {
			path := strings.TrimPrefix(arg.String(), "::")
			cur := self.class()
			if strings.HasPrefix(arg.String(), "::") {
				cur = mrb.objectClass
			}
			for _, seg := range strings.Split(path, "::") {
				if cur == nil {
					return falseValue
				}
				if err := mrb.checkConstName(arg, seg); err != nil {
					return mrb.RaiseError(err)
				}
				v := mrb.constGetOpt(cur, mrb.Intern(seg))
				if v.IsUndef() {
					return falseValue
				}
				cur = v.Class()
			}
			return trueValue
		}
		// as const_source_location finds it: an autoload not yet loaded
		// counts (MRI does not load it), inherit=false looks at self only
		inherit := true
		if a := mrb.GetArgs(); len(a) > 1 {
			inherit = a[1].Truthy()
		}
		name, err := mrb.constNameArg(arg)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return BoolValue(mrb.constHolder(self.class(), mrb.Intern(name), inherit) != nil)
	}, ArgsArg(1, 1))
	// Module#const_added: private, a no-op unless overridden (constAdded)
	mrb.DefineMethodRaw(mc, mrb.Intern("const_added"), Method{
		Func: func(mrb *MrbState, self Value) Value { return nilValue }, Aspec: ArgsReq(1),
		Vis: VisPrivate, special: methodConstAddedNop})
	// Module#method_added & co. and BasicObject#singleton_method_added & co.:
	// private no-ops for a hook in Ruby to override and call with super
	// (methodAdded runs only those)
	hookNop := func(mrb *MrbState, self Value) Value { return nilValue }
	for _, name := range []string{"method_added", "method_removed", "method_undefined"} {
		mrb.DefineMethodRaw(mc, mrb.Intern(name), Method{Func: hookNop, Aspec: ArgsReq(1), Vis: VisPrivate})
	}
	for _, name := range []string{"singleton_method_added", "singleton_method_removed", "singleton_method_undefined"} {
		mrb.DefineMethodRaw(mrb.basicObjectClass, mrb.Intern(name), Method{Func: hookNop, Aspec: ArgsReq(1), Vis: VisPrivate})
	}
	mrb.DefineMethodV(mc, "const_source_location", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		inherit := len(args) < 2 || args[1].Truthy()
		name := args[0]
		cur := self.class()
		if name.Type() == MrbTTString && strings.Contains(name.String(), "::") {
			path := name.String()
			if strings.HasPrefix(path, "::") {
				cur, path = mrb.objectClass, path[2:]
			}
			segs := strings.Split(path, "::")
			for _, seg := range segs[:len(segs)-1] {
				v := mrb.constGetOpt(cur, mrb.Intern(seg))
				if v.IsUndef() || v.Class() == nil {
					return nilValue
				}
				cur = v.Class()
			}
			return mrb.constSourceLocation(cur, mrb.Intern(segs[len(segs)-1]), inherit)
		}
		k, ok := mrb.nameArg(name)
		if !ok {
			return nilValue
		}
		return mrb.constSourceLocation(cur, k, inherit)
	}, ArgsArg(1, 1))
	mrb.DefineMethodV(mc, "remove_const", func(mrb *MrbState, self Value) Value {
		k, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		c := self.class()
		if v, ok := c.iv.del(mrb, k); ok {
			mrb.constSerial++ // cached lookups of it are stale
			return v
		}
		if mrb.autoloads != nil && mrb.autoloads[c] != nil {
			if _, ok := mrb.autoloads[c][k]; ok {
				delete(mrb.autoloads[c], k)
				mrb.constSerial++
				return nilValue
			}
		}
		return mrb.RaiseError(mrb.errorf(mrb.nameError, "constant %s not defined", mrb.constPath(c, k)))
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "constants", func(mrb *MrbState, self Value) Value {
		inherit := true
		if a := mrb.GetArgs(); len(a) > 0 && a[0].IsFalse() {
			inherit = false
		}
		seen := map[MrbSym]bool{}
		var out []Value
		for x := self.class(); x != nil; x = x.super {
			// Object's constants (and its ancestors') are not listed for
			// another class, as MRI's rb_mod_constants
			if x == mrb.objectClass && self.class() != mrb.objectClass {
				break
			}
			if x.iv != nil {
				for _, s := range x.iv.keys() {
					name := mrb.Name(s)
					if len(name) > 0 && name[0] >= 'A' && name[0] <= 'Z' && !seen[s] && !x.privConst[s] {
						seen[s] = true
						out = append(out, SymbolValue(s))
					}
				}
			}
			if mrb.autoloads != nil {
				for s := range mrb.autoloads[x] {
					if !seen[s] {
						seen[s] = true
						out = append(out, SymbolValue(s))
					}
				}
			}
			if !inherit {
				break
			}
		}
		return mrb.aryValue(out)
	}, ArgsOpt(1))
	mrb.DefineMethodV(mc, "class_variable_get", func(mrb *MrbState, self Value) Value {
		k, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		for x := self.class(); x != nil; x = x.super {
			if v, ok := x.iv.get(k); ok {
				return v
			}
		}
		return mrb.RaiseError(mrb.errorf(mrb.nameError, "uninitialized class variable %s in %s", mrb.Name(k), mrb.ClassName(self.class())))
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "class_variable_set", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		k, ok := mrb.nameArg(a[0])
		if !ok {
			return nilValue
		}
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		for x := self.class(); x != nil; x = x.super {
			if _, ok := x.iv.get(k); ok {
				x.iv.set(mrb, k, a[1])
				mrb.wb(&x.RBasic, a[1])
				return a[1]
			}
		}
		mrb.ivSetBasic(&self.class().RBasic, k, a[1])
		return a[1]
	}, ArgsReq(2))
	mrb.DefineMethodV(mc, "class_variable_defined?", func(mrb *MrbState, self Value) Value {
		k, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		for x := self.class(); x != nil; x = x.super {
			if _, ok := x.iv.get(k); ok {
				return trueValue
			}
		}
		return falseValue
	}, ArgsReq(1))
	mrb.DefineMethodV(mc, "class_variables", func(mrb *MrbState, self Value) Value {
		seen := map[MrbSym]bool{}
		var out []Value
		includeSuper := true
		if a := mrb.GetArgs(); len(a) > 0 && a[0].IsFalse() {
			includeSuper = false
		}
		for x := self.class(); x != nil; x = x.super {
			if x.iv != nil {
				for _, s := range x.iv.keys() {
					name := mrb.Name(s)
					if len(name) > 2 && name[0] == '@' && name[1] == '@' && !seen[s] {
						seen[s] = true
						out = append(out, SymbolValue(s))
					}
				}
			}
			if !includeSuper {
				break
			}
		}
		return mrb.aryValue(out)
	}, ArgsOpt(1))
	collectMethods := func(mrb *MrbState, self Value, wantVis func(uint8) bool) Value {
		includeSuper := true
		if a := mrb.GetArgs(); len(a) > 0 && a[0].IsFalse() {
			includeSuper = false
		}
		seen := map[MrbSym]bool{}
		var out []Value
		for k := self.class(); k != nil; k = k.super {
			if k.mt != nil {
				k.mt.each(func(mid MrbSym, m Method) {
					if !seen[mid] {
						seen[mid] = true
						if m.Defined() && wantVis(m.Vis) {
							out = append(out, SymbolValue(mid))
						}
					}
				})
			}
			if !includeSuper {
				break
			}
		}
		// Libraries generate methods from these lists. Keep their source
		// reproducible across states and processes despite map iteration.
		slices.SortFunc(out, func(a, b Value) int {
			return strings.Compare(mrb.Name(a.Sym()), mrb.Name(b.Sym()))
		})
		return mrb.aryValue(out)
	}
	mrb.DefineMethodV(mc, "instance_methods", func(mrb *MrbState, self Value) Value {
		return collectMethods(mrb, self, func(v uint8) bool { return v != VisPrivate })
	}, ArgsOpt(1))
	mrb.DefineMethodV(mc, "public_instance_methods", func(mrb *MrbState, self Value) Value {
		return collectMethods(mrb, self, func(v uint8) bool { return v == VisPublic })
	}, ArgsOpt(1))
	mrb.DefineMethodV(mc, "private_instance_methods", func(mrb *MrbState, self Value) Value {
		return collectMethods(mrb, self, func(v uint8) bool { return v == VisPrivate })
	}, ArgsOpt(1))
	mrb.DefineMethodV(mc, "protected_instance_methods", func(mrb *MrbState, self Value) Value {
		return collectMethods(mrb, self, func(v uint8) bool { return v == VisProtected })
	}, ArgsOpt(1))
	// method_defined?(name, inherit = true) & co.: without inherit only the
	// module's own method counts
	defined := func(name string, wantVis func(uint8) bool) {
		mrb.DefineMethodV(mc, name, func(mrb *MrbState, self Value) Value {
			args := mrb.GetArgs()
			c := self.class()
			mid, ok := mrb.nameArg(args[0])
			if !ok {
				return nilValue
			}
			m, _ := mrb.FindMethod(c, mid)
			return BoolValue(m.Defined() && wantVis(m.Vis) && (len(args) < 2 || args[1].Truthy() || methodClass(c, mid) == c))
		}, ArgsArg(1, 1))
	}
	defined("method_defined?", func(v uint8) bool { return v != VisPrivate })
	defined("public_method_defined?", func(v uint8) bool { return v == VisPublic })
	defined("private_method_defined?", func(v uint8) bool { return v == VisPrivate })
	defined("protected_method_defined?", func(v uint8) bool { return v == VisProtected })
	mrb.DefineMethodV(mc, "define_method", modDefineMethod, ArgsArg(1, 1))
	mrb.DefineMethodV(mc, "undef_method", func(mrb *MrbState, self Value) Value {
		for _, a := range mrb.GetArgs() {
			mid, ok := mrb.nameArg(a)
			if !ok {
				return nilValue
			}
			if m, _ := mrb.FindMethod(self.class(), mid); !m.Defined() {
				return mrb.RaiseError(mrb.undefinedMethodErr(self.class(), mid))
			}
			if err := mrb.CheckFrozen(self); err != nil {
				return mrb.RaiseError(err)
			}
			mrb.UndefMethod(self.class(), mid)
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodV(mc, "remove_method", func(mrb *MrbState, self Value) Value {
		for _, a := range mrb.GetArgs() {
			mid, ok := mrb.nameArg(a)
			if !ok {
				return nilValue
			}
			if err := mrb.RemoveMethod(self.class(), mid); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodV(mc, "alias_method", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		to, ok := mrb.nameArg(a[0])
		if !ok {
			return nilValue
		}
		from, ok := mrb.nameArg(a[1])
		if !ok {
			return nilValue
		}
		if err := mrb.AliasMethod(self.class(), to, from); err != nil {
			return mrb.RaiseError(err)
		}
		if err := mrb.methodAdded(self.class(), to); err != nil {
			return mrb.RaiseError(err)
		}
		return SymbolValue(to)
	}, ArgsReq(2))
	mrb.DefineMethodV(mc, "private", func(mrb *MrbState, self Value) Value { return modSetVis(mrb, self, VisPrivate) }, ArgsAny())
	mrb.DefineMethodV(mc, "public", func(mrb *MrbState, self Value) Value { return modSetVis(mrb, self, VisPublic) }, ArgsAny())
	mrb.DefineMethodV(mc, "protected", func(mrb *MrbState, self Value) Value { return modSetVis(mrb, self, VisProtected) }, ArgsAny())
	for _, private := range []bool{true, false} {
		name := "public_constant"
		if private {
			name = "private_constant"
		}
		mrb.DefineMethodV(mc, name, func(mrb *MrbState, self Value) Value {
			c := self.class()
			for _, a := range mrb.GetArgs() {
				k, ok := mrb.nameArg(a)
				if !ok {
					return nilValue
				}
				if _, ok := c.iv.get(k); !ok && mrb.autoloads[c][k] == "" {
					return mrb.RaiseError(mrb.errorf(mrb.nameError, "constant %s not defined", mrb.constPath(c, k)))
				}
				switch {
				case !private:
					delete(c.privConst, k)
				case c.privConst == nil:
					c.privConst = map[MrbSym]bool{k: true}
				default:
					c.privConst[k] = true
				}
			}
			return self
		}, ArgsAny())
	}
	mrb.DefineMethodV(mc, "deprecate_constant", func(mrb *MrbState, self Value) Value { return self }, ArgsAny())
	mrb.DefineMethodV(mc, "ruby2_keywords", func(mrb *MrbState, self Value) Value {
		c := self.class()
		for _, a := range mrb.GetArgs() {
			mid, ok := mrb.nameArg(a)
			if !ok {
				return nilValue
			}
			if m, _ := mrb.FindMethod(c, mid); m.Defined() {
				if m.Proc != nil {
					m.Proc.r2kw = true
				}
				if m.aot != nil {
					m.aot.r2kw = true
				}
			}
		}
		return nilValue
	}, ArgsAny())
	mrb.DefineMethodV(mc, "autoload", func(mrb *MrbState, self Value) Value {
		name, file := mrb.GetArgs2()
		k, ok := mrb.nameArg(name)
		if !ok {
			return nilValue
		}
		return mrb.autoloadArgs(self.class(), name, k, file)
	}, ArgsReq(2))
	mrb.DefineMethodV(mc, "autoload?", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		sym, ok := mrb.nameArg(args[0])
		if !ok {
			return nilValue
		}
		inherit := len(args) < 2 || (!args[1].IsNil() && !args[1].IsFalse())
		for c := self.class(); c != nil; c = c.super {
			if p, ok := mrb.GetAutoload(c, sym); ok {
				return mrb.StrNew(p)
			}
			if !inherit {
				break
			}
		}
		return nilValue
	}, ArgsArg(1, 1))
	mrb.DefineMethodV(mc, "private_class_method", func(mrb *MrbState, self Value) Value {
		sc := mrb.singletonClassOf(self.basic())
		for _, a := range mrb.GetArgs() {
			mid, ok := mrb.nameArg(a)
			if !ok {
				return nilValue
			}
			m, _ := mrb.FindMethod(sc, mid)
			if m.isUndef() && self.Type() == MrbTTModule {
				if im, ok := self.class().mt.get(mid); ok && !im.isUndef() {
					im.Vis = VisPrivate
					mrb.DefineMethodRaw(sc, mid, im)
					continue
				}
			}
			if m.isUndef() {
				return mrb.RaiseError(mrb.errorf(mrb.nameError, "undefined method '%s' for class '%s'", mrb.Name(mid), mrb.ClassName(sc)))
			}
			m.Vis = VisPrivate
			mrb.DefineMethodRaw(sc, mid, m)
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodV(mc, "public_class_method", func(mrb *MrbState, self Value) Value {
		modSetVis(mrb, mrb.singletonClassOf(self.basic()).Value(), VisPublic)
		return self
	}, ArgsAny())
	mrb.DefineMethodV(mc, "module_function", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if len(args) == 0 {
			mrb.setDefaultVis(self, visModuleFunc)
			return self
		}
		for _, a := range args {
			mid, ok := mrb.nameArg(a)
			if !ok {
				return nilValue
			}
			m, _ := mrb.FindMethod(self.class(), mid)
			m.Vis = VisPublic
			mrb.DefineMethodRaw(mrb.singletonClassOf(self.basic()), mid, m)
			m.Vis = VisPrivate
			mrb.DefineMethodRaw(self.class(), mid, m)
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodV(mc, "class_eval", objInstanceEval, ArgsAny())
	mrb.DefineMethodV(mc, "module_eval", objInstanceEval, ArgsAny())
	mrb.DefineMethodV(mc, "class_exec", objInstanceExec, ArgsAny())
	mrb.DefineMethodV(mc, "module_exec", objInstanceExec, ArgsAny())

	// Class
	cc := mrb.classClass
	mrb.DefineMethodV(cc, "attached_object", func(mrb *MrbState, self Value) Value {
		if self.Type() != MrbTTSClass {
			return mrb.Raisef(mrb.typeError, "'%s' is not a singleton class", mrb.ClassName(self.class()))
		}
		return self.class().attached
	}, ArgsNone())
	mrb.DefineMethodRaw(cc, mrb.Intern("new"), Method{Func: classNew, Aspec: ArgsAny(), special: methodClassNew, flags: methodFlagNeedsFrame})
	mrb.DefineMethodV(cc, "allocate", func(mrb *MrbState, self Value) Value { return mrb.allocObject(self.class()) }, ArgsNone())
	// skips included modules only: a singleton class's superclass is the
	// superclass's singleton class (A.singleton_class.superclass is
	// #<Class:Object>), as rb_class_superclass
	mrb.DefineMethodV(cc, "superclass", func(mrb *MrbState, self Value) Value {
		s := self.class().super
		for s != nil && s.tt == MrbTTIClass {
			s = s.super
		}
		if s == nil {
			return nilValue
		}
		return s.Value()
	}, ArgsNone())
	// each before its own descendants, the oldest first
	mrb.DefineMethodV(mc, "descendants", func(mrb *MrbState, self Value) Value {
		var out []Value
		seen := map[*RClass]bool{self.class(): true}
		var visit func(c *RClass)
		visit = func(c *RClass) {
			for _, wp := range c.dependents {
				d := realOwner(wp.Value())
				if d == nil || d.tt == MrbTTSClass || d.refinedTarget != nil || seen[d] {
					continue
				}
				seen[d] = true
				out = append(out, d.Value())
				visit(d)
			}
		}
		visit(self.class())
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(cc, "subclasses", func(mrb *MrbState, self Value) Value {
		c := self.class()
		var out []Value
		for _, wp := range c.dependents {
			if sub := wp.Value(); sub != nil && sub.tt == MrbTTClass && realClass(sub.super) == c {
				out = append(out, sub.Value())
			}
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(cc, "inherited", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsReq(1))
	mrb.DefineClassMethodV(cc, "new", func(mrb *MrbState, self Value) Value {
		super := mrb.objectClass
		if a := mrb.GetArgs(); len(a) > 0 {
			if a[0].Type() != MrbTTClass {
				return mrb.Raise(mrb.typeError, "superclass must be an instance of Class")
			}
			super = a[0].class()
		}
		c := mrb.newClass(super)
		if _, err := mrb.Funcall(super.Value(), "inherited", c.Value()); err != nil {
			return mrb.RaiseError(err)
		}
		if blk := mrb.GetArgsBlock(); !blk.IsNil() {
			if _, err := mrb.CallProcUnder(blk.proc(), c.Value(), c, nil); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return c.Value()
	}, ArgsOpt(1))
	mrb.DefineMethodV(mc, "initialize", func(mrb *MrbState, self Value) Value {
		if blk := mrb.GetArgsBlock(); !blk.IsNil() {
			if _, err := mrb.CallProcUnder(blk.proc(), self, self.class(), nil); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodRaw(mrb.singletonClassOf(&mc.RBasic), mrb.Intern("new"), Method{Func: func(mrb *MrbState, self Value) Value {
		m := mrb.newModule()
		if self.class() != mrb.moduleClass {
			m.setClass(self.class())
			var blk *RProc
			if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
				blk = b.proc()
			}
			ci := mrb.goFrame()
			args := append([]Value(nil), mrb.frameArgs(ci)...)
			kw := nilValue
			if ci.kw {
				k := mrb.c.stack[ci.base+mrb.kwIndex(ci)]
				if k.Type() == MrbTTHash && k.hash().size() > 0 {
					kw = k
				}
			}
			if _, err := mrb.FuncallArgvKw(m.Value(), mrb.sym.initialize, args, kw, blk); err != nil {
				return mrb.RaiseError(err)
			}
			return m.Value()
		}
		if blk := mrb.GetArgsBlock(); !blk.IsNil() {
			if _, err := mrb.CallProcUnder(blk.proc(), m.Value(), m, nil); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return m.Value()
	}, Aspec: ArgsAny(), flags: methodFlagNeedsFrame})
	mrb.DefineMethodRaw(mrb.singletonClassOf(&mc.RBasic), mrb.Intern("nesting"), Method{Func: func(mrb *MrbState, _ Value) Value {
		c := mrb.c
		idx := c.ci
		if !mrb.frameless() {
			idx--
		}
		var out []Value
		for ; idx >= 0; idx-- {
			ci := c.cis[idx]
			if ci.proc != nil && ci.proc.irep != nil {
				for p := ci.proc; p != nil; p = p.upper {
					if p.flags&procNesting != 0 && p.flags&procEvalTarget == 0 {
						if tc := p.targetClass(); tc != nil {
							out = append(out, tc.Value())
						}
					}
				}
				break
			}
		}
		return mrb.aryValue(out)
	}, Aspec: ArgsNone(), flags: methodFlagNeedsFrame})

}

func modToS(mrb *MrbState, self Value) Value { return mrb.StrNew(mrb.ClassName(self.class())) }

func modAttrReader(mrb *MrbState, self Value) Value { return modAttrs(mrb, self, true, false) }
func modAttrWriter(mrb *MrbState, self Value) Value { return modAttrs(mrb, self, false, true) }

// modAttrs defines the readers and/or writers attr_reader, attr_writer and
// attr_accessor name, and returns their names, as MRI's (so that
// `private attr_reader :x` works): per attribute the reader, then the writer.
func modAttrs(mrb *MrbState, self Value, reader, writer bool) Value {
	c := self.class()
	if err := mrb.CheckFrozen(self); err != nil {
		return mrb.RaiseError(err)
	}
	args := mrb.GetArgs()
	names := make([]Value, 0, 2*len(args))
	for _, a := range args {
		sym, ok := mrb.nameArg(a)
		if !ok {
			return nilValue
		}
		name := mrb.Name(sym)
		iv := mrb.Intern("@" + name)
		if reader {
			mid := mrb.Intern(name)
			mrb.defineScoped(c, mid, Method{
				Func:    func(mrb *MrbState, self Value) Value { return mrb.IVGet(self, iv) },
				Aspec:   ArgsNone(),
				special: methodAttrReader, attr: iv,
			})
			if err := mrb.methodAdded(c, mid); err != nil {
				return mrb.RaiseError(err)
			}
			names = append(names, SymbolValue(mid))
		}
		if writer {
			mid := mrb.Intern(name + "=")
			mrb.defineScoped(c, mid, Method{
				Func: func(mrb *MrbState, self Value) Value {
					v := mrb.GetArgsFirst()
					if err := mrb.IVSet(self, iv, v); err != nil {
						return mrb.RaiseError(err)
					}
					return v
				},
				Aspec:   ArgsReq(1),
				special: methodAttrWriter, attr: iv,
			})
			if err := mrb.methodAdded(c, mid); err != nil {
				return mrb.RaiseError(err)
			}
			names = append(names, SymbolValue(mid))
		}
	}
	return mrb.aryValue(names)
}

// autoloadArgs is autoload(name, file) for the class c.
func (mrb *MrbState) autoloadArgs(c *RClass, name Value, k MrbSym, file Value) Value {
	if mrb.checkConstName(name, mrb.Name(k)) != nil {
		return mrb.Raise(mrb.nameError, "autoload must be constant name: "+mrb.Name(k))
	}
	path, err := mrb.pathValue(file)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if path.str().slen == 0 {
		return mrb.Raise(mrb.argumentError, "empty feature name")
	}
	mrb.SetAutoload(c, k, path.String())
	return nilValue
}

// checkConstName is the error of a name (or a segment of the path name) that
// cannot be a constant's.
func (mrb *MrbState) checkConstName(name Value, seg string) error {
	if r, _ := utf8.DecodeRuneInString(seg); (unicode.IsUpper(r) || unicode.IsTitle(r)) && !strings.ContainsFunc(seg, func(r rune) bool {
		return r < utf8.RuneSelf && r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		return nil
	}
	exc := mrb.newExc(mrb.nameError, "wrong constant name "+mrb.constNameText(name))
	_ = mrb.IVSet(exc, mrb.Intern("@name"), name)
	return mrb.rubyError(exc.basic())
}

// constNameArg is the constant name v, a Symbol or a String.
func (mrb *MrbState) constNameArg(v Value) (string, error) {
	if !v.IsSym() && !v.IsString() {
		s, err := mrb.convertType(v, MrbTTString, "String", "to_str")
		if err != nil {
			return "", mrb.errorf(mrb.typeError, "%s is not a symbol nor a string", mrb.inspectString(v))
		}
		v = s
	}
	name := mrb.constNameText(v)
	return name, mrb.checkConstName(v, name)
}

func (mrb *MrbState) constNameText(v Value) string {
	if v.IsSym() {
		return mrb.Name(v.Sym())
	}
	return v.String()
}

func modDefineMethod(mrb *MrbState, self Value) Value {
	a := mrb.GetArgs()
	mid, ok := mrb.nameArg(a[0])
	if !ok {
		return nilValue
	}
	var body Value
	if len(a) > 1 {
		body = a[1]
	} else {
		body = mrb.GetArgsBlock()
	}
	if err := mrb.CheckFrozen(self); err != nil {
		return mrb.RaiseError(err)
	}
	if body.Type() != MrbTTProc {
		if len(a) > 1 {
			var owner *RClass
			var m Method
			switch d := mrb.DataGetInterface(body).(type) {
			case *unboundMethodData:
				owner, m = d.owner, d.m
			case *boundMethodData:
				owner, m = d.owner, d.m
			default:
				return mrb.Raisef(mrb.typeError, "wrong argument type %s (expected Proc/Method/UnboundMethod)", mrb.ClassName(mrb.ObjClass(body)))
			}
			// its self must be one the method can have
			if c := self.class(); owner != nil && owner.tt != MrbTTModule && owner != c && !mrb.includes(c, owner) {
				if owner.tt == MrbTTSClass {
					return mrb.Raise(mrb.typeError, "can't bind singleton method to a different class")
				}
				return mrb.Raisef(mrb.typeError, "bind argument must be a subclass of %s", mrb.ClassName(owner))
			}
			mrb.defineScoped(self.class(), mid, m)
			if err := mrb.methodAdded(self.class(), mid); err != nil {
				return mrb.RaiseError(err)
			}
			return SymbolValue(mid)
		}
		return mrb.Raise(mrb.argumentError, "tried to create Proc object without a block")
	}
	p := *body.proc()
	if p.refined {
		return mrb.Raise(mrb.argumentError, "can't define a method from a Proc with refinements")
	}
	p.flags = p.flags&^procInPE | procStrict | procMethodBody
	mrb.defineScoped(self.class(), mid, Method{Proc: &p})
	if err := mrb.methodAdded(self.class(), mid); err != nil {
		return mrb.RaiseError(err)
	}
	return SymbolValue(mid)
}

// defineScoped defines m, of define_method or attr_reader, with the default
// visibility of the class body that the caller is in, if that is c's.
func (mrb *MrbState) defineScoped(c *RClass, mid MrbSym, m Method) {
	m.Vis = mrb.callerDefaultVis(c)
	if m.Vis == visModuleFunc {
		if m.Proc != nil { // an attribute gets no copy for the module
			sm := m
			sm.Vis = VisPublic
			mrb.DefineMethodRaw(mrb.singletonClassOf(&c.RBasic), mid, sm)
		}
		m.Vis = VisPrivate
	}
	mrb.DefineMethodRaw(c, mid, m)
}

// callerDefaultVis is the default visibility (setDefaultVis) of the class
// body around the code that called the running Go method, blocks in it
// included; public when that is not a body of c.
func (mrb *MrbState) callerDefaultVis(c *RClass) uint8 {
	callerCI := mrb.c.ci - 1
	if mrb.frameless() {
		callerCI = mrb.c.ci
	}
	if st := mrb.aot; st != nil && st.scope != nil && st.scope.ctx == mrb.c && st.scope.ci == callerCI {
		if st.scope.defining && st.scope.class.Class() == c {
			return st.scope.vis
		}
		return VisPublic
	}
	for callerCI >= 0 && (mrb.c.cis[callerCI].proc == nil || mrb.c.cis[callerCI].proc.irep == nil) {
		callerCI-- // Kernel#send
	}
	if callerCI < 0 {
		return VisPublic
	}
	ci := mrb.c.cis[callerCI]
	p := ci.proc
	for p != nil && p.irep != nil && !p.isScope() && p.upper != nil {
		p = p.upper
	}
	if p == nil || p.irep == nil {
		return VisPublic
	}
	for i := callerCI; i >= 0; i-- {
		if f := mrb.c.cis[i]; f.proc == p {
			if f.vis != VisPublic && mrb.crefClass(f) == c {
				return f.vis
			}
			break
		}
	}
	return VisPublic
}

// setDefaultVis is a bare private/public/protected/module_function: the
// default for the defs that follow in the body that called it. A compiled
// class body has no frame: its AotScope keeps the default (when the call
// comes straight from that body); bytecode keeps it in its frame.
func (mrb *MrbState) setDefaultVis(self Value, vis uint8) {
	callerCI := mrb.c.ci - 1
	if mrb.frameless() {
		callerCI = mrb.c.ci
	}
	if st := mrb.aot; st != nil && st.scope != nil && st.scope.ctx == mrb.c && st.scope.ci == callerCI &&
		self.Identical(st.scope.class) {
		st.scope.vis = vis
		return
	}
	for i := callerCI; i >= 0; i-- {
		c := mrb.c.cis[i]
		if c.proc != nil && c.proc.irep != nil {
			c.vis = vis
			break
		}
	}
}

func modSetVis(mrb *MrbState, self Value, vis uint8) Value {
	args := mrb.GetArgs()
	if len(args) == 0 {
		mrb.setDefaultVis(self, vis)
		return nilValue
	}
	if err := mrb.CheckFrozen(self); err != nil {
		return mrb.RaiseError(mrb.frozenErr(self)) // the class, a singleton class too
	}
	for _, a := range args {
		names := []Value{a}
		if a.Type() == MrbTTArray {
			names = slices.Clone(a.ary().slice())
		}
		for _, n := range names {
			mid, ok := mrb.nameArg(n)
			if !ok {
				return nilValue
			}
			m, owner := mrb.methodIn(self.class(), mid)
			kind := "class"
			if self.class().tt == MrbTTModule {
				kind = "module"
				if !m.Defined() {
					m, owner = mrb.methodIn(mrb.objectClass, mid)
				}
			}
			if !m.Defined() {
				return mrb.RaiseError(mrb.errorf(mrb.nameError, "undefined method '%s' for %s '%s'", mrb.Name(mid), kind, mrb.ClassName(self.class())))
			}
			if m.Vis == vis && owner != self.class() {
				continue // nothing to change (rb_export_method)
			}
			m.Vis = vis
			// an inherited method: an entry standing for it (MRI's ZSUPER),
			// so its `super` still starts after its own owner
			if owner != self.class() {
				m.flags |= methodFlagZsuper
			} else {
				m.flags &^= methodFlagZsuper
			}
			mrb.DefineMethodRaw(self.class(), mid, m)
		}
	}
	// a bare `private` (default visibility for later defs) is not tracked
	// yet: see DESIGN.md
	if len(args) == 1 {
		return args[0]
	}
	return nilValue
}

func classNew(mrb *MrbState, self Value) Value {
	c := self.class()
	obj := mrb.allocObject(c)
	var blk *RProc
	if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
		blk = b.proc()
	}
	ci := mrb.goFrame()
	args := append([]Value(nil), mrb.frameArgs(ci)...)
	kw := nilValue
	if ci.kw {
		k := mrb.c.stack[ci.base+mrb.kwIndex(ci)]
		if k.Type() == MrbTTHash && k.hash().size() > 0 {
			kw = k
		}
	}
	if _, err := mrb.FuncallArgvKw(obj, mrb.sym.initialize, args, kw, blk); err != nil {
		return mrb.RaiseError(err)
	}
	return obj
}

// constPathName reports whether s is a constant path ("A", "::A::B"), which
// set_temporary_name refuses.
func constPathName(s string) bool {
	s = strings.TrimPrefix(s, "::")
	for _, part := range strings.Split(s, "::") {
		if part == "" || part[0] < 'A' || part[0] > 'Z' {
			return false
		}
		for i := 1; i < len(part); i++ {
			b := part[i]
			if !(b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= 0x80) {
				return false
			}
		}
	}
	return true
}
