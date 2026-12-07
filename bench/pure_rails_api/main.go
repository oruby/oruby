//go:build oruby_pure

package main

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/oruby/oruby/gem/rack"
	_ "github.com/oruby/oruby/gem/stdlib"
	_ "github.com/oruby/oruby/goext/sqlite3"
	"github.com/oruby/oruby/pure"
)

const railsAPIPrelude = `
module Nokogiri
  VERSION = "1.19.7"
  def self.uses_gumbo?; false; end
  module XML
    class Node; end
    class Document < Node; end
    class DocumentFragment < Node; end
    class Element < Node; end
    class Text < Node; end
    class CDATA < Text; end
    class Comment < Node; end
    module SAX
      class Document; end
    end
  end
  module HTML4
    class Document < XML::Document; end
    class DocumentFragment < XML::DocumentFragment; end
  end
  HTML = HTML4
end
$LOADED_FEATURES << "nokogiri.rb" if defined?($LOADED_FEATURES)
def (Kernel).require_with_nokogiri_stub(name); end

module Gem
  class Version
    include Comparable
    def initialize(v)
      @version = v.to_s
      @segments = @version.split(".").map(&:to_i)
    end
    def self.new(v); v.is_a?(self) ? v : super; end
    def to_s; @version; end
    def <=>(other)
      other = Version.new(other) unless other.is_a?(Version)
      @segments <=> other.instance_variable_get(:@segments)
    end
  end
  def self.path; []; end
  def self.dir; ""; end
  def self.default_dir; ""; end
  def self.loaded_specs; {}; end
end
def gem(*); true; end
`

const railsErubiGem = "erubi-1.13.1"

//go:embed gems.txt
var railsGemList string

func resolveLoadPaths(gemsDir string) ([]string, error) {
	var loadPaths []string
	for _, g := range strings.Fields(railsGemList) {
		lib := filepath.Join(gemsDir, g, "lib")
		if _, err := os.Stat(lib); err == nil {
			loadPaths = append(loadPaths, lib)
		} else if g == railsErubiGem {
			return nil, fmt.Errorf("Rails ERB needs %s: %w", g, err)
		}
	}
	if len(loadPaths) < 6 {
		return nil, fmt.Errorf("Rails 8.1 gems not found under %s (found %d)", gemsDir, len(loadPaths))
	}
	return loadPaths, nil
}

func setupARPureLoader(mrb *pure.MrbState, loadPaths []string) {
	lpVals := make([]pure.Value, len(loadPaths))
	for i, p := range loadPaths {
		lpVals[i] = mrb.StringValue(p)
	}
	lpAry := mrb.AryNewFromValues(lpVals...)
	mrb.SetGV("$LOAD_PATH", lpAry)
	mrb.SetGV("$:", lpAry)

	loaded := map[string]bool{}
	var currentFile string

	var loadFile func(req string, relDir string) (bool, error)
	loadFile = func(req string, relDir string) (bool, error) {
		if loaded[req] {
			return false, nil
		}
		if req == "nokogiri" && mrb.ClassDefined("Nokogiri") {
			loaded[req] = true
			return false, nil
		}
		var candidates []string
		if relDir != "" {
			candidates = append(candidates, filepath.Join(relDir, req))
			if !strings.HasSuffix(req, ".rb") {
				candidates = append(candidates, filepath.Join(relDir, req+".rb"))
			}
		} else if filepath.IsAbs(req) {
			candidates = append(candidates, req)
			if !strings.HasSuffix(req, ".rb") {
				candidates = append(candidates, req+".rb")
			}
		} else {
			for _, lp := range loadPaths {
				candidates = append(candidates, filepath.Join(lp, req))
				if !strings.HasSuffix(req, ".rb") {
					candidates = append(candidates, filepath.Join(lp, req+".rb"))
				}
			}
		}
		for _, p := range candidates {
			st, err := os.Stat(p)
			if err == nil && !st.IsDir() {
				abs, _ := filepath.Abs(p)
				if loaded[abs] {
					return false, nil
				}
				loaded[abs] = true
				loaded[req] = true
				src, err := os.ReadFile(abs)
				if err != nil {
					return false, err
				}
				if traceLoad {
					fmt.Fprintf(os.Stderr, "load (source): %s\n", abs)
				}
				prevFile := currentFile
				currentFile = abs
				_, err = mrb.EvalString(string(src), abs, 1, mrb.TopSelf(), mrb.ObjectClass())
				currentFile = prevFile
				if err != nil {
					return false, err
				}
				return true, nil
			}
		}
		ok, err := mrb.Require(req)
		if err == nil {
			loaded[req] = true
		}
		return ok, err
	}

	k := mrb.KernelModule()
	mrb.DefineModuleFunctionV(k, "require", func(mrb *pure.MrbState, _ pure.Value) pure.Value {
		req := mrb.GetArgsFirst().String()
		ok, err := loadFile(req, "")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return pure.BoolValue(ok)
	}, pure.ArgsReq(1))
	mrb.DefineModuleFunctionV(k, "require_relative", func(mrb *pure.MrbState, _ pure.Value) pure.Value {
		req := mrb.GetArgsFirst().String()
		dir := ""
		if currentFile != "" {
			dir = filepath.Dir(currentFile)
		}
		ok, err := loadFile(req, dir)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return pure.BoolValue(ok)
	}, pure.ArgsReq(1))
}

