//go:build regexp_stat

// Per-pattern search time (diagnostic): ORUBY_RESTAT=<file> rewrites <file>
// every 50,000 searches with count, total ns, subject bytes and engine per
// pattern source.
// Port of: (none; oruby profiling aid)

package regexp

import (
	"fmt"
	"os"
	"sort"
	"sync"
	"time"
)

type reStatRow struct {
	n, ns, bytes uint64
	engine       string
}

var (
	reStatMu  sync.Mutex
	reStatTab = map[string]*reStatRow{}
	reStatN   uint64
	reStatOut = os.Getenv("ORUBY_RESTAT")
)

func reStatStart() time.Time {
	if reStatOut == "" {
		return time.Time{}
	}
	return time.Now()
}

func (r *Regexp) reStatDone(t0 time.Time, op string, subject int) {
	if reStatOut == "" {
		return
	}
	d := uint64(time.Since(t0))
	reStatMu.Lock()
	k := op + "\t" + r.source
	e := reStatTab[k]
	if e == nil {
		e = &reStatRow{engine: fmt.Sprintf("%T", r.engine)}
		reStatTab[k] = e
	}
	e.n++
	e.ns += d
	e.bytes += uint64(subject)
	reStatN++
	dump := reStatN%50000 == 0
	var rows []struct {
		k string
		e reStatRow
	}
	if dump {
		for k, e := range reStatTab {
			rows = append(rows, struct {
				k string
				e reStatRow
			}{k, *e})
		}
	}
	reStatMu.Unlock()
	if !dump {
		return
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].e.ns > rows[j].e.ns })
	f, err := os.Create(reStatOut + ".tmp")
	if err != nil {
		return
	}
	fmt.Fprintf(f, "#searches\t%d\n", reStatN)
	for _, r := range rows {
		fmt.Fprintf(f, "%d\t%d\t%d\t%s\t%q\n", r.e.n, r.e.ns, r.e.bytes, r.e.engine, r.k)
	}
	f.Close()
	os.Rename(reStatOut+".tmp", reStatOut)
}
