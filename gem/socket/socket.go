//go:build darwin || linux || freebsd || windows

// Package socket implements Ruby's socket library on top of Go syscall and
// net packages. Sockets are IO objects over plain file descriptors (Windows:
// socket handles); this file has what is the same everywhere, the system
// call primitives are in socket_unix.go and socket_windows.go, the Ruby
// classes in socket.rb.
package socket

import (
	"context"
	_ "embed"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
)

//go:embed socket.rb
var socketRb []byte

func init() {
	oruby.LazyGem("socket", func(mrb *oruby.MrbState) interface{} {
		mrb.Resolve("io")
		bs := mrb.DefineClass("BasicSocket", mrb.ClassGet("IO"))
		sock := mrb.DefineClass("Socket", bs)
		consts := mrb.DefineModuleUnder(sock, "Constants")
		for name, v := range constants() {
			consts.Const(name, v)
			sock.Const(name, v)
		}
		def := func(name string, n int, f oruby.MrbFuncT) {
			sock.DefineClassMethod("__"+name, f, rt.ArgsReq(uint32(n)))
		}
		// takes one more argument, for the call's name in errors
		defCall := func(name string, n int, f oruby.MrbFuncT) {
			sock.DefineClassMethod("__"+name, f, rt.ArgsArg(uint32(n), 1))
		}
		def("socket", 3, sysSocket)
		defCall("bind", 2, sysBind)
		defCall("connect", 3, sysConnect)
		def("listen", 2, sysListen)
		def("accept", 2, sysAccept)
		def("getsockname", 1, sysGetsockname)
		def("getpeername", 1, sysGetpeername)
		def("setsockopt", 4, sysSetsockopt)
		def("getsockopt", 3, sysGetsockopt)
		def("shutdown", 2, sysShutdown)
		defCall("send", 4, sysSend)
		defCall("recv", 4, sysRecv)
		def("socketpair", 3, sysSocketpair)
		def("getaddrinfo", 6, sysGetaddrinfo)
		def("getnameinfo", 2, sysGetnameinfo)
		def("pack_in", 2, packIn)
		def("unpack_in", 1, unpackIn)
		def("pack_un", 1, packUn)
		def("unpack_un", 1, unpackUn)
		def("sa_family", 1, saFamily)
		def("send_io", 2, sysSendIO)
		def("recv_io", 1, sysRecvIO)
		def("gethostname", 0, func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
			h, err := os.Hostname()
			if err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.StrNew(h)
		})
		def("getservbyname", 2, sysGetservbyname)
		def("getservbyport", 2, sysGetservbyport)
		def("ip_address_list", 0, ipAddressList)
		def("set_nonblock", 2, sysSetNonblock)
		// TCPServer.new and a TCPSocket's local address set SO_REUSEADDR
		// where it lets a server rebind a port in TIME_WAIT; Windows lets
		// a second server take a port in use with it, MRI leaves it off
		def("reuseaddr?", 0, func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
			return mrb.BoolValue(runtime.GOOS != "windows")
		})
		// pack format of struct linger: Winsock's has two u_shorts
		def("linger_format", 0, func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
			if runtime.GOOS == "windows" {
				return mrb.StrNew("SS")
			}
			return mrb.StrNew("ii")
		})
		rb.LoadRuby(mrb, "socket.rb", socketRb)
		platformInit(mrb, sock)
		initIfaddrs(mrb, sock)
		bs.DefineMethod("timeout", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
			return mrb.GetIV(self, "@__timeout")
		}, mrb.ArgsNone())
		bs.DefineMethod("timeout=", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
			v := mrb.GetArgsFirst()
			if !v.IsNil() && !v.IsInt() && !v.IsFloat() {
				if mrb.RespondTo(v, mrb.Intern("to_f")) {
					fv, err := rt.Funcall(mrb, v, "to_f")
					if err != nil {
						return mrb.RaiseError(err)
					}
					v = fv.Value()
				} else {
					return rb.TypeError(mrb, errors.New("can't convert timeout into Float"))
				}
			}
			mrb.SetIV(self, "@__timeout", v)
			return v
		}, mrb.ArgsReq(1))
		return nil
	})
}

func fdArg(v oruby.Value) int { return int(v.Int64()) }

