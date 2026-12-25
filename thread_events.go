//go:build !oruby_pure

package oruby

import (
	"fmt"
	"os"
	"sort"
	"sync"
	"time"
)

// ThreadEvent is a point in a Ruby thread's life the scheduler reports to a
// ThreadEventHook, as MRI's rb_internal_thread_add_event_hook does (the
// events gvltools and Puma's GVL instrumentation use)
type ThreadEvent int

const (
	ThreadEventStarted   ThreadEvent = iota // Thread.new made it (reported by the creating thread)
	ThreadEventReady                        // it asks for the GVL
	ThreadEventResumed                      // it has the GVL and runs
	ThreadEventSuspended                    // it gave the GVL up (a wait, a blocking call, its slice ended)
	ThreadEventExited                       // it ended
)

func (e ThreadEvent) String() string {
	switch e {
	case ThreadEventStarted:
		return "started"
	case ThreadEventReady:
		return "ready"
	case ThreadEventResumed:
		return "resumed"
	case ThreadEventSuspended:
		return "suspended"
	case ThreadEventExited:
		return "exited"
	}
	return "unknown"
}

// ThreadEventHook is called on the goroutine of the thread the event is
// about (Started: of the thread that made it), Ready and Suspended without
// the GVL: it must not use the state, and it may run on several goroutines
// at once. It should be cheap: Ready and Resumed come at every handoff.
type ThreadEventHook func(ev ThreadEvent, t *Thread)

// SetThreadEventHook sets the state's hook (nil clears it)
func (mrb *MrbState) SetThreadEventHook(h ThreadEventHook) {
	if h == nil {
		mrb.threadHook.Store(nil)
		return
	}
	mrb.threadHook.Store(&h)
}

func (mrb *MrbState) threadEvent(ev ThreadEvent, t *Thread) {
	if st := mrb.gvlStats; st != nil {
		st.event(ev, t)
	}
	if h := mrb.threadHook.Load(); h != nil {
		(*h)(ev, t)
	}
}

// SetThreadPriority is Thread#priority= for t (nil: the main thread before
// the first Thread.new), already clamped to -3..3: the thread's time slice
// is 100ms << priority, as in MRI
func (mrb *MrbState) SetThreadPriority(t *Thread, p int) {
	if t == nil {
		mrb.mainPriority = int32(p)
		return
	}
	t.priority.Store(int32(p))
}

// gvlStats are the GVL waits and holds of a state's threads
// (ORUBY_GVL_STATS=1), written to stderr when the main thread ends
type gvlStats struct {
	mu      sync.Mutex
	threads map[*Thread]*gvlThreadStats
	order   []*Thread
}

type gvlThreadStats struct {
	n                  int    // its number, 0 for the main thread
	desc               string // its inspect as it started (the object may be gone at the report)
	acquires           int
	readyAt, resumedAt time.Time
	wait, maxWait      time.Duration
	held               time.Duration
}

func newGVLStats() *gvlStats {
	if os.Getenv("ORUBY_GVL_STATS") == "" {
		return nil
	}
	return &gvlStats{threads: map[*Thread]*gvlThreadStats{}}
}

func (s *gvlStats) of(t *Thread) *gvlThreadStats {
	ts := s.threads[t]
	if ts == nil {
		ts = &gvlThreadStats{n: len(s.order)}
		s.threads[t] = ts
		s.order = append(s.order, t)
	}
	return ts
}

// describe names t in the report: called with the GVL, before its Started
func (s *gvlStats) describe(mrb *MrbState, t *Thread) {
	desc := ""
	if v, err := mrb.Funcall(t.obj, Sym_inspect); err == nil {
		desc = mrb.String(v)
	} else {
		mrb.ExcClear()
	}
	s.mu.Lock()
	s.of(t).desc = desc
	s.mu.Unlock()
}

func (s *gvlStats) event(ev ThreadEvent, t *Thread) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	ts := s.of(t)
	switch ev {
	case ThreadEventReady:
		ts.readyAt = now
	case ThreadEventResumed:
		ts.acquires++
		ts.resumedAt = now
		if !ts.readyAt.IsZero() {
			w := now.Sub(ts.readyAt)
			ts.wait += w
			if w > ts.maxWait {
				ts.maxWait = w
			}
			ts.readyAt = time.Time{}
		}
	case ThreadEventSuspended, ThreadEventExited:
		if !ts.resumedAt.IsZero() {
			ts.held += now.Sub(ts.resumedAt)
			ts.resumedAt = time.Time{}
		}
	}
}

// report writes the totals to stderr (the main thread's hold up to now)
func (s *gvlStats) report() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	order := append([]*Thread(nil), s.order...)
	sort.SliceStable(order, func(i, j int) bool { return s.threads[order[i]].n < s.threads[order[j]].n })
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	fmt.Fprintf(os.Stderr, "oruby GVL (ORUBY_GVL_STATS): %d threads\n", len(order))
	fmt.Fprintf(os.Stderr, "%-10s %10s %12s %14s %12s  %s\n", "thread", "acquires", "wait ms", "max wait ms", "held ms", "Thread")
	var tot gvlThreadStats
	for _, t := range order {
		ts := s.threads[t]
		held := ts.held
		if !ts.resumedAt.IsZero() {
			held += now.Sub(ts.resumedAt)
		}
		name := fmt.Sprintf("#%d", ts.n)
		if t.main {
			name = "main"
		}
		fmt.Fprintf(os.Stderr, "%-10s %10d %12.3f %14.3f %12.3f  %s\n", name, ts.acquires, ms(ts.wait), ms(ts.maxWait), ms(held), ts.desc)
		tot.acquires += ts.acquires
		tot.wait += ts.wait
		tot.held += held
		if ts.maxWait > tot.maxWait {
			tot.maxWait = ts.maxWait
		}
	}
	fmt.Fprintf(os.Stderr, "%-10s %10d %12.3f %14.3f %12.3f\n", "total", tot.acquires, ms(tot.wait), ms(tot.maxWait), ms(tot.held))
}
