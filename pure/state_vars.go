// Global variables, constants and class variables.
// Port of: src/variable.c

package pure

// GVGet reads a global variable (mrb_gv_get).
func (mrb *MrbState) GVGet(k MrbSym) Value {
	if k == mrb.sym.lastMatch {
		return mrb.LastMatch() // frame-local (svar.go)
	}
	if k == mrb.sym.defout {
		k = mrb.sym.stdout
	}
	x, _ := mrb.globals.get(k)
	return x
}

// GVSet writes a global variable (mrb_gv_set).
func (mrb *MrbState) GVSet(k MrbSym, v Value) {
	// an ensure assigns what unwinds through it to $!, and only an exception
	// is that: not a break, a throw, or a compiled break or return
	if k == mrb.sym.errinfo && !v.IsNil() && (v.Type() != MrbTTException || mrb.AotIsUnwindValue(v) || !mrb.IsKindOf(v, mrb.exceptionClass)) {
		return
	}
	if k == mrb.sym.lastMatch {
		mrb.SetLastMatch(v) // frame-local (svar.go)
		return
	}
	if k == mrb.sym.defout {
		k = mrb.sym.stdout
	}
	mrb.globals.set(mrb, k, v)
}

// gvAssign is an assignment to a global variable in Ruby code: $stdout takes
// only what has a #write.
func (mrb *MrbState) gvAssign(k MrbSym, v Value) error {
	if (k == mrb.sym.stdout || k == mrb.sym.defout) && !mrb.RespondTo(v, mrb.Intern("write")) {
		return mrb.errorf(mrb.typeError, "$stdout must have write method, %s given", mrb.ClassName(mrb.ObjClass(v)))
	}
	mrb.GVSet(k, v)
	return nil
}

// ConstSet sets c::k (mrb_const_set); a class assigned to a constant takes
// its name.
func (mrb *MrbState) ConstSet(c *RClass, k MrbSym, v Value) {
	if vc := v.Class(); vc != nil && (vc.name == "" || vc.tmpName) && vc.tt != MrbTTSClass {
		vc.tmpName = false
		if c == mrb.objectClass {
			vc.name = mrb.Name(k)
		} else {
			vc.name = mrb.ClassName(c) + "::" + mrb.Name(k)
		}
	}
	mrb.ivSetBasic(&c.RBasic, k, v)
	mrb.noteConstLocation(c, k)
	mrb.constAdded(c, k)
}

// constAdded calls c.const_added(k) after a constant is defined in c (set,
// class or module defined, const_set, autoload), as MRI does, when it is
// overridden (Zeitwerk sets up a namespace's autoloads from it). An
// exception it raises is left pending.
func (mrb *MrbState) constAdded(c *RClass, k MrbSym) {
	if c == nil || c.tt == MrbTTSClass {
		return
	}
	sym := mrb.Intern("const_added")
	m, _ := mrb.FindMethod(mrb.ClassOf(c.Value()), sym)
	if !m.Defined() || m.special == methodConstAddedNop {
		return
	}
	if _, err := mrb.FuncallArgv(c.Value(), sym, []Value{SymbolValue(k)}, nil); err != nil {
		mrb.exc = mrb.errExc(err)
	}
}

// srcLoc is a file and line of Ruby source.
type srcLoc struct {
	file string
	line int
	ir   *Irep
	pc   int
}

func (mrb *MrbState) rawRubyLocation() (loc srcLoc, ok bool) {
	c := mrb.c
	if c == nil {
		return loc, false
	}
	for i := c.ci; i >= 0; i-- {
		ci := c.cis[i]
		if ci.proc == nil || ci.proc.irep == nil {
			continue
		}
		ir := ci.proc.irep
		pc := ci.pc - 1
		if cd := mrb.irepCode(ir); cd != nil {
			pc = cd.byteAddr(pc)
		}
		if pc < 0 {
			pc = 0
		}
		return srcLoc{ir: ir, pc: pc}, true
	}
	return loc, false
}

// rubyLocation is the file and line of the innermost Ruby frame (a bundle
// file by its virtual path); ok is false outside Ruby code (core setup).
func (mrb *MrbState) rubyLocation() (loc srcLoc, ok bool) {
	c := mrb.c
	if c == nil {
		return loc, false
	}
	for i := c.ci; i >= 0; i-- {
		ci := c.cis[i]
		if ci.proc == nil || ci.proc.irep == nil {
			continue
		}
		ir := ci.proc.irep
		pc := ci.pc - 1
		if cd := mrb.irepCode(ir); cd != nil {
			pc = cd.byteAddr(pc)
		}
		if pc < 0 {
			pc = 0
		}
		file := ir.Filename(pc)
		if file == "" {
			return loc, false
		}
		return srcLoc{file: mrb.orbSourcePath(file), line: ir.Line(pc)}, true
	}
	return loc, false
}