// seedFixture creates the benchmark database directly. A deployed process
// can instead start with a database provisioned by Rails migrations.
func seedFixture(path string) error {
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`CREATE TABLE posts (
		id integer PRIMARY KEY AUTOINCREMENT NOT NULL,
		title varchar NOT NULL,
		body text,
		created_at datetime(6) NOT NULL,
		updated_at datetime(6) NOT NULL
	)`); err != nil {
		return err
	}
	timestamp := time.Now().UTC().Format("2006-01-02 15:04:05.000000")
	for i := 0; i < 20; i++ {
		if _, err := tx.Exec("INSERT INTO posts (title, body, created_at, updated_at) VALUES (?, ?, ?, ?)",
			fmt.Sprintf("seed-%d", i), fmt.Sprintf("hello-%d", i), timestamp, timestamp); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func writeEvalCache(path string, compiler *pure.SubprocessEvalCompiler) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".eval-cache-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	writeErr := compiler.WriteCache(tmp)
	closeErr := tmp.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}

func restoreEvalCache(path string, compiler *pure.SubprocessEvalCompiler) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	return compiler.RestoreCache(f)
}

type scopedEvalCompiler interface {
	pure.EvalCompiler
	CompileWithLocals(string, string, int, [][]string) ([]byte, error)
}

// compiledTemplateCheck lets a smoke run prove that Action View's templates
// reached generated Go code, even when other Rails evals use bytecode.
type compiledTemplateCheck struct{ scopedEvalCompiler }

func (c compiledTemplateCheck) Compile(src, file string, line int) ([]byte, error) {
	if strings.HasSuffix(file, ".erb") {
		return nil, fmt.Errorf("missing compiled ERB method: %s", file)
	}
	return c.scopedEvalCompiler.Compile(src, file, line)
}

func (c compiledTemplateCheck) CompileWithLocals(src, file string, line int, locals [][]string) ([]byte, error) {
	if strings.HasSuffix(file, ".erb") {
		return nil, fmt.Errorf("missing compiled ERB method: %s", file)
	}
	return c.scopedEvalCompiler.CompileWithLocals(src, file, line, locals)
}

func serveTraining(addr string, handler http.Handler) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server := &http.Server{Addr: addr, Handler: handler}
	stopped := make(chan error, 1)
	go func() {
		<-ctx.Done()
		drain, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		stopped <- server.Shutdown(drain)
	}()
	err := server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return <-stopped
	}
	return err
}

