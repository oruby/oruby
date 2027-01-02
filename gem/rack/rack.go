// Package rack provides a Go net/http Rack 2/3 adapter for ORuby
// (ORuby::Rack::Server, Rack::Handler::ORuby, Rackup::Handler::ORuby).
package rack

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
)

//go:embed rack.rb
var rackRb []byte

func init() {
	rt.LazyGem("oruby/rack", initRack)
	rt.GemAlias("rack/handler/oruby", "oruby/rack")
	rt.GemAlias("rackup/handler/oruby", "oruby/rack")
}

func initRack(mrb *rt.MrbState) any {
	_, _ = rt.Require(mrb, "stringio")

	orubyMod := mrb.DefineModule("ORuby")
	rackMod := mrb.DefineModuleUnder(orubyMod, "Rack")
	srvCls := mrb.DefineClassUnder(rackMod, "Server", mrb.ObjectClass())
	rb.DataClass(srvCls)

	srvCls.DefineMethod("initialize", srvInit, mrb.ArgsReq(1)|mrb.ArgsOpt(1))
	srvCls.DefineMethod("host", srvHost, mrb.ArgsNone())
	srvCls.DefineMethod("port", srvPort, mrb.ArgsNone())
	srvCls.DefineMethod("addr", srvAddr, mrb.ArgsNone())
	srvCls.DefineMethod("running?", srvRunning, mrb.ArgsNone())
	srvCls.DefineMethod("start", srvStartAsync, mrb.ArgsNone())
	srvCls.DefineMethod("run", srvRunBlocking, mrb.ArgsNone())
	srvCls.DefineMethod("stop", srvStop, mrb.ArgsNone())

	rb.LoadRuby(mrb, "<internal:oruby/rack>", rackRb)
	return nil
}

type rackHeaderPair struct {
	k, v string
}

type rackResponse struct {
	status   int
	headers  []rackHeaderPair
	body     [][]byte
	err      error
	hijacked bool
}

type rackRequest struct {
	taken     *atomic.Bool // by the server's loop, or given up when it stops
	w         http.ResponseWriter
	r         *http.Request
	body      []byte
	respCh    chan rackResponse
	execFn    func(*rt.MrbState) error
	execErrCh chan error
}

type rackServerFallback struct {
	s *rackServer
}

func (f rackServerFallback) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.s.serveRubyHTTP(w, r)
}

func (f rackServerFallback) Exec(ctx context.Context, fn func(*rt.MrbState) error) error {
	return f.s.execRuby(ctx, fn)
}