// resErr raises Socket::ResolutionError with error_code
func resErr(mrb *oruby.MrbState, msg string, code int) oruby.MrbValue {
	cls := rb.ClassPath(mrb, "Socket::ResolutionError")
	if cls.IsNil() {
		return mrb.Raise(rb.ClassPath(mrb, "SocketError"), msg)
	}
	exc, err := rt.Funcall(mrb, cls.Value(), "new", mrb.StrNew(msg), code)
	if err != nil {
		return mrb.Exc().Value()
	}
	return mrb.RaiseObj(exc)
}

// sysErr raises Errno for the error of a system call, IO::EAGAINWaitReadable
// etc. for EAGAIN. op is "r" or "w" for non-blocking calls, "" otherwise;
// call is what MRI names in the message: "accept(2)", "bind(2) for ...".
func sysErr(mrb *oruby.MrbState, err error, op, call string) oruby.MrbValue {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return mrb.RaiseError(err)
	}
	msg := errno.Error()
	if msg != "" {
		msg = strings.ToUpper(msg[:1]) + msg[1:]
	}
	name := errnoName(errno)
	// EWOULDBLOCK is EAGAIN but on Windows, where Winsock's would-block is
	// EWOULDBLOCK and MRI raises IO::EWOULDBLOCKWaitReadable for it
	again := errno == syscall.EAGAIN || errno == syscall.EWOULDBLOCK
	if (again || errno == syscall.EINPROGRESS) && op != "" {
		prefix := "IO::EAGAIN"
		if errno != syscall.EAGAIN && again {
			prefix = "IO::EWOULDBLOCK"
		}
		wait := prefix + "WaitReadable"
		detail := call + " would block"
		if errno == syscall.EINPROGRESS {
			wait, detail = "IO::EINPROGRESSWaitWritable", "connect(2) would block"
		} else if op == "w" {
			wait = prefix + "WaitWritable"
		}
		if cls := rb.ClassPath(mrb, wait); !cls.IsNil() {
			return mrb.Raise(cls, msg+" - "+detail)
		}
	}
	if call != "" {
		msg += " - " + call
	}
	if name != "" {
		if cls := rb.ClassPath(mrb, "Errno::"+name); !cls.IsNil() {
			return mrb.Raise(cls, msg)
		}
	}
	return mrb.RaiseError(err)
}

// -- sockaddr -----------------------------------------------------------------

func sockaddrToBytes(sa syscall.Sockaddr) []byte {
	switch a := sa.(type) {
	case *syscall.SockaddrInet4:
		b := make([]byte, 16)
		putFamily(b, syscall.AF_INET, 16)
		binary.BigEndian.PutUint16(b[2:], uint16(a.Port))
		copy(b[4:8], a.Addr[:])
		return b
	case *syscall.SockaddrInet6:
		b := make([]byte, 28)
		putFamily(b, syscall.AF_INET6, 28)
		binary.BigEndian.PutUint16(b[2:], uint16(a.Port))
		copy(b[8:24], a.Addr[:])
		binary.LittleEndian.PutUint32(b[24:], a.ZoneId)
		return b
	case *syscall.SockaddrUnix:
		name := a.Name
		if name == "@" && runtime.GOOS == "linux" {
			// Go reports an unnamed Linux socket (a bare family) as "@"
			name = ""
		}
		b := make([]byte, unixPathOffset+len(name)+1)
		putFamily(b, syscall.AF_UNIX, len(b))
		copy(b[unixPathOffset:], name)
		if unixFullSize {
			full := make([]byte, unixPathOffset+unixPathMax)
			copy(full, b)
			putFamily(full, syscall.AF_UNIX, len(b))
			return full
		}
		return b
	}
	return nil
}

func bytesToSockaddr(b []byte) (syscall.Sockaddr, error) {
	if len(b) < 2 {
		return nil, errors.New("too short sockaddr")
	}
	switch getFamily(b) {
	case syscall.AF_INET:
		if len(b) < 8 {
			return nil, errors.New("too short sockaddr")
		}
		sa := &syscall.SockaddrInet4{Port: int(binary.BigEndian.Uint16(b[2:]))}
		copy(sa.Addr[:], b[4:8])
		return sa, nil
	case syscall.AF_INET6:
		if len(b) < 24 {
			return nil, errors.New("too short sockaddr")
		}
		sa := &syscall.SockaddrInet6{Port: int(binary.BigEndian.Uint16(b[2:]))}
		copy(sa.Addr[:], b[8:24])
		if len(b) >= 28 {
			sa.ZoneId = binary.LittleEndian.Uint32(b[24:])
		}
		return sa, nil
	case syscall.AF_UNIX:
		name := string(b[unixPathOffset:])
		if i := strings.IndexByte(name, 0); i >= 0 {
			name = name[:i]
		}
		return &syscall.SockaddrUnix{Name: name}, nil
	}
	return nil, syscall.EAFNOSUPPORT
}

