//go:build oruby_pure && !windows

package signal_test

import (
	"os"
	"path/filepath"

	_ "github.com/oruby/oruby/gem/process"
	"github.com/oruby/oruby/pure"
)

func runRuby(name, src string) {
	dir := ".."
	if _, err := os.Stat("testdata"); err != nil {
		dir = filepath.Join("..", "..")
	}
	sub := pure.NewSubprocessEvalCompiler(filepath.Join(dir, "..", "bin", "orubyc"))
	mrb := pure.Open()
	mrb.SetEvalCompiler(sub)
	mrb.SignalDefaults()
	_, err := mrb.EvalString(src, name, 1, mrb.TopSelf(), nil)
	code, done := mrb.ReportException(name, err)
	if !done {
		code = mrb.FinishProgram(name)
	}
	_, _ = mrb.Funcall(mrb.GVGet(mrb.Intern("$stdout")), "flush")
	_ = sub.Close()
	pure.ExitProcess(code)
}
