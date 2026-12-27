package ruby

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
			rt.SingletonClass(m, s).DefineMethod("html_safe?", func(m2 *rt.MrbState, _ rt.Value) rt.MrbValue {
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

func TestBridgeEvalHostGuardAndCache(t *testing.T) {
	mrb := rt.MrbOpen()
	defer mrb.Close()

	// Minimal ActionDispatch::Request / Response stubs
	adMod := mrb.DefineModule("ActionDispatch")
	reqCls := mrb.DefineClassUnder(adMod, "Request", mrb.ObjectClass())
	reqCls.DefineMethod("initialize", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		env := m.GetArgsFirst()
		hostVal, _ := rt.Funcall(m, env, "[]", m.StrNew("HTTP_HOST"))
		m.SetIV(self, "@host", hostVal)
		return self
	}, mrb.ArgsReq(1))
	reqCls.DefineMethod("host", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		return m.GetIV(self, "@host")
	}, mrb.ArgsNone())
	resCls := mrb.DefineClassUnder(adMod, "Response", mrb.ObjectClass())
	resCls.DefineMethod("initialize", func(m *rt.MrbState, self rt.Value) rt.MrbValue { return self }, mrb.ArgsNone())

	var calls int
	ctrlCls := mrb.DefineClass("HostGuardController", mrb.ObjectClass())
	ctrlCls.DefineMethod("request=", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		v := m.GetArgsFirst()
		m.SetIV(self, "@request", v)
		return v
	}, mrb.ArgsReq(1))
	ctrlCls.DefineMethod("request", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		return m.GetIV(self, "@request")
	}, mrb.ArgsNone())
	ctrlCls.DefineMethod("set_response!", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		return m.NilValue()
	}, mrb.ArgsReq(1))
	ctrlCls.DefineMethod("performed?", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		return m.GetIV(self, "@performed")
	}, mrb.ArgsNone())
	ctrlCls.DefineMethod("enforce_custom_domain", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		calls++
		req := m.GetIV(self, "@request")
		host, _ := rt.Funcall(m, req, "host")
		if host.String() == "custom.expired.test" {
			m.SetIV(self, "@performed", m.TrueValue())
		} else {
			m.SetIV(self, "@performed", m.FalseValue())
		}
		return m.NilValue()
	}, mrb.ArgsNone())

	b := NewBridge(mrb, nil)
	ok, err := b.EvalHostGuard(context.Background(), "HostGuardController", "enforce_custom_domain", "ducien.com", 10*time.Second)
	if err != nil || !ok || calls != 1 {
		t.Fatalf("EvalHostGuard(ducien.com) = (%v, %v, calls=%d)", ok, err, calls)
	}
	// Second call hits cache (calls stays 1).
	ok2, err2 := b.EvalHostGuard(context.Background(), "HostGuardController", "enforce_custom_domain", "DUCIEN.COM", 10*time.Second)
	if err2 != nil || !ok2 || calls != 1 {
		t.Fatalf("EvalHostGuard cached(DUCIEN.COM) = (%v, %v, calls=%d)", ok2, err2, calls)
	}
	// Restricted host triggers performed?=true -> returns false.
	ok3, err3 := b.EvalHostGuard(context.Background(), "HostGuardController", "enforce_custom_domain", "custom.expired.test", 10*time.Second)
	if err3 != nil || ok3 || calls != 2 {
		t.Fatalf("EvalHostGuard(custom.expired.test) = (%v, %v, calls=%d)", ok3, err3, calls)
	}

	// EvalPolicyCached caches boolean outcome for ttl.
	policyCalls := 0
	pCls := mrb.DefineClass("CachedPolicyController", mrb.ObjectClass())
	pCls.DefineClassMethod("feature_on?", func(m *rt.MrbState, _ rt.Value) rt.MrbValue {
		policyCalls++
		return m.TrueValue()
	}, mrb.ArgsNone())
	p1, err := b.EvalPolicyCached(context.Background(), "CachedPolicyController", "feature_on?", 10*time.Second)
	p2, err2 := b.EvalPolicyCached(context.Background(), "CachedPolicyController", "feature_on?", 10*time.Second)
	if err != nil || err2 != nil || !p1 || !p2 || policyCalls != 1 {
		t.Fatalf("EvalPolicyCached = (%v, %v, calls=%d)", p1, p2, policyCalls)
	}
}