func (s *rackServer) execRuby(ctx context.Context, fn func(*rt.MrbState) error) error {
	if s == nil || s.mrb == nil && !s.blocking {
		return errors.New("rack: server has no MrbState")
	}
	if fn == nil {
		return nil
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if s.blocking {
		errCh := make(chan error, 1)
		req := rackRequest{execFn: fn, execErrCh: errCh}
		select {
		case s.reqCh <- req:
		case <-s.stopCh:
			return errors.New("rack: server stopped")
		case <-ctx.Done():
			return ctx.Err()
		}
		select {
		case err := <-errCh:
			return err
		case <-s.stopCh:
			return errors.New("rack: server stopped")
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.mrb.Lock()
	defer s.mrb.Unlock()
	return fn(s.mrb)
}

type rackHijackState struct {
	ioCls    rt.RClass
	keyIO    rt.Value
	hj       http.Hijacker
	env      rt.Value
	hijacked *bool
	ioVal    rt.Value
}

type rackEnvKeys struct {
	reqMethod      rt.Value
	scriptName     rt.Value
	pathInfo       rt.Value
	queryString    rt.Value
	requestURI     rt.Value
	serverProto    rt.Value
	serverName     rt.Value
	serverPort     rt.Value
	httpHost       rt.Value
	remoteAddr     rt.Value
	contentType    rt.Value
	contentLength  rt.Value
	rackVersion    rt.Value
	rackScheme     rt.Value
	rackInput      rt.Value
	rackErrors     rt.Value
	rackMultiThr   rt.Value
	rackMultiProc  rt.Value
	rackRunOnce    rt.Value
	rackHijack     rt.Value
	rackHijackProc rt.Value
	rackHijackIO   rt.Value
	headers        map[string]rt.Value
	canonHeaders   map[string]rt.Value
	rackVerVal     rt.Value
	symStderr      rt.MrbSym
	sioCls         rt.RClass
	ioCls          rt.RClass
	emptyInput     rt.Value
	hijackState    *rackHijackState
	hijackProc     rt.Value
	// helper is ORuby::Rack, looked up once per worker (a class: rooted
	// by its constant)
	helper   rt.Value
	helperOK bool
}

func newRackEnvKeys(mrb *rt.MrbState) *rackEnvKeys {
	mk := func(s string) rt.Value {
		v := mrb.StrNewFrozen(s).Value()
		mrb.GCRegister(v)
		return v
	}
	rackVer := mrb.AryNewFromValues(rt.MrbFixnumValue(1), rt.MrbFixnumValue(3)).Value()
	mrb.GCRegister(rackVer)
	sioCls := mrb.ClassGetID(mrb.Intern("StringIO"))
	ioCls := mrb.ClassGetID(mrb.Intern("IO"))
	var emptyInput rt.Value
	if !sioCls.IsNil() {
		emptyBody := mrb.Call(mrb.BytesValue(nil), "b")
		if v, err := rt.Funcall(mrb, sioCls.Value(), "new", emptyBody); err == nil {
			mrb.GCRegister(v)
			emptyInput = v
		}
	}
	rackHijackIO := mk("rack.hijack_io")
	var hs *rackHijackState
	var hijackProc rt.Value
	if !ioCls.IsNil() {
		hs = &rackHijackState{ioCls: ioCls, keyIO: rackHijackIO}
		hijackProc = mrb.ProcNewCFunc(func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
			if !hs.ioVal.IsNil() {
				return hs.ioVal
			}
			if hs.hj == nil {
				return mrb.Raise(mrb.ERuntimeError(), "rack.hijack unavailable")
			}
			conn, rw, err := hs.hj.Hijack()
			if err != nil {
				return mrb.RaiseError(err)
			}
			if rw != nil {
				_ = rw.Flush()
			}
			fc, ok := conn.(interface{ File() (*os.File, error) })
			if !ok {
				_ = conn.Close()
				return mrb.Raise(mrb.ERuntimeError(), "hijacked connection does not support File()")
			}
			f, err := fc.File()
			_ = conn.Close()
			if err != nil {
				return mrb.RaiseError(err)
			}
			ioVal := mrb.DataWrapInterface(hs.ioCls, f).Value()
			hs.ioVal = ioVal
			mrb.HashSet(hs.env, hs.keyIO, ioVal)
			if hs.hijacked != nil {
				*hs.hijacked = true
			}
			return ioVal
		}).Value()
		mrb.GCRegister(hijackProc)
	}
	k := &rackEnvKeys{
		reqMethod:      mk("REQUEST_METHOD"),
		scriptName:     mk("SCRIPT_NAME"),
		pathInfo:       mk("PATH_INFO"),
		queryString:    mk("QUERY_STRING"),
		requestURI:     mk("REQUEST_URI"),
		serverProto:    mk("SERVER_PROTOCOL"),
		serverName:     mk("SERVER_NAME"),
		serverPort:     mk("SERVER_PORT"),
		httpHost:       mk("HTTP_HOST"),
		remoteAddr:     mk("REMOTE_ADDR"),
		contentType:    mk("CONTENT_TYPE"),
		contentLength:  mk("CONTENT_LENGTH"),
		rackVersion:    mk("rack.version"),
		rackScheme:     mk("rack.url_scheme"),
		rackInput:      mk("rack.input"),
		rackErrors:     mk("rack.errors"),
		rackMultiThr:   mk("rack.multithread"),
		rackMultiProc:  mk("rack.multiprocess"),
		rackRunOnce:    mk("rack.run_once"),
		rackHijack:     mk("rack.hijack?"),
		rackHijackProc: mk("rack.hijack"),
		rackHijackIO:   rackHijackIO,
		headers:        make(map[string]rt.Value, 16),
		canonHeaders:   make(map[string]rt.Value, 16),
		rackVerVal:     rackVer,
		symStderr:      mrb.Intern("$stderr"),
		sioCls:         sioCls,
		ioCls:          ioCls,
		emptyInput:     emptyInput,
		hijackState:    hs,
		hijackProc:     hijackProc,
	}
	for _, h := range []struct{ raw, rack string }{
		{"Accept", "HTTP_ACCEPT"},
		{"Accept-Encoding", "HTTP_ACCEPT_ENCODING"},
		{"Accept-Language", "HTTP_ACCEPT_LANGUAGE"},
		{"Authorization", "HTTP_AUTHORIZATION"},
		{"Connection", "HTTP_CONNECTION"},
		{"Cookie", "HTTP_COOKIE"},
		{"User-Agent", "HTTP_USER_AGENT"},
		{"X-Forwarded-For", "HTTP_X_FORWARDED_FOR"},
		{"X-Forwarded-Proto", "HTTP_X_FORWARDED_PROTO"},
		{"X-Request-Id", "HTTP_X_REQUEST_ID"},
	} {
		v := mk(h.rack)
		k.headers[h.rack] = v
		k.canonHeaders[h.raw] = v
	}
	return k
}

func (k *rackEnvKeys) canonHeaderKey(mrb *rt.MrbState, raw string) rt.Value {
	if v, ok := k.canonHeaders[raw]; ok {
		return v
	}
	upper := "HTTP_" + strings.ToUpper(strings.ReplaceAll(raw, "-", "_"))
	v := k.headerKey(mrb, upper)
	if len(k.canonHeaders) < 128 {
		k.canonHeaders[raw] = v
	}
	return v
}

func (k *rackEnvKeys) headerKey(mrb *rt.MrbState, name string) rt.Value {
	if v, ok := k.headers[name]; ok {
		return v
	}
	if len(k.headers) >= 128 {
		return mrb.StrNew(name)
	}
	v := mrb.StrNewFrozen(name).Value()
	mrb.GCRegister(v)
	k.headers[name] = v
	return v
}

type rackServer struct {
	mrb           *rt.MrbState
	app           rt.Value
	keys          *rackEnvKeys
	host          string
	port          int
	addr          string // of a front: its key in workersBy
	publicDir     string
	healthPath    string
	fastHandler   FastHandler
	simple        *simpleRoutes
	listener      net.Listener
	server        *http.Server
	mu            sync.Mutex
	running       bool
	blocking      bool
	joinedWorkers int
	front         *rackServer // with in-process workers: what listens for them
	reqCh         chan rackRequest
	stopCh        chan struct{}
	stopOnce      sync.Once
}

func (s *rackServer) GCMark(mark func(rt.Value)) {
	mark(s.app)
	if s.keys != nil {
		mark(s.keys.rackVerVal)
		mark(s.keys.emptyInput)
		mark(s.keys.helper)
	}
}

func getSrv(mrb *rt.MrbState, self rt.Value) *rackServer {
	s, _ := rb.Get[*rackServer](mrb, self)
	return s
}

func optString(mrb *rt.MrbState, opts rt.Value, key, def string) string {
	if opts.IsNil() || !opts.IsHash() {
		return def
	}
	for _, k := range []rt.Value{mrb.SymbolValue(mrb.Intern(key)), mrb.StrNew(key)} {
		if v, err := rt.Funcall(mrb, opts, "[]", k); err == nil && !v.IsNil() {
			return v.String()
		}
	}
	return def
}

func optInt(mrb *rt.MrbState, opts rt.Value, key string, def int) int {
	if opts.IsNil() || !opts.IsHash() {
		return def
	}
	for _, k := range []rt.Value{mrb.SymbolValue(mrb.Intern(key)), mrb.StrNew(key)} {
		if v, err := rt.Funcall(mrb, opts, "[]", k); err == nil && !v.IsNil() {
			if v.IsInt() {
				return rt.MrbFixnum(v)
			}
			if iv, err := rt.Funcall(mrb, v, "to_i"); err == nil && iv.IsInt() {
				return rt.MrbFixnum(iv)
			}
		}
	}
	return def
}

func srvInit(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if hr, ok := any(mrb).(interface{ RunIbisBootHooks() error }); ok {
		if err := hr.RunIbisBootHooks(); err != nil {
			return mrb.RaiseError(err)
		}
	}
	if gcer, ok := any(mrb).(interface{ FullGC() }); ok {
		gcer.FullGC()
	}
	args := mrb.GetArgs()
	app := args.Item(0)
	opts := mrb.NilValue()
	if args.Len() >= 2 && args.Item(1).IsHash() {
		opts = args.Item(1)
	}
	if kw := mrb.KeywordArgs().Value(); !kw.IsNil() && kw.IsHash() {
		if opts.IsNil() {
			opts = kw
		} else if merged, err := rt.Funcall(mrb, opts, "merge", kw); err == nil {
			opts = merged
		}
	}

	host := optString(mrb, opts, "Host", optString(mrb, opts, "host", "127.0.0.1"))
	port := optInt(mrb, opts, "Port", optInt(mrb, opts, "port", 9292))
	publicDir := optString(mrb, opts, "public_dir", optString(mrb, opts, "static_dir", ""))
	healthPath := optString(mrb, opts, "health_path", "")

	s := &rackServer{
		mrb:        mrb,
		app:        app,
		keys:       newRackEnvKeys(mrb),
		host:       host,
		port:       port,
		publicDir:  publicDir,
		healthPath: healthPath,
		reqCh:      make(chan rackRequest, 64),
		stopCh:     make(chan struct{}),
	}
	rb.Set(mrb, self, s)
	mrb.IVSet(self, mrb.Intern("@app"), app)
	if nb, ok := any(mrb).(interface{ BeginNursery() }); ok {
		nb.BeginNursery()
	}
	return self
}

func srvHost(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.StrNew(getSrv(mrb, self).host)
}

func srvPort(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := getSrv(mrb, self)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener != nil {
		if ta, ok := s.listener.Addr().(*net.TCPAddr); ok {
			return rt.MrbFixnumValue(ta.Port)
		}
	}
	return rt.MrbFixnumValue(s.port)
}

func srvAddr(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := getSrv(mrb, self)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener != nil {
		return mrb.StrNew(s.listener.Addr().String())
	}
	return mrb.StrNew(net.JoinHostPort(s.host, fmt.Sprintf("%d", s.port)))
}

func srvRunning(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := getSrv(mrb, self)
	s.mu.Lock()
	defer s.mu.Unlock()
	return mrb.BoolValue(s.running)
}

func (s *rackServer) listen(blocking bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener != nil {
		return nil
	}
	addr := net.JoinHostPort(s.host, fmt.Sprintf("%d", s.port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	if s.fastHandler == nil {
		fh, err := buildDefaultFastHandler(rackServerFallback{s: s})
		if err != nil {
			_ = ln.Close()
			return err
		}
		s.fastHandler = fh
	}
	if s.mrb != nil {
		s.findSimpleRoutes(s)
	}
	s.listener = ln
	s.blocking = blocking
	s.running = true
	s.server = &http.Server{
		Handler:           http.HandlerFunc(s.serveHTTP),
		ReadHeaderTimeout: 30 * time.Second,
	}
	return nil
}

func serveStaticOrHealth(w http.ResponseWriter, r *http.Request, healthPath, publicDir string) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if healthPath != "" && r.URL.Path == healthPath {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte("OK"))
		}
		return true
	}
	if publicDir != "" {
		clean := filepath.Clean("/" + r.URL.Path)
		rel := strings.TrimPrefix(clean, "/")
		if rel != "" && rel != "." {
			full := filepath.Join(publicDir, filepath.FromSlash(rel))
			if info, err := os.Stat(full); err == nil && !info.IsDir() {
				if strings.HasPrefix(clean, "/assets/") && w.Header().Get("Cache-Control") == "" {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				http.ServeFile(w, r, full)
				return true
			}
		}
	}
	return false
}

func (s *rackServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if s.fastHandler != nil && s.fastHandler(w, r) {
		return
	}
	if serveStaticOrHealth(w, r, s.healthPath, s.publicDir) {
		return
	}
	if s.simple != nil && s.simple.Serve(w, r) {
		return
	}
	s.serveRubyHTTP(w, r)
}

// otherRubyThreads reports whether the interpreter runs Ruby threads
// besides the main one (pure only: the cgo runtime always dispatches through
// the main loop).
func (s *rackServer) otherRubyThreads() bool {
	t, ok := any(s.mrb).(interface{ OtherRubyThreads() bool })
	return ok && t.OtherRubyThreads()
}

func (s *rackServer) serveRubyHTTP(w http.ResponseWriter, r *http.Request) {
	var body []byte
	if r.Body != nil && r.Body != http.NoBody && r.ContentLength != 0 {
		var err error
		body, err = io.ReadAll(r.Body)
		_ = r.Body.Close()
		if err != nil {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
	}

	var resp rackResponse
	if s.blocking || s.otherRubyThreads() {
		// with Ruby threads besides the main one, the request goes to the
		// main thread's loop (srvRunBlocking), which waits for the
		// interpreter its turn: run here, it would run on whichever
		// thread's context is current
		req := rackRequest{w: w, r: r, body: body, respCh: make(chan rackResponse, 1), taken: new(atomic.Bool)}
		select {
		case s.reqCh <- req:
		case <-s.stopCh:
			http.Error(w, "Server shutting down", http.StatusServiceUnavailable)
			return
		case <-r.Context().Done():
			return
		}
		select {
		case resp = <-req.respCh:
		case <-s.stopCh:
			if req.taken.CompareAndSwap(false, true) {
				http.Error(w, "Server shutting down", http.StatusServiceUnavailable)
				return
			}
			select { // it runs: shutdown waits for it
			case resp = <-req.respCh:
			case <-r.Context().Done():
				return
			}
		case <-r.Context().Done():
			return
		}
	} else {
		s.mrb.Lock()
		resp = s.dispatchRuby(w, r, body)
		s.mrb.Unlock()
	}

	if resp.hijacked {
		return
	}
	if resp.err != nil {
		http.Error(w, "Internal Server Error: "+resp.err.Error(), http.StatusInternalServerError)
		return
	}
	for _, kv := range resp.headers {
		w.Header().Add(kv.k, kv.v)
	}
	status := resp.status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	for _, chunk := range resp.body {
		if len(chunk) > 0 {
			_, _ = w.Write(chunk)
		}
	}
}

func (s *rackServer) dispatchRuby(w http.ResponseWriter, r *http.Request, body []byte) rackResponse {
	return dispatchRubyWithState(s.mrb, s.app, s.keys, w, r, body)
}

func dispatchRubyWithState(mrb *rt.MrbState, app rt.Value, keys *rackEnvKeys, w http.ResponseWriter, r *http.Request, body []byte) rackResponse {
	return dispatchRack(mrb, app, keys, w, r, body, nil)
}

// DispatchTimings measures the Rack conversion and application call for one request.
type DispatchTimings struct {
	Environment, Application, Response time.Duration
}

func logRackError(mrb *rt.MrbState, err error) {
	fmt.Fprintf(os.Stderr, "rack error: %v\n", err)
	var exc interface{ Exception() rt.Value }
	if !errors.As(err, &exc) {
		return
	}
	bt, berr := rt.Funcall(mrb, exc.Exception(), "backtrace")
	if berr != nil || !bt.IsArray() {
		return
	}
	for _, frame := range rt.RArraySlice(bt) {
		fmt.Fprintf(os.Stderr, "\tfrom %s\n", frame.String())
	}
}

func dispatchRack(mrb *rt.MrbState, app rt.Value, keys *rackEnvKeys, w http.ResponseWriter, r *http.Request, body []byte, timing *DispatchTimings) rackResponse {
	ai := mrb.GCArenaSave()
	defer func() {
		mrb.GCArenaRestore(ai)
		if gc, ok := any(mrb).(interface{ CollectAfterRequest() }); ok {
			gc.CollectAfterRequest()
		}
	}()

	var start time.Time
	if timing != nil {
		start = time.Now()
	}
	var hijacked bool
	env := buildRackEnv(mrb, keys, w, r, body, &hijacked)
	if timing != nil {
		now := time.Now()
		timing.Environment = now.Sub(start)
		start = now
	}
	res, err := rt.Funcall(mrb, app, "call", env)
	if timing != nil {
		now := time.Now()
		timing.Application = now.Sub(start)
		start = now
	}
	if hijacked {
		return rackResponse{hijacked: true}
	}
	if err != nil {
		logRackError(mrb, err)
		return rackResponse{err: err}
	}
	if !res.IsArray() || rt.RArrayLen(res) < 3 {
		return rackResponse{err: fmt.Errorf("rack app must return [status, headers, body]")}
	}

	status := mrb.AryRef(res, 0).Int()
	headersVal := mrb.AryRef(res, 1)
	bodyVal := mrb.AryRef(res, 2)

	hdrs := rackHeaders(mrb, headersVal)

	var chunks [][]byte
	if bodyVal.IsArray() {
		n := rt.RArrayLen(bodyVal)
		chunks = make([][]byte, 0, n)
		for i := 0; i < n; i++ {
			chunks = append(chunks, bodyChunk(mrb.AryRef(bodyVal, i)))
		}
	} else {
		// Collect via Ruby helper (handles #each and Rack 3 callable body + #close)
		if !keys.helperOK {
			keys.helper, keys.helperOK = rb.ClassPath(mrb, "ORuby::Rack").Value(), true
		}
		collected, err := rt.Funcall(mrb, keys.helper, "__collect_body", bodyVal)
		if err != nil {
			logRackError(mrb, err)
			return rackResponse{err: err}
		}
		if collected.IsArray() {
			n := rt.RArrayLen(collected)
			chunks = make([][]byte, 0, n)
			for i := 0; i < n; i++ {
				chunks = append(chunks, bodyChunk(mrb.AryRef(collected, i)))
			}
		}
	}

	if bodyVal.IsArray() && mrb.RespondTo(bodyVal, mrb.Intern("close")) {
		_, _ = rt.Funcall(mrb, bodyVal, "close")
	}

	if timing != nil {
		timing.Response = time.Since(start)
	}
	return rackResponse{status: int(status), headers: hdrs, body: chunks}
}

// bodyChunk is the bytes of a body String, written to the client once the
// interpreter may already run another request. On pure they are the String's
// own buffer: StrSnapshot marks it as shared, so a later write to the String
// copies it first and the collector does not reuse it for another String.
func bodyChunk(v rt.Value) []byte {
	rt.StrSnapshot(v)
	return v.Bytes()
}

func rackHeaders(mrb *rt.MrbState, value rt.Value) []rackHeaderPair {
	if !value.IsHash() {
		return nil
	}
	var headers []rackHeaderPair

	set := func(key, val rt.Value) {
		if val.IsNil() {
			return
		}
		name := key.String()
		if val.IsArray() {
			// Rack 3 represents repeated headers with an array.
			for _, part := range rt.RArraySlice(val) {
				headers = append(headers, rackHeaderPair{name, part.String()})
			}
		} else {
			// Rack 2 represents repeated headers with newlines.
			for part := range strings.SplitSeq(val.String(), "\n") {
				headers = append(headers, rackHeaderPair{name, part})
			}
		}
	}

	if mrb.AotIdxOK(rt.AotIdxHashAref, value) {
		entries := rt.RHashEntries(value)
		stringKeys := true
		for _, entry := range entries {
			if entry[0].Type() != rt.MrbTTUndef && !entry[0].IsString() {
				stringKeys = false
				break
			}
		}
		if stringKeys {
			headers = make([]rackHeaderPair, 0, len(entries))
			for _, entry := range entries {
				if entry[0].IsString() {
					set(entry[0], entry[1])
				}
			}
			return headers
		}
	}

	keys := mrb.HashKeys(value)
	n := rt.RArrayLen(keys.Value())
	headers = make([]rackHeaderPair, 0, n)
	for i := 0; i < n; i++ {
		key := mrb.AryRef(keys, i)
		if val, err := rt.Funcall(mrb, value, "[]", key); err == nil {
			set(key, val)
		}
	}
	return headers
}

func buildRackEnv(mrb *rt.MrbState, keys *rackEnvKeys, w http.ResponseWriter, r *http.Request, body []byte, hijacked *bool) rt.Value {
	if keys == nil {
		keys = newRackEnvKeys(mrb)
	}
	env := mrb.HashNewCapa(19 + len(r.Header))
	setStr := func(k rt.Value, v string) {
		mrb.HashSet(env, k, mrb.StrNew(v))
	}

	setStr(keys.reqMethod, r.Method)
	setStr(keys.scriptName, "")
	setStr(keys.pathInfo, r.URL.Path)
	setStr(keys.queryString, r.URL.RawQuery)
	setStr(keys.requestURI, r.RequestURI)
	setStr(keys.serverProto, r.Proto)

	serverName, serverPort := r.Host, ""
	if h, p, err := net.SplitHostPort(r.Host); err == nil {
		serverName, serverPort = h, p
	} else if r.TLS != nil {
		serverPort = "443"
	} else {
		serverPort = "80"
	}
	setStr(keys.serverName, serverName)
	setStr(keys.serverPort, serverPort)
	if r.Host != "" {
		setStr(keys.httpHost, r.Host)
	}

	remoteAddr := r.RemoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		remoteAddr = h
	}
	setStr(keys.remoteAddr, remoteAddr)

	for k, vals := range r.Header {
		var joined string
		if len(vals) == 1 {
			joined = vals[0]
		} else if k == "Cookie" {
			joined = strings.Join(vals, "; ")
		} else {
			joined = strings.Join(vals, ", ")
		}
		switch k {
		case "Content-Type":
			setStr(keys.contentType, joined)
		case "Content-Length":
			setStr(keys.contentLength, joined)
		default:
			setStr(keys.canonHeaderKey(mrb, k), joined)
		}
	}
	if r.ContentLength >= 0 {
		if _, ok := r.Header["Content-Length"]; !ok {
			setStr(keys.contentLength, strconv.FormatInt(r.ContentLength, 10))
		}
	}

	mrb.HashSet(env, keys.rackVersion, mrb.AryNewFromValues(rt.MrbFixnumValue(1), rt.MrbFixnumValue(3)).Value())

	if r.TLS != nil {
		setStr(keys.rackScheme, "https")
	} else {
		setStr(keys.rackScheme, "http")
	}

	// rack.input as binary StringIO
	if len(body) == 0 && !keys.emptyInput.IsNil() {
		mrb.HashSet(env, keys.rackInput, keys.emptyInput)
	} else if !keys.sioCls.IsNil() {
		bodyVal := mrb.Call(mrb.BytesValue(body), "b")
		inputVal, err := rt.Funcall(mrb, keys.sioCls.Value(), "new", bodyVal)
		if err == nil {
			mrb.HashSet(env, keys.rackInput, inputVal)
		}
	}
	mrb.HashSet(env, keys.rackErrors, mrb.GVGet(keys.symStderr))
	mrb.HashSet(env, keys.rackMultiThr, mrb.FalseValue())
	mrb.HashSet(env, keys.rackMultiProc, mrb.FalseValue())
	mrb.HashSet(env, keys.rackRunOnce, mrb.FalseValue())
	if hj, ok := w.(http.Hijacker); ok && keys.hijackState != nil && !keys.hijackProc.IsNil() {
		keys.hijackState.hj = hj
		keys.hijackState.env = env.Value()
		keys.hijackState.hijacked = hijacked
		keys.hijackState.ioVal = mrb.NilValue()
		mrb.HashSet(env, keys.rackHijack, mrb.TrueValue())
		mrb.HashSet(env, keys.rackHijackProc, keys.hijackProc)
	} else {
		mrb.HashSet(env, keys.rackHijack, mrb.FalseValue())
	}

	return env.Value()
}

func srvStartAsync(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := getSrv(mrb, self)
	if err := s.listen(false); err != nil {
		return mrb.RaiseError(err)
	}
	runtime.GC()
	debug.FreeOSMemory()
	releaseBootPages(mrb)
	go func() {
		_ = s.server.Serve(s.listener)
	}()
	return self
}

func srvRunBlocking(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := getSrv(mrb, self)
	addr := net.JoinHostPort(s.host, strconv.Itoa(s.port))
	workers := inProcessWorkers()
	if workers {
		p, err := s.joinWorkers(addr)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return s.serveFrom(mrb, self, p)
	}
	blocking := !directSingleWorkerDispatch
	if err := s.listen(blocking); err != nil {
		return mrb.RaiseError(err)
	}
	runtime.GC()
	debug.FreeOSMemory()
	releaseBootPages(mrb)

	ctx := mrb.GoContext()
	sigWake := mrb.SignalWake()
	holdSignals(mrb)
	defer releaseSignals(mrb)

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- s.server.Serve(s.listener)
	}()

	wait := newLoopWait()
	for {
		event, req, serveErr := wait.next(mrb, s, ctx, sigWake, serveDone)
		switch event {
		case loopRequest:
			s.answer(req)
		case loopStopping:
			s.shutdown()
			return self
		case loopCanceled:
			s.shutdown()
			if err := mrb.ContextErr(ctx); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		case loopSignaled:
			if !blocking {
				s.mrb.Lock()
			}
			err := checkHeldSignals(mrb)
			if !blocking {
				s.mrb.Unlock()
			}
			if err != nil {
				s.shutdown()
				return mrb.RaiseError(err)
			}
		case loopFinished:
			if serveErr != nil && serveErr != http.ErrServerClosed {
				return mrb.RaiseError(serveErr)
			}
			return self
		}
	}
}

// releaseBootPages gives back the program's own pages that only booting used,
// where the runtime can (pure on Linux).
func releaseBootPages(mrb any) {
	if r, ok := mrb.(interface{ ReleaseBootPages() }); ok {
		r.ReleaseBootPages()
	}
}

// signalHolder is a state that can keep signals for the server's loop
// (pure): one raised in a request would end in the app's error handling, and
// the server would go on.
type signalHolder interface {
	HoldSignals()
	ReleaseSignals()
}

func holdSignals(mrb any) {
	if h, ok := mrb.(signalHolder); ok {
		h.HoldSignals()
	}
}

func releaseSignals(mrb any) {
	if h, ok := mrb.(signalHolder); ok {
		h.ReleaseSignals()
	}
}

// checkHeldSignals is CheckSignals in the server's loop, between requests.
func checkHeldSignals(mrb *rt.MrbState) error {
	releaseSignals(mrb)
	defer holdSignals(mrb)
	return mrb.CheckSignals()
}

// answer runs a request the server's loop took. When Go code panics, the
// client gets its answer before the panic ends the loop.
func (s *rackServer) answer(req rackRequest) {
	if req.taken != nil && !req.taken.CompareAndSwap(false, true) {
		return
	}
	sent := false
	defer func() {
		if sent {
			return
		}
		err := errors.New("the server failed")
		if req.execFn != nil {
			req.execErrCh <- err
		} else {
			req.respCh <- rackResponse{err: err}
		}
	}()
	if req.execFn != nil {
		err := req.execFn(s.mrb)
		sent = true
		req.execErrCh <- err
		return
	}
	resp := s.dispatchRuby(req.w, req.r, req.body)
	sent = true
	req.respCh <- resp
}

// In-process workers (ORUBY_WORKERS=n, set by a program that runs n
// interpreters): the first server of an address makes a front, a server with
// no interpreter of its own that listens. The servers of all interpreters
// take requests from it, each with its own app, so the front stays when one
// of them fails.
var (
	workersMu sync.Mutex
	workersBy = map[string]*rackServer{}
)

func inProcessWorkers() bool {
	n, _ := strconv.Atoi(os.Getenv("ORUBY_WORKERS"))
	return n > 1
}

// joinWorkers gives the front of addr, which the first worker makes.
func (s *rackServer) joinWorkers(addr string) (*rackServer, error) {
	n, _ := strconv.Atoi(os.Getenv("ORUBY_WORKERS"))
	workersMu.Lock()
	p := workersBy[addr]
	first := p == nil
	if first {
		p = &rackServer{
			host: s.host, port: s.port, publicDir: s.publicDir, healthPath: s.healthPath,
			fastHandler: s.fastHandler, reqCh: s.reqCh, stopCh: make(chan struct{}), addr: addr,
		}
		s.findSimpleRoutes(p)
		if err := p.listen(true); err != nil {
			workersMu.Unlock()
			return nil, err
		}
		workersBy[addr] = p
	}
	p.joinedWorkers++
	last := p.joinedWorkers >= n // true for one started again, too
	workersMu.Unlock()

	s.mu.Lock()
	s.front, s.listener, s.running = p, p.listener, true
	s.mu.Unlock()
	if last {
		if rc, ok := any(s.mrb).(interface{ ReleaseSharedDecodedCode() }); ok {
			rc.ReleaseSharedDecodedCode()
		}
	}
	if first || last {
		runtime.GC()
		debug.FreeOSMemory()
		releaseBootPages(s.mrb)
	}
	w, _ := any(s.mrb).(interface {
		WorkerServing()
		WorkerGroupStop(func()) bool
	})
	if first {
		if w != nil {
			w.WorkerGroupStop(p.shutdown)
		}
		go func() {
			if err := p.server.Serve(p.listener); err != nil && err != http.ErrServerClosed {
				fmt.Fprintf(os.Stderr, "rack: %v\n", err)
			}
			p.shutdown()
		}()
	}
	if w != nil {
		w.WorkerServing()
	}
	return p, nil
}

// serveFrom serves the requests p listens for with s's app until p stops.
func (s *rackServer) serveFrom(mrb *rt.MrbState, self rt.Value, p *rackServer) rt.MrbValue {
	ctx := mrb.GoContext()
	sigWake := mrb.SignalWake()
	holdSignals(mrb)
	defer releaseSignals(mrb)
	wait := newLoopWait()
	for {
		event, req, _ := wait.next(mrb, p, ctx, sigWake, nil)
		switch event {
		case loopRequest:
			s.answer(req)
		case loopStopping:
			return self
		case loopCanceled:
			if err := mrb.ContextErr(ctx); err != nil {
				return mrb.RaiseError(err)
			}
			return self
		case loopSignaled:
			if err := checkHeldSignals(mrb); err != nil {
				p.shutdown()
				return mrb.RaiseError(err)
			}
		}
	}
}

// What a server's loop waits for.
const (
	loopRequest = iota
	loopStopping
	loopCanceled
	loopSignaled
	loopFinished
)

// loopWait is the wait of a server's loop. An exception raised into the
// thread (Thread#raise, Timeout) ends the wait with a panic, while the Go
// side of it may still run or have taken a request: that one goes back to the
// queue, for another worker or for the answer that the server stopped.
type loopWait struct {
	mu   sync.Mutex
	left bool          // the loop ended
	gone chan struct{} // closed with it
	has  bool          // req is taken and not yet the loop's
	req  rackRequest
}

func newLoopWait() *loopWait { return &loopWait{gone: make(chan struct{})} }

// next waits for what happens to from, the server that listens.
func (w *loopWait) next(mrb *rt.MrbState, from *rackServer, ctx context.Context, sigWake <-chan struct{}, serveDone <-chan error) (event int, req rackRequest, serveErr error) {
	returned := false
	defer func() {
		if !returned {
			w.leave(from)
		}
	}()
	var ev int
	var evErr error
	mrb.Blocking(func() { ev, evErr = w.take(from, ctx, sigWake, serveDone) })
	returned = true
	if w.has {
		req = w.req
		w.req, w.has = rackRequest{}, false
	}
	return ev, req, evErr
}

// take is the Go side of the wait.
func (w *loopWait) take(from *rackServer, ctx context.Context, sigWake <-chan struct{}, serveDone <-chan error) (event int, serveErr error) {
	select {
	case r := <-from.reqCh:
		w.mu.Lock()
		left := w.left
		if !left {
			w.req, w.has = r, true
		}
		w.mu.Unlock()
		if left {
			from.giveBack(r)
		}
		return loopRequest, nil
	case <-from.stopCh:
		return loopStopping, nil
	case <-ctx.Done():
		return loopCanceled, nil
	case <-sigWake:
		return loopSignaled, nil
	case err := <-serveDone:
		return loopFinished, err
	case <-w.gone:
		return loopCanceled, nil
	}
}

// leave ends the wait for good.
func (w *loopWait) leave(from *rackServer) {
	w.mu.Lock()
	w.left = true
	close(w.gone)
	back, has := w.req, w.has
	w.req, w.has = rackRequest{}, false
	w.mu.Unlock()
	if has {
		go from.giveBack(back)
	}
}

// giveBack puts a request no loop ran into the queue again.
func (s *rackServer) giveBack(req rackRequest) {
	select {
	case s.reqCh <- req:
	case <-s.stopCh: // its client was told
	}
}

func (s *rackServer) shutdown() {
	s.mu.Lock()
	front := s.front
	s.mu.Unlock()
	if front != nil {
		front.shutdown()
	}
	if s.addr != "" {
		workersMu.Lock()
		if workersBy[s.addr] == s {
			delete(workersBy, s.addr)
		}
		workersMu.Unlock()
	}
	s.stopOnce.Do(func() {
		close(s.stopCh)
	})
	s.mu.Lock()
	srv := s.server
	s.running = false
	s.mu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), stopWait)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}

