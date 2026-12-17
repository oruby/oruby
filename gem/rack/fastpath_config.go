package rack

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"
)

var (
	defaultFastPathMu   sync.RWMutex
	defaultFastPathOpts *FastPathOptions
	defaultAuthCheck    AuthCheckFunc
	customFastHandlerFn func(fallback http.Handler) (FastHandler, error)
)

// SetCustomFastHandler registers a custom FastHandler builder (used by Ibis
// compiled Go routes) that runs before the declarative FastPathOptions.
func SetCustomFastHandler(fn func(fallback http.Handler) (FastHandler, error)) {
	defaultFastPathMu.Lock()
	customFastHandlerFn = fn
	defaultFastPathMu.Unlock()
}

// SetDefaultFastPath registers default FastPathOptions (typically from
// generated oruby.yml initialization) used by PoolServer and Rack::Handler::ORuby
// when no explicit FastHandler is provided. Passing Enabled: false clears it.
func SetDefaultFastPath(opts FastPathOptions) {
	defaultFastPathMu.Lock()
	defer defaultFastPathMu.Unlock()
	if !opts.Enabled {
		defaultFastPathOpts = nil
		return
	}
	cp := opts
	cp.PublicRoutes = slices.Clone(opts.PublicRoutes)
	cp.Auth.Routes = slices.Clone(opts.Auth.Routes)
	defaultFastPathOpts = &cp
}

// SetDefaultAuthCheck registers the default AuthCheckFunc used when
// BuildFastHandler is invoked via SetDefaultFastPath.
func SetDefaultAuthCheck(fn AuthCheckFunc) {
	defaultFastPathMu.Lock()
	defaultAuthCheck = fn
	defaultFastPathMu.Unlock()
}

func buildDefaultFastHandler(fallback http.Handler) (FastHandler, error) {
	defaultFastPathMu.RLock()
	customFn := customFastHandlerFn
	opts := defaultFastPathOpts
	authCheck := defaultAuthCheck
	defaultFastPathMu.RUnlock()
	if customFn != nil && fallback != nil {
		return customFn(fallback)
	}
	if opts == nil || !opts.Enabled || fallback == nil {
		return nil, nil
	}
	return BuildFastHandler(*opts, fallback, authCheck)
}

// AuthFastPathOptions configures authenticated HTML caching inside BuildFastHandler.
type AuthFastPathOptions struct {
	Enabled       bool
	SessionCookie string
	AuthCookie    string
	TTL           time.Duration
	Routes        []string
}

// FastPathOptions configures BuildFastHandler from declarative config (e.g. oruby.yml).
type FastPathOptions struct {
	Enabled       bool
	HealthPath    string
	HealthCheck   func(ctx context.Context) error
	PublicRoutes  []string
	SecretKeyBase string
	Auth          AuthFastPathOptions
}

// BuildFastHandler wires a FastRouter (health + GuardedHTMLCache) and optional
// AuthHTMLCache from declarative options into a single FastHandler for PoolServer.
func BuildFastHandler(opts FastPathOptions, fallback http.Handler, authCheck AuthCheckFunc) (FastHandler, error) {
	if !opts.Enabled || fallback == nil {
		return nil, nil
	}

	fr := NewFastRouter()
	if opts.HealthPath != "" {
		fr.Handle(opts.HealthPath, RailsHealthHandler(opts.HealthCheck))
	}

	var minter *RailsSessionMinter
	if opts.SecretKeyBase != "" {
		m, err := NewRailsSessionMinter(RailsSessionConfig{
			SecretKeyBase: opts.SecretKeyBase,
			CookieName:    opts.Auth.AuthCookie,
		})
		if err != nil {
			return nil, err
		}
		minter = m
	}

	if len(opts.PublicRoutes) > 0 {
		hc := NewGuardedHTMLCache(fallback)
		if minter != nil {
			hc.SetSessionMinter(minter)
		}
		for _, p := range opts.PublicRoutes {
			if p != "" {
				fr.Handle(p, hc.Handler(p))
			}
		}
	}

	var authCache *AuthHTMLCache
	if opts.Auth.Enabled && len(opts.Auth.Routes) > 0 && opts.SecretKeyBase != "" && authCheck != nil {
		verifier, err := NewRailsSignedCookieVerifier(RailsSignedCookieConfig{
			SecretKeyBase: opts.SecretKeyBase,
		})
		if err != nil {
			return nil, err
		}
		if minter == nil {
			minter, err = NewRailsSessionMinter(RailsSessionConfig{
				SecretKeyBase: opts.SecretKeyBase,
				CookieName:    opts.Auth.AuthCookie,
			})
			if err != nil {
				return nil, err
			}
		}
		authCache = NewAuthHTMLCache(AuthHTMLCacheConfig{
			Fallback:          fallback,
			SessionMinter:     minter,
			SignedVerifier:    verifier,
			SessionCookieName: opts.Auth.SessionCookie,
			AuthCookieName:    opts.Auth.AuthCookie,
			AuthCheck:         authCheck,
			TTL:               opts.Auth.TTL,
		})
		for _, p := range opts.Auth.Routes {
			if p != "" {
				authCache.RegisterRoute(p)
			}
		}
	}

	return func(w http.ResponseWriter, r *http.Request) bool {
		if fr.Serve(w, r) {
			return true
		}
		if authCache != nil {
			return authCache.Serve(w, r)
		}
		return false
	}, nil
}
