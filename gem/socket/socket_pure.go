//go:build oruby_pure

package socket

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "github.com/oruby/oruby/gem/io"
	"github.com/oruby/oruby/pure"
)

// sockFail raises a socket operation's error as MRI does: an OS error as
// its Errno class with the system's text (Errno::EPIPE "Broken pipe", which
// Puma rescues as a client that went away), a closed connection as IOError,
// anything else as SocketError.
func sockFail(mrb *pure.MrbState, err error) pure.MrbValue {
	var en syscall.Errno
	if errors.As(err, &en) {
		return mrb.SysFail(en)
	}
	if errors.Is(err, net.ErrClosed) {
		if c := mrb.ClassGet("IOError"); c != nil {
			return mrb.Raise(c, "closed stream")
		}
	}
	return mrb.Raise(mrb.ClassGet("SocketError"), err.Error())
}

// halfCloser is a connection whose directions close apart: TCP and UNIX.
type halfCloser interface {
	CloseRead() error
	CloseWrite() error
}

type pureSocketConn struct {
	mu       sync.Mutex
	conn     net.Conn
	reader   *bufio.Reader
	listener net.Listener
	udp      *net.UDPConn
	file     *os.File
	closed   bool
	eof      bool
	path     string // a UNIXServer's path
	dgram    bool   // conn reads whole messages: never through reader

	readClosed, writeClosed bool // by close_read, close_write
}

func (s *pureSocketConn) ensureReader() *bufio.Reader {
	if s.reader == nil && s.conn != nil {
		s.reader = bufio.NewReader(s.conn)
	}
	return s.reader
}

func closeConn(s *pureSocketConn) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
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
}

// read is one read of what the socket has, waiting for it.
func (s *pureSocketConn) read(buf []byte) (int, error) {
	if s.dgram {
		return s.conn.Read(buf)
	}
	return s.ensureReader().Read(buf)
}

