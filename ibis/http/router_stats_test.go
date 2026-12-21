package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRouterStatsEndpoint(t *testing.T) {
	old := StatsPath
	StatsPath = "/__ibis_stats"
	defer func() { StatsPath = old }()
	rt := NewRouter(nil)
	w := httptest.NewRecorder()
	if !rt.ServeFast(w, httptest.NewRequest(http.MethodGet, "/__ibis_stats", nil)) {
		t.Fatal("stats path not served")
	}
	if body := w.Body.String(); !strings.Contains(body, `"fallback":`) {
		t.Fatalf("unexpected body %q", body)
	}
	StatsPath = ""
	if rt.ServeFast(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/__ibis_stats", nil)) {
		t.Fatal("stats path served while disabled")
	}
}

func TestRouterOnMutation(t *testing.T) {
	calls := 0
	rt := NewRouter(nil)
	rt.OnMutation = func() {
		calls++
	}
	rt.HandleExact("/items", func(w http.ResponseWriter, r *http.Request, _ Params) error {
		w.WriteHeader(http.StatusOK)
		return nil
	})

	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		rt.ServeFast(httptest.NewRecorder(), httptest.NewRequest(method, "/items", nil))
	}
	if calls != 0 {
		t.Fatalf("expected 0 OnMutation calls for read methods, got %d", calls)
	}

	for _, method := range []string{http.MethodPost, http.MethodPatch, http.MethodDelete} {
		rt.ServeFast(httptest.NewRecorder(), httptest.NewRequest(method, "/items", nil))
	}
	if calls != 3 {
		t.Fatalf("expected 3 OnMutation calls for mutating methods, got %d", calls)
	}
}
