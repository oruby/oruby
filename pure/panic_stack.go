package pure

import (
	"fmt"
	"os"
	"runtime/debug"
)

// panicStackOn: ORUBY_PANIC_STACK=1 prints the Go stack of a Go panic that
// becomes a Ruby RuntimeError ("Go panic: ..."), which otherwise keeps only
// the Ruby backtrace
var panicStackOn = os.Getenv("ORUBY_PANIC_STACK") != ""

func panicStack(r any) {
	if panicStackOn {
		fmt.Fprintf(os.Stderr, "oruby: Go panic: %v\n%s\n", r, debug.Stack())
	}
}

// goPanicExc is the RuntimeError for a recovered Go panic r
func (mrb *MrbState) goPanicExc(r any) Value {
	panicStack(r)
	return mrb.newExc(mrb.runtimeError, "Go panic: "+toString(r))
}
