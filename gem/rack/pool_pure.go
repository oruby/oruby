//go:build oruby_pure

package rack

import (
	"fmt"
	"io"
	"net/http"
	"runtime"
	"sync"

	"github.com/oruby/oruby/pure"
)

type pureWorker struct {
	mrb  *pure.MrbState
	app  pure.Value
	keys *rackEnvKeys
}

// PurePool is an http.Handler backed by a pool of isolated pure.MrbState
// workers, each running its own booted Rack application without a GVL.
type PurePool struct {
	ch        chan *pureWorker
	workers   []*pureWorker
	closeOnce sync.Once
}

// NewPurePool boots `workers` isolated pure.MrbState instances (defaulting to
// runtime.GOMAXPROCS(0) when workers <= 0) using boot(mrb) -> Rack app.
func NewPurePool(workers int, boot func(*pure.MrbState) (pure.Value, error)) (*PurePool, error) {
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	if workers < 1 {
		workers = 1
	}
	p := &PurePool{
		ch:      make(chan *pureWorker, workers),
		workers: make([]*pureWorker, 0, workers),
	}
	for i := 0; i < workers; i++ {
		mrb := pure.Open()
		if _, err := mrb.Require("oruby/rack"); err != nil {
			mrb.Close()
			p.Close()
			return nil, fmt.Errorf("rack pure worker %d require oruby/rack: %w", i, err)
		}
		app, err := boot(mrb)
		if err != nil {
			mrb.Close()
			p.Close()
			return nil, fmt.Errorf("rack pure worker %d boot: %w", i, err)
		}
		w := &pureWorker{
			mrb:  mrb,
			app:  app,
			keys: newRackEnvKeys(mrb),
		}
		p.workers = append(p.workers, w)
		p.ch <- w
	}
	return p, nil
}

// ServeHTTP dispatches r to an available pure.MrbState worker.
func (p *PurePool) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	p.ServeHTTPWithTimings(rw, r, nil)
}

// ServeHTTPWithTimings serves one request and records its Rack dispatch phases.
func (p *PurePool) ServeHTTPWithTimings(rw http.ResponseWriter, r *http.Request, timing *DispatchTimings) {
	if timing != nil {
		*timing = DispatchTimings{}
	}
	var body []byte
	if r.Body != nil {
		var err error
		body, err = io.ReadAll(r.Body)
		if err != nil {
			http.Error(rw, "failed to read request body", http.StatusBadRequest)
			return
		}
	}

	w := <-p.ch
	resp := dispatchRack(w.mrb, w.app, w.keys, rw, r, body, timing)
	p.ch <- w

	if resp.hijacked {
		return
	}
	if resp.err != nil {
		http.Error(rw, resp.err.Error(), http.StatusInternalServerError)
		return
	}

	for k, vals := range resp.headers {
		for _, v := range vals {
			rw.Header().Add(k, v)
		}
	}
	if resp.status <= 0 {
		resp.status = http.StatusOK
	}
	rw.WriteHeader(resp.status)
	for _, chunk := range resp.body {
		_, _ = rw.Write(chunk)
	}
}

// Close shuts down all pooled MrbState workers.
func (p *PurePool) Close() {
	p.closeOnce.Do(func() {
		for _, w := range p.workers {
			w.mrb.Close()
		}
	})
}
