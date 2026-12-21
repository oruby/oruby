// Package http provides a native Go net/http router, fast Rails-compatible
// middleware, and encrypted/signed cookie codecs with seamless fallback to
// the embedded ORuby runtime.
package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
)

// RouterStats counts how ServeFast resolved requests, to measure how much
// traffic stays on compiled Go versus falling back to Ruby.
type RouterStats struct {
	Handled      atomic.Int64 // written by a compiled handler (incl. 500s)
	NotModified  atomic.Int64 // 304 Not Modified responses served natively
	Method       atomic.Int64 // non-handled HTTP method, sent to Ruby
	Miss         atomic.Int64 // no compiled route, sent to Ruby
	Fallback     atomic.Int64 // compiled route returned ErrFallback
	IslandCalls  atomic.Int64 // Ruby island helper/boundary calls
	IslandErrors atomic.Int64 // Ruby island calls that failed and fell back
}

// Stats holds process-wide ServeFast counters.
var Stats RouterStats

// StatsPath, when set from IBIS_STATS_PATH (e.g. /__ibis_stats), makes
// ServeFast answer GET requests for that path with the counters as JSON.
// Leave it unset in production.
var StatsPath = os.Getenv("IBIS_STATS_PATH")

// BuildInfo records compiled Ibis runtime and snapshot metadata.
type BuildInfo struct {
	IbisVersion   string `json:"ibis_version"`
	SchemaVersion int    `json:"schema_version"`
	RailsVersion  string `json:"rails_version,omitempty"`
	Environment   string `json:"environment,omitempty"`
	NativeRoutes  int    `json:"native_routes"`
	TotalRoutes   int    `json:"total_routes"`
}

// InfoPath, when set from IBIS_INFO_PATH (e.g. /__ibis_info), makes
// ServeFast answer GET requests for that path with BuildInfo as JSON.
var InfoPath = os.Getenv("IBIS_INFO_PATH")

// Info holds process-wide compiled Ibis build metadata.
var Info BuildInfo

// SetBuildInfo sets the process-wide BuildInfo metadata.
func SetBuildInfo(info BuildInfo) { Info = info }

// WriteJSON writes BuildInfo as one JSON object.
func (b BuildInfo) WriteJSON(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(b)
}

// WriteJSON writes the counters as one JSON object.
func (s *RouterStats) WriteJSON(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprintf(w, `{"handled":%d,"not_modified":%d,"method":%d,"miss":%d,"fallback":%d,"island_calls":%d,"island_errors":%d}`+"\n",
		s.Handled.Load(), s.NotModified.Load(), s.Method.Load(), s.Miss.Load(), s.Fallback.Load(), s.IslandCalls.Load(), s.IslandErrors.Load())
}

// ErrFallback signals that a compiled route handler cannot handle the request
// natively (e.g. unsupported query params, unauthenticated state, or custom host)
// and the request should fall through to the embedded ORuby Rack stack.
var ErrFallback = errors.New("ibis/http: fallback to ruby")

// Params holds path parameters extracted during route matching without heap
// allocations for typical routes (up to 6 path parameters).
type Params struct {
	fixed [6]paramPair
	n     int
	extra []paramPair
	query url.Values
}

type paramPair struct {
	key string
	val string
}

func (p *Params) add(key, val string) {
	if p.n < len(p.fixed) {
		p.fixed[p.n] = paramPair{key: key, val: val}
		p.n++
		return
	}
	p.extra = append(p.extra, paramPair{key: key, val: val})
}

// Get returns the parameter value for key, or "" if absent.
func (p Params) Get(key string) string {
	for i := 0; i < p.n; i++ {
		if p.fixed[i].key == key {
			return p.fixed[i].val
		}
	}
	for _, kv := range p.extra {
		if kv.key == key {
			return kv.val
		}
	}
	return ""
}

// WithDefault returns a copy of Params with key set to val if key is not already present.
func (p Params) WithDefault(key, val string) Params {
	if p.Get(key) != "" {
		return p
	}
	p.add(key, val)
	return p
}

// WithDefaultParams wraps h to inject default route parameters when absent
// (used for expanded optional segments such as scope "(:locale)").
func WithDefaultParams(h HandlerFunc, defaults ...[2]string) HandlerFunc {
	if len(defaults) == 0 {
		return h
	}
	return func(w http.ResponseWriter, r *http.Request, params Params) error {
		for _, kv := range defaults {
			params = params.WithDefault(kv[0], kv[1])
		}
		return h(w, r, params)
	}
}

