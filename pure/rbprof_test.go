//go:build pure_rbprof

package pure

import (
	"strings"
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
	rbProfSeen = rbProfTicks.Load()
	rbProfOn.Store(true)
	rbProfMu.Unlock()
	var stop atomic.Bool
	go func() {
		for !stop.Load() {
			rbProfTicks.Add(1)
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

// Time blocked in a Go method is that method's: the poll at its return sees
// its frame, weighted by the ticks it took (not one sample per wait).
func TestRbProfChargesGoWaitToTheGoMethod(t *testing.T) {
	bin := compile(t, `
def waiter = sleep(0.2)
def busy
  i = 0
  i += 1 while i < 200_000
end
busy
waiter
`, true)
	mrb := Open()
	defer mrb.Close()
	rbProfMu.Lock()
	rbProfReset()
	rbProfSeen = rbProfTicks.Load()
	rbProfOn.Store(true)
	rbProfMu.Unlock()
	var stop atomic.Bool
	go func() {
		for !stop.Load() {
			rbProfTicks.Add(1)
			time.Sleep(time.Millisecond)
		}
	}()
	_, err := mrb.LoadIrepBytes(bin)
	stop.Store(true)
	rbProfMu.Lock()
	defer rbProfMu.Unlock()
	rbProfOn.Store(false)
	if err != nil {
		t.Fatal(err)
	}
	inSleep, total := 0, 0
	tops, leafIDs := map[int32]int{}, map[int32]bool{}
	for f, id := range rbProfFrameID {
		if f.tc == nil && f.irep == nil {
			leafIDs[id] = true
		}
	}
	for k, wp := range rbProfFolded {
		w := *wp
		total += w
		ids := []int32{}
		for i := 0; i+4 <= len(k); i += 4 {
			ids = append(ids, int32(k[i])|int32(k[i+1])<<8|int32(k[i+2])<<16|int32(k[i+3])<<24)
		}
		if leaf := rbProfNames[ids[len(ids)-1]]; strings.HasSuffix(leaf, "#sleep") {
			inSleep += w
		}
		if top := ids[len(ids)-1]; leafIDs[top] {
			ids = ids[:len(ids)-1] // a frameless Go method's, not a frame
		}
		tops[ids[len(ids)-1]] += w
	}
	// the folded stacks end in the frames the self table counts (they
	// once drifted apart when a map assignment stored the reused buffer)
	for f, w := range rbProfSelf {
		if got := tops[rbProfFrameID[f]]; got != w {
			t.Errorf("%s: self %d, folded %d", rbProfNames[rbProfFrameID[f]], w, got)
		}
	}
	// 200 ms asleep at 1 ms ticks: most of it, not one sample
	if inSleep < 100 || inSleep*2 < total {
		t.Fatalf("sleep weight %d of %d", inSleep, total)
	}
}

// A Go method's own work before it calls another method from Go is its
// own, not the callee's (Nokogiri's css was charged to its const_get).
func TestRbProfChargesGoWorkBeforeACallToTheCaller(t *testing.T) {
	bin := compile(t, `zz_busy`, true)
	mrb := Open()
	defer mrb.Close()
	mrb.DefineMethodV(mrb.objectClass, "zz_busy", func(mrb *MrbState, self Value) Value {
		for end := time.Now().Add(150 * time.Millisecond); time.Now().Before(end); {
		}
		if _, err := mrb.Funcall(mrb.objectClass.Value(), "const_get", SymbolValue(mrb.Intern("String"))); err != nil {
			return mrb.RaiseError(err)
		}
		return nilValue
	}, ArgsNone())
	rbProfMu.Lock()
	rbProfReset()
	rbProfSeen = rbProfTicks.Load()
	rbProfOn.Store(true)
	rbProfMu.Unlock()
	var stop atomic.Bool
	go func() {
		for !stop.Load() {
			rbProfTicks.Add(1)
			time.Sleep(time.Millisecond)
		}
	}()
	_, err := mrb.LoadIrepBytes(bin)
	stop.Store(true)
	rbProfMu.Lock()
	defer rbProfMu.Unlock()
	rbProfOn.Store(false)
	if err != nil {
		t.Fatal(err)
	}
	busy, quick := 0, 0
	for k, wp := range rbProfFolded {
		leaf := int32(k[len(k)-4]) | int32(k[len(k)-3])<<8 | int32(k[len(k)-2])<<16 | int32(k[len(k)-1])<<24
		switch name := rbProfNames[leaf]; {
		case strings.HasSuffix(name, "#zz_busy"):
			busy += *wp
		case strings.HasSuffix(name, "#const_get"):
			quick += *wp
		}
	}
	if busy < 50 || quick > busy/10 {
		t.Fatalf("zz_busy %d samples, its const_get %d: the busy work went to the callee", busy, quick)
	}
}

// A collection the VM runs is charged to a "(garbage collection)" leaf, as
// stackprof shows MRI's, not to the frame that triggered it.
func TestRbProfChargesCollectionsToAGCLeaf(t *testing.T) {
	bin := compile(t, `
def mk(i) = [i]
def run
  keep = []
  i = 0
  while i < 300_000
    keep << mk(i)
    i += 1
  end
  while i < 3_000_000
    mk(i)
    i += 1
  end
  keep.size
end
run
`, true)
	mrb := Open()
	defer mrb.Close()
	rbProfMu.Lock()
	rbProfReset()
	rbProfSeen = rbProfTicks.Load()
	rbProfOn.Store(true)
	rbProfMu.Unlock()
	var stop atomic.Bool
	go func() {
		for !stop.Load() {
			rbProfTicks.Add(1)
			time.Sleep(time.Millisecond)
		}
	}()
	_, err := mrb.LoadIrepBytes(bin)
	stop.Store(true)
	rbProfMu.Lock()
	defer rbProfMu.Unlock()
	rbProfOn.Store(false)
	if err != nil {
		t.Fatal(err)
	}
	gc, total := 0, 0
	for k, wp := range rbProfFolded {
		total += *wp
		leaf := int32(k[len(k)-4]) | int32(k[len(k)-3])<<8 | int32(k[len(k)-2])<<16 | int32(k[len(k)-1])<<24
		if strings.HasSuffix(rbProfNames[leaf], "(garbage collection)") {
			gc += *wp
		}
	}
	// collections of 300k live Arrays take a good part of the run
	if total < 50 || gc < total/10 {
		t.Fatalf("(garbage collection) %d of %d samples", gc, total)
	}
	t.Logf("(garbage collection) %d of %d samples", gc, total)
}
