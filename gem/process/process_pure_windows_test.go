//go:build oruby_pure

package process

import (
	"os"
	"testing"

	"github.com/oruby/oruby/pure"
)

// TestWindowsPure: commands, children and $? as MRI has them on Windows.
func TestWindowsPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("process"); err != nil {
		t.Fatal(err)
	}
	kernel := mrb.KernelModule().Value()
	proc := mrb.ModuleGet("Process").Value()
	str := func(s string) pure.Value { return mrb.StrNew(s) }
	check := func(what string, v pure.MrbValue, want string) {
		t.Helper()
		if got := mrb.Call(v, "inspect").String(); got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}
	status := func(m string) pure.MrbValue { return mrb.Call(mrb.GVGet(mrb.Intern("$?")), m) }

	check("built-in", mrb.Call(kernel, "`", str("echo hi")), `"hi\n"`)
	check("built-in, words", mrb.Call(kernel, "system", str("exit"), str("0")), "true")
	check("quotes as given", mrb.Call(kernel, "`", str(`cmd /c echo "a b"`)), `"\"a b\"\n"`)
	check("pipe", mrb.Call(kernel, "`", str(`echo one| findstr one`)), `"one\n"`)
	check("exit", mrb.Call(kernel, "system", str("exit 3")), "false")
	check("exitstatus", status("exitstatus"), "3")
	check("to_i", status("to_i"), "768")
	check("no such command", mrb.Call(kernel, "system", str("zz_nope_cmd")), "nil")

	env := mrb.HashNew()
	mrb.HashSet(env, str("path_zz"), str("v"))
	t.Setenv("PATH_ZZ", "old") // the same name there
	check("env", mrb.Call(kernel, "system", env, str(`if %path_zz%==v (exit 0) else (exit 1)`)), "true")

	pid := mrb.Call(kernel, "spawn", str("exit 5")).Value()
	check("wait", pure.BoolValue(mrb.Call(proc, "wait", pid).Value() == pid), "true")
	check("wait's status", status("exitstatus"), "5")
	if _, err := mrb.Funcall(proc, "wait", pid); err == nil {
		t.Error("a child is reaped twice")
	}
	pid = mrb.Call(kernel, "spawn", str("ping"), str("-n"), str("30"), str("127.0.0.1")).Value()
	check("WNOHANG", mrb.Call(proc, "wait", pid, pure.IntValue(wNoHang)), "nil")
	check("kill", mrb.Call(proc, "kill", str("TERM"), pid), "1")
	mrb.Call(proc, "wait", pid)
	check("killed", status("exitstatus"), "1")
	check("kill 0", mrb.Call(proc, "kill", pure.IntValue(0), pure.IntValue(int64(os.Getpid()))), "1")

	io := mrb.Call(mrb.ClassGet("IO").Value(), "popen", str("findstr x"), str("r+")).Value()
	mrb.Call(io, "write", str("axb\r\nno\r\n"))
	mrb.Call(io, "close_write")
	if got := textOutput(mrb.Call(io, "read").String()); got != "axb\n" {
		t.Errorf("popen: %q", got)
	}
	mrb.Call(io, "close")
	check("popen's status", status("exitstatus"), "0")
}
