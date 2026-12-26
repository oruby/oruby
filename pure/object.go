// RObject and the conversions every object supports.
// Port of: src/object.c, include/mruby/object.h

package pure

import "reflect"

// RObject is a plain object (struct RObject).
type RObject struct {
	RBasic
	ivs       ivTable // the instance variables, allocated with the object (RBasic.iv points here)
	inlineCap uint8   // 0, 2, 4, or 8 for robj2/robj4/robj8 nursery pooling
}

func (o *RObject) Value() Value { return objValue(&o.RBasic) }

// Instantiate allocates an instance of c and calls initialize (Class#new).
func (mrb *MrbState) ObjAlloc(tt Type, c *RClass) Value {
	if c != nil && c.instTT == 0 && tt != 0 {
		c.instTT = tt
	}
	return mrb.allocObject(c)
}

// ObjID is v's object_id.
func (mrb *MrbState) ObjID(v Value) int {
	return int(objectID(mrb, v).Int())
}

func (mrb *MrbState) ObjEqual(a, b Value) bool {
	return a.Identical(b)
}

func (mrb *MrbState) DataValue(obj any) Value {
	if obj == nil {
		return nilValue
	}
	t := reflect.TypeOf(obj)
	cls := mrb.objectClass
	if mrb.classmap != nil {
		if c, ok := mrb.classmap[t]; ok && c != nil {
			cls = c
		} else {
			for kt, c := range mrb.classmap {
				if kt.Kind() == reflect.Interface && t.Implements(kt) && c != nil {
					cls = c
					break
				}
			}
		}
	}
	return mrb.DataWrapInterface(cls, obj).Value()
}

func (mrb *MrbState) allocObject(c *RClass) Value {
	if opStatEnabled {
		opStatPaths[pathAllocObj]++
	}
	if c.instTT == MrbTTObject {
		if c.tt == MrbTTClass {
			return mrb.newObject(c, int(c.ivHint))
		}
		return mrb.newObject(c, int(realClassOrSelf(c).ivHint))
	}
	// what kind of object a class makes is fixed once it exists: cache it
	if c.instTT == 0 {
		switch {
		case mrb.includes(c, mrb.exceptionClass):
			c.instTT = MrbTTException
		case mrb.includes(c, mrb.stringClass):
			c.instTT = MrbTTString
		case mrb.includes(c, mrb.arrayClass):
			c.instTT = MrbTTArray
		case mrb.includes(c, mrb.hashClass):
			c.instTT = MrbTTHash
		case mrb.includes(c, mrb.rangeClass):
			c.instTT = MrbTTRange
		default:
			for s := c.super; s != nil; s = s.super {
				if s.instTT != 0 {
					c.instTT = s.instTT
					break
				}
			}
			if c.instTT == 0 {
				c.instTT = MrbTTObject
			}
		}
	}
	switch c.instTT {
	case MrbTTException:
		e := &RException{}
		e.tt = MrbTTException
		e.setClass(c)
		return mrb.registerObj(&e.RBasic)
	case MrbTTString:
		s := &RString{}
		s.tt = MrbTTString
		s.setClass(c)
		return mrb.registerObj(&s.RBasic)
	case MrbTTArray:
		a := &RArray{}
		a.tt = MrbTTArray
		a.setClass(c)
		return mrb.registerObj(&a.RBasic)
	case MrbTTHash:
		h := newHash(mrb)
		h.setClass(c)
		return h.Value()
	case MrbTTFiber:
		f := &RFiber{}
		f.tt = MrbTTFiber
		f.setClass(c)
		return mrb.registerObj(&f.RBasic)
	case MrbTTCData:
		d := &RData{}
		d.tt = MrbTTCData
		d.setClass(c)
		return mrb.registerObj(&d.RBasic)
	case MrbTTRange:
		r := &RRange{}
		r.tt = MrbTTRange
		r.setClass(c)
		return mrb.registerObj(&r.RBasic)
	}
	return mrb.newObject(c, int(realClassOrSelf(c).ivHint))
}

// Objects with their instance variables inline: one allocation holds the
// object and room for n values, sized by the class's ivHint (as MRI's
// variable-width allocation embeds an object's ivars). vals points into
// the inline slots; an object that outgrows them moves its values to the
// heap on the next append.
type (
	robj2 struct {
		RObject
		slots [2]Value
	}
	robj4 struct {
		RObject
		slots [4]Value
	}
	robj8 struct {
		RObject
		slots [8]Value
	}
)

