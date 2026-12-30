//go:build !oruby_pure

package oruby

/*
#cgo CFLAGS: -I${SRCDIR}/mruby/build/prism/include -I${SRCDIR}/mruby/mrbgems/mruby-compiler/vendor/prism/include -I${SRCDIR}/mruby/mrbgems/mruby-compiler/include
#include <stdlib.h>
#include <mruby/compile.h>
#include "go-prism.h"
void oruby_compiler_literal_options(int);
*/
import "C"

import (
	"bytes"
	"errors"
	"hash/fnv"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"
)

// Source rewriting for Ruby constructs mruby's code generator rejects. The
// source is parsed with Prism (the parser inside libmruby, go-prism.c); each
// rejected node is replaced, by its exact byte span, with equivalent code that
// mruby compiles, usually a call to a Kernel helper defined in mruby.go:
//
//   - alias/undef with dynamic symbols  -> Kernel.__oruby_alias__/__oruby_undef__
//   - rescue => a&.b, for a&.b in c      -> plain targets plus an assignment
//   - BEGIN { ... }                      -> begin ... end
//   - flip-flops                         -> Kernel.__oruby_ff__ with lazy operands
//   - A::B ||= v, A::B &&= v, A::B op= v -> Kernel.__oruby_cpath_*__
//   - alias $new $old                    -> references to $new compile as $old
//   - integer literals over 255 digits   -> Integer("...")
//   - END { ... }                        -> Kernel.__oruby_end__(site) { ... }
//   - frozen string literals             -> "...".-@ (frozen_string_literal)
//   - __ENCODING__ in non-UTF-8 source   -> ::Encoding.find("<source encoding>")
//   - **obj in a call or Hash literal    -> **::Kernel.__oruby_kwsplat((obj)) (#to_hash)
//   - [a, k: v]                          -> [a, {k: v}] (mruby drops the brace-less Hash)
//
// Rewrites never add or remove newlines, so line numbers stay as in the source.

var (
	prismMu     sync.Mutex
	ffCounter   uint64
	gvarAliasMu sync.RWMutex
	// alias $new $old, process wide: "$new" -> "$old". Seeded with the
	// English library's names: a file is compiled before its own
	// require "English" runs, so those aliases must be known up front
	gvarAliases = map[string]string{
		"$ERROR_INFO": "$!", "$ERROR_POSITION": "$@", "$FS": "$;", "$FIELD_SEPARATOR": "$;",
		"$OFS": "$,", "$OUTPUT_FIELD_SEPARATOR": "$,", "$RS": "$/", "$INPUT_RECORD_SEPARATOR": "$/",
		"$ORS": "$\\", "$OUTPUT_RECORD_SEPARATOR": "$\\", "$NR": "$.", "$INPUT_LINE_NUMBER": "$.",
		"$LAST_READ_LINE": "$_", "$DEFAULT_OUTPUT": "$>", "$DEFAULT_INPUT": "$<", "$PID": "$$",
		"$PROCESS_ID": "$$", "$CHILD_STATUS": "$?", "$LAST_MATCH_INFO": "$~", "$ARGV": "$*",
		"$MATCH": "$&", "$PREMATCH": "$`", "$POSTMATCH": "$'", "$LAST_PAREN_MATCH": "$+",
		// MRI's built-in aliases ($-0, $-F, $-v, $-w, $PROGRAM_NAME and $> are
		// virtual globals sharing their variable's value, go-mrb.c)
		"$-d": "$DEBUG",
	}
)

type prismRec struct {
	kind, flags int
	s, e        [C.ORB_SPANS]int
	msg         string // ORB_PARSE_WARN's text
}

// PreprocessOptions are per-source settings for the rewriter
type PreprocessOptions struct {
	// Filename is the source file path or identifier, used to namespace
	// per-site runtime cache IDs across separately precompiled (.mrb) files.
	Filename string
	// SourceEncoding is the encoding of source without a magic comment
	// (the main script under -K); empty means UTF-8
	SourceEncoding string
	// NoRegexpLiterals skips the per-site cache for ordinary literals in
	// eval'd code. Interpolated /o literals are still cached.
	NoRegexpLiterals bool
	// NoFrozenLiterals skips per-literal `.-@` rewrites (used as a fallback
	// when huge generated table files overflow mruby's 16-bit jump offset).
	NoFrozenLiterals bool
	// pureEval keeps the sidecar's startup warnings outside a wrapped first
	// statement without requesting cgo's anonymous-forwarding rewrites.
	pureEval bool
}

var regexpRangeValidator func(string, bool) error

// RegisterRegexpRangeValidator installs the regexp gem's static character
// class range check. The gem registers it during package initialization.
func RegisterRegexpRangeValidator(validate func(string, bool) error) {
	regexpRangeValidator = validate
}

func checkRegexpRanges(src []byte) bool {
	return regexpRangeValidator != nil && bytes.Contains(src, []byte("[:"))
}

// frozenStringDefault is --enable/--disable-frozen-string-literal: -1 unset
var frozenStringDefault int32 = -1
var debugFrozenStringLiterals atomic.Bool
var frozenStringSite atomic.Uint64

// SetDebugFrozenStringLiterals preserves each literal's construction site
// for FrozenError diagnostics in source compiled afterwards.
func SetDebugFrozenStringLiterals(debug bool) {
	debugFrozenStringLiterals.Store(debug)
	updateCompilerLiteralOptions()
}

// SetFrozenStringLiteral sets the frozen_string_literal default for all
// source compiled afterwards, as MRI's --enable-frozen-string-literal does
func SetFrozenStringLiteral(frozen bool) {
	if frozen {
		atomic.StoreInt32(&frozenStringDefault, 1)
	} else {
		atomic.StoreInt32(&frozenStringDefault, 0)
	}
	updateCompilerLiteralOptions()
}

// PreprocessCacheSalt encodes preprocessor options that affect generated
// bytecode, for use in disk bytecode cache keys.
func PreprocessCacheSalt() string {
	d := "0"
	if debugFrozenStringLiterals.Load() {
		d = "1"
	}
	return strconv.Itoa(int(atomic.LoadInt32(&frozenStringDefault))) + ":" + d
}

func updateCompilerLiteralOptions() {
	var options C.int
	if atomic.LoadInt32(&frozenStringDefault) >= 0 {
		options |= 1
	}
	if debugFrozenStringLiterals.Load() {
		options |= 2
	}
	C.oruby_compiler_literal_options(options)
}

func decodePrismRecs(p *C.orb_rec, n C.int, msgs *C.char) []prismRec {
	if p == nil || n <= 0 {
		return nil
	}
	raw := unsafe.Slice(p, int(n))
	recs := make([]prismRec, len(raw))
	mp := msgs
	for i, r := range raw {
		recs[i].kind, recs[i].flags = int(r.kind), int(r.flags)
		for j := 0; j < C.ORB_SPANS; j++ {
			recs[i].s[j], recs[i].e[j] = int(r.s[j]), int(r.e[j])
		}
		if recs[i].kind == C.ORB_PARSE_WARN && mp != nil {
			recs[i].msg = C.GoString(mp)
			mp = (*C.char)(unsafe.Add(unsafe.Pointer(mp), len(recs[i].msg)+1))
		}
	}
	return recs
}

func fillScanOpts(so *C.orb_scan_opts, src []byte, opts *PreprocessOptions) {
	so.frozen = C.int(atomic.LoadInt32(&frozenStringDefault))
	if opts != nil && opts.NoRegexpLiterals {
		so.no_regexp_literals = 1
	}
	if checkRegexpRanges(src) {
		so.check_regexp_ranges = 1
	}
}

