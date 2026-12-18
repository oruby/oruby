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
