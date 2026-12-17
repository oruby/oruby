package popen

import (
	"runtime"
	"strings"
	"testing"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/assert"
)

func Test_ioPopen(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	cmd := `$p = IO.popen("/bin/echo test")`
	if runtime.GOOS == "windows" {
		cmd = `$p = IO.popen("echo test")` // cmd.exe's echo
	}
	v, err := mrb.Eval(cmd)
	assert.NilError(t, err)

	ret := mrb.Call(v, "readlines")
	assert.NilError(t, mrb.Err())
	assert.Expect(t, ret.IsArray(), "array expected, got %v", mrb.String(ret))
	assert.Expect(t, ret.Len() > 0, "array len expected")
	println(ret.Len())

	r := mrb.AryPop(ret)
	assert.Expect(t, r.IsString(), "string item expected")
	line := r.String()
	if runtime.GOOS == "windows" {
		// cmd.exe ends it with CRLF; text mode (core_ext) is not loaded here
		line = strings.ReplaceAll(line, "\r\n", "\n")
	}
	assert.Expect(t, line == "test\n", "\"test\\n\" expected, got %q", r.String())

	_, err = mrb.Eval("Process.wait $pid")
	assert.NilError(t, mrb.Err())
}

func Test_ioPopenFork(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	_, err := mrb.Eval(`$p = IO.popen("-")`)
	assert.Error(t, err, "popen Fork via ('-') is not supported")
}
