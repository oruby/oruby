//go:build !oruby_pure && !windows

package signal_test

import (
	"os"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/signal"
)

func runRuby(name, src string) {
	mrb, err := oruby.New()
	if err != nil {
		panic(err)
	}
	if err := signal.InstallDefaults(mrb); err != nil {
		panic(err)
	}
	mrb.SetGV("$__src", mrb.StrNew(src))
	mrb.SetGV("$__name", mrb.StrNew(name))
	_, err = mrb.Eval("eval($__src, TOPLEVEL_BINDING, $__name, 1)")
	code, done := mrb.ReportException(name, err)
	if !done {
		code = mrb.FinishProgram(name)
	}
	_, _ = mrb.Eval("$stdout.flush")
	os.Exit(code)
}