// socketType is a socket type as Ruby gives it: a number, or a name with or
// without SOCK_.
func socketType(mrb *pure.MrbState, v pure.Value) (int, error) {
	if v.IsInt() {
		return int(v.Int()), nil
	}
	if v.Type() == pure.MrbTTFloat {
		return int(v.Float()), nil
	}
	if !v.IsString() && !v.IsSymbol() {
		name := mrb.ClassName(mrb.ObjClass(v))
		if v.IsNil() {
			name = "nil"
		}
		return 0, mrb.Errorf(mrb.ETypeError(), "no implicit conversion of %s into Integer", name)
	}
	name := mrb.String(v)
	switch strings.TrimPrefix(name, "SOCK_") {
	case "STREAM":
		return 1, nil
	case "DGRAM":
		return 2, nil
	case "RAW":
		return 3, nil
	case "SEQPACKET":
		return 5, nil
	}
	return 0, mrb.Errorf(mrb.ClassGet("SocketError"), "unknown socket type: %s", name)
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
			closeConn(getSock(self))
			return pure.NilValue()
		}, mrb.ArgsNone())
		basicSock.DefineMethod("closed?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			return pure.BoolValue(s == nil || s.closed)
		}, mrb.ArgsNone())
		basicSock.DefineMethod("flush", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue { return self }, mrb.ArgsNone())
		// true until sync= says otherwise
		basicSock.DefineMethod("sync", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			v := mrb.GetIV(self, "@__oruby_sync")
			return pure.BoolValue(v.IsNil() || v.Truthy())
		}, mrb.ArgsNone())
		basicSock.DefineMethod("setsockopt", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue { return pure.IntValue(0) }, mrb.ArgsAny())
		basicSock.DefineMethod("getsockopt", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue { return mrb.StringValue("\x00\x00\x00\x00") }, mrb.ArgsAny())
		basicSock.DefineMethod("shutdown", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s != nil && s.conn != nil {
				how := 2
				if a := mrb.GetArgs(); len(a) > 0 {
					if a[0].IsInt() {
						how = int(a[0].Int())
					} else {
						name := mrb.String(a[0])
						var ok bool
						if how, ok = map[string]int{"RD": 0, "WR": 1, "RDWR": 2}[strings.TrimPrefix(name, "SHUT_")]; !ok {
							return mrb.Raise(sockErr, "unknown shutdown argument: "+name)
						}
					}
					if how < 0 || how > 2 {
						return mrb.Raise(mrb.EArgumentError(), "`how' should be either :SHUT_RD, :SHUT_WR, :SHUT_RDWR")
					}
				}
				if tc, ok := s.conn.(halfCloser); ok {
					switch how {
					case 0:
						_ = tc.CloseRead()
					case 1:
						_ = tc.CloseWrite()
					default:
						if _, ok := s.conn.(*net.UnixConn); ok {
							_, _ = tc.CloseRead(), tc.CloseWrite()
						} else {
							_ = s.conn.Close()
						}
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
			if s.readClosed {
				return mrb.Raise(ioErr, "not opened for reading")
			}
			args := mrb.GetArgs()
			var n int64 = -1
			if len(args) >= 1 && !args[0].IsNil() {
				n = args[0].Int()
			}
			r := s.ensureReader()
			if n < 0 {
				var b []byte
				var err error
				mrb.Blocking(func() { b, err = io.ReadAll(r) })
				if err != nil {
					return sockFail(mrb, err)
				}
				s.eof = true
				return mrb.StrNewBinaryOwned(b)
			}
			buf := make([]byte, n)
			var readN int
			var err error
			mrb.Blocking(func() { readN, err = io.ReadFull(r, buf) })
			if err == io.EOF && readN == 0 {
				s.eof = true
				return pure.NilValue()
			}
			if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
				return sockFail(mrb, err)
			}
			return mrb.StrNewBinaryOwned(buf[:readN])
		}, mrb.ArgsOpt(2))
		readPartialFn := func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.closed || s.conn == nil {
				return mrb.Raise(ioErr, "closed stream")
			}
			if s.readClosed {
				return mrb.Raise(ioErr, "not opened for reading")
			}
			n := int(mrb.GetArgsFirst().Int())
			if n <= 0 {
				return mrb.StringValue("")
			}
			buf := make([]byte, n)
			var readN int
			var err error
			mrb.Blocking(func() { readN, err = s.read(buf) })
			if readN == 0 && err == io.EOF {
				s.eof = true
				return mrb.Raise(eofErr, "end of file reached")
			}
			if err != nil && err != io.EOF {
				return sockFail(mrb, err)
			}
			return mrb.StrNewBinaryOwned(buf[:readN])
		}
		basicSock.DefineMethod("readpartial", readPartialFn, mrb.ArgsArg(1, 1))
		basicSock.DefineMethod("sysread", readPartialFn, mrb.ArgsArg(1, 1))
		// recvMsg is a recv(2): ok is false at the end of a stream, or when v
		// is the error raised
		recvMsg := func(mrb *pure.MrbState, self pure.Value) (v pure.MrbValue, ok bool) {
			s := getSock(self)
			if s == nil || s.closed || s.conn == nil {
				return mrb.Raise(ioErr, "closed stream"), false
			}
			if s.readClosed {
				return mrb.Raise(ioErr, "not opened for reading"), false
			}
			n := mrb.GetArgsFirst().Int()
			if n < 0 {
				return mrb.Raise(mrb.EArgumentError(), fmt.Sprintf("negative length %d given", n)), false
			}
			buf := make([]byte, n)
			var readN int
			var err error
			mrb.Blocking(func() { readN, err = s.read(buf) })
			if err == io.EOF {
				s.eof = true
				return pure.NilValue(), false
			}
			if err != nil {
				return sockFail(mrb, err), false
			}
			return mrb.StrNewBinaryOwned(buf[:readN]), true
		}
		basicSock.DefineMethod("recv", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			v, _ := recvMsg(mrb, self)
			return v
		}, mrb.ArgsArg(1, 1))
		basicSock.DefineMethod("read_nonblock", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.closed || s.conn == nil {
				return mrb.Raise(ioErr, "closed stream")
			}
			if s.readClosed {
				return mrb.Raise(ioErr, "not opened for reading")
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
			var readN int
			var err error
			if !s.dgram && s.ensureReader().Buffered() > 0 {
				readN, err = s.reader.Read(buf)
			} else {
				// one read(2) of what is there, as MRI's read_nonblock
				readN, err = readNonblock(s.conn, buf)
				if err == errWouldBlock {
					if !exc {
						return mrb.SymbolValue(mrb.Intern("wait_readable"))
					}
					return mrb.Raise(mrb.ClassGetUnder(mrb.ClassGet("IO"), "EAGAINWaitReadable"),
						"Resource temporarily unavailable - read would block")
				}
				if err == nil && readN == 0 {
					err = io.EOF
				}
			}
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
				return sockFail(mrb, err)
			}
			data := mrb.StrNewBinaryOwned(buf[:readN])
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
			if s.writeClosed {
				return mrb.Raise(ioErr, "not opened for writing")
			}
			args := mrb.GetArgs()
			if len(args) > 1 && args[len(args)-1].IsHash() {
				args = args[:len(args)-1]
			}
			if len(args) < 1 {
				return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments")
			}
			data := []byte(mrb.String(args[0]))
			var n int
			var err error
			mrb.Blocking(func() { n, err = s.conn.Write(data) })
			if err != nil {
				return sockFail(mrb, err)
			}
			return pure.IntValue(int64(n))
		}, mrb.ArgsAny())
		// wait_readable(timeout = nil): self once there is data or EOF, nil
		// when the timeout passes first
		basicSock.DefineMethod("wait_readable", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.closed || s.conn == nil {
				return self
			}
			if s.reader != nil && s.reader.Buffered() > 0 {
				return self
			}
			d := time.Duration(-1)
			if args := mrb.GetArgs(); len(args) > 0 && !args[0].IsNil() {
				f, err := mrb.Funcall(args[0], "to_f")
				if err != nil {
					return mrb.RaiseError(err)
				}
				d = time.Duration(f.Float() * float64(time.Second))
			}
			var ok bool
			mrb.Blocking(func() { ok = waitReadable(s.conn, d) })
			if !ok {
				return pure.NilValue()
			}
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
			var holder any = s.conn
			if s.conn == nil && s.listener != nil {
				holder = s.listener
			} else if s.conn == nil && s.udp != nil {
				holder = s.udp
			}
			if fd, ok := rawFd(holder); ok {
				return pure.IntValue(int64(fd))
			}
			if fc, ok := holder.(interface{ File() (*os.File, error) }); ok {
				f, err := fc.File()
				if err != nil {
					return sockFail(mrb, err)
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
			if s.readClosed {
				return mrb.Raise(ioErr, "not opened for reading")
			}
			var line []byte
			var err error
			mrb.Blocking(func() { line, err = s.ensureReader().ReadBytes('\n') })
			if len(line) == 0 && err == io.EOF {
				s.eof = true
				return pure.NilValue()
			}
			if err != nil && err != io.EOF {
				return sockFail(mrb, err)
			}
			return mrb.StrNewBinaryOwned(line)
		}, mrb.ArgsOpt(2))
		writeFn := func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.closed || s.conn == nil {
				return mrb.Raise(ioErr, "closed stream")
			}
			if s.writeClosed {
				return mrb.Raise(ioErr, "not opened for writing")
			}
			total := 0
			for _, a := range mrb.GetArgs() {
				b := []byte(mrb.String(a))
				var n int
				var err error
				mrb.Blocking(func() { n, err = s.conn.Write(b) })
				if err != nil {
					return sockFail(mrb, err)
				}
				total += n
			}
			return pure.IntValue(int64(total))
		}
		basicSock.DefineMethod("write", writeFn, mrb.ArgsAny())
		// send(mesg, flags): the flags are not supported
		basicSock.DefineMethod("send", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.closed || s.conn == nil {
				return mrb.Raise(ioErr, "closed stream")
			}
			msg := mrb.GetArgsFirst()
			if !msg.IsString() {
				return mrb.Raise(mrb.ETypeError(), fmt.Sprintf("no implicit conversion of %s into String", mrb.ClassName(mrb.ObjClass(msg))))
			}
			b := []byte(msg.String())
			var n int
			var err error
			mrb.Blocking(func() { n, err = s.conn.Write(b) })
			if err != nil {
				return sockFail(mrb, err)
			}
			return pure.IntValue(int64(n))
		}, mrb.ArgsArg(2, 1))
		// close_read, close_write: one direction, the socket with the second
		closeHalf := func(read bool) pure.MrbFuncT {
			return func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
				s := getSock(self)
				if s == nil || s.closed {
					return pure.NilValue()
				}
				c, ok := s.conn.(halfCloser)
				if !ok {
					return mrb.Raise(ioErr, "closing non-duplex IO")
				}
				var err error
				if read && !s.readClosed {
					s.readClosed, err = true, c.CloseRead()
				} else if !read && !s.writeClosed {
					s.writeClosed, err = true, c.CloseWrite()
				}
				if s.readClosed && s.writeClosed {
					return mrb.Call(self, "close").Value()
				}
				// as MRI, nothing to say of a peer that went away
				if err != nil && !errors.Is(err, syscall.ENOTCONN) {
					return sockFail(mrb, err)
				}
				return pure.NilValue()
			}
		}
		basicSock.DefineMethod("close_read", closeHalf(true), mrb.ArgsNone())
		basicSock.DefineMethod("close_write", closeHalf(false), mrb.ArgsNone())
		basicSock.DefineMethod("syswrite", writeFn, mrb.ArgsReq(1))
		basicSock.DefineMethod("__oruby_go_syswrite", writeFn, mrb.ArgsReq(1)) // IO.copy_stream's
		basicSock.DefineMethod("puts", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.closed || s.conn == nil {
				return mrb.Raise(ioErr, "closed stream")
			}
			if s.writeClosed {
				return mrb.Raise(ioErr, "not opened for writing")
			}
			for _, a := range mrb.GetArgs() {
				str := mrb.String(a)
				if !strings.HasSuffix(str, "\n") {
					str += "\n"
				}
				var err error
				mrb.Blocking(func() { _, err = s.conn.Write([]byte(str)) })
				if err != nil {
					return sockFail(mrb, err)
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
		// local_address / remote_address: Addrinfo of the socket's ends
		// (Puma's Binder#loc_addr_str)
		sockAddrinfo := func(mrb *pure.MrbState, a net.Addr) pure.MrbValue {
			var ip net.IP
			var port int
			kind := "TCP"
			switch ta := a.(type) {
			case *net.TCPAddr:
				ip, port = ta.IP, ta.Port
			case *net.UDPAddr:
				ip, port, kind = ta.IP, ta.Port, "UDP"
			default:
				return pure.NilValue()
			}
			host := "0.0.0.0"
			if ip != nil {
				host = ip.String()
			}
			obj := mrb.Call(addrCls.Value(), "allocate")
			_ = mrb.SetIV(obj, "@ip", mrb.StringValue(host))
			_ = mrb.SetIV(obj, "@port", pure.IntValue(int64(port)))
			_ = mrb.SetIV(obj, "@socktype", mrb.StringValue(kind))
			return obj
		}
		ipSock.DefineMethod("local_address", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			switch {
			case s == nil:
			case s.conn != nil:
				return sockAddrinfo(mrb, s.conn.LocalAddr())
			case s.listener != nil:
				return sockAddrinfo(mrb, s.listener.Addr())
			case s.udp != nil:
				return sockAddrinfo(mrb, s.udp.LocalAddr())
			}
			return mrb.Raise(mrb.ClassGet("IOError"), "closed stream")
		}, mrb.ArgsNone())
		ipSock.DefineMethod("remote_address", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.conn == nil {
				return mrb.SysFail(syscall.ENOTCONN)
			}
			return sockAddrinfo(mrb, s.conn.RemoteAddr())
		}, mrb.ArgsNone())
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
				mrb.Blocking(func() { conn, err = net.DialTimeout("tcp", net.JoinHostPort(host, port), timeout) })
			} else {
				mrb.Blocking(func() { conn, err = net.Dial("tcp", net.JoinHostPort(host, port)) })
			}
			if err != nil {
				// a refused or unreachable connect is its Errno, as MRI's
				// rsock_syserr_fail_host_port
				if v, ok := mrb.SysFailDetail(err, fmt.Sprintf("connect(2) for %q port %s", host, port)); ok {
					return v
				}
				return sockFail(mrb, err)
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
		// Socket.tcp(host, port, local_host = nil, local_port = nil,
		// connect_timeout:, resolv_timeout:, open_timeout:, fast_fallback:):
		// a connected TCPSocket here (MRI's is a Socket; both are IO with the
		// same reads and writes). A local address is not supported.
		sockCls.DefineClassMethod("tcp", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			args := mrb.GetArgs()
			var timeout pure.Value
			if n := len(args); n > 0 && args[n-1].IsHash() {
				opts := args[n-1]
				args = args[:n-1]
				for _, k := range []string{"connect_timeout", "open_timeout"} {
					if v := mrb.HashGet(opts, mrb.SymbolValue(mrb.Intern(k))); !v.IsNil() {
						timeout = v
						break
					}
				}
			}
			if len(args) < 2 || len(args) > 4 {
				return mrb.Raise(mrb.EArgumentError(), fmt.Sprintf("wrong number of arguments (given %d, expected 2..4)", len(args)))
			}
			if len(args) > 2 && !args[2].IsNil() {
				return mrb.Raise(mrb.ENotImpError(), "Socket.tcp with a local address is not supported")
			}
			newArgs := []pure.Value{args[0], args[1]}
			if !timeout.IsNil() && timeout != 0 {
				opts := mrb.HashNew()
				mrb.HashSet(opts, mrb.SymbolValue(mrb.Intern("connect_timeout")), timeout)
				newArgs = append(newArgs, opts)
			}
			sock, err := mrb.Funcall(tcpSock.Value(), "new", newArgs...)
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
				return sockFail(mrb, err)
			}
			mrb.DataSetInterface(self, &pureSocketConn{listener: ln})
			return self
		}, mrb.ArgsArg(1, 1))
		tcpSrv.DefineMethod("accept", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.listener == nil || s.closed {
				return mrb.Raise(ioErr, "closed stream")
			}
			// another Ruby thread runs while this one waits (as a client of it)
			var conn net.Conn
			var err error
			mrb.Blocking(func() { conn, err = s.listener.Accept() })
			if err != nil {
				return sockFail(mrb, err)
			}
			obj := mrb.Call(tcpSock, "allocate")
			mrb.DataSetInterface(obj.Value(), &pureSocketConn{conn: conn})
			return obj
		}, mrb.ArgsNone())
		tcpSrv.DefineMethod("accept_nonblock", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.listener == nil || s.closed {
				return mrb.Raise(ioErr, "closed stream")
			}
			exc := true
			if kw := mrb.GetArgs(); len(kw) > 0 && kw[len(kw)-1].IsHash() {
				if ev := mrb.HashGet(kw[len(kw)-1], mrb.SymbolValue(mrb.Intern("exception"))); !ev.IsNil() {
					exc = ev.Truthy()
				}
			}
			conn, err := acceptNonblock(s.listener)
			if err == errWouldBlock {
				if !exc {
					return mrb.SymbolValue(mrb.Intern("wait_readable"))
				}
				return mrb.Raise(mrb.ClassGetUnder(mrb.ClassGet("IO"), "EAGAINWaitReadable"),
					"Resource temporarily unavailable - accept(2) would block")
			}
			if err != nil {
				return sockFail(mrb, err)
			}
			obj := mrb.Call(tcpSock, "allocate")
			mrb.DataSetInterface(obj.Value(), &pureSocketConn{conn: conn})
			return obj
		}, mrb.ArgsAny())
		tcpSrv.DefineMethod("listen", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			return pure.IntValue(0)
		}, mrb.ArgsReq(1))

		// UNIXSocket and UNIXServer (drb/unix needs them defined)
		unixSock := mrb.DefineClass("UNIXSocket", basicSock)
		unixSrv := mrb.DefineClass("UNIXServer", unixSock)
		pure.MrbSetInstanceTT(unixSock, pure.MrbTTCData)
		pure.MrbSetInstanceTT(unixSrv, pure.MrbTTCData)
		// a String or what #to_path gives, as MRI takes a socket path
		unixPath := func(mrb *pure.MrbState) (string, error) {
			p := mrb.GetArgsFirst()
			if !p.IsString() && mrb.RespondTo(p, mrb.Intern("to_path")) {
				var err error
				if p, err = mrb.Funcall(p, "to_path"); err != nil {
					return "", err
				}
			}
			if !p.IsString() {
				return "", mrb.Errorf(mrb.ETypeError(), "no implicit conversion of %s into String", mrb.ClassName(mrb.ObjClass(p)))
			}
			return p.String(), nil
		}
		unixSock.DefineMethod("initialize", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			path, err := unixPath(mrb)
			if err != nil {
				return mrb.RaiseError(err)
			}
			var conn net.Conn
			mrb.Blocking(func() { conn, err = net.Dial("unix", path) })
			if err != nil {
				if v, ok := mrb.SysFailDetail(err, "connect(2) for "+path); ok {
					return v
				}
				return sockFail(mrb, err)
			}
			mrb.DataSetInterface(self, &pureSocketConn{conn: conn})
			return self
		}, mrb.ArgsReq(1))
		unixSock.DefineClassMethod("open", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			sock, err := mrb.Funcall(self, "new", mrb.GetArgs()...)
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
		}, mrb.ArgsReq(1))
		// pair(type = SOCK_STREAM, protocol = 0): two connected sockets, or
		// the block's value, closing them
		pairFn := func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			args := mrb.GetArgs()
			socktype, protocol := 1, 0
			var err error
			if len(args) > 0 {
				if socktype, err = socketType(mrb, args[0]); err != nil {
					return mrb.RaiseError(err)
				}
			}
			if len(args) > 1 {
				protocol = int(args[1].Int())
			}
			conns, err := socketPair(socktype, protocol)
			if err != nil {
				if v, ok := mrb.SysFailDetail(err, "socketpair(2)"); ok {
					return v
				}
				return sockFail(mrb, err)
			}
			var socks [2]pure.Value
			for i, c := range conns {
				socks[i] = mrb.Call(self, "allocate").Value()
				mrb.DataSetInterface(socks[i], &pureSocketConn{conn: c, dgram: socktype != 1})
			}
			pair := mrb.AryNewFromValues(socks[0], socks[1])
			blk := mrb.GetArgsBlock()
			if blk.IsNil() {
				return pair
			}
			// also when the block breaks or throws
			defer func() {
				for _, c := range socks {
					closeConn(getSock(c))
				}
			}()
			res, err := mrb.Yield(blk, pair)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return res
		}
		unixSock.DefineClassMethod("pair", pairFn, mrb.ArgsOpt(2))
		unixSock.DefineClassMethod("socketpair", pairFn, mrb.ArgsOpt(2))
		unixSock.DefineMethod("recvfrom", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			data, ok := recvMsg(mrb, self)
			if !ok {
				return data
			}
			return mrb.AryNewFromValues(data.Value(), mrb.AryNewFromValues(mrb.StringValue("AF_UNIX"), mrb.StringValue("")))
		}, mrb.ArgsArg(1, 1))
		// the socket's own path: the server's, "" for a client (as MRI)
		unixSock.DefineMethod("path", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			if s := getSock(self); s != nil {
				return mrb.StringValue(s.path)
			}
			return mrb.StringValue("")
		}, mrb.ArgsNone())
		unixSock.DefineMethod("addr", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			p, _ := mrb.Funcall(self, "path")
			return mrb.AryNewFromValues(mrb.StringValue("AF_UNIX"), p)
		}, mrb.ArgsNone())
		unixSock.DefineMethod("peeraddr", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			peer := ""
			if s := getSock(self); s != nil && s.conn != nil && s.conn.RemoteAddr() != nil {
				peer = s.conn.RemoteAddr().String()
			}
			return mrb.AryNewFromValues(mrb.StringValue("AF_UNIX"), mrb.StringValue(peer))
		}, mrb.ArgsNone())
		unixSrv.DefineMethod("initialize", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			path, err := unixPath(mrb)
			if err != nil {
				return mrb.RaiseError(err)
			}
			ln, err := net.Listen("unix", path)
			if err != nil {
				return sockFail(mrb, err)
			}
			// MRI leaves the socket file when the server closes
			if ul, ok := ln.(*net.UnixListener); ok {
				ul.SetUnlinkOnClose(false)
			}
			mrb.DataSetInterface(self, &pureSocketConn{listener: ln, path: path})
			return self
		}, mrb.ArgsReq(1))
		unixSrv.DefineMethod("accept", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			s := getSock(self)
			if s == nil || s.listener == nil || s.closed {
				return mrb.Raise(ioErr, "closed stream")
			}
			// another Ruby thread runs while this one waits (as a client of it)
			var conn net.Conn
			var err error
			mrb.Blocking(func() { conn, err = s.listener.Accept() })
			if err != nil {
				return sockFail(mrb, err)
			}
			obj := mrb.Call(unixSock, "allocate")
			mrb.DataSetInterface(obj.Value(), &pureSocketConn{conn: conn})
			return obj
		}, mrb.ArgsNone())
		unixSrv.DefineMethod("listen", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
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
				return sockFail(mrb, err)
			}
			s.udp = pc
			return pure.IntValue(0)
		}, mrb.ArgsReq(2))

		// Socket class helpers
		sockCls.DefineClassMethod("gethostname", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			name, err := os.Hostname()
			if err != nil {
				return sockFail(mrb, err)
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
			return mrb.StrNewBinaryOwned(buf)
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
				return sockFail(mrb, err)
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
				return sockFail(mrb, err)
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
			_ = mrb.SetIV(obj, "@socktype", mrb.StringValue("TCP"))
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
		addrCls.DefineMethod("ip_unpack", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.AryNewFromValues(mrb.GetIV(self, "@ip"), mrb.GetIV(self, "@port"))
		}, mrb.ArgsNone())
		addrCls.DefineMethod("ipv4_loopback?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			ip := net.ParseIP(mrb.GetIV(self, "@ip").String())
			return pure.BoolValue(ip != nil && ip.To4() != nil && ip.IsLoopback())
		}, mrb.ArgsNone())
		addrCls.DefineMethod("ipv6_loopback?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			ip := net.ParseIP(mrb.GetIV(self, "@ip").String())
			return pure.BoolValue(ip != nil && ip.To4() == nil && ip.IsLoopback())
		}, mrb.ArgsNone())
		addrCls.DefineMethod("ip?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return pure.BoolValue(net.ParseIP(mrb.GetIV(self, "@ip").String()) != nil)
		}, mrb.ArgsNone())
		addrCls.DefineMethod("to_s", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@ip")
		}, mrb.ArgsNone())
		addrCls.DefineMethod("inspect", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			ip := mrb.GetIV(self, "@ip").String()
			kind := mrb.GetIV(self, "@socktype")
			if kind.IsNil() {
				return mrb.StringValue("#<Addrinfo: " + ip + ">")
			}
			if strings.Contains(ip, ":") {
				ip = "[" + ip + "]"
			}
			return mrb.StringValue(fmt.Sprintf("#<Addrinfo: %s:%s %s>", ip, mrb.String(mrb.GetIV(self, "@port")), kind.String()))
		}, mrb.ArgsNone())

		return sockCls
	})
}
