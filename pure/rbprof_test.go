//go:build pure_rbprof

package pure

import (
	"sync/atomic"
	"testing"
	"time"
)

// A loop whose sends all take a cached or inline fast path (the call site is
// warm after its first run) still gets sampled: every path polls.
func TestRbProfSamplesWarmSends(t *testing.T) {
	bin := compile(t, `
def leaf(x) = x
def callee(x) = leaf(x)
def blk(x) = yield(x)
def hot
  i = 0
  while i < 3_000_000
    callee(i)
    blk(i) { |v| v }
    i += 1
  end
end
hot
`, true)
	mrb := Open()
	defer mrb.Close()

	rbProfMu.Lock()
	rbProfReset()
	rbProfOn.Store(true)
	rbProfMu.Unlock()
	var stop atomic.Bool
	go func() {
		for !stop.Load() {
			rbProfFlag.Store(true)
			time.Sleep(50 * time.Microsecond)
		}
	}()
	_, err := mrb.LoadIrepBytes(bin)
	stop.Store(true)
	rbProfMu.Lock()
	rbProfOn.Store(false)
	total := rbProfTotal
	inHot := 0
	for f, n := range rbProfIncl {
		if f.mid != 0 && mrb.Name(f.mid) == "hot" {
			inHot += n
		}
	}
	rbProfMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if total < 20 || inHot*10 < total*9 {
		t.Fatalf("samples: %d in all, %d under #hot", total, inHot)
	}
}
