package regexp

import (
	"errors"
	"fmt"
	"io"
	goregexp "regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/oruby/oruby/gem/regexp/internal/jis"
	"github.com/oruby/oruby/rt"
)

var matchTimeout atomic.Int64

// MatchTimeout returns the process-wide match limit (0 = none).
func MatchTimeout() time.Duration { return time.Duration(matchTimeout.Load()) }

// SetMatchTimeout sets Regexp.timeout (process-wide).
func SetMatchTimeout(d time.Duration) {
	matchTimeout.Store(int64(d))
	if nativeTimeout != nil {
		nativeTimeout(d)
	}
}

// The C front ends of the native engine (gem/regexp/full, native_fast.c):
// nativeInstall puts them on a state's Regexp and String, nativeTimeout
// tells them Regexp.timeout, under which they leave matching to Go.
var (
	nativeInstall func(state uintptr)
	nativeTimeout func(time.Duration)
)

// RegisterNativeFast registers the native engine's C front ends.
func RegisterNativeFast(install func(state uintptr), timeout func(time.Duration)) {
	nativeInstall, nativeTimeout = install, timeout
	timeout(MatchTimeout())
}

// NativeEngine is an engine whose compiled pattern the C front ends match
// with: NativePattern is its address (0: none), valid while the engine is
// reachable.
type NativeEngine interface {
	NativePattern() uintptr
}

// Engine runs a compiled pattern. All offsets are byte offsets into s.
//
// Importing gem/regexp/full registers mruby's engine as primary. Without
// a primary engine, the gem uses Go's RE2 engine and any installed fallback.
type Engine interface {
	// FindAt returns the leftmost match starting at or after byte pos, using
	// all of s as context for anchors and lookbehind. The result is
	// [start, end, g1start, g1end, ...] with -1 for groups that did not
	// participate, or nil when there is no match.
	FindAt(s string, pos int) ([]int, error)
	// NumSubexp returns the number of capture groups.
	NumSubexp() int
	// SubexpNames returns NumSubexp()+1 names; "" for unnamed groups and index 0.
	SubexpNames() []string
}

// TimedEngine can interrupt a search at its deadline.
type TimedEngine interface {
	FindAtDeadline(s string, pos int, deadline time.Time) ([]int, error)
}

// TimeoutEngine takes Regexp.timeout as a budget and starts its clock only
// once a search runs long, so a search that ends quickly never reads it.
// The encoding is "" for the engine's own.
type TimeoutEngine interface {
	FindAtTimeout(s, encoding string, pos int, timeout time.Duration) ([]int, error)
	MatchAtTimeout(s, encoding string, pos int, timeout time.Duration) (bool, error)
}

// HereEngine tries a match at one position only: what FindAt finds, if it
// begins at pos, without a look at the text behind a failure. The timeout is
// TimeoutEngine's, 0 for none.
type HereEngine interface {
	FindHere(s, encoding string, pos int, timeout time.Duration) ([]int, error)
}

// EncodedEngine matches subjects in a named legacy encoding directly, without
// converting the whole string in regexpText first.
type EncodedEngine interface {
	SupportsRawEncoding(enc string) bool
}

var ErrMatchTimeout = errors.New("regexp match timeout")

// FallbackFunc compiles a Ruby regexp that the RE2 engine cannot express.
// source is the Ruby pattern as written; options are Ruby Regexp options.
type FallbackFunc func(source string, options int) (Engine, error)

var (
	fallbackMu sync.RWMutex
	fallback   FallbackFunc
)

// RegisterFallback installs the engine used for patterns RE2 cannot express.
// Without one, such patterns raise RegexpError naming the unsupported construct.
func RegisterFallback(f FallbackFunc) {
	fallbackMu.Lock()
	fallback = f
	fallbackMu.Unlock()
}

var primary FallbackFunc

var encodedPrimary func(source string, options int, encoding string) (Engine, error)

// RegisterEncodedPrimary installs the Go compiler for encoded regexp
// sources. Like the runtime's other compile hooks, register it during init.
func RegisterEncodedPrimary(f func(source string, options int, encoding string) (Engine, error)) {
	encodedPrimary = f
}

// RegisterPrimary installs the engine tried first for every pattern:
// gem/regexp/full registers mruby's regexp engine. RE2 and the fallback
// take the patterns it rejects.
func RegisterPrimary(f FallbackFunc) {
	fallbackMu.Lock()
	primary = f
	fallbackMu.Unlock()
}

