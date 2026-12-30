package socket_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// testdata/sockets.rb gives MRI's output (sockets.txt) on both runtimes: a
// blocked accept, read or recv ends for Thread#kill, #raise, a timeout and
// close; error messages; gets' arguments. It runs in the built programs, as
// it needs what core_ext and the other gems define.
func TestSocketsMatchMRI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("UNIXSocket.pair and messages differ there")
	}
	bin, err := filepath.Abs("../../bin")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/sockets.txt")
	if err != nil {
		t.Fatal(err)
	}
	prog := socketsProgram(t, bin)
	cmd := exec.Command(prog, "testdata/sockets.rb")
	cmd.Env = append(os.Environ(), "ORUBY_EVAL_COMPILER="+filepath.Join(bin, "oruby-evalc"))
	got, err := cmd.CombinedOutput()
	// Linux's words for ENOTCONN
	got = bytes.ReplaceAll(got, []byte("Transport endpoint is not"), []byte("Socket is not"))
	if err != nil || string(got) != string(want) {
		t.Errorf("%v, got:\n%s\nwant:\n%s", err, got, want)
	}
}
