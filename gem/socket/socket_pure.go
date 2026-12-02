//go:build oruby_pure

package socket

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "github.com/oruby/oruby/gem/io"
	"github.com/oruby/oruby/pure"
)

type pureSocketConn struct {
	mu       sync.Mutex
	conn     net.Conn
	reader   *bufio.Reader
	listener net.Listener
	udp      *net.UDPConn
	file     *os.File
	closed   bool
	eof      bool
}

func (s *pureSocketConn) ensureReader() *bufio.Reader {
	if s.reader == nil && s.conn != nil {
		s.reader = bufio.NewReader(s.conn)
	}
	return s.reader
}

func netAddrToRuby(mrb *pure.MrbState, a net.Addr) pure.Value {
	if a == nil {
		return pure.NilValue()
	}
	var family, host string
	var port int
	switch ta := a.(type) {
	case *net.TCPAddr:
		port = ta.Port
		if ta.IP != nil {
			host = ta.IP.String()
			if ta.IP.To4() != nil {
				family = "AF_INET"
			} else {
				family = "AF_INET6"
			}
		} else {
			family = "AF_INET"
			host = "0.0.0.0"
		}
	case *net.UDPAddr:
		port = ta.Port
		if ta.IP != nil {
			host = ta.IP.String()
			if ta.IP.To4() != nil {
				family = "AF_INET"
			} else {
				family = "AF_INET6"
			}
		} else {
			family = "AF_INET"
			host = "0.0.0.0"
		}
	default:
		h, p, err := net.SplitHostPort(a.String())
		if err != nil {
			return mrb.AryNewFromValues(mrb.StringValue("AF_UNSPEC"), pure.IntValue(0), mrb.StringValue(a.String()), mrb.StringValue(a.String()))
		}
		host = h
		port, _ = strconv.Atoi(p)
		family = "AF_INET"
		if strings.Contains(host, ":") {
			family = "AF_INET6"
		}
	}
	return mrb.AryNewFromValues(
		mrb.StringValue(family),
		pure.IntValue(int64(port)),
		mrb.StringValue(host),
		mrb.StringValue(host),
	)
}