func (mrb *MrbState) allocFreeObj() *RObject {
	if n := len(mrb.freeObjs); n > 0 {
		o := mrb.freeObjs[n-1]
		mrb.freeObjs[n-1] = nil
		mrb.freeObjs = mrb.freeObjs[:n-1]
		return o
	}
	return &RObject{}
}

func (mrb *MrbState) allocFreeObj2() *robj2 {
	if n := len(mrb.freeObj2); n > 0 {
		o := mrb.freeObj2[n-1]
		mrb.freeObj2[n-1] = nil
		mrb.freeObj2 = mrb.freeObj2[:n-1]
		return o
	}
	return &robj2{}
}

func (mrb *MrbState) allocFreeObj4() *robj4 {
	if n := len(mrb.freeObj4); n > 0 {
		o := mrb.freeObj4[n-1]
		mrb.freeObj4[n-1] = nil
		mrb.freeObj4 = mrb.freeObj4[:n-1]
		return o
	}
	return &robj4{}
}

func (mrb *MrbState) allocFreeObj8() *robj8 {
	if n := len(mrb.freeObj8); n > 0 {
		o := mrb.freeObj8[n-1]
		mrb.freeObj8[n-1] = nil
		mrb.freeObj8 = mrb.freeObj8[:n-1]
		return o
	}
	return &robj8{}
}

func (mrb *MrbState) newObject(c *RClass, n int) Value {
	var o *RObject
	switch {
	case n == 0:
		o = mrb.allocFreeObj()
	case n <= 2:
		x := mrb.allocFreeObj2()
		x.ivs.vals = x.slots[:0:2]
		x.inlineCap = 2
		o = &x.RObject
	case n <= 4:
		x := mrb.allocFreeObj4()
		x.ivs.vals = x.slots[:0:4]
		x.inlineCap = 4
		o = &x.RObject
	case n <= 8:
		x := mrb.allocFreeObj8()
		x.ivs.vals = x.slots[:0:8]
		x.inlineCap = 8
		o = &x.RObject
	default:
		o = mrb.allocFreeObj()
		o.ivs.vals = make([]Value, 0, n)
	}
	o.tt = MrbTTObject
	o.setClass(c)
	return mrb.registerObj(&o.RBasic)
}

func realClassOrSelf(c *RClass) *RClass {
	if r := realClass(c); r != nil {
		return r
	}
	return c
}

// eql is Object#eql? for hash keys.
func (mrb *MrbState) eql(a, b Value) bool {
	if a.Identical(b) {
		return true
	}
	if a.Type() != b.Type() {
		return false
	}
	switch a.Type() {
	case MrbTTFalse, MrbTTTrue, MrbTTSymbol, MrbTTInteger:
		return false // a.Identical(b) was already false above
	case MrbTTString:
		return strEqual(a.str(), b.str())
	case MrbTTArray:
		if a.basic().classID == classIDOf(mrb.arrayClass) {
			equal, err := mrb.aryEql(a, b)
			if err != nil {
				mrb.RaiseError(err)
				return false
			}
			return equal
		}
	case MrbTTFloat:
		return a.Float() == b.Float()
	}
	equal, err := mrb.callEql(a, b)
	if err != nil {
		mrb.RaiseError(err)
		return false
	}
	return equal
}

// callEql performs Ruby equality, skipping the call frame only after lookup
// identifies a builtin we can call directly.
func (mrb *MrbState) callEql(a, b Value) (bool, error) {
	if a.Identical(b) {
		return true, nil
	}
	mid := mrb.sym.eqlP
	m, owner := mrb.FindMethod(mrb.ClassOf(a), mid)
	switch m.special {
	case methodIdentityEql:
		return false, nil
	case methodHashEql:
		return mrb.hashEql(a, b)
	case methodAryEql:
		return mrb.aryEql(a, b)
	}
	v, err := mrb.callFoundMethod(a, mid, m, owner, []Value{b}, nil)
	return v.Truthy(), err
}

// convertType calls method to convert v to type tt (mrb_convert_type).
func (mrb *MrbState) convertType(v Value, tt Type, tname, method string) (Value, error) {
	match := func(x Value) bool {
		t := x.Type()
		return t == tt || (tt == MrbTTInteger && t == MrbTTBigInt)
	}
	if match(v) {
		return v, nil
	}
	mid := mrb.Intern(method)
	var r Value
	var ok bool
	var err error
	if method == "to_proc" { // a block's: called without asking respond_to?
		if ok = mrb.RespondTo(v, mid); ok {
			r, err = mrb.FuncallArgv(v, mid, nil, nil)
		}
	} else {
		r, ok, err = mrb.CheckFuncall(v, mid)
	}
	if err != nil {
		return nilValue, err
	}
	if !ok {
		return nilValue, mrb.errorf(mrb.typeError, "no implicit conversion of %s into %s", mrb.typeNameForError(v), tname)
	}
	if !match(r) {
		cname := mrb.ClassName(mrb.ObjClass(v))
		return nilValue, mrb.errorf(mrb.typeError, "can't convert %s into %s (%s#%s gives %s)",
			cname, tname, cname, method, mrb.ClassName(mrb.ObjClass(r)))
	}
	return r, nil
}