// stopWait is how long a server that stops waits for the requests that run;
// less than the 10 s after which Docker kills a container.
const stopWait = 8 * time.Second

func srvStop(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	getSrv(mrb, self).shutdown()
	return self
}

// WorkerFactory creates and initializes an independent MrbState and its Rack app.
type WorkerFactory func() (*rt.MrbState, rt.Value, error)

// SharedWorkerFactory creates and initializes an MrbState worker sharing a
// SharedRuntime (SymbolTable + immutable Irep trees) and its Rack app.
type SharedWorkerFactory func(shared *rt.SharedRuntime) (*rt.MrbState, rt.Value, error)

// PoolOptions configures a multi-MrbState Rack HTTP server.
type PoolOptions struct {
	Host        string
	Port        int
	Workers     int
	PublicDir   string
	HealthPath  string
	FastHandler FastHandler
	Shared      *rt.SharedRuntime
}

type poolWorker struct {
	mrb  *rt.MrbState
	app  rt.Value
	keys *rackEnvKeys
}

// PoolServer serves HTTP requests across a pool of independent MrbState workers
// without cross-worker GVL contention.
type PoolServer struct {
	opts     PoolOptions
	workers  []*poolWorker
	pool     chan *poolWorker
	stopped  atomic.Bool
	listener net.Listener
	server   *http.Server
	stopCh   chan struct{}
	stopOnce sync.Once
	stopErr  error
}

