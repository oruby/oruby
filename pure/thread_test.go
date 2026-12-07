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
