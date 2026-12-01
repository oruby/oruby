//go:build !oruby_pure

package rack_test

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/oruby/oruby"
	_ "github.com/oruby/oruby/gem/core_ext"
	_ "github.com/oruby/oruby/gem/io"
	_ "github.com/oruby/oruby/gem/load"
	"github.com/oruby/oruby/gem/rack"
	_ "github.com/oruby/oruby/gem/stdlib"
)

func TestORubyRackAdapter(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	portVal, err := mrb.Eval(`
		require "oruby/rack"

		app = lambda do |env|
			case env["PATH_INFO"]
			when "/mutate"
				env.fetch("SCRIPT_NAME").replace("/previous")
				env.fetch("rack.url_scheme").replace("https")
				env.fetch("rack.version").replace([0])
				[200, {}, ["mutated"]]
			when "/environment"
				[200, {}, [[env.fetch("SCRIPT_NAME"), env.fetch("rack.url_scheme"), env.fetch("rack.version").join(".")].join(":")]]
			when "/echo"
				body = env["rack.input"].read
				[
					201,
					{
						"content-type" => "text/plain",
						"x-method" => env["REQUEST_METHOD"],
						"x-query" => env["QUERY_STRING"],
						"x-custom" => env["HTTP_X_CUSTOM"].to_s,
						"set-cookie" => ["a=1", "b=2"],
					},
					["echo:", body]
				]
			when "/stream"
				streamer = lambda do |stream|
					stream.write("chunk1-")
					stream.write("chunk2")
				end
				[200, { "content-type" => "text/plain" }, streamer]
			else
				closed = false
				enum_body = Object.new
				enum_body.define_singleton_method(:each) { |&b| b.call("hello rack") }
				enum_body.define_singleton_method(:close) { closed = true }
				[200, { "content-type" => "text/plain", "x-multi" => "v1\nv2" }, enum_body]
			end
		end

		$rack_srv = ORuby::Rack::Server.new(app, host: "127.0.0.1", port: 0)
		$rack_srv.start
		$rack_srv.port
	`)
	if err != nil {
		t.Fatalf("failed to start ORuby::Rack::Server: %v", err)
	}
	defer func() {
		_, _ = mrb.Eval(`$rack_srv.stop`)
	}()

	port := portVal.Int()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	// 1. POST /echo with query, custom header, body, and Rack 3 multi-value array Set-Cookie
	req, _ := http.NewRequest("POST", base+"/echo?foo=bar", strings.NewReader("payload123"))
	req.Header.Set("X-Custom", "oruby-rocks")
	req.Header.Set("Content-Type", "text/plain")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /echo failed: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}
	if string(b) != "echo:payload123" {
		t.Fatalf("body mismatch: %q", string(b))
	}
	if resp.Header.Get("X-Method") != "POST" || resp.Header.Get("X-Query") != "foo=bar" || resp.Header.Get("X-Custom") != "oruby-rocks" {
		t.Fatalf("header mismatch: %+v", resp.Header)
	}
	cookies := resp.Header.Values("Set-Cookie")
	if len(cookies) != 2 || cookies[0] != "a=1" || cookies[1] != "b=2" {
		t.Fatalf("Set-Cookie mismatch: %+v", cookies)
	}

	// 2. GET /stream (Rack 3 callable streaming body)
	resp2, err := http.Get(base + "/stream")
	if err != nil {
		t.Fatalf("GET /stream failed: %v", err)
	}
	b2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if string(b2) != "chunk1-chunk2" {
		t.Fatalf("stream body mismatch: %q", string(b2))
	}

	// 3. GET / (Enumerable body + Rack 2 newline multi-header)
	resp3, err := http.Get(base + "/")
	if err != nil {
		t.Fatalf("GET / failed: %v", err)
	}
	b3, _ := io.ReadAll(resp3.Body)
	resp3.Body.Close()
	if string(b3) != "hello rack" {
		t.Fatalf("root body mismatch: %q", string(b3))
	}
	if vals := resp3.Header.Values("X-Multi"); len(vals) != 2 || vals[0] != "v1" || vals[1] != "v2" {
		t.Fatalf("X-Multi mismatch: %+v", vals)
	}

	// Rack applications can mutate environment values without affecting another request.
	for _, check := range []struct{ path, body string }{
		{"/mutate", "mutated"},
		{"/environment", ":http:1.3"},
	} {
		resp, err := http.Get(base + check.path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || string(body) != check.body {
			t.Fatalf("%s = %d %q (%v), want %q", check.path, resp.StatusCode, body, err, check.body)
		}
	}
}

func TestORubyRackFastPathsAndPoolServer(t *testing.T) {
	pubDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(pubDir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pubDir, "assets", "app.js"), []byte("console.log(1);"), 0o644); err != nil {
		t.Fatal(err)
	}

	var rubyHits atomic.Int64
	ps, err := rack.NewPoolServer(rack.PoolOptions{
		Host:       "127.0.0.1",
		Port:       0,
		Workers:    4,
		PublicDir:  pubDir,
		HealthPath: "/up",
	}, func() (*oruby.MrbState, oruby.Value, error) {
		m := oruby.MrbOpen()
		m.DefineGlobalFunction("__test_hit", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
			rubyHits.Add(1)
			return mrb.NilValue()
		}, m.ArgsNone())
		app, err := m.Eval(`require "oruby/rack"; lambda { |env| __test_hit; [200, { "content-type" => "text/plain" }, ["ok:", env["PATH_INFO"]]] }`)
		if err != nil {
			m.Close()
			return nil, m.NilValue(), err
		}
		return m, app.Value(), nil
	})
	if err != nil {
		t.Fatalf("NewPoolServer: %v", err)
	}
	ps.Start()
	defer ps.Stop()

	base := fmt.Sprintf("http://127.0.0.1:%d", ps.Port())

	// Health check fast path
	r1, err := http.Get(base + "/up")
	if err != nil {
		t.Fatal(err)
	}
	b1, _ := io.ReadAll(r1.Body)
	r1.Body.Close()
	if r1.StatusCode != 200 || string(b1) != "OK" {
		t.Fatalf("health check = %d %q", r1.StatusCode, string(b1))
	}

	// Static file fast path
	r2, err := http.Get(base + "/assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := io.ReadAll(r2.Body)
	r2.Body.Close()
	if r2.StatusCode != 200 || string(b2) != "console.log(1);" {
		t.Fatalf("static = %d %q", r2.StatusCode, string(b2))
	}
	if ct := r2.Header.Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Fatalf("static Content-Type = %q", ct)
	}
	if rubyHits.Load() != 0 {
		t.Fatalf("expected 0 Ruby invocations for health/static fast paths, got %d", rubyHits.Load())
	}

	// Path traversal must not escape pubDir
	rTrav, err := http.Get(base + "/../secret")
	if err != nil {
		t.Fatal(err)
	}
	bTrav, _ := io.ReadAll(rTrav.Body)
	rTrav.Body.Close()
	if strings.Contains(string(bTrav), "root:") {
		t.Fatalf("unexpected traversal response: %q", string(bTrav))
	}

	// Concurrent PoolServer requests across 8 client goroutines
	var wg sync.WaitGroup
	errs := make(chan error, 32)
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 4; j++ {
				resp, err := http.Get(fmt.Sprintf("%s/hello/%d/%d", base, id, j))
				if err != nil {
					errs <- err
					return
				}
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				want := fmt.Sprintf("ok:/hello/%d/%d", id, j)
				if resp.StatusCode != 200 || string(body) != want {
					errs <- fmt.Errorf("got %d %q, want %q", resp.StatusCode, string(body), want)
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}