func getPrimary() FallbackFunc {
	fallbackMu.RLock()
	defer fallbackMu.RUnlock()
	return primary
}

func getFallback() FallbackFunc {
	fallbackMu.RLock()
	defer fallbackMu.RUnlock()
	return fallback
}

// Regexp is the Go value behind a Ruby Regexp object.
type Regexp struct {
	source  string // Ruby source as written
	pattern string // normalized engine source for legacy encodings, if different
	options int    // Ruby options (IgnoreCase, Extended, Multiline)
	enc     string // Encoding name given by Regexp#initialize ("": from source)
	engine  Engine
	re2     *goregexp.Regexp // set when engine is RE2
	timeout time.Duration    // explicit per-regexp limit; otherwise use MatchTimeout

	// startContext is set when the pattern uses assertions that look before
	// the search position (^, \A, \b, \B). RE2 cannot start a search inside
	// a string, so searches at pos > 0 use the fallback engine when present.
	startContext bool
	lineStart    bool
	nestedRepeat bool
	ctxOnce      sync.Once
	ctxEngine    Engine

	namesOnce sync.Once
	names     []string

	encOnce  sync.Once // EncodingOf's answer
	encName  string
	encFixed bool

	toSOnce  sync.Once
	toSCache string
}

// GCLeaf tells pure's collectors that a Regexp holds no Ruby Values.
func (*Regexp) GCLeaf() {}

// RegexpError is a pattern compile error; the gem raises it as RegexpError.
type RegexpError struct{ msg string }

func (e *RegexpError) Error() string { return e.msg }

// NewRegexpError returns an error raised in Ruby as RegexpError.
func NewRegexpError(msg string) error { return &RegexpError{msg} }

// nativeSyntaxError identifies Ruby syntax the Go translators cannot express.
type nativeSyntaxError struct{ *RegexpError }

// NeedsNativeSyntax reports whether err calls for a native regexp engine.
func NeedsNativeSyntax(err error) bool {
	var native *nativeSyntaxError
	return errors.As(err, &native)
}

// compileRuby compiles a Ruby regexp: RE2 when the pattern can be expressed
// exactly, otherwise the registered fallback engine.
// compiled: the engine of each (source, options) compiled so far (engines are
// immutable and safe for concurrent use); every Regexp gets its own struct
type compiledKey struct {
	source  string
	options int
}
type compiledRe struct {
	re2          *goregexp.Regexp
	engine       Engine
	startContext bool
	lineStart    bool
	nestedRepeat bool
}

var (
	compiled      sync.Map // compiledKey -> *compiledRe
	compiledCount atomic.Int32
)

const compiledMax = 4096 // patterns built at run time do not grow it forever

// compileRuby compiles a Ruby regexp, once per (source, options): a regexp
// literal is compiled each time it is evaluated
func compileRuby(source string, options int) (*Regexp, error) {
	key := compiledKey{source, options}
	if c, ok := compiled.Load(key); ok {
		cr := c.(*compiledRe)
		return &Regexp{source: source, options: options, re2: cr.re2, engine: cr.engine, startContext: cr.startContext, lineStart: cr.lineStart, nestedRepeat: cr.nestedRepeat}, nil
	}
	r, err := compileRubyNew(source, options)
	if err == nil && compiledCount.Load() < compiledMax {
		compiled.Store(key, &compiledRe{r.re2, r.engine, r.startContext, r.lineStart, r.nestedRepeat})
		compiledCount.Add(1)
	}
	return r, err
}

func compileRubySource(source, normalized, encoding string, options int) (*Regexp, error) {
	if encodedPrimary != nil && jis.IsEncoding(encoding) {
		return compileRubyJapanese(source, normalized, encoding, options)
	}
	if encoding == "ASCII-8BIT" {
		if encodedPrimary != nil {
			if engine, err := encodedPrimary(source, options|NoEncoding, encoding); err == nil {
				return primaryRegexp(source, options, engine), nil
			}
		} else if primary != nil {
			if r, err := compileRuby(source, options|NoEncoding); err == nil {
				if ee, ok := r.engine.(EncodedEngine); ok && ee.SupportsRawEncoding(encoding) {
					return r, nil
				}
			}
		}
	}
	return compileRuby(normalized, options)
}

