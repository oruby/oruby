// RData: Go values wrapped as Ruby objects.
// Port of: include/mruby/data.h, src/etc.c

package pure

import (
	"slices"
	"strings"
	"unsafe"
)

// DataType describes RData contents (mrb_data_type): a name and an
// optional finalizer.
type DataType struct {
	Name string
	Free func(mrb *MrbState, data any)
}

// RData wraps a Go value as a Ruby object (struct RData).
type RData struct {
	RBasic
	Data any
	Type *DataType
}

func (d *RData) Value() Value { return objValue(&d.RBasic) }

// StateCloser may be implemented by RData.Data values that hold something
// Go's collector does not free: a database handle with its goroutine and
// files. Close calls it for the live ones, as MRI frees them at exit. No
// Ruby code runs then, and the value must not touch the state.
type StateCloser interface {
	StateClosed()
}

// closeData tells the live Data values that the state closes, and drops
// them: one that holds a RubyError (a Thread that failed) would keep the
// state's own tables in use, which closeHeap frees with the last error.
func (mrb *MrbState) closeData() {
	for _, b := range mrb.objs {
		if b != nil && b.tt == MrbTTCData {
			d := (*RData)(unsafe.Pointer(b))
			if c, ok := d.Data.(StateCloser); ok {
				c.StateClosed()
			}
			d.Data = nil
		}
	}
}

// MrbSetInstanceTT sets the instance type tag of class c (MRB_SET_INSTANCE_TT).
func MrbSetInstanceTT(c *RClass, tt Type) { c.instTT = tt }

// DataWrapInterface wraps a Go value in a new RData instance of class c.
func (mrb *MrbState) DataWrapInterface(c *RClass, data any) *RData {
	d := &RData{Data: data}
	d.tt = MrbTTCData
	d.setClass(c)
	mrb.registerObj(&d.RBasic)
	return d
}

// DataSetInterface attaches a Go value to an RData object.
func (mrb *MrbState) DataSetInterface(v Value, data interface{}) {
	if v.Type() == MrbTTCData {
		v.data().Data = data
	}
}

// DataGetInterface returns the Go value attached to an RData object.
func (mrb *MrbState) DataGetInterface(v Value) interface{} {
	if v.Type() != MrbTTCData {
		return nil
	}
	return v.data().Data
}

// Data returns the Go value stored in v (or nil if v is not CData).
func (mrb *MrbState) Data(v Value) any {
	return mrb.DataGetInterface(v)
}

