// Package ruby provides a narrow fallback bridge to the embedded ORuby VM
// and Rack HTTP handler for uncompiled routes and dynamic Ruby evaluation.
package ruby

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	ibishttp "github.com/oruby/oruby/ibis/http"
	"github.com/oruby/oruby/rt"
)

var traceBridge = os.Getenv("ORUBY_IBIS_TRACE") == "1"

// WorkerPool is implemented by pooled Rack servers (such as rack.PoolServer)
// to execute Ruby closures on an idle worker *rt.MrbState without GVL contention.
type WorkerPool interface {
	Exec(ctx context.Context, fn func(*rt.MrbState) error) error
}

type guardCacheEntry struct {
	allowed   bool
	expiresAt time.Time
}

type contextCacheEntry struct {
	values    map[string]string
	expiresAt time.Time
}

// Bridge connects compiled Go handlers to an embedded ORuby worker pool or
// single *rt.MrbState and/or Rack fallback http.Handler.
type Bridge struct {
	mu           sync.Mutex
	pool         WorkerPool
	mrb          *rt.MrbState
	fallback     http.Handler
	guardMu      sync.RWMutex
	guardCache   map[string]guardCacheEntry
	contextMu    sync.RWMutex
	contextCache map[string]contextCacheEntry
	abilityMu    sync.RWMutex
	abilityCache map[string]guardCacheEntry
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
		if traceBridge {
			log.Printf("ibis/ruby: EvalPolicy(%s#%s): %v", controllerClass, methodName, err)
		}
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
		attachMinimalRequestResponse(mrb, inst, host)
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
		if traceBridge {
			log.Printf("ibis/ruby: EvalHostGuard(%s#%s, host=%q): %v", controllerClass, methodName, host, err)
		}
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

// LoadHostContext invokes a host-dependent read-only context callback (such as
// set_branding_context) on a pooled Ruby worker with a minimal ActionDispatch::Request
// for host, extracts the requested scalar @ivar or @ivar.attr fields, and caches
// the projected values per host for ttl.
func (b *Bridge) LoadHostContext(ctx context.Context, controllerClass, methodName, host string, fields []string, ttl time.Duration) (map[string]string, error) {
	if b == nil {
		return nil, errors.New("ibis/ruby: bridge is nil")
	}
	key := controllerClass + "\x00" + methodName + "\x00" + strings.ToLower(host) + "\x00" + strings.Join(fields, ",")
	now := time.Now()
	if ttl > 0 {
		b.contextMu.RLock()
		entry, ok := b.contextCache[key]
		b.contextMu.RUnlock()
		if ok && now.Before(entry.expiresAt) {
			return entry.values, nil
		}
	}

	ibishttp.Stats.IslandCalls.Add(1)
	values := make(map[string]string, len(fields))
	err := b.Exec(ctx, func(mrb *rt.MrbState) error {
		cls, errResolve := resolveConstPath(mrb, controllerClass)
		if errResolve != nil {
			return errResolve
		}
		inst, errNew := rt.Funcall(mrb, cls, "new")
		if errNew != nil {
			return errNew
		}
		attachMinimalRequestResponse(mrb, inst, host)
		if _, errCall := rt.Funcall(mrb, inst, "send", mrb.SymbolValue(mrb.Intern(methodName))); errCall != nil {
			return errCall
		}
		if respPerf, errResp := rt.Funcall(mrb, inst, "respond_to?", mrb.SymbolValue(mrb.Intern("performed?"))); errResp == nil && respPerf.Bool() {
			if perfVal, errPerf := rt.Funcall(mrb, inst, "performed?"); errPerf == nil && perfVal.Bool() {
				return errors.New("ibis/ruby: host context callback performed response")
			}
		}
		for _, field := range fields {
			parts := strings.Split(field, ".")
			if len(parts) == 0 || parts[0] == "" {
				continue
			}
			cur, errGet := rt.Funcall(mrb, inst, "instance_variable_get", mrb.SymbolValue(mrb.Intern(parts[0])))
			if errGet != nil {
				return errGet
			}
			for _, attr := range parts[1:] {
				if cur.IsNil() {
					break
				}
				cur, errGet = rt.Funcall(mrb, cur, attr)
				if errGet != nil {
					return errGet
				}
			}
			if cur.IsNil() {
				values[field] = ""
			} else {
				values[field] = cur.String()
			}
		}
		return nil
	})
	if err != nil {
		ibishttp.Stats.IslandErrors.Add(1)
		return nil, err
	}
	if ttl > 0 {
		b.contextMu.Lock()
		if b.contextCache == nil {
			b.contextCache = make(map[string]contextCacheEntry)
		}
		if len(b.contextCache) >= 512 {
			for k := range b.contextCache {
				delete(b.contextCache, k)
				if len(b.contextCache) < 512 {
					break
				}
			}
		}
		b.contextCache[key] = contextCacheEntry{values: values, expiresAt: now.Add(ttl)}
		b.contextMu.Unlock()
	}
	return values, nil
}

func attachMinimalRequestResponse(mrb *rt.MrbState, inst rt.Value, host string) {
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
}

// InvalidateAbilityCache clears all cached CanCanCan/ability authorization results.
func (b *Bridge) InvalidateAbilityCache() {
	if b == nil {
		return
	}
	b.abilityMu.Lock()
	b.abilityCache = nil
	b.abilityMu.Unlock()
}

// EvalAbilityCached evaluates Ability.new(user).can?(action.to_sym, resource) on a
// pooled Ruby worker and caches the boolean decision for ttl.
func (b *Bridge) EvalAbilityCached(ctx context.Context, controllerClass, action string, userID int64, resourceClass string, resourceID int64, ttl time.Duration) (bool, error) {
	if b == nil {
		return false, errors.New("ibis/ruby: bridge is nil")
	}
	key := controllerClass + "\x00" + action + "\x00" + strconv.FormatInt(userID, 10) + "\x00" + resourceClass + "\x00" + strconv.FormatInt(resourceID, 10)
	now := time.Now()
	if ttl > 0 {
		b.abilityMu.RLock()
		entry, ok := b.abilityCache[key]
		b.abilityMu.RUnlock()
		if ok && now.Before(entry.expiresAt) {
			return entry.allowed, nil
		}
	}

	ibishttp.Stats.IslandCalls.Add(1)
	var allowed bool
	err := b.Exec(ctx, func(mrb *rt.MrbState) error {
		abilityCls, err := resolveConstPath(mrb, "Ability")
		if err != nil {
			return err
		}
		userCls, err := resolveConstPath(mrb, "User")
		if err != nil {
			return err
		}
		resCls, err := resolveConstPath(mrb, resourceClass)
		if err != nil {
			return err
		}
		idSym := mrb.SymbolValue(mrb.Intern("id"))
		userKw := mrb.HashNewCapa(1)
		mrb.HashSet(userKw, idSym, mrb.Value(userID))
		user, err := rt.Funcall(mrb, userCls, "find_by", userKw)
		if err != nil {
			return err
		}
		if user.IsNil() {
			allowed = false
			return nil
		}
		resTarget := resCls
		if resourceID > 0 {
			resKw := mrb.HashNewCapa(1)
			mrb.HashSet(resKw, idSym, mrb.Value(resourceID))
			res, err := rt.Funcall(mrb, resCls, "find_by", resKw)
			if err != nil {
				return err
			}
			if res.IsNil() {
				allowed = false
				return nil
			}
			resTarget = res
		}
		ability, err := rt.Funcall(mrb, abilityCls, "new", user)
		if err != nil {
			return err
		}
		canVal, err := rt.Funcall(mrb, ability, "can?", mrb.SymbolValue(mrb.Intern(action)), resTarget)
		if err != nil {
			return err
		}
		allowed = canVal.Bool()
		return nil
	})
	if err != nil {
		ibishttp.Stats.IslandErrors.Add(1)
		return false, err
	}
	if ttl > 0 {
		b.abilityMu.Lock()
		if b.abilityCache == nil {
			b.abilityCache = make(map[string]guardCacheEntry)
		}
		if len(b.abilityCache) >= 512 {
			for k := range b.abilityCache {
				delete(b.abilityCache, k)
				if len(b.abilityCache) < 512 {
					break
				}
			}
		}
		b.abilityCache[key] = guardCacheEntry{allowed: allowed, expiresAt: now.Add(ttl)}
		b.abilityMu.Unlock()
	}
	return allowed, nil
}

// EvalContextGuardCached evaluates a Current-context-dependent before_action guard
// (such as enforce_subscription_expiration_access) on a pooled Ruby worker with
// Current.api_user, Current.project, and Current.organization populated, caching
// the boolean outcome in abilityCache (invalidated on mutations) for ttl.
func (b *Bridge) EvalContextGuardCached(ctx context.Context, controllerClass, methodName string, userID, projectID, orgID int64, ttl time.Duration) (bool, error) {
	if b == nil {
		return false, errors.New("ibis/ruby: bridge is nil")
	}
	key := "ctxguard\x00" + controllerClass + "\x00" + methodName + "\x00" +
		strconv.FormatInt(userID, 10) + "\x00" + strconv.FormatInt(projectID, 10) + "\x00" + strconv.FormatInt(orgID, 10)
	now := time.Now()
	if ttl > 0 {
		b.abilityMu.RLock()
		entry, ok := b.abilityCache[key]
		b.abilityMu.RUnlock()
		if ok && now.Before(entry.expiresAt) {
			return entry.allowed, nil
		}
	}

	ibishttp.Stats.IslandCalls.Add(1)
	var allowed bool
	err := b.Exec(ctx, func(mrb *rt.MrbState) error {
		cls, err := resolveConstPath(mrb, controllerClass)
		if err != nil {
			return err
		}
		currentCls, err := resolveConstPath(mrb, "Current")
		if err != nil {
			return err
		}
		findByID := func(className string, id int64) (rt.Value, error) {
			if id <= 0 {
				return mrb.NilValue(), nil
			}
			mCls, errResolve := resolveConstPath(mrb, className)
			if errResolve != nil {
				return mrb.NilValue(), errResolve
			}
			kw := mrb.HashNewCapa(1)
			mrb.HashSet(kw, mrb.SymbolValue(mrb.Intern("id")), mrb.Value(id))
			return rt.Funcall(mrb, mCls, "find_by", kw)
		}
		userVal, err := findByID("User", userID)
		if err != nil {
			return err
		}
		projVal, err := findByID("Project", projectID)
		if err != nil {
			return err
		}
		orgVal, err := findByID("Organization", orgID)
		if err != nil {
			return err
		}
		setCurrent := func(setter string, val rt.Value) {
			if resp, errResp := rt.Funcall(mrb, currentCls, "respond_to?", mrb.SymbolValue(mrb.Intern(setter))); errResp == nil && resp.Bool() {
				_, _ = rt.Funcall(mrb, currentCls, setter, val)
			}
		}
		defer func() {
			if resp, errResp := rt.Funcall(mrb, currentCls, "respond_to?", mrb.SymbolValue(mrb.Intern("reset"))); errResp == nil && resp.Bool() {
				_, _ = rt.Funcall(mrb, currentCls, "reset")
			}
		}()
		setCurrent("api_user=", userVal)
		setCurrent("project=", projVal)
		setCurrent("organization=", orgVal)

		inst, err := rt.Funcall(mrb, cls, "new")
		if err != nil {
			return err
		}
		attachMinimalRequestResponse(mrb, inst, "localhost")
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
		if traceBridge {
			log.Printf("ibis/ruby: EvalContextGuardCached(%s#%s): %v", controllerClass, methodName, err)
		}
		return false, err
	}
	if ttl > 0 {
		b.abilityMu.Lock()
		if b.abilityCache == nil {
			b.abilityCache = make(map[string]guardCacheEntry)
		}
		if len(b.abilityCache) >= 512 {
			for k := range b.abilityCache {
				delete(b.abilityCache, k)
				if len(b.abilityCache) < 512 {
					break
				}
			}
		}
		b.abilityCache[key] = guardCacheEntry{allowed: allowed, expiresAt: now.Add(ttl)}
		b.abilityMu.Unlock()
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
			var zero rt.Value
			return zero, err
		}
		val = next
		cur = next
	}
	return val, nil
}