func compileRubyJapanese(source, normalized, encoding string, options int) (*Regexp, error) {
	pattern, err := japanesePattern(source, encoding)
	if err != nil {
		return nil, err
	}
	engine, err := encodedPrimary(pattern, options, encoding)
	if err == nil {
		return primaryRegexp(source, options, engine), nil
	}
	if strings.HasPrefix(err.Error(), "invalid character property name") {
		return nil, NewRegexpError(strings.Replace(err.Error(), pattern, source, 1))
	}
	if fallback, fallbackErr := compileRubyFallback(normalized, options); fallbackErr == nil {
		return fallback, nil
	}
	return nil, err
}

func primaryRegexp(source string, options int, engine Engine) *Regexp {
	r := &Regexp{source: source, options: options, engine: engine}
	if w, ok := engine.(interface{ NestedRepeat() bool }); ok {
		r.nestedRepeat = w.NestedRepeat()
	} else if strings.Contains(source, "}+") {
		if tr, err := translate(source, options, targetFull); err == nil {
			r.nestedRepeat = tr.nestedRepeat
		}
	}
	return r
}

func compileRubyNew(source string, options int) (*Regexp, error) {
	var primaryErr error
	if p := getPrimary(); p != nil {
		eng, err := p(source, options)
		if err == nil {
			return primaryRegexp(source, options, eng), nil
		}
		// Keep the primary diagnostic if the fallbacks also reject the pattern.
		primaryErr = err
	}
	r, err := compileRubyFallback(source, options)
	if err != nil && primaryErr != nil {
		return nil, primaryErr
	}
	return r, err
}

func compileRubyFallback(source string, options int) (*Regexp, error) {
	tr, err := translate(source, options, targetRE2)
	if err == nil {
		re, cerr := goregexp.Compile(tr.pattern)
		if cerr == nil {
			r := &Regexp{source: source, options: options, re2: re, startContext: tr.startContext, lineStart: tr.lineStart, nestedRepeat: tr.nestedRepeat}
			r.engine = &re2Engine{re: re}
			return r, nil
		}
		// RE2 limits (e.g. repeat count > 1000): try the full engine
		err = &needsFullError{construct: cerr.Error()}
	}
	var nf *needsFullError
	if !errors.As(err, &nf) && !NeedsNativeSyntax(err) {
		return nil, err
	}
	fb := getFallback()
	if fb == nil && source == "(?!)" {
		// Regexp.union() with no patterns: matches nothing
		re := goregexp.MustCompile(`[^\x00-\x{10FFFF}]`)
		return &Regexp{source: source, options: options, re2: re, engine: &re2Engine{re: re}}, nil
	}
	if fb == nil {
		if nf == nil {
			return nil, err
		}
		return nil, &RegexpError{fmt.Sprintf(
			"%s: not supported by the RE2 regexp engine (load the full regexp engine, gem/regexp/full): /%s/",
			nf.construct, source)}
	}
	eng, err := fb(source, options)
	if err != nil {
		return nil, err
	}
	return &Regexp{source: source, options: options, engine: eng}, nil
}

// MustCompileRuby is compileRuby that panics on error (for Go callers and tests).
func MustCompileRuby(source string, options int) *Regexp {
	r, err := compileRuby(source, options)
	if err != nil {
		panic(err)
	}
	return r
}

func (r *Regexp) numSubexp() int { return r.engine.NumSubexp() }

// SubexpNames returns capture group names (index 0 and unnamed groups are "").
func (r *Regexp) SubexpNames() []string { return r.subexpNames() }

// FindAtBytes returns the leftmost match starting at or after byte pos.
func (r *Regexp) FindAtBytes(s string, pos int, encoding ...string) ([]int, error) {
	return r.findErr(s, pos, encoding...)
}

// FindHereBytes returns the match that begins at byte pos, or nil. Unlike
// FindAtBytes it does not search on, which for a scanner that tries one
// pattern after another would take the rest of the text each time.
func (r *Regexp) FindHereBytes(s string, pos int, encoding string) ([]int, error) {
	if pos < 0 || pos > len(s) {
		return nil, nil
	}
	input := r.regexpText(s, encoding)
	at := input.engineOffset(pos)
	eng, ok := r.searchEngine(input.text, at).(HereEngine)
	if !ok {
		m, err := r.findErr(s, pos, encoding)
		if len(m) > 0 && m[0] != pos {
			m = nil
		}
		return m, err
	}
	t0 := reStatStart()
	match, err := eng.FindHere(input.text, input.encoding, at, r.deadline().d)
	r.reStatDone(t0, "here", 0)
	return input.sourceMatch(match), err
}