// NewPoolServer initializes opts.Workers independent MrbState shards and binds the TCP listener.
func NewPoolServer(opts PoolOptions, factory WorkerFactory) (*PoolServer, error) {
	return NewSharedPoolServer(opts, func(_ *rt.SharedRuntime) (*rt.MrbState, rt.Value, error) {
		return factory()
	})
}

// NewSharedPoolServer initializes opts.Workers MrbState shards sharing one
// SharedRuntime (creating one if opts.Shared is nil) and binds the TCP listener.
func NewSharedPoolServer(opts PoolOptions, factory SharedWorkerFactory) (*PoolServer, error) {
	if opts.Host == "" {
		opts.Host = "127.0.0.1"
	}
	if opts.Workers <= 0 {
		opts.Workers = runtime.GOMAXPROCS(0)
	}
	if opts.Workers < 1 {
		opts.Workers = 1
	}
	shared := opts.Shared
	if shared == nil {
		shared = rt.NewSharedRuntime()
	}
	p := &PoolServer{
		opts:   opts,
		pool:   make(chan *poolWorker, opts.Workers),
		stopCh: make(chan struct{}),
	}
	for i := 0; i < opts.Workers; i++ {
		mrb, app, err := factory(shared)
		if err != nil {
			_ = p.Stop()
			return nil, err
		}
		mrb.GCRegister(app)
		w := &poolWorker{mrb: mrb, app: app, keys: newRackEnvKeys(mrb)}
		if gcer, ok := any(mrb).(interface{ FullGC() }); ok {
			gcer.FullGC()
		}
		if trimmer, ok := any(mrb).(interface{ TrimAfterBoot() }); ok {
			trimmer.TrimAfterBoot()
		}
		if nb, ok := any(mrb).(interface{ BeginNursery() }); ok {
			nb.BeginNursery()
		}
		p.workers = append(p.workers, w)
		p.pool <- w
		runtime.GC()
	}
	if rel, ok := any(shared).(interface{ ReleaseDecodedCode() }); ok {
		rel.ReleaseDecodedCode()
	}
	if p.opts.FastHandler == nil {
		fh, err := buildDefaultFastHandler(poolFallbackHandler{p: p})
		if err != nil {
			_ = p.Stop()
			return nil, err
		}
		p.opts.FastHandler = fh
	}
	runtime.GC()
	debug.FreeOSMemory()
	releaseBootPages(p.workers[0].mrb)
	ln, err := net.Listen("tcp", net.JoinHostPort(opts.Host, strconv.Itoa(opts.Port)))
	if err != nil {
		_ = p.Stop()
		return nil, err
	}
	p.listener = ln
	p.server = &http.Server{
		Handler:           http.HandlerFunc(p.serveHTTP),
		ReadHeaderTimeout: 30 * time.Second,
	}
	return p, nil
}