func benchRoute(baseURL, method, path string, conc int, dur time.Duration, cpuProf, memProf string) {
	tr := &http.Transport{MaxIdleConns: conc * 2, MaxIdleConnsPerHost: conc * 2}
	client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
	url := baseURL + path

	doReq := func() (*http.Response, error) {
		if method == "POST" {
			return client.Post(url, "application/json", strings.NewReader(`{"title":"bench","body":"hello"}`))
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
		if r.StatusCode >= 400 {
			log.Fatalf("warmup %s %s: status=%d", method, path, r.StatusCode)
		}
	}

	if cpuProf != "" {
		f, err := os.Create(cpuProf)
		if err != nil {
			log.Fatalf("create cpuprofile: %v", err)
		}
		if err := pprof.StartCPUProfile(f); err != nil {
			log.Fatalf("start cpuprofile: %v", err)
		}
		defer func() {
			pprof.StopCPUProfile()
			f.Close()
		}()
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

	if memProf != "" {
		runtime.GC()
		f, err := os.Create(memProf)
		if err != nil {
			log.Fatalf("create memprofile: %v", err)
		}
		if err := pprof.WriteHeapProfile(f); err != nil {
			log.Fatalf("write memprofile: %v", err)
		}
		f.Close()
	}

	var merged []int64
	for _, l := range allLats {
		merged = append(merged, l...)
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i] < merged[j] })
	p50, p95, p99 := int64(0), int64(0), int64(0)
	if len(merged) > 0 {
		p50 = merged[len(merged)*50/100]
		p95 = merged[len(merged)*95/100]
		p99 = merged[len(merged)*99/100]
	}
	n := total.Load()
	fmt.Printf("%-4s %-14s c=%-2d: %7d reqs in %s (%9.1f req/s) | p50=%5dus p95=%5dus p99=%6dus | err=%d\n",
		method, path, conc, n, elapsed.Round(time.Millisecond), float64(n)/elapsed.Seconds(), p50, p95, p99, errs.Load())
}

// recordEvals (BENCH_RECORD_EVALS=file) appends every distinct string eval
// as a JSON line {"src","file","line"}: input for oruby-compiler -evals.
func recordEvals(path string) {
	var mu sync.Mutex
	seen := map[string]bool{}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		log.Fatal(err)
	}
	pure.EvalRecorder = func(src, filename string, line int) {
		key := fmt.Sprintf("%s\x00%d\x00%s", filename, line, src)
		mu.Lock()
		defer mu.Unlock()
		if seen[key] {
			return
		}
		// a file the loader evaluates is not a generated eval
		if b, err := os.ReadFile(filename); err == nil && string(b) == src {
			seen[key] = true
			return
		}
		seen[key] = true
		b, _ := json.Marshal(map[string]any{"src": src, "file": filename, "line": line})
		f.Write(append(b, '\n'))
	}
}

// traceLoad (BENCH_TRACE_LOAD=1) prints the files the loader evaluates
// from source (with -aot: those the compiled bundle does not cover).
var traceLoad = os.Getenv("BENCH_TRACE_LOAD") != ""

// aotBoot runs the AOT-compiled app.rb bundle (main_aot.go, -tags railsaot).
var aotBoot func(*pure.MrbState) (pure.Value, error)

// codeWriter is a ResponseWriter that keeps only the status (the body is
// discarded), so the harness adds little to the allocations it measures.
type codeWriter struct {
	h    http.Header
	code int
	errb []byte // the body of an error response, for diagnostics
}

func (w *codeWriter) Header() http.Header { return w.h }
func (w *codeWriter) Write(b []byte) (int, error) {
	if w.code >= 400 && len(w.errb) < 4096 {
		w.errb = append(w.errb, b...)
	}
	return len(b), nil
}
func (w *codeWriter) WriteHeader(code int) { w.code = code }