// subexpNames returns the group names with encoded names decoded
func (r *Regexp) subexpNames() []string {
	r.namesOnce.Do(func() {
		names := r.engine.SubexpNames()
		r.names = make([]string, len(names))
		for i, n := range names {
			r.names[i] = decodeGroupName(n)
		}
	})
	return r.names
}

// find returns the first match at or after byte pos (absolute offsets).
func (r *Regexp) find(s string, pos int) []int {
	m, err := r.findErr(s, pos)
	if err != nil {
		return nil
	}
	return m
}

// findErr is find that reports engine errors (backtracking limits, timeouts).
func (r *Regexp) findErr(s string, pos int, encoding ...string) ([]int, error) {
	if pos < 0 || pos > len(s) {
		return nil, nil
	}
	t0 := reStatStart()
	deadline := r.deadline()
	enc := r.enc
	if len(encoding) > 0 {
		enc = encoding[0]
	}
	input := r.regexpText(s, enc)
	m, err := r.findText(input, pos, &deadline)
	r.reStatDone(t0, "find", len(s)-pos)
	return m, err
}

func (r *Regexp) findText(input regexpText, pos int, deadline *matchDeadline) ([]int, error) {
	at := input.engineOffset(pos)
	match, err := r.findWithText(r.searchEngine(input.text, at), input, at, deadline)
	return input.sourceMatch(match), err
}

// matches checks for a match without collecting offsets if the engine
// supports a boolean search.
func (r *Regexp) matches(s string, pos int, enc string) (bool, error) {
	if pos < 0 || pos > len(s) {
		return false, nil
	}
	t0 := reStatStart()
	ok, err := r.matchesText(r.regexpText(s, enc), pos)
	r.reStatDone(t0, "match?", len(s)-pos)
	return ok, err
}

func (r *Regexp) matchesText(input regexpText, pos int) (bool, error) {
	dl := r.deadline()
	at := input.engineOffset(pos)
	eng := r.searchEngine(input.text, at)
	if dl.d > 0 {
		if te, ok := eng.(TimeoutEngine); ok {
			return te.MatchAtTimeout(input.text, input.encoding, at, dl.d)
		}
	}
	deadline := dl.abs()
	if input.encoding != "" {
		if matcher, ok := eng.(interface {
			MatchAtEncodedDeadline(string, string, int, time.Time) (bool, error)
		}); ok {
			return matcher.MatchAtEncodedDeadline(input.text, input.encoding, at, deadline)
		}
	}
	if matcher, ok := eng.(interface {
		MatchAtDeadline(string, int, time.Time) (bool, error)
	}); ok {
		return matcher.MatchAtDeadline(input.text, at, deadline)
	}
	if re2, ok := eng.(*re2Engine); ok {
		if deadline.IsZero() {
			return re2.re.MatchString(input.text[at:]), nil
		}
		return re2.matchesAtDeadline(input.text[at:], deadline)
	}
	match, err := r.findWith(eng, input.text, at, deadline)
	return match != nil, err
}

// matchDeadline is Regexp.timeout for one operation. It holds the budget
// and reads the clock only for an engine that is not a TimeoutEngine; a
// TimeoutEngine gets the budget per search, as Onigmo times each search.
type matchDeadline struct {
	d  time.Duration
	at time.Time
}

func (r *Regexp) deadline() matchDeadline {
	d := r.timeout
	if d == 0 {
		d = MatchTimeout()
	}
	return matchDeadline{d: max(d, 0)}
}

// abs is the deadline as a clock time, fixed at its first use, or zero when
// there is no timeout.
func (m *matchDeadline) abs() time.Time {
	if m.d > 0 && m.at.IsZero() {
		m.at = time.Now().Add(m.d)
	}
	return m.at
}