func prismScan(mrb *MrbState, src []byte, opts *PreprocessOptions) ([]prismRec, string, bool) {
	if len(src) == 0 {
		return nil, "", true
	}
	prismMu.Lock()
	defer prismMu.Unlock()
	var n, errs C.int
	var so C.orb_scan_opts
	fillScanOpts(&so, src, opts)
	if opts != nil && opts.SourceEncoding != "" {
		cs := C.CString(opts.SourceEncoding)
		defer C.free(unsafe.Pointer(cs))
		so.encoding = cs
	}
	var mrbPtr *C.mrb_state
	if mrb != nil {
		mrbPtr = mrb.p
	}
	var encName [64]C.char
	var msgs *C.char
	p := C._oruby_prism_scan(mrbPtr, (*C.char)(unsafe.Pointer(&src[0])), C.size_t(len(src)), &so, &n, &errs, &encName[0], C.size_t(len(encName)), &msgs)
	enc := C.GoString(&encName[0])
	if msgs != nil {
		defer C.free(unsafe.Pointer(msgs))
	}
	if p == nil {
		return nil, enc, errs == 0
	}
	defer C.free(unsafe.Pointer(p))
	return decodePrismRecs(p, n, msgs), enc, errs == 0
}

func parseNstringBytes(mrb *MrbState, buf []byte, cxtPtr *C.struct_mrb_ccontext) (MrbParserState, error) {
	var p *C.struct_mrb_parser_state
	if len(buf) == 0 {
		cs := C.CString("")
		defer C.free(unsafe.Pointer(cs))
		p = C.mrb_parse_nstring(mrb.p, cs, 0, cxtPtr)
	} else {
		p = C.mrb_parse_nstring(mrb.p, (*C.char)(unsafe.Pointer(&buf[0])), C.size_t(len(buf)), cxtPtr)
		runtime.KeepAlive(buf)
	}
	if p == nil {
		return MrbParserState{nil}, errors.New("create parser state error")
	}
	return MrbParserState{p}, nil
}

// parseStringHooked parses Ruby source bytes in a single Prism pass via
// mrc_load_string_cxt_hook when no rewrites are needed, falling back to
// rewriting + re-parsing only when the AST hook detects rewrite sites.
func parseStringHooked(mrb *MrbState, src []byte, cxt *MrbCcontext, opts *PreprocessOptions) (MrbParserState, error) {
	var cxtPtr *C.struct_mrb_ccontext
	if cxt != nil {
		cxtPtr = cxt.p
	}
	if len(src) == 0 || !mayNeedRewrite(src, opts) {
		return parseNstringBytes(mrb, src, cxtPtr)
	}
	// the single pass parses without options, so --enable-frozen-string-literal
	// takes the scan that has them too
	if opts != nil && (opts.NoRegexpLiterals || opts.SourceEncoding != "") || atomic.LoadInt32(&frozenStringDefault) == 1 {
		buf, err := preprocessRuby(mrb, src, opts)
		if err != nil {
			return MrbParserState{nil}, err
		}
		return parseNstringBytes(mrb, buf, cxtPtr)
	}
	var so C.orb_scan_opts
	fillScanOpts(&so, src, opts)
	var outParser *C.struct_mrb_parser_state
	var aborted, n C.int
	var p *C.orb_rec
	var encName [64]C.char
	var msgs *C.char
	C._oruby_parse_nstring_scan(mrb.p, (*C.char)(unsafe.Pointer(&src[0])), C.size_t(len(src)), cxtPtr, &so, &outParser, &aborted, &p, &n, &encName[0], C.size_t(len(encName)), &msgs)
	runtime.KeepAlive(src)
	if aborted == 0 {
		if p != nil {
			C.free(unsafe.Pointer(p))
		}
		if msgs != nil {
			C.free(unsafe.Pointer(msgs))
		}
		if outParser == nil {
			return MrbParserState{nil}, errors.New("create parser state error")
		}
		return MrbParserState{outParser}, nil
	}
	recs := decodePrismRecs(p, n, msgs)
	enc := C.GoString(&encName[0])
	if p != nil {
		C.free(unsafe.Pointer(p))
	}
	if msgs != nil {
		C.free(unsafe.Pointer(msgs))
	}
	buf, err := finishPreprocess(mrb, src, opts, recs, enc, true)
	if err != nil {
		return MrbParserState{nil}, err
	}
	return parseNstringBytes(mrb, buf, cxtPtr)
}

func prismHookStats() (calls, aborts uint64) {
	var c, a C.uint64_t
	C._oruby_prism_hook_stats(&c, &a)
	return uint64(c), uint64(a)
}

// DataOffset is where the data after a script's __END__ line starts (what
// DATA reads), or -1 when the script has none (Prism's data_loc)
func DataOffset(src []byte) int {
	if len(src) == 0 || !bytes.Contains(src, []byte("__END__")) {
		return -1
	}
	return int(C._oruby_prism_data_offset((*C.char)(unsafe.Pointer(&src[0])), C.size_t(len(src))))
}

// hiddenParam is a fresh hidden local for a nested block parameter
// (ORB_BLOCK_PARAMS); Proc#parameters names none (go-mrb.c param_pair)
func hiddenParam() string {
	return "__oruby_bp" + strconv.FormatUint(atomic.AddUint64(&masgnSiteCounter, 1), 10)
}

// destructureParam appends the statements that destructure the nested
// parameter inner (the text inside its parentheses) from local from, as MRI
// does: by #to_ary at each level, a deeper (x, y) through its own hidden local
func destructureParam(out []string, inner, from string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(inner[start:i]))
				start = i + 1
			}
		}
	}
	parts = append(parts, strings.TrimSpace(inner[start:]))
	var lhs []string
	var deeper [][2]string
	splat := false
	for _, p := range parts {
		switch {
		case p == "":
			lhs = append(lhs, "") // (a, ): the trailing comma
		case strings.HasPrefix(p, "("):
			tmp := hiddenParam()
			deeper = append(deeper, [2]string{strings.TrimSuffix(strings.TrimPrefix(p, "("), ")"), tmp})
			lhs = append(lhs, tmp)
		default:
			splat = splat || strings.HasPrefix(p, "*")
			lhs = append(lhs, p)
		}
	}
	if len(lhs) == 1 && !splat {
		lhs = append(lhs, "") // (a): a one-target multiple assignment
	}
	out = append(out, strings.Join(lhs, ", ")+" = ::Kernel.__oruby_ary_of("+from+");")
	for _, d := range deeper {
		out = destructureParam(out, d[0], d[1])
	}
	return out
}

// rubySingleQuoted is s as a Ruby single-quoted literal
func rubySingleQuoted(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}

// hasBareIt: `it` as a word (a block's implicit parameter, ORB_IT_BLOCK)
func hasBareIt(src []byte) bool {
	return hasWord(src, "it")
}

func isIdentByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func hasWord(src []byte, word string) bool {
	w := len(word)
	if w == 0 || len(src) < w {
		return false
	}
	for off := 0; off <= len(src)-w; {
		i := bytes.Index(src[off:], []byte(word))
		if i < 0 {
			return false
		}
		idx := off + i
		if (idx == 0 || !isIdentByte(src[idx-1])) && (idx+w == len(src) || !isIdentByte(src[idx+w])) {
			return true
		}
		off = idx + 1
	}
	return false
}

func hasTwoSlashes(src []byte) bool {
	i := bytes.IndexByte(src, '/')
	return i >= 0 && bytes.IndexByte(src[i+1:], '/') >= 0
}

func hasBlockParamPipe(src []byte) bool {
	singles := 0
	for i := 0; i < len(src); i++ {
		if src[i] != '|' {
			continue
		}
		if i+1 < len(src) && src[i+1] == '|' {
			i++
			continue
		}
		singles++
		if singles >= 2 {
			return true
		}
	}
	return false
}

