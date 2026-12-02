//go:build oruby_pure

package socket_test

import (
	"os"
	"testing"

	_ "github.com/oruby/oruby/gem/socket"
	"github.com/oruby/oruby/pure"
)

func TestSocketPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("socket"); err != nil {
		t.Fatalf("require socket failed: %v", err)
	}

	sockCls, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("Socket"))
	if err != nil {
		t.Fatalf("ConstGet Socket failed: %v", err)
	}
	wantHost, _ := os.Hostname()
	if got := mrb.Call(sockCls, "gethostname").String(); got != wantHost {
		t.Fatalf("Socket.gethostname = %q, want %q", got, wantHost)
	}

	srvCls, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("TCPServer"))
	if err != nil {
		t.Fatalf("ConstGet TCPServer failed: %v", err)
	}
	cliCls, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("TCPSocket"))
	if err != nil {
		t.Fatalf("ConstGet TCPSocket failed: %v", err)
	}

	srv := mrb.Call(srvCls, "new", "127.0.0.1", 0)
	defer mrb.Call(srv, "close")

	addr := mrb.Call(srv, "addr")
	port := mrb.Call(addr, "[]", 1).Int()
	if port <= 0 {
		t.Fatalf("unexpected ephemeral port: %d", port)
	}

	accepted := make(chan pure.MrbValue, 1)
	go func() {
		// Connect from Go using net.Dial? No, connect from Ruby on main goroutine after accept goroutine?
		// Actually TCPServer#accept blocks; let's connect first (kernel listens immediately) then accept!
		accepted <- nil
	}()
	<-accepted

	cli := mrb.Call(cliCls, "new", "127.0.0.1", port)
	defer mrb.Call(cli, "close")

	peer := mrb.Call(srv, "accept")
	defer mrb.Call(peer, "close")

	mrb.Call(cli, "puts", "hello pure socket")
	line := mrb.Call(peer, "gets").String()
	if line != "hello pure socket\n" {
		t.Fatalf("got %q, want %q", line, "hello pure socket\n")
	}
}
