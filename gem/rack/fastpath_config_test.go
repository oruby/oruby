package rack

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	rt "github.com/oruby/oruby/rt"
)

func TestBuildFastHandler(t *testing.T) {
	secret := "test_secret_key_base_0123456789abcdef0123456789abcdef"
	var rubyCalls atomic.Int32
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rubyCalls.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<html><head><meta name="csrf-token" content="RUBY"></head><body>` + r.URL.Path + `</body></html>`))
	})

	fh, err := BuildFastHandler(FastPathOptions{
		Enabled:       true,
		HealthPath:    "/up",
		PublicRoutes:  []string{"/en/about"},
		SecretKeyBase: secret,
		Auth: AuthFastPathOptions{
			Enabled:       true,
			SessionCookie: "session_id",
			AuthCookie:    "_tal_session",
			TTL:           10 * time.Second,
			Routes:        []string{"/u/"},
		},
	}, fallback, func(ctx context.Context, sessionID int64, r *http.Request) (string, string, bool) {
		if sessionID == 11 {
			return "u:1", "v1", true
		}
		return "", "", false
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Health check skips Ruby.
	rec := httptest.NewRecorder()
	if !fh(rec, httptest.NewRequest(http.MethodGet, "/up", nil)) || rec.Code != http.StatusOK {
		t.Fatalf("health check failed: code=%d", rec.Code)
	}
	if rubyCalls.Load() != 0 {
		t.Fatalf("expected 0 rubyCalls on /up, got %d", rubyCalls.Load())
	}

	// 2. Public route populates once, then hits Go cache.
	for i := 0; i < 2; i++ {
		rec = httptest.NewRecorder()
		if !fh(rec, httptest.NewRequest(http.MethodGet, "/en/about", nil)) || rec.Code != http.StatusOK {
			t.Fatalf("public route failed #%d: code=%d", i, rec.Code)
		}
	}
	if rubyCalls.Load() != 1 {
		t.Fatalf("expected 1 rubyCall for /en/about, got %d", rubyCalls.Load())
	}

	// 3. Authenticated route populates once, then hits Go cache.
	minter, _ := NewRailsSessionMinter(RailsSessionConfig{SecretKeyBase: secret, CookieName: "_tal_session"})
	verifier, _ := NewRailsSignedCookieVerifier(RailsSignedCookieConfig{SecretKeyBase: secret})
	sc, _, _ := minter.Mint()
	talVal := sc[len("_tal_session="):]
	for idx := 0; idx < len(talVal); idx++ {
		if talVal[idx] == ';' {
			talVal = talVal[:idx]
			break
		}
	}
	data := base64.StdEncoding.EncodeToString([]byte(`{"_rails":{"message":"MTE=","exp":null,"pur":"cookie.session_id"}}`))
	mac := hmac.New(sha1.New, verifier.key)
	_, _ = mac.Write([]byte(data))
	sidVal := url.QueryEscape(data) + "--" + hex.EncodeToString(mac.Sum(nil))

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/u/", nil)
		req.AddCookie(&http.Cookie{Name: "session_id", Value: sidVal})
		req.AddCookie(&http.Cookie{Name: "_tal_session", Value: talVal})
		rec = httptest.NewRecorder()
		if !fh(rec, req) || rec.Code != http.StatusOK {
			t.Fatalf("auth route failed #%d: code=%d", i, rec.Code)
		}
	}
	if rubyCalls.Load() != 2 {
		t.Fatalf("expected 2 total rubyCalls after auth cache hit, got %d", rubyCalls.Load())
	}

	// 4. POST invalidates user cache and returns false for Ruby fallback.
	postReq := httptest.NewRequest(http.MethodPost, "/u/projects", nil)
	postReq.AddCookie(&http.Cookie{Name: "session_id", Value: sidVal})
	rec = httptest.NewRecorder()
	if fh(rec, postReq) {
		t.Fatal("expected POST to fall back to Ruby")
	}

	getAfterPost := httptest.NewRequest(http.MethodGet, "/u/", nil)
	getAfterPost.AddCookie(&http.Cookie{Name: "session_id", Value: sidVal})
	getAfterPost.AddCookie(&http.Cookie{Name: "_tal_session", Value: talVal})
	rec = httptest.NewRecorder()
	if !fh(rec, getAfterPost) {
		t.Fatal("expected GET /u/ after POST to be handled")
	}
	if rubyCalls.Load() != 3 {
		t.Fatalf("expected 3 rubyCalls after POST invalidation, got %d", rubyCalls.Load())
	}
}

func TestSetDefaultFastPathPoolServer(t *testing.T) {
	SetDefaultFastPath(FastPathOptions{
		Enabled:      true,
		HealthPath:   "/up",
		PublicRoutes: []string{"/cached"},
	})
	t.Cleanup(func() {
		SetDefaultFastPath(FastPathOptions{})
		SetDefaultAuthCheck(nil)
	})

	var rubyCalls atomic.Int32
	ps, err := NewPoolServer(PoolOptions{
		Host:    "127.0.0.1",
		Port:    0,
		Workers: 1,
	}, func() (*rt.MrbState, rt.Value, error) {
		mrb := rt.MrbOpen()
		if _, err := rt.Funcall(mrb, mrb.TopSelf().Value(), "require", mrb.StrNew("oruby/rack")); err != nil {
			mrb.Close()
			return nil, mrb.NilValue(), err
		}
		appCls := mrb.DefineClass("DefaultFastPathApp", mrb.ObjectClass())
		appCls.DefineMethod("call", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			rubyCalls.Add(1)
			hdrs := mrb.HashNew()
			mrb.HashSet(hdrs, mrb.StrNew("content-type"), mrb.StrNew("text/html"))
			body := mrb.AryNewFromValues(mrb.StrNew("<html>from-ruby</html>"))
			return mrb.AryNewFromValues(rt.MrbFixnumValue(200), hdrs.Value(), body.Value())
		}, mrb.ArgsReq(1))
		app, err := rt.Funcall(mrb, appCls.Value(), "new")
		if err != nil {
			mrb.Close()
			return nil, mrb.NilValue(), err
		}
		return mrb, app, nil
	})
	if err != nil {
		t.Fatalf("NewPoolServer: %v", err)
	}
	defer ps.Stop()
	ps.Start()

	base := fmt.Sprintf("http://127.0.0.1:%d", ps.Port())
	resp, err := http.Get(base + "/up")
	if err != nil {
		t.Fatalf("GET /up: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || rubyCalls.Load() != 0 {
		t.Fatalf("/up status=%d rubyCalls=%d", resp.StatusCode, rubyCalls.Load())
	}

	for i := 0; i < 2; i++ {
		resp, err = http.Get(base + "/cached")
		if err != nil {
			t.Fatalf("GET /cached #%d: %v", i, err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || string(b) != "<html>from-ruby</html>" {
			t.Fatalf("/cached #%d status=%d body=%q", i, resp.StatusCode, string(b))
		}
	}
	if rubyCalls.Load() != 1 {
		t.Fatalf("expected 1 rubyCall after /cached cache hit, got %d", rubyCalls.Load())
	}
}
