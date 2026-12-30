package nethttp

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/asn1"
	"errors"
	"fmt"
	"io"
	"net"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	rio "github.com/oruby/oruby/gem/io"
	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

// OpenSSL::SSL over crypto/tls: what MRI's ext/openssl/ossl_ssl.c has in C.
// The rest of OpenSSL::SSL is the release's openssl/ssl.rb and buffering.rb
// (mri/), its context's attributes are in openssl.rb.
//
// crypto/tls reads and writes a tlsPipe, a buffer in memory, and the
// primitives (ssl_connect, ssl_read, ...) move its bytes to and from the
// socket without blocking: like OpenSSL's they return :wait_readable or
// :wait_writable, and Ruby does the waiting (threads, signals and timeouts
// work as for any IO). Deadlines on a net.Conn would not do: a write that
// times out breaks a tls.Conn for good.

// -- the pipe -------------------------------------------------------------

// errNeedInput ends a tls.Conn read that finds the pipe empty; a temporary
// net.Error leaves the connection usable
type errNeedInput struct{}

func (errNeedInput) Error() string   { return "TLS input needed" }
func (errNeedInput) Timeout() bool   { return true }
func (errNeedInput) Temporary() bool { return true }

// tlsPipe is the net.Conn under a tls.Conn
type tlsPipe struct {
	mu     sync.Mutex
	cond   *sync.Cond
	in     []byte
	out    []byte
	buf    []byte // what a socket is read into; in is then a part of it
	eof    bool   // the peer closed its end
	cut    bool   // crypto/tls saw that end: no close_notify came before it
	closed bool
	// the handshake runs in a goroutine: a read of the empty pipe tells
	// events and waits for bytes
	handshake bool
	events    chan pipeEvent
}

// pipeEvent is what a handshake goroutine stopped for: input it needs (ask
// and done unset), a function to run on the Ruby thread, or its end
type pipeEvent struct {
	ask   func()
	reply chan struct{}
	done  bool
	err   error
}

func newTLSPipe() *tlsPipe {
	p := &tlsPipe{events: make(chan pipeEvent, 2)}
	p.cond = sync.NewCond(&p.mu)
	return p
}

func (p *tlsPipe) Read(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for asked := false; len(p.in) == 0; {
		switch {
		case p.closed:
			return 0, net.ErrClosed
		case p.eof:
			p.cut = true
			return 0, io.EOF
		case !p.handshake:
			return 0, errNeedInput{}
		}
		if !asked {
			asked = true
			p.events <- pipeEvent{}
		}
		p.cond.Wait()
	}
	n := copy(b, p.in)
	if p.in = p.in[n:]; len(p.in) == 0 {
		p.in = nil
	}
	return n, nil
}

func (p *tlsPipe) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return 0, net.ErrClosed
	}
	p.out = append(p.out, b...)
	return len(b), nil
}

// tlsSocketBytes is what one read of a socket takes: four full records
const tlsSocketBytes = 4 * (tlsRecordBytes + 256)

// sent drops n bytes of out; another thread may have written since. The
// space is kept for the next record.
func (p *tlsPipe) sent(n int) {
	p.mu.Lock()
	if n = min(n, len(p.out)); n == len(p.out) {
		p.out = p.out[:0]
	} else {
		p.out = p.out[n:]
	}
	p.mu.Unlock()
}

// fill gives crypto/tls what read reads, straight from the socket
func (p *tlsPipe) fill(read func([]byte) (int, bool, error)) (wait bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.buf == nil {
		p.buf = make([]byte, tlsSocketBytes)
	}
	buf := p.buf
	if len(p.in) > 0 { // still in p.buf
		buf = make([]byte, tlsSocketBytes)
	}
	n, wait, err := read(buf)
	switch {
	case wait || err != nil:
		return wait, err
	case n == 0:
		p.eof = true
	case len(p.in) > 0:
		p.in = append(slices.Clone(p.in), buf[:n]...)
	default:
		p.in = buf[:n]
	}
	p.cond.Broadcast()
	return false, nil
}

// feed gives the peer's bytes to crypto/tls, or its end (nil)
func (p *tlsPipe) feed(b []byte) {
	p.mu.Lock()
	if b == nil {
		p.eof = true
	} else {
		p.in = append(p.in, b...)
	}
	p.mu.Unlock()
	p.cond.Broadcast()
}

// Close ends a handshake that is under way too
func (p *tlsPipe) Close() error {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.cond.Broadcast()
	return nil
}

// ask runs fn on the Ruby thread and waits for it
func (p *tlsPipe) ask(fn func()) {
	p.mu.Lock()
	inHandshake := p.handshake
	p.mu.Unlock()
	if !inHandshake { // on the Ruby thread already
		fn()
		return
	}
	reply := make(chan struct{})
	p.events <- pipeEvent{ask: fn, reply: reply}
	<-reply
}

type pipeAddr struct{}

func (pipeAddr) Network() string { return "tcp" }
func (pipeAddr) String() string  { return "ruby" }

func (p *tlsPipe) LocalAddr() net.Addr              { return pipeAddr{} }
func (p *tlsPipe) RemoteAddr() net.Addr             { return pipeAddr{} }
func (p *tlsPipe) SetDeadline(time.Time) error      { return nil }
func (p *tlsPipe) SetReadDeadline(time.Time) error  { return nil }
func (p *tlsPipe) SetWriteDeadline(time.Time) error { return nil }

// -- sessions ---------------------------------------------------------------

// sslSession is an OpenSSL::SSL::Session
type sslSession struct {
	state *tls.ClientSessionState
	id    []byte
}

// sslSessionDER is what Session#to_der writes
type sslSessionDER struct {
	Magic         string `asn1:"utf8"`
	Ticket, State []byte
	Time, Timeout int64
}

const sessionMagic = "oruby session of Go crypto/tls"

// sslSessionCache is one connection's ClientSessionCache: it gives crypto/tls
// the session SSLSocket#session= set, and keeps the ones the server sends
type sslSessionCache struct {
	use   *tls.ClientSessionState
	got   *tls.ClientSessionState
	fresh bool // got has not been told to session_new_cb
}

func (c *sslSessionCache) Get(string) (*tls.ClientSessionState, bool) {
	return c.use, c.use != nil
}

func (c *sslSessionCache) Put(_ string, s *tls.ClientSessionState) {
	if s != nil {
		c.got, c.fresh = s, true
	}
}

// -- the socket -------------------------------------------------------------

type sslSock struct {
	ctx      rt.Value
	io       rt.Value // the socket under it when Go reads and writes that itself
	direct   bool
	pipe     *tlsPipe
	conn     *tls.Conn // nil before connect or accept
	server   bool
	verify   sslVerify
	sessions sslSessionCache
	pending  *pipeEvent // the handshake's event a step left unfinished
	ready    bool       // the handshake is done
	failed   bool
	unsent   int // bytes of a write whose record is not all sent
	verifyRC int
	verifyMs string
	cbErr    error  // what a callback raised
	shut     bool   // our close_notify is sent
	peerShut bool   // the peer has sent its own
	cutTold  bool   // the SSLError for a missing close_notify is raised
	buf      []byte // a record's bytes; plain is what no read has taken
	plain    []byte
	// a Ruby thread is in __send or __recv, which can switch threads: the
	// bytes of two must not mix
	sending, receiving bool
}

// sslHandle is what the SSLSocket holds. The handshake's goroutine reaches the
// sslSock through the config's callbacks, but not this: a socket dropped with
// its handshake under way is collected, and that ends the goroutine.
type sslHandle struct{ *sslSock }

func newSSLHandle(ctx, io rt.Value, direct bool) *sslHandle {
	h := &sslHandle{&sslSock{ctx: ctx, io: io, direct: direct, pipe: newTLSPipe()}}
	runtime.AddCleanup(h, func(p *tlsPipe) { p.Close() }, h.pipe)
	return h
}

func (s *sslSock) GCMark(mark func(rt.Value)) { mark(s.ctx); mark(s.io) }

