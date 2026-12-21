// Package ruby provides a narrow fallback bridge to the embedded ORuby VM
// and Rack HTTP handler for uncompiled routes and dynamic Ruby evaluation.
package ruby

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	ibishttp "github.com/oruby/oruby/ibis/http"
	"github.com/oruby/oruby/rt"
)

// WorkerPool is implemented by pooled Rack servers (such as rack.PoolServer)
// to execute Ruby closures on an idle worker *rt.MrbState without GVL contention.
type WorkerPool interface {
	Exec(ctx context.Context, fn func(*rt.MrbState) error) error
}

type guardCacheEntry struct {
	allowed   bool
	expiresAt time.Time
}

// Bridge connects compiled Go handlers to an embedded ORuby worker pool or
// single *rt.MrbState and/or Rack fallback http.Handler.
type Bridge struct {
	mu         sync.Mutex
	pool       WorkerPool
	mrb        *rt.MrbState
	fallback   http.Handler
	guardMu    sync.RWMutex
	guardCache map[string]guardCacheEntry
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

// EvalPolicy invokes a request-independent before_action policy predicate on a
// pooled Ruby worker, returning its boolean outcome. Returning false or an error
// signals the Go handler to fall back to Rails.
func (b *Bridge) EvalPolicy(ctx context.Context, controllerClass, methodName string, args ...any) (bool, error) {
	ibishttp.Stats.IslandCalls.Add(1)
	var allowed bool
	err := b.Exec(ctx, func(mrb *rt.MrbState) error {
		var v rt.Value
		var err error
		if controllerClass == "" {
			v, err = rt.Funcall(mrb, mrb.TopSelf(), methodName, args...)
		} else {
			cls, errResolve := resolveConstPath(mrb, controllerClass)
			if errResolve != nil {
				return errResolve
			}
			hasClassMethod, errResp := rt.Funcall(mrb, cls, "respond_to?", mrb.SymbolValue(mrb.Intern(methodName)))
			if errResp == nil && hasClassMethod.Bool() {
				v, err = rt.Funcall(mrb, cls, methodName, args...)
			} else {
				inst, errNew := rt.Funcall(mrb, cls, "new")
				if errNew != nil {
					return errNew
				}
				sendArgs := make([]any, 0, len(args)+1)
				sendArgs = append(sendArgs, mrb.SymbolValue(mrb.Intern(methodName)))
				sendArgs = append(sendArgs, args...)
				v, err = rt.Funcall(mrb, inst, "send", sendArgs...)
			}
		}
		if err != nil {
			return err
		}
		allowed = v.Bool()
		return nil
	})
	if err != nil {
		ibishttp.Stats.IslandErrors.Add(1)
		return false, err
	}
	return allowed, nil
}

// EvalPolicyCached invokes EvalPolicy and caches the boolean outcome for ttl.
func (b *Bridge) EvalPolicyCached(ctx context.Context, controllerClass, methodName string, ttl time.Duration) (bool, error) {
	if b == nil {
		return false, errors.New("ibis/ruby: bridge is nil")
	}
	key := "policy\x00" + controllerClass + "\x00" + methodName
	now := time.Now()
	if ttl > 0 {
		b.guardMu.RLock()
		entry, ok := b.guardCache[key]
		b.guardMu.RUnlock()
		if ok && now.Before(entry.expiresAt) {
			return entry.allowed, nil
		}
	}
	allowed, err := b.EvalPolicy(ctx, controllerClass, methodName)
	if err != nil {
		return false, err
	}
	if ttl > 0 {
		b.guardMu.Lock()
		if b.guardCache == nil {
			b.guardCache = make(map[string]guardCacheEntry)
		}
		if len(b.guardCache) >= 512 {
			for k := range b.guardCache {
				delete(b.guardCache, k)
				if len(b.guardCache) < 512 {
					break
				}
			}
		}
		b.guardCache[key] = guardCacheEntry{allowed: allowed, expiresAt: now.Add(ttl)}
		b.guardMu.Unlock()
	}
	return allowed, nil
}

// EvalHostGuard invokes a host-dependent before_action guard (such as custom
// domain verification) on a pooled Ruby worker with a minimal ActionDispatch::Request
// for host, caching successful/performed outcomes per host for ttl.
func (b *Bridge) EvalHostGuard(ctx context.Context, controllerClass, methodName, host string, ttl time.Duration) (bool, error) {
	if b == nil {
		return false, errors.New("ibis/ruby: bridge is nil")
	}
	key := controllerClass + "\x00" + methodName + "\x00" + strings.ToLower(host)
	now := time.Now()
	if ttl > 0 {
		b.guardMu.RLock()
		entry, ok := b.guardCache[key]
		b.guardMu.RUnlock()
		if ok && now.Before(entry.expiresAt) {
			return entry.allowed, nil
		}
	}

	ibishttp.Stats.IslandCalls.Add(1)
	var allowed bool
	err := b.Exec(ctx, func(mrb *rt.MrbState) error {
		cls, errResolve := resolveConstPath(mrb, controllerClass)
		if errResolve != nil {
			return errResolve
		}
		inst, errNew := rt.Funcall(mrb, cls, "new")
		if errNew != nil {
			return errNew
		}
		if respReq, errResp := rt.Funcall(mrb, inst, "respond_to?", mrb.SymbolValue(mrb.Intern("request="))); errResp == nil && respReq.Bool() {
			if reqCls, errCls := resolveConstPath(mrb, "ActionDispatch::Request"); errCls == nil {
				env := mrb.HashNewCapa(4)
				mrb.HashSet(env, mrb.StrNew("HTTP_HOST"), mrb.StrNew(host))
				mrb.HashSet(env, mrb.StrNew("REQUEST_METHOD"), mrb.StrNew("GET"))
				mrb.HashSet(env, mrb.StrNew("PATH_INFO"), mrb.StrNew("/"))
				mrb.HashSet(env, mrb.StrNew("rack.url_scheme"), mrb.StrNew("http"))
				if reqObj, errReq := rt.Funcall(mrb, reqCls, "new", env); errReq == nil {
					_, _ = rt.Funcall(mrb, inst, "request=", reqObj)
				}
			}
		}
		if respSet, errResp := rt.Funcall(mrb, inst, "respond_to?", mrb.SymbolValue(mrb.Intern("set_response!"))); errResp == nil && respSet.Bool() {
			if resCls, errCls := resolveConstPath(mrb, "ActionDispatch::Response"); errCls == nil {
				if resObj, errRes := rt.Funcall(mrb, resCls, "new"); errRes == nil {
					_, _ = rt.Funcall(mrb, inst, "set_response!", resObj)
				}
			}
		}
		if _, errCall := rt.Funcall(mrb, inst, "send", mrb.SymbolValue(mrb.Intern(methodName))); errCall != nil {
			return errCall
		}
		performed := false
		if respPerf, errResp := rt.Funcall(mrb, inst, "respond_to?", mrb.SymbolValue(mrb.Intern("performed?"))); errResp == nil && respPerf.Bool() {
			if perfVal, errPerf := rt.Funcall(mrb, inst, "performed?"); errPerf == nil {
				performed = perfVal.Bool()
			}
		}
		allowed = !performed
		return nil
	})
	if err != nil {
		ibishttp.Stats.IslandErrors.Add(1)
		return false, err
	}
	if ttl > 0 {
		b.guardMu.Lock()
		if b.guardCache == nil {
			b.guardCache = make(map[string]guardCacheEntry)
		}
		if len(b.guardCache) >= 512 {
			for k := range b.guardCache {
				delete(b.guardCache, k)
				if len(b.guardCache) < 512 {
					break
				}
			}
		}
		b.guardCache[key] = guardCacheEntry{allowed: allowed, expiresAt: now.Add(ttl)}
		b.guardMu.Unlock()
	}
	return allowed, nil
}

// RenderPartialHTML renders an unlowered Rails partial with typed scalar locals
// via ControllerClass.render(partial: ..., locals: ...) on a pooled Ruby worker.
func (b *Bridge) RenderPartialHTML(ctx context.Context, controllerClass, partial string, locals map[string]any) (string, error) {
	ibishttp.Stats.IslandCalls.Add(1)
	var out string
	err := b.Exec(ctx, func(mrb *rt.MrbState) error {
		target := mrb.TopSelf()
		if controllerClass != "" {
			cls, err := resolveConstPath(mrb, controllerClass)
			if err != nil {
				return err
			}
			target = cls
		}
		localsHash := mrb.HashNewCapa(len(locals))
		for k, val := range locals {
			mrb.HashSet(localsHash, mrb.SymbolValue(mrb.Intern(k)), mrb.Value(val))
		}
		opts := mrb.HashNewCapa(2)
		mrb.HashSet(opts, mrb.SymbolValue(mrb.Intern("partial")), mrb.StrNew(partial))
		mrb.HashSet(opts, mrb.SymbolValue(mrb.Intern("locals")), localsHash)
		v, err := rt.Funcall(mrb, target, "render", opts)
		if err != nil {
			return err
		}
		out = v.String()
		return nil
	})
	if err != nil {
		ibishttp.Stats.IslandErrors.Add(1)
		return "", err
	}
	return out, nil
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