func saArg(mrb *oruby.MrbState, v oruby.Value) (syscall.Sockaddr, oruby.MrbValue) {
	b, err := rb.Bytes(mrb, v)
	if err != nil {
		return nil, rb.TypeError(mrb, err)
	}
	sa, err := bytesToSockaddr(b)
	if err != nil {
		return nil, rb.Raise(mrb, "ArgumentError", "%v", err)
	}
	return sa, nil
}

func binStr(mrb *oruby.MrbState, b []byte) oruby.Value {
	v := mrb.BytesValue(b)
	return mrb.Call(v, "force_encoding", mrb.StrNew("ASCII-8BIT"))
}

func saFamily(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	b, err := rb.Bytes(mrb, mrb.GetArgsFirst())
	if err != nil || len(b) < 2 {
		return mrb.NilValue()
	}
	return rt.Integer(getFamily(b))
}

func packIn(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	port, err := portNumber(mrb, a[0])
	if err != nil {
		return resErr(mrb, "getaddrinfo: nodename nor servname provided, or not known", eaiNoname)
	}
	host := "127.0.0.1"
	switch {
	case a[1].IsNil():
	case a[1].Type() == oruby.MrbTTInteger:
		n := uint32(a[1].Int64())
		host = net.IPv4(byte(n>>24), byte(n>>16), byte(n>>8), byte(n)).String()
	default:
		host, err = rb.Str(mrb, a[1])
		if err != nil {
			return rb.TypeError(mrb, err)
		}
	}
	ip, err := resolveOne(host)
	if err != nil {
		return resErr(mrb, "getaddrinfo: nodename nor servname provided, or not known", eaiNoname)
	}
	if ip4 := ip.To4(); ip4 != nil && !strings.Contains(host, ":") {
		sa := &syscall.SockaddrInet4{Port: port}
		copy(sa.Addr[:], ip4)
		return binStr(mrb, sockaddrToBytes(sa))
	}
	sa := &syscall.SockaddrInet6{Port: port}
	copy(sa.Addr[:], ip.To16())
	return binStr(mrb, sockaddrToBytes(sa))
}

func formatIPv6(addr [16]byte) string {
	v4mapped := true
	for i := 0; i < 10; i++ {
		if addr[i] != 0 {
			v4mapped = false
			break
		}
	}
	if v4mapped && addr[10] == 0xff && addr[11] == 0xff {
		return "::ffff:" + net.IP(addr[12:16]).String()
	}
	return net.IP(addr[:]).String()
}

func unpackIn(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	sa, exc := saArg(mrb, mrb.GetArgsFirst())
	if exc != nil {
		return exc
	}
	switch a := sa.(type) {
	case *syscall.SockaddrInet4:
		return mrb.Value([]interface{}{a.Port, net.IP(a.Addr[:]).String()})
	case *syscall.SockaddrInet6:
		return mrb.Value([]interface{}{a.Port, formatIPv6(a.Addr)})
	}
	return rb.Raise(mrb, "ArgumentError", "not an AF_INET/AF_INET6 sockaddr")
}

func packUn(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	path, err := rb.Str(mrb, mrb.GetArgsFirst())
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	if strings.ContainsRune(path, 0) {
		return rb.Raise(mrb, "ArgumentError", "string contains null byte")
	}
	if len(path) >= unixPathMax {
		return rb.Raise(mrb, "ArgumentError", "too long unix socket path (%d bytes given but %d bytes max)", len(path), unixPathMax)
	}
	b := make([]byte, unixPathOffset+unixPathMax)
	putFamily(b, syscall.AF_UNIX, len(b))
	copy(b[unixPathOffset:], path)
	return binStr(mrb, b)
}

func unpackUn(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	b, err := rb.Bytes(mrb, mrb.GetArgsFirst())
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	if len(b) < 2 || getFamily(b) != syscall.AF_UNIX {
		return rb.Raise(mrb, "ArgumentError", "not an AF_UNIX sockaddr")
	}
	name := string(b[unixPathOffset:])
	if i := strings.IndexByte(name, 0); i >= 0 {
		name = name[:i]
	}
	return mrb.StrNew(name)
}

// -- syscalls -----------------------------------------------------------------

// errClosed ends a wait for a socket that another thread closed
var errClosed = rt.EError("IOError", "stream closed in another thread")

