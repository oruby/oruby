//go:build !oruby_pure

package oruby

func (mrb *MrbState) VmExec(proc *RProc, pc MrbCode) Value {
	// mrb_assert(MRB_PROC_CFUNC_P(proc))
	return Nil
}
