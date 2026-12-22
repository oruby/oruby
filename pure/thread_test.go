package pure

import (
	"runtime"
	"testing"
	"time"
)

func TestThreadBlockingSkipsLongSleeper(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	// Spawn a background thread that sleeps for 60s (like ActiveRecord's Reaper).
	bin := compile(t, `
$bg = Thread.new { sleep 60 }
Thread.pass
:ready
`, false)
	if _, err := mrb.LoadIrepBytes(bin); err != nil {
		t.Fatal(err)
	}

	g0 := runtime.NumGoroutine()
	called := false
	mrb.Blocking(func() {
		called = true
	})
	if !called {
		t.Fatal("Blocking fn was not called")
	}
	if mrb.threads.hasOtherRunnableOrSoon(mrb.c.thread, 50*time.Millisecond) {
		t.Fatal("expected hasOtherRunnableOrSoon to be false when background thread sleeps 60s")
	}
	_ = g0

	// Clean up background thread.
	killBin := compile(t, `$bg.kill`, false)
	if _, err := mrb.LoadIrepBytes(killBin); err != nil {
		t.Fatal(err)
	}
}

func TestThreadBlockingAllowsShortSleeper(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
$done = false
$bg = Thread.new { sleep 0.01; $done = true }
Thread.pass
`, false)
	if _, err := mrb.LoadIrepBytes(bin); err != nil {
		t.Fatal(err)
	}

	mrb.Blocking(func() {
		time.Sleep(30 * time.Millisecond)
	})

	checkBin := compile(t, `$bg.join; $done`, false)
	v, err := mrb.LoadIrepBytes(checkBin)
	if err != nil {
		t.Fatal(err)
	}
	if v != trueValue {
		t.Fatalf("expected $done == true, got %v", mrb.inspectString(v))
	}
}

// A thread that sleeps longer than the inline horizon still runs while the
// main thread waits in Blocking for longer than that sleep (a server waiting
// for its next request beside a periodic background thread).
func TestThreadBlockingLongWaitLetsSleeperRun(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	// a Go method that waits in Blocking, called from Ruby as a server's
	// loop waits for its next request
	mrb.DefineMethodV(mrb.kernelModule, "wait_in_go", func(mrb *MrbState, _ Value) Value {
		mrb.Blocking(func() { time.Sleep(650 * time.Millisecond) })
		return nilValue
	}, ArgsNone())
	v, err := mrb.LoadIrepBytes(compile(t, `
$ticks = 0
bg = Thread.new { loop { $ticks += 1; sleep 0.1 } }
sleep 0.02 # bg runs and goes to sleep for 0.1 s, longer than the inline horizon
wait_in_go
n = $ticks
bg.kill
n
`, false))
	if err != nil {
		t.Fatal(err)
	}
	if !v.IsInt() || v.Int() < 4 {
		t.Fatalf("the sleeper ran %s times during a 650 ms Blocking wait; want >= 4", mrb.inspectString(v))
	}
}

// runWithin runs src (run) and fails the test if it takes longer than d: a
// missing preemption shows as a hang.
func runWithin(t *testing.T, d time.Duration, src string) string {
	t.Helper()
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := run(t, src)
		done <- result{out, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("%v\n%s", r.err, r.out)
		}
		return r.out
	case <-time.After(d):
		t.Fatalf("still running after %v", d)
		return ""
	}
}

// A thread that never waits still lets the others run once its time slice
// ends (safepoint at its loop's backward jump), as in MRI.
func TestThreadTimeSlice(t *testing.T) {
	out := runWithin(t, 10*time.Second, `
$stop = false
th = Thread.new { i = 0; i += 1 until $stop; :stopped }
sleep 0.01
$stop = true
puts th.value
`)
	if out != "stopped\n" {
		t.Fatalf("got %q", out)
	}
}

// Busy threads alternate: each gets slices, none starves.
func TestThreadTimeSliceBusyThreads(t *testing.T) {
	out := runWithin(t, 10*time.Second, `
$seen = [0, 0]
$stop = false
ths = 2.times.map { |k| Thread.new { until $stop; $seen[k] += 1; end } }
i = 0
i += 1 while i < 2_000_000_000 && ($seen[0] == 0 || $seen[1] == 0)
$stop = true
ths.each(&:join)
puts $seen.all?(&:positive?)
`)
	if out != "true\n" {
		t.Fatalf("got %q", out)
	}
}

// A Timeout deadline interrupts code that never waits (MRI's timer
// interrupt): the safepoint raises the block's error.
func TestTimeoutInterruptsBusyLoop(t *testing.T) {
	out := runWithin(t, 10*time.Second, `
module Timeout
  class Error < RuntimeError; end
  def self.__oruby_expire(token) = raise(Error, "execution expired")
end
tok = Kernel.__oruby_timeout_start(0.05)
begin
  i = 0
  i += 1 while true
rescue Timeout::Error => e
  puts e.message
ensure
  Kernel.__oruby_timeout_stop(tok)
end
`)
	if out != "execution expired\n" {
		t.Fatalf("got %q", out)
	}
}

// A thread that has not run yet keeps its block (and what the block
// captured), arguments and keywords alive across a GC.
func TestThreadStartSurvivesGCBeforeFirstRun(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	bin := compile(t, `
def start
  o = "captured" + "-local"
  $t1 = Thread.new { o.upcase }
  $t2 = Thread.new("arg" + "-value", k: "kw" + "-value") { |a, k:| [a, k] }
end
start
:started
`, false)
	if _, err := mrb.LoadIrepBytes(bin); err != nil {
		t.Fatal(err)
	}
	mrb.FullGC()
	mrb.FullGC()
	v, err := mrb.LoadIrepBytes(compile(t, `[$t1.value, $t2.value]`, false))
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.inspectString(v); got != `["CAPTURED-LOCAL", ["arg-value", "kw-value"]]` {
		t.Fatalf("got %s", got)
	}
}
