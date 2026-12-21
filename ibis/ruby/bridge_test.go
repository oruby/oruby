package ruby

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	ibishttp "github.com/oruby/oruby/ibis/http"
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

type testWorkerPool struct {
	ch chan *rt.MrbState
}

func (p *testWorkerPool) Exec(ctx context.Context, fn func(*rt.MrbState) error) error {
	select {
	case mrb := <-p.ch:
		defer func() { p.ch <- mrb }()
		return fn(mrb)
	case <-ctx.Done():
		return ctx.Err()
	}
}

type testPoolFallback struct {
	*testWorkerPool
	http.Handler
}

func TestPooledBridgeAndRenderHelperHTML(t *testing.T) {
	mrb1 := rt.MrbOpen()
	defer mrb1.Close()
	mrb2 := rt.MrbOpen()
	defer mrb2.Close()

	for _, mrb := range []*rt.MrbState{mrb1, mrb2} {
		helperCls := mrb.DefineClass("IslandHelperView", mrb.ObjectClass())
		helperCls.DefineMethod("safe_badge", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
			s := m.StrNew("<span>safe</span>")
			m.SingletonClass(s).DefineMethod("html_safe?", func(m2 *rt.MrbState, _ rt.Value) rt.MrbValue {
				return m2.TrueValue()
			}, m.ArgsNone())
			return s
		}, mrb.ArgsNone())
		helperCls.DefineMethod("plain_label", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
			arg := m.GetArgsFirst()
			return m.StrNew("hi <" + arg.String() + ">")
		}, mrb.ArgsReq(1))

		ctrlCls := mrb.DefineClass("IslandController", mrb.ObjectClass())
		ctrlCls.DefineClassMethod("helpers", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
			v, _ := rt.ObjNew(m, helperCls)
			return v
		}, mrb.ArgsNone())
	}

	pool := &testWorkerPool{ch: make(chan *rt.MrbState, 2)}
	pool.ch <- mrb1
	pool.ch <- mrb2

	fb := testPoolFallback{
		testWorkerPool: pool,
		Handler:        http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}),
	}
	b := NewBridgeFromFallback(fb)
	if !b.HasRuntime() {
		t.Fatal("expected pooled bridge to report HasRuntime()")
	}

	beforeCalls := ibishttp.Stats.IslandCalls.Load()
	beforeErrs := ibishttp.Stats.IslandErrors.Load()

	var wg sync.WaitGroup
	var failed atomic.Int64
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			html, safe, err := b.RenderHelperHTML(context.Background(), "IslandController", "safe_badge")
			if err != nil || !safe || html != "<span>safe</span>" {
				failed.Add(1)
				return
			}
			plain, safe2, err := b.RenderHelperHTML(context.Background(), "IslandController", "plain_label", "ok")
			if err != nil || safe2 || plain != "hi <ok>" {
				failed.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if failed.Load() != 0 {
		t.Fatalf("%d concurrent RenderHelperHTML calls failed", failed.Load())
	}

	if _, _, err := b.RenderHelperHTML(context.Background(), "MissingController", "nope"); err == nil {
		t.Fatal("expected error for missing controller")
	}

	if got := ibishttp.Stats.IslandCalls.Load() - beforeCalls; got != 17 {
		t.Fatalf("IslandCalls delta = %d, want 17", got)
	}
	if got := ibishttp.Stats.IslandErrors.Load() - beforeErrs; got != 1 {
		t.Fatalf("IslandErrors delta = %d, want 1", got)
	}
}

func TestBridgeEvalPolicyAndRenderPartialHTML(t *testing.T) {
	mrb := rt.MrbOpen()
	defer mrb.Close()

	ctrlCls := mrb.DefineClass("PolicyController", mrb.ObjectClass())
	ctrlCls.DefineClassMethod("feature_enabled?", func(m *rt.MrbState, _ rt.Value) rt.MrbValue {
		return m.TrueValue()
	}, mrb.ArgsNone())
	ctrlCls.DefineMethod("maintenance_off?", func(m *rt.MrbState, _ rt.Value) rt.MrbValue {
		return m.FalseValue()
	}, mrb.ArgsNone())
	ctrlCls.DefineClassMethod("render", func(m *rt.MrbState, _ rt.Value) rt.MrbValue {
		opts := m.GetArgsFirst()
		partial, _ := rt.Funcall(m, opts, "[]", m.SymbolValue(m.Intern("partial")))
		locals, _ := rt.Funcall(m, opts, "[]", m.SymbolValue(m.Intern("locals")))
		title, _ := rt.Funcall(m, locals, "[]", m.SymbolValue(m.Intern("title")))
		return m.StrNew("<div>" + partial.String() + ":" + title.String() + "</div>")
	}, mrb.ArgsReq(1))

	b := NewBridge(mrb, nil)
	ok, err := b.EvalPolicy(context.Background(), "PolicyController", "feature_enabled?")
	if err != nil || !ok {
		t.Fatalf("EvalPolicy class method = %v, %v", ok, err)
	}
	ok2, err := b.EvalPolicy(context.Background(), "PolicyController", "maintenance_off?")
	if err != nil || ok2 {
		t.Fatalf("EvalPolicy instance method = %v, %v", ok2, err)
	}
	html, err := b.RenderPartialHTML(context.Background(), "PolicyController", "shared/widget", map[string]any{"title": "News"})
	if err != nil || html != "<div>shared/widget:News</div>" {
		t.Fatalf("RenderPartialHTML = %q, %v", html, err)
	}
}
