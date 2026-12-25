//go:build oruby_pure

package process

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/gem/io/file"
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

// TestWindowsTextPure: line ends of IO.popen and the errors of missing
// files; the values are MRI 4.0.10's on Windows.
func TestWindowsTextPure(t *testing.T) {
	compiler, _ := filepath.Abs("../../bin/orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	if os.Getenv("ZZ_TEXT_CHILD") != "" {
		os.Stdout.WriteString("a\r\nb\rc\nd\r\n")
		os.Exit(0)
	}
	t.Setenv("ZZ_TEXT_CHILD", "1")
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	if _, err := mrb.Require("process"); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	mrb.GVSet(mrb.Intern("$gen"), mrb.AryNewFromValues(mrb.StrNew(self), mrb.StrNew("-test.run=^TestWindowsTextPure$")))
	for _, c := range [][2]string{
		{`IO.popen($gen, &:read)`, `"a\nb\nc\nd\n"`},
		{`IO.popen($gen, "rb", &:read)`, `"a\r\nb\rc\nd\r\n"`},
		{`IO.popen($gen) { |i| i.binmode; i.read }`, `"a\r\nb\rc\nd\r\n"`},
		{`IO.popen($gen) { |i| [i.gets, i.gets, i.gets] }`, `["a\n", "b\n", "c\n"]`},
		{`IO.popen($gen) { |i| i.read(4) }`, `"a\r\nb"`},
		{`IO.popen($gen) { |i| i.readpartial(100) }`, `"a\r\nb\rc\nd\r\n"`},
		{`IO.popen($gen) { |i| [i.getc, i.getc, i.getbyte, i.getbyte, i.getbyte] }`, `["a", "\n", 98, 13, 99]`},
		{`IO.popen($gen) { |i| i.each_line.to_a }`, `["a\n", "b\n", "c\n", "d\n"]`},
		{`IO.popen($gen) { |i| i.readlines(chomp: true) }`, `["a", "b", "c", "d"]`},
		{`IO.popen($gen, binmode: true, &:read)`, `"a\r\nb\rc\nd\r\n"`},
		{`IO.popen($gen, textmode: true, &:read)`, `"a\nb\nc\nd\n"`},
		{`begin; File.open("C:/zz_no/dir/x"); rescue SystemCallError => e; e.class; end`, `Errno::ENOENT`},
		{`begin; File.open("C:/zz_nofile"); rescue SystemCallError => e; e.class; end`, `Errno::ENOENT`},
		{`[Errno::ENOENT.new.message, Errno::EACCES.new("x").message, Errno::ENOTDIR.new.message]`,
			`["No such file or directory", "Permission denied - x", "Not a directory"]`},
		{`begin; spawn("C:/zz_no/dir/x"); rescue SystemCallError => e; [e.class, e.message]; end`,
			`[Errno::ENOENT, "No such file or directory - C:/zz_no/dir/x"]`},
		{`begin; spawn("t.exe"); rescue SystemCallError => e; e.class; end`, `Errno::ENOENT`}, // not looked for here
	} {
		v, err := mrb.EvalString(c[0], "text.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
		if err != nil {
			t.Errorf("%s: %v", c[0], err)
		} else if got := mrb.Call(v, "inspect").String(); got != c[1] {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}
