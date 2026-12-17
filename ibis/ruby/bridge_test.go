package ruby

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/oruby/oruby/rt"
)

func TestBridgeServeHTTPAndCallHelper(t *testing.T) {
	mrb := rt.MrbOpen()
	defer mrb.Close()

	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("from-rack:" + r.URL.Path))
	})

	b := NewBridge(mrb, fallback)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/u/", nil)
	b.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "from-rack:/u/" {
		t.Fatalf("ServeHTTP = %d %q", rec.Code, rec.Body.String())
	}

	got, err := b.CallHelper("sprintf", "hi %s", "ibis")
	if err != nil {
		t.Fatalf("CallHelper: %v", err)
	}
	if got != "hi ibis" {
		t.Fatalf("CallHelper = %q, want 'hi ibis'", got)
	}

	if got, err := b.Eval("1 + 2"); err != nil {
		if !strings.Contains(err.Error(), "EvalCompiler") {
			t.Fatalf("Eval: %v", err)
		}
	} else if got != "3" {
		t.Fatalf("Eval('1 + 2') = %q, want '3'", got)
	}
}