func TestBridgeLoadHostContext(t *testing.T) {
	mrb := rt.MrbOpen()
	defer mrb.Close()

	adMod := mrb.DefineModule("ActionDispatch")
	reqCls := mrb.DefineClassUnder(adMod, "Request", mrb.ObjectClass())
	reqCls.DefineMethod("initialize", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		env := m.GetArgsFirst()
		hostVal, _ := rt.Funcall(m, env, "[]", m.StrNew("HTTP_HOST"))
		m.SetIV(self, "@host", hostVal)
		return self
	}, mrb.ArgsReq(1))
	reqCls.DefineMethod("host", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		return m.GetIV(self, "@host")
	}, mrb.ArgsNone())
	resCls := mrb.DefineClassUnder(adMod, "Response", mrb.ObjectClass())
	resCls.DefineMethod("initialize", func(m *rt.MrbState, self rt.Value) rt.MrbValue { return self }, mrb.ArgsNone())

	brandCls := mrb.DefineClass("HostBrand", mrb.ObjectClass())
	brandCls.DefineMethod("initialize", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		name := m.GetArgsFirst()
		m.SetIV(self, "@app_name", name)
		return self
	}, mrb.ArgsReq(1))
	brandCls.DefineMethod("app_name", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		return m.GetIV(self, "@app_name")
	}, mrb.ArgsNone())

	var calls int
	ctrlCls := mrb.DefineClass("HostContextController", mrb.ObjectClass())
	ctrlCls.DefineMethod("request=", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		v := m.GetArgsFirst()
		m.SetIV(self, "@request", v)
		return v
	}, mrb.ArgsReq(1))
	ctrlCls.DefineMethod("set_response!", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		return m.NilValue()
	}, mrb.ArgsReq(1))
	ctrlCls.DefineMethod("performed?", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		return m.GetIV(self, "@performed")
	}, mrb.ArgsNone())
	ctrlCls.DefineMethod("set_branding_context", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		calls++
		req := m.GetIV(self, "@request")
		host, _ := rt.Funcall(m, req, "host")
		if host.String() == "redirect.test" {
			m.SetIV(self, "@performed", m.TrueValue())
			return m.NilValue()
		}
		m.SetIV(self, "@performed", m.FalseValue())
		m.SetIV(self, "@brand_title", m.StrNew("Title:"+host.String()))
		brand, _ := rt.ObjNew(m, brandCls, "App:"+host.String())
		m.SetIV(self, "@branding", brand)
		return m.NilValue()
	}, mrb.ArgsNone())

	b := NewBridge(mrb, nil)
	fields := []string{"@brand_title", "@branding.app_name", "@missing"}
	vals, err := b.LoadHostContext(context.Background(), "HostContextController", "set_branding_context", "ducien.com", fields, 10*time.Second)
	if err != nil {
		t.Fatalf("LoadHostContext(ducien.com): %v", err)
	}
	if vals["@brand_title"] != "Title:ducien.com" || vals["@branding.app_name"] != "App:ducien.com" || vals["@missing"] != "" || calls != 1 {
		t.Fatalf("unexpected values=%v calls=%d", vals, calls)
	}

	// Cache hit for same host (case-insensitive)
	vals2, err := b.LoadHostContext(context.Background(), "HostContextController", "set_branding_context", "DUCIEN.COM", fields, 10*time.Second)
	if err != nil || vals2["@branding.app_name"] != "App:ducien.com" || calls != 1 {
		t.Fatalf("expected cache hit: vals=%v err=%v calls=%d", vals2, err, calls)
	}

	// Different host misses cache
	vals3, err := b.LoadHostContext(context.Background(), "HostContextController", "set_branding_context", "other.test", fields, 10*time.Second)
	if err != nil || vals3["@brand_title"] != "Title:other.test" || calls != 2 {
		t.Fatalf("expected cache miss for other.test: vals=%v err=%v calls=%d", vals3, err, calls)
	}

	// performed? == true returns error
	if _, err := b.LoadHostContext(context.Background(), "HostContextController", "set_branding_context", "redirect.test", fields, 10*time.Second); err == nil {
		t.Fatal("expected error when performed? is true")
	}
}

