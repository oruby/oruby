package file

import (
	"os"

	rt "github.com/oruby/oruby/rt"
)

func raiseDirErrno(mrb *rt.MrbState, err error, op string) rt.MrbValue {
	return mrb.SysFail(err)
}

func dirChroot(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.NotImplemented(mrb, self)
}

func dirSysRmdir(path string) error {
	return os.Remove(path)
}

func dirFileno(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.NotImplemented(mrb, self)
}

func dirForFd(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.NotImplemented(mrb, self)
}

func dirSFchdir(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.NotImplemented(mrb, self)
}

func dirChdirInst(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.NotImplemented(mrb, self)
}