// noteConstLocation records where c::k is being set, for
// const_source_location, without eagerly decoding DBG line tables at boot.
type constLocKey struct {
	cls *RClass
	sym MrbSym
}

func (mrb *MrbState) noteConstLocation(c *RClass, k MrbSym) {
	loc, ok := mrb.rawRubyLocation()
	if !ok {
		return
	}
	if mrb.constLocs == nil {
		mrb.constLocs = make(map[constLocKey]srcLoc)
	}
	mrb.constLocs[constLocKey{cls: c, sym: k}] = loc
	mrb.pinNursery(c.val)
}

// constSourceLocation is Module#const_source_location for one name in c:
// [file, line] where it was set (or autoloaded from), [] when it was not
// set from Ruby code, nil when c (and with inherit its ancestors, then
// Object) has no such constant.
func (mrb *MrbState) constSourceLocation(c *RClass, k MrbSym, inherit bool) Value {
	found := func(x *RClass) Value {
		owner := x
		if x.tt == MrbTTIClass && x.classID != 0 {
			owner = mrb.basicClass(&x.RBasic)
		}
		if loc, ok := mrb.constLocs[constLocKey{cls: owner, sym: k}]; ok {
			file, line := loc.file, loc.line
			if file == "" && loc.ir != nil {
				file = loc.ir.Filename(loc.pc)
				if file == "" {
					return mrb.aryValue(nil)
				}
				file = mrb.orbSourcePath(file)
				line = loc.ir.Line(loc.pc)
			}
			return mrb.aryValue([]Value{mrb.StrNew(file), IntValue(int64(line))})
		}
		return mrb.aryValue(nil)
	}
	if x := mrb.constHolder(c, k, inherit); x != nil {
		return found(x)
	}
	return nilValue
}

// constHolder is the class or module whose table (or pending autoload)
// constSourceLocation finds k in, nil for none: const_defined? and
// defined?(Const) need no [file, line] made.
func (mrb *MrbState) constHolder(c *RClass, k MrbSym, inherit bool) *RClass {
	has := func(x *RClass) bool {
		if _, ok := x.iv.get(k); ok {
			return true
		}
		owner := x
		if x.tt == MrbTTIClass && x.classID != 0 {
			owner = mrb.basicClass(&x.RBasic)
		}
		_, ok := mrb.autoloads[owner][k]
		return ok
	}
	for x := c; x != nil; x = x.super {
		if has(x) {
			return x
		}
		if !inherit {
			return nil
		}
	}
	if c.tt == MrbTTModule && has(mrb.objectClass) {
		return mrb.objectClass
	}
	return nil
}

// SetAutoload registers a lazy require path for c::k.
func (mrb *MrbState) SetAutoload(c *RClass, k MrbSym, path string) {
	if c == nil {
		c = mrb.objectClass
	}
	mrb.noteConstLocation(c, k)
	defer mrb.constAdded(c, k)
	if mrb.autoloads == nil {
		mrb.autoloads = make(map[*RClass]map[MrbSym]string)
	}
	if mrb.autoloads[c] == nil {
		mrb.autoloads[c] = make(map[MrbSym]string)
	}
	mrb.autoloads[c][k] = path
	mrb.pinNursery(c.val)
	// a cached read of k that found it further out is stale
	mrb.constSerial++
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
			// MRI's autoload: the registration stays while the file loads
			// (a lookup from inside it does not load it again) and after a
			// failed load (the next lookup tries again); it goes once the
			// file has loaded
			key := autoloadKey{c, k}
			if mrb.autoloading[key] {
				return nil
			}
			if mrb.autoloading == nil {
				mrb.autoloading = make(map[autoloadKey]bool)
			}
			mrb.autoloading[key] = true
			_, err := mrb.Funcall(mrb.topSelf, "require", mrb.StrNew(p))
			delete(mrb.autoloading, key)
			// a read of k from inside the file, cached while it loaded,
			// found k further out (or the load failed): read it again
			mrb.constSerial++
			if err == nil && am[k] == p {
				delete(am, k)
			}
			return err
		}
	}
	return nil
}

// autoloadKey is one autoload registration (c::k).
type autoloadKey struct {
	c *RClass
	k MrbSym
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
		return mrb.constMissing(c, k)
	}
	return v, nil
}