// sslVerify is the context's part in checking the peer's certificate
type sslVerify struct {
	mode     int
	level    int              // the security level
	usage    x509.ExtKeyUsage // of the store, else ExtKeyUsageAny
	depth    int              // -1: any
	hostname string
	callback bool
	roots    *x509.CertPool
}

// sslConfigError is an error of the context, raised as an SSLError
type sslConfigError struct{ error }

func (e sslConfigError) Unwrap() error { return e.error }

func raiseSSLOr(mrb *rt.MrbState, err error) rt.MrbValue {
	var conf sslConfigError
	if errors.As(err, &conf) {
		return mrb.Raise(sslErrorClass(mrb), conf.Error())
	}
	return mrb.RaiseError(err)
}

func sslErrorClass(mrb *rt.MrbState) rt.RClass {
	return rb.ClassPath(mrb, "OpenSSL::SSL::SSLError")
}

// raiseSSL raises an SSLError as ossl_raise words it for call fn
func (s *sslSock) raiseSSL(mrb *rt.MrbState, self rt.Value, fn, msg string) rt.MrbValue {
	peer := "(null)"
	if v, err := rt.Funcall(mrb, self, "__peer"); err == nil && v.IsString() {
		peer = v.String()
	}
	return mrb.Raise(sslErrorClass(mrb), fmt.Sprintf("%s returned=1 errno=0 peeraddr=%s state=error: %s", fn, peer, msg))
}

// opensslMessage is OpenSSL's text for an error of crypto/tls, where it has one
func opensslMessage(err error) string {
	var alert tls.AlertError
	if errors.As(err, &alert) {
		if m, ok := opensslAlerts[uint8(alert)]; ok {
			return fmt.Sprintf("%s (SSL alert number %d)", m, uint8(alert))
		}
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "remote error" {
		for n, m := range opensslAlerts {
			if op.Err.Error() == tls.AlertError(n).Error() {
				return fmt.Sprintf("%s (SSL alert number %d)", m, n)
			}
		}
	}
	var rec tls.RecordHeaderError
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "unexpected eof while reading"
	case errors.As(err, &rec):
		return "wrong version number"
	}
	msg := strings.TrimPrefix(err.Error(), "tls: ")
	switch {
	case strings.Contains(msg, "unsupported version"):
		return "unsupported protocol"
	case strings.Contains(msg, "didn't provide a certificate"):
		return "peer did not return a certificate"
	case strings.Contains(msg, "no cipher suite supported"):
		return "no shared cipher"
	}
	return msg
}

var opensslAlerts = map[uint8]string{
	10: "ssl/tls alert unexpected message", 20: "ssl/tls alert bad record mac", 40: "ssl/tls alert handshake failure",
	42: "ssl/tls alert bad certificate", 43: "ssl/tls alert unsupported certificate", 44: "ssl/tls alert certificate revoked",
	45: "ssl/tls alert certificate expired", 46: "ssl/tls alert certificate unknown", 47: "ssl/tls alert illegal parameter",
	48: "tlsv1 alert unknown ca", 49: "tlsv1 alert access denied", 50: "tlsv1 alert decode error", 51: "tlsv1 alert decrypt error",
	70: "tlsv1 alert protocol version", 71: "tlsv1 alert insufficient security", 80: "tlsv1 alert internal error",
	86: "tlsv1 alert inappropriate fallback", 90: "tlsv1 alert user cancelled", 109: "tlsv13 alert missing extension",
	112: "tlsv1 unrecognized name", 116: "tlsv13 alert certificate required", 120: "tlsv1 alert no application protocol",
}

// flush sends what crypto/tls wrote; it returns the wait symbol's name when
// the socket takes no more now
func (s *sslSock) flush(mrb *rt.MrbState, self rt.Value) (string, error) {
	for {
		s.pipe.mu.Lock()
		out := s.pipe.out
		s.pipe.mu.Unlock()
		if len(out) == 0 {
			return "", nil
		}
		if s.direct {
			n, wait, err := rio.SendNonblock(mrb, s.io, out)
			if err != nil {
				return "", socketError(mrb, err)
			}
			if wait {
				return "wait_writable", nil
			}
			s.pipe.sent(n)
			continue
		}
		if s.sending {
			return "wait_writable", nil
		}
		s.sending = true
		v, err := rt.Funcall(mrb, self, "__send", mrb.BytesValue(out))
		s.sending = false
		if err != nil {
			return "", err
		}
		if v.IsSymbol() {
			return mrb.SymName(v.Symbol()), nil
		}
		s.pipe.sent(int(v.Int64()))
	}
}

// socketError is err of the socket as the exception to raise, an Errno
func socketError(mrb *rt.MrbState, err error) error {
	mrb.SysFail(err)
	if exc := mrb.Err(); exc != nil {
		return exc
	}
	return err
}

// receive gives crypto/tls more of the peer's bytes; it returns the wait
// symbol's name when there are none now
func (s *sslSock) receive(mrb *rt.MrbState, self rt.Value) (string, error) {
	if s.direct {
		wait, err := s.pipe.fill(func(b []byte) (int, bool, error) { return rio.RecvNonblock(mrb, s.io, b) })
		if err != nil {
			return "", socketError(mrb, err)
		}
		if wait {
			return "wait_readable", nil
		}
		return "", nil
	}
	if s.receiving {
		return "wait_readable", nil
	}
	s.receiving = true
	v, err := rt.Funcall(mrb, self, "__recv")
	s.receiving = false
	if err != nil {
		return "", err
	}
	switch {
	case v.IsNil():
		s.pipe.feed(nil)
	case v.IsSymbol():
		return mrb.SymName(v.Symbol()), nil
	default:
		b, err := rb.Bytes(mrb, v)
		if err != nil {
			return "", err
		}
		s.pipe.feed(b)
	}
	return "", nil
}

func getSSL(mrb *rt.MrbState, self rt.Value) (*sslSock, rt.MrbValue) {
	h, ok := rb.Get[*sslHandle](mrb, self)
	if !ok || h == nil {
		return nil, mrb.Raise(mrb.ERuntimeError(), "SSL is not initialized")
	}
	return h.sslSock, nil
}

func waitSymbol(mrb *rt.MrbState, name string) rt.MrbValue {
	return mrb.SymbolValue(mrb.Intern(name))
}

// sslHandshake is ssl_connect and ssl_accept: a step of the handshake
func sslHandshake(mrb *rt.MrbState, self rt.Value, server bool) rt.MrbValue {
	s, exc := getSSL(mrb, self)
	if exc != nil {
		return exc
	}
	fn := "SSL_connect"
	if server {
		fn = "SSL_accept"
	}
	if s.ready {
		return self
	}
	if s.failed || s.shut {
		return mrb.Raise(sslErrorClass(mrb), fn+": the handshake failed before")
	}
	if s.conn == nil {
		s.server = server
		cfg, err := s.config(mrb, self)
		if err != nil {
			s.failed = true
			if errors.Is(err, errNoProtocols) {
				return s.raiseSSL(mrb, self, fn, err.Error())
			}
			return raiseSSLOr(mrb, err)
		}
		if server {
			s.conn = tls.Server(s.pipe, cfg)
		} else {
			s.conn = tls.Client(s.pipe, cfg)
		}
		s.pipe.handshake = true
		go func(p *tlsPipe, c *tls.Conn) {
			err := c.Handshake()
			p.mu.Lock()
			p.handshake = false
			p.mu.Unlock()
			p.events <- pipeEvent{done: true, err: err}
		}(s.pipe, s.conn)
	}
	for {
		ev := s.pending
		if ev == nil {
			e := <-s.pipe.events
			ev = &e
		}
		s.pending = nil
		if ev.ask != nil {
			ev.ask()
			close(ev.reply)
			continue
		}
		s.pending = ev
		wait, err := s.flush(mrb, self)
		if err != nil && !ev.done {
			s.fail()
			return mrb.RaiseError(err)
		}
		if wait != "" {
			return waitSymbol(mrb, wait)
		}
		if ev.done {
			s.pending = nil
			return s.finish(mrb, self, fn, ev.err)
		}
		if wait, err = s.receive(mrb, self); err != nil {
			s.fail()
			return mrb.RaiseError(err)
		}
		if wait != "" {
			return waitSymbol(mrb, wait)
		}
		s.pending = nil
	}
}

