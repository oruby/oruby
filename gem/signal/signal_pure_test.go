//go:build oruby_pure && !windows

package signal_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	_ "github.com/oruby/oruby/gem/signal"
	"github.com/oruby/oruby/pure"
)

// TestSignalPure: Signal.list, signame and trap's previous handlers and
// errors on pure, as MRI 4.1 gives them.
func TestSignalPure(t *testing.T) {
	orubyc, _ := filepath.Abs(filepath.Join("..", "..", "bin", "orubyc"))
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	sub := pure.NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(sub)
	mrb.SignalDefaults()
	v, err := mrb.EvalString(signalScript, "signal.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != signalWant {
		t.Fatalf("got  %s\nwant %s", got, signalWant)
	}
}

const signalScript = `r = []
r << Signal.list.values_at("EXIT", "INT", "TERM", "KILL", "HUP") << (Signal.list["CHLD"] == Signal.list["CLD"])
r << [Signal.signame(15), Signal.signame(Signal.list["CLD"]), Signal.signame(99)]
a = Signal.trap("USR1") { }
b = Signal.trap(:USR1, "IGNORE")
c = Signal.trap("SIGUSR1", "DEFAULT")
r << [a, b.class, c]
r << (Signal.trap("BOGUS") { } rescue [$!.class, $!.message])
r << (Signal.trap("KILL") { } rescue [$!.class, $!.message])
r << Signal.trap("TERM", nil) << Signal.trap("TERM", "SYSTEM_DEFAULT") << trap("HUP", "IGNORE") << trap("HUP", "SIG_DFL")
r.inspect
`

const signalWant = `[[0, 2, 15, 9, 1], true, ["TERM", "CHLD", nil], ["DEFAULT", Proc, "IGNORE"], [ArgumentError, "unsupported signal 'SIGBOGUS'"], [Errno::EINVAL, "Invalid argument - SIGKILL"], "DEFAULT", nil, "DEFAULT", "IGNORE"]`

// TestTrapPureKeepsHandler: nothing but the trap holds the handler between
// two calls.
func TestTrapPureKeepsHandler(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	trap := func(cmd string) pure.Value {
		v, err := mrb.Funcall(mrb.TopSelf(), "trap", mrb.StrNew("USR1"), mrb.StrNew(cmd))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	ai := mrb.GCArenaSave()
	trap("first " + strings.Repeat("x", 40))
	mrb.GCArenaRestore(ai)
	for range 3 {
		_, _ = mrb.Funcall(mrb.TopSelf(), "to_s")
		mrb.FullGC()
		for range 100 {
			mrb.StrNew("other")
		}
	}
	if got, want := trap("second").String(), "first "+strings.Repeat("x", 40); got != want {
		t.Fatalf("previous handler %q, want %q", got, want)
	}
}

// TestHeldSignalsPure: while a server handles requests signals wait
// (HoldSignals); an uncaught one gives the program its exit status.
func TestHeldSignalsPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SignalDefaults()
	wake := mrb.SignalWake()
	mrb.HoldSignals()
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	mrb.SignalWait(syscall.SIGTERM)
	if mrb.SignalWake() != nil {
		t.Error("a request's own waits see the held signal")
	}
	if err := mrb.CheckSignals(); err != nil {
		t.Fatalf("raised while held: %v", err)
	}
	select {
	case <-wake:
	case <-time.After(time.Second):
		t.Fatal("the server's loop was not woken")
	}
	mrb.ReleaseSignals()
	err := mrb.CheckSignals()
	if err == nil || err.Error() != "SIGTERM (SignalException)" {
		t.Fatalf("got %v", err)
	}
	if v, e := mrb.Funcall(err.(*pure.RubyError).Exception(), "signo"); e != nil || v.Int() != int64(syscall.SIGTERM) {
		t.Fatalf("signo %v, %v", v, e)
	}
	if code, done := mrb.ReportException("test", err); code != 128+int(syscall.SIGTERM) || !done {
		t.Fatalf("exit status %d, %v", code, done)
	}
	if err := mrb.CheckSignals(); err != nil {
		t.Fatalf("delivered twice: %v", err)
	}
}
