//go:build !oruby_pure && !windows

package io

import (
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/oruby/oruby"
	_ "github.com/oruby/oruby/gem/signal"
)

// TestStdinSignal: a signal's handler runs, and ends the wait, while a read
// of os.Stdin waits; Go has no read deadline for it (interrupt.go).
func TestStdinSignal(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	defer r.Close()
	fd, err := syscall.Dup(int(r.Fd())) // a blocking descriptor, as a shell gives
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.SetNonblock(fd, false); err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = os.NewFile(uintptr(fd), "stdin")
	defer func() { _ = os.Stdin.Close(); os.Stdin = old }()

	mrb := oruby.MrbOpen()
	defer mrb.Close()
	if _, err := mrb.Eval(`Signal.trap("USR1") { raise "from the handler" }`); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(50*time.Millisecond, func() { _ = syscall.Kill(os.Getpid(), syscall.SIGUSR1) })
	time.AfterFunc(5*time.Second, func() { _ = w.Close() }) // the read must not need it
	started := time.Now()
	if _, err := (&interruptReader{mrb, os.Stdin}).Read(make([]byte, 8)); err == nil {
		t.Error("the read was not ended by the signal")
	}
	if d := time.Since(started); d > 3*time.Second {
		t.Errorf("the read ended after %v", d)
	}
}
