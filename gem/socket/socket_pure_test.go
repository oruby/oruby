//go:build oruby_pure

package socket_test

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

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

// TestUNIXSocketPure: a UNIXServer accepts a UNIXSocket on a path, and
// closing it leaves the socket file, as MRI's does (drb/unix needs both).
func TestUNIXSocketPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("socket"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "s.sock")
	srvCls, _ := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("UNIXServer"))
	cliCls, _ := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("UNIXSocket"))
	srv := mrb.Call(srvCls, "new", path)
	if got := mrb.Call(srv, "path").String(); got != path {
		t.Fatalf("server path %q", got)
	}
	cli := mrb.Call(cliCls, "new", path)
	peer := mrb.Call(srv, "accept")
	mrb.Call(cli, "puts", "over unix")
	if line := mrb.Call(peer, "gets").String(); line != "over unix\n" {
		t.Fatalf("got %q", line)
	}
	if got := mrb.Call(mrb.Call(cli, "addr"), "inspect").String(); got != `["AF_UNIX", ""]` {
		t.Fatalf("client addr %s", got)
	}
	mrb.Call(peer, "close")
	mrb.Call(cli, "close")
	mrb.Call(srv, "close")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("socket file removed on close: %v", err)
	}
}

// A Ruby thread waiting in accept lets the main thread connect to it: the
// waits go through mrb.Blocking (a the Rails test application test hung here). MRI 4.1's output.
func TestSocketThreadsPure(t *testing.T) {
	compiler, _ := filepath.Abs("../../bin/orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	done := make(chan struct{})
	var v pure.Value
	var err error
	go func() {
		defer close(done)
		v, err = mrb.EvalString(`require "socket"
srv = TCPServer.new("127.0.0.1", 0)
port = srv.addr[1]
t = Thread.new { c = srv.accept; l = c.gets; c.write("echo:#{l}"); c.close; :served }
s = TCPSocket.new("127.0.0.1", port)
s.write("hi\n")
r = s.read
s.close
[r, t.value].inspect
`, "socket_threads_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("hung: accept kept the other threads from running")
	}
	if err != nil || v.String() != `["echo:hi\n", :served]` {
		t.Fatalf("got %v, %v", v.String(), err)
	}
}

// A refused connect is Errno::ECONNREFUSED with MRI's message, a
// SystemCallError that Capybara's server check retries on, not SocketError.
func TestTCPSocketRefusedPure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	if _, err := mrb.Require("socket"); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.EvalString(fmt.Sprintf(`
begin
  TCPSocket.new("127.0.0.1", %d)
  "connected"
rescue SystemCallError => e
  [e.class, e.errno == Errno::ECONNREFUSED::Errno, e.message].inspect
end
`, port), "refused.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	refused := "Connection refused"
	if runtime.GOOS == "windows" {
		refused = "No connection could be made because the target machine actively refused it." // MRI's there
	}
	want := fmt.Sprintf(`[Errno::ECONNREFUSED, true, "%s - connect(2) for \"127.0.0.1\" port %d"]`, refused, port)
	if got := mrb.String(v); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

// TCPServer#local_address is an Addrinfo Puma's binder unpacks.
func TestLocalAddressPure(t *testing.T) {
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	if _, err := mrb.Require("socket"); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.EvalString(`
s = TCPServer.new("127.0.0.1", 0)
a = s.to_io.local_address
port = a.ip_unpack[1]
c = TCPSocket.new("127.0.0.1", port)
r = c.remote_address
s.close; c.close
[a.class, a.ip_unpack.size, port > 0, a.ipv4?, a.ipv4_loopback?, a.ipv6_loopback?, a.inspect == "#<Addrinfo: 127.0.0.1:#{port} TCP>",
 r.ip_unpack == ["127.0.0.1", port], Addrinfo.tcp("::1", 80).inspect, Addrinfo.tcp("::1", 80).ipv6_loopback?].inspect
`, "local_address.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	want := `[Addrinfo, 2, true, true, true, false, true, true, "#<Addrinfo: [::1]:80 TCP>", true]`
	if got := mrb.String(v); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

// accept_nonblock, read_nonblock and wait_readable make one nonblocking
// call each, and IO.select takes a TCPServer: what Puma's accept loop and
// client reads use (Capybara's test server).
func TestNonblockSocketPure(t *testing.T) {
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	if _, err := mrb.Require("socket"); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.EvalString(`
s = TCPServer.new("127.0.0.1", 0)
r, w = IO.pipe
out = [IO.select([r, s], nil, nil, 0.05)]
out << (begin; s.accept_nonblock; rescue IO::WaitReadable => e; e.message; end)
out << s.accept_nonblock(exception: false)
c = TCPSocket.new("127.0.0.1", s.local_address.ip_port)
out << IO.select([r, s], nil, nil, 1).first.map(&:class)
a = s.accept_nonblock
out << a.read_nonblock(5, exception: false) << a.wait_readable(0.05)
c.write "hello"
out << a.wait_readable(1).equal?(a) << a.read_nonblock(5)
c.close
a.wait_readable(1)
out << a.read_nonblock(5, exception: false)
a.close; s.close
out.inspect
`, "nonblock.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	want := `[nil, "Resource temporarily unavailable - accept(2) would block", :wait_readable, [TCPServer], :wait_readable, nil, true, "hello", nil]`
	if got := mrb.String(v); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

// Writing to a connection the peer closed raises Errno::EPIPE (or
// ECONNRESET, ECONNABORTED on Windows), a SystemCallError Puma rescues as a client gone away, not
// SocketError with Go's message.
func TestSocketWriteClosedPeerPure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		if c, err := ln.Accept(); err == nil {
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	if _, err := mrb.Require("socket"); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.EvalString(fmt.Sprintf(`
s = TCPSocket.new("127.0.0.1", %d)
sleep 0.1
begin
  200.times { s.write("x" * 65536) }
  "written"
rescue SystemCallError => e
  [[Errno::EPIPE, Errno::ECONNRESET, Errno::ECONNABORTED].include?(e.class), e.message.include?("tcp")].inspect
end
`, port), "epipe.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != "[true, false]" {
		t.Fatalf("got %s", got)
	}
}

// Socket.tcp connects (redis-client probes its parameters at load time),
// with or without a block.
func TestSocketTCPPure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				buf := make([]byte, 4)
				n, _ := c.Read(buf)
				_, _ = c.Write(buf[:n])
			}()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	if _, err := mrb.Require("socket"); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.EvalString(fmt.Sprintf(`
s = Socket.tcp("127.0.0.1", %[1]d, connect_timeout: 2)
s.write("ping"); a = s.read(4); s.close
b = Socket.tcp("127.0.0.1", %[1]d) { |t| t.write("pong"); t.read(4) }
[a, b, Socket.respond_to?(:tcp)].inspect
`, port), "tcp.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != `["ping", "pong", true]` {
		t.Fatalf("got %s", got)
	}
}
