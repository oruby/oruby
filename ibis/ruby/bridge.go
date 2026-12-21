// Package ruby provides a narrow fallback bridge to the embedded ORuby VM
// and Rack HTTP handler for uncompiled routes and dynamic Ruby evaluation.
package ruby

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"

	ibishttp "github.com/oruby/oruby/ibis/http"
	"github.com/oruby/oruby/rt"
)

// WorkerPool is implemented by pooled Rack servers (such as rack.PoolServer)
// to execute Ruby closures on an idle worker *rt.MrbState without GVL contention.
type WorkerPool interface {
	Exec(ctx context.Context, fn func(*rt.MrbState) error) error
}

// Bridge connects compiled Go handlers to an embedded ORuby worker pool or
// single *rt.MrbState and/or Rack fallback http.Handler.
type Bridge struct {
	mu       sync.Mutex
	pool     WorkerPool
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

// NewPooledBridge creates a Bridge backed by a WorkerPool and fallback handler.
func NewPooledBridge(pool WorkerPool, fallback http.Handler) *Bridge {
	return &Bridge{
		pool:     pool,
		fallback: fallback,
	}
}

// NewBridgeFromFallback creates a Bridge from a Rack fallback handler,
// automatically extracting a WorkerPool if fallback implements it.
func NewBridgeFromFallback(fallback http.Handler) *Bridge {
	var pool WorkerPool
	if wp, ok := fallback.(WorkerPool); ok {
		pool = wp
	}
	return &Bridge{
		pool:     pool,
		fallback: fallback,
	}
}

// HasRuntime reports whether the bridge can execute Ruby island calls.
func (b *Bridge) HasRuntime() bool {
	return b != nil && (b.pool != nil || b.mrb != nil)
}

// ServeHTTP delegates the request to the embedded ORuby Rack fallback handler.
func (b *Bridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if b == nil || b.fallback == nil {
		http.NotFound(w, r)
		return
	}
	b.fallback.ServeHTTP(w, r)
}

// Exec runs fn on a pooled Ruby worker if available, otherwise under a mutex
// on the bridge's single *rt.MrbState.
func (b *Bridge) Exec(ctx context.Context, fn func(*rt.MrbState) error) error {
	if b == nil {
		return errors.New("ibis/ruby: bridge is nil")
	}
	if b.pool != nil {
		return b.pool.Exec(ctx, fn)
	}
	if b.mrb == nil {
		return errors.New("ibis/ruby: bridge has no MrbState")
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return fn(b.mrb)
}

// Eval evaluates a Ruby snippet on the underlying ORuby state and returns its
// string representation.
func (b *Bridge) Eval(code string) (string, error) {
	var out string
	err := b.Exec(context.Background(), func(mrb *rt.MrbState) error {
		v, err := rt.Funcall(mrb, mrb.TopSelf(), "eval", code)
		if err != nil {
			return err
		}
		out = v.String()
		return nil
	})
	return out, err
}

// CallHelper invokes a top-level Ruby helper method on Object/main and returns
// its string representation.
func (b *Bridge) CallHelper(name string, args ...any) (string, error) {
	return b.CallHelperCtx(context.Background(), name, args...)
}

// CallHelperCtx invokes a top-level Ruby helper method on Object/main with ctx.
func (b *Bridge) CallHelperCtx(ctx context.Context, name string, args ...any) (string, error) {
	var out string
	err := b.Exec(ctx, func(mrb *rt.MrbState) error {
		v, err := rt.Funcall(mrb, mrb.TopSelf(), name, args...)
		if err != nil {
			return err
		}
		out = v.String()
		return nil
	})
	return out, err
}

// RenderHelperHTML invokes a Rails controller helper (via ControllerClass.helpers)
// or top-level helper on a pooled Ruby worker and returns the rendered string,
// whether it is marked html_safe?, and any error.
func (b *Bridge) RenderHelperHTML(ctx context.Context, controllerClass, helperName string, args ...any) (string, bool, error) {
	ibishttp.Stats.IslandCalls.Add(1)
	var out string
	var safe bool
	err := b.Exec(ctx, func(mrb *rt.MrbState) error {
		target := mrb.TopSelf()
		if controllerClass != "" {
			cls, err := resolveConstPath(mrb, controllerClass)
			if err != nil {
				return err
			}
			helpers, err := rt.Funcall(mrb, cls, "helpers")
			if err != nil {
				return err
			}
			target = helpers
		}
		v, err := rt.Funcall(mrb, target, helperName, args...)
		if err != nil {
			return err
		}
		out = v.String()
		if s, err := rt.Funcall(mrb, v, "html_safe?"); err == nil && s.Bool() {
			safe = true
		}
		return nil
	})
	if err != nil {
		ibishttp.Stats.IslandErrors.Add(1)
		return "", false, err
	}
	return out, safe, nil
}

func resolveConstPath(mrb *rt.MrbState, name string) (rt.Value, error) {
	parts := strings.Split(strings.TrimPrefix(name, "::"), "::")
	cur := mrb.ObjectClass().Value()
	var val rt.Value
	for _, part := range parts {
		if part == "" {
			continue
		}
		next, err := rt.Funcall(mrb, cur, "const_get", part)
		if err != nil {
			return rt.Value{}, err
		}
		val = next
		cur = next
	}
	return val, nil
}