func (s *sslSock) fail() {
	s.failed = true
	s.pipe.Close()
}

// finish ends the handshake with its result
func (s *sslSock) finish(mrb *rt.MrbState, self rt.Value, fn string, err error) rt.MrbValue {
	if err != nil {
		s.fail()
		if s.cbErr != nil {
			return raiseSSLOr(mrb, s.cbErr)
		}
		if s.verifyMs != "" {
			return s.raiseSSL(mrb, self, fn, "certificate verify failed ("+s.verifyMs+")")
		}
		return s.raiseSSL(mrb, self, fn, opensslMessage(err))
	}
	s.ready = true
	if err := s.tellSession(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	return self
}

// tellSession calls session_new_cb for a session the server sent
func (s *sslSock) tellSession(mrb *rt.MrbState, self rt.Value) error {
	if !s.sessions.fresh {
		return nil
	}
	s.sessions.fresh = false
	if mrb.GetIV(s.ctx, "@session_new_cb").Value().IsNil() {
		return nil
	}
	_, err := rt.Funcall(mrb, self, "__new_session")
	return err
}

// started is the socket of a read or write, or the exception to return
func startedSSL(mrb *rt.MrbState, self rt.Value) (*sslSock, rt.MrbValue) {
	s, exc := getSSL(mrb, self)
	if exc != nil {
		return nil, exc
	}
	if closed, err := rt.Funcall(mrb, self, "closed?"); err != nil {
		return nil, mrb.RaiseError(err)
	} else if closed.Bool() {
		return nil, mrb.Raise(mrb.ClassGet("IOError"), "closed stream")
	}
	if !s.ready {
		return nil, mrb.Raise(sslErrorClass(mrb), "SSL session is not started yet")
	}
	return s, nil
}

const tlsRecordBytes = 16384

// ssl_read(length, buffer) -> buffer, nil at the end, or a wait symbol
func sslRead(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s, exc := startedSSL(mrb, self)
	if exc != nil {
		return exc
	}
	lenArg, out := mrb.GetArgs2()
	length, err := rb.Int(mrb, lenArg)
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	if length < 0 {
		return mrb.Raise(mrb.EArgumentError(), fmt.Sprintf("negative string size (or size too big): %d", length))
	}
	if err := mrb.CheckFrozen(out); err != nil {
		return mrb.RaiseError(err)
	}
	if length == 0 {
		mrb.StrResize(out, 0)
		return out
	}
	if s.buf == nil {
		s.buf = make([]byte, tlsRecordBytes)
	}
	for len(s.plain) == 0 {
		// one record at most
		n, err := s.conn.Read(s.buf)
		s.plain = s.buf[:n]
		// answers of the protocol itself (key updates): best effort, the
		// next write sends what the socket does not take now
		_, _ = s.flush(mrb, self)
		if serr := s.tellSession(mrb, self); serr != nil {
			return mrb.RaiseError(serr)
		}
		var need errNeedInput
		switch {
		case n > 0 || err == nil:
		case errors.As(err, &need):
			wait, err := s.receive(mrb, self)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if wait != "" {
				return waitSymbol(mrb, wait)
			}
		case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
			s.pipe.mu.Lock()
			cut := s.pipe.cut
			s.pipe.mu.Unlock()
			s.peerShut = true
			// without a close_notify someone else may have cut the connection
			if cut && !s.cutTold && s.option(mrb)&opIgnoreUnexpectedEOF == 0 {
				s.cutTold = true
				return mrb.Raise(sslErrorClass(mrb), "SSL_read: unexpected eof while reading")
			}
			return mrb.NilValue()
		default:
			return mrb.Raise(sslErrorClass(mrb), "SSL_read: "+opensslMessage(err))
		}
	}
	take := int(min(length, int64(len(s.plain))))
	mrb.StrResize(out, 0)
	mrb.StrCatBytes(out, s.plain[:take])
	s.plain = s.plain[take:]
	return out
}

const (
	opIgnoreUnexpectedEOF = 0x80
	opNoTicket            = 0x4000
)

func (s *sslSock) option(mrb *rt.MrbState) int64 {
	if v := mrb.GetIV(s.ctx, "@options").Value(); v.IsInteger() {
		return v.Int64()
	}
	return 0
}

// ssl_write(string) -> bytes taken, or a wait symbol: then the same bytes are
// to be given again, as with SSL_write
func sslWrite(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s, exc := startedSSL(mrb, self)
	if exc != nil {
		return exc
	}
	arg := mrb.GetArgsFirst()
	if !arg.IsString() {
		v, err := funcallValue(mrb, arg, "to_s")
		if err != nil {
			return mrb.RaiseError(err)
		}
		mrb.GCProtect(v)
		arg = v
	}
	data, err := rb.Bytes(mrb, arg)
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	if s.shut {
		return mrb.Raise(sslErrorClass(mrb), "SSL_write: protocol is shutdown")
	}
	if s.unsent > len(data) {
		return mrb.Raise(sslErrorClass(mrb), "SSL_write: bad write retry")
	}
	done := 0
	for {
		wait, err := s.flush(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if wait != "" {
			if done > 0 {
				return rt.Int(done)
			}
			return waitSymbol(mrb, wait)
		}
		done += s.unsent
		s.unsent = 0
		if done >= len(data) {
			return rt.Int(len(data))
		}
		chunk := data[done:min(len(data), done+4*tlsRecordBytes)]
		if _, err := s.conn.Write(chunk); err != nil {
			return mrb.Raise(sslErrorClass(mrb), "SSL_write: "+opensslMessage(err))
		}
		s.unsent = len(chunk)
	}
}

// ssl_shutdown sends the close_notify: 1 when the peer's has come too, else 0.
// A second call reads for the peer's: 1, or :wait_readable
func sslShutdown(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s, exc := getSSL(mrb, self)
	if exc != nil {
		return exc
	}
	if !s.ready {
		s.shut = true
		s.pipe.Close()
		return mrb.NilValue()
	}
	if s.shut {
		skip := make([]byte, 1024)
		for !s.peerShut {
			n, err := s.conn.Read(skip)
			var need errNeedInput
			switch {
			case n > 0 || err == nil: // data nobody read
			case errors.As(err, &need):
				wait, err := s.receive(mrb, self)
				if err != nil {
					return mrb.RaiseError(err)
				}
				if wait != "" {
					return waitSymbol(mrb, wait)
				}
			default:
				s.peerShut = true
			}
		}
		return rt.Int(1)
	}
	s.shut = true
	_ = s.conn.CloseWrite()
	if _, err := s.flush(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	if s.peerShut {
		return rt.Int(1)
	}
	return rt.Int(0)
}

// -- the context --------------------------------------------------------------

// sslTickets is an SSLContext's Go data: the key of its session tickets
type sslTickets struct{ key [32]byte }

// goCertificate is certificate v, key k and the chain after it for crypto/tls
func goCertificate(mrb *rt.MrbState, v, k, chain rt.Value) (tls.Certificate, error) {
	c, ok := rb.Get[*x509Cert](mrb, v)
	if !ok {
		return tls.Certificate{}, rt.ETypeError("wrong argument (expected OpenSSL/X509)")
	}
	if len(c.rawDER) == 0 {
		return tls.Certificate{}, errors.New("certificate not signed")
	}
	key := goPrivateKey(mrb, k)
	if key == nil {
		return tls.Certificate{}, rt.EArgumentError("private key is needed")
	}
	out := tls.Certificate{Certificate: [][]byte{c.rawDER}, PrivateKey: key}
	if chain.IsArray() {
		for i := 0; i < rt.RArrayLen(chain); i++ {
			if ec, ok := rb.Get[*x509Cert](mrb, mrb.AryEntry(chain, i)); ok && len(ec.rawDER) > 0 {
				out.Certificate = append(out.Certificate, ec.rawDER)
			}
		}
	}
	return out, nil
}

// addCertificate gives cfg c in place of one for the same kind of key: OpenSSL
// has room for one of each
func addCertificate(cfg *tls.Config, c tls.Certificate) {
	kind := func(c tls.Certificate) string {
		if k, ok := c.PrivateKey.(*ecdsa.PrivateKey); ok {
			return k.Curve.Params().Name // crypto/tls picks by the peer's curves
		}
		return fmt.Sprintf("%T", c.PrivateKey)
	}
	for i, have := range cfg.Certificates {
		if kind(have) == kind(c) {
			cfg.Certificates[i] = c
			return
		}
	}
	cfg.Certificates = append(cfg.Certificates, c)
}

// completeChain adds the issuers of a certificate given without a chain, as
// far as the context's store has them (SSL_MODE_NO_AUTO_CHAIN is off)
func completeChain(c *tls.Certificate, store []*x509.Certificate) {
	if len(c.Certificate) != 1 {
		return
	}
	last, err := x509.ParseCertificate(c.Certificate[0])
	for err == nil && len(c.Certificate) < 10 && string(last.RawIssuer) != string(last.RawSubject) {
		i := slices.IndexFunc(store, func(s *x509.Certificate) bool {
			return string(s.RawSubject) == string(last.RawIssuer) && last.CheckSignatureFrom(s) == nil
		})
		if i < 0 {
			return
		}
		last = store[i]
		c.Certificate = append(c.Certificate, last.Raw)
	}
}

func goPrivateKey(mrb *rt.MrbState, v rt.Value) crypto.Signer {
	if k, ok := rb.Get[*rsaKey](mrb, v); ok && k.priv != nil {
		return k.priv
	}
	if k, ok := rb.Get[*ecKey](mrb, v); ok && k.priv != nil {
		return k.priv
	}
	if k, ok := rb.Get[*rawPKey](mrb, v); ok && k.edPriv != nil {
		return k.edPriv
	}
	return nil
}

// certPool adds the certificates of v, one or an Array, to a new pool
func certPool(mrb *rt.MrbState, v rt.Value) *x509.CertPool {
	pool := x509.NewCertPool()
	add := func(v rt.Value) {
		if c, ok := rb.Get[*x509Cert](mrb, v); ok && c.parsed != nil {
			pool.AddCert(c.parsed)
		}
	}
	if v.IsArray() {
		for i := 0; i < rt.RArrayLen(v); i++ {
			add(mrb.AryEntry(v, i))
		}
	} else {
		add(v)
	}
	return pool
}

// roots is what the context trusts: its cert_store, ca_file and ca_path. A
// context with none trusts nobody, as in MRI (set_params gives it the
// system's).
func sslRoots(mrb *rt.MrbState, ctx rt.Value) (*x509.CertPool, error) {
	own := &x509Store{}
	if st, ok := rb.Get[*x509Store](mrb, mrb.GetIV(ctx, "@cert_store").Value()); ok && st != nil {
		own.systemRoots = st.systemRoots
		own.certs = slices.Clone(st.certs)
	}
	file, dir := mrb.GetIV(ctx, "@ca_file").Value(), mrb.GetIV(ctx, "@ca_path").Value()
	if !file.IsNil() {
		path, err := storePath(mrb, file)
		if err != nil {
			return nil, err
		}
		if n, err := own.addPEMFile(path); err != nil || n == 0 {
			return nil, errors.New("SSL_CTX_load_verify_file: no certificate or crl found: " + path)
		}
	}
	if !dir.IsNil() {
		path, err := storePath(mrb, dir)
		if err != nil {
			return nil, err
		}
		own.addPEMDir(path)
	}
	return own.rootPool(), nil
}

var opNoVersion = []struct {
	version uint16
	option  int64
}{
	{tls.VersionTLS10, 0x4000000}, {tls.VersionTLS11, 0x10000000}, {tls.VersionTLS12, 0x8000000}, {tls.VersionTLS13, 0x20000000},
}

// versions is the range of protocol versions the context allows: crypto/tls
// has no gaps in it
var errNoProtocols = errors.New("no protocols available")

func sslVersions(mrb *rt.MrbState, self, ctx rt.Value, options int64) (lo, hi uint16, err error) {
	get := func(name string) int64 {
		if v := mrb.GetIV(self, name).Value(); v.IsInteger() { // the socket's own
			return v.Int64()
		}
		if v := mrb.GetIV(ctx, name).Value(); v.IsInteger() {
			return v.Int64()
		}
		return 0
	}
	first, last := get("@min_version"), get("@max_version")
	if last == 0 {
		last = tls.VersionTLS13
	}
	if first == 0 {
		first = min(tls.VersionTLS12, last)
	}
	if securityLevel(mrb, ctx) > 0 { // their signatures use SHA-1 or MD5
		first = max(first, tls.VersionTLS12)
	}
	gap := false
	for _, v := range opNoVersion {
		ok := int64(v.version) >= first && int64(v.version) <= last && options&v.option == 0
		switch {
		case ok && gap:
			return 0, 0, errors.New("the versions allowed must be next to each other")
		case ok && lo == 0:
			lo, hi = v.version, v.version
		case ok:
			hi = v.version
		case lo != 0:
			gap = true
		}
	}
	if lo == 0 {
		return 0, 0, errNoProtocols
	}
	return lo, hi, nil
}

// config is the tls.Config for s.ctx
func (s *sslSock) config(mrb *rt.MrbState, self rt.Value) (*tls.Config, error) {
	ctx := s.ctx
	iv := func(name string) rt.Value { return mrb.GetIV(ctx, name).Value() }
	sslErr := func(err error) error { return sslConfigError{err} }
	options := s.option(mrb)
	lo, hi, err := sslVersions(mrb, self, ctx, options)
	if err != nil {
		return nil, sslErr(err)
	}
	s.verify = sslVerify{depth: -1, callback: !iv("@verify_callback").IsNil()}
	if v := iv("@verify_mode"); v.IsInteger() {
		s.verify.mode = int(v.Int64())
	}
	if v := iv("@verify_depth"); v.IsInteger() {
		s.verify.depth = int(v.Int64())
	}
	if s.verify.roots, err = sslRoots(mrb, ctx); err != nil {
		return nil, sslErr(err)
	}
	cfg := &tls.Config{
		MinVersion:             lo,
		MaxVersion:             hi,
		SessionTicketsDisabled: options&opNoTicket != 0,
		// verifyPeer does it, as the context asks for
		InsecureSkipVerify: true,
		// full records from the start, as OpenSSL
		DynamicRecordSizingDisabled: true,
	}
	cfg.VerifyConnection = func(cs tls.ConnectionState) error {
		var err error
		s.pipe.ask(func() { err = s.verifyPeer(mrb, self, cs) })
		return err
	}
	if v := mrb.GetIV(self, "@hostname").Value(); !s.server && v.IsString() {
		cfg.ServerName = v.String()
		if iv("@verify_hostname").Bool() {
			s.verify.hostname = cfg.ServerName
		}
	}
	own := mrb.GetIV(self, "@certificates").Value()
	if !own.IsArray() && !iv("@cert").IsNil() && !iv("@key").IsNil() {
		c, err := goCertificate(mrb, iv("@cert"), iv("@key"), iv("@extra_chain_cert"))
		if err != nil {
			return nil, sslErr(err)
		}
		addCertificate(cfg, c)
	}
	more := own
	if !more.IsArray() {
		more = iv("@certificates")
	}
	if more.IsArray() {
		for i := 0; i < rt.RArrayLen(more); i++ {
			e := mrb.AryEntry(more, i)
			c, err := goCertificate(mrb, mrb.AryEntry(e, 0), mrb.AryEntry(e, 1), mrb.AryEntry(e, 2))
			if err != nil {
				return nil, sslErr(err)
			}
			addCertificate(cfg, c)
		}
	}
	if st, ok := rb.Get[*x509Store](mrb, iv("@cert_store")); ok && st != nil {
		for i := range cfg.Certificates {
			completeChain(&cfg.Certificates[i], st.certs)
		}
	}
	if v := iv("@ciphers"); v.IsArray() {
		cfg.CipherSuites = []uint16{} // none is not crypto/tls's default
		for i := 0; i < rt.RArrayLen(v); i++ {
			cfg.CipherSuites = append(cfg.CipherSuites, uint16(mrb.AryEntry(v, i).Int64()))
		}
	}
	s.verify.level = securityLevel(mrb, ctx)
	if st, ok := rb.Get[*x509Store](mrb, iv("@cert_store")); ok && st != nil {
		s.verify.usage = st.usage
	}
	if s.verify.level >= 3 { // forward secrecy
		if cfg.CipherSuites == nil {
			for _, c := range tls.CipherSuites() {
				cfg.CipherSuites = append(cfg.CipherSuites, c.ID)
			}
		}
		cfg.CipherSuites = slices.DeleteFunc(cfg.CipherSuites, func(id uint16) bool {
			return strings.HasPrefix(tls.CipherSuiteName(id), "TLS_RSA_")
		})
	}
	if v := iv("@groups"); v.IsArray() {
		for i := 0; i < rt.RArrayLen(v); i++ {
			cfg.CurvePreferences = append(cfg.CurvePreferences, tls.CurveID(mrb.AryEntry(v, i).Int64()))
		}
	}
	if !iv("@keylog_cb").IsNil() {
		cfg.KeyLogWriter = keyLog(func(line string) {
			s.pipe.ask(func() {
				if _, err := rt.Funcall(mrb, iv("@keylog_cb"), "call", self, mrb.StrNew(line)); err != nil {
					s.cbErr = err
				}
			})
		})
	}
	if s.server {
		return cfg, s.serverConfig(mrb, self, cfg)
	}
	cfg.ClientSessionCache = &s.sessions
	if v := iv("@alpn_protocols"); v.IsArray() {
		for i := 0; i < rt.RArrayLen(v); i++ {
			cfg.NextProtos = append(cfg.NextProtos, mrb.AryEntry(v, i).String())
		}
	}
	if cb := iv("@client_cert_cb"); !cb.IsNil() && len(cfg.Certificates) == 0 {
		cfg.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			out := &tls.Certificate{}
			var err error
			s.pipe.ask(func() {
				var v rt.Value
				if v, err = funcallValue(mrb, cb, "call", self); err == nil && v.IsArray() {
					*out, err = goCertificate(mrb, mrb.AryEntry(v, 0), mrb.AryEntry(v, 1), mrb.NilValue())
				}
				s.cbErr = err
			})
			return out, err
		}
	}
	return cfg, nil
}

func funcallValue(mrb *rt.MrbState, recv rt.Value, name string, args ...interface{}) (rt.Value, error) {
	v, err := rt.Funcall(mrb, recv, name, args...)
	return v.Value(), err
}

type keyLog func(line string)

func (k keyLog) Write(b []byte) (int, error) {
	k(strings.TrimSuffix(string(b), "\n"))
	return len(b), nil
}

// serverConfig adds an accepting context's part to cfg
func (s *sslSock) serverConfig(mrb *rt.MrbState, self rt.Value, cfg *tls.Config) error {
	ctx := s.ctx
	switch {
	case s.verify.mode&3 == 3: // VERIFY_PEER, VERIFY_FAIL_IF_NO_PEER_CERT
		cfg.ClientAuth = tls.RequireAnyClientCert
	case s.verify.mode&1 != 0:
		cfg.ClientAuth = tls.RequestClientCert
	}
	if v := mrb.GetIV(ctx, "@client_ca").Value(); !v.IsNil() {
		cfg.ClientCAs = certPool(mrb, v)
	}
	if t, ok := rb.Get[*sslTickets](mrb, ctx); ok && t != nil && !cfg.SessionTicketsDisabled {
		cfg.SetSessionTicketKeys([][32]byte{t.key})
	}
	name, alpn := mrb.GetIV(ctx, "@servername_cb").Value(), mrb.GetIV(ctx, "@alpn_select_cb").Value()
	if name.IsNil() && alpn.IsNil() {
		return nil
	}
	cfg.GetConfigForClient = func(hello *tls.ClientHelloInfo) (use *tls.Config, err error) {
		s.pipe.ask(func() {
			if use, err = s.chooseConfig(mrb, self, cfg, hello, name, alpn); err != nil {
				s.cbErr = err
			}
		})
		return use, err
	}
	return nil
}

// chooseConfig asks servername_cb for another context and alpn_select_cb for
// the protocol
func (s *sslSock) chooseConfig(mrb *rt.MrbState, self rt.Value, cfg *tls.Config, hello *tls.ClientHelloInfo, name, alpn rt.Value) (*tls.Config, error) {
	use := cfg
	if !name.IsNil() && hello.ServerName != "" {
		v, err := funcallValue(mrb, name, "call", mrb.AryNewFromValues(self, mrb.StrNew(hello.ServerName)).Value())
		if err != nil {
			return nil, err
		}
		if !v.IsNil() {
			if is, err := rt.Funcall(mrb, rb.ClassPath(mrb, "OpenSSL::SSL::SSLContext").Value(), "===", v); err != nil || !is.Bool() {
				return nil, rt.EArgumentError("servername_cb must return an OpenSSL::SSL::SSLContext object or nil")
			}
			if _, err := rt.Funcall(mrb, v, "setup"); err != nil {
				return nil, err
			}
			s.ctx = v
			mrb.SetIV(self, "@context", v)
			if use, err = s.config(mrb, self); err != nil {
				return nil, err
			}
			alpn = mrb.GetIV(v, "@alpn_select_cb").Value()
		} else if mrb.GetIV(self, "@certificates").Value().IsArray() { // it may have added one
			if use, err = s.config(mrb, self); err != nil {
				return nil, err
			}
		}
	}
	use = use.Clone()
	use.GetConfigForClient = nil
	if !alpn.IsNil() && len(hello.SupportedProtos) > 0 {
		list := mrb.AryNewCapa(len(hello.SupportedProtos))
		for _, p := range hello.SupportedProtos {
			mrb.AryPush(list, mrb.StrNew(p))
		}
		v, err := funcallValue(mrb, alpn, "call", list.Value())
		switch {
		case err != nil:
			s.cbErr = err
		case v.IsNil():
			s.cbErr = rt.ETypeError("no implicit conversion of nil into String")
		case !v.IsString() || !slices.Contains(hello.SupportedProtos, v.String()):
			s.cbErr = rt.ETypeError("alpn_select_cb must return one of the client's protocols")
		}
		if s.cbErr != nil {
			// a protocol no client has: crypto/tls sends no_application_protocol
			use.NextProtos = []string{"\x00"}
			return use, nil
		}
		use.NextProtos = []string{v.String()}
	}
	return use, nil
}

// -- the peer's certificate ---------------------------------------------------

var errVerifyFailed = errors.New("certificate verify failed")

// verifyError is OpenSSL's code and text for an error of x509's Verify
func verifyError(err error, sent []*x509.Certificate) (int, string) {
	selfSigned := func(c *x509.Certificate) bool {
		return string(c.RawIssuer) == string(c.RawSubject) && c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature) == nil
	}
	var invalid x509.CertificateInvalidError
	var unknown x509.UnknownAuthorityError
	switch {
	case errors.As(err, &invalid):
		switch invalid.Reason {
		case x509.Expired:
			if invalid.Cert != nil && time.Now().Before(invalid.Cert.NotBefore) {
				return 9, "certificate is not yet valid"
			}
			return 10, "certificate has expired"
		case x509.NotAuthorizedToSign:
			return 79, "invalid CA certificate"
		case x509.TooManyIntermediates:
			return 25, "path length constraint exceeded"
		case x509.IncompatibleUsage:
			return 26, "unsuitable certificate purpose"
		case x509.CANotAuthorizedForThisName:
			return 47, "permitted subtree violation"
		}
	case errors.As(err, &unknown), strings.HasSuffix(err.Error(), " certificate is not trusted"): // macOS's own verifier
		if selfSigned(sent[0]) {
			return 18, "self-signed certificate"
		}
		if slices.ContainsFunc(sent[1:], selfSigned) {
			return 19, "self-signed certificate in certificate chain"
		}
		return 20, "unable to get local issuer certificate"
	}
	return 1, err.Error()
}

// verifyPeer checks the peer's chain and name as the context asks for, on the
// Ruby thread: the certificate's name is Ruby's
// OpenSSL::SSL.verify_certificate_identity, and verify_callback has its say
func (s *sslSock) verifyPeer(mrb *rt.MrbState, self rt.Value, cs tls.ConnectionState) error {
	sent := cs.PeerCertificates
	if len(sent) == 0 { // a client without one, where none is required
		return nil
	}
	opts := x509.VerifyOptions{Roots: s.verify.roots, Intermediates: x509.NewCertPool(), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	if s.server {
		opts.KeyUsages[0] = x509.ExtKeyUsageClientAuth
	}
	if s.verify.usage != x509.ExtKeyUsageAny { // the store's purpose
		opts.KeyUsages[0] = s.verify.usage
	}
	for _, c := range sent[1:] {
		opts.Intermediates.AddCert(c)
	}
	code, text, at := 0, "ok", 0
	chain := sent
	if chains, err := sent[0].Verify(opts); err != nil {
		code, text = verifyError(err, sent)
	} else {
		chain = chains[0]
		if d := s.verify.depth; d >= 0 && len(chain)-2 > d {
			code, text, at = 22, "certificate chain too long", d+1
		}
	}
	if code == 0 || code == 10 { // OpenSSL looks at the keys before the dates
		for i, c := range chain {
			if keyBits(c.PublicKey) >= levelBits[s.verify.level] {
				continue
			}
			code, text, at = 67, "CA certificate key too weak", i
			if i == 0 {
				code, text = 66, "EE certificate key too weak"
			}
			break
		}
	}
	if s.verify.mode&1 == 0 {
		s.verifyRC = code
		return nil
	}
	fail := func(code int, text string) error {
		s.verifyRC, s.verifyMs = code, text
		return errVerifyFailed
	}
	// what verify_callback says to (code, text) at depth at
	var rubyChain rt.Value
	var rubyCerts []rt.Value
	callback := func(code int, text string, at int) error {
		if !s.verify.callback {
			if code != 0 {
				return fail(code, text)
			}
			return nil
		}
		if rubyCerts == nil {
			list := mrb.AryNewCapa(len(chain))
			mrb.GCProtect(list)
			for _, c := range chain {
				v, err := rubyCertificate(mrb, c)
				if err != nil {
					s.cbErr = err
					return err
				}
				mrb.AryPush(list, v)
				rubyCerts = append(rubyCerts, v)
			}
			rubyChain = list.Value()
		}
		v, err := funcallValue(mrb, self, "__verify", mrb.BoolValue(code == 0), code, text, at, rubyCerts[min(at, len(rubyCerts)-1)], rubyChain)
		if err != nil { // the callback raised: ssl_connect raises that
			s.verifyRC, s.cbErr = 28, err
			return err
		}
		if mrb.AryEntry(v, 0).Bool() {
			return nil
		}
		after := int(mrb.AryEntry(v, 1).Int64())
		switch {
		case code == 0 && after == 0:
			return fail(28, "certificate rejected")
		case after != 0 && after != code: // the callback's own
			code, text = after, "certificate rejected"
			if after == 50 {
				text = "application verification failure"
			}
		}
		return fail(code, text)
	}
	if code != 0 {
		if err := callback(code, text, at); err != nil {
			return err
		}
	}
	if s.verify.callback {
		for i := len(chain) - 1; i > 0 && code == 0; i-- {
			if err := callback(0, "ok", i); err != nil {
				return err
			}
		}
	}
	if s.verify.hostname != "" {
		leaf, err := rubyCertificate(mrb, sent[0])
		if err == nil {
			mrb.GCProtect(leaf)
			var v rt.Value
			if v, err = funcallValue(mrb, self, "__verify_host", leaf, mrb.StrNew(s.verify.hostname)); err == nil && !v.Bool() {
				return callback(62, "hostname mismatch", 0)
			}
		}
		if err != nil {
			s.cbErr = err
			return err
		}
	}
	return callback(0, "ok", 0)
}

// levelBits is the strength, in bits, that each security level asks for
var levelBits = [...]int{0, 80, 112, 128}

func securityLevel(mrb *rt.MrbState, ctx rt.Value) int {
	if v := mrb.GetIV(ctx, "@security_level").Value(); v.IsInteger() {
		return int(min(max(v.Int64(), 0), int64(len(levelBits)-1)))
	}
	return 2
}

// keyBits is the strength of a public key as OpenSSL counts it
func keyBits(pub any) int {
	switch k := pub.(type) {
	case *rsa.PublicKey:
		n := k.N.BitLen()
		for _, s := range [...][2]int{{15360, 256}, {7680, 192}, {3072, 128}, {2048, 112}, {1024, 80}} {
			if n >= s[0] {
				return s[1]
			}
		}
		return 0
	case *ecdsa.PublicKey:
		return k.Curve.Params().BitSize / 2
	}
	return 128 // Ed25519
}

// rubyCertificate is c as an OpenSSL::X509::Certificate
func rubyCertificate(mrb *rt.MrbState, c *x509.Certificate) (rt.Value, error) {
	return funcallValue(mrb, rb.ClassPath(mrb, "OpenSSL::X509::Certificate").Value(), "new", mrb.BytesValue(c.Raw))
}

func certificateValue(mrb *rt.MrbState, c *x509.Certificate) rt.Value {
	if c == nil {
		return mrb.NilValue()
	}
	v, err := rubyCertificate(mrb, c)
	if err != nil {
		return mrb.NilValue()
	}
	return v
}

// -- ciphers and groups ---------------------------------------------------------

// sslCiphers are the cipher suites crypto/tls has, by OpenSSL's names, in
// OpenSSL's order of preference
var sslCiphers = []struct {
	id   uint16
	name string
	v13  bool
	bits int
}{
	{tls.TLS_AES_256_GCM_SHA384, "TLS_AES_256_GCM_SHA384", true, 256},
	{tls.TLS_CHACHA20_POLY1305_SHA256, "TLS_CHACHA20_POLY1305_SHA256", true, 256},
	{tls.TLS_AES_128_GCM_SHA256, "TLS_AES_128_GCM_SHA256", true, 128},
	{tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384, "ECDHE-ECDSA-AES256-GCM-SHA384", false, 256},
	{tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384, "ECDHE-RSA-AES256-GCM-SHA384", false, 256},
	{tls.TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256, "ECDHE-ECDSA-CHACHA20-POLY1305", false, 256},
	{tls.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256, "ECDHE-RSA-CHACHA20-POLY1305", false, 256},
	{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256, "ECDHE-ECDSA-AES128-GCM-SHA256", false, 128},
	{tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256, "ECDHE-RSA-AES128-GCM-SHA256", false, 128},
	{tls.TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA256, "ECDHE-ECDSA-AES128-SHA256", false, 128},
	{tls.TLS_ECDHE_RSA_WITH_AES_128_CBC_SHA256, "ECDHE-RSA-AES128-SHA256", false, 128},
	{tls.TLS_ECDHE_ECDSA_WITH_AES_256_CBC_SHA, "ECDHE-ECDSA-AES256-SHA", false, 256},
	{tls.TLS_ECDHE_RSA_WITH_AES_256_CBC_SHA, "ECDHE-RSA-AES256-SHA", false, 256},
	{tls.TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA, "ECDHE-ECDSA-AES128-SHA", false, 128},
	{tls.TLS_ECDHE_RSA_WITH_AES_128_CBC_SHA, "ECDHE-RSA-AES128-SHA", false, 128},
	{tls.TLS_RSA_WITH_AES_256_GCM_SHA384, "AES256-GCM-SHA384", false, 256},
	{tls.TLS_RSA_WITH_AES_128_GCM_SHA256, "AES128-GCM-SHA256", false, 128},
	{tls.TLS_RSA_WITH_AES_128_CBC_SHA256, "AES128-SHA256", false, 128},
	{tls.TLS_RSA_WITH_AES_256_CBC_SHA, "AES256-SHA", false, 256},
	{tls.TLS_RSA_WITH_AES_128_CBC_SHA, "AES128-SHA", false, 128},
}

// parseCiphers is an OpenSSL cipher list's suites of TLS 1.2 and before. As
// in OpenSSL a name it does not know adds nothing, and a list that names no
// suite at all is an error (false).
func parseCiphers(list string) ([]uint16, bool) {
	out, known := []uint16{}, false
	for _, item := range strings.FieldsFunc(list, func(r rune) bool { return r == ':' || r == ',' || r == ' ' || r == ';' }) {
		op := byte(0)
		if strings.IndexByte("!-+", item[0]) >= 0 {
			op, item = item[0], item[1:]
		}
		if strings.HasPrefix(item, "@") {
			continue // @STRENGTH: the order here is by strength; @SECLEVEL
		}
		item, _, _ = strings.Cut(item, "@")
		matched := false
		for _, c := range sslCiphers {
			if c.v13 || !cipherMatches(c.name, item) {
				continue
			}
			matched = true
			switch op {
			case 0:
				if !slices.Contains(out, c.id) {
					out = append(out, c.id)
				}
			case '!', '-':
				out = slices.DeleteFunc(out, func(id uint16) bool { return id == c.id })
			}
		}
		// suites without a certificate or encryption: OpenSSL has them
		known = known || op == 0 && (matched || item == "aNULL" || item == "eNULL" || item == "ADH" || item == "AECDH")
	}
	return out, known
}

// cipherMatches reports whether word of a cipher list names suite name: the
// name itself, or classes joined by +
func cipherMatches(name, word string) bool {
	if name == word {
		return true
	}
	gcm, ecdhe := strings.Contains(name, "GCM"), strings.HasPrefix(name, "ECDHE")
	aead := gcm || strings.Contains(name, "POLY1305")
	for _, w := range strings.Split(word, "+") {
		ok := false
		switch w {
		case "ALL", "DEFAULT", "COMPLEMENTOFDEFAULT", "HIGH", "TLSv1.2", "FIPS":
			ok = w != "TLSv1.2" || aead || strings.HasSuffix(name, "SHA256")
		case "ECDHE", "EECDH", "kECDHE", "kEECDH":
			ok = ecdhe
		case "ECDSA", "aECDSA":
			ok = strings.Contains(name, "ECDSA")
		case "aRSA":
			ok = !strings.Contains(name, "ECDSA")
		case "RSA", "kRSA":
			ok = !ecdhe
		case "AES":
			ok = strings.Contains(name, "AES")
		case "AES128":
			ok = strings.Contains(name, "AES128")
		case "AES256":
			ok = strings.Contains(name, "AES256")
		case "AESGCM":
			ok = gcm
		case "CHACHA20":
			ok = strings.Contains(name, "CHACHA20")
		case "SHA", "SHA1":
			ok = strings.HasSuffix(name, "-SHA")
		case "SHA256":
			ok = !aead && strings.HasSuffix(name, "SHA256")
		}
		if !ok {
			return false
		}
	}
	return true
}

var sslGroups = map[string]tls.CurveID{
	"X25519": tls.X25519, "P-256": tls.CurveP256, "prime256v1": tls.CurveP256, "secp256r1": tls.CurveP256,
	"P-384": tls.CurveP384, "secp384r1": tls.CurveP384, "P-521": tls.CurveP521, "secp521r1": tls.CurveP521,
	"X25519MLKEM768": tls.X25519MLKEM768,
}

// -- definitions ------------------------------------------------------------------

func initOpenSSLSSL(mrb *rt.MrbState, mod, osslErr rt.RClass) {
	ssl := mrb.DefineModuleUnder(mod, "SSL")
	mrb.DefineClassUnder(ssl, "SSLError", osslErr)

	cipherRow := func(mrb *rt.MrbState, id uint16, version string) rt.Value {
		for _, c := range sslCiphers {
			if c.id == id {
				if version == "" {
					version = "TLSv1.2"
					if c.v13 {
						version = "TLSv1.3"
					}
				}
				return mrb.AryNewFromValues(mrb.StrNew(c.name), mrb.StrNew(version), rt.Int(c.bits), rt.Int(c.bits)).Value()
			}
		}
		return mrb.AryNewFromValues(mrb.StrNew(tls.CipherSuiteName(id)), mrb.StrNew(version), rt.Int(0), rt.Int(0)).Value()
	}
	// __ciphers(ids or nil) -> SSLContext#ciphers
	ssl.DefineClassMethod("__ciphers", func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
		ids := mrb.GetArgsFirst()
		out := mrb.AryNew()
		for _, c := range sslCiphers {
			if c.v13 || ids.IsNil() {
				mrb.AryPush(out, cipherRow(mrb, c.id, ""))
			}
		}
		if ids.IsArray() {
			for i := 0; i < rt.RArrayLen(ids); i++ {
				mrb.AryPush(out, cipherRow(mrb, uint16(mrb.AryEntry(ids, i).Int64()), ""))
			}
		}
		return out
	}, mrb.ArgsReq(1))
	ssl.DefineClassMethod("__cipher_list", func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
		ids, known := parseCiphers(mrb.GetArgsFirst().String())
		if !known {
			return mrb.Raise(sslErrorClass(mrb), "SSL_CTX_set_cipher_list: no cipher match")
		}
		out := mrb.AryNewCapa(len(ids))
		for _, id := range ids {
			mrb.AryPush(out, rt.Int(int(id)))
		}
		return out
	}, mrb.ArgsReq(1))
	ssl.DefineClassMethod("__groups", func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
		out := mrb.AryNew()
		for _, name := range strings.Split(mrb.GetArgsFirst().String(), ":") {
			id, ok := sslGroups[name]
			if !ok {
				return mrb.Raise(sslErrorClass(mrb), "SSL_CTX_set1_curves_list: unsupported group "+name)
			}
			mrb.AryPush(out, rt.Int(int(id)))
		}
		return out
	}, mrb.ArgsReq(1))
	ssl.DefineClassMethod("__check_key", func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
		cert, key := mrb.GetArgs2()
		c, ok := rb.Get[*x509Cert](mrb, cert)
		if !ok {
			return mrb.Raise(mrb.ETypeError(), "wrong argument type (expected OpenSSL/X509)")
		}
		k := goPrivateKey(mrb, key)
		if k == nil {
			return mrb.Raise(mrb.EArgumentError(), "private key is needed")
		}
		if pub, ok := k.Public().(interface{ Equal(crypto.PublicKey) bool }); c.parsed != nil && (!ok || !pub.Equal(c.parsed.PublicKey)) {
			return mrb.Raise(sslErrorClass(mrb), "SSL_CTX_use_PrivateKey: key values mismatch")
		}
		return mrb.TrueValue()
	}, mrb.ArgsReq(2))

	// __check_level(cert, level, "ee" or "ca")
	ssl.DefineClassMethod("__check_level", func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
		a := mrb.GetArgs().Slice()
		c, ok := rb.Get[*x509Cert](mrb, a[0])
		if ok && c.parsed != nil && keyBits(c.parsed.PublicKey) < levelBits[min(int(a[1].Int64()), len(levelBits)-1)] {
			return mrb.Raise(sslErrorClass(mrb), "SSL_CTX_use_certificate: "+a[2].String()+" key too small")
		}
		return mrb.NilValue()
	}, mrb.ArgsReq(3))

	ctxCls := rb.DataClass(mrb.DefineClassUnder(ssl, "SSLContext", mrb.ObjectClass()))
	ctxCls.DefineMethod("__init", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		t := &sslTickets{}
		_, _ = rand.Read(t.key[:])
		rb.Set(mrb, self, t)
		return self
	}, mrb.ArgsNone())

	sessCls := rb.DataClass(mrb.DefineClassUnder(ssl, "Session", mrb.ObjectClass()))
	sessCls.DefineMethod("__of", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		s, ok := rb.Get[*sslHandle](mrb, mrb.GetArgsFirst())
		if !ok {
			return mrb.FalseValue()
		}
		state := s.sessions.got
		if state == nil && s.ready && s.conn.ConnectionState().DidResume {
			state = s.sessions.use
		}
		if state == nil {
			return mrb.FalseValue()
		}
		ticket, _, err := state.ResumptionState()
		if err != nil {
			return mrb.FalseValue()
		}
		sum := sha256.Sum256(ticket)
		rb.Set(mrb, self, &sslSession{state: state, id: sum[:]})
		return mrb.TrueValue()
	}, mrb.ArgsReq(1))
	// __dump(time, timeout) and __load(bytes) -> [time, timeout], nil when
	// they are none of __dump's
	sessCls.DefineMethod("__dump", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		s, ok := rb.Get[*sslSession](mrb, self)
		if !ok || s == nil {
			return mrb.Raise(mrb.ERuntimeError(), "SSL Session wasn't initialized.")
		}
		at, timeout := mrb.GetArgs2()
		var state []byte
		ticket, st, err := s.state.ResumptionState()
		if err == nil {
			state, err = st.Bytes()
		}
		var der []byte
		if err == nil {
			der, err = asn1.Marshal(sslSessionDER{sessionMagic, ticket, state, at.Int64(), timeout.Int64()})
		}
		if err != nil {
			return mrb.Raise(rb.ClassPath(mrb, "OpenSSL::SSL::Session::SessionError"), err.Error())
		}
		return mrb.Call(mrb.BytesValue(der), "b")
	}, mrb.ArgsReq(2))
	sessCls.DefineMethod("__load", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		in, err := rb.Bytes(mrb, mrb.GetArgsFirst())
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		var d sslSessionDER
		if rest, err := asn1.Unmarshal(in, &d); err != nil || len(rest) > 0 || d.Magic != sessionMagic {
			return mrb.NilValue()
		}
		st, err := tls.ParseSessionState(d.State)
		if err != nil {
			return mrb.NilValue()
		}
		state, err := tls.NewResumptionState(d.Ticket, st)
		if err != nil {
			return mrb.NilValue()
		}
		sum := sha256.Sum256(d.Ticket)
		rb.Set(mrb, self, &sslSession{state: state, id: sum[:]})
		return mrb.AryNewFromValues(rt.Int(int(d.Time)), rt.Int(int(d.Timeout)))
	}, mrb.ArgsReq(1))
	sessCls.DefineMethod("id", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		if s, ok := rb.Get[*sslSession](mrb, self); ok {
			return mrb.Call(mrb.BytesValue(s.id), "b")
		}
		return mrb.NilValue()
	}, mrb.ArgsNone())

	sock := rb.DataClass(mrb.DefineClassUnder(ssl, "SSLSocket", mrb.ObjectClass()))
	sock.DefineMethod("__init", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		a := mrb.GetArgs().Slice()
		rb.Set(mrb, self, newSSLHandle(a[0], a[1], a[2].Bool()))
		return self
	}, mrb.ArgsReq(3))
	sock.DefineMethod("ssl_connect", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return sslHandshake(mrb, self, false)
	}, mrb.ArgsNone())
	sock.DefineMethod("ssl_accept", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return sslHandshake(mrb, self, true)
	}, mrb.ArgsNone())
	sock.DefineMethod("ssl_read", sslRead, mrb.ArgsReq(2))
	sock.DefineMethod("ssl_write", sslWrite, mrb.ArgsReq(1))
	sock.DefineMethod("ssl_shutdown", sslShutdown, mrb.ArgsNone())
	sock.DefineMethod("session=", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		s, exc := getSSL(mrb, self)
		if exc != nil {
			return exc
		}
		arg := mrb.GetArgsFirst()
		sess, ok := rb.Get[*sslSession](mrb, arg)
		if !ok {
			return mrb.Raise(mrb.ETypeError(), "wrong argument type (expected OpenSSL/SSL/Session)")
		}
		s.sessions.use = sess.state
		return arg
	}, mrb.ArgsReq(1))
	sock.DefineMethod("pending", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		s, exc := getSSL(mrb, self)
		if exc != nil {
			return exc
		}
		return rt.Int(len(s.plain))
	}, mrb.ArgsNone())
	sock.DefineMethod("verify_result", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		s, exc := getSSL(mrb, self)
		if exc != nil {
			return exc
		}
		return rt.Int(s.verifyRC)
	}, mrb.ArgsNone())

	// readers of the connection's state: before is what they answer without
	// a connection
	reader := func(name string, before func(*rt.MrbState) rt.Value, fn func(mrb *rt.MrbState, s *sslSock, st *tls.ConnectionState) (rt.Value, error)) {
		sock.DefineMethod(name, func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			s, exc := getSSL(mrb, self)
			if exc != nil {
				return exc
			}
			if !s.ready {
				return before(mrb)
			}
			st := s.conn.ConnectionState()
			v, err := fn(mrb, s, &st)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}, mrb.ArgsNone())
	}
	null := func(mrb *rt.MrbState) rt.Value { return mrb.NilValue() }
	text := func(s string) func(*rt.MrbState) rt.Value {
		return func(mrb *rt.MrbState) rt.Value { return mrb.StrNew(s) }
	}
	reader("ssl_version", text("TLSv1.3"), func(mrb *rt.MrbState, _ *sslSock, st *tls.ConnectionState) (rt.Value, error) {
		return mrb.StrNew(goTLSVersionName(st.Version)), nil
	})
	reader("cipher", null, func(mrb *rt.MrbState, _ *sslSock, st *tls.ConnectionState) (rt.Value, error) {
		return cipherRow(mrb, st.CipherSuite, goTLSVersionName(st.Version)), nil
	})
	reader("state", text("before SSL initialization"), func(mrb *rt.MrbState, _ *sslSock, _ *tls.ConnectionState) (rt.Value, error) {
		return mrb.StrNew("SSL negotiation finished successfully"), nil
	})
	reader("alpn_protocol", null, func(mrb *rt.MrbState, _ *sslSock, st *tls.ConnectionState) (rt.Value, error) {
		if st.NegotiatedProtocol == "" {
			return mrb.NilValue(), nil
		}
		return mrb.StrNew(st.NegotiatedProtocol), nil
	})
	reader("group", null, func(mrb *rt.MrbState, _ *sslSock, st *tls.ConnectionState) (rt.Value, error) {
		if st.CurveID == 0 {
			return mrb.NilValue(), nil
		}
		return mrb.StrNew(st.CurveID.String()), nil
	})
	reader("session_reused?", func(mrb *rt.MrbState) rt.Value { return mrb.FalseValue() }, func(mrb *rt.MrbState, _ *sslSock, st *tls.ConnectionState) (rt.Value, error) {
		return mrb.BoolValue(st.DidResume), nil
	})
	reader("peer_cert", null, func(mrb *rt.MrbState, _ *sslSock, st *tls.ConnectionState) (rt.Value, error) {
		if len(st.PeerCertificates) == 0 {
			return mrb.NilValue(), nil
		}
		return rubyCertificate(mrb, st.PeerCertificates[0])
	})
	reader("peer_cert_chain", null, func(mrb *rt.MrbState, _ *sslSock, st *tls.ConnectionState) (rt.Value, error) {
		if len(st.PeerCertificates) == 0 {
			return mrb.NilValue(), nil
		}
		list := mrb.AryNewCapa(len(st.PeerCertificates))
		mrb.GCProtect(list)
		for _, c := range st.PeerCertificates {
			v, err := rubyCertificate(mrb, c)
			if err != nil {
				return mrb.NilValue(), err
			}
			mrb.AryPush(list, v)
		}
		return list.Value(), nil
	})
	sock.DefineMethod("export_keying_material", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		s, exc := startedSSL(mrb, self)
		if exc != nil {
			return exc
		}
		a := mrb.GetArgs().Slice()
		var context []byte
		if len(a) > 2 && !a[2].IsNil() {
			context = []byte(a[2].String())
		}
		st := s.conn.ConnectionState()
		out, err := st.ExportKeyingMaterial(a[0].String(), context, int(a[1].Int64()))
		if err != nil {
			return mrb.Raise(sslErrorClass(mrb), "SSL_export_keying_material: "+err.Error())
		}
		return mrb.Call(mrb.BytesValue(out), "b")
	}, mrb.ArgsArg(2, 1))
}
