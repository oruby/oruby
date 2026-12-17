//go:build oruby_pure

package hiredis_test

import (
	"bufio"
	"net"
	"strings"
	"testing"

	_ "github.com/oruby/oruby/goext/hiredis"
	"github.com/oruby/oruby/pure"
)

func TestHiredisReaderPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("hiredis"); err != nil {
		t.Fatalf("require hiredis: %v", err)
	}
	hMod := mrb.ModuleGet("Hiredis")
	rCls, err := mrb.ConstGet(hMod, mrb.Intern("Reader"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := mrb.Funcall(rCls, "new")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.Funcall(r, "feed", mrb.StrNew("+OK\r\n:42\r\n$5\r\nhello\r\n$-1\r\n*2\r\n$3\r\nfoo\r\n$3\r\nbar\r\n-ERR nope\r\n")); err != nil {
		t.Fatal(err)
	}

	var got []string
	for i := 0; i < 6; i++ {
		v, err := mrb.Funcall(r, "gets")
		if err != nil {
			t.Fatal(err)
		}
		s, err := mrb.Inspect(v)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	hasData, err := mrb.Funcall(r, "has_data?")
	if err != nil {
		t.Fatal(err)
	}
	if hasData != pure.FalseValue() {
		t.Fatalf("has_data? = %v, want false", hasData)
	}
	want := `["OK", 42, "hello", nil, ["foo", "bar"], #<RuntimeError: ERR nope>]`
	if "["+strings.Join(got, ", ")+"]" != want {
		t.Fatalf("got [%s], want %s", strings.Join(got, ", "), want)
	}
}

func TestHiredisConnectionPure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		br := bufio.NewReader(conn)
		line, _ := br.ReadString('\n')
		if strings.HasPrefix(line, "*1") {
			_, _ = br.ReadString('\n')
			_, _ = br.ReadString('\n')
			_, _ = conn.Write([]byte("+PONG\r\n"))
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int64
	for _, ch := range portStr {
		port = port*10 + int64(ch-'0')
	}

	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("hiredis"); err != nil {
		t.Fatalf("require hiredis: %v", err)
	}
	hMod := mrb.ModuleGet("Hiredis")
	cCls, err := mrb.ConstGet(hMod, mrb.Intern("Connection"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := mrb.Funcall(cCls, "new")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.Funcall(c, "connect", mrb.StrNew(host), pure.IntValue(port)); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if _, err := mrb.Funcall(c, "write", mrb.AryNewFromValues(mrb.StrNew("PING"))); err != nil {
		t.Fatalf("write: %v", err)
	}
	res, err := mrb.Funcall(c, "read")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if res.String() != "PONG" {
		t.Fatalf("read = %q, want PONG", res.String())
	}
	if connP, err := mrb.Funcall(c, "connected?"); err != nil || connP != pure.TrueValue() {
		t.Fatalf("connected? before disconnect = %v, %v", connP, err)
	}
	if _, err := mrb.Funcall(c, "disconnect"); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	if connP, err := mrb.Funcall(c, "connected?"); err != nil || connP != pure.FalseValue() {
		t.Fatalf("connected? after disconnect = %v, %v", connP, err)
	}
	<-done
}
