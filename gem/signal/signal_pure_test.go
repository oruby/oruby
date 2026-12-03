//go:build oruby_pure

package signal_test

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/gem/signal"
	"github.com/oruby/oruby/pure"
)

// TestSignalPure: Signal.list, signame and trap's previous handlers and
// errors on pure, as MRI 4.1 gives them (pure does not deliver signals yet).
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
	v, err := mrb.EvalString(signalScript, "signal.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != signalWant {
		t.Fatalf("got  %s\nwant %s", got, signalWant)
	}
}

const signalScript = `r = []
r << Signal.list.values_at("EXIT", "INT", "TERM", "KILL", "HUP", "USR1", "CHLD", "CLD")
r << [Signal.signame(15), Signal.signame(20), Signal.signame(99)]
a = Signal.trap("USR1") { }
b = Signal.trap(:USR1, "IGNORE")
c = Signal.trap("SIGUSR1", "DEFAULT")
r << [a, b.class, c]
r << (Signal.trap("BOGUS") { } rescue [$!.class, $!.message])
r << (Signal.trap("KILL") { } rescue [$!.class, $!.message])
r << Signal.trap("TERM", nil) << Signal.trap("TERM", "SYSTEM_DEFAULT") << trap("HUP", "IGNORE") << trap("HUP", "SIG_DFL")
r.inspect
`

const signalWant = `[[0, 2, 15, 9, 1, 30, 20, 20], ["TERM", "CHLD", nil], ["DEFAULT", Proc, "IGNORE"], [ArgumentError, "unsupported signal 'SIGBOGUS'"], [Errno::EINVAL, "Invalid argument - SIGKILL"], "DEFAULT", nil, "DEFAULT", "IGNORE"]`
