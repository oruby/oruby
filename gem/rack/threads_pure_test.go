//go:build oruby_pure

package rack_test

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oruby/oruby/pure"
)

// A Ruby thread that runs beside the server (an app's background thread,
// started at boot) must not take over requests: with one worker, requests
// run on the main thread, which gets the interpreter from the scheduler.
func TestRackServerBesideRubyThread(t *testing.T) {
	orubyc := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	sub := pure.NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(sub)
	if _, err := mrb.Require("oruby/rack"); err != nil {
		t.Fatalf("require oruby/rack: %v", err)
	}
	type result struct {
		ticks int64
		err   error
	}
	done := make(chan result, 1)
	go func() {
		v, err := mrb.EvalString(fmt.Sprintf(`
			$ticks = 0
			$bg = Thread.new { loop { $ticks += 1; sleep 0.005 } }
			app = lambda do |env|
				if env["PATH_INFO"] == "/stop"
					$srv.stop
					next [200, {}, ["bye"]]
				end
				[200, {}, ["main=#{Thread.current == Thread.main} n=#{(1..10).sum}"]]
			end
			$srv = ORuby::Rack::Server.new(app, host: "127.0.0.1", port: %d)
			$srv.run
			$bg.kill
			$ticks
		`, port), "threads_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
		var ticks int64
		if err == nil && v.IsInt() {
			ticks = v.Int()
		}
		done <- result{ticks, err}
	}()

	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	client := &http.Client{Timeout: 5 * time.Second}
	var up bool
	for i := 0; i < 200 && !up; i++ {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			c.Close()
			up = true
		} else {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if !up {
		t.Fatal("server did not start")
	}
	for i := 0; i < 40; i++ {
		resp, err := client.Get(base + "/")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || string(b) != "main=true n=55" {
			t.Fatalf("request %d: %d %q", i, resp.StatusCode, b)
		}
		time.Sleep(2 * time.Millisecond)
	}
	resp, err := client.Get(base + "/stop")
	if err == nil {
		resp.Body.Close()
	}
	select {
	case r := <-done:
		if r.err != nil && !strings.Contains(r.err.Error(), "killed") {
			t.Fatalf("run: %v", r.err)
		}
		if r.ticks < 5 {
			t.Errorf("the background thread ran %d times beside the server", r.ticks)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("server did not stop")
	}
}
