//go:build cgo && !oruby_pure

package full

/*
#cgo CFLAGS: -I${SRCDIR}/../../../mruby/include -I${SRCDIR}/../../../mruby/build/host/include
#cgo CFLAGS: -I${SRCDIR}/../../../mruby/mrbgems/mruby-regexp/include -I${SRCDIR}/../../../mruby/mrbgems/mruby-regexp/src
#cgo CFLAGS: -DMRB_INT64 -DMRB_HIGH_PROFILE -DMRB_WORD_BOXING -DMRB_CONST_CACHE_SIZE=1024 -DMRB_IV_CACHE_SIZE=1024 -DMRB_SYMBOL_MAX=0 -DMRB_USE_DEBUG_HOOK -DMRB_UTF8_STRING -DMRB_USE_REFINEMENTS -DMRB_USE_GC_WEAK -DHAVE_MRUBY_REGEXP_GEM -DHAVE_MRUBY_ENCODING_GEM
#cgo CFLAGS: -DMRB_USE_RATIONAL -DMRB_USE_SET -DMRB_USE_COERCE -DMRB_USE_BIGINT -DMRB_USE_COMPLEX
#include "native.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"unsafe"

	rx "github.com/oruby/oruby/gem/regexp"
)

// The native API allocates through mruby, and matching mutates pattern
// workspace. A private state (orb_regexp_native), serialized by the C lock
// that compile, match and free take (native.c), keeps native patterns
// independent of the lifetime of any Ruby embedding state; the C front ends
// of native_fast.c match under the same lock.

type nativeEngine struct {
	pattern       *C.mrb_regexp_pattern
	names         []string
	binary        bool
	source        string
	options       int
	binaryOnce    sync.Once
	binaryPattern *nativeEngine
	binaryErr     error
}

// mruby's engine implements Ruby's regexp syntax and semantics itself, so it
// runs every pattern it accepts; RE2 and regexp2 take the rest.
func init() {
	rx.RegisterPrimary(func(source string, options int) (rx.Engine, error) {
		return compileNative(source, options)
	})
	rx.RegisterNativeFast(func(state uintptr) {
		C.orb_regexp_fast_install(C.uintptr_t(state))
	}, func(d time.Duration) {
		C.orb_regexp_set_global_timeout(C.int64_t(d))
	})
}

func compileNative(source string, options int) (*nativeEngine, error) {
	state := C.orb_regexp_state()
	if state == nil {
		return nil, rx.NewRegexpError("cannot initialize native regexp engine")
	}

	flags := C.uint32_t(C.RE_FLAG_MULTILINE)
	if options&rx.IgnoreCase != 0 {
		flags |= C.RE_FLAG_IGNORECASE
	}
	if options&rx.Extended != 0 {
		flags |= C.RE_FLAG_EXTENDED
	}
	if options&rx.Multiline != 0 {
		flags |= C.RE_FLAG_DOTALL
	}
	binary := options&rx.NoEncoding != 0
	var message [512]C.char
	pattern := C.orb_regexp_compile(state, (*C.char)(unsafe.Pointer(unsafe.StringData(source))),
		C.size_t(len(source)), flags, C.mrb_bool(binary), &message[0], C.size_t(len(message)))
	if pattern == nil {
		msg := C.GoString(&message[0])
		if msg == "" {
			msg = "native regexp compilation failed: /" + source + "/"
		}
		return nil, rx.NewRegexpError(msg)
	}

	names := make([]string, int(pattern.num_captures))
	for _, entry := range unsafe.Slice(pattern.named_captures, int(pattern.num_named)) {
		names[entry.group] = C.GoStringN(entry.name, C.int(entry.name_len))
	}
	e := &nativeEngine{pattern: pattern, names: names, binary: binary, source: source, options: options}
	runtime.AddCleanup(e, freeNativePattern, pattern)
	return e, nil
}

func freeNativePattern(pattern *C.mrb_regexp_pattern) {
	C.orb_regexp_free(pattern)
}

// NativePattern is the compiled pattern for the C front ends
// (rx.NativeEngine), valid while e is reachable
func (e *nativeEngine) NativePattern() uintptr {
	if e.binary {
		return 0
	}
	return uintptr(unsafe.Pointer(e.pattern))
}

// WithSearchOrigin returns the pattern with \G fixed at byte pos of s, for
// String#rindex: each attempt there starts further back, while \G stays at
// the offset rindex was given. \G becomes a lookahead for the characters
// left after pos.
func (e *nativeEngine) WithSearchOrigin(s string, pos int) (rx.Engine, error) {
	n := len(s) - pos
	if !e.binary {
		n = utf8.RuneCountInString(s[pos:])
	}
	return compileNative(replaceSearchStart(e.source, endDistance(n)), e.options)
}

// endDistance is a lookahead for exactly n more characters, in repeat counts
// the engine takes (at most 32768 each).
func endDistance(n int) string {
	const most = 32768
	var b strings.Builder
	b.WriteString("(?=")
	if n >= most {
		fmt.Fprintf(&b, "(?:(?m:.){%d}){%d}", most, n/most)
	}
	if n%most != 0 {
		fmt.Fprintf(&b, "(?m:.){%d}", n%most)
	}
	b.WriteString(`\z)`)
	return b.String()
}

// replaceSearchStart replaces each \G outside a character class with anchor.
func replaceSearchStart(source, anchor string) string {
	var b strings.Builder
	class := 0
	for i := 0; i < len(source); i++ {
		c := source[i]
		switch {
		case c == '\\' && i+1 < len(source):
			if source[i+1] == 'G' && class == 0 {
				b.WriteString(anchor)
			} else {
				b.WriteString(source[i : i+2])
			}
			i++
			continue
		case c == '[':
			class++
		case c == ']' && class > 0:
			class--
		}
		b.WriteByte(c)
	}
	return b.String()
}

func (e *nativeEngine) NumSubexp() int        { return len(e.names) - 1 }
func (e *nativeEngine) SubexpNames() []string { return e.names }

// AttemptStart is where the leftmost match at or after pos began, before
// a \K moved group 0 on (what =~ answers), and false for a pattern with no
// \K or no match: the engine keeps it in the \K's own pair.
func (e *nativeEngine) AttemptStart(s string, pos int) (int, bool) {
	k := int(e.pattern.keep_slot)
	if k == 0 {
		return 0, false
	}
	var captures [C.RE_MAX_CAPTURES*2 + 2]C.int
	count := C.orb_regexp_match(C.orb_regexp_native, e.pattern, (*C.char)(unsafe.Pointer(unsafe.StringData(s))),
		C.size_t(len(s)), C.mrb_int(pos), &captures[0], C.int(k+2), C.mrb_bool(e.binary), 0, false)
	runtime.KeepAlive(e)
	if count <= 0 {
		return 0, false
	}
	return int(captures[k]), true
}

func (e *nativeEngine) FindAt(s string, pos int) ([]int, error) {
	return e.find(s, pos, 0, false)
}

func (e *nativeEngine) SupportsRawEncoding(enc string) bool {
	return enc == "ASCII-8BIT"
}

func (e *nativeEngine) variant(encoding string) (*nativeEngine, error) {
	if encoding == "ASCII-8BIT" && !e.binary {
		e.binaryOnce.Do(func() {
			e.binaryPattern, e.binaryErr = compileNative(e.source, e.options|rx.NoEncoding)
		})
		return e.binaryPattern, e.binaryErr
	}
	return e, nil
}

// FindHere is rx.HereEngine; the text is in the engine's encoding.
func (e *nativeEngine) FindHere(s, encoding string, pos int, timeout time.Duration) ([]int, error) {
	ve, err := e.variant(encoding)
	if err != nil {
		return nil, err
	}
	return ve.find(s, pos, timeout, true)
}

func (e *nativeEngine) FindAtEncodedDeadline(s, encoding string, pos int, deadline time.Time) ([]int, error) {
	ve, err := e.variant(encoding)
	if err != nil {
		return nil, err
	}
	return ve.FindAtDeadline(s, pos, deadline)
}

func (e *nativeEngine) MatchAtEncodedDeadline(s, encoding string, pos int, deadline time.Time) (bool, error) {
	ve, err := e.variant(encoding)
	if err != nil {
		return false, err
	}
	m, err := ve.FindAtDeadline(s, pos, deadline)
	return m != nil, err
}

func (e *nativeEngine) FindAtDeadline(s string, pos int, deadline time.Time) ([]int, error) {
	var timeout time.Duration
	if !deadline.IsZero() {
		if timeout = time.Until(deadline); timeout <= 0 {
			return nil, rx.ErrMatchTimeout
		}
	}
	return e.find(s, pos, timeout, false)
}

func (e *nativeEngine) find(s string, pos int, timeout time.Duration, here bool) ([]int, error) {
	var captures [C.RE_MAX_CAPTURES*2 + 2]C.int
	size := len(e.names) * 2
	if e.pattern.keep_slot != 0 {
		size = int(e.pattern.keep_slot) + 2
	}
	count := C.orb_regexp_match(C.orb_regexp_native, e.pattern, (*C.char)(unsafe.Pointer(unsafe.StringData(s))),
		C.size_t(len(s)), C.mrb_int(pos), &captures[0], C.int(size), C.mrb_bool(e.binary), C.uint64_t(timeout), C.mrb_bool(here))
	runtime.KeepAlive(e)
	switch count {
	case 0:
		return nil, nil
	case C.ORB_RE_TIMEOUT:
		return nil, rx.ErrMatchTimeout
	case C.RE_OVER_STACK_LIMIT, C.RE_OVER_STEP_LIMIT:
		return nil, errors.New("regexp match timeout: native engine limit exceeded")
	case C.RE_NOMEM:
		return nil, errors.New("native regexp workspace allocation failed")
	}
	offsets := make([]int, len(e.names)*2)
	for i := range offsets {
		offsets[i] = int(captures[i])
	}
	return offsets, nil
}