func (r *Regexp) findWithText(eng Engine, input regexpText, pos int, dl *matchDeadline) ([]int, error) {
	if dl.d > 0 {
		if te, ok := eng.(TimeoutEngine); ok {
			return te.FindAtTimeout(input.text, input.encoding, pos, dl.d)
		}
	}
	deadline := dl.abs()
	if input.encoding != "" {
		if matcher, ok := eng.(interface {
			FindAtEncodedDeadline(string, string, int, time.Time) ([]int, error)
		}); ok {
			return matcher.FindAtEncodedDeadline(input.text, input.encoding, pos, deadline)
		}
	}
	return r.findWith(eng, input.text, pos, deadline)
}

func (r *Regexp) findWith(eng Engine, s string, pos int, deadline time.Time) ([]int, error) {
	if deadline.IsZero() {
		return eng.FindAt(s, pos)
	}
	if time.Until(deadline) <= 0 {
		return nil, ErrMatchTimeout
	}
	if timed, ok := eng.(TimedEngine); ok {
		return timed.FindAtDeadline(s, pos, deadline)
	}
	match, err := eng.FindAt(s, pos)
	if time.Until(deadline) <= 0 {
		return nil, ErrMatchTimeout
	}
	return match, err
}

func (r *Regexp) searchEngine(s string, pos int) Engine {
	// RE2 also treats the end after a final newline as a line start.
	if r.re2 != nil && (pos > 0 && r.startContext || r.lineStart && strings.HasSuffix(s, "\n")) {
		if eng := r.contextEngine(); eng != nil {
			return eng
		}
	}
	return r.engine
}

func (r *Regexp) contextEngine() Engine {
	r.ctxOnce.Do(func() {
		if fb := getFallback(); fb != nil {
			source, opts := r.source, r.options
			if r.pattern != "" {
				source = r.pattern
			}
			if r.enc != "" {
				opts &^= NoEncoding
			}
			if eng, err := fb(source, opts); err == nil {
				r.ctxEngine = eng
			}
		}
	})
	return r.ctxEngine
}

// findAll returns successive matches with Ruby's scan/gsub semantics: after
// an empty match the search moves on one character; an empty match right
// after a non-empty match is allowed.
func (r *Regexp) findAll(s string, encoding ...string) ([][]int, error) {
	deadline := r.deadline()
	enc := r.enc
	if len(encoding) > 0 {
		enc = encoding[0]
	}
	input := r.regexpText(s, enc)
	s = input.text
	eng := r.searchEngine(s, 0)
	if e, ok := eng.(*re2Engine); ok && deadline.d == 0 {
		all := e.findAllRuby(s)
		if input.source != nil {
			for _, match := range all {
				input.sourceMatch(match)
			}
		}
		return all, nil
	}
	var out [][]int
	pos := 0
	for pos <= len(s) {
		m, err := r.findWithText(r.searchEngine(s, pos), input, pos, &deadline)
		if err != nil {
			return out, err
		}
		if m == nil {
			break
		}
		start, end := m[0], m[1]
		out = append(out, input.sourceMatch(m))
		if end > start {
			pos = end
			continue
		}
		if end >= len(s) {
			break
		}
		_, w := utf8.DecodeRuneInString(s[end:])
		pos = end + w
	}
	return out, nil
}

// re2Engine is the Go regexp (RE2) engine.
type re2Engine struct{ re *goregexp.Regexp }

func (e *re2Engine) NumSubexp() int        { return e.re.NumSubexp() }
func (e *re2Engine) SubexpNames() []string { return e.re.SubexpNames() }

// FindAt searches s[pos:]. RE2 has no start offset, so assertions looking
// before pos see a string start there; Regexp.find routes such patterns to
// the fallback engine when one is registered.
func (e *re2Engine) FindAt(s string, pos int) ([]int, error) {
	return offsetMatch(e.re.FindStringSubmatchIndex(s[pos:]), pos), nil
}

type deadlineReader struct {
	strings.Reader
	deadline time.Time
	reads    uint
}

func (r *deadlineReader) ReadRune() (rune, int, error) {
	if r.reads&255 == 0 && time.Until(r.deadline) <= 0 {
		return 0, 0, io.EOF
	}
	r.reads++
	return r.Reader.ReadRune()
}

func (e *re2Engine) FindAtDeadline(s string, pos int, deadline time.Time) ([]int, error) {
	reader := &deadlineReader{deadline: deadline}
	reader.Reset(s[pos:])
	match := e.re.FindReaderSubmatchIndex(reader)
	if time.Until(deadline) <= 0 {
		return nil, ErrMatchTimeout
	}
	return offsetMatch(match, pos), nil
}

