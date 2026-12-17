// RData: Go values wrapped as Ruby objects.
// Port of: include/mruby/data.h, src/etc.c

package pure

import (
	"slices"
	"strings"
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
			if strings.HasSuffix(mrb.Name(sym), "=") || fields[sym] {
				return mrb.Raisef(mrb.argumentError, "invalid or duplicate member: %s", mrb.Name(sym))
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
		kw := mrb.GetArgsKw()
		if !kw.IsNil() {
			for _, entry := range RHashEntries(kw) {
				if !entry[0].IsSym() && !entry[0].IsString() {
					return mrb.Raise(mrb.typeError, "Data keyword must be a Symbol or String")
				}
				sym := mrb.symArg(entry[0])
				if !slices.Contains(members, SymbolValue(sym)) {
					return mrb.Raisef(mrb.argumentError, "unknown keyword: :%s", mrb.Name(sym))
				}
				values[sym] = entry[1]
			}
		}
		for _, member := range members {
			sym := mrb.symArg(member)
			v, ok := values[sym]
			if !ok {
				return mrb.Raisef(mrb.argumentError, "missing keyword: :%s", mrb.Name(sym))
			}
			if err := mrb.IVSet(self, sym, v); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return mrb.ObjFreeze(self)
	}, ArgsAny())
}
