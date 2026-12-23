//go:build !pure_allocstat

package pure

const allocStatEnabled = false

func (mrb *MrbState) allocStatNote(Type) {}

func (mrb *MrbState) defineAllocStat(*RClass) {}

func (mrb *MrbState) aryStatNote(int) {}

// aryStatTag names the next Array's purpose for pure_allocstat (unused here).
var aryStatTag string
