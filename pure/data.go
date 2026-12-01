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