func TestBridgeEvalAbilityCached(t *testing.T) {
	mrb := rt.MrbOpen()
	defer mrb.Close()

	userCls := mrb.DefineClass("User", mrb.ObjectClass())
	userCls.DefineClassMethod("find_by", func(m *rt.MrbState, _ rt.Value) rt.MrbValue {
		kw := m.GetArgsFirst()
		idVal, _ := rt.Funcall(m, kw, "[]", m.SymbolValue(m.Intern("id")))
		if idVal.Int() == 7 {
			v, _ := rt.ObjNew(m, userCls)
			return v
		}
		return m.NilValue()
	}, mrb.ArgsReq(1))

	orgCls := mrb.DefineClass("Organization", mrb.ObjectClass())
	orgCls.DefineClassMethod("find_by", func(m *rt.MrbState, _ rt.Value) rt.MrbValue {
		kw := m.GetArgsFirst()
		idVal, _ := rt.Funcall(m, kw, "[]", m.SymbolValue(m.Intern("id")))
		if idVal.Int() == 42 {
			v, _ := rt.ObjNew(m, orgCls)
			return v
		}
		return m.NilValue()
	}, mrb.ArgsReq(1))

	var calls int
	abilityCls := mrb.DefineClass("Ability", mrb.ObjectClass())
	abilityCls.DefineMethod("initialize", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		m.SetIV(self, "@user", m.GetArgsFirst())
		return self
	}, mrb.ArgsReq(1))
	abilityCls.DefineMethod("can?", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		calls++
		action := m.GetArgsFirst()
		return m.BoolValue(m.String(action) == "manage")
	}, mrb.ArgsReq(2))

	b := NewBridge(mrb, nil)
	ok, err := b.EvalAbilityCached(context.Background(), "OrganizationsController", "manage", 7, "Organization", 42, 10*time.Second)
	if err != nil || !ok || calls != 1 {
		t.Fatalf("EvalAbilityCached(manage) = (%v, %v, calls=%d)", ok, err, calls)
	}
	// Cache hit
	ok2, err := b.EvalAbilityCached(context.Background(), "OrganizationsController", "manage", 7, "Organization", 42, 10*time.Second)
	if err != nil || !ok2 || calls != 1 {
		t.Fatalf("expected cache hit: (%v, %v, calls=%d)", ok2, err, calls)
	}
	// Invalidate forces re-evaluation
	b.InvalidateAbilityCache()
	ok3, err := b.EvalAbilityCached(context.Background(), "OrganizationsController", "manage", 7, "Organization", 42, 10*time.Second)
	if err != nil || !ok3 || calls != 2 {
		t.Fatalf("expected cache miss after InvalidateAbilityCache: (%v, %v, calls=%d)", ok3, err, calls)
	}
	// Missing user returns false without error
	ok4, err := b.EvalAbilityCached(context.Background(), "OrganizationsController", "manage", 999, "Organization", 42, 10*time.Second)
	if err != nil || ok4 {
		t.Fatalf("expected false for missing user: (%v, %v)", ok4, err)
	}
	// Class-level check (resourceID <= 0) passes the model class directly
	ok5, err := b.EvalAbilityCached(context.Background(), "OrganizationsController", "manage", 7, "Organization", 0, 10*time.Second)
	if err != nil || !ok5 || calls != 3 {
		t.Fatalf("expected class-level check to succeed: (%v, %v, calls=%d)", ok5, err, calls)
	}
}

