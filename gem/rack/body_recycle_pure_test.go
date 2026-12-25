//go:build oruby_pure

package rack_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oruby/oruby/gem/rack"
	"github.com/oruby/oruby/pure"
)

// hookWriter runs hook between the status line and the body.
type hookWriter struct {
	*httptest.ResponseRecorder
	hook func()
}

func (w hookWriter) WriteHeader(code int) {
	w.ResponseRecorder.WriteHeader(code)
	w.hook()
}

// The pool hands the interpreter to the next request before the body is
// written: a collection then must not give the body's bytes to new Strings.
func TestPoolBodySurvivesCollectionBeforeWrite(t *testing.T) {
	orubyc := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	sub := pure.NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()

	for name, body := range map[string]string{
		"array": `["ab" * 100]`,
		"each":  `Class.new { def each; yield "ab" * 100; end }.new`,
	} {
		t.Run(name, func(t *testing.T) {
			var state *pure.MrbState
			pool, err := rack.NewPurePool(1, func(mrb *pure.MrbState) (pure.Value, error) {
				state = mrb
				mrb.SetEvalCompiler(sub)
				return mrb.EvalString(`lambda { |env| [200, {}, `+body+`] }`, "app.rb", 1, mrb.TopSelf(), nil)
			})
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Close()
			state.GCRegister(state.TopSelf())
			serve := func(hook func()) string {
				w := hookWriter{httptest.NewRecorder(), hook}
				pool.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
				return w.Body.String()
			}
			serve(func() {}) // resolves what the first request sets up
			state.BeginNursery()
			got := serve(func() {
				state.MinorGC()
				for i := 0; i < 1000; i++ {
					state.StrNew(strings.Repeat("X", 200))
				}
			})
			if got != strings.Repeat("ab", 100) {
				t.Fatalf("body overwritten: %.60q", got)
			}
		})
	}
}
