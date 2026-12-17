// Command oruby-evalc is the eval compiler of the pure runtime and nothing
// else: it serves `orubyc --eval-server`'s protocol (internal/evalserver) on
// stdin/stdout. It links only the root package and libmruby, not the Go gems,
// so a deployed pure program can ship it (ORUBY_EVAL_COMPILER) at about a
// fifth of orubyc's size.
package main

import (
	"fmt"
	"os"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/internal/evalserver"
)

func main() {
	if len(os.Args) > 2 || len(os.Args) == 2 && os.Args[1] != "--eval-server" && os.Args[1] != "eval-server" {
		fmt.Fprintln(os.Stderr, "usage: oruby-evalc [--eval-server]  (compiles eval strings for the pure runtime over stdin/stdout)")
		os.Exit(2)
	}
	mrb := oruby.MrbOpen()
	if mrb == nil {
		fmt.Fprintln(os.Stderr, "oruby-evalc: cannot open mrb_state")
		os.Exit(1)
	}
	code := evalserver.Serve(mrb, os.Stdin, os.Stdout)
	mrb.Close()
	os.Exit(code)
}
