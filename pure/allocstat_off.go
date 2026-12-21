//go:build !pure_allocstat

package pure

const allocStatEnabled = false

func (mrb *MrbState) allocStatNote(Type) {}

func (mrb *MrbState) defineAllocStat(*RClass) {}
