//go:build pure_rbprof

// Wall-clock Ruby stack sampler for finding where a server spends request
// time when the Go CPU profiler cannot (macOS SIGPROF lands mostly on threads
// in system calls). Build with -tags pure_rbprof and set ORUBY_RBPROF to an
// output path: SIGUSR1 starts (or restarts) sampling, SIGUSR2 stops and
// writes the report. A clock ticks every ORUBY_RBPROF_US microseconds
// (default 100) and the next send of any state records that state's frames
// (rbProfPoll), weighted by the ticks since the last sample, so a sample is
// taken by the thread that owns the stack and the weights add up to wall
// time. A Go method's return also polls with its frame still on the stack
// (rbProfPollGo), so time blocked in it (a database wait) is that method's.
// Besides the tables, <out>.folded gets the stacks in the folded format
// (root;...;leaf weight) for flame graphs and idiom attribution
// (scripts/ibis_idiom_profile.py). A debugging aid, not for production.
// Port of: (none; oruby profiling aid)

package pure

import (
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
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
	rbProfTicks  atomic.Uint64
	rbProfSeen   uint64 // the tick of the last sample
	rbProfMu     sync.Mutex
	rbProfSelf   map[rbProfFrame]int
	rbProfIncl   map[rbProfFrame]int
	rbProfLines  map[rbProfLeaf]int
	rbProfAot    map[string]int
	rbProfTotal  int
	rbProfIdle   int

	// folded stacks: frames interned to ids, a stack keyed by its ids
	rbProfFrameID map[rbProfFrame]int32
	rbProfAotID   map[[2]string]int32
	rbProfNames   []string
	rbProfFolded  map[string]*int // pointer: assigning to a string key stores the key
	rbProfStack   []int32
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
	rbProfFrameID = map[rbProfFrame]int32{}
	rbProfAotID = map[[2]string]int32{}
	rbProfNames = nil
	rbProfFolded = map[string]*int{}
}

func rbProfStart() {
	out := os.Getenv("ORUBY_RBPROF")
	if out == "" {
		return
	}
	rbProfReset()
	period := 100 * time.Microsecond
	if us, err := strconv.Atoi(os.Getenv("ORUBY_RBPROF_US")); err == nil && us > 0 {
		period = time.Duration(us) * time.Microsecond
	}
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, syscall.SIGUSR1, syscall.SIGUSR2)
	go func() {
		for s := range sig {
			rbProfMu.Lock()
			if s == syscall.SIGUSR1 {
				rbProfReset()
				rbProfSeen = rbProfTicks.Load()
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
				rbProfTicks.Add(1)
				next = next.Add(period)
				if next.Before(now) {
					next = now.Add(period)
				}
			}
		}
	}()
}

// rbProfPoll takes a pending sample of mrb's stack (called at sends).
func rbProfPoll(mrb *MrbState) {
	rbProfPollLeaf(mrb, 0)
}

// rbProfPollGo is rbProfPoll at a Go method's return, its frame still on
// the stack; a frameless call gives its method (leaf) as the top frame.
func rbProfPollGo(mrb *MrbState, leaf MrbSym) {
	rbProfPollLeaf(mrb, leaf)
}

// rbProfGCStart and rbProfGCEnd charge a collection to a
// "(garbage collection)" leaf on the stack that triggered it, as MRI's
// stackprof does, instead of to that stack's frame (a FullGC from MinorGC
// nests: the inner end charges its part, the outer the rest).
func rbProfGCStart(mrb *MrbState) { rbProfPollCaller(mrb) }

func rbProfGCEnd(mrb *MrbState) {
	if !rbProfOn.Load() {
		return
	}
	rbProfPollLeaf(mrb, mrb.Intern("(garbage collection)"))
}

// rbProfPollCaller charges the time so far to the running method, before
// Go calls another one or waits: a Go method without a frame (mrb.fl) or
// the top frame. Polls run when a Go method returns, so without it the Go
// work of a caller (Nokogiri's css before its const_get) or a wait would
// be charged to whatever returns first after it.
func rbProfPollCaller(mrb *MrbState) {
	var leaf MrbSym
	if mrb.frameless() {
		leaf = mrb.fl.mid
	}
	rbProfPollLeaf(mrb, leaf)
}

func rbProfPollLeaf(mrb *MrbState, leaf MrbSym) {
	if !rbProfOn.Load() || rbProfTicks.Load() == rbProfSeen {
		return
	}
	rbProfMu.Lock()
	t := rbProfTicks.Load()
	if w := int(t - rbProfSeen); rbProfOn.Load() && w > 0 {
		rbProfSeen = t
		rbProfSample(mrb, w, leaf)
	}
	rbProfMu.Unlock()
}