// callFor is call with the address a[i] describes, a String of socket.rb's
// (Socket.__for), if there is one
func callFor(call string, a []oruby.Value, i int) string {
	if len(a) <= i || a[i].IsNil() {
		return call
	}
	return call + " for " + a[i].String()
}

// sendCall and recvCall: the call socket.rb's method makes in MRI, the last
// argument of __send and __recv when it is not the usual one
func sendCall(a []oruby.Value) string {
	if len(a) > 4 {
		return a[4].String()
	}
	if !a[3].IsNil() {
		return "sendto(2)"
	}
	return "send(2)"
}

func recvCall(a []oruby.Value) string {
	if len(a) > 4 {
		return a[4].String()
	}
	return "recvfrom(2)"
}

// -- resolution ---------------------------------------------------------------

func portNumber(mrb *oruby.MrbState, v oruby.Value) (int, error) {
	switch v.Type() {
	case oruby.MrbTTInteger:
		return int(v.Int64()), nil
	case oruby.MrbTTFalse:
		if v.IsNil() {
			return 0, nil
		}
	}
	s, err := rb.Str(mrb, v)
	if err != nil {
		return 0, err
	}
	if s == "" {
		return 0, nil
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n, nil
	}
	return net.LookupPort("tcp", s)
}

func resolveOne(host string) (net.IP, error) {
	switch host {
	case "", "0.0.0.0", "<any>":
		return net.IPv4zero, nil
	case "<broadcast>":
		return net.IPv4bcast, nil
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		return ip, nil
	}
	ips, err := net.LookupIP(host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if ip.To4() != nil {
			return ip, nil
		}
	}
	return ips[0], nil
}

const (
	aiPassive     = 0x1
	aiCanonname   = 0x2
	aiNumericHost = 0x4
)

// getaddrinfo(host, service, family, socktype, protocol, flags)
// -> [[family, socktype, protocol, sockaddr, canonname], ...]
// inetAton parses the legacy IPv4 forms inet_aton(3) accepts and getaddrinfo
// takes as numeric hosts: "0", "127.1", "0x7f.0.0.1", "017700000001".
func inetAton(host string) net.IP {
	parts := strings.Split(host, ".")
	if len(parts) > 4 {
		return nil
	}
	var vals [4]uint64
	for i, p := range parts {
		if p == "" {
			return nil
		}
		v, err := strconv.ParseUint(p, 0, 32)
		if err != nil || strings.ContainsAny(p, "_") {
			return nil
		}
		vals[i] = v
	}
	n := len(parts)
	var addr uint64
	for i := 0; i < n-1; i++ {
		if vals[i] > 255 {
			return nil
		}
		addr |= vals[i] << (24 - 8*uint(i))
	}
	last := vals[n-1]
	if last >= uint64(1)<<(8*uint(5-n)) {
		return nil
	}
	addr |= last
	return net.IPv4(byte(addr>>24), byte(addr>>16), byte(addr>>8), byte(addr))
}