func TestBridgeEvalContextGuardCached(t *testing.T) {
	mrb := rt.MrbOpen()
	defer mrb.Close()

	userCls := mrb.DefineClass("User", mrb.ObjectClass())
	userCls.DefineClassMethod("find_by", func(m *rt.MrbState, _ rt.Value) rt.MrbValue {
		kw := m.GetArgsFirst()
		idVal, _ := rt.Funcall(m, kw, "[]", m.SymbolValue(m.Intern("id")))
		v, _ := rt.ObjNew(m, userCls)
		m.SetIV(v, "@id", idVal)
		return v
	}, mrb.ArgsReq(1))
	projCls := mrb.DefineClass("Project", mrb.ObjectClass())
	projCls.DefineClassMethod("find_by", func(m *rt.MrbState, _ rt.Value) rt.MrbValue {
		kw := m.GetArgsFirst()
		idVal, _ := rt.Funcall(m, kw, "[]", m.SymbolValue(m.Intern("id")))
		v, _ := rt.ObjNew(m, projCls)
		m.SetIV(v, "@id", idVal)
		return v
	}, mrb.ArgsReq(1))
	orgCls := mrb.DefineClass("Organization", mrb.ObjectClass())
	orgCls.DefineClassMethod("find_by", func(m *rt.MrbState, _ rt.Value) rt.MrbValue {
		kw := m.GetArgsFirst()
		idVal, _ := rt.Funcall(m, kw, "[]", m.SymbolValue(m.Intern("id")))
		v, _ := rt.ObjNew(m, orgCls)
		m.SetIV(v, "@id", idVal)
		return v
	}, mrb.ArgsReq(1))

	curCls := mrb.DefineClass("Current", mrb.ObjectClass())
	for _, attr := range []string{"api_user", "project", "organization"} {
		a := attr
		curCls.DefineClassMethod(a+"=", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
			v := m.GetArgsFirst()
			m.SetIV(self, "@"+a, v)
			return v
		}, mrb.ArgsReq(1))
		curCls.DefineClassMethod(a, func(m *rt.MrbState, self rt.Value) rt.MrbValue {
			return m.GetIV(self, "@"+a)
		}, mrb.ArgsNone())
	}
	curCls.DefineClassMethod("reset", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		m.SetIV(self, "@api_user", m.NilValue())
		m.SetIV(self, "@project", m.NilValue())
		m.SetIV(self, "@organization", m.NilValue())
		return m.NilValue()
	}, mrb.ArgsNone())

	var calls int
	ctrlCls := mrb.DefineClass("TenantGuardController", mrb.ObjectClass())
	ctrlCls.DefineMethod("performed?", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		return m.GetIV(self, "@performed")
	}, mrb.ArgsNone())
	ctrlCls.DefineMethod("enforce_subscription_expiration_access", func(m *rt.MrbState, self rt.Value) rt.MrbValue {
		calls++
		org := m.GetIV(curCls.Value(), "@organization")
		id := m.GetIV(org, "@id").Int()
		m.SetIV(self, "@performed", m.BoolValue(id == 99))
		return m.NilValue()
	}, mrb.ArgsNone())

	b := NewBridge(mrb, nil)
	ok, err := b.EvalContextGuardCached(context.Background(), "TenantGuardController", "enforce_subscription_expiration_access", 1, 10, 20, 10*time.Second)
	if err != nil || !ok || calls != 1 {
		t.Fatalf("EvalContextGuardCached(allowed) = (%v, %v, calls=%d)", ok, err, calls)
	}
	// Cache hit
	ok2, err := b.EvalContextGuardCached(context.Background(), "TenantGuardController", "enforce_subscription_expiration_access", 1, 10, 20, 10*time.Second)
	if err != nil || !ok2 || calls != 1 {
		t.Fatalf("expected cache hit: (%v, %v, calls=%d)", ok2, err, calls)
	}
	// InvalidateAbilityCache forces re-eval
	b.InvalidateAbilityCache()
	ok3, err := b.EvalContextGuardCached(context.Background(), "TenantGuardController", "enforce_subscription_expiration_access", 1, 10, 20, 10*time.Second)
	if err != nil || !ok3 || calls != 2 {
		t.Fatalf("expected cache miss after InvalidateAbilityCache: (%v, %v, calls=%d)", ok3, err, calls)
	}
	// Blocked org (id=99 -> performed?=true) returns false
	ok4, err := b.EvalContextGuardCached(context.Background(), "TenantGuardController", "enforce_subscription_expiration_access", 1, 10, 99, 10*time.Second)
	if err != nil || ok4 || calls != 3 {
		t.Fatalf("expected false when performed?=true: (%v, %v, calls=%d)", ok4, err, calls)
	}
}
