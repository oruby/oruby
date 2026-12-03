//go:build oruby_pure

package main

import (
	"fmt"
	"net/http"
	"sync/atomic"

	"github.com/oruby/oruby/gem/rack"
	"github.com/oruby/oruby/pure"
)

type routeStages struct {
	pool                                 *rack.PurePool
	requests, environment, app, response atomic.Int64
	projections, acquire, query, release atomic.Int64
}

func (s *routeStages) register(mrb *pure.MrbState) {
	mod := mrb.DefineModule("BenchRouteStages")
	mrb.DefineModuleFunctionV(mod, "record", func(mrb *pure.MrbState, _ pure.Value) pure.Value {
		args := mrb.GetArgs()
		s.acquire.Add(int64(args.Item(0).Int()))
		s.query.Add(int64(args.Item(1).Int()))
		s.release.Add(int64(args.Item(2).Int()))
		s.projections.Add(1)
		return mrb.NilValue()
	}, pure.ArgsReq(3))
}

func (s *routeStages) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var timing rack.DispatchTimings
	s.pool.ServeHTTPWithTimings(w, r, &timing)
	s.environment.Add(timing.Environment.Nanoseconds())
	s.app.Add(timing.Application.Nanoseconds())
	s.response.Add(timing.Response.Nanoseconds())
	s.requests.Add(1)
}

func (s *routeStages) report() {
	requests, projections := s.requests.Load(), s.projections.Load()
	if requests == 0 {
		return
	}
	avg := func(total, n int64) float64 { return float64(total) / float64(n) / 1000 }
	fmt.Printf("Rack phases (%d requests, including warmup): env %.2f µs, Rails call %.2f µs, response conversion %.2f µs\n",
		requests, avg(s.environment.Load(), requests), avg(s.app.Load(), requests), avg(s.response.Load(), requests))
	if projections > 0 {
		fmt.Printf("Inside Rails (%d projections): lease + raw connection %.2f µs, SQLite + JSON %.2f µs, release %.2f µs\n",
			projections, avg(s.acquire.Load(), projections), avg(s.query.Load(), projections), avg(s.release.Load(), projections))
	}
}
