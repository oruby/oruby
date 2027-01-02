package rack

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
)

// Simple routes: requests for the few paths Rails answers by itself and
// always the same way (the health check, fixed redirects), answered by Go
// without the interpreter. SimpleRoutes.find (simple_routes.rb) picks the
// paths when the server starts, from the application's own route set; an
// application callback or an unknown middleware leaves them all to Ruby.
//
// Go knows neither the headers the configuration adds nor what a health
// check is for. Both come from Ruby: it answers the first requests and one a
// second after that, and Go repeats the answer in between, with its own
// X-Request-Id and X-Runtime. Should two of Ruby's answers differ, the path
// is Ruby's for good; should Ruby hang, so does the health check.

//go:embed simple_routes.rb
var simpleRoutesRb []byte

const (
	simpleFresh    = time.Second     // Ruby is asked again after this
	simpleStale    = 2 * time.Second // nobody is answered by Go after this
	simpleMaxKinds = 64              // hosts, schemes and Accept headers seen per path
)

var (
	simpleMu      sync.RWMutex
	simpleOn      bool
	simpleIgnored []string
)

// SimpleRouteCounts are the requests to simple routes answered by Go and by
// Ruby, and the paths given back to Ruby because its answers differed.
var SimpleRouteCounts struct{ Go, Ruby, Differed atomic.Uint64 }

// SetSimpleRoutes turns simple routes on or off for servers started later.
// ignored names middleware that has no part in the answers of such routes.
func SetSimpleRoutes(on bool, ignored ...string) {
	simpleMu.Lock()
	simpleOn, simpleIgnored = on, slices.Clone(ignored)
	simpleMu.Unlock()
}

// simpleHeaders are the request headers that do not matter to an answer, or
// are part of its key. A request with any other header is Ruby's: a cookie
// (the session may have to be sent back), a condition, a range, a method
// override, a forwarded host.
var simpleHeaders = map[string]bool{
	"Accept": true, "Accept-Encoding": true, "Accept-Language": true, "Cache-Control": true, "Connection": true, "Pragma": true,
	"Priority": true, "Referer": true, "Sec-Ch-Ua": true, "Sec-Ch-Ua-Mobile": true, "Sec-Ch-Ua-Platform": true, "Sec-Fetch-Dest": true,
	"Sec-Fetch-Mode": true, "Sec-Fetch-Site": true, "Sec-Fetch-User": true, "Sec-Gpc": true, "Dnt": true, "Traceparent": true,
	"Tracestate": true, "Upgrade-Insecure-Requests": true, "User-Agent": true, "X-Forwarded-For": true, "X-Forwarded-Proto": true,
	"X-Real-Ip": true, "X-Request-Id": true, "X-Request-Start": true,
}

type simpleRoutes struct {
	fallback http.Handler
	paths    map[string]*simplePath
}

type simplePath struct {
	off   atomic.Bool
	mu    sync.RWMutex
	kinds map[string]*simpleKind
}

// simpleKind is the answer to one kind of request.
type simpleKind struct {
	asking atomic.Bool // a request is with Ruby
	answer atomic.Pointer[simpleAnswer]
}

type simpleAnswer struct {
	at        time.Time
	checked   bool // Ruby gave it twice
	status    int
	header    http.Header // without X-Request-Id and X-Runtime
	requestID bool
	runtime   bool
	body      []byte
}

func (a *simpleAnswer) same(b *simpleAnswer) bool {
	if a.status != b.status || a.requestID != b.requestID || a.runtime != b.runtime || string(a.body) != string(b.body) || len(a.header) != len(b.header) {
		return false
	}
	for k, v := range a.header {
		if !slices.Equal(v, b.header[k]) {
			return false
		}
	}
	return true
}

func newSimpleRoutes(paths []string, fallback http.Handler) *simpleRoutes {
	s := &simpleRoutes{fallback: fallback, paths: map[string]*simplePath{}}
	for _, p := range paths {
		s.paths[p] = &simplePath{kinds: map[string]*simpleKind{}}
	}
	return s
}

// Serve is a FastHandler.
func (s *simpleRoutes) Serve(w http.ResponseWriter, r *http.Request) bool {
	p := s.paths[r.URL.Path]
	if p == nil || p.off.Load() || r.Method != http.MethodGet && r.Method != http.MethodHead ||
		r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" || r.ContentLength != 0 || !strings.HasPrefix(r.RequestURI, "/") {
		return false
	}
	for name, values := range r.Header {
		if len(values) != 1 || !simpleHeaders[name] && (name != "Cookie" || values[0] != "") {
			return false
		}
	}
	start := time.Now()
	k := p.kind(r)
	if k == nil {
		return false
	}
	a := k.answer.Load()
	if a != nil && a.checked {
		age := start.Sub(a.at)
		if age < simpleFresh || age < simpleStale && !k.asking.CompareAndSwap(false, true) {
			a.write(w, r, start)
			SimpleRouteCounts.Go.Add(1)
			return true
		}
	}
	k.asking.Store(true)
	defer k.asking.Store(false)
	rec := &simpleRecorder{ResponseWriter: w}
	s.fallback.ServeHTTP(rec, r)
	SimpleRouteCounts.Ruby.Add(1)
	got := rec.take(r)
	switch {
	case got == nil:
		k.answer.Store(nil)
	case a != nil && !a.same(got):
		p.off.Store(true)
		SimpleRouteCounts.Differed.Add(1)
	default:
		got.checked = a != nil
		k.answer.Store(got)
	}
	return true
}

