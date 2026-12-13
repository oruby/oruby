//go:build pure_rbprof

// Wall-clock Ruby stack sampler for finding where a server spends request
// time when the Go CPU profiler cannot (macOS SIGPROF lands mostly on threads
// in system calls). Build with -tags pure_rbprof and set ORUBY_RBPROF to an
// output path: SIGUSR1 starts (or restarts) sampling, SIGUSR2 stops and
// writes the report. A clock raises a flag every 100µs and the next send
// of any state records that state's frames (rbProfPoll), so a sample is
// taken by the thread that owns the stack: time spent blocked or in Go
// code shows up in the frame that resumes. A debugging aid, not for
// production.
// Port of: (none; oruby profiling aid)

package pure

import (
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const rbProfEnabled = true

type rbProfFrame struct {
	tc   *RClass
	mid  MrbSym
	irep *Irep
}

type rbProfLeaf struct {
	irep *Irep
	pc   int
}

var (
	rbProfStates sync.Map // *MrbState -> struct{}
	rbProfOnce   sync.Once
	rbProfOn     atomic.Bool
	rbProfFlag   atomic.Bool
	rbProfMu     sync.Mutex
	rbProfSelf   map[rbProfFrame]int
	rbProfIncl   map[rbProfFrame]int
	rbProfLines  map[rbProfLeaf]int
	rbProfAot    map[string]int
	rbProfTotal  int
	rbProfIdle   int
)

func rbProfRegister(mrb *MrbState) {
	if _, ok := rbProfStates.Load(mrb); ok {
		return
	}
	rbProfStates.Store(mrb, struct{}{})
	rbProfOnce.Do(rbProfStart)
}

func rbProfReset() {
	rbProfSelf = map[rbProfFrame]int{}
	rbProfIncl = map[rbProfFrame]int{}
	rbProfLines = map[rbProfLeaf]int{}
	rbProfAot = map[string]int{}
	rbProfTotal, rbProfIdle = 0, 0
}

func rbProfStart() {
	out := os.Getenv("ORUBY_RBPROF")
	if out == "" {
		return
	}
	rbProfReset()
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, syscall.SIGUSR1, syscall.SIGUSR2)
	go func() {
		for s := range sig {
			rbProfMu.Lock()
			if s == syscall.SIGUSR1 {
				rbProfReset()
				rbProfOn.Store(true)
			} else {
				rbProfOn.Store(false)
				rbProfWrite(out)
			}
			rbProfMu.Unlock()
		}
	}()
	// a spinning clock on its own thread: Go timers fire from the same
	// poller as network I/O, which would line samples up with query replies
	go func() {
		runtime.LockOSThread()
		next := time.Now()
		for {
			if !rbProfOn.Load() {
				time.Sleep(10 * time.Millisecond)
				next = time.Now()
				continue
			}
			if now := time.Now(); now.After(next) {
				rbProfFlag.Store(true)
				next = now.Add(100 * time.Microsecond)
			}
		}
	}()
}

// rbProfPoll takes a pending sample of mrb's stack (called at sends).
func rbProfPoll(mrb *MrbState) {
	if !rbProfFlag.Load() || !rbProfFlag.CompareAndSwap(true, false) {
		return
	}
	rbProfMu.Lock()
	if rbProfOn.Load() {
		rbProfSample(mrb)
	}
	rbProfMu.Unlock()
}

// rbProfSample records the frames of mrb's current context.
func rbProfSample(mrb *MrbState) {
	defer func() { _ = recover() }()
	c := mrb.c
	if c == nil {
		return
	}
	n := c.ci
	cis := c.cis
	if n < 0 || n >= len(cis) {
		return
	}
	// a state waiting for work sits in its top-level frame
	if n == 0 {
		rbProfIdle++
		return
	}
	rbProfTotal++
	seen := make(map[rbProfFrame]bool, n+1)
	for i := n; i >= 0; i-- {
		ci := cis[i]
		if ci == nil {
			continue
		}
		f := rbProfFrame{tc: ci.tc, mid: ci.mid}
		if ci.proc != nil {
			f.irep = ci.proc.irep
		}
		if i == n {
			rbProfSelf[f]++
			if f.irep != nil {
				rbProfLines[rbProfLeaf{f.irep, ci.pc}]++
			}
		}
		if !seen[f] {
			seen[f] = true
			rbProfIncl[f]++
		}
	}
	if fr := c.aotFrames; len(fr) > 0 {
		top := fr[len(fr)-1]
		rbProfAot[fmt.Sprintf("%s:%d %s", top.file, top.line, top.label)]++
	}
}

func rbProfName(mrb *MrbState, f rbProfFrame) (s string) {
	defer func() {
		if recover() != nil {
			s = fmt.Sprintf("<%p>#%d", f.tc, f.mid)
		}
	}()
	// no ClassName: it can call into the VM, which another goroutine runs
	cls := "?"
	name := "<block/top>"
	if f.mid != 0 {
		name = mrb.Name(f.mid)
	}
	loc := ""
	if f.irep != nil {
		loc = fmt.Sprintf(" (%s:%d)", f.irep.Filename(0), f.irep.Line(0))
	} else {
		loc = " [go/aot]"
	}
	return cls + "#" + name + loc
}

func rbProfWrite(path string) {
	var mrb *MrbState
	rbProfStates.Range(func(k, _ any) bool { mrb = k.(*MrbState); return false })
	f, err := os.Create(path)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "samples %d (idle %d)\n", rbProfTotal, rbProfIdle)
	type row struct {
		n int
		s string
	}
	dump := func(title string, m map[string]int, top int) {
		rows := make([]row, 0, len(m))
		for k, v := range m {
			rows = append(rows, row{v, k})
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].n > rows[j].n })
		fmt.Fprintf(f, "\n== %s\n", title)
		for i, r := range rows {
			if i == top {
				break
			}
			fmt.Fprintf(f, "%7d %5.1f%%  %s\n", r.n, 100*float64(r.n)/float64(max(rbProfTotal, 1)), r.s)
		}
	}
	byName := func(src map[rbProfFrame]int) map[string]int {
		m := map[string]int{}
		for k, v := range src {
			m[rbProfName(mrb, k)] += v
		}
		return m
	}
	dump("self (top frame)", byName(rbProfSelf), 80)
	dump("inclusive", byName(rbProfIncl), 150)
	lines := map[string]int{}
	for k, v := range rbProfLines {
		func() {
			defer func() { _ = recover() }()
			lines[fmt.Sprintf("%s:%d", k.irep.Filename(k.pc), k.irep.Line(k.pc))] += v
		}()
	}
	dump("top-frame lines", lines, 60)
	dump("innermost compiled frame", rbProfAot, 40)
}
