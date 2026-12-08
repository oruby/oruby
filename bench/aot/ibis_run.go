//go:build ignore

// Runs a compiled .mrb on the pure (Ibis) interpreter: CGO_ENABLED=0 go build -tags oruby_pure -o ibis-run bench/aot/ibis_run.go (compare.rb does this)
package main

import (
	"fmt"
	"os"

	_ "github.com/oruby/oruby/gem/stdlib" // the Go gems an Ibis app has, as the AOT build does
	"github.com/oruby/oruby/pure"
)

func main() {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.LoadIrepFile(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