func (mrb *MrbState) initDataClass() {
	dataClass := mrb.DefineClass("Data", mrb.objectClass)
	membersSym := mrb.Intern("__data_members__")

	dataClass.DefineClassMethodV("define", func(mrb *MrbState, self Value) Value {
		names := mrb.GetArgs()
		members := make([]Value, 0, len(names))
		fields := make(map[MrbSym]bool, len(names))
		for _, name := range names {
			if !name.IsSym() && !name.IsString() {
				return mrb.Raise(mrb.typeError, "Data member name must be a Symbol or String")
			}
			sym := mrb.symArg(name)
			if strings.HasSuffix(mrb.Name(sym), "=") {
				return mrb.Raisef(mrb.argumentError, "invalid data member: %s", mrb.Name(sym))
			}
			if fields[sym] {
				return mrb.Raisef(mrb.argumentError, "duplicate member: %s", mrb.Name(sym))
			}
			fields[sym] = true
			members = append(members, SymbolValue(sym))
		}
		sub := mrb.newClass(self.class())
		mrb.ConstSet(sub, membersSym, mrb.AryNewFromValues(members...))

		newData := func(mrb *MrbState, self Value) Value {
			positional := mrb.positionalArgs()
			keywords := mrb.GetArgsKw()
			if len(positional) > len(members) || len(positional) > 0 && !keywords.IsNil() && keywords.hash().size() > 0 {
				return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 0..%d)", len(positional), len(members))
			}
			if len(positional) != 0 {
				keywords = mrb.HashNew()
				for i, value := range positional {
					mrb.HashSet(keywords, members[i], value)
				}
			}
			obj := mrb.allocObject(self.class())
			var block *RProc
			if v := mrb.GetArgsBlock(); v.Type() == MrbTTProc {
				block = v.proc()
			}
			if _, err := mrb.FuncallArgvKw(obj, mrb.sym.initialize, nil, keywords, block); err != nil {
				return mrb.RaiseError(err)
			}
			return obj
		}
		sub.DefineClassMethodV("new", newData, ArgsAny())
		sub.DefineClassMethodV("[]", newData, ArgsAny())
		memberNames := func(mrb *MrbState, _ Value) Value { return mrb.AryNewFromValues(members...) }
		sub.DefineClassMethodV("members", memberNames, ArgsNone())
		sub.DefineMethodV("members", memberNames, ArgsNone())
		for _, name := range members {
			sym := mrb.symArg(name)
			sub.DefineMethodV(mrb.Name(sym), func(mrb *MrbState, self Value) Value {
				return mrb.IVGet(self, sym)
			}, ArgsNone())
		}
		sub.DefineMethodV("to_h", func(mrb *MrbState, self Value) Value {
			hash := mrb.HashNew()
			for _, member := range members {
				mrb.HashSet(hash, member, mrb.IVGet(self, mrb.symArg(member)))
			}
			return hash
		}, ArgsNone())
		if self != dataClass.Value() {
			if _, err := mrb.Funcall(self, "inherited", sub.Value()); err != nil {
				return mrb.RaiseError(err)
			}
		}
		if blk := mrb.GetArgsBlock(); !blk.IsNil() {
			if _, err := mrb.CallProcUnder(blk.proc(), sub.Value(), sub, []Value{sub.Value()}); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return sub.Value()
	}, ArgsAny())

	dataClass.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		list, err := mrb.ConstGet(mrb.ObjClass(self), membersSym)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if len(mrb.positionalArgs()) != 0 {
			return mrb.Raise(mrb.argumentError, "Data#initialize takes keyword arguments")
		}
		members := RArraySlice(list)
		values := make(map[MrbSym]Value, len(members))
		var unknown, missing []Value
		kw := mrb.GetArgsKw()
		if !kw.IsNil() {
			for _, entry := range RHashEntries(kw) {
				if !entry[0].IsSym() && !entry[0].IsString() {
					return mrb.Raise(mrb.typeError, "Data keyword must be a Symbol or String")
				}
				sym := mrb.symArg(entry[0])
				if !slices.Contains(members, SymbolValue(sym)) {
					unknown = append(unknown, SymbolValue(sym))
					continue
				}
				values[sym] = entry[1]
			}
		}
		for _, member := range members {
			if _, ok := values[mrb.symArg(member)]; !ok {
				missing = append(missing, member)
			}
		}
		if len(missing) > 0 {
			return mrb.RaiseObj(mrb.keywordsExc("missing", missing))
		}
		if len(unknown) > 0 {
			return mrb.RaiseObj(mrb.keywordsExc("unknown", unknown))
		}
		for _, member := range members {
			sym := mrb.symArg(member)
			if err := mrb.IVSet(self, sym, values[sym]); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return mrb.ObjFreeze(self)
	}, ArgsAny())

	// the members of a Data instance's class and their values
	memberValues := func(mrb *MrbState, self Value) ([]Value, []Value, error) {
		list, err := mrb.ConstGet(mrb.ObjClass(self), membersSym)
		if err != nil {
			return nil, nil, err
		}
		members := RArraySlice(list)
		values := make([]Value, len(members))
		for i, m := range members {
			values[i] = mrb.IVGet(self, mrb.symArg(m))
		}
		return members, values, nil
	}
	// == and eql?: the same class and members equal by op
	equalBy := func(op string, tag byte) MrbFuncV {
		return func(mrb *MrbState, self Value) Value {
			other := mrb.GetArgsFirst()
			if other == self {
				return trueValue
			}
			if mrb.ObjClass(other) != mrb.ObjClass(self) {
				return falseValue
			}
			if mrb.pairEnter(tag, self, other) {
				return trueValue
			}
			defer mrb.pairLeave()
			_, a, err := memberValues(mrb, self)
			if err != nil {
				return mrb.RaiseError(err)
			}
			_, b, err := memberValues(mrb, other)
			if err != nil {
				return mrb.RaiseError(err)
			}
			for i := range a {
				r, err := mrb.Funcall(a[i], op, b[i])
				if err != nil {
					return mrb.RaiseError(err)
				}
				if !r.Truthy() {
					return falseValue
				}
			}
			return trueValue
		}
	}
	dataClass.DefineMethodV("==", equalBy("==", '='), ArgsReq(1))
	dataClass.DefineMethodV("eql?", equalBy("eql?", 'e'), ArgsReq(1))
	dataClass.DefineMethodV("hash", func(mrb *MrbState, self Value) Value {
		_, values, err := memberValues(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		entered, outer := mrb.c.hashEnter(self.basic())
		if !entered {
			return IntValue(0)
		}
		defer mrb.c.hashLeave(outer)
		h, err := mrb.elemsHashUint64(append([]Value{mrb.ObjClass(self).Value()}, values...))
		if err != nil {
			return mrb.RaiseError(err)
		}
		if mrb.c.hashCycle {
			return IntValue(0)
		}
		return IntValue(int64(h))
	}, ArgsNone())
	inspect := func(mrb *MrbState, self Value) Value {
		members, values, err := memberValues(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		name := mrb.ClassName(mrb.ObjClass(self))
		if !mrb.inspectPush(self.basic()) {
			return mrb.StrNew("#<data " + name + ":...>")
		}
		defer mrb.inspectPop()
		var b strings.Builder
		b.WriteString("#<data")
		if name != "" && !strings.HasPrefix(name, "#<") {
			b.WriteByte(' ')
			b.WriteString(name)
		}
		for i, m := range members {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteByte(' ')
			s, err := mrb.Inspect(values[i])
			if err != nil {
				return mrb.RaiseError(err)
			}
			b.WriteString(mrb.Name(mrb.symArg(m)))
			b.WriteByte('=')
			b.WriteString(s)
		}
		b.WriteByte('>')
		return mrb.StrNew(b.String())
	}
	// a copy is frozen too (rb_struct_init_copy)
	dataClass.DefineMethodV("initialize_copy", func(mrb *MrbState, self Value) Value {
		return self.Freeze()
	}, ArgsReq(1))
	dataClass.DefineMethodV("inspect", inspect, ArgsNone())
	dataClass.DefineMethodV("to_s", inspect, ArgsNone())
	// with(**changes): a copy with some members replaced
	dataClass.DefineMethodV("with", func(mrb *MrbState, self Value) Value {
		if n := len(mrb.positionalArgs()); n > 0 {
			return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 0)", n)
		}
		kw := mrb.GetArgsKw()
		if kw.IsNil() || kw.hash().size() == 0 {
			return self
		}
		members, values, err := memberValues(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		h := mrb.HashNew()
		for i, m := range members {
			mrb.HashSet(h, m, values[i])
		}
		for _, e := range RHashEntries(kw) {
			mrb.HashSet(h, e[0], e[1])
		}
		v, err := mrb.FuncallArgvKw(mrb.ObjClass(self).Value(), mrb.Intern("new"), nil, h, nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsAny())
	dataClass.DefineMethodV("deconstruct", func(mrb *MrbState, self Value) Value {
		_, values, err := memberValues(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.AryNewFromValues(values...)
	}, ArgsNone())
	// deconstruct_keys(keys): the requested members, up to the first that
	// is not one (all of them for nil)
	dataClass.DefineMethodV("deconstruct_keys", func(mrb *MrbState, self Value) Value {
		keys := mrb.GetArgsFirst()
		members, values, err := memberValues(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		h := mrb.HashNew()
		if keys.IsNil() {
			for i, m := range members {
				mrb.HashSet(h, m, values[i])
			}
			return h
		}
		if keys.Type() != MrbTTArray {
			return mrb.Raisef(mrb.typeError, "wrong argument type %s (expected Array or nil)", mrb.ClassName(mrb.ObjClass(keys)))
		}
		want := RArraySlice(keys)
		if len(want) > len(members) {
			return h
		}
		for _, k := range want {
			i := slices.Index(members, k)
			if i < 0 {
				break
			}
			mrb.HashSet(h, k, values[i])
		}
		return h
	}, ArgsReq(1))
}
