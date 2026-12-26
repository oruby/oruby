//go:build oruby_pure

// purerun runs a Ruby file on the pure runtime, for comparing it with Ruby:
//
//	CGO_ENABLED=0 go build -tags oruby_pure -o purerun ./tools/purerun
//	purerun bin/orubyc file.rb
//
// The first argument is the orubyc that compiles the file.
package main

import (
	"fmt"
	"os"

	// the gems orubyc puts in every app (cmd/orubyc/binary.go)
	_ "github.com/oruby/oruby/gem/base64"
	_ "github.com/oruby/oruby/gem/bigdecimal"
	_ "github.com/oruby/oruby/gem/date"
	_ "github.com/oruby/oruby/gem/digest"
	_ "github.com/oruby/oruby/gem/env"
	_ "github.com/oruby/oruby/gem/erubi"
	_ "github.com/oruby/oruby/gem/http"
	_ "github.com/oruby/oruby/gem/io"
	_ "github.com/oruby/oruby/gem/io/file"
	_ "github.com/oruby/oruby/gem/json"
	_ "github.com/oruby/oruby/gem/marshal"
	_ "github.com/oruby/oruby/gem/nethttp"
	_ "github.com/oruby/oruby/gem/process"
	_ "github.com/oruby/oruby/gem/racc"
	_ "github.com/oruby/oruby/gem/rack"
	_ "github.com/oruby/oruby/gem/regexp"
	_ "github.com/oruby/oruby/gem/regexp/full"
	_ "github.com/oruby/oruby/gem/signal"
	_ "github.com/oruby/oruby/gem/socket"
	_ "github.com/oruby/oruby/gem/stdlib"
	_ "github.com/oruby/oruby/gem/strscan"
	_ "github.com/oruby/oruby/gem/time"
	_ "github.com/oruby/oruby/gem/uri"
	_ "github.com/oruby/oruby/gem/yaml"
	_ "github.com/oruby/oruby/gem/zlibgo"

	"github.com/oruby/oruby/pure"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: purerun ORUBYC FILE")
		os.Exit(2)
	}
	os.Exit(run(os.Args[1], os.Args[2]))
}

func run(compiler, file string) int {
	src, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	mrb.SetGV("$0", mrb.StrNew(file))
	if _, err := mrb.EvalString(string(src), file, 1, mrb.TopSelf(), mrb.ObjectClass()); err != nil {
		code, _ := mrb.ReportException(file, err)
		return code
	}
	return mrb.FinishProgram(file)
}