// hasCaseIn: an `in` clause of a case/in (ORB_CASE_IN) starts a line, or
// follows a `;`
func hasCaseIn(src []byte) bool {
	for i := 0; i+2 < len(src); i++ {
		if src[i] != 'i' || src[i+1] != 'n' || (src[i+2] != ' ' && src[i+2] != '\t' && src[i+2] != '\n') {
			continue
		}
		j := i - 1
		for j >= 0 && (src[j] == ' ' || src[j] == '\t') {
			j--
		}
		if j < 0 || src[j] == '\n' || src[j] == ';' {
			return true
		}
	}
	return false
}

// mayNeedRewrite is a cheap filter before parsing: every rewrite site
// contains one of these
func mayNeedRewrite(src []byte, opts *PreprocessOptions) bool {
	if atomic.LoadInt32(&frozenStringDefault) == 1 || opts != nil && opts.SourceEncoding != "" {
		return true
	}
	if hasMultiAssign(src) || hasRegexpEncFlag(src) || hasCaseIn(src) {
		return true
	}
	// eval'd code may forward anonymous parameters (ORB_ANON_ARG), or
	// yield in a class body (ORB_INVALID_YIELD)
	if opts != nil && opts.NoRegexpLiterals && (bytes.IndexByte(src, '*') >= 0 || bytes.IndexByte(src, '&') >= 0 ||
		hasWord(src, "yield")) {
		return true
	}
	// a regexp literal (ORB_REGEXP_LITERAL)
	if ((opts == nil || !opts.NoRegexpLiterals) || checkRegexpRanges(src) || bytes.IndexByte(src, 'o') >= 0 || bytes.IndexByte(src, '#') >= 0) &&
		(hasTwoSlashes(src) || bytes.Contains(src, []byte("%r"))) {
		return true
	}
	// "=>" and ": ": a hash literal, whose duplicated keys MRI warns about (ORB_PARSE_WARN)
	if hasArrayKwHash(src) || hasBareIt(src) || hasBlockParamPipe(src) ||
		bytes.Contains(src, []byte("=>")) || bytes.Contains(src, []byte(": ")) {
		return true
	}
	for _, k := range []string{"alias", "undef", "BEGIN", "END", "super", "lambda", "using", "when", "freeze"} {
		if hasWord(src, k) {
			return true
		}
	}
	// "->": lambda parameters (ORB_BLOCK_PARAMS)
	// "defined?": parse warnings (ORB_PARSE_WARN)
	// ":\"", "%I": interpolated symbols (ORB_DSYM)
	// "`", "%x": ORB_XSTRING_FROZEN
	for _, k := range []string{"->", "**", "&.", "..", "||=", "&&=", "::", "`", "%x",
		"__ENCODING__", "frozen_string_literal", "coding", "defined?", ":\"", "%I"} {
		if bytes.Contains(src, []byte(k)) {
			return true
		}
	}
	if i := bytes.IndexByte(src, '$'); i >= 0 && i+1 < len(src) && (hasAliasedGvar(src) || hasReadonlyGvar(src)) {
		return true
	}
	digits := 0
	numberedReference := false
	for _, c := range src {
		if c >= '0' && c <= '9' || c == '_' {
			digits++
			if digits > 255 || numberedReference && digits == 10 {
				return true
			}
		} else {
			digits = 0
			numberedReference = c == '$'
		}
	}
	return false
}

type edit struct {
	start, end int
	build      func(r *rewriter) string
	seq        int  // order added
	closer     bool // inserted after a span (addAfter, addWrap)
	from       int  // a closer's span start
	wrap       bool // a closer of addWrap (its opener at from)
}

type rewriter struct {
	src   []byte
	edits []edit
}

func (r *rewriter) text(s, e int) string {
	if s < 0 {
		return ""
	}
	return string(r.src[s:e])
}

// render returns src[s:e] with the edits inside it applied, outermost first
func (r *rewriter) render(s, e int) string {
	if s < 0 {
		return ""
	}
	var b strings.Builder
	pos := s
	for i := 0; i < len(r.edits); i++ {
		ed := r.edits[i]
		if ed.start < pos || ed.end > e || ed.start > e {
			continue
		}
		b.Write(r.src[pos:ed.start])
		b.WriteString(ed.build(r))
		pos = ed.end
		// skip edits nested in this one: the builder rendered them
		for i+1 < len(r.edits) && r.edits[i+1].start < ed.end {
			i++
		}
	}
	b.Write(r.src[pos:e])
	return b.String()
}

func symArg(s string) string {
	if strings.HasPrefix(s, ":") {
		return s
	}
	return ":" + s
}

// hasAliasedGvar reports whether src mentions an aliased global variable
func hasAliasedGvar(src []byte) bool {
	gvarAliasMu.RLock()
	defer gvarAliasMu.RUnlock()
	for i := 0; i < len(src); i++ {
		if src[i] != '$' {
			continue
		}
		j := i + 1
		if j+1 < len(src) && src[j] == '-' {
			j += 2
		}
		for j < len(src) && (src[j] == '_' || src[j] >= 'a' && src[j] <= 'z' || src[j] >= 'A' && src[j] <= 'Z' || src[j] >= '0' && src[j] <= '9') {
			j++
		}
		if _, ok := gvarAliases[string(src[i:j])]; ok && j > i+1 {
			return true
		}
	}
	return false
}

// readonlyGvars cannot be assigned from Ruby code
var readonlyGvars = map[string]bool{
	"$!": true, "$:": true, "$\"": true, "$<": true, "$FILENAME": true, "$?": true,
	"$-a": true, "$-l": true, "$-p": true, "$$": true, "$LOAD_PATH": true, "$LOADED_FEATURES": true, "$-I": true,
	"$*": true,
}

// hasMultiAssign: a line with a comma before a lone "=" may be a, b = v
// hasRegexpEncFlag: an interpolation and what may close a regexp with an
// encoding flag (/n, }u, ...)
func hasRegexpEncFlag(src []byte) bool {
	if !bytes.Contains(src, []byte("#")) {
		return false
	}
	for i := 1; i < len(src); i++ {
		if strings.IndexByte("/})]>!|", src[i-1]) < 0 {
			continue
		}
		j, enc := i, false
		for j < len(src) && strings.IndexByte("mixounse", src[j]) >= 0 {
			enc = enc || strings.IndexByte("nues", src[j]) >= 0
			j++
		}
		if enc && (j == len(src) || !(src[j] >= 'a' && src[j] <= 'z' || src[j] >= 'A' && src[j] <= 'Z' || src[j] >= '0' && src[j] <= '9' || src[j] == '_')) {
			return true
		}
	}
	return false
}

func hasMultiAssign(src []byte) bool {
	complexTarget := bytes.IndexAny(src, ".[") >= 0 || bytes.Contains(src, []byte("::"))
	for _, line := range bytes.Split(src, []byte("\n")) {
		c := bytes.IndexByte(line, ',')
		if c < 0 {
			continue
		}
		rest := line[c:]
		for i := 0; i < len(rest); i++ {
			if rest[i] == '=' && (i+1 >= len(rest) || rest[i+1] != '=' && rest[i+1] != '>' && rest[i+1] != '~') &&
				(i == 0 || bytes.IndexByte([]byte("=!<>+-*/%&|^"), rest[i-1]) < 0) {
				if complexTarget {
					return true
				}
				// a, b = x, y or a, b = [..] needs no conversion: only a
				// single value that is not an Array literal does
				rhs := bytes.TrimSpace(rest[i+1:])
				if end := bytes.IndexAny(rhs, ";)"); end >= 0 {
					rhs = rhs[:end]
				}
				if len(rhs) > 0 && rhs[0] != '[' && rhs[0] != '*' && bytes.IndexByte(rhs, ',') < 0 {
					return true
				}
			}
		}
	}
	return false
}

// masgnPost: the assignments that follow a multiple assignment whose
// targets mruby cannot assign itself (constant paths, nested targets that
// need #to_ary); the expression is still the assignment's value
type masgnPost struct {
	posts []func(*rewriter) string
}

