//go:build oruby_pure

package process

import (
	"os"
	"testing"

	"github.com/oruby/oruby/pure"
)

func TestProcessPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("process"); err != nil {
		t.Fatalf("require process failed: %v", err)
	}

	proc, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("Process"))
	if err != nil {
		t.Fatalf("ConstGet Process failed: %v", err)
	}
	pidVal := mrb.Call(proc, "pid")
	if got, want := pidVal.Int(), int64(os.Getpid()); got != want {
		t.Fatalf("Process.pid = %d, want %d", got, want)
	}

	mono, err := mrb.ConstGet(proc.Class(), mrb.Intern("CLOCK_MONOTONIC"))
	if err != nil {
		t.Fatalf("ConstGet CLOCK_MONOTONIC failed: %v", err)
	}
	t1 := mrb.Call(proc, "clock_gettime", mono, pure.SymbolValue(mrb.Intern("nanosecond")))
	if !t1.IsInt() || t1.Int() < 0 {
		t.Fatalf("unexpected clock_gettime result: %v", t1)
	}

	tms := mrb.Call(proc, "times")
	ut := mrb.Call(tms, "utime")
	if !ut.IsFloat() {
		t.Fatalf("Process.times.utime should be Float, got %v", ut)
	}
}
