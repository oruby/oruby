// Global variables, constants and class variables.
// Port of: src/variable.c

package pure

// GVGet reads a global variable (mrb_gv_get).
func (mrb *MrbState) GVGet(k MrbSym) Value {
	if k == mrb.sym.lastMatch {
		return mrb.LastMatch() // frame-local (svar.go)
	}
	x, _ := mrb.globals.get(k)
	return x
}

// GVSet writes a global variable (mrb_gv_set).
func (mrb *MrbState) GVSet(k MrbSym, v Value) {
	if k == mrb.sym.lastMatch {
		mrb.SetLastMatch(v) // frame-local (svar.go)
		return
	}
	mrb.globals.set(mrb, k, v)
}

// ConstSet sets c::k (mrb_const_set); a class assigned to a constant takes
// its name.
func (mrb *MrbState) ConstSet(c *RClass, k MrbSym, v Value) {
	if vc := v.Class(); vc != nil && vc.name == "" && vc.tt != MrbTTSClass {
		if c == mrb.objectClass {
			vc.name = mrb.Name(k)
		} else {
			vc.name = mrb.ClassName(c) + "::" + mrb.Name(k)
		}
	}
	mrb.ivSetBasic(&c.RBasic, k, v)
}

// SetAutoload registers a lazy require path for c::k.
func (mrb *MrbState) SetAutoload(c *RClass, k MrbSym, path string) {
	if c == nil {
		c = mrb.objectClass
	}
	if mrb.autoloads == nil {
		mrb.autoloads = make(map[*RClass]map[MrbSym]string)
	}
	if mrb.autoloads[c] == nil {
		mrb.autoloads[c] = make(map[MrbSym]string)
	}
	mrb.autoloads[c][k] = path
}

// GetAutoload returns the registered autoload path for c::k, if any.
func (mrb *MrbState) GetAutoload(c *RClass, k MrbSym) (string, bool) {
	if c == nil {
		c = mrb.objectClass
	}
	if mrb.autoloads == nil {
		return "", false
	}
	p, ok := mrb.autoloads[c][k]
	return p, ok
}

func (mrb *MrbState) constGetOpt(c *RClass, k MrbSym) Value {
	v, _ := mrb.constGetOptErr(c, k)
	return v
}

func (mrb *MrbState) triggerAutoload(c *RClass, k MrbSym) error {
	if mrb.autoloads == nil {
		return nil
	}
	if am := mrb.autoloads[c]; am != nil {
		if p, ok := am[k]; ok {
			delete(am, k)
			_, err := mrb.Funcall(mrb.topSelf, "require", mrb.StrNew(p))
			return err
		}
	}
	return nil
}

// constGetOptErr looks k up in c and its ancestors, then Object; undef if not
// found, returning any error raised while triggering an autoload.
func (mrb *MrbState) constGetOptErr(c *RClass, k MrbSym) (Value, error) {
	for x := c; x != nil; x = x.super {
		if v, ok := x.iv.get(k); ok {
			return v, nil
		}
		if err := mrb.triggerAutoload(x, k); err != nil {
			return undefValue, err
		}
		if v, ok := x.iv.get(k); ok {
			return v, nil
		}
	}
	if c != nil && c.tt == MrbTTModule || c != nil && c.tt == MrbTTSClass {
		if v, ok := mrb.objectClass.iv.get(k); ok {
			return v, nil
		}
		if err := mrb.triggerAutoload(mrb.objectClass, k); err != nil {
			return undefValue, err
		}
		if v, ok := mrb.objectClass.iv.get(k); ok {
			return v, nil
		}
	}
	return undefValue, nil
}

// ConstGet reads c::k (mrb_const_get), raising NameError when missing.
func (mrb *MrbState) ConstGet(c *RClass, k MrbSym) (Value, error) {
	v, err := mrb.constGetOptErr(c, k)
	if err != nil {
		return nilValue, err
	}
	if v.IsUndef() {
		return nilValue, mrb.errorf(mrb.nameError, "uninitialized constant %s", mrb.constPath(c, k))
	}
	return v, nil
}

func (mrb *MrbState) constPath(c *RClass, k MrbSym) string {
	if c == nil || c == mrb.objectClass {
		return mrb.Name(k)
	}
	return mrb.ClassName(c) + "::" + mrb.Name(k)
}

