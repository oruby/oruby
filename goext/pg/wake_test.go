package pg

import (
	"testing"
	"time"

	_ "github.com/oruby/oruby/gem/io"
	rt "github.com/oruby/oruby/rt"
)

// TestWakePair: the socket of socket_io, as an IO, is readable for IO.select
// between a wake and its drain.
func TestWakePair(t *testing.T) {
	mrb := rt.MrbOpen()
	defer mrb.Close()
	mrb.Require("io")
	sock, wake, err := wakePair()
	if err != nil {
		t.Fatal(err)
	}
	cIO := mrb.ClassGet("IO").Value()
	call := func(self rt.Value, name string, args ...any) rt.Value {
		t.Helper()
		v, err := rt.Funcall(mrb, self, name, args...)
		if err != nil {
			t.Fatal(err)
		}
		return v.Value()
	}
	s := call(cIO, "for_fd", rt.Integer(sock))
	ready := func(d time.Duration) bool {
		return !call(cIO, "select", mrb.AryNewFromValues(s), mrb.NilValue(), mrb.NilValue(), rt.Int(int(d/time.Second))).IsNil()
	}
	for range 3 {
		if ready(0) {
			t.Fatal("readable before a wake")
		}
		wakeSend(wake)
		wakeSend(wake)
		if !ready(5 * time.Second) {
			t.Fatal("not readable after a wake")
		}
		wakeDrain(sock)
	}
	wakeClose(wake)
	call(s, "close")
}
