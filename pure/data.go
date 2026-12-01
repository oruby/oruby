// RData: Go values wrapped as Ruby objects.
// Port of: include/mruby/data.h, src/etc.c

package pure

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
	d.tt, d.c = MrbTTCData, c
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
