// Package ruby provides a narrow fallback bridge to the embedded ORuby VM
// and Rack HTTP handler for uncompiled routes and dynamic Ruby evaluation.
package ruby

import (
	"errors"
	"net/http"
	"sync"

	"github.com/oruby/oruby/rt"
)

// Bridge connects compiled Go handlers to an embedded ORuby state and/or
// Rack fallback http.Handler.
type Bridge struct {
	mu       sync.Mutex
	mrb      *rt.MrbState
	fallback http.Handler
}

// NewBridge creates a Bridge wrapping an optional *rt.MrbState and http.Handler.
func NewBridge(mrb *rt.MrbState, fallback http.Handler) *Bridge {
	return &Bridge{
		mrb:      mrb,
		fallback: fallback,
	}
}

// ServeHTTP delegates the request to the embedded ORuby Rack fallback handler.
func (b *Bridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if b == nil || b.fallback == nil {
		http.NotFound(w, r)
		return
	}
	b.fallback.ServeHTTP(w, r)
}

// Eval evaluates a Ruby snippet on the underlying ORuby state and returns its
// string representation.
func (b *Bridge) Eval(code string) (string, error) {
	if b == nil || b.mrb == nil {
		return "", errors.New("ibis/ruby: bridge has no MrbState")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	v, err := rt.Funcall(b.mrb, b.mrb.TopSelf(), "eval", code)
	if err != nil {
		return "", err
	}
	return v.String(), nil
}

// CallHelper invokes a top-level Ruby helper method on Object/main and returns
// its string representation.
func (b *Bridge) CallHelper(name string, args ...any) (string, error) {
	if b == nil || b.mrb == nil {
		return "", errors.New("ibis/ruby: bridge has no MrbState")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	v, err := rt.Funcall(b.mrb, b.mrb.TopSelf(), name, args...)
	if err != nil {
		return "", err
	}
	return v.String(), nil
}