// SetFastHandler updates the PoolServer's FastHandler. Must be configured
// before Start or called safely by the caller.
func (p *PoolServer) SetFastHandler(h FastHandler) {
	p.opts.FastHandler = h
}

// Start begins serving HTTP requests in a background goroutine.
func (p *PoolServer) Start() {
	go func() {
		_ = p.server.Serve(p.listener)
	}()
}

// Addr returns the bound listener address.
func (p *PoolServer) Addr() string {
	return p.listener.Addr().String()
}

// Port returns the bound TCP port.
func (p *PoolServer) Port() int {
	if ta, ok := p.listener.Addr().(*net.TCPAddr); ok {
		return ta.Port
	}
	return p.opts.Port
}

// Stop stops serving requests and closes worker states after their leases end.
// If HTTP shutdown times out, worker cleanup continues after Stop returns.
func (p *PoolServer) Stop() error {
	p.stopOnce.Do(func() {
		p.stopped.Store(true)
		close(p.stopCh)
		if p.server != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			p.stopErr = p.server.Shutdown(ctx)
			cancel()
			_ = p.listener.Close()
			if p.stopErr != nil {
				_ = p.server.Close()
				go p.closeWorkers()
				return
			}
		}
		p.closeWorkers()
	})
	return p.stopErr
}