func (w *masgnPost) closer(v string) func(*rewriter) string {
	return func(r *rewriter) string {
		parts := make([]string, len(w.posts))
		for i, p := range w.posts {
			parts[i] = p(r)
		}
		return "); " + strings.Join(parts, "; ") + "; " + v + ")"
	}
}

// hasArrayKwHash: a line where a "[" is followed, before its "]", by a
// "=>" or a "label: " (ORB_ARRAY_KWHASH, [a, k: v])
func hasArrayKwHash(src []byte) bool {
	for len(src) > 0 {
		line := src
		if i := bytes.IndexByte(src, '\n'); i >= 0 {
			line, src = src[:i], src[i+1:]
		} else {
			src = nil
		}
		open := bytes.IndexByte(line, '[')
		if open < 0 {
			continue
		}
		rest := line[open+1:]
		if c := bytes.IndexByte(rest, ']'); c >= 0 {
			rest = rest[:c]
		}
		if bytes.Contains(rest, []byte("=>")) {
			return true
		}
		for i := 1; i+1 < len(rest); i++ {
			if rest[i] == ':' && rest[i+1] == ' ' && rest[i-1] != ':' && rest[i-1] != ' ' {
				return true
			}
		}
	}
	return false
}

// rubyStrEscape escapes s for a double-quoted Ruby string
func rubyStrEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, `#`, `\#`).Replace(s)
}

// hasReadonlyGvar reports whether src mentions a read-only global variable
func hasReadonlyGvar(src []byte) bool {
	for i := bytes.IndexByte(src, '$'); i >= 0 && i < len(src); {
		for name := range readonlyGvars {
			if bytes.HasPrefix(src[i:], []byte(name)) {
				return true
			}
		}
		j := bytes.IndexByte(src[i+1:], '$')
		if j < 0 {
			break
		}
		i += j + 1
	}
	return false
}

// readOnlyGvar reports match-derived globals ($& $` $' $+ $1...)
func readOnlyGvar(name string) bool {
	switch name {
	case "$&", "$`", "$'", "$+":
		return true
	}
	return len(name) > 1 && name[1] >= '1' && name[1] <= '9'
}

// gvarAliasAdded: the aliases recorded beyond gvarAliases' seed, and
// gvarAliasSalt their sorted text (both under gvarAliasMu)
var (
	gvarAliasAdded = map[string]string{}
	gvarAliasSalt  string
)

// recordGvarAlias makes later sources compile references to nw as old (a
// resolved name): when a source with alias $nw $old is compiled, and when
// its code runs (Kernel.__oruby_alias_gvar__), so that one loaded as
// bytecode records it too
func recordGvarAlias(nw, old string) {
	gvarAliasMu.Lock()
	defer gvarAliasMu.Unlock()
	if cur, ok := gvarAliases[nw]; ok && cur == old {
		return
	}
	gvarAliases[nw] = old
	gvarAliasAdded[nw] = old
	keys := make([]string, 0, len(gvarAliasAdded))
	for k := range gvarAliasAdded {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k + "=" + gvarAliasAdded[k] + ";")
	}
	gvarAliasSalt = b.String()
}

// GvarAliasSalt is the global variable aliases recorded so far beyond the
// built-in ones (English's), "" for none: how a source compiles depends on
// them, so a bytecode cache key includes it
func GvarAliasSalt() string {
	gvarAliasMu.RLock()
	defer gvarAliasMu.RUnlock()
	return gvarAliasSalt
}

func resolveGvar(name string) string {
	gvarAliasMu.RLock()
	defer gvarAliasMu.RUnlock()
	for i := 0; i < 8; i++ {
		t, ok := gvarAliases[name]
		if !ok {
			break
		}
		name = t
	}
	return name
}

// PreprocessRubyBytes rewrites the constructs mruby can't compile; source
// that has none, or that doesn't parse, is returned unchanged.
func PreprocessRubyBytes(src []byte) []byte {
	return PreprocessRubyWith(src, nil)
}

var endSiteCounter, masgnSiteCounter, regexpSiteCounter uint64

// sitePrefix computes a deterministic non-zero 38-bit prefix (placed in bits
// 24..61 of a 62-bit positive integer) from the file identity and source
// bytes, so files precompiled to .mrb in separate orubyc invocations never
// collide on runtime site-ID caches.
func sitePrefix(src []byte, opts *PreprocessOptions) uint64 {
	h := fnv.New64a()
	if opts != nil && opts.Filename != "" {
		_, _ = h.Write([]byte(opts.Filename))
		_, _ = h.Write([]byte{0})
	}
	_, _ = h.Write(src)
	sum := h.Sum64()
	prefix := (sum ^ (sum >> 38)) & ((1 << 38) - 1)
	if prefix == 0 {
		prefix = 1
	}
	return prefix << 24
}

func nextSiteID(prefix uint64, counter *uint64) uint64 {
	seq := atomic.AddUint64(counter, 1) & ((1 << 24) - 1)
	return prefix | seq
}

// PreprocessRubyWith is PreprocessRubyBytes with per-source options
func PreprocessRubyWith(src []byte, opts *PreprocessOptions) []byte {
	out, _ := preprocessRuby(nil, src, opts)
	return out
}

func preprocessRuby(mrb *MrbState, src []byte, opts *PreprocessOptions) ([]byte, error) {
	if !mayNeedRewrite(src, opts) {
		return src, nil
	}
	recs, encName, ok := prismScan(mrb, src, opts)
	return finishPreprocess(mrb, src, opts, recs, encName, ok)
}