func init() {
	pure.LazyGem("socket", func(mrb *pure.MrbState) any {
		_, _ = mrb.Require("io")

		ioCls := mrb.ClassGet("IO")
		if ioCls == nil {
			ioCls = mrb.ObjectClass()
		}
		ioErr := mrb.ClassGet("IOError")
		if ioErr == nil {
			ioErr = mrb.EStandardError()
		}
		eofErr := mrb.ClassGet("EOFError")
		if eofErr == nil {
			eofErr = ioErr
		}
		sockErr := mrb.DefineClass("SocketError", mrb.EStandardError())
		basicSock := mrb.DefineClass("BasicSocket", ioCls)
		ipSock := mrb.DefineClass("IPSocket", basicSock)
		tcpSock := mrb.DefineClass("TCPSocket", ipSock)
		tcpSrv := mrb.DefineClass("TCPServer", ipSock)
		udpSock := mrb.DefineClass("UDPSocket", ipSock)
		sockCls := mrb.DefineClass("Socket", basicSock)
		addrCls := mrb.DefineClass("Addrinfo", mrb.ObjectClass())

		getSock := func(self pure.Value) *pureSocketConn {
			s, _ := mrb.DataGetInterface(self).(*pureSocketConn)
			return s
		}

		// Constants
		consts := mrb.DefineModuleUnder(sockCls, "Constants")
		for name, val := range map[string]int64{
			"AF_UNSPEC":    0,
			"AF_UNIX":      1,
			"AF_LOCAL":     1,
			"AF_INET":      2,
			"AF_INET6":     30,
			"PF_UNSPEC":    0,
			"PF_UNIX":      1,
			"PF_INET":      2,
			"PF_INET6":     30,
			"SOCK_STREAM":  1,
			"SOCK_DGRAM":   2,
			"SOCK_RAW":     3,
			"IPPROTO_IP":   0,
			"IPPROTO_TCP":  6,
			"IPPROTO_UDP":  17,
			"IPPROTO_IPV6": 41,
			"SOL_SOCKET":   0xffff,
			"SO_REUSEADDR": 0x0004,
			"SO_KEEPALIVE": 0x0008,
			"SO_RCVBUF":    0x1002,
			"SO_SNDBUF":    0x1001,
			"TCP_NODELAY":  1,
			"SHUT_RD":      0,
			"SHUT_WR":      1,
			"SHUT_RDWR":    2,
			"AI_PASSIVE":   1,
			"MSG_PEEK":     2,
			"MSG_DONTWAIT": 0x80,
			"SOMAXCONN":    128,
		} {
			v := pure.IntValue(val)
			consts.Const(name, v)
			sockCls.Const(name, v)
		}

		// BasicSocket
		basicSock.DefineClassMethod("do_not_reverse_lookup", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			return pure.TrueValue()
		}, mrb.ArgsNone())
		basicSock.DefineClassMethod("do_not_reverse_lookup=", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			return mrb.GetArgsFirst()
		}, mrb.ArgsReq(1))
		basicSock.DefineMethod("close", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil {
				return pure.NilValue()
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.closed {
				return pure.NilValue()
			}
			s.closed = true
			if s.conn != nil {
				_ = s.conn.Close()
			}
			if s.listener != nil {
				_ = s.listener.Close()
			}
			if s.udp != nil {
				_ = s.udp.Close()
			}
			if s.file != nil {
				_ = s.file.Close()
				s.file = nil
			}
			return pure.NilValue()
		}, mrb.ArgsNone())
		basicSock.DefineMethod("closed?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			return pure.BoolValue(s == nil || s.closed)
		}, mrb.ArgsNone())
		basicSock.DefineMethod("flush", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue { return self }, mrb.ArgsNone())
		basicSock.DefineMethod("setsockopt", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue { return pure.IntValue(0) }, mrb.ArgsAny())
		basicSock.DefineMethod("getsockopt", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue { return mrb.StringValue("\x00\x00\x00\x00") }, mrb.ArgsAny())
		basicSock.DefineMethod("shutdown", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s != nil && s.conn != nil {
				how := 2
				if a := mrb.GetArgs(); len(a) > 0 && a[0].IsInt() {
					how = int(a[0].Int())
				}
				if tc, ok := s.conn.(*net.TCPConn); ok {
					switch how {
					case 0:
						_ = tc.CloseRead()
					case 1:
						_ = tc.CloseWrite()
					default:
						_ = tc.Close()
					}
				}
			}
			return pure.IntValue(0)
		}, mrb.ArgsOpt(1))
		basicSock.DefineMethod("read", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.closed || s.conn == nil {
				return mrb.Raise(ioErr, "closed stream")
			}
			args := mrb.GetArgs()
			var n int64 = -1
			if len(args) >= 1 && !args[0].IsNil() {
				n = args[0].Int()
			}
			r := s.ensureReader()
			if n < 0 {
				b, err := io.ReadAll(r)
				if err != nil {
					return mrb.Raise(sockErr, err.Error())
				}
				s.eof = true
				return mrb.BytesValue(b)
			}
			buf := make([]byte, n)
			readN, err := io.ReadFull(r, buf)
			if err == io.EOF && readN == 0 {
				s.eof = true
				return pure.NilValue()
			}
			if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
				return mrb.Raise(sockErr, err.Error())
			}
			return mrb.BytesValue(buf[:readN])
		}, mrb.ArgsOpt(2))
		readPartialFn := func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.closed || s.conn == nil {
				return mrb.Raise(ioErr, "closed stream")
			}
			n := int(mrb.GetArgsFirst().Int())
			if n <= 0 {
				return mrb.StringValue("")
			}
			buf := make([]byte, n)
			readN, err := s.ensureReader().Read(buf)
			if readN == 0 && err == io.EOF {
				s.eof = true
				return mrb.Raise(eofErr, "end of file reached")
			}
			if err != nil && err != io.EOF {
				return mrb.Raise(sockErr, err.Error())
			}
			return mrb.BytesValue(buf[:readN])
		}
		basicSock.DefineMethod("readpartial", readPartialFn, mrb.ArgsArg(1, 1))
		basicSock.DefineMethod("sysread", readPartialFn, mrb.ArgsArg(1, 1))
		basicSock.DefineMethod("recv", readPartialFn, mrb.ArgsArg(1, 1))
		basicSock.DefineMethod("read_nonblock", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.closed || s.conn == nil {
				return mrb.Raise(ioErr, "closed stream")
			}
			args := mrb.GetArgs()
			exc := true
			if len(args) > 1 && args[len(args)-1].IsHash() {
				opts := args[len(args)-1]
				args = args[:len(args)-1]
				ev := mrb.HashGet(opts, mrb.SymbolValue(mrb.Intern("exception")))
				if !ev.IsNil() {
					exc = ev.Truthy()
				}
			}
			if len(args) < 1 {
				return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments")
			}
			n := int(args[0].Int())
			var bufVal pure.Value
			if len(args) >= 2 && !args[1].IsNil() {
				bufVal = args[1]
			}
			if n <= 0 {
				if !bufVal.IsNil() {
					_, _ = mrb.Funcall(bufVal, "replace", mrb.StringValue(""))
					return bufVal
				}
				return mrb.StringValue("")
			}
			buf := make([]byte, n)
			readN, err := s.ensureReader().Read(buf)
			if readN == 0 && err == io.EOF {
				s.eof = true
				if !bufVal.IsNil() {
					_, _ = mrb.Funcall(bufVal, "replace", mrb.StringValue(""))
				}
				if !exc {
					return pure.NilValue()
				}
				return mrb.Raise(eofErr, "end of file reached")
			}
			if err != nil && err != io.EOF {
				return mrb.Raise(sockErr, err.Error())
			}
			data := mrb.BytesValue(buf[:readN])
			if !bufVal.IsNil() {
				_, _ = mrb.Funcall(bufVal, "replace", data)
				return bufVal
			}
			return data
		}, mrb.ArgsAny())
		basicSock.DefineMethod("write_nonblock", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.closed || s.conn == nil {
				return mrb.Raise(ioErr, "closed stream")
			}
			args := mrb.GetArgs()
			if len(args) > 1 && args[len(args)-1].IsHash() {
				args = args[:len(args)-1]
			}
			if len(args) < 1 {
				return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments")
			}
			n, err := s.conn.Write([]byte(mrb.String(args[0])))
			if err != nil {
				return mrb.Raise(sockErr, err.Error())
			}
			return pure.IntValue(int64(n))
		}, mrb.ArgsAny())
		basicSock.DefineMethod("wait_readable", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return self
		}, mrb.ArgsOpt(1))
		basicSock.DefineMethod("wait_writable", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return self
		}, mrb.ArgsOpt(1))
		filenoFn := func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.closed {
				return mrb.Raise(ioErr, "closed stream")
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.file != nil {
				return pure.IntValue(int64(s.file.Fd()))
			}
			if fc, ok := s.conn.(interface{ File() (*os.File, error) }); ok {
				f, err := fc.File()
				if err != nil {
					return mrb.Raise(sockErr, err.Error())
				}
				s.file = f
				return pure.IntValue(int64(f.Fd()))
			}
			return mrb.Raise(ioErr, "no file descriptor")
		}
		basicSock.DefineMethod("fileno", filenoFn, mrb.ArgsNone())
		basicSock.DefineMethod("to_i", filenoFn, mrb.ArgsNone())
		basicSock.DefineMethod("gets", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.closed || s.conn == nil {
				return mrb.Raise(ioErr, "closed stream")
			}
			line, err := s.ensureReader().ReadBytes('\n')
			if len(line) == 0 && err == io.EOF {
				s.eof = true
				return pure.NilValue()
			}
			if err != nil && err != io.EOF {
				return mrb.Raise(sockErr, err.Error())
			}
			return mrb.BytesValue(line)
		}, mrb.ArgsOpt(2))
		writeFn := func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.closed || s.conn == nil {
				return mrb.Raise(ioErr, "closed stream")
			}
			total := 0
			for _, a := range mrb.GetArgs() {
				b := []byte(mrb.String(a))
				n, err := s.conn.Write(b)
				if err != nil {
					return mrb.Raise(sockErr, err.Error())
				}
				total += n
			}
			return pure.IntValue(int64(total))
		}
		basicSock.DefineMethod("write", writeFn, mrb.ArgsAny())
		basicSock.DefineMethod("syswrite", writeFn, mrb.ArgsReq(1))
		basicSock.DefineMethod("puts", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.closed || s.conn == nil {
				return mrb.Raise(ioErr, "closed stream")
			}
			for _, a := range mrb.GetArgs() {
				str := mrb.String(a)
				if !strings.HasSuffix(str, "\n") {
					str += "\n"
				}
				if _, err := s.conn.Write([]byte(str)); err != nil {
					return mrb.Raise(sockErr, err.Error())
				}
			}
			return pure.NilValue()
		}, mrb.ArgsAny())
		basicSock.DefineMethod("eof?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			return pure.BoolValue(s != nil && s.eof)
		}, mrb.ArgsNone())

		// IPSocket
		ipSock.DefineMethod("addr", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil {
				return pure.NilValue()
			}
			if s.conn != nil {
				return netAddrToRuby(mrb, s.conn.LocalAddr())
			}
			if s.listener != nil {
				return netAddrToRuby(mrb, s.listener.Addr())
			}
			if s.udp != nil {
				return netAddrToRuby(mrb, s.udp.LocalAddr())
			}
			return pure.NilValue()
		}, mrb.ArgsOpt(1))
		ipSock.DefineMethod("peeraddr", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.conn == nil {
				return pure.NilValue()
			}
			return netAddrToRuby(mrb, s.conn.RemoteAddr())
		}, mrb.ArgsOpt(1))
		ipSock.DefineClassMethod("getaddress", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			host := mrb.GetArgsFirst().String()
			ips, err := net.LookupHost(host)
			if err != nil || len(ips) == 0 {
				return mrb.Raise(sockErr, fmt.Sprintf("getaddrinfo: %v", err))
			}
			return mrb.StringValue(ips[0])
		}, mrb.ArgsReq(1))

		// TCPSocket
		pure.MrbSetInstanceTT(tcpSock, pure.MrbTTCData)
		tcpSock.DefineMethod("initialize", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			args := mrb.GetArgs()
			var timeout time.Duration
			if len(args) > 2 && args[len(args)-1].IsHash() {
				opts := args[len(args)-1]
				args = args[:len(args)-1]
				tv := mrb.HashGet(opts, mrb.SymbolValue(mrb.Intern("connect_timeout")))
				if !tv.IsNil() {
					var secs float64
					if tv.IsInt() {
						secs = float64(tv.Int())
					} else if tv.Type() == pure.MrbTTFloat {
						secs = tv.Float()
					}
					if secs > 0 {
						timeout = time.Duration(secs * float64(time.Second))
					}
				}
			}
			if len(args) < 2 {
				return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments")
			}
			host := args[0].String()
			if host == "" {
				host = "localhost"
			}
			var port string
			if args[1].IsInt() {
				port = strconv.FormatInt(args[1].Int(), 10)
			} else {
				port = args[1].String()
			}
			var conn net.Conn
			var err error
			if timeout > 0 {
				conn, err = net.DialTimeout("tcp", net.JoinHostPort(host, port), timeout)
			} else {
				conn, err = net.Dial("tcp", net.JoinHostPort(host, port))
			}
			if err != nil {
				return mrb.Raise(sockErr, err.Error())
			}
			mrb.DataSetInterface(self, &pureSocketConn{conn: conn})
			return self
		}, mrb.ArgsAny())
		tcpSock.DefineClassMethod("open", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			args := mrb.GetArgs()
			sock, err := mrb.Funcall(self, "new", args...)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if blk := mrb.GetArgsBlock(); !blk.IsNil() {
				res, err := mrb.Yield(blk, sock.Value())
				_, _ = mrb.Funcall(sock, "close")
				if err != nil {
					return mrb.RaiseError(err)
				}
				return res
			}
			return sock
		}, mrb.ArgsAny())

		// TCPServer
		pure.MrbSetInstanceTT(tcpSrv, pure.MrbTTCData)
		tcpSrv.DefineMethod("initialize", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			args := mrb.GetArgs()
			host := ""
			var port string
			switch len(args) {
			case 1:
				if args[0].IsInt() {
					port = strconv.FormatInt(args[0].Int(), 10)
				} else {
					port = args[0].String()
				}
			case 2:
				if !args[0].IsNil() {
					host = args[0].String()
				}
				if args[1].IsInt() {
					port = strconv.FormatInt(args[1].Int(), 10)
				} else {
					port = args[1].String()
				}
			default:
				return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments")
			}
			ln, err := net.Listen("tcp", net.JoinHostPort(host, port))
			if err != nil {
				return mrb.Raise(sockErr, err.Error())
			}
			mrb.DataSetInterface(self, &pureSocketConn{listener: ln})
			return self
		}, mrb.ArgsArg(1, 1))
		tcpSrv.DefineMethod("accept", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.listener == nil || s.closed {
				return mrb.Raise(ioErr, "closed stream")
			}
			conn, err := s.listener.Accept()
			if err != nil {
				return mrb.Raise(sockErr, err.Error())
			}
			obj := mrb.Call(tcpSock, "allocate")
			mrb.DataSetInterface(obj.Value(), &pureSocketConn{conn: conn})
			return obj
		}, mrb.ArgsNone())
		tcpSrv.DefineMethod("listen", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			return pure.IntValue(0)
		}, mrb.ArgsReq(1))

		// UDPSocket
		pure.MrbSetInstanceTT(udpSock, pure.MrbTTCData)
		udpSock.DefineMethod("initialize", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			mrb.DataSetInterface(self, &pureSocketConn{})
			return self
		}, mrb.ArgsOpt(1))
		udpSock.DefineMethod("bind", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			h, p := mrb.GetArgs2()
			host := ""
			if !h.IsNil() {
				host = h.String()
			}
			port := int(p.Int())
			pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(host), Port: port})
			if err != nil {
				return mrb.Raise(sockErr, err.Error())
			}
			s.udp = pc
			return pure.IntValue(0)
		}, mrb.ArgsReq(2))

		// Socket class helpers
		sockCls.DefineClassMethod("gethostname", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			name, err := os.Hostname()
			if err != nil {
				return mrb.Raise(sockErr, err.Error())
			}
			return mrb.StringValue(name)
		}, mrb.ArgsNone())
		sockCls.DefineClassMethod("pack_sockaddr_in", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			portV, hostV := mrb.GetArgs2()
			port := uint16(portV.Int())
			ip := net.IPv4(0, 0, 0, 0)
			if !hostV.IsNil() && hostV.String() != "" {
				if parsed := net.ParseIP(hostV.String()); parsed != nil {
					if v4 := parsed.To4(); v4 != nil {
						ip = v4
					}
				}
			}
			buf := make([]byte, 16)
			buf[0] = 16
			buf[1] = 2 // AF_INET
			binary.BigEndian.PutUint16(buf[2:4], port)
			copy(buf[4:8], ip.To4())
			return mrb.BytesValue(buf)
		}, mrb.ArgsReq(2))
		sockCls.DefineClassMethod("unpack_sockaddr_in", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			b := mrb.GetArgsFirst().Bytes()
			if len(b) < 8 {
				return mrb.Raise(mrb.EArgumentError(), "not an AF_INET sockaddr")
			}
			port := binary.BigEndian.Uint16(b[2:4])
			ip := net.IPv4(b[4], b[5], b[6], b[7]).String()
			return mrb.AryNewFromValues(pure.IntValue(int64(port)), mrb.StringValue(ip))
		}, mrb.ArgsReq(1))
		sockCls.DefineClassMethod("getaddrinfo", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			args := mrb.GetArgs()
			host := "localhost"
			if len(args) >= 1 && !args[0].IsNil() && args[0].String() != "" {
				host = args[0].String()
			}
			var port int64
			if len(args) >= 2 && !args[1].IsNil() {
				if args[1].IsInt() {
					port = args[1].Int()
				} else {
					port, _ = strconv.ParseInt(args[1].String(), 10, 64)
				}
			}
			ips, err := net.LookupIP(host)
			if err != nil {
				return mrb.Raise(sockErr, err.Error())
			}
			out := make([]pure.Value, 0, len(ips))
			for _, ip := range ips {
				fam := "AF_INET6"
				af := int64(30)
				if ip.To4() != nil {
					fam = "AF_INET"
					af = 2
				}
				out = append(out, mrb.AryNewFromValues(
					mrb.StringValue(fam),
					pure.IntValue(port),
					mrb.StringValue(host),
					mrb.StringValue(ip.String()),
					pure.IntValue(af),
					pure.IntValue(1),
					pure.IntValue(6),
				))
			}
			return mrb.AryNewFromValues(out...)
		}, mrb.ArgsArg(2, 4))
		sockCls.DefineClassMethod("ip_address_list", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			addrs, err := net.InterfaceAddrs()
			if err != nil {
				return mrb.Raise(sockErr, err.Error())
			}
			var out []pure.Value
			for _, a := range addrs {
				ipStr := a.String()
				if idx := strings.IndexByte(ipStr, '/'); idx >= 0 {
					ipStr = ipStr[:idx]
				}
				ai := mrb.Call(addrCls, "ip", mrb.StringValue(ipStr))
				out = append(out, ai.Value())
			}
			return mrb.AryNewFromValues(out...)
		}, mrb.ArgsNone())

		// Addrinfo
		addrCls.DefineClassMethod("ip", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			ip := mrb.GetArgsFirst().String()
			obj := mrb.Call(self, "allocate")
			_ = mrb.SetIV(obj, "@ip", mrb.StringValue(ip))
			_ = mrb.SetIV(obj, "@port", pure.IntValue(0))
			return obj
		}, mrb.ArgsReq(1))
		addrCls.DefineClassMethod("tcp", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			ipV, portV := mrb.GetArgs2()
			obj := mrb.Call(self, "allocate")
			_ = mrb.SetIV(obj, "@ip", ipV)
			_ = mrb.SetIV(obj, "@port", portV)
			return obj
		}, mrb.ArgsReq(2))
		addrCls.DefineMethod("ip_address", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@ip")
		}, mrb.ArgsNone())
		addrCls.DefineMethod("ip_port", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@port")
		}, mrb.ArgsNone())
		addrCls.DefineMethod("ipv4?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			ip := net.ParseIP(mrb.GetIV(self, "@ip").String())
			return pure.BoolValue(ip != nil && ip.To4() != nil)
		}, mrb.ArgsNone())
		addrCls.DefineMethod("ipv6?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			ip := net.ParseIP(mrb.GetIV(self, "@ip").String())
			return pure.BoolValue(ip != nil && ip.To4() == nil)
		}, mrb.ArgsNone())
		addrCls.DefineMethod("ip?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return pure.BoolValue(net.ParseIP(mrb.GetIV(self, "@ip").String()) != nil)
		}, mrb.ArgsNone())
		addrCls.DefineMethod("to_s", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@ip")
		}, mrb.ArgsNone())
		addrCls.DefineMethod("inspect", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.StringValue("#<Addrinfo: " + mrb.GetIV(self, "@ip").String() + ">")
		}, mrb.ArgsNone())

		return sockCls
	})
}
