//go:build oruby_pure

package rack

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/oruby/oruby/pure"
)

// startWorkers runs a Rack server on n workers; app answers a request of the
// run'th interpreter started.
func startWorkers(t *testing.T, n int, app func(run int, mrb *pure.MrbState, path string) string) (url string, listening func() *rackServer, ended <-chan int) {
	t.Helper()
	t.Setenv("ORUBY_WORKERS", fmt.Sprint(n))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	var runs atomic.Int32
	var front atomic.Pointer[rackServer]
	done := make(chan int, 1)
	go func() {
		done <- pure.RunWorkers(n, func(w *pure.Worker) int {
			mrb := w.Open()
			run := int(runs.Add(1))
			fail := func(err error) int {
				code, _ := mrb.ReportException("test", err)
				return code
			}
			if _, err := mrb.Require("oruby/rack"); err != nil {
				return fail(err)
			}
			c := mrb.DefineClass("TestApp", mrb.ObjectClass())
			mrb.DefineMethodV(c, "call", func(mrb *pure.MrbState, self pure.Value) pure.Value {
				path, _ := mrb.Funcall(mrb.GetArgs()[0], "[]", mrb.StrNew("PATH_INFO"))
				body := app(run, mrb, path.String())
				return mrb.AryNewFromValues(pure.IntValue(200), mrb.HashNew().Value(), mrb.AryNewFromValues(mrb.StrNew(body)).Value()).Value()
			}, pure.ArgsReq(1))
			obj, err := mrb.Funcall(c.Value(), "new")
			if err != nil {
				return fail(err)
			}
			mrb.GCRegister(obj)
			s := &rackServer{mrb: mrb, app: obj, keys: newRackEnvKeys(mrb), host: "127.0.0.1", port: port,
				reqCh: make(chan rackRequest, 64), stopCh: make(chan struct{})}
			p, err := s.joinWorkers(fmt.Sprintf("127.0.0.1:%d", port))
			if err != nil {
				return fail(err)
			}
			front.Store(p)
			if s.serveFrom(mrb, pure.NilValue(), p); mrb.HasExc() {
				code, _ := mrb.ReportException("test", nil)
				return code
			}
			return 0
		})
	}()
	url = fmt.Sprintf("http://127.0.0.1:%d", port)
	for range 200 {
		if _, err := get(url + "/"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return url, front.Load, done
}

func get(url string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return string(b), err
}

// The worker that listens may fail like any other: the address stays, what
// it ran gets an error, and another interpreter takes its place.
func TestWorkerFailureKeepsServing(t *testing.T) {
	url, front, ended := startWorkers(t, 2, func(run int, _ *pure.MrbState, _ string) string {
		time.Sleep(2 * time.Millisecond)
		return fmt.Sprint(run)
	})
	// who answers 40 requests, 4 at a time
	who := func() map[string]bool {
		seen := map[string]bool{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for range 10 {
					v, err := get(url + "/")
					if err != nil {
						t.Error(err)
					}
					mu.Lock()
					seen[v] = true
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		return seen
	}
	waitFor := func(runs ...string) {
		t.Helper()
		var seen map[string]bool
		for range 200 {
			seen = who()
			ok := len(seen) == len(runs)
			for _, r := range runs {
				ok = ok && seen[r]
			}
			if ok {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("workers %v answer, want %v", seen, runs)
	}
	waitFor("1", "2")
	for range 2 {
		err := front().execRuby(context.Background(), func(*pure.MrbState) error { panic("worker fails (expected)") })
		if err == nil {
			t.Fatal("what the worker ran got no error")
		}
	}
	waitFor("3", "4")
	front().shutdown()
	if code := <-ended; code != 0 {
		t.Errorf("status %d", code)
	}
}

// A server that stops lets the requests that run finish.
func TestStopFinishesRunningRequest(t *testing.T) {
	started := make(chan struct{})
	var once sync.Once
	url, front, ended := startWorkers(t, 2, func(_ int, _ *pure.MrbState, path string) string {
		if path == "/slow" {
			once.Do(func() { close(started) })
			time.Sleep(300 * time.Millisecond)
			return "finished"
		}
		return ""
	})
	type result struct {
		body string
		err  error
	}
	got := make(chan result, 1)
	go func() { b, err := get(url + "/slow"); got <- result{b, err} }()
	<-started
	front().shutdown()
	if r := <-got; r.err != nil || r.body != "finished" {
		t.Errorf("the running request got %q, %v", r.body, r.err)
	}
	<-ended
}

// A request taken by the wait of a loop that an exception ended goes back to
// the queue: nobody would answer it.
func TestInterruptedWaitGivesRequestBack(t *testing.T) {
	from := &rackServer{reqCh: make(chan rackRequest, 1), stopCh: make(chan struct{})}
	mrb := pure.Open()
	defer mrb.Close()
	for _, when := range []string{"taken before", "taken after"} {
		w := newLoopWait()
		req := rackRequest{respCh: make(chan rackResponse, 1), taken: new(atomic.Bool)}
		if when == "taken before" {
			w.req, w.has = req, true
			w.leave(from)
		} else {
			w.leave(from)
			from.reqCh <- req
			w.take(from, context.Background(), nil, nil)
		}
		select {
		case r := <-from.reqCh:
			if r.respCh != req.respCh {
				t.Errorf("%s: another request", when)
			}
		case <-time.After(time.Second):
			t.Errorf("%s: the request is lost", when)
		}
	}
}