// HandlerFunc handles an HTTP request natively in Go.
// Returning ErrFallback delegates the request to Router.Fallback without
// writing to ResponseWriter.
type HandlerFunc func(w http.ResponseWriter, r *http.Request, params Params) error

// Middleware wraps a HandlerFunc.
type Middleware func(HandlerFunc) HandlerFunc

// SegmentConstraint restricts a named route parameter to matching values.
type SegmentConstraint struct {
	Param   string
	Pattern *regexp.Regexp
	Exclude *regexp.Regexp
}

type compiledConstraint struct {
	pattern *regexp.Regexp
	exclude *regexp.Regexp
}

type compiledRoute struct {
	exactPath   string
	segments    []routeSegment
	constraints map[string][]compiledConstraint
	handler     HandlerFunc
}

type routeSegment struct {
	literal string
	param   string
	suffix  string
}

type methodRouter struct {
	routes          []compiledRoute
	exact           map[string]int
	firstPatternIdx int
}

// Router dispatches HTTP requests to compiled Go HandlerFuncs in declaration
// order (per HTTP verb) and falls back to Fallback on any miss or ErrFallback.
type Router struct {
	methods     map[string]*methodRouter
	middlewares []Middleware
	Fallback    http.Handler
	OnMutation  func()
}

// NewRouter creates an empty Router with an optional fallback http.Handler.
func NewRouter(fallback http.Handler) *Router {
	return &Router{
		methods:  make(map[string]*methodRouter),
		Fallback: fallback,
	}
}

// Use appends middleware to the router chain (applied in registration order).
func (rt *Router) Use(mw ...Middleware) {
	rt.middlewares = append(rt.middlewares, mw...)
}

func (rt *Router) wrap(h HandlerFunc) HandlerFunc {
	for i := len(rt.middlewares) - 1; i >= 0; i-- {
		h = rt.middlewares[i](h)
	}
	return h
}

func (rt *Router) methodTable(method string) *methodRouter {
	if rt.methods == nil {
		rt.methods = make(map[string]*methodRouter)
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = http.MethodGet
	}
	mr := rt.methods[method]
	if mr == nil {
		mr = &methodRouter{
			exact:           make(map[string]int),
			firstPatternIdx: math.MaxInt,
		}
		rt.methods[method] = mr
	}
	return mr
}

// Handle registers a HandlerFunc for method and pattern in declaration order.
func (rt *Router) Handle(method, pattern string, h HandlerFunc, constraints ...SegmentConstraint) {
	mr := rt.methodTable(method)
	if !strings.Contains(pattern, ":") && len(constraints) == 0 {
		idx := len(mr.routes)
		mr.routes = append(mr.routes, compiledRoute{
			exactPath: pattern,
			handler:   h,
		})
		if _, exists := mr.exact[pattern]; !exists {
			mr.exact[pattern] = idx
		}
		return
	}
	trimmed := strings.Trim(pattern, "/")
	var segs []routeSegment
	if trimmed != "" {
		for _, part := range strings.Split(trimmed, "/") {
			if strings.HasPrefix(part, ":") {
				param, suffix, hasSuffix := strings.Cut(part[1:], ".")
				if hasSuffix {
					suffix = "." + suffix
				}
				segs = append(segs, routeSegment{param: param, suffix: suffix})
			} else {
				segs = append(segs, routeSegment{literal: part})
			}
		}
	}
	cmap := make(map[string][]compiledConstraint, len(constraints))
	for _, c := range constraints {
		if c.Param != "" && (c.Pattern != nil || c.Exclude != nil) {
			cmap[c.Param] = append(cmap[c.Param], compiledConstraint{pattern: c.Pattern, exclude: c.Exclude})
		}
	}
	idx := len(mr.routes)
	if idx < mr.firstPatternIdx {
		mr.firstPatternIdx = idx
	}
	mr.routes = append(mr.routes, compiledRoute{
		segments:    segs,
		constraints: cmap,
		handler:     h,
	})
}

// HandleExact registers a HandlerFunc for an exact URL path (GET/HEAD).
func (rt *Router) HandleExact(path string, h HandlerFunc) {
	rt.Handle(http.MethodGet, path, h)
}

// HandlePattern registers a HandlerFunc for a parameterized path such as
// "/:locale/privacy" with optional segment constraints (GET/HEAD).
func (rt *Router) HandlePattern(pattern string, h HandlerFunc, constraints ...SegmentConstraint) {
	rt.Handle(http.MethodGet, pattern, h, constraints...)
}