func finishPreprocess(mrb *MrbState, src []byte, opts *PreprocessOptions, recs []prismRec, encName string, ok bool) ([]byte, error) {
	prefix := sitePrefix(src, opts)
	for ok {
		prepared := prepareMasgnOperands(src, recs)
		if prepared == nil {
			break
		}
		next, encoding, valid := prismScan(mrb, prepared, opts)
		if !valid {
			break
		}
		src = prepared
		recs, encName = next, encoding
	}
	if !ok || len(recs) == 0 {
		return src, nil
	}
	r := &rewriter{src: src}
	for _, rc := range recs {
		if rc.kind == C.ORB_REGEXP_RANGE {
			pattern := r.text(rc.s[0], rc.e[0])
			if strings.Contains(pattern, "[:") {
				if err := regexpRangeValidator(pattern, rc.flags != 0); err != nil {
					return src, ESyntaxError("%s", err)
				}
			}
		}
	}
	caseInKeys := map[int][]string{}
	// aliases first: later references in this source use them too. The
	// references before an alias keep what the name meant there
	// (gvarBefore: its first alias's position and the earlier target)
	type gvarPrior struct {
		at     int
		target string
	}
	gvarBefore := map[string]gvarPrior{}
	for _, rc := range recs {
		if rc.kind == C.ORB_ALIAS_GVAR {
			nw, old := r.text(rc.s[1], rc.e[1]), resolveGvar(r.text(rc.s[2], rc.e[2]))
			if _, seen := gvarBefore[nw]; !seen {
				gvarBefore[nw] = gvarPrior{rc.s[0], resolveGvar(nw)}
			}
			if nw != old {
				recordGvarAlias(nw, old)
			}
		}
	}
	cpathWraps := map[[2]int]*masgnPost{}   // an assignment's writes after it (ORB_MASGN_CPATH, _NESTED)
	sclassReturnTags := map[[2]int]string{} // class << obj with returns: its catch tag (ORB_SCLASS_RETURN)
	beginAfter := -1                        // the end of a BEGIN that is the first statement (ORB_BEGIN_BLOCK)
	var parseWarns []string                 // ORB_PARSE_WARN, printed by one call at the first statement
	warnAt := -1
	for i := 0; i < len(recs); i++ {
		rc := recs[i]
		s, e := rc.s, rc.e
		switch rc.kind {
		case C.ORB_ALIAS_DYNAMIC:
			r.add(s[0], e[0], func(r *rewriter) string {
				return "::Kernel.__oruby_alias__(self, " + symArg(r.render(s[1], e[1])) + ", " + symArg(r.render(s[2], e[2])) + ")"
			})
		case C.ORB_UNDEF_DYNAMIC:
			var names [][2]int
			for i+1 < len(recs) && recs[i+1].kind == C.ORB_LIST_ITEM {
				i++
				names = append(names, [2]int{recs[i].s[0], recs[i].e[0]})
			}
			r.add(s[0], e[0], func(r *rewriter) string {
				parts := make([]string, len(names))
				for k, n := range names {
					parts[k] = symArg(r.render(n[0], n[1]))
				}
				return "::Kernel.__oruby_undef__(self, " + strings.Join(parts, ", ") + ")"
			})
		case C.ORB_RESCUE_SAFE_NAV:
			target := r.text(s[0], e[0])
			r.add(s[0], e[0], func(*rewriter) string {
				return "__rescued_exc__; " + target + " = __rescued_exc__"
			})
		case C.ORB_FOR_SAFE_NAV:
			target := r.text(s[0], e[0])
			r.add(s[0], e[0], func(*rewriter) string { return "__for_elem__" })
			at := e[1]
			if s[2] >= 0 {
				at = e[2]
			}
			r.add(at, at, func(*rewriter) string { return "; " + target + " = __for_elem__;" })
		case C.ORB_BEGIN_BLOCK:
			// BEGIN { b } runs first in its code unit: a one-line body moves to
			// the program's first statement (FIFO, no line shifts); a longer one
			// stays where it is, as begin b end
			// (after a BEGIN that is the first statement, which stays)
			if at := s[3]; at >= 0 && at < s[0] && !bytes.Contains(src[s[0]:e[2]], []byte("\n")) {
				bs, be := e[1], s[2]
				if beginAfter >= 0 {
					r.addAfter(beginAfter, beginAfter, func(r *rewriter) string { return "; begin " + r.render(bs, be) + " end" })
				} else {
					r.add(at, at, func(r *rewriter) string { return "begin " + r.render(bs, be) + " end; " })
				}
				r.add(s[0], e[2], func(*rewriter) string { return "nil" })
				break
			}
			if s[3] == s[0] {
				beginAfter = e[2]
			}
			r.add(s[0], e[1], func(*rewriter) string { return "begin " })
			r.add(s[2], e[2], func(*rewriter) string { return " end" })
		case C.ORB_FLIP_FLOP:
			id := nextSiteID(prefix, &ffCounter)
			flags := rc.flags
			r.add(s[0], e[0], func(r *rewriter) string {
				l, rt := r.render(s[1], e[1]), r.render(s[2], e[2])
				if flags&2 != 0 {
					l = "$. == " + l
				}
				if flags&4 != 0 {
					rt = "$. == " + rt
				}
				return "::Kernel.__oruby_ff__(" + strconv.FormatUint(id, 10) + ", " + strconv.FormatBool(flags&1 != 0) +
					", ->{ " + l + " }, ->{ " + rt + " })"
			})
		case C.ORB_CPATH_OR_WRITE, C.ORB_CPATH_AND_WRITE, C.ORB_CPATH_OP_WRITE:
			kind := rc.kind
			r.add(s[0], e[0], func(r *rewriter) string {
				parent := "::Object"
				if s[1] >= 0 {
					parent = r.render(s[1], e[1])
				}
				name := ":" + r.text(s[2], e[2])
				value := r.render(s[3], e[3])
				switch kind {
				case C.ORB_CPATH_OR_WRITE:
					return "::Kernel.__oruby_cpath_or__(" + parent + ", " + name + ") { " + value + " }"
				case C.ORB_CPATH_AND_WRITE:
					return "::Kernel.__oruby_cpath_and__(" + parent + ", " + name + ") { " + value + " }"
				}
				op := strings.TrimSuffix(r.text(s[4], e[4]), "=")
				return "::Kernel.__oruby_cpath_op__(" + parent + ", " + name + ", :" + op + ") { " + value + " }"
			})
		case C.ORB_ALIAS_GVAR:
			nw, old := r.text(s[1], e[1]), r.text(s[2], e[2])
			r.add(s[0], e[0], func(*rewriter) string {
				return "::Kernel.__oruby_alias_gvar__(:" + nw + ", :" + old + ")"
			})
		case C.ORB_GVAR_REF:
			name := r.text(s[0], e[0])
			if s[2] >= 0 && readonlyGvars[resolveGvar(name)] {
				// assigning a read-only global is a NameError; the value is still
				// evaluated. (Checked globals such as $/ are virtual globals with
				// a setter, go-mrb.c; these are written by oruby's own C and Go.)
				r.add(s[1], e[1], func(r *rewriter) string {
					return `::Kernel.__oruby_gv_readonly("` + rubyStrEscape(name) + `", (` + r.render(s[2], e[2]) + `))`
				})
				break
			}
			t := resolveGvar(name)
			if p, ok := gvarBefore[name]; ok && s[0] < p.at {
				t = p.target
			}
			if t != name {
				if s[1] >= 0 && readOnlyGvar(t) {
					// $alias_of_backref = v is MRI's runtime NameError, not a syntax error
					r.add(s[1], e[1], func(*rewriter) string {
						return `::Kernel.raise(::NameError, "` + name + ` is a read-only variable")`
					})
				} else {
					r.add(s[0], e[0], func(*rewriter) string { return t })
				}
			}
		case C.ORB_END_BLOCK:
			id := nextSiteID(prefix, &endSiteCounter)
			r.add(s[0], e[1], func(*rewriter) string {
				return "::Kernel.__oruby_end__(" + strconv.FormatUint(id, 10) + ") {"
			})
		case C.ORB_FROZEN_STRING:
			if opts != nil && opts.NoFrozenLiterals {
				continue
			}
			if debugFrozenStringLiterals.Load() {
				id := strconv.FormatUint(nextSiteID(prefix, (*uint64)(unsafe.Pointer(&frozenStringSite))), 10)
				r.addWrap(s[0], e[0], func(*rewriter) string { return "::Kernel.__oruby_debug_fstring(" },
					func(*rewriter) string { return ", " + id + ")" })
			} else {
				call := ".-@"
				if n := int(e[0]); n < len(r.src) && r.src[n] == ':' && !bytes.HasPrefix(r.src[n:], []byte("::")) {
					call = ".-@()" // cond ?"a":'b': not the label -@:
				}
				r.addAfter(s[0], e[0], func(*rewriter) string { return call })
			}
		case C.ORB_LITERAL_FREEZE:
			r.addWrap(s[0], e[0], func(*rewriter) string { return "::Kernel.__oruby_literal_freeze(" },
				func(*rewriter) string { return " }" })
			r.addAfter(s[1], e[1], func(*rewriter) string {
				return ") { |__oruby_literal| __oruby_literal"
			})
		case C.ORB_CASE_IN:
			// case v / in ... / end -> case (__oruby_pmN = (v)) ... else
			// ::Kernel.__oruby_nomatch(__oruby_pmN) end
			id := strconv.FormatUint(atomic.AddUint64(&masgnSiteCounter, 1), 10)
			tmp := "__oruby_pm" + id
			r.addWrap(s[0], e[0], func(*rewriter) string { return "(" + tmp + " = (" },
				func(*rewriter) string { return "))" })
			if rc.flags&1 != 0 {
				// one Hash pattern: its keys (ORB_CASE_IN_KEY) tell a
				// NoMatchingPatternKeyError
				at := s[1]
				r.add(s[1], s[1], func(*rewriter) string {
					return "else ::Kernel.__oruby_nomatch_key(" + tmp + ", [" + strings.Join(caseInKeys[at], ", ") + "])\n"
				})
			} else {
				r.add(s[1], s[1], func(*rewriter) string { return "else ::Kernel.__oruby_nomatch(" + tmp + ")\n" })
			}
		case C.ORB_CASE_IN_KEY:
			// "b:" / "\"b c\":" -> :b / :"b c"
			k := strings.TrimSuffix(string(src[s[0]:e[0]]), ":")
			caseInKeys[s[1]] = append(caseInKeys[s[1]], ":"+k)
		case C.ORB_WHEN_SPLAT:
			// case / when *x: ([*x].any?)
			r.addWrap(s[0], e[0], func(*rewriter) string { return "([" }, func(*rewriter) string { return "].any?)" })
		case C.ORB_DSYM:
			// :"a#{x}" -> ::Kernel.__oruby_dsym("a#{x}"); %I[..] ->
			// ::Kernel.__oruby_dsyms(%W[..]): the names checked as
			// String#to_sym does (go-mrb.c)
			if rc.flags&1 != 0 {
				r.addWrap(s[0], e[0], func(*rewriter) string { return "::Kernel.__oruby_dsyms(" }, func(*rewriter) string { return ")" })
				r.add(s[1], e[1], func(*rewriter) string { return "%W" })
			} else {
				r.addWrap(s[0], e[0], func(*rewriter) string { return "::Kernel.__oruby_dsym(" }, func(*rewriter) string { return ")" })
				r.add(s[0], s[0]+1, func(*rewriter) string { return "" })
			}
		case C.ORB_REFINED_BLOCK_ARG:
			// &x -> &(t = (x); ::NilClass === t || ::Proc === t ? t : t.to_proc)
			t := "__oruby_ba" + strconv.FormatUint(nextSiteID(prefix, &masgnSiteCounter), 10)
			r.addWrap(s[0], e[0], func(*rewriter) string { return "(" + t + " = (" },
				func(*rewriter) string {
					return "); ::NilClass === " + t + " || ::Proc === " + t + " ? " + t + " : " + t + ".to_proc)"
				})
		case C.ORB_INVALID_YIELD:
			r.add(s[0], e[0], func(*rewriter) string {
				return `::Kernel.raise(::SyntaxError, "#{__FILE__}:#{__LINE__}: Invalid yield")`
			})
		case C.ORB_SCLASS_RETURN:
			// return in class << obj inside a def returns from the method, as
			// MRI's: the class body is run in a catch, the return throws there
			//   (__oruby_srN = catch(:__oruby_srN) { [class << obj ... end] };
			//    __oruby_srN.size == 2 ? (return __oruby_srN[1]) : __oruby_srN[0])
			key := [2]int{s[1], e[1]}
			tag, ok := sclassReturnTags[key]
			if !ok {
				tag = "__oruby_sr" + strconv.FormatUint(nextSiteID(prefix, &masgnSiteCounter), 10)
				sclassReturnTags[key] = tag
				t := tag
				r.addWrap(s[1], e[1], func(*rewriter) string { return "(" + t + " = ::Kernel.catch(:" + t + ") { [" },
					func(*rewriter) string { return "] }; " + t + ".size == 2 ? (return " + t + "[1]) : " + t + "[0])" })
			}
			as, ae, one := s[2], e[2], rc.flags&1 != 0
			t := tag
			r.add(s[0], e[0], func(r *rewriter) string {
				v := "nil"
				if as >= 0 {
					v = r.render(as, ae)
					if !one {
						v = "[" + v + "]"
					}
				}
				return "::Kernel.throw(:" + t + ", [nil, (" + v + ")])"
			})
		case C.ORB_CLASS_BASE:
			r.addWrap(s[0], e[0], func(*rewriter) string { return "(::Kernel.__oruby_class_base(" }, func(*rewriter) string { return "))" })
		case C.ORB_XSTRING_FROZEN:
			// `cmd` -> self.`(%Q`cmd`.freeze), %x(cmd) -> self.`(%Q(cmd).freeze):
			// the same delimiters and escapes, the argument frozen as MRI's
			open := r.text(s[1], e[1])
			q := "%Q" + open
			if strings.HasPrefix(open, "%x") {
				q = "%Q" + open[2:]
			}
			r.add(s[1], e[1], func(*rewriter) string { return q })
			r.addWrap(s[0], e[0], func(*rewriter) string { return "self.`(" }, func(*rewriter) string { return ".freeze)" })
		case C.ORB_LAMBDA_BLOCK_ARG:
			r.addWrap(s[0], e[0], func(*rewriter) string { return "::Kernel.__oruby_lambda_arg(" }, func(*rewriter) string { return ")" })
		case C.ORB_ZSUPER_NODEF:
			// super with implicit arguments and no def around it: MRI's
			// RuntimeError in a define_method body, NoMethodError elsewhere
			r.add(s[0], e[0], func(*rewriter) string { return "::Kernel.__oruby_zsuper(__method__)" })
		case C.ORB_PAT_LAMBDA:
			r.addWrap(s[0], e[0], func(*rewriter) string { return "^(" }, func(*rewriter) string { return ")" })
		case C.ORB_PAT_ANON_REST:
			r.add(s[0], e[0], func(*rewriter) string { return "" })
		case C.ORB_MASGN_VALUE:
			// a, b = v -> __oruby_masgn(id, (a, b = __oruby_to_ary(id, (v)))):
			// the value is converted, the expression still returns v. The
			// inserts are zero-width, so the code inside is rewritten as usual.
			// Where nothing uses the expression's value (a statement before
			// the last, a loop body's last) one C call converts v:
			// a, b = __oruby_masgn_ary((v))
			if rc.flags&1 != 0 {
				r.addWrap(s[0], e[0], func(*rewriter) string { return "::Kernel.__oruby_masgn_ary((" },
					func(*rewriter) string { return "))" })
				break
			}
			id := strconv.FormatUint(nextSiteID(prefix, &masgnSiteCounter), 10)
			r.addWrap(s[1], e[1], func(*rewriter) string { return "::Kernel.__oruby_masgn(" + id + ", (" },
				func(*rewriter) string { return "))" })
			r.addWrap(s[0], e[0], func(*rewriter) string { return "::Kernel.__oruby_to_ary(" + id + ", (" },
				func(*rewriter) string { return "))" })
		case C.ORB_MASGN_NESTED:
			// (a, b), c = obj, 1: the nested target gets a local, destructured
			// with #to_ary after the assignment
			id := strconv.FormatUint(atomic.AddUint64(&masgnSiteCounter, 1), 10)
			tmp := "__oruby_mt" + id
			inner := s[2]
			innerEnd := e[2]
			r.add(s[0], e[0], func(*rewriter) string { return tmp })
			post := func(r *rewriter) string {
				return r.render(inner, innerEnd) + " = ::Kernel.__oruby_ary_of(" + tmp + ")"
			}
			key := [2]int{s[1], e[1]}
			if w, ok := cpathWraps[key]; ok {
				w.posts = append(w.posts, post)
				break
			}
			w := &masgnPost{posts: []func(*rewriter) string{post}}
			cpathWraps[key] = w
			v := "__oruby_cpv" + id
			r.addWrap(s[1], e[1], func(*rewriter) string { return "(" + v + " = (" }, w.closer(v))
		case C.ORB_PARSE_WARN:
			line := 1 + bytes.Count(src[:s[1]], []byte("\n"))
			parseWarns = append(parseWarns, "["+strconv.Itoa(line)+", "+strconv.FormatBool(rc.flags&1 != 0)+", "+rubySingleQuoted(rc.msg)+"]")
			warnAt = s[0]
		case C.ORB_BLOCK_PARAMS:
			// MRI's block parameters for one object, at the body's start:
			//   |a, b|      -> a, b = ::Kernel.__oruby_ary_of(a) if !b && ::Kernel.__oruby_bta?(a, b)
			//   |(a, b), c| -> |__oruby_bpN, c| a, b = ::Kernel.__oruby_ary_of(__oruby_bpN)
			// The guard is a local test in a frame mruby spread already;
			// __oruby_bta? (go-mrb.c) passes a frame given one non-Array
			// object, not a lambda's, and __oruby_ary_of is a, b = obj's #to_ary
			// as MRI's (ORB_MASGN_NESTED)
			type param struct {
				s, e, kind int
				name       string
			}
			var ps []param
			var nested []string
			for i+1 < len(recs) && recs[i+1].kind == C.ORB_LIST_ITEM {
				i++
				it := recs[i]
				p := param{s: it.s[0], e: it.e[0], kind: it.flags & 7}
				if p.kind != 3 {
					p.name = r.text(p.s, p.e)
				}
				if it.flags&8 != 0 && p.e-p.s >= 2 && src[p.s] == '(' && src[p.e-1] == ')' {
					tmp := hiddenParam()
					r.add(p.s, p.e, func(*rewriter) string { return tmp })
					nested = destructureParam(nested, r.text(p.s+1, p.e-1), tmp)
					p.name = tmp
				}
				ps = append(ps, p)
			}
			var b strings.Builder
			if rc.flags&1 != 0 && len(ps) > 0 && ps[0].kind == 0 {
				var lhs, others, guard []string
				for _, p := range ps {
					switch p.kind {
					case 1:
						lhs = append(lhs, "*"+p.name)
						guard = append(guard, p.name+".empty?")
					case 3:
						lhs = append(lhs, "")
					default:
						lhs = append(lhs, p.name)
						if len(lhs) > 1 {
							others = append(others, p.name)
							guard = append(guard, "!"+p.name)
						}
					}
				}
				first := ps[0].name
				guard = append(guard, "::Kernel.__oruby_bta?("+strings.Join(append([]string{first}, others...), ", ")+")")
				b.WriteString(" " + strings.Join(lhs, ", ") + " = ::Kernel.__oruby_ary_of(" + first + ") if " + strings.Join(guard, " && ") + ";")
			}
			for _, n := range nested {
				b.WriteString(" " + n)
			}
			if b.Len() > 0 {
				text := b.String()
				r.add(s[0], s[0], func(*rewriter) string { return text })
			}
		case C.ORB_IT_BLOCK:
			// dead code: the local exists in the block's table, the line never runs
			r.add(s[0], s[0], func(*rewriter) string { return " __oruby_it = nil if false;" })
		case C.ORB_MASGN_CPATH, C.ORB_FOR_CPATH:
			// A::B, c = v (and for A::B in v): mruby's code generator
			// rejects a constant path target, so it is a local and the
			// constant is assigned from it after the assignment (at the start
			// of the loop body)
			id := strconv.FormatUint(atomic.AddUint64(&masgnSiteCounter, 1), 10)
			tmp := "__oruby_cpt" + id
			target := r.text(s[0], e[0])
			r.add(s[0], e[0], func(*rewriter) string { return tmp })
			if rc.kind == C.ORB_FOR_CPATH {
				r.add(s[1], s[1], func(*rewriter) string { return "; " + target + " = " + tmp + "; " })
				break
			}
			post := func(*rewriter) string { return target + " = " + tmp }
			key := [2]int{s[1], e[1]}
			if w, ok := cpathWraps[key]; ok {
				w.posts = append(w.posts, post)
				break
			}
			w := &masgnPost{posts: []func(*rewriter) string{post}}
			cpathWraps[key] = w
			v := "__oruby_cpv" + id
			r.addWrap(s[1], e[1], func(*rewriter) string { return "(" + v + " = (" }, w.closer(v))
		case C.ORB_ARRAY_KWHASH:
			if rc.flags&1 != 0 {
				// [**h]: [] for an empty h, as MRI
				r.addWrap(s[0], e[0], func(*rewriter) string { return "*::Kernel.__oruby_kwsplat_ary({" },
					func(*rewriter) string { return "})" })
				break
			}
			r.addWrap(s[0], e[0], func(*rewriter) string { return "{" }, func(*rewriter) string { return "}" })
		case C.ORB_REGEXP_LAST_LINE:
			r.addWrap(s[0], e[0], func(*rewriter) string { return "((" },
				func(*rewriter) string { return ") =~ $_)" })
		case C.ORB_REGEXP_LITERAL:
			// one Regexp per literal, as MRI's (mruby compiles a literal each
			// time it is evaluated), including interpolated literals with /o
			id := strconv.FormatUint(nextSiteID(prefix, &regexpSiteCounter), 10)
			r.addWrap(s[0], e[0], func(*rewriter) string {
				return "(::Kernel.__oruby_relit(" + id + ") || ::Kernel.__oruby_relit_set(" + id + ", "
			}, func(*rewriter) string { return "))" })
		case C.ORB_RANGE_LITERAL:
			// one frozen Range per literal site, as MRI's (mruby makes one
			// each time it is evaluated)
			id := strconv.FormatUint(nextSiteID(prefix, &regexpSiteCounter), 10)
			r.addWrap(s[0], e[0], func(*rewriter) string {
				return "(::Kernel.__oruby_relit(" + id + ") || ::Kernel.__oruby_relit_set(" + id + ", ("
			}, func(*rewriter) string { return ").freeze))" })
		case C.ORB_ANON_ARG:
			// eval'd code forwarding the method's anonymous parameters:
			// their values, read from the method's frame (go-mrb.c)
			var t string
			switch rc.flags {
			case 1:
				t = "*::Kernel.__oruby_fwd(:*)"
			case 2:
				t = "**::Kernel.__oruby_fwd(:**)"
			case 3:
				t = "&::Kernel.__oruby_fwd(:&)"
			default:
				t = "*::Kernel.__oruby_fwd(:*), **::Kernel.__oruby_fwd(:**), &::Kernel.__oruby_fwd(:&)"
			}
			r.add(s[0], e[0], func(*rewriter) string { return t })
		case C.ORB_KWSPLAT:
			r.addWrap(s[0], e[0], func(*rewriter) string { return "::Kernel.__oruby_kwsplat((" },
				func(*rewriter) string { return "))" })
		case C.ORB_HASH_LABEL_ENCODING:
			// mruby symbols have no encoding slot. Build the symbol via String#to_sym,
			// which records its encoding alongside the interned name.
			var label strings.Builder
			const hex = "0123456789abcdef"
			for _, b := range src[s[1]:e[1]] {
				label.WriteString("\\x")
				label.WriteByte(hex[b>>4])
				label.WriteByte(hex[b&15])
			}
			replacement := `"` + label.String() + `".force_encoding(::Encoding.find("` + encName + `")).to_sym =>`
			r.add(s[0], e[0], func(*rewriter) string { return replacement })
		case C.ORB_SYMBOL_ENCODING:
			// mruby symbols have no encoding slot: String#to_sym records the
			// source's for a non-ASCII name. The name's text is kept as
			// written, in a String literal quoted as the symbol was.
			q := `"`
			if src[s[0]+1] == '\'' {
				q = `'`
			}
			name := q + string(src[s[1]:e[1]]) + q
			replacement := `(::String.new(` + name + `, encoding: ::Encoding.find("` + encName + `")).to_sym)`
			r.add(s[0], e[0], func(*rewriter) string { return replacement })
		case C.ORB_LITERAL_ENCODING:
			// MRI tags a literal with its source encoding; \u escapes make it
			// UTF-8, which is oruby's default already. Not
			// #force_encoding: -w would warn of a change to the literal
			switch {
			case rc.flags&1 != 0:
			case rc.flags&2 != 0:
				r.addAfter(s[0], e[0], func(*rewriter) string { return ".__oruby_tag_literal(::Encoding::BINARY)" })
			case rc.flags&4 != 0:
				r.addWrap(s[0], e[0], func(*rewriter) string { return "::Kernel.__oruby_dstr_enc(" },
					func(*rewriter) string { return `, ::Encoding.find("` + encName + `"))` })
			default:
				r.addAfter(s[0], e[0], func(*rewriter) string { return `.__oruby_tag_literal(::Encoding.find("` + encName + `"))` })
			}
		case C.ORB_SOURCE_ENCODING:
			if encName != "" && encName != "UTF-8" {
				r.add(s[0], e[0], func(*rewriter) string { return `::Encoding.find("` + encName + `")` })
			}
		case C.ORB_BIG_INTEGER:
			r.add(s[0], e[0], func(r *rewriter) string { return `Integer("` + r.text(s[0], e[0]) + `")` })
		case C.ORB_REGEXP_ENC:
			flags := rc.flags
			var parts []prismRec
			for i+1 < len(recs) && recs[i+1].kind == C.ORB_LIST_ITEM {
				i++
				parts = append(parts, recs[i])
			}
			r.add(s[0], e[0], func(r *rewriter) string {
				var b strings.Builder
				b.WriteString("::Regexp.compile(")
				if len(parts) == 0 || len(parts) > 1 && parts[0].flags == 0 {
					b.WriteString(`""`)
				}
				for i, p := range parts {
					from, to := p.s[0], p.e[0]
					if i > 0 || len(parts) > 1 && parts[0].flags == 0 {
						b.WriteString(" + ")
					}
					if p.flags == 0 {
						// The span begins with # for both #{code} and #$var.
						from++
						if src[from] == '{' {
							from++
							to--
						}
						b.WriteString("::Kernel.__oruby_regexp_part(( " + r.render(from, to) + " ))")
						continue
					}
					b.WriteByte('"')
					for _, c := range src[from:to] {
						if c == '\\' || c == '"' || c == '#' {
							b.WriteByte('\\')
						}
						b.WriteByte(c)
					}
					b.WriteByte('"')
					if encName != "" && encName != "UTF-8" {
						b.WriteString(".force_encoding(" + strconv.Quote(encName) + ")")
					}
				}
				b.WriteString(", " + strconv.Itoa(flags>>8))
				if letter := flags & 255; letter != 0 {
					b.WriteString(", " + strconv.Quote(string(rune(letter))))
				}
				b.WriteByte(')')
				return b.String()
			})
		}
	}
	if len(parseWarns) > 0 && warnAt >= 0 {
		// MRI prints these as it parses; here the program does as it starts
		// (a state without core_ext has no printer)
		call := "::Kernel.__oruby_parse_warn(__FILE__, [" + strings.Join(parseWarns, ", ") + "]) if ::Kernel.respond_to?(:__oruby_parse_warn); "
		build := func(*rewriter) string { return call }
		if opts != nil && opts.pureEval {
			r.edits = append(r.edits, edit{start: warnAt, end: warnAt, build: build, seq: -1})
		} else {
			r.add(warnAt, warnAt, build)
		}
	}
	if len(r.edits) == 0 {
		return src, nil
	}
	return r.output(), nil
}