func (p *simplePath) kind(r *http.Request) *simpleKind {
	key := r.Method + "\x00" + r.Host + "\x00" + r.Header.Get("X-Forwarded-Proto") + "\x00" + r.Header.Get("Accept")
	p.mu.RLock()
	k := p.kinds[key]
	p.mu.RUnlock()
	if k != nil || len(key) > 512 {
		return k
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if k = p.kinds[key]; k == nil && len(p.kinds) < simpleMaxKinds {
		k = &simpleKind{}
		p.kinds[key] = k
	}
	return k
}

func (a *simpleAnswer) write(w http.ResponseWriter, r *http.Request, start time.Time) {
	h := w.Header()
	for k, v := range a.header {
		h[k] = slices.Clone(v)
	}
	if a.requestID {
		h["X-Request-Id"] = []string{requestID(r.Header.Get("X-Request-Id"))}
	}
	if a.runtime {
		h["X-Runtime"] = []string{strconv.FormatFloat(time.Since(start).Seconds(), 'f', 6, 64)}
	}
	w.WriteHeader(a.status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(a.body)
	}
}

// requestID is ActionDispatch::RequestId#make_request_id.
func requestID(given string) string {
	if strings.Trim(given, " \t") != "" {
		id := strings.Map(func(c rune) rune {
			if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '@' {
				return c
			}
			return -1
		}, given)
		return id[:min(len(id), 255)]
	}
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	s := hex.EncodeToString(b[:])
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:]
}

// simpleRecorder keeps what Ruby answers while passing it on.
type simpleRecorder struct {
	http.ResponseWriter
	status int
	header http.Header
	body   []byte
}

func (rec *simpleRecorder) Unwrap() http.ResponseWriter { return rec.ResponseWriter }

func (rec *simpleRecorder) WriteHeader(status int) {
	if rec.status == 0 {
		rec.status, rec.header = status, rec.ResponseWriter.Header().Clone()
	}
	rec.ResponseWriter.WriteHeader(status)
}

func (rec *simpleRecorder) Write(b []byte) (int, error) {
	if rec.status == 0 {
		rec.WriteHeader(http.StatusOK)
	}
	rec.body = append(rec.body, b...)
	return rec.ResponseWriter.Write(b)
}

// take returns the recorded answer, or nil for one not to be repeated.
func (rec *simpleRecorder) take(r *http.Request) *simpleAnswer {
	h := rec.header
	redirect := rec.status >= 301 && rec.status <= 308 && rec.status != http.StatusNotModified
	if h == nil || rec.status != http.StatusOK && !redirect || len(h["Set-Cookie"]) != 0 || len(rec.body) > 1<<16 {
		return nil
	}
	a := &simpleAnswer{at: time.Now(), status: rec.status, header: h, body: rec.body}
	_, a.requestID = h["X-Request-Id"]
	_, a.runtime = h["X-Runtime"]
	delete(h, "X-Request-Id")
	delete(h, "X-Runtime")
	return a
}

// findSimpleRoutes asks the application for its simple routes. Having none is
// no error: ORUBY_SIMPLE_ROUTES=log tells why. The server that listens, to,
// answers them (s itself, or the front of its workers).
func (s *rackServer) findSimpleRoutes(to *rackServer) {
	simpleMu.RLock()
	on, ignored := simpleOn, simpleIgnored
	simpleMu.RUnlock()
	setting := os.Getenv("ORUBY_SIMPLE_ROUTES")
	if !on || setting == "off" {
		return
	}
	mrb := s.mrb
	ai := mrb.GCArenaSave()
	defer mrb.GCArenaRestore(ai)
	rb.LoadRuby(mrb, "<internal:oruby/rack/simple_routes>", simpleRoutesRb)
	find, err := rt.Funcall(mrb, mrb.ModuleGet("ORuby").Value(), "const_get", mrb.StrNew("Rack::SimpleRoutes"))
	if err != nil {
		return
	}
	res, err := rt.Funcall(mrb, find, "find", mrb.StrNew(strings.Join(ignored, ",")))
	if err != nil {
		if setting == "log" {
			fmt.Fprintln(os.Stderr, "simple routes: none:", err)
		}
		return
	}
	paths, why, _ := strings.Cut(mrb.String(res), "\n")
	if setting == "log" {
		fmt.Fprintf(os.Stderr, "simple routes: %s %s\n", paths, why)
	}
	if paths != "" {
		to.simple = newSimpleRoutes(strings.Split(paths, " "), rackServerFallback{s: to})
	}
}