// respondToMissing is respond_to_missing?(mid, true) for an object whose
// class defines one (rb_check_funcall's fallback: method_missing answers
// for it); false without calling anything otherwise.
func (mrb *MrbState) respondToMissing(v Value, mid MrbSym) bool {
	rtm := mrb.sym.respondToMissing
	m, owner := mrb.FindMethod(mrb.ClassOf(v), rtm)
	if !m.Defined() || m.special == methodRespondMissingFalse {
		return false
	}
	r, err := mrb.callFoundMethod(v, rtm, m, owner, []Value{SymbolValue(mid), trueValue}, nil)
	return err == nil && r.Truthy()
}

// CheckFuncall is v.mid(args...) if v has such a method (MRI's
// rb_check_funcall); ok is false, and nothing raised, when its own
// respond_to? says no or neither a method nor a method_missing of its own
// answers.
func (mrb *MrbState) CheckFuncall(v Value, mid MrbSym, args ...Value) (r Value, ok bool, err error) {
	cls := mrb.ClassOf(v)
	if cls.tt == MrbTTSClass && cls.mt == nil && cls.super != nil && cls.super.tt != MrbTTIClass {
		cls = cls.super // a singleton class without methods, as FindMethod
	}
	if cls.plainAnswer == cls.serial+1 {
		m, owner := mrb.FindMethod(cls, mid)
		if !m.Defined() {
			return nilValue, false, nil
		}
		r, err = mrb.callFoundMethod(v, mid, m, owner, args, nil)
		return r, true, err
	}
	saidYes := false
	respondTo := mrb.sym.respondTo
	plain := true
	if m, owner := mrb.FindMethod(cls, respondTo); m.Defined() && realOwner(owner) != mrb.kernelModule {
		ask := []Value{SymbolValue(mid), trueValue}
		if methodArity(mrb, m) == 1 {
			ask = ask[:1]
		}
		if r, err = mrb.callFoundMethod(v, respondTo, m, owner, ask, nil); err != nil || !r.Truthy() {
			return nilValue, false, err
		}
		saidYes, plain = true, false
	}
	if m, owner := mrb.FindMethod(cls, mid); m.Defined() {
		r, err = mrb.callFoundMethod(v, mid, m, owner, args, nil)
		return r, true, err
	}
	rtm := mrb.sym.respondToMissing
	if m, owner := mrb.FindMethod(cls, rtm); m.Defined() && m.special != methodRespondMissingFalse {
		if r, err = mrb.callFoundMethod(v, rtm, m, owner, []Value{SymbolValue(mid), trueValue}, nil); err != nil || !r.Truthy() {
			return nilValue, false, err
		}
		saidYes, plain = true, false
	}
	if m, owner := mrb.FindMethod(cls, mrb.sym.methodMissing); !m.Defined() || !m.rubyCode() && realOwner(owner) == mrb.basicObjectClass {
		if plain {
			cls.plainAnswer = cls.serial + 1
		}
		return nilValue, false, nil
	}
	r, err = mrb.FuncallArgv(v, mid, args, nil)
	if err != nil && !saidYes && mrb.ObjIsKindOf(objValue(mrb.errExc(err)), mrb.noMethodError) {
		return nilValue, false, nil // only method_missing could tell: a no
	}
	return r, true, err
}

// respondsTo is MRI's rb_respond_to: a respond_to? or respond_to_missing? of
// v's own is asked.
func (mrb *MrbState) respondsTo(v Value, mid MrbSym) (bool, error) {
	cls := mrb.ClassOf(v)
	respondTo := mrb.Intern("respond_to?")
	m, owner := mrb.FindMethod(cls, respondTo)
	if m.Defined() && realOwner(owner) != mrb.kernelModule {
		r, err := mrb.callFoundMethod(v, respondTo, m, owner, []Value{SymbolValue(mid)}, nil)
		return err == nil && r.Truthy(), err
	}
	if m, _ := mrb.FindMethod(cls, mid); m.Defined() {
		return m.special != methodNotImplement && m.Vis == VisPublic, nil
	}
	m, owner = mrb.FindMethod(cls, mrb.sym.respondToMissing)
	if !m.Defined() || m.special == methodRespondMissingFalse {
		return false, nil
	}
	r, err := mrb.callFoundMethod(v, mrb.sym.respondToMissing, m, owner, []Value{SymbolValue(mid), falseValue}, nil)
	return err == nil && r.Truthy(), err
}