// prepareMasgnOperands moves receiver and index expressions before the
// multiple assignment. The normal rewrite pass then handles its targets.
func prepareMasgnOperands(src []byte, records []prismRec) []byte {
	prefixes := make(map[[2]int]*strings.Builder)
	r := &rewriter{src: src}
	for _, rec := range records {
		if rec.kind != C.ORB_MASGN_OPERAND {
			continue
		}
		owner := [2]int{rec.s[1], rec.e[1]}
		prefix := prefixes[owner]
		if prefix == nil {
			prefix = new(strings.Builder)
			prefixes[owner] = prefix
			r.addWrap(owner[0], owner[1],
				func(*rewriter) string { return "(" + prefix.String() },
				func(*rewriter) string { return ")" })
		}
		tmp := "__oruby_mop" + strconv.FormatUint(atomic.AddUint64(&masgnSiteCounter, 1), 10)
		for bytes.Contains(src, []byte(tmp)) {
			tmp = "__oruby_mop" + strconv.FormatUint(atomic.AddUint64(&masgnSiteCounter, 1), 10)
		}
		prefix.WriteString(tmp + " = (" + r.text(rec.s[0], rec.e[0]) + "); ")
		r.add(rec.s[0], rec.e[0], func(*rewriter) string { return tmp })
	}
	if len(prefixes) == 0 {
		return nil
	}
	return r.output()
}

