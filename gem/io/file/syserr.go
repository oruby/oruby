package file

import (
	"errors"
	"syscall"

	rt "github.com/oruby/oruby/rt"
)

// sysFailIn raises err as MRI's rb_syserr_fail_path_in does: the Errno
// class of its errno, "<strerror> @ <fn> - <detail>". An error without an
// errno raises as SysFail does.
func sysFailIn(mrb *rt.MrbState, err error, fn, detail string) rt.MrbValue {
	var en syscall.Errno
	if !errors.As(err, &en) {
		return mrb.SysFail(err)
	}
	exc, nerr := rt.ObjNew(mrb, mrb.ESystemCallError(), nil, rt.RubyErrno(en))
	if nerr != nil {
		return mrb.SysFail(err)
	}
	msg, merr := rt.Funcall(mrb, exc, "message")
	if merr != nil || mrb.SetExcMessage(exc, mrb.StrNew(mrb.String(msg)+" @ "+fn+" - "+detail)) != nil {
		return mrb.SysFail(err)
	}
	return mrb.RaiseObj(exc)
}