func (e *re2Engine) matchesAtDeadline(s string, deadline time.Time) (bool, error) {
	if time.Until(deadline) <= 0 {
		return false, ErrMatchTimeout
	}
	reader := &deadlineReader{deadline: deadline}
	reader.Reset(s)
	matched := e.re.MatchReader(reader)
	if time.Until(deadline) <= 0 {
		return false, ErrMatchTimeout
	}
	return matched, nil
}

func offsetMatch(m []int, pos int) []int {
	if m == nil {
		return nil
	}
	if pos > 0 {
		for i := range m {
			if m[i] >= 0 {
				m[i] += pos
			}
		}
	}
	return m
}

// findAllRuby uses Go's context-correct FindAll and adds the empty matches
// Go skips but Ruby keeps: Go drops an empty match that directly follows a
// non-empty one, Ruby does not ("abc".scan(/b*/) => ["", "b", "", ""]).
func (e *re2Engine) findAllRuby(s string) [][]int {
	all := e.re.FindAllStringSubmatchIndex(s, -1)
	if len(all) == 0 {
		return all
	}
	out := make([][]int, 0, len(all))
	for i, m := range all {
		out = append(out, m)
		if m[1] == m[0] {
			continue
		}
		end := m[1]
		if i+1 < len(all) && all[i+1][0] == end {
			continue
		}
		// would the pattern match empty exactly at end?
		if em := e.re.FindStringSubmatchIndex(s[end:]); em != nil && em[0] == 0 && em[1] == 0 {
			for j := range em {
				if em[j] >= 0 {
					em[j] += end
				}
			}
			out = append(out, em)
		}
	}
	return out
}

var quoteMetaNeedsEscape = [256]bool{
	'[': true, ']': true, '{': true, '}': true, '(': true, ')': true,
	'|': true, '-': true, '*': true, '.': true, '\\': true, '?': true,
	'+': true, '^': true, '$': true, '#': true, ' ': true,
	'\t': true, '\n': true, '\r': true, '\f': true, '\v': true,
}

// QuoteMeta escapes s with Ruby Regexp.escape rules.
func QuoteMeta(s string) string {
	// Fast scan: return s unchanged when no byte needs escaping.
	first := -1
	for i := 0; i < len(s); i++ {
		if quoteMetaNeedsEscape[s[i]] {
			first = i
			break
		}
	}
	if first < 0 {
		return s
	}
	b := make([]byte, 0, len(s)+8)
	b = append(b, s[:first]...)
	for i := first; i < len(s); i++ {
		c := s[i]
		if !quoteMetaNeedsEscape[c] {
			b = append(b, c)
			continue
		}
		switch c {
		case '\t':
			b = append(b, '\\', 't')
		case '\n':
			b = append(b, '\\', 'n')
		case '\r':
			b = append(b, '\\', 'r')
		case '\f':
			b = append(b, '\\', 'f')
		case '\v':
			b = append(b, '\\', 'v')
		default:
			b = append(b, '\\', c)
		}
	}
	return string(b)
}

// rstrRO returns a zero-copy view of a Ruby String's bytes. Callers must not
// retain the returned string past the current Ruby-to-Go call.
func rstrRO(v rt.MrbValue) string {
	ptr, n := rt.RStringMem(v.Value())
	if n == 0 || ptr == nil {
		return ""
	}
	return unsafe.String(ptr, n)
}

// rstr returns the bytes of a Ruby String; unlike the C-string accessors it
// accepts strings containing NUL bytes. Frozen strings are returned zero-copy.
func rstr(v rt.MrbValue) string {
	val := v.Value()
	if s, ok := rt.StrSnapshot(val); ok {
		return s // the pure runtime: shared until either side changes
	}
	if val.Type() == rt.MrbTTString && rt.IsFrozen(val) {
		return rstrRO(v)
	}
	return val.String()
}

// SourceOptions returns the Ruby source and options of the Go value behind a
// Ruby Regexp (mrb.Data(regexpValue)); ok is false for other values.
func SourceOptions(data interface{}) (source string, options int, ok bool) {
	r, ok := data.(*Regexp)
	if !ok || r == nil {
		return "", 0, false
	}
	return r.source, r.options, true
}
