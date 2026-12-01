//go:build oruby_pure

package rack_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/oruby/oruby/gem/rack"
	"github.com/oruby/oruby/pure"
)

func TestPurePoolConcurrentRackWithSharedCache(t *testing.T) {
	orubyc := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	sub := pure.NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()

	cacheName := fmt.Sprintf("rack-pool-%d", time.Now().UnixNano())
	pool, err := rack.NewPurePool(4, func(mrb *pure.MrbState) (pure.Value, error) {
		mrb.SetEvalCompiler(sub)
		return mrb.EvalString(fmt.Sprintf(`
			cache = ORuby::SharedCache.new(%q, max_entries: 128)
			lambda do |env|
				path = env["PATH_INFO"]
				if path == "/set"
					cache.set("greeting", "hello-from-shared-cache")
					[200, { "content-type" => "text/plain" }, ["ok"]]
				else
					val = cache.get("greeting") || "miss"
					[200, { "content-type" => "text/plain" }, [val]]
				end
			end
		`, cacheName), "rack_app.rb", 1, mrb.TopSelf(), nil)
	})
	if err != nil {
		t.Fatalf("NewPurePool: %v", err)
	}
	defer pool.Close()

	srv := httptest.NewServer(pool)
	defer srv.Close()

	// Seed shared cache via one worker
	res, err := http.Get(srv.URL + "/set")
	if err != nil {
		t.Fatalf("GET /set: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("GET /set status=%d", res.StatusCode)
	}

	// Hit /get concurrently across 8 goroutines & 4 pooled MrbStates under -race
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 15; i++ {
				r, err := http.Get(srv.URL + "/get")
				if err != nil {
					errs <- err
					return
				}
				b, _ := io.ReadAll(r.Body)
				r.Body.Close()
				if r.StatusCode != 200 || string(b) != "hello-from-shared-cache" {
					errs <- fmt.Errorf("unexpected response: status=%d body=%q", r.StatusCode, string(b))
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}
