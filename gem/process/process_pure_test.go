//go:build oruby_pure

package process

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/oruby/oruby/pure"
)

// unixOnly skips a test of sh, sleep and process groups on Windows, which has
// TestWindowsPure.
func unixOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Unix commands")
	}
}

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

// TestSystemPure: Kernel#system and #` as MRI 4.1 runs them (its output):
// shell or direct exec, env, exception:, out:/err:, $?.
func TestSystemPure(t *testing.T) {
	unixOnly(t)
	compiler, _ := filepath.Abs("../../bin/orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	if _, err := mrb.Require("process"); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.EvalString("r = [system(\"true\"), $?.exitstatus, system(\"false\"), $?.exitstatus, system(\"zz_nope_cmd\"), $?.exitstatus,\n system(\"exit 3\"), $?.exitstatus, `echo hi`, $?.success?, system({\"ZZ\"=>\"v\"}, \"test \\\"$ZZ\\\" = v\"),\n system(\"ls\", \"/nonexistent_zz\", err: \"/dev/null\"), (system(\"zz_nope\", exception: true) rescue [$!.class, $!.message]),\n (system(\"false\", exception: true) rescue [$!.class, $!.message]), `cd /tmp && pwd`.chomp.end_with?(\"tmp\"),\n system(\"printf x\", out: \"/dev/null\"), (`zz_nope_cmd2` rescue $!.class), system(\"sh\", \"-c\", \"exit 4\"), $?.exitstatus]\nr.inspect\n", "system_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if want := "[true, 0, false, 1, nil, 127, false, 3, \"hi\\n\", true, true, false, [Errno::ENOENT, \"No such file or directory - zz_nope\"], [RuntimeError, \"Command failed with exit 1: false\"], true, true, Errno::ENOENT, false, 4]"; err != nil || v.String() != want {
		t.Fatalf("got %v, %v\nwant %s", v.String(), err, want)
	}
}

// TestSpawnPure checks spawn, Process.wait/wait2/waitpid/waitpid2 and
// last_status against MRI 4.1's output for the same script.
func TestSpawnPure(t *testing.T) {
	unixOnly(t)
	compiler, _ := filepath.Abs("../../bin/orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	if _, err := mrb.Require("process"); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.EvalString("$out = []\ndef p(*a) = $out.concat(a)\npid = spawn(\"/bin/sh\", \"-c\", \"exit 3\")\np Process.wait(pid) == pid, $?.exitstatus, Process.last_status.pid == pid\npid = Process.spawn({ \"SPAWN_X\" => \"v\" }, \"printf %s $SPAWN_X > /dev/null; exit 2\")\nw, st = Process.wait2(pid)\np w == pid, st.exitstatus, st.class\npid = spawn(\"/bin/sh\", \"-c\", \"sleep 1\")\np Process.waitpid(pid, Process::WNOHANG), Process.waitpid2(pid)[1].success?\np((Process.wait rescue [$!.class, $!.message]))\np((spawn(\"nonexistent-cmd-x\") rescue [$!.class, $!.message]))\np((spawn(\"true\", chdir: \"/nonexistent-spawn\") rescue [$!.class, $!.message]))\np Process::WNOHANG, Process::WUNTRACED\n$out.inspect\n", "spawn_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if want := "[true, 3, true, true, 2, Process::Status, nil, true, [Errno::ECHILD, \"No child processes\"], [Errno::ENOENT, \"No such file or directory - nonexistent-cmd-x\"], [Errno::ENOENT, \"No such file or directory - /nonexistent-spawn\"], 1, 2]"; err != nil || v.String() != want {
		t.Fatalf("got %v, %v\nwant %s", v.String(), err, want)
	}
}

// Process.kill takes signal names ("TERM", :TERM, "SIGTERM"), "-NAME" or a
// negative number for the process group, and raises Errno::ESRCH; spawn's
// pgroup: makes the child its group's leader (Ferrum stops Chrome so).
func TestKillSignalNamesPure(t *testing.T) {
	unixOnly(t)
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	if _, err := mrb.Require("process"); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.EvalString(`
pid = Process.spawn("sleep", "30", pgroup: true)
out = [Process.getpgid(pid) == pid, Process.kill(0, -pid), Process.kill("-TERM", pid)]
Process.wait(pid)
out << $?.termsig
pid = Process.spawn("sleep", "30")
out << Process.kill(:SIGKILL, pid)
Process.wait(pid)
out << $?.termsig
out << (begin; Process.kill("FOO", pid); rescue ArgumentError => e; e.message; end)
out << (begin; Process.kill(:TERM, pid); rescue SystemCallError => e; e.class; end)
out.inspect
`, "kill_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != `[true, 1, 1, 15, 1, 9, "unsupported signal 'SIGFOO'", Errno::ESRCH]` {
		t.Fatalf("got %s", got)
	}
}