// eqOther is String#==, Array#== and Hash#== with an o of another kind: one
// that responds to conversion decides, through its own ==, as MRI asks it (a
// delegator, an ActiveRecord relation, a Mime::Type).
func (mrb *MrbState) eqOther(self, o Value, conversion string) Value {
	if o.IsNil() {
		return falseValue
	}
	switch o.Type() {
	case MrbTTFalse, MrbTTTrue, MrbTTSymbol, MrbTTInteger, MrbTTFloat, MrbTTString, MrbTTArray, MrbTTHash:
		return falseValue
	}
	ok, err := mrb.respondsTo(o, mrb.Intern(conversion))
	if err == nil && ok {
		var v Value
		if v, err = mrb.FuncallArgv(o, mrb.sym.eq, []Value{self}, nil); err == nil {
			return BoolValue(v.Truthy())
		}
	}
	if err != nil {
		return mrb.RaiseError(err)
	}
	return falseValue
}

// tryConvert is Array.try_convert / String.try_convert / Hash.try_convert
// (rb_check_convert_type): v itself, v.method's result, or nil when v does
// not respond to method or it returns nil.
func (mrb *MrbState) tryConvert(v Value, tt Type, tname, method string) Value {
	if v.Type() == tt {
		return v
	}
	r, ok, err := mrb.CheckFuncall(v, mrb.Intern(method))
	if err != nil {
		return mrb.RaiseError(err)
	}
	if !ok || r.IsNil() || r.Type() == tt {
		return r
	}
	return mrb.Raisef(mrb.typeError, "can't convert %s into %s (%s#%s gives %s)", mrb.typeNameForError(v), tname, mrb.typeNameForError(v), method, mrb.typeNameForError(r))
}

func (mrb *MrbState) typeNameForError(v Value) string {
	switch {
	case v.IsNil():
		return "nil"
	case v.IsTrue():
		return "true"
	case v.IsFalse():
		return "false"
	}
	return mrb.ClassName(mrb.ObjClass(v))
}

// objAsString is the to_s of string interpolation (mrb_obj_as_string).
func (mrb *MrbState) objAsString(v Value) ([]byte, error) {
	b, _, err := mrb.objAsStringEnc(v)
	return b, err
}

// objAsStringEnc is objAsString and the String's encoding flags.
func (mrb *MrbState) objAsStringEnc(v Value) (b []byte, enc uint32, err error) {
	if v.Type() == MrbTTString {
		return v.str().b, v.str().flags & strEncodingMask, nil
	}
	mid := mrb.sym.toS
	method, owner := mrb.FindMethod(mrb.ClassOf(v), mid)
	if v.IsSym() && method.special == methodSymName && mrb.exc == nil {
		return mrb.fstring(mrb.Name(v.Sym())).str().b, 0, nil
	}
	r, err := mrb.callFoundMethod(v, mid, method, owner, nil, nil)
	if err != nil {
		return nil, 0, err
	}
	if r.Type() == MrbTTString {
		return r.str().b, r.str().flags & strEncodingMask, nil
	}
	return []byte(mrb.anyToS(v)), 0, nil
}

// ToS returns v.to_s as a Go string.
func (mrb *MrbState) ToS(v Value) (string, error) {
	b, err := mrb.objAsString(v)
	return string(b), err
}

// Inspect returns v.inspect as a Go string.
func (mrb *MrbState) Inspect(v Value) (string, error) {
	r, err := mrb.Funcall(v, "inspect")
	if err != nil {
		return "", err
	}
	if r.Type() == MrbTTString {
		return r.String(), nil
	}
	return mrb.anyToS(v), nil
}

// inspectString is Inspect for messages: errors become the default form.
func (mrb *MrbState) inspectString(v Value) string {
	if v.IsUndef() {
		return "undef"
	}
	if s, err := mrb.Inspect(v); err == nil {
		return s
	}
	return mrb.anyToS(v)
}

// anyToS is Kernel#to_s's default "#<Foo>" (mrb_any_to_s).
func (mrb *MrbState) anyToS(v Value) string {
	c := mrb.ObjClass(v)
	if v.Immediate() {
		return "#<" + mrb.ClassName(c) + ">"
	}
	return "#<" + mrb.ClassName(c) + ":0x" + hexPtr(v.Ptr()) + ">"
}
