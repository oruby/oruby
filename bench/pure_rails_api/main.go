//go:build oruby_pure

package main

import (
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

var railsGemLibs = []string{
	"activesupport-8.1.4.1",
	"activemodel-8.1.4.1",
	"activerecord-8.1.4.1",
	"actionpack-8.1.4.1",
	"actionview-8.1.4.1",
	"rack-3.2.8",
	"rack-session-2.1.2",
	"rack-test-2.3.0",
	"rackup-2.3.1",
	"i18n-1.15.2",
	"tzinfo-2.0.6",
	"concurrent-ruby-1.3.8",
	"rails-html-sanitizer-1.7.2",
	"rails-dom-testing-2.3.0",
	"loofah-2.25.3",
	"crass-1.0.8",
}

func resolveLoadPaths(gemsDir string) ([]string, error) {
	var loadPaths []string
	for _, g := range railsGemLibs {
		lib := filepath.Join(gemsDir, g, "lib")
		if _, err := os.Stat(lib); err == nil {
			loadPaths = append(loadPaths, lib)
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

func initSchema(comp pure.EvalCompiler, loadPaths []string, dbPath string) error {
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(comp)
	setupARPureLoader(mrb, loadPaths)

	schemaScript := railsAPIPrelude + fmt.Sprintf(`
require "active_support"
require "active_support/core_ext/object/blank"
require "active_model"
require "active_record"

ActiveRecord::Base.logger = nil
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: %q, pool: 32, timeout: 5000)
ActiveRecord::Schema.define do
  create_table :posts do |t|
    t.string :title, null: false
    t.text :body
    t.timestamps
  end
end

class Post < ActiveRecord::Base
end

20.times do |i|
  Post.create!(title: "seed-#{i}", body: "hello-#{i}")
end
`, dbPath)

	if _, err := mrb.EvalString(schemaScript, "rails_schema.rb", 1, mrb.TopSelf(), mrb.ObjectClass()); err != nil {
		if re, ok := err.(*pure.RubyError); ok {
			bt := mrb.Call(re.Exception(), "backtrace")
			return fmt.Errorf("%w\nbacktrace: %s", err, mrb.Call(bt, "inspect").String())
		}
		return err
	}
	return nil
}

func benchRoute(baseURL, method, path string, conc int, dur time.Duration) {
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
	fmt.Printf("%-4s %-14s c=%-2d: %7d reqs in %s (%9.1f req/s) | p50=%5dus p99=%6dus | err=%d\n",
		method, path, conc, n, elapsed.Round(time.Millisecond), float64(n)/elapsed.Seconds(), p50, p99, errs.Load())
}

func runBenchSuite(base string, dur time.Duration) {
	for _, c := range []int{1, 8, 32} {
		benchRoute(base, "GET", "/health", c, dur)
	}
	for _, c := range []int{1, 8, 32} {
		benchRoute(base, "GET", "/posts", c, dur)
	}
	for _, c := range []int{1, 8, 32} {
		benchRoute(base, "GET", "/posts/1", c, dur)
	}
	for _, c := range []int{1, 8, 32} {
		benchRoute(base, "POST", "/posts", c, dur)
	}
}

func main() {
	home, _ := os.UserHomeDir()
	defaultGemsDir := filepath.Join(home, ".local", "share", "mise", "installs", "ruby", "4.0.10", "lib", "ruby", "gems", "4.0.0", "gems")

	bench := flag.Bool("bench", false, "run self-contained Rails 8.1 JSON API benchmark")
	target := flag.String("target", "", "run HTTP benchmark against an external target URL (e.g. http://127.0.0.1:9299)")
	workers := flag.Int("workers", runtime.GOMAXPROCS(0), "number of pooled pure.MrbState workers")
	dur := flag.Duration("dur", 1500*time.Millisecond, "duration per route/concurrency level")
	orubyc := flag.String("orubyc", "../../bin/orubyc", "path to orubyc compiler")
	gemsDir := flag.String("gems-dir", defaultGemsDir, "path to Rails 8.1 gems directory")
	appPath := flag.String("app", "ruby/app.rb", "path to shared Rails app.rb")
	addr := flag.String("addr", ":8080", "listen address")
	flag.Parse()

	if *target != "" {
		base := strings.TrimRight(*target, "/")
		fmt.Printf("target=%s benchmark (GOMAXPROCS=%d, dur=%s)\n", base, runtime.GOMAXPROCS(0), *dur)
		runBenchSuite(base, *dur)
		return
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

	tmpDir, err := os.MkdirTemp("", "pure-rails-api-*")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)
	dbPath := filepath.Join(tmpDir, "rails_api.sqlite3")
	if err := os.Setenv("RAILS_BENCH_DB", dbPath); err != nil {
		log.Fatal(err)
	}

	comp := pure.NewSubprocessEvalCompiler(*orubyc)
	defer comp.Close()

	tBoot := time.Now()
	if err := initSchema(comp, loadPaths, dbPath); err != nil {
		log.Fatalf("initSchema: %v", err)
	}

	bootScript := railsAPIPrelude + "\n" + string(appSrc)
	pool, err := rack.NewPurePool(*workers, func(mrb *pure.MrbState) (pure.Value, error) {
		mrb.SetEvalCompiler(comp)
		setupARPureLoader(mrb, loadPaths)
		return mrb.EvalString(bootScript, absAppPath, 1, mrb.TopSelf(), mrb.ObjectClass())
	})
	if err != nil {
		log.Fatalf("NewPurePool: %v", err)
	}
	defer pool.Close()
	bootElapsed := time.Since(tBoot)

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
		fmt.Printf("pure_rails_api benchmark (GOMAXPROCS=%d, workers=%d, boot=%s, dur=%s)\n",
			runtime.GOMAXPROCS(0), *workers, bootElapsed.Round(time.Millisecond), *dur)
		runBenchSuite(base, *dur)
		return
	}

	log.Printf("listening on %s with %d pure.MrbState workers (boot=%s)", *addr, *workers, bootElapsed.Round(time.Millisecond))
	log.Fatal(http.ListenAndServe(*addr, pool))
}