// benchInproc drives h.ServeHTTP from conc goroutines for dur, without
// sockets, so a CPU profile shows only the request path (macOS charges
// signal-sampled time to threads leaving syscalls, which hides it over
// loopback HTTP). It reports req/s, wall time per request per goroutine and
// allocations per request.
func benchInproc(h http.Handler, method, path string, conc int, dur time.Duration, cpuProf, memProf string) {
	doReq := func() (int, []byte) {
		var body io.Reader
		if method == "POST" {
			body = strings.NewReader(`{"title":"bench","body":"hello"}`)
		}
		// http.NewRequest, not httptest.NewRequest: that one wraps every
		// request in a 4 KB bufio.Reader, which counted against pure
		req, err := http.NewRequest(method, "http://example.com"+path, body)
		if err != nil {
			log.Fatal(err)
		}
		req.RequestURI, req.RemoteAddr = path, "192.0.2.1:1234"
		if method == "POST" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := &codeWriter{h: http.Header{}, code: http.StatusOK}
		h.ServeHTTP(rec, req)
		return rec.code, rec.errb
	}
	for i := 0; i < 200; i++ {
		if code, errBody := doReq(); code >= 400 {
			log.Fatalf("warmup %s %s: status=%d\n%s", method, path, code, errBody)
		}
	}
	if cpuProf != "" {
		f, err := os.Create(cpuProf)
		if err != nil {
			log.Fatalf("create cpuprofile: %v", err)
		}
		if err := pprof.StartCPUProfile(f); err != nil {
			log.Fatalf("start cpuprofile: %v", err)
		}
		defer func() {
			pprof.StopCPUProfile()
			f.Close()
		}()
	}

	var total, errs atomic.Int64
	pure.CallProfileReset()
	defer func() {
		if *callProfTop > 0 {
			pure.CallProfileDump(os.Stdout, *callProfTop, uint64(max(1, total.Load()+errs.Load())))
		}
	}()

	var ms0, ms1 runtime.MemStats
	runtime.ReadMemStats(&ms0)
	start := time.Now()
	stopAt := start.Add(dur)
	var wg sync.WaitGroup
	for g := 0; g < conc; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Now().Before(stopAt) {
				if code, _ := doReq(); code >= 400 {
					errs.Add(1)
					continue
				}
				total.Add(1)
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)
	runtime.ReadMemStats(&ms1)

	if memProf != "" {
		runtime.GC()
		f, err := os.Create(memProf)
		if err != nil {
			log.Fatalf("create memprofile: %v", err)
		}
		if err := pprof.WriteHeapProfile(f); err != nil {
			log.Fatalf("write memprofile: %v", err)
		}
		f.Close()
	}

	n := total.Load()
	if n == 0 {
		n = 1
	}
	fmt.Printf("%-4s %-14s c=%-2d: %7d reqs in %s (%9.1f req/s) | %6.1fus/req | %6d allocs/req %7d B/req | gc=%d | err=%d\n",
		method, path, conc, total.Load(), elapsed.Round(time.Millisecond), float64(total.Load())/elapsed.Seconds(),
		float64(elapsed.Microseconds())*float64(conc)/float64(n),
		(ms1.Mallocs-ms0.Mallocs)/uint64(n), (ms1.TotalAlloc-ms0.TotalAlloc)/uint64(n),
		ms1.NumGC-ms0.NumGC, errs.Load())
}

// callProfTop, when > 0, prints the top sends per request after each
// in-process run (needs -tags pure_callprof).
var callProfTop = flag.Int("callprof", 0, "with -inproc and -tags pure_callprof: print the top N Ruby sends per request")

func runInprocSuite(h http.Handler, dur time.Duration, routeFilter string, concFilter int, cpuProf, memProf string) {
	routes := [][2]string{
		{"GET", "/health"},
		{"GET", "/posts"},
		{"GET", "/posts/1"},
		{"GET", "/posts_html"},
		{"POST", "/posts"},
	}
	concs := []int{1, 8}
	if concFilter > 0 {
		concs = []int{concFilter}
	}
	for _, rt := range routes {
		if routeFilter != "" && routeFilter != rt[0]+" "+rt[1] {
			continue
		}
		for _, c := range concs {
			benchInproc(h, rt[0], rt[1], c, dur, cpuProf, memProf)
			cpuProf, memProf = "", ""
		}
	}
}

func runBenchSuite(base string, dur time.Duration, routeFilter string, concFilter int, cpuProf, memProf string) {
	routes := [][2]string{
		{"GET", "/health"},
		{"GET", "/posts"},
		{"GET", "/posts/1"},
		{"GET", "/posts_html"},
		{"POST", "/posts"},
	}
	concs := []int{1, 8, 32}
	if concFilter > 0 {
		concs = []int{concFilter}
	}
	for _, rt := range routes {
		if routeFilter != "" && routeFilter != rt[0]+" "+rt[1] {
			continue
		}
		for _, c := range concs {
			benchRoute(base, rt[0], rt[1], c, dur, cpuProf, memProf)
			cpuProf, memProf = "", ""
		}
	}
}