func sysGetaddrinfo(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	host := ""
	hostNil := a[0].IsNil()
	if !hostNil {
		h, err := rb.Str(mrb, a[0])
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		host = h
	}
	port, err := portNumber(mrb, a[1])
	if err != nil {
		return resErr(mrb, "getaddrinfo: nodename nor servname provided, or not known", eaiNoname)
	}
	family := int(a[2].Int64())
	if family != 0 && family != syscall.AF_INET && family != syscall.AF_INET6 {
		return resErr(mrb, "getaddrinfo: ai_family not supported", eaiFamily)
	}
	socktype := int(a[3].Int64())
	protocol := int(a[4].Int64())
	flags := int(a[5].Int64())

	var ips []net.IP
	canon := ""
	switch {
	case hostNil || host == "":
		if flags&aiPassive != 0 {
			ips = []net.IP{net.IPv6zero, net.IPv4zero}
		} else {
			ips = []net.IP{net.IPv6loopback, net.IPv4(127, 0, 0, 1)}
		}
	case host == "<any>":
		ips = []net.IP{net.IPv4zero}
	case host == "<broadcast>":
		ips = []net.IP{net.IPv4bcast}
	default:
		if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
			ips = []net.IP{ip}
			canon = host
		} else if ip := inetAton(host); ip != nil {
			ips = []net.IP{ip}
			canon = host
		} else if flags&aiNumericHost != 0 {
			return resErr(mrb, "getaddrinfo: nodename nor servname provided, or not known", eaiNoname)
		} else {
			var addrs []net.IPAddr
			var err error
			var cn string
			rt.BlockingCtx(mrb, func(ctx context.Context) {
				addrs, err = net.DefaultResolver.LookupIPAddr(ctx, host)
				if err == nil && len(addrs) > 0 && flags&aiCanonname != 0 {
					cn, _ = net.DefaultResolver.LookupCNAME(ctx, host)
				}
			})
			if err != nil {
				if err := rt.Interrupted(mrb); err != nil {
					return mrb.RaiseError(err)
				}
			}
			if err != nil || len(addrs) == 0 {
				return resErr(mrb, "getaddrinfo: nodename nor servname provided, or not known", eaiNoname)
			}
			for _, ad := range addrs {
				ips = append(ips, ad.IP)
			}
			canon = host
			if cn != "" {
				canon = strings.TrimSuffix(cn, ".")
			}
		}
	}
	if host == "localhost" {
		sort.SliceStable(ips, func(i, j int) bool { return ips[i].To4() == nil && ips[j].To4() != nil })
	}
	type st struct{ typ, proto int }
	var types []st
	switch {
	case socktype == 0 && protocol == 0:
		types = []st{{syscall.SOCK_STREAM, syscall.IPPROTO_TCP}, {syscall.SOCK_DGRAM, syscall.IPPROTO_UDP}, {syscall.SOCK_RAW, 0}}
	case socktype == syscall.SOCK_STREAM:
		types = []st{{socktype, syscall.IPPROTO_TCP}}
	case socktype == syscall.SOCK_DGRAM:
		types = []st{{socktype, syscall.IPPROTO_UDP}}
	default:
		types = []st{{socktype, protocol}}
	}
	if socktype == 0 && protocol != 0 {
		if protocol == syscall.IPPROTO_TCP {
			types = []st{{syscall.SOCK_STREAM, protocol}}
		} else if protocol == syscall.IPPROTO_UDP {
			types = []st{{syscall.SOCK_DGRAM, protocol}}
		}
	}
	if protocol != 0 && socktype != 0 {
		types = []st{{socktype, protocol}}
	}
	v6literal := strings.Contains(host, ":")
	res := mrb.AryNew()
	for _, ip := range ips {
		var sab []byte
		fam := syscall.AF_INET6
		if ip4 := ip.To4(); ip4 != nil && !v6literal && !(len(ip) == net.IPv6len && ip.Equal(net.IPv6zero)) {
			fam = syscall.AF_INET
			sa := &syscall.SockaddrInet4{Port: port}
			copy(sa.Addr[:], ip4)
			sab = sockaddrToBytes(sa)
		} else {
			sa := &syscall.SockaddrInet6{Port: port}
			copy(sa.Addr[:], ip.To16())
			sab = sockaddrToBytes(sa)
		}
		if family != 0 && family != fam {
			continue
		}
		for _, t := range types {
			entry := mrb.AryNew()
			rt.AryPush(mrb, entry.Value(), rt.Integer(fam))
			rt.AryPush(mrb, entry.Value(), rt.Integer(t.typ))
			rt.AryPush(mrb, entry.Value(), rt.Integer(t.proto))
			rt.AryPush(mrb, entry.Value(), binStr(mrb, sab))
			if flags&aiCanonname != 0 && canon != "" {
				rt.AryPush(mrb, entry.Value(), mrb.StrNew(canon))
			} else {
				rt.AryPush(mrb, entry.Value(), mrb.NilValue())
			}
			rt.AryPush(mrb, res.Value(), entry.Value())
		}
	}
	if res.Len() == 0 {
		return resErr(mrb, "getaddrinfo: Address family for hostname not supported", eaiFamily)
	}
	return res
}

func sysGetnameinfo(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	b, err := rb.Bytes(mrb, a[0])
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	sa, err := bytesToSockaddr(b)
	if err != nil {
		return resErr(mrb, "getnameinfo: "+err.Error(), eaiFamily)
	}
	flags := int(a[1].Int64())
	var host string
	var port int
	switch s := sa.(type) {
	case *syscall.SockaddrInet4:
		host, port = net.IP(s.Addr[:]).String(), s.Port
	case *syscall.SockaddrInet6:
		host, port = formatIPv6(s.Addr), s.Port
	default:
		return resErr(mrb, "getnameinfo: ai_family not supported", eaiFamily)
	}
	if flags&niNumericHost == 0 {
		var names []string
		var err error
		mrb.Blocking(func() {
			names, err = net.LookupAddr(host)
		})
		if err == nil && len(names) > 0 {
			host = strings.TrimSuffix(names[0], ".")
		}
	}
	serv := strconv.Itoa(port)
	if flags&niNumericServ == 0 {
		proto := "tcp"
		if flags&niDgram != 0 {
			proto = "udp"
		}
		if name := serviceName(port, proto); name != "" {
			serv = name
		}
	}
	return mrb.Value([]string{host, serv})
}

