//go:build oruby_pure

package main

import (
	_ "embed"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "github.com/oruby/oruby/gem/json"
	"github.com/oruby/oruby/gem/rack"
	_ "github.com/oruby/oruby/goext/sqlite3"
	"github.com/oruby/oruby/pure"
)

//go:embed app.mrb
var appMrb []byte

func initSchema(dbPath string) error {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("sqlite3"); err != nil {
		return err
	}
	dbCls, _ := mrb.ConstGet(mrb.ModuleGet("SQLite3"), mrb.Intern("Database"))
	db, err := mrb.Funcall(dbCls, "new", mrb.StrNew(dbPath))
	if err != nil {
		return err
	}
	if _, err := mrb.Funcall(db, "execute_batch", mrb.StrNew(`
		CREATE TABLE IF NOT EXISTS posts (id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL);
	`)); err != nil {
		_, _ = mrb.Funcall(db, "close")
		return err
	}
	for i := 0; i < 20; i++ {
		if _, err := mrb.Funcall(db, "execute", mrb.StrNew("INSERT INTO posts (title) VALUES (?)"),
			mrb.AryNewFromValues(mrb.StrNew(fmt.Sprintf("seed-%d", i)))); err != nil {
			_, _ = mrb.Funcall(db, "close")
			return err
		}
	}
	_, _ = mrb.Funcall(db, "close")
	return nil
}

func benchRoute(baseURL, method, path string, conc int, dur time.Duration) {
	tr := &http.Transport{MaxIdleConns: conc * 2, MaxIdleConnsPerHost: conc * 2}
	client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
	url := baseURL + path

	doReq := func() (*http.Response, error) {
		if method == "POST" {
			return client.Post(url, "application/json", strings.NewReader("{}"))
		}
		return client.Get(url)
	}

	for i := 0; i < 100; i++ {
		r, err := doReq()
		if err != nil {
			log.Fatalf("warmup %s %s: %v", method, path, err)
		}
		_, _ = io.Copy(io.Discard, r.Body)
		r.Body.Close()
	}

	var total, errs atomic.Int64
	var latMu sync.Mutex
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
				r, err := doReq()
				if err != nil {
					errs.Add(1)
					continue
				}
				_, _ = io.Copy(io.Discard, r.Body)
				r.Body.Close()
				if r.StatusCode >= 400 {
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
	fmt.Printf("%-4s %-14s c=%-2d: %7d reqs in %s (%9.1f req/s) | p50=%4dus p99=%5dus | err=%d\n",
		method, path, conc, n, elapsed.Round(time.Millisecond), float64(n)/elapsed.Seconds(), p50, p99, errs.Load())
}

func main() {
	bench := flag.Bool("bench", false, "run self-contained Rack+SQLite3+SharedCache benchmark")
	workers := flag.Int("workers", runtime.GOMAXPROCS(0), "number of pooled pure.MrbState workers")
	addr := flag.String("addr", ":8080", "listen address")
	flag.Parse()

	tmpDir, err := os.MkdirTemp("", "pure-rack-sqlite-*")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)
	dbPath := filepath.Join(tmpDir, "app.db")
	if err := initSchema(dbPath); err != nil {
		log.Fatalf("initSchema: %v", err)
	}
	cacheName := fmt.Sprintf("rack-sqlite-%d", time.Now().UnixNano())

	pool, err := rack.NewPurePool(*workers, func(mrb *pure.MrbState) (pure.Value, error) {
		if _, err := mrb.LoadIrepBytes(appMrb); err != nil {
			return pure.NilValue(), err
		}
		appCls := mrb.ClassGet("RackSQLiteApp").Value()
		return mrb.Funcall(appCls, "new", mrb.StrNew(dbPath), mrb.StrNew(cacheName))
	})
	if err != nil {
		log.Fatalf("NewPurePool: %v", err)
	}
	defer pool.Close()

	if *bench {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Fatal(err)
		}
		srv := &http.Server{Handler: pool}
		go func() {
			if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
				log.Printf("serve: %v", err)
			}
		}()
		defer srv.Close()

		base := "http://" + ln.Addr().String()
		fmt.Printf("pure_rack_sqlite benchmark (GOMAXPROCS=%d, workers=%d)\n", runtime.GOMAXPROCS(0), *workers)
		for _, c := range []int{1, 8, 32} {
			benchRoute(base, "GET", "/health", c, 1500*time.Millisecond)
		}
		for _, c := range []int{1, 8, 32} {
			benchRoute(base, "GET", "/posts/cached", c, 1500*time.Millisecond)
		}
		for _, c := range []int{1, 8, 32} {
			benchRoute(base, "GET", "/posts", c, 1500*time.Millisecond)
		}
		for _, c := range []int{1, 8} {
			benchRoute(base, "POST", "/posts", c, 1500*time.Millisecond)
		}
		return
	}

	log.Printf("listening on %s with %d pure.MrbState workers", *addr, *workers)
	log.Fatal(http.ListenAndServe(*addr, pool))
}
