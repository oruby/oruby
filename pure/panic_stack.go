package pure

import (
	"fmt"
	"os"
	"runtime/debug"
	"time"
)

// ORUBY_CRASH_LOG=path appends the report of a crash that ends the process
// (an unrecovered panic, a Go fatal error such as running out of memory)
// to path as well as stderr. Unless GOTRACEBACK is set, the report then
// has the stacks of all goroutines (every worker's), not only the failing
// one's.
func init() {
	path := os.Getenv("ORUBY_CRASH_LOG")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "oruby: ORUBY_CRASH_LOG: %v\n", err)
		return
	}
	defer f.Close() // SetCrashOutput keeps its own descriptor
	// the report has no time or process: this line says which run it ends
	fmt.Fprintf(f, "oruby: pid %d started %s\n", os.Getpid(), time.Now().Format(time.RFC3339))
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		fmt.Fprintf(os.Stderr, "oruby: ORUBY_CRASH_LOG: %v\n", err)
		return
	}
	if os.Getenv("GOTRACEBACK") == "" {
		debug.SetTraceback("all")
	}
}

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