// vmConstGet resolves a bare constant from the running frame: the lexical
// scopes (each scope proc's class, innermost first), then the ancestry of
// the innermost one, then Object (mrb_vm_const_get).
func (mrb *MrbState) vmConstGet(ci *CallInfo, k MrbSym) (Value, error) {
	var cref *RClass
	for p := ci.proc; p != nil; p = p.upper {
		if !p.isScope() {
			continue
		}
		tc := p.targetClass()
		if tc == nil {
			continue
		}
		if cref == nil {
			cref = tc
		}
		// the top level is not a lexical scope: Object is searched as an
		// ancestor, after the modules the class includes
		if tc == mrb.objectClass {
			break
		}
		if v, ok := tc.iv.get(k); ok {
			return v, nil
		}
		if mrb.autoloads != nil {
			if am := mrb.autoloads[tc]; am != nil {
				if p, ok := am[k]; ok {
					delete(am, k)
					if _, err := mrb.Funcall(mrb.topSelf, "require", mrb.StrNew(p)); err != nil {
						return nilValue, err
					}
					if v, ok := tc.iv.get(k); ok {
						return v, nil
					}
				}
			}
		}
	}
	if cref == nil {
		cref = mrb.objectClass
	}
	v, err := mrb.constGetOptErr(cref, k)
	if err != nil {
		return nilValue, err
	}
	if !v.IsUndef() {
		return v, nil
	}
	if v, ok := mrb.objectClass.iv.get(k); ok {
		return v, nil
	}
	return nilValue, mrb.errorf(mrb.nameError, "uninitialized constant %s", mrb.Name(k))
}

func (mrb *MrbState) vmConstDefined(ci *CallInfo, k MrbSym) bool {
	var cref *RClass
	for p := ci.proc; p != nil; p = p.upper {
		if !p.isScope() {
			continue
		}
		tc := p.targetClass()
		if tc == nil {
			continue
		}
		if cref == nil {
			cref = tc
		}
		if tc == mrb.objectClass {
			break
		}
		if _, ok := tc.iv.get(k); ok {
			return true
		}
	}
	if cref == nil {
		cref = mrb.objectClass
	}
	if v := mrb.constGetOpt(cref, k); !v.IsUndef() {
		return true
	}
	_, ok := mrb.objectClass.iv.get(k)
	return ok
}

// crefClass is the class a `def` or a constant assignment in the frame
// targets (mrb_vm_cref_class / check_target_class).
func (mrb *MrbState) crefClass(ci *CallInfo) *RClass {
	for p := ci.proc; p != nil; p = p.upper {
		if p.isScope() {
			if tc := p.targetClass(); tc != nil {
				return tc
			}
		}
	}
	if ci.tc != nil {
		return ci.tc
	}
	return mrb.objectClass
}

// classVarBase finds the class whose class variables the frame uses.
func (mrb *MrbState) classVarBase(ci *CallInfo) *RClass {
	c := mrb.crefClass(ci)
	for c != nil && (c.tt == MrbTTSClass || c.tt == MrbTTIClass) {
		if c.tt == MrbTTSClass {
			if ac := c.attached.Class(); ac != nil {
				c = ac
				continue
			}
		}
		c = c.super
	}
	return c
}

func (mrb *MrbState) cvGet(ci *CallInfo, k MrbSym) (Value, error) {
	c := mrb.classVarBase(ci)
	for x := c; x != nil; x = x.super {
		if v, ok := x.iv.get(k); ok {
			return v, nil
		}
	}
	return nilValue, mrb.errorf(mrb.nameError, "uninitialized class variable %s in %s", mrb.Name(k), mrb.ClassName(c))
}

func (mrb *MrbState) cvSet(ci *CallInfo, k MrbSym, v Value) {
	c := mrb.classVarBase(ci)
	for x := c; x != nil; x = x.super {
		if _, ok := x.iv.get(k); ok {
			x.iv.set(mrb, k, v)
			return
		}
	}
	mrb.ivSetBasic(&c.RBasic, k, v)
}

// DefineGlobalConst sets a top-level constant (mrb_define_global_const).
func (mrb *MrbState) DefineGlobalConst(name string, v Value) {
	mrb.ConstSet(mrb.objectClass, mrb.Intern(name), v)
}

// SetGV sets global variable name (with its $) to a Go value.
func (mrb *MrbState) SetGV(name string, v any) { mrb.GVSet(mrb.Intern(name), mrb.Value(v)) }

// GetGV reads global variable name (with its $).
func (mrb *MrbState) GetGV(name string) Value { return mrb.GVGet(mrb.Intern(name)) }
