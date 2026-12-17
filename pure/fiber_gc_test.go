package pure

import (
	"bytes"
	"runtime"
	"testing"
	"time"
)

// A suspended fiber nothing references any more (an abandoned
// Enumerator#next) is freed by the GC and its goroutine ends, as MRI frees
// the fiber; one still referenced keeps running.
func TestSuspendedFiberCollected(t *testing.T) {
	before := runtime.NumGoroutine()
	bin := compile(t, `
kept = [10, 20, 30].each
kept.next
def abandon = [1, 2, 3].each.tap(&:next)
200.times { abandon }
GC.start
p kept.next, kept.next
f = Fiber.new { Fiber.yield 1; 2 }
f.resume
GC.start
p f.resume
`, true)
	mrb := Open()
	defer mrb.Close()
	var out bytes.Buffer
	mrb.Stdout = &out
	if _, err := mrb.LoadIrepBytes(bin); err != nil || out.String() != "20\n30\n2\n" {
		t.Fatalf("got %q, %v", out.String(), err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before+20 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before+20 {
		t.Fatalf("%d goroutines after GC (%d before): abandoned fibers kept", n, before)
	}
}
