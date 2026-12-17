//go:build oruby_pure

package rack_test

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"

	_ "github.com/oruby/oruby/gem/io"
	"github.com/oruby/oruby/gem/rack"
	_ "github.com/oruby/oruby/gem/regexp"
	"github.com/oruby/oruby/pure"
	"github.com/oruby/oruby/rt"
)

func TestRackPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("oruby/rack"); err != nil {
		t.Fatalf("require oruby/rack: %v", err)
	}

	orubyMod, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("ORuby"))
	if err != nil {
		t.Fatalf("ORuby const: %v", err)
	}
	rackMod, err := mrb.ConstGet(orubyMod.Class(), mrb.Intern("Rack"))
	if err != nil {
		t.Fatalf("ORuby::Rack const: %v", err)
	}

	body := mrb.AryNewFromValues(mrb.StrNew("hello "), mrb.StrNew("rack"))
	collected, err := mrb.Funcall(rackMod, "__collect_body", body)
	if err != nil {
		t.Fatalf("__collect_body: %v", err)
	}
	if collected.Len() != 2 || mrb.AryEntry(collected, 0).String() != "hello " || mrb.AryEntry(collected, 1).String() != "rack" {
		t.Fatalf("collected = %v", collected)
	}
}

func TestNewSharedPoolServer(t *testing.T) {
	ps, err := rack.NewSharedPoolServer(rack.PoolOptions{
		Host:    "127.0.0.1",
		Port:    0,
		Workers: 4,
	}, func(shared *rt.SharedRuntime) (*rt.MrbState, rt.Value, error) {
		mrb := rt.OpenShared(shared)
		if _, err := mrb.Require("oruby/rack"); err != nil {
			mrb.Close()
			return nil, 0, err
		}
		appCls := mrb.DefineClass("SharedPoolApp", mrb.ObjectClass())
		appCls.DefineMethod("call", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			env := mrb.GetArgsFirst()
			path, _ := rt.Funcall(mrb, env, "[]", mrb.StrNew("PATH_INFO"))
			hdrs := mrb.HashNew()
			mrb.HashSet(hdrs, mrb.StrNew("content-type"), mrb.StrNew("text/plain"))
			body := mrb.AryNewFromValues(mrb.StrNew("ok:" + path.String()))
			return mrb.AryNewFromValues(rt.MrbFixnumValue(200), hdrs, body)
		}, mrb.ArgsReq(1))
		app, err := mrb.Funcall(appCls.Value(), "new")
		if err != nil {
			mrb.Close()
			return nil, 0, err
		}
		return mrb, app, nil
	})
	if err != nil {
		t.Fatalf("NewSharedPoolServer: %v", err)
	}
	ps.Start()
	defer func() { _ = ps.Stop() }()

	url := fmt.Sprintf("http://%s/hello", ps.Addr())
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				resp, err := http.Get(url)
				if err != nil {
					errs <- err
					return
				}
				b, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != 200 || string(b) != "ok:/hello" {
					errs <- fmt.Errorf("status=%d body=%q", resp.StatusCode, string(b))
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestPoolServerRackHijack(t *testing.T) {
	ps, err := rack.NewSharedPoolServer(rack.PoolOptions{
		Host:    "127.0.0.1",
		Port:    0,
		Workers: 1,
	}, func(shared *rt.SharedRuntime) (*rt.MrbState, rt.Value, error) {
		mrb := rt.OpenShared(shared)
		if _, err := mrb.Require("io"); err != nil {
			mrb.Close()
			return nil, 0, err
		}
		if _, err := mrb.Require("oruby/rack"); err != nil {
			mrb.Close()
			return nil, 0, err
		}
		appCls := mrb.DefineClass("HijackApp", mrb.ObjectClass())
		appCls.DefineMethod("call", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			env := mrb.GetArgsFirst()
			canHijack, _ := rt.Funcall(mrb, env, "[]", mrb.StrNew("rack.hijack?"))
			if !canHijack.Bool() {
				return mrb.Raise(mrb.ERuntimeError(), "rack.hijack? is false")
			}
			hjProc, _ := rt.Funcall(mrb, env, "[]", mrb.StrNew("rack.hijack"))
			ioVal, err := rt.Funcall(mrb, hjProc, "call")
			if err != nil {
				return mrb.RaiseError(err)
			}
			raw := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\nhello-hijack"
			if _, err := rt.Funcall(mrb, ioVal, "write", mrb.StrNew(raw)); err != nil {
				return mrb.RaiseError(err)
			}
			_, _ = rt.Funcall(mrb, ioVal, "close")
			return mrb.AryNewFromValues(rt.MrbFixnumValue(-1), mrb.HashNew(), mrb.AryNew())
		}, mrb.ArgsReq(1))
		app, err := mrb.Funcall(appCls.Value(), "new")
		if err != nil {
			mrb.Close()
			return nil, 0, err
		}
		return mrb, app, nil
	})
	if err != nil {
		t.Fatalf("NewSharedPoolServer: %v", err)
	}
	ps.Start()
	defer func() { _ = ps.Stop() }()

	conn, err := net.Dial("tcp", ps.Addr())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_, err = conn.Write([]byte("GET /cable HTTP/1.1\r\nHost: localhost\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n"))
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(got), "101 Switching Protocols") || !strings.Contains(string(got), "hello-hijack") {
		t.Fatalf("unexpected hijack response: %q", string(got))
	}
}
