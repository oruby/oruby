// Package http provides a native Go net/http router, fast Rails-compatible
// middleware, and encrypted/signed cookie codecs with seamless fallback to
// the embedded ORuby runtime.
package http

import (
	"errors"
	"fmt"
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
	Method       atomic.Int64 // non-GET/HEAD, sent to Ruby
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

// Params holds path parameters extracted during route matching.
type Params struct {
	pairs []paramPair
	query url.Values
}

type paramPair struct {
	key string
	val string
}

// Get returns the parameter value for key, or "" if absent.
func (p Params) Get(key string) string {
	for _, kv := range p.pairs {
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
	pairs := make([]paramPair, len(p.pairs)+1)
	copy(pairs, p.pairs)
	pairs[len(p.pairs)] = paramPair{key: key, val: val}
	return Params{pairs: pairs, query: p.query}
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
}

type compiledRoute struct {
	segments    []routeSegment
	constraints map[string][]*regexp.Regexp
	handler     HandlerFunc
}

type routeSegment struct {
	literal string
	param   string
	suffix  string
}

// Router dispatches GET/HEAD requests to compiled Go HandlerFuncs and falls back
// to Fallback on any miss or ErrFallback.
type Router struct {
	exact       map[string]HandlerFunc
	pattern     []compiledRoute
	middlewares []Middleware
	Fallback    http.Handler
}

// NewRouter creates an empty Router with an optional fallback http.Handler.
func NewRouter(fallback http.Handler) *Router {
	return &Router{
		exact:    make(map[string]HandlerFunc),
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

// HandleExact registers a HandlerFunc for an exact URL path (GET/HEAD).
func (rt *Router) HandleExact(path string, h HandlerFunc) {
	if rt.exact == nil {
		rt.exact = make(map[string]HandlerFunc)
	}
	rt.exact[path] = h
}

// HandlePattern registers a HandlerFunc for a parameterized path such as
// "/:locale/privacy" with optional segment constraints.
func (rt *Router) HandlePattern(pattern string, h HandlerFunc, constraints ...SegmentConstraint) {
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
	cmap := make(map[string][]*regexp.Regexp, len(constraints))
	for _, c := range constraints {
		if c.Param != "" && c.Pattern != nil {
			cmap[c.Param] = append(cmap[c.Param], c.Pattern)
		}
	}
	rt.pattern = append(rt.pattern, compiledRoute{
		segments:    segs,
		constraints: cmap,
		handler:     h,
	})
}

func (rt *Router) match(path string) (HandlerFunc, Params, bool) {
	if h, ok := rt.exact[path]; ok && h != nil {
		return h, Params{}, true
	}
	if len(rt.pattern) == 0 {
		return nil, Params{}, false
	}
	trimmed := strings.Trim(path, "/")
	var parts []string
	if trimmed != "" {
		parts = strings.Split(trimmed, "/")
	}
	for _, cr := range rt.pattern {
		if len(parts) != len(cr.segments) {
			continue
		}
		var pairs []paramPair
		matched := true
		for i, seg := range cr.segments {
			if seg.param != "" {
				value, ok := strings.CutSuffix(parts[i], seg.suffix)
				if !ok {
					matched = false
					break
				}
				for _, rx := range cr.constraints[seg.param] {
					if !rx.MatchString(value) {
						matched = false
						break
					}
				}
				if !matched {
					break
				}
				pairs = append(pairs, paramPair{key: seg.param, val: value})
			} else if parts[i] != seg.literal {
				matched = false
				break
			}
		}
		if matched {
			return cr.handler, Params{pairs: pairs}, true
		}
	}
	return nil, Params{}, false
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
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		Stats.Method.Add(1)
		return false
	}
	h, params, ok := rt.match(r.URL.Path)
	if !ok {
		Stats.Miss.Add(1)
		return false
	}
	wrapped := rt.wrap(h)
	err := wrapped(w, r, params)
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
