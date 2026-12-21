package http

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCustomRoutesHook(t *testing.T) {
	customMu.Lock()
	prev := customHandlers
	customHandlers = nil
	customMu.Unlock()
	defer func() {
		customMu.Lock()
		customHandlers = prev
		customMu.Unlock()
	}()

	if HasCustomRoutes() {
		t.Fatal("expected HasCustomRoutes=false initially")
	}

	RegisterCustomRoutes(func(ctx CustomContext) {
		ctx.Router.HandleExact("/custom/ping", func(w http.ResponseWriter, r *http.Request, _ Params) error {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("pong"))
			return nil
		})
	})

	if !HasCustomRoutes() {
		t.Fatal("expected HasCustomRoutes=true after registration")
	}

	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("fallback"))
	})
	rt := NewRouter(fallback)
	ApplyCustomRoutes(CustomContext{Router: rt, Fallback: fallback})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/custom/ping", nil)
	if !rt.ServeFast(rec, req) || rec.Code != http.StatusOK || rec.Body.String() != "pong" {
		t.Fatalf("custom route failed: handled=%v code=%d body=%q", rt.ServeFast(rec, req), rec.Code, rec.Body.String())
	}
}