// splitPathZeroAlloc splits path into trimmed '/' segments without heap
// allocations for paths with up to 16 segments.
func splitPathZeroAlloc(path string, buf *[16]string) []string {
	s := strings.Trim(path, "/")
	if s == "" {
		return nil
	}
	n := 0
	for {
		idx := strings.IndexByte(s, '/')
		if idx < 0 {
			if n < len(buf) {
				buf[n] = s
				return buf[:n+1]
			}
			out := make([]string, n+1)
			copy(out, buf[:n])
			out[n] = s
			return out
		}
		if n < len(buf) {
			buf[n] = s[:idx]
			n++
			s = s[idx+1:]
			continue
		}
		rest := strings.Split(s, "/")
		out := make([]string, n+len(rest))
		copy(out, buf[:n])
		copy(out[n:], rest)
		return out
	}
}

func matchMethod(mr *methodRouter, path string) (HandlerFunc, Params, bool) {
	if mr == nil {
		return nil, Params{}, false
	}
	if idx, ok := mr.exact[path]; ok && idx < mr.firstPatternIdx {
		if h := mr.routes[idx].handler; h != nil {
			return h, Params{}, true
		}
	}
	var segBuf [16]string
	parts := splitPathZeroAlloc(path, &segBuf)
	for i := range mr.routes {
		cr := &mr.routes[i]
		if cr.exactPath != "" {
			if cr.exactPath == path && cr.handler != nil {
				return cr.handler, Params{}, true
			}
			continue
		}
		if len(parts) != len(cr.segments) {
			continue
		}
		var params Params
		matched := true
		for j, seg := range cr.segments {
			if seg.param != "" {
				value, ok := strings.CutSuffix(parts[j], seg.suffix)
				if !ok {
					matched = false
					break
				}
				for _, c := range cr.constraints[seg.param] {
					if (c.pattern != nil && !c.pattern.MatchString(value)) || (c.exclude != nil && c.exclude.MatchString(value)) {
						matched = false
						break
					}
				}
				if !matched {
					break
				}
				params.add(seg.param, value)
			} else if parts[j] != seg.literal {
				matched = false
				break
			}
		}
		if matched {
			return cr.handler, params, true
		}
	}
	return nil, Params{}, false
}

func (rt *Router) match(path string) (HandlerFunc, Params, bool) {
	return matchMethod(rt.methods[http.MethodGet], path)
}

func (rt *Router) matchRequest(method, path string) (HandlerFunc, Params, bool, bool) {
	mr := rt.methods[method]
	if mr == nil && method == http.MethodHead {
		mr = rt.methods[http.MethodGet]
	}
	if mr == nil {
		return nil, Params{}, false, false
	}
	if h, params, ok := matchMethod(mr, path); ok {
		return h, params, true, true
	}
	if method == http.MethodHead {
		if getMR := rt.methods[http.MethodGet]; getMR != nil && getMR != mr {
			if h, params, ok := matchMethod(getMR, path); ok {
				return h, params, true, true
			}
		}
	}
	return nil, Params{}, false, true
}

// ServeFast attempts to handle the request natively. It returns true if the
// response was written, or false if the request should fall back to Ruby Rack.
func (rt *Router) ServeFast(w http.ResponseWriter, r *http.Request) bool {
	if rt == nil {
		return false
	}
	if StatsPath != "" && r.Method == http.MethodGet && r.URL.Path == StatsPath {
		Stats.WriteJSON(w)
		return true
	}
	if InfoPath != "" && r.Method == http.MethodGet && r.URL.Path == InfoPath {
		Info.WriteJSON(w)
		return true
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		if rt.OnMutation != nil {
			rt.OnMutation()
		}
	}
	h, params, ok, methodSupported := rt.matchRequest(r.Method, r.URL.Path)
	if !methodSupported {
		Stats.Method.Add(1)
		return false
	}
	if !ok {
		Stats.Miss.Add(1)
		return false
	}
	if len(rt.middlewares) > 0 {
		h = rt.wrap(h)
	}
	err := h(w, r, params)
	if err == nil {
		Stats.Handled.Add(1)
		return true
	}
	if errors.Is(err, ErrFallback) {
		Stats.Fallback.Add(1)
		return false
	}
	Stats.Handled.Add(1)
	http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	return true
}

// ServeHTTP implements http.Handler, delegating misses and ErrFallback to Fallback.
func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if rt.ServeFast(w, r) {
		return
	}
	if rt.Fallback != nil {
		rt.Fallback.ServeHTTP(w, r)
		return
	}
	http.NotFound(w, r)
}
