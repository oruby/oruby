//go:build !oruby_pure

package file

import (
	"time"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

// evalFileHelper loads one of ruby.go's sources, as bytecode when gem/rb's
// precompiled.orb has it
func evalFileHelper(mrb *rt.MrbState, name string, code string) error {
	return rb.LoadRubyE(mrb, "<internal:"+name+">", []byte(code))
}

func waitFlock(mrb *rt.MrbState, d time.Duration) error {
	_, err := mrb.ThreadWait(nil, d, false)
	return err
}

// atExit adds to Kernel#at_exit's list.
func atExit(mrb *rt.MrbState, handler rt.RProc) {
	list := mrb.GetGV("$__at_exit_list__")
	if list.IsNil() {
		l := mrb.AryNew()
		mrb.SetGV("$__at_exit_list__", l.Value())
		list = l.Value()
	}
	_, _ = rt.Funcall(mrb, list, "push", handler.Value())
}
