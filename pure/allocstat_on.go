//go:build pure_allocstat

// Allocation statistics for comparing pure's per-request allocations with
// MRI's (build with -tags pure_allocstat). GC.oruby_alloc_stats returns the
// Ruby objects created so far by type plus the Go runtime's malloc count and
// bytes; GC.oruby_alloc_sites(on) starts or stops attributing each new
// object to the frame that made it and returns the ranked sites so far.

package pure

import (
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

const allocStatEnabled = true

// with ZZ_MEMPROF set every Go allocation is sampled, for the profile
// diffs of GC.oruby_memprofile and GC.oruby_callprof (boot is much slower)
func init() {
	if os.Getenv("ZZ_MEMPROF") != "" {
		runtime.MemProfileRate = 1
	}
}

var (
	allocByType [64]atomic.Uint64
	allocNames  = [...]string{"false", "true", "symbol", "undef", "free", "float", "integer", "cptr", "object", "class", "module", "sclass", "hash", "cdata", "exception", "iclass", "proc", "array", "string", "range", "env", "fiber", "struct", "istruct", "break", "complex", "rational", "bigint", "backtrace", "set", "svar"}

	allocSiteMu   sync.Mutex
	allocSiteOn   bool
	allocSiteBusy atomic.Bool
	allocSites    = map[allocSite]uint64{}
	memProfSeq    int
)

type allocSite struct {
	tt   Type
	desc string
}

func allocTypeName(tt Type) string {
	if int(tt) < len(allocNames) {
		return allocNames[tt]
	}
	return "tt" + strconv.Itoa(int(tt))
}

func (mrb *MrbState) allocStatNote(tt Type) {
	allocByType[tt&63].Add(1)
	if !allocSiteOn {
		return
	}
	// naming the frame can allocate: that allocation is not attributed
	if mrb.c == nil || mrb.c.ci < 0 || !allocSiteBusy.CompareAndSwap(false, true) {
		return
	}
	defer allocSiteBusy.Store(false)
	ci := mrb.c.cis[mrb.c.ci]
	d := mrb.allocFrameDesc(ci)
	if (ci.proc == nil || ci.proc.irep == nil) && mrb.c.ci > 0 {
		d += " <- " + mrb.allocFrameDesc(mrb.c.cis[mrb.c.ci-1])
	}
	allocSiteMu.Lock()
	allocSites[allocSite{tt, d}]++
	allocSiteMu.Unlock()
}

func (mrb *MrbState) allocFrameDesc(ci *CallInfo) string {
	name := mrb.Name(ci.mid)
	if ci.tc != nil {
		name = ci.tc.Name() + "#" + name
	}
	if ci.proc == nil || ci.proc.irep == nil {
		return "go:" + name
	}
	ir := ci.proc.irep
	f := ir.Filename(ci.pc)
	if i := strings.Index(f, "/gems/"); i >= 0 {
		f = f[i+6:]
	}
	return f + ":" + strconv.Itoa(ir.Line(ci.pc)) + " " + name
}

func (mrb *MrbState) defineAllocStat(gc *RClass) {
	gc.DefineClassMethodV("oruby_alloc_stats", func(mrb *MrbState, _ Value) Value {
		h := mrb.HashNew()
		for i := range allocByType {
			if c := allocByType[i].Load(); c != 0 {
				mrb.HashSet(h, mrb.StrNew(allocTypeName(Type(i))), IntValue(int64(c)))
			}
		}
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		mrb.HashSet(h, mrb.StrNew("go_mallocs"), IntValue(int64(ms.Mallocs)))
		mrb.HashSet(h, mrb.StrNew("go_bytes"), IntValue(int64(ms.TotalAlloc)))
		return h
	}, ArgsNone())
	// with -tags pure_callprof too: the send counts and escape notes since
	// the last call, per request when div is the number of requests
	gc.DefineClassMethodV("oruby_callprof", func(mrb *MrbState, _ Value) Value {
		var sb strings.Builder
		if base := os.Getenv("ZZ_MEMPROF"); base != "" {
			// each call also snapshots the Go allocation profile
			memProfSeq++
			if f, err := os.Create(fmt.Sprintf("%s.%d", base, memProfSeq)); err == nil {
				runtime.GC()
				pprof.Lookup("allocs").WriteTo(f, 0)
				f.Close()
			}
		}
		CallProfileNotesDump(&sb, uint64(mrb.GetArgs().Slice()[0].Int()))
		return mrb.StrNew(sb.String())
	}, ArgsReq(1))
	// writes the Go allocation profile (pprof; diff two with -base)
	gc.DefineClassMethodV("oruby_memprofile", func(mrb *MrbState, _ Value) Value {
		path := mrb.GetArgs().Slice()[0].String()
		f, err := os.Create(path)
		if err != nil {
			return mrb.RaiseError(err)
		}
		defer f.Close()
		runtime.GC()
		if err := pprof.Lookup("allocs").WriteTo(f, 0); err != nil {
			return mrb.RaiseError(err)
		}
		return trueValue
	}, ArgsReq(1))
	gc.DefineClassMethodV("oruby_alloc_sites", func(mrb *MrbState, _ Value) Value {
		on := mrb.GetArgs().Slice()[0].Truthy()
		allocSiteMu.Lock()
		type kv struct {
			k allocSite
			v uint64
		}
		all := make([]kv, 0, len(allocSites))
		for k, v := range allocSites {
			all = append(all, kv{k, v})
		}
		allocSites = map[allocSite]uint64{}
		allocSiteOn = on
		allocSiteMu.Unlock()
		sort.Slice(all, func(i, j int) bool { return all[i].v > all[j].v })
		var sb strings.Builder
		for i, e := range all {
			if i >= 400 {
				break
			}
			fmt.Fprintf(&sb, "%d\t%s\t%s\n", e.v, allocTypeName(e.k.tt), e.k.desc)
		}
		return mrb.StrNew(sb.String())
	}, ArgsReq(1))
}