// output is the source with the edits applied
func (r *rewriter) output() []byte {
	sort.SliceStable(r.edits, func(a, b int) bool {
		ea, eb := r.edits[a], r.edits[b]
		if ea.start != eb.start {
			return ea.start < eb.start
		}
		// at one position, insertions come before the replacement starting there
		if (ea.start == ea.end) != (eb.start == eb.end) {
			return ea.start == ea.end
		}
		if ea.start == ea.end {
			// what ends here before what starts here; the inner end first
			if ea.closer != eb.closer {
				return ea.closer
			}
			if ea.closer && ea.from != eb.from {
				return ea.from > eb.from
			}
			if ea.closer && ea.wrap != eb.wrap {
				return !ea.wrap // a span's suffixes, then its wrappers
			}
			if ea.closer && ea.wrap {
				return ea.seq > eb.seq // the inner wrapper first
			}
			return ea.seq < eb.seq
		}
		return ea.end > eb.end
	})
	return []byte(r.render(0, len(r.src)))
}

func (r *rewriter) add(s, e int, build func(r *rewriter) string) {
	if s < 0 || e < s {
		return
	}
	r.edits = append(r.edits, edit{s, e, build, len(r.edits), false, 0, false})
}

// addWrap puts open before the span s..e and close after it; of wrappers of
// one span the one added last is the inner one
func (r *rewriter) addWrap(s, e int, open, close func(r *rewriter) string) {
	if s < 0 || e < s {
		return
	}
	r.edits = append(r.edits, edit{s, s, open, len(r.edits), false, 0, false})
	r.edits = append(r.edits, edit{e, e, close, len(r.edits), true, s, true})
}