func (p *PoolServer) closeWorkers() {
	for range p.workers {
		w := <-p.pool
		w.mrb.Close()
	}
	p.workers = nil
}

type poolFallbackHandler struct {
	p *PoolServer
}

func (h poolFallbackHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.p.ServeRuby(w, r)
}

func (h poolFallbackHandler) Exec(ctx context.Context, fn func(*rt.MrbState) error) error {
	return h.p.Exec(ctx, fn)
}

// Exec borrows an idle Ruby worker from the pool and runs fn against its
// *rt.MrbState without GVL contention across workers.
func (p *PoolServer) Exec(ctx context.Context, fn func(*rt.MrbState) error) error {
	if p == nil {
		return errors.New("rack: pool server is nil")
	}
	if p.stopped.Load() {
		return errors.New("rack: pool server stopped")
	}
	if fn == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	} else if err := ctx.Err(); err != nil {
		return err
	}
	var wk *poolWorker
	select {
	case wk = <-p.pool:
	default:
		select {
		case wk = <-p.pool:
		case <-p.stopCh:
			return errors.New("rack: pool server stopped")
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	defer func() { p.pool <- wk }()
	if p.stopped.Load() {
		return errors.New("rack: pool server stopped")
	}
	return fn(wk.mrb)
}

func (p *PoolServer) dispatchWorker(w *poolWorker, rw http.ResponseWriter, r *http.Request, body []byte) rackResponse {
	defer func() { p.pool <- w }()
	if p.stopped.Load() {
		return rackResponse{status: http.StatusServiceUnavailable}
	}
	return dispatchRubyWithState(w.mrb, w.app, w.keys, rw, r, body)
}

func (p *PoolServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if serveStaticOrHealth(w, r, p.opts.HealthPath, p.opts.PublicDir) {
		return
	}
	if p.opts.FastHandler != nil && p.opts.FastHandler(w, r) {
		return
	}
	p.ServeRuby(w, r)
}

// ServeRuby dispatches r directly to a pooled Ruby worker without running
// FastHandler or static/health shortcuts.
func (p *PoolServer) ServeRuby(w http.ResponseWriter, r *http.Request) {
	if p.stopped.Load() {
		http.Error(w, "Server shutting down", http.StatusServiceUnavailable)
		return
	}
	var body []byte
	if r.Body != nil && r.ContentLength != 0 {
		var err error
		body, err = io.ReadAll(r.Body)
		_ = r.Body.Close()
		if err != nil {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
	}
	var wk *poolWorker
	select {
	case wk = <-p.pool:
	default:
		select {
		case wk = <-p.pool:
		case <-p.stopCh:
			http.Error(w, "Server shutting down", http.StatusServiceUnavailable)
			return
		case <-r.Context().Done():
			return
		}
	}
	resp := p.dispatchWorker(wk, w, r, body)
	if resp.hijacked {
		return
	}
	if resp.err != nil {
		http.Error(w, "Internal Server Error: "+resp.err.Error(), http.StatusInternalServerError)
		return
	}
	for _, kv := range resp.headers {
		w.Header().Add(kv.k, kv.v)
	}
	status := resp.status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	for _, chunk := range resp.body {
		if len(chunk) > 0 {
			_, _ = w.Write(chunk)
		}
	}
}