// constMissing is what a failed read of base::k gives (const_missing in
// variable.c): base's const_missing when Ruby code defines one (it may
// answer with a value), else the NameError of the default
// Module#const_missing.
func (mrb *MrbState) constMissing(base *RClass, k MrbSym) (Value, error) {
	if base == nil {
		base = mrb.objectClass
	}
	if m, _ := mrb.FindMethod(mrb.ClassOf(base.Value()), mrb.sym.constMissing); m.Defined() && m.rubyCode() {
		return mrb.FuncallArgv(base.Value(), mrb.sym.constMissing, []Value{SymbolValue(k)}, nil)
	}
	return nilValue, mrb.uninitializedConstant(base, k)
}

// constPrivate is what c::k gives for a private constant: const_missing's
// answer or a NameError.
func (mrb *MrbState) constPrivate(c *RClass, k MrbSym) (Value, error) {
	if m, _ := mrb.FindMethod(mrb.ClassOf(c.Value()), mrb.sym.constMissing); m.Defined() && m.rubyCode() {
		return mrb.constMissing(c, k)
	}
	exc := mrb.newExc(mrb.nameError, "private constant "+mrb.ClassName(c)+"::"+mrb.Name(k)+" referenced")
	_ = mrb.IVSet(exc, mrb.Intern("@name"), SymbolValue(k))
	_ = mrb.IVSet(exc, mrb.Intern("@receiver"), c.Value())
	return nilValue, mrb.rubyError(exc.basic())
}

// uninitializedConstant is the NameError for a missing base::k, with the
// name and receiver MRI gives it.
func (mrb *MrbState) uninitializedConstant(base *RClass, k MrbSym) error {
	exc := mrb.newExc(mrb.nameError, "uninitialized constant "+mrb.constPath(base, k))
	_ = mrb.IVSet(exc, mrb.Intern("@name"), SymbolValue(k))
	_ = mrb.IVSet(exc, mrb.Intern("@receiver"), base.Value())
	return mrb.rubyError(exc.basic())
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
		if !p.isScope() || p.flags&procEvalTarget != 0 {
			continue
		}
		tc := p.targetClass()
		if tc == nil {
			continue
		}
		if cref == nil {
			cref = tc
			if tc.tt == MrbTTSClass {
				tc.constScope = true // see insertModules
			}
		}
		// the top level is not a lexical scope: Object is searched as an
		// ancestor, after the modules the class includes
		if tc == mrb.objectClass {
			break
		}
		if v, ok := tc.iv.get(k); ok {
			return v, nil
		}
		if err := mrb.triggerAutoload(tc, k); err != nil {
			return nilValue, err
		}
		if v, ok := tc.iv.get(k); ok {
			return v, nil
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
	return mrb.constMissing(cref, k)
}

func (mrb *MrbState) vmConstDefined(ci *CallInfo, k MrbSym) bool {
	var cref *RClass
	for p := ci.proc; p != nil; p = p.upper {
		if !p.isScope() || p.flags&procEvalTarget != 0 {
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

// lexicalClass is the class a bare class/module statement or constant
// assignment belongs to. A class_eval block keeps its lexical nesting.
func (mrb *MrbState) lexicalClass(ci *CallInfo) *RClass {
	evald := false
	for p := ci.proc; p != nil; p = p.upper {
		if p.skipForEval(&evald) {
			continue
		}
		if p.isScope() && p.flags&procEvalTarget == 0 {
			if tc := p.targetClass(); tc != nil {
				return tc
			}
		}
	}
	return mrb.objectClass
}

// crefClass is the class a `def` or a constant assignment in the frame
// targets (mrb_vm_cref_class / check_target_class).
func (mrb *MrbState) crefClass(ci *CallInfo) *RClass {
	evald := false
	for p := ci.proc; p != nil; p = p.upper {
		if p.skipForEval(&evald) {
			continue
		}
		if p.isScope() {
			if tc := p.targetClass(); tc != nil {
				return tc
			}
		}
	}
	if ci.tc != nil && !evald {
		return ci.tc
	}
	return mrb.objectClass
}

// skipForEval reports whether p does not count when the class of code eval'd
// by Kernel#eval or a Binding is looked for: that code's own proc and the
// method around it carry the class the method was found in (a singleton
// class for `def self.x`), while a class, a constant or a def in the String
// goes to the class or module body around the method.
func (p *RProc) skipForEval(evald *bool) bool {
	if p.flags&procBindingEval != 0 {
		*evald = true
	}
	return *evald && p.flags&(procNesting|procEvalTarget) == 0
}

// classVarBase finds the class whose class variables the frame uses.
// Lexical, as constants are: a class_eval block's class does not count.
func (mrb *MrbState) classVarBase(ci *CallInfo) *RClass {
	var c *RClass
	for p := ci.proc; p != nil && c == nil; p = p.upper {
		if p.isScope() && p.flags&procEvalTarget == 0 {
			c = p.targetClass()
		}
	}
	if c == nil {
		c = mrb.crefClass(ci)
	}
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
			mrb.wb(&x.RBasic, v)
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