func rbProfFrameName(mrb *MrbState, f rbProfFrame) string {
	cls, sep := rbProfClassName(f.tc)
	name := "<block>"
	if f.mid != 0 {
		name = mrb.Name(f.mid)
	}
	if f.irep == nil {
		return "go:" + cls + sep + name
	}
	return rbProfShortFile(f.irep.Filename(0)) + ":" + cls + sep + name
}

// rbProfClassName names a frame's class without the VM: a module for its
// include class, "C." for a class method (singleton class of C).
func rbProfClassName(c *RClass) (string, string) {
	sep := "#"
	for i := 0; c != nil && i < 4; i++ {
		switch c.tt {
		case MrbTTIClass:
			c = c.Class()
			continue
		case MrbTTSClass:
			if b := c.attached.basic(); b != nil && (b.tt == MrbTTClass || b.tt == MrbTTModule) {
				c, sep = (*RClass)(unsafePointer(b)), "."
				continue
			}
		}
		if c.name != "" {
			return c.name, sep
		}
		break
	}
	return "?", sep
}

// rbProfShortFile drops the bundle prefix: "/@orb/0/gems/x-1/lib/y.rb" is
// "x-1/lib/y.rb", "/@orb/0/app/..." is "app/...".
func rbProfShortFile(f string) string {
	if i := strings.Index(f, "/gems/"); i >= 0 {
		return f[i+6:]
	}
	if strings.HasPrefix(f, "/@orb/") {
		if i := strings.IndexByte(f[6:], '/'); i >= 0 {
			return f[6+i+1:]
		}
	}
	return f
}

func rbProfID(mrb *MrbState, f rbProfFrame) int32 {
	id, ok := rbProfFrameID[f]
	if !ok {
		id = int32(len(rbProfNames))
		rbProfNames = append(rbProfNames, rbProfFrameName(mrb, f))
		rbProfFrameID[f] = id
	}
	return id
}

// rbProfSample records the frames of mrb's current context, weight w ticks.
func rbProfSample(mrb *MrbState, w int, leaf MrbSym) {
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
		rbProfIdle += w
		return
	}
	rbProfTotal += w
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
			rbProfSelf[f] += w
			if f.irep != nil {
				rbProfLines[rbProfLeaf{f.irep, ci.pc}] += w
			}
		}
		if !seen[f] {
			seen[f] = true
			rbProfIncl[f] += w
		}
	}
	if fr := c.aotFrames; len(fr) > 0 {
		top := fr[len(fr)-1].source()
		rbProfAot[fmt.Sprintf("%s:%d %s", top.file, top.line, top.label)] += w
	}
	// the folded stack, root first, compiled frames after the VM frame
	// they run above
	st := rbProfStack[:0]
	aot := 0
	for i := 0; i <= n; i++ {
		if ci := cis[i]; ci != nil {
			f := rbProfFrame{tc: ci.tc, mid: ci.mid}
			if ci.proc != nil {
				f.irep = ci.proc.irep
			}
			st = append(st, rbProfID(mrb, f))
		}
		for aot < len(c.aotFrames) && int(c.aotFrames[aot].ci) == i {
			sf := c.aotFrames[aot].source()
			k := [2]string{sf.file, sf.label}
			id, ok := rbProfAotID[k]
			if !ok {
				id = int32(len(rbProfNames))
				rbProfNames = append(rbProfNames, rbProfShortFile(k[0])+":"+k[1])
				rbProfAotID[k] = id
			}
			st = append(st, id)
			aot++
		}
	}
	if leaf != 0 {
		st = append(st, rbProfID(mrb, rbProfFrame{mid: leaf}))
	}
	rbProfStack = st
	// key aliases rbProfStack, which the next sample rewrites: only look it
	// up, and store a copy (m[key] += w would store the alias, since a map
	// assignment updates a string key)
	key := unsafe.String((*byte)(unsafe.Pointer(unsafe.SliceData(st))), len(st)*4)
	if p := rbProfFolded[key]; p != nil {
		*p += w
	} else {
		rbProfFolded[strings.Clone(key)] = &w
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
	if os.Getenv("ORUBY_RBPROF_CHECK") != "" {
		m := map[string]int{}
		for k, v := range rbProfSelf {
			m[rbProfFrameName(mrb, k)+fmt.Sprintf(" tc=%p irep=%p", k.tc, k.irep)] += v
		}
		dump("self (folded names)", m, 20)
	}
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

	ff, err := os.Create(path + ".folded")
	if err != nil {
		return
	}
	defer ff.Close()
	fmt.Fprintf(ff, "#idle %d\n", rbProfIdle)
	var sb strings.Builder
	for k, v := range rbProfFolded {
		ids := unsafe.Slice((*int32)(unsafe.Pointer(unsafe.StringData(k))), len(k)/4)
		sb.Reset()
		for i, id := range ids {
			if i > 0 {
				sb.WriteByte(';')
			}
			sb.WriteString(strings.ReplaceAll(rbProfNames[id], ";", ","))
		}
		fmt.Fprintf(ff, "%s %d\n", sb.String(), *v)
	}
}