// addAfter inserts at pos, the end of the span from..pos, the end of a
// construct wrapping it; of those ending at one position the inner one (the
// later start) is closed first, those of one span in the order added
func (r *rewriter) addAfter(from, pos int, build func(r *rewriter) string) {
	if pos < 0 {
		return
	}
	r.edits = append(r.edits, edit{pos, pos, build, len(r.edits), true, from, false})
}

// PreprocessRuby is PreprocessRubyBytes for strings.
func PreprocessRuby(source string) string {
	b := PreprocessRubyBytes([]byte(source))
	return string(b)
}

// SplitBeginBlocks moves the program's BEGIN { ... } blocks out of src, for
// the -n/-p loop: begins holds them, in order; in body each is blanked out,
// newlines kept, so line numbers stay as in src.
func SplitBeginBlocks(src []byte) (begins, body []byte) {
	if !bytes.Contains(src, []byte("BEGIN")) {
		return nil, src
	}
	recs, _, ok := prismScan(nil, src, nil)
	if !ok {
		return nil, src
	}
	body = append([]byte(nil), src...)
	var b bytes.Buffer
	for _, rc := range recs {
		if rc.kind != C.ORB_BEGIN_BLOCK || rc.s[0] < 0 || rc.e[2] < 0 {
			continue
		}
		b.Write(src[rc.s[0]:rc.e[2]])
		b.WriteString("; ")
		for i := rc.s[0]; i < rc.e[2]; i++ {
			if body[i] != '\n' {
				body[i] = ' '
			}
		}
	}
	return b.Bytes(), body
}