var (
	servicesOnce sync.Once
	services     map[string]string // "port/proto" -> name
)

// serviceName looks up the service name of port in /etc/services
func serviceName(port int, proto string) string {
	servicesOnce.Do(func() {
		services = map[string]string{}
		data, err := os.ReadFile(servicesFile())
		if err != nil {
			return
		}
		for _, line := range strings.Split(string(data), "\n") {
			if i := strings.IndexByte(line, '#'); i >= 0 {
				line = line[:i]
			}
			f := strings.Fields(line)
			if len(f) < 2 {
				continue
			}
			if _, ok := services[f[1]]; !ok {
				services[f[1]] = f[0]
			}
		}
	})
	return services[strconv.Itoa(port)+"/"+proto]
}

func sysGetservbyport(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	proto := "tcp"
	if !a[1].IsNil() {
		proto = a[1].String()
	}
	if name := serviceName(int(a[0].Int64()), proto); name != "" {
		return mrb.StrNew(name)
	}
	return mrb.NilValue()
}

func sysGetservbyname(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	name, err := rb.Str(mrb, a[0])
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	proto := "tcp"
	if !a[1].IsNil() {
		proto = a[1].String()
	}
	if n, err := strconv.Atoi(name); err == nil {
		return rt.Integer(n)
	}
	p, err := net.LookupPort(proto, name)
	if err != nil {
		return mrb.Raise(rb.ClassPath(mrb, "SocketError"), "no such service "+name+"/"+proto)
	}
	return rt.Integer(p)
}

func ipAddressList(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	res := mrb.AryNew()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return res
	}
	for _, ad := range addrs {
		ipn, ok := ad.(*net.IPNet)
		if !ok {
			continue
		}
		rt.AryPush(mrb, res.Value(), mrb.StrNew(ipn.IP.String()))
	}
	return res
}

func errnoName(e syscall.Errno) string {
	for name, v := range errnoNames {
		if v == e {
			return name
		}
	}
	return ""
}

var errnoNames = map[string]syscall.Errno{
	"EADDRINUSE": syscall.EADDRINUSE, "EADDRNOTAVAIL": syscall.EADDRNOTAVAIL, "EAFNOSUPPORT": syscall.EAFNOSUPPORT,
	"EAGAIN": syscall.EAGAIN, "EALREADY": syscall.EALREADY, "EBADF": syscall.EBADF, "ECONNABORTED": syscall.ECONNABORTED,
	"ECONNREFUSED": syscall.ECONNREFUSED, "ECONNRESET": syscall.ECONNRESET, "EDESTADDRREQ": syscall.EDESTADDRREQ,
	"EHOSTUNREACH": syscall.EHOSTUNREACH, "EINPROGRESS": syscall.EINPROGRESS, "EINTR": syscall.EINTR,
	"EINVAL": syscall.EINVAL, "EISCONN": syscall.EISCONN, "EMSGSIZE": syscall.EMSGSIZE, "ENETDOWN": syscall.ENETDOWN,
	"ENETUNREACH": syscall.ENETUNREACH, "ENOBUFS": syscall.ENOBUFS, "ENOENT": syscall.ENOENT,
	"ENOPROTOOPT": syscall.ENOPROTOOPT, "ENOTCONN": syscall.ENOTCONN, "ENOTSOCK": syscall.ENOTSOCK,
	"EOPNOTSUPP": syscall.EOPNOTSUPP, "EPIPE": syscall.EPIPE, "EPROTONOSUPPORT": syscall.EPROTONOSUPPORT,
	"EPROTOTYPE": syscall.EPROTOTYPE, "ETIMEDOUT": syscall.ETIMEDOUT, "EACCES": syscall.EACCES,
	"EPERM": syscall.EPERM, "ENAMETOOLONG": syscall.ENAMETOOLONG, "EEXIST": syscall.EEXIST,
	"ENOTDIR": syscall.ENOTDIR, "ESOCKTNOSUPPORT": syscall.ESOCKTNOSUPPORT,
}
