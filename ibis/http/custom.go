package http

import (
	"net/http"
	"slices"
	"sync"
)

// CustomContext exposes Ibis's runtime primitives to app-local Go overrides
// (placed in an app's ibis/ directory) or third-party Go/ORuby packages.
type CustomContext struct {
	Router         *Router
	Fallback       http.Handler
	SessionCodec   *SessionCodec
	TurboSigner    *TurboSigner
	CookieVerifier *SignedCookieVerifier
	HostPolicy     *HostPolicy
	AllowedHosts   []string
	PostgresDB     any // *ibisdb.Pool when adapter == "postgresql"
	SQLiteDB       any // *sql.DB when adapter == "sqlite3"
	Bridge         any // *ibisruby.Bridge
}

var (
	customMu       sync.Mutex
	customHandlers []func(CustomContext)
)

// RegisterCustomRoutes registers a callback invoked during Ibis fast-handler
// initialization to mount app-specific native Go routes before the Ruby fallback.
func RegisterCustomRoutes(fn func(CustomContext)) {
	if fn == nil {
		return
	}
	customMu.Lock()
	customHandlers = append(customHandlers, fn)
	customMu.Unlock()
}

// HasCustomRoutes reports whether any custom route registrars are registered.
func HasCustomRoutes() bool {
	customMu.Lock()
	defer customMu.Unlock()
	return len(customHandlers) > 0
}

// ApplyCustomRoutes invokes all registered custom route registrars with ctx.
func ApplyCustomRoutes(ctx CustomContext) {
	customMu.Lock()
	fns := slices.Clone(customHandlers)
	customMu.Unlock()
	for _, fn := range fns {
		fn(ctx)
	}
}
