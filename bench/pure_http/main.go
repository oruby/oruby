//go:build oruby_pure

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oruby/oruby/bench/pure_http/app"
	_ "github.com/oruby/oruby/gem/digest"
	_ "github.com/oruby/oruby/gem/json"
	"github.com/oruby/oruby/pure"
)

type worker struct {
	mrb       *pure.MrbState
	handleSym pure.MrbSym
}

type pool struct {
	ch chan *worker
}

func newPool(n int) (*pool, error) {
	if n < 1 {
		n = 1
	}
	p := &pool{ch: make(chan *worker, n)}
	for i := 0; i < n; i++ {
		mrb := pure.Open()
		if _, err := app.Run(mrb); err != nil {
			mrb.Close()
			return nil, fmt.Errorf("worker %d init: %w", i, err)
		}
		p.ch <- &worker{
			mrb:       mrb,
			handleSym: mrb.Intern("handle_request"),
		}
	}
	return p, nil
}

func (p *pool) close() {
	close(p.ch)
	for w := range p.ch {
		w.mrb.Close()
	}
}

func (p *pool) handler() http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		w := <-p.ch
		res, err := w.mrb.FuncallArgv(w.mrb.TopSelf(), w.handleSym, []pure.Value{
			w.mrb.StrNew(r.Method),
			w.mrb.StrNew(r.URL.Path),
			w.mrb.StrNew(id),
		}, nil)
		var body []byte
		if err == nil {
			body = []byte(res.String())
		}
		p.ch <- w
		if err != nil {
			http.Error(rw, err.Error(), http.StatusInternalServerError)
			return
		}
		rw.Header().Set("Content-Type", "application/json")
		rw.WriteHeader(http.StatusOK)
		_, _ = rw.Write(body)
	})
}

func benchInproc(w *worker, dur time.Duration) {
	mrb := w.mrb
	mSym := mrb.StrNew("GET")
	pSym := mrb.StrNew("/items/42")
	idSym := mrb.StrNew("42")
	args := []pure.Value{mSym, pSym, idSym}

	// Warmup
	for i := 0; i < 1000; i++ {
		if _, err := mrb.FuncallArgv(mrb.TopSelf(), w.handleSym, args, nil); err != nil {
			log.Fatalf("inproc warmup: %v", err)
		}
	}

	var n int64
	start := time.Now()
	deadline := start.Add(dur)
	for time.Now().Before(deadline) {
		for i := 0; i < 100; i++ {
			if _, err := mrb.FuncallArgv(mrb.TopSelf(), w.handleSym, args, nil); err != nil {
				log.Fatalf("inproc bench: %v", err)
			}
		}
		n += 100
	}
	elapsed := time.Since(start)
	fmt.Printf("inproc  1-worker: %8d calls in %s (%9.1f calls/s)\n", n, elapsed.Round(time.Millisecond), float64(n)/elapsed.Seconds())
}

func benchHTTP(addr string, conc int, dur time.Duration) {
	tr := &http.Transport{
		MaxIdleConns:        conc * 2,
		MaxIdleConnsPerHost: conc,
		MaxConnsPerHost:     conc,
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
	url := fmt.Sprintf("http://%s/items/42?id=42", addr)

	// Verify sample response
	resp, err := client.Get(url)
	if err != nil {
		log.Fatalf("sample GET: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Fatalf("sample status %d: %s", resp.StatusCode, body)
	}
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		log.Fatalf("invalid JSON %q: %v", body, err)
	}

	// Warmup
	for i := 0; i < 200; i++ {
		r, err := client.Get(url)
		if err != nil {
			log.Fatalf("warmup GET: %v", err)
		}
		_, _ = io.Copy(io.Discard, r.Body)
		r.Body.Close()
	}

	runtime.GC()
	var msBefore, msAfter runtime.MemStats
	runtime.ReadMemStats(&msBefore)

	var total atomic.Int64
	var errs atomic.Int64
	latMu := sync.Mutex{}
	allLats := make([][]int64, conc)

	start := time.Now()
	stopAt := start.Add(dur)
	var wg sync.WaitGroup
	for g := 0; g < conc; g++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			lats := make([]int64, 0, 8192)
			for time.Now().Before(stopAt) {
				t0 := time.Now()
				r, err := client.Get(url)
				if err != nil {
					errs.Add(1)
					continue
				}
				_, _ = io.Copy(io.Discard, r.Body)
				r.Body.Close()
				if r.StatusCode != http.StatusOK {
					errs.Add(1)
					continue
				}
				lats = append(lats, time.Since(t0).Microseconds())
				total.Add(1)
			}
			latMu.Lock()
			allLats[idx] = lats
			latMu.Unlock()
		}(g)
	}
	wg.Wait()
	elapsed := time.Since(start)
	runtime.ReadMemStats(&msAfter)

	var merged []int64
	for _, l := range allLats {
		merged = append(merged, l...)
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i] < merged[j] })
	p50, p99 := int64(0), int64(0)
	if len(merged) > 0 {
		p50 = merged[len(merged)*50/100]
		p99 = merged[len(merged)*99/100]
	}

	n := total.Load()
	rps := float64(n) / elapsed.Seconds()
	fmt.Printf("http c=%-2d: %8d reqs in %s (%9.1f req/s) | p50=%4dus p99=%5dus | err=%d | alloc=%.1fMB sys=%.1fMB gc=%d\n",
		conc, n, elapsed.Round(time.Millisecond), rps, p50, p99, errs.Load(),
		float64(msAfter.Alloc)/(1024*1024),
		float64(msAfter.Sys)/(1024*1024),
		msAfter.NumGC-msBefore.NumGC)
}

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	workers := flag.Int("workers", runtime.GOMAXPROCS(0), "number of pooled pure.MrbState workers")
	bench := flag.Bool("bench", false, "run self-contained HTTP + in-proc benchmark")
	flag.Parse()

	p, err := newPool(*workers)
	if err != nil {
		log.Fatal(err)
	}
	defer p.close()

	if *bench {
		fmt.Printf("pure_http benchmark (GOMAXPROCS=%d, workers=%d)\n", runtime.GOMAXPROCS(0), *workers)
		w := <-p.ch
		benchInproc(w, 2*time.Second)
		p.ch <- w

		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Fatal(err)
		}
		srv := &http.Server{Handler: p.handler()}
		go func() {
			if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
				log.Printf("serve: %v", err)
			}
		}()
		defer srv.Close()

		for _, c := range []int{1, 8, 32} {
			benchHTTP(ln.Addr().String(), c, 2*time.Second)
		}
		return
	}

	log.Printf("listening on %s with %d pure.MrbState workers", *addr, *workers)
	log.Fatal(http.ListenAndServe(*addr, p.handler()))
}