func main() {
	home, _ := os.UserHomeDir()
	defaultGemsDir := filepath.Join(home, ".local", "share", "mise", "installs", "ruby", "4.0.10", "lib", "ruby", "gems", "4.0.0", "gems")

	bench := flag.Bool("bench", false, "run self-contained Rails 8.1 JSON API benchmark")
	target := flag.String("target", "", "run HTTP benchmark against an external target URL (e.g. http://127.0.0.1:9299)")
	workers := flag.Int("workers", runtime.GOMAXPROCS(0), "number of pooled pure.MrbState workers")
	dur := flag.Duration("dur", 1500*time.Millisecond, "duration per route/concurrency level")
	orubyc := flag.String("orubyc", "../../bin/orubyc", "path to orubyc compiler used during development and training")
	evalCache := flag.String("eval-cache", "", "load precompiled eval bytecode and run without orubyc")
	recordCache := flag.String("record-eval-cache", "", "extend the eval cache on completion or graceful server shutdown")
	database := flag.String("db", "", "use a provisioned SQLite database instead of a temporary fixture")
	gemsDir := flag.String("gems-dir", defaultGemsDir, "path to Rails 8.1 gems directory")
	appPath := flag.String("app", "ruby/app.rb", "path to shared Rails app.rb")
	addr := flag.String("addr", ":8080", "listen address")
	routeFilter := flag.String("route", "", "optional single route filter (e.g. 'GET /posts')")
	concFilter := flag.Int("c", 0, "optional single concurrency filter (e.g. 1 or 8)")
	cpuProf := flag.String("cpuprofile", "", "write CPU profile to file during timed window")
	memProf := flag.String("memprofile", "", "write heap profile to file after timed window")
	useAOT := flag.Bool("aot", false, "boot workers from the AOT-compiled Rails bundle (build with -tags railsaot)")
	inproc := flag.Bool("inproc", false, "call the pool's ServeHTTP directly (no sockets): CPU cost of the Rails request path")
	postGoControl := flag.Bool("go-post-control", false, "benchmark a hand-written Go GET /posts/1 alongside the Rails fixture")
	postGoGenerated := flag.Bool("go-post-generated", false, "serve the opted-in GET /posts/1 using the generated projection")
	measureStages := flag.Bool("route-stages", false, "with -inproc, time Rack dispatch and the Rails projection")
	flag.Parse()
	directPost := *postGoControl || *postGoGenerated
	if *postGoControl && *postGoGenerated {
		log.Fatal("select one direct posts endpoint")
	}
	if directPost && (!*useAOT || os.Getenv("RAILS_BENCH_MODE") != "projection-endpoint") {
		log.Fatal("direct posts endpoints require -aot and RAILS_BENCH_MODE=projection-endpoint")
	}
	if *postGoGenerated && prepareGeneratedPost == nil {
		log.Fatal("-go-post-generated needs a build with the generated Rails and projection code")
	}

	if *target != "" {
		base := strings.TrimRight(*target, "/")
		fmt.Printf("target=%s benchmark (GOMAXPROCS=%d, dur=%s)\n", base, runtime.GOMAXPROCS(0), *dur)
		runBenchSuite(base, *dur, *routeFilter, *concFilter, *cpuProf, *memProf)
		return
	}
	var stages *routeStages
	if *measureStages {
		if !*inproc || directPost || os.Getenv("RAILS_BENCH_MODE") != "projection-endpoint" || os.Getenv("IBIS_JSON") != "1" {
			log.Fatal("-route-stages requires -inproc, RAILS_BENCH_MODE=projection-endpoint and IBIS_JSON=1")
		}
		if err := os.Setenv("BENCH_ROUTE_STAGES", "1"); err != nil {
			log.Fatal(err)
		}
		stages = new(routeStages)
	}

	loadPaths, err := resolveLoadPaths(*gemsDir)
	if err != nil {
		log.Fatal(err)
	}
	appSrc, err := os.ReadFile(*appPath)
	if err != nil {
		log.Fatalf("read app %s: %v", *appPath, err)
	}
	absAppPath, _ := filepath.Abs(*appPath)

	if *recordCache != "" && *evalCache != "" {
		log.Fatal("-record-eval-cache cannot be combined with -eval-cache")
	}
	var comp pure.EvalCompiler
	if *evalCache != "" {
		cache, err := os.Open(*evalCache)
		if err != nil {
			log.Fatal(err)
		}
		comp, err = pure.ReadEvalCache(cache)
		_ = cache.Close()
		if err != nil {
			log.Fatal(err)
		}
	} else {
		subprocess := pure.NewSubprocessEvalCompiler(*orubyc)
		defer subprocess.Close()
		comp = subprocess
		if *recordCache != "" {
			if err := restoreEvalCache(*recordCache, subprocess); err != nil {
				log.Fatalf("restore eval cache: %v", err)
			}
			defer func() {
				if err := writeEvalCache(*recordCache, subprocess); err != nil {
					log.Fatalf("write eval cache: %v", err)
				}
			}()
		}
	}

	if os.Getenv("BENCH_EXPECT_COMPILED_TEMPLATES") == "1" {
		comp = compiledTemplateCheck{comp.(scopedEvalCompiler)}
	}
	tBoot := time.Now()
	dbPath := *database
	if dbPath == "" {
		tmpDir, err := os.MkdirTemp("", "pure-rails-api-*")
		if err != nil {
			log.Fatal(err)
		}
		defer os.RemoveAll(tmpDir)
		dbPath = filepath.Join(tmpDir, "rails_api.sqlite3")
		if err := seedFixture(dbPath); err != nil {
			log.Fatalf("seed fixture: %v", err)
		}
	} else if _, err := os.Stat(dbPath); err != nil {
		log.Fatalf("open provisioned database: %v", err)
	}
	if err := os.Setenv("RAILS_BENCH_DB", dbPath); err != nil {
		log.Fatal(err)
	}

	if p := os.Getenv("BENCH_RECORD_EVALS"); p != "" {
		// the workers' evals only (with -aot: the file names they get there)
		recordEvals(p)
	}
	bootScript := railsAPIPrelude + "\n" + string(appSrc)
	if *useAOT && aotBoot == nil {
		log.Fatal("-aot needs a build with -tags railsaot (and the generated railsaot/ package)")
	}
	pool, err := rack.NewPurePool(*workers, func(mrb *pure.MrbState) (pure.Value, error) {
		if stages != nil {
			stages.register(mrb)
		}
		mrb.SetEvalCompiler(comp)
		setupARPureLoader(mrb, loadPaths)
		if *useAOT {
			// the stubs, then the compiled app.rb and the Rails files it requires
			if _, err := mrb.EvalString(railsAPIPrelude, "prelude.rb", 1, mrb.TopSelf(), mrb.ObjectClass()); err != nil {
				return pure.NilValue(), err
			}
			v, err := aotBoot(mrb)
			if re, ok := err.(*pure.RubyError); ok {
				bt := mrb.Call(re.Exception(), "backtrace")
				err = fmt.Errorf("%w\nbacktrace: %s", err, mrb.Call(bt, "inspect").String())
			}
			if err == nil && directPost {
				err = checkDirectPostApp(mrb, v)
			}
			return v, err
		}
		return mrb.EvalString(bootScript, absAppPath, 1, mrb.TopSelf(), mrb.ObjectClass())
	})
	if err != nil {
		log.Fatalf("NewPurePool: %v", err)
	}
	defer pool.Close()
	var handler http.Handler = pool
	if stages != nil {
		stages.pool = pool
		handler = stages
		defer stages.report()
	}
	if directPost {
		db, err := openPostControlDB(dbPath)
		if err != nil {
			log.Fatal(err)
		}
		defer db.Close()
		db.SetMaxOpenConns(*workers)
		prepare := preparePostControl
		if *postGoGenerated {
			prepare = prepareGeneratedPost
		}
		control, err := prepare(db, handler)
		if err != nil {
			log.Fatal(err)
		}
		defer control.stmt.Close()
		handler = control
	}
	bootElapsed := time.Since(tBoot)

	if *inproc {
		fmt.Printf("pure_rails_api in-process benchmark (GOMAXPROCS=%d, workers=%d, boot=%s, dur=%s)\n",
			runtime.GOMAXPROCS(0), *workers, bootElapsed.Round(time.Millisecond), *dur)
		runInprocSuite(handler, *dur, *routeFilter, *concFilter, *cpuProf, *memProf)
		return
	}

	if *bench {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Fatal(err)
		}
		srv := &http.Server{Handler: handler}
		go func() {
			if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
				log.Printf("serve: %v", err)
			}
		}()
		defer srv.Close()

		base := "http://" + ln.Addr().String()
		fmt.Printf("pure_rails_api benchmark (GOMAXPROCS=%d, workers=%d, boot=%s, dur=%s)\n",
			runtime.GOMAXPROCS(0), *workers, bootElapsed.Round(time.Millisecond), *dur)
		runBenchSuite(base, *dur, *routeFilter, *concFilter, *cpuProf, *memProf)
		return
	}

	log.Printf("listening on %s with %d pure.MrbState workers (boot=%s)", *addr, *workers, bootElapsed.Round(time.Millisecond))
	if *recordCache != "" {
		if err := serveTraining(*addr, handler); err != nil {
			log.Fatal(err)
		}
		return
	}
	log.Fatal(http.ListenAndServe(*addr, handler))
}
