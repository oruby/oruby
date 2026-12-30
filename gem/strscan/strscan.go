// Package strscan provides a native pure-Go implementation of Ruby's
// StringScanner (strscan 3.2.1) with O(1) zero-copy scanning over strings.
package strscan

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/oruby/oruby/gem/rb"
	rbregexp "github.com/oruby/oruby/gem/regexp"
	"github.com/oruby/oruby/rt"
)

func init() {
	rt.LazyGem("strscan", initStrscan)
}

type scanner struct {
	strVal      rt.Value // Ruby String (kept rooted via @string ivar)
	pos         int      // current byte offset
	prev        int      // previous byte offset (for unscan)
	fixedAnchor bool
	matched     bool
	matchBase   int              // byte offset added to loc entries (0 when fixedAnchor, prev when !fixedAnchor)
	loc         []int            // byte offsets [s0, e0, s1, e1, ...] relative to matchBase
	locBuf      [2]int           // inline storage for single-range matches (getch, get_byte, scan_byte, scan_integer, String)
	byRegexp    bool             // the last scan was by a Regexp (named_captures, after a failed one too)
	lastRe      *rbregexp.Regexp // last Regexp used for lazy SubexpNames lookup
	checked     checkedText
	names       []string // capture group names from Regexp (populated lazily)
}

func (sc *scanner) GCMark(mark func(rt.Value)) {
	mark(sc.strVal)
}

// checkedText is the text a scan found valid last. On pure a String does not
// remember that, and reading all of it on every scan is quadratic. A byte
// changed in place since then goes unnoticed; the engines take any bytes.
type checkedText struct {
	p          *byte
	n          int
	enc        string
	ascii      bool
	asciiKnown bool
}

// subject reports whether the text s of sv is valid in its encoding, and,
// when needASCII, whether it is ASCII only. For a BINARY or tagged String
// that takes reading all of it, so it is done only when asked.
func (sc *scanner) subject(mrb *rt.MrbState, sv rt.Value, s, enc string, needASCII bool) (valid, ascii bool) {
	c := checkedText{p: unsafe.StringData(s), n: len(s), enc: enc}
	if k := &sc.checked; rt.Pure && c.n > 0 && k.p == c.p && k.n == c.n && k.enc == enc {
		if needASCII && !k.asciiKnown {
			k.ascii, k.asciiKnown = isASCIIString(s), true
		}
		return true, k.ascii
	}
	switch mrb.StrCoderange(sv) {
	case rt.StrBroken:
		return false, false
	case rt.StrASCII:
		c.ascii, c.asciiKnown = true, true
	case rt.StrValid:
		c.asciiKnown = true
	case rt.StrBytes:
		if needASCII {
			c.ascii, c.asciiKnown = isASCIIString(s), true
		}
	}
	if rt.Pure {
		sc.checked = c
	}
	return true, c.ascii
}

func (sc *scanner) clearMatch() {
	sc.matched = false
	sc.loc = nil
	sc.byRegexp = false
	sc.lastRe = nil
	sc.names = nil
}

func (sc *scanner) subexpNames() []string {
	if sc.names == nil && sc.lastRe != nil {
		sc.names = sc.lastRe.SubexpNames()
	}
	return sc.names
}

func (sc *scanner) rawString(mrb *rt.MrbState, self rt.Value) string {
	sv := mrb.GetIV(self, "@string")
	if sv.IsString() {
		return view(mrb, sv)
	}
	return ""
}

func (sc *scanner) encName(mrb *rt.MrbState, self rt.Value) string {
	return valEncName(mrb, mrb.GetIV(self, "@string"))
}

func valEncName(mrb *rt.MrbState, sv rt.Value) string {
	if sv.IsString() {
		if ev, err := rt.Funcall(mrb, sv, "encoding"); err == nil {
			if nv, err2 := rt.Funcall(mrb, ev, "name"); err2 == nil && nv.IsString() {
				return nv.String()
			}
		}
	}
	return "UTF-8"
}

// isUTF8Like reports whether String sv has UTF-8 or US-ASCII encoding using a
// single bit-check with no Ruby calls.
func isUTF8Like(sv rt.Value) bool {
	return !rt.StrEncoded(sv)
}

func encLabel(name string) string {
	if name == "ASCII-8BIT" || name == "BINARY" {
		return "BINARY (ASCII-8BIT)"
	}
	return name
}

func asciiCompatEncName(name string) bool {
	switch name {
	case "UTF-16", "UTF-16BE", "UTF-16LE", "UTF-32", "UTF-32BE", "UTF-32LE", "UCS-4BE", "UCS-4LE":
		return false
	}
	return true
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// utf8CharLen returns the RFC 3629 byte length of the character at pos,
// or 1 for any invalid byte / overlong / surrogate / > U+10FFFF sequence.
func utf8CharLen(s string, pos int) int {
	n := len(s)
	if pos >= n {
		return 0
	}
	b := s[pos]
	if b < 0x80 {
		return 1
	}
	if b >= 0xc2 && b < 0xe0 {
		if pos+2 <= n && (s[pos+1]&0xc0) == 0x80 {
			return 2
		}
		return 1
	}
	if b >= 0xe0 && b < 0xf0 {
		if pos+3 <= n && (s[pos+2]&0xc0) == 0x80 {
			b1 := s[pos+1]
			if (b == 0xe0 && b1 >= 0xa0 && b1 <= 0xbf) ||
				(b == 0xed && b1 >= 0x80 && b1 <= 0x9f) ||
				(b != 0xe0 && b != 0xed && (b1&0xc0) == 0x80) {
				return 3
			}
		}
		return 1
	}
	if b >= 0xf0 && b <= 0xf4 {
		if pos+4 <= n && (s[pos+2]&0xc0) == 0x80 && (s[pos+3]&0xc0) == 0x80 {
			b1 := s[pos+1]
			if (b == 0xf0 && b1 >= 0x90 && b1 <= 0xbf) ||
				(b == 0xf4 && b1 >= 0x80 && b1 <= 0x8f) ||
				(b != 0xf0 && b != 0xf4 && (b1&0xc0) == 0x80) {
				return 4
			}
		}
		return 1
	}
	return 1
}

func eucJPCharLen(s string, pos int) int {
	n := len(s)
	b := s[pos]
	if b < 0x80 {
		return 1
	}
	if b == 0x8e && pos+2 <= n && s[pos+1] >= 0xa1 && s[pos+1] <= 0xdf {
		return 2
	}
	if b == 0x8f && pos+3 <= n && s[pos+1] >= 0xa1 && s[pos+1] <= 0xfe && s[pos+2] >= 0xa1 && s[pos+2] <= 0xfe {
		return 3
	}
	if b >= 0xa1 && b <= 0xfe && pos+2 <= n && s[pos+1] >= 0xa1 && s[pos+1] <= 0xfe {
		return 2
	}
	return 1
}

func sjisCharLen(s string, pos int) int {
	n := len(s)
	b := s[pos]
	if b < 0x80 || (b >= 0xa1 && b <= 0xdf) {
		return 1
	}
	if ((b >= 0x81 && b <= 0x9f) || (b >= 0xe0 && b <= 0xfc)) && pos+2 <= n {
		b1 := s[pos+1]
		if (b1 >= 0x40 && b1 <= 0x7e) || (b1 >= 0x80 && b1 <= 0xfc) {
			return 2
		}
	}
	return 1
}

func sjisLead(b byte) bool {
	return (b >= 0x81 && b <= 0x9f) || (b >= 0xe0 && b <= 0xfc)
}

func utf8CharCount(s string) int {
	return utf8.RuneCountInString(s)
}

func isAtCharBoundary(s string, pos int, enc string) bool {
	if pos <= 0 || pos >= len(s) {
		return true
	}
	switch enc {
	case "UTF-16BE", "UTF-16LE", "UTF-16":
		return pos%2 == 0
	case "UTF-32BE", "UTF-32LE", "UCS-4BE", "UCS-4LE", "UTF-32":
		return pos%4 == 0
	case "UTF-8":
		if (s[pos] & 0xC0) != 0x80 {
			return true
		}
		// Walk backward up to 3 bytes to see if pos is inside a valid UTF-8 sequence.
		start := pos - 3
		if start < 0 {
			start = 0
		}
		for i := start; i < pos; i++ {
			cl := utf8CharLen(s, i)
			if cl > 1 && i+cl > pos {
				return false
			}
		}
		return true
	case "EUC-JP", "eucJP":
		// A trailing byte is always 0xA1..0xFE, so any other byte starts a
		// character: walk from the nearest one, not from the beginning
		// (as Onigmo's left_adjust_char_head).
		i := pos
		for i > 0 && s[i] >= 0xa1 && s[i] <= 0xfe {
			i--
		}
		for i < pos {
			i += eucJPCharLen(s, i)
		}
		return i == pos
	case "Shift_JIS", "Windows-31J", "CP932", "SJIS":
		// Only a lead byte begins a two-byte character, so the byte after
		// one that cannot be a lead starts a character.
		i := pos
		for i > 0 && sjisLead(s[i-1]) {
			i--
		}
		for i < pos {
			i += sjisCharLen(s, i)
		}
		return i == pos
	}
	return true
}

func (sc *scanner) sliceRubyChecked(mrb *rt.MrbState, sv rt.Value, start, length int) rt.Value {
	n := len(view(mrb, sv))
	if start < 0 || start > n {
		return mrb.NilValue()
	}
	if length < 0 {
		length = 0
	}
	if length > n-start {
		length = n - start
	}
	res, err := mrb.StrByteSubseq(sv, start, length)
	if err != nil {
		return mrb.NilValue()
	}
	// On standalone, mrb_str_byte_subseq preserves only the binary flag, not
	// core_ext's tagged encoding (US-ASCII, EUC-JP, UTF-16LE, etc.).
	if !rt.Pure && rt.StrEncoded(sv) {
		if enc, err := rt.Funcall(mrb, sv, "encoding"); err == nil && !enc.IsNil() {
			_, _ = rt.Funcall(mrb, res, "force_encoding", enc)
		}
	}
	return res
}

func (sc *scanner) sliceRuby(mrb *rt.MrbState, sv rt.Value, start, length int) rt.Value {
	n := len(view(mrb, sv))
	if start < 0 {
		start = 0
	}
	if start > n {
		start = n
	}
	if length < 0 {
		length = 0
	}
	if length > n-start {
		length = n - start
	}
	res, err := mrb.StrByteSubseq(sv, start, length)
	if err != nil {
		return mrb.NilValue()
	}
	if !rt.Pure && rt.StrEncoded(sv) {
		if enc, err := rt.Funcall(mrb, sv, "encoding"); err == nil && !enc.IsNil() {
			_, _ = rt.Funcall(mrb, res, "force_encoding", enc)
		}
	}
	return res
}

func toStrArg(mrb *rt.MrbState, v rt.Value) (rt.Value, error) {
	if v.IsString() {
		return v, nil
	}
	if mrb.RespondTo(v, mrb.Intern("to_str")) {
		sv, err := rt.Funcall(mrb, v, "to_str")
		if err != nil {
			return mrb.NilValue(), err
		}
		if sv.IsString() {
			return sv, nil
		}
	}
	name := mrb.ClassOf(v).Name()
	if v.IsNil() {
		name = "nil"
	}
	return mrb.NilValue(), rt.ETypeError("no implicit conversion of %s into String", name)
}

func hexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func toIntArg(mrb *rt.MrbState, v rt.Value) (int, error) {
	if v.IsInt() {
		return int(v.Int64()), nil
	}
	if v.Type() == rt.MrbTTBigInt {
		n, err := mrb.AsInt64(v)
		return int(n), err
	}
	if mrb.RespondTo(v, mrb.Intern("to_int")) {
		iv, err := rt.Funcall(mrb, v, "to_int")
		if err != nil {
			return 0, err
		}
		if iv.IsInt() || iv.Type() == rt.MrbTTBigInt {
			n, err := mrb.AsInt64(iv)
			return int(n), err
		}
		return 0, rt.ETypeError("can't convert into Integer")
	}
	name := mrb.ClassOf(v).Name()
	if v.IsNil() {
		name = "nil"
	}
	return 0, rt.ETypeError("no implicit conversion of %s into Integer", name)
}

// startsWithDigit reports whether String#to_i(base) finds a digit in s, which
// tells a 0 from no number (integer_at)
func startsWithDigit(s string, base int) bool {
	s = strings.TrimLeft(s, " \t\n\v\f\r")
	if s != "" && (s[0] == '-' || s[0] == '+') {
		s = s[1:]
	}
	if s == "" {
		return false
	}
	if s[0] == '0' { // of a prefix or a digit itself
		return true
	}
	if base <= 0 {
		base = max(10, -base)
	}
	c, d := s[0]|0x20, 99
	switch {
	case s[0] >= '1' && s[0] <= '9':
		d = int(s[0] - '0')
	case c >= 'a' && c <= 'z':
		d = int(c-'a') + 10
	}
	return d < base
}

func initStrscan(mrb *rt.MrbState) any {
	cls := rb.DataClass(mrb.DefineClass("StringScanner", mrb.ObjectClass()))
	ver := mrb.StrNew("3.2.1")
	mrb.ObjFreeze(ver)
	mrb.ConstSet(cls, mrb.Intern("Version"), ver)
	id := mrb.StrNew("$Id$")
	mrb.ObjFreeze(id)
	mrb.ConstSet(cls, mrb.Intern("Id"), id)
	errCls := mrb.DefineClassUnder(cls, "Error", mrb.ExcGet("StandardError"))

	cls.DefineClassMethodV("must_C_version", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		return self
	}, mrb.ArgsNone())

	checkSC := func(mrb *rt.MrbState, self rt.Value) *scanner {
		sc, _ := rb.Get[*scanner](mrb, self)
		if sc == nil {
			sc = &scanner{}
			rb.Set(mrb, self, sc)
		}
		return sc
	}

	requireSC := func(mrb *rt.MrbState, self rt.Value) (*scanner, rt.Value, bool) {
		sc, _ := rb.Get[*scanner](mrb, self)
		if sc == nil || !sc.strVal.IsString() {
			mrb.Raise(mrb.EArgumentError(), "uninitialized StringScanner object")
			return nil, mrb.NilValue(), false
		}
		return sc, sc.strVal, true
	}

	cls.DefineMethodV("initialize", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		args := mrb.GetArgs()
		sv, err := toStrArg(mrb, args.Item(0))
		if err != nil {
			return mrb.RaiseError(err)
		}
		fixed := false
		if kw := mrb.KeywordArgs().Value(); !kw.IsNil() && kw.IsHash() {
			keys, err := rt.Funcall(mrb, kw, "keys")
			if err == nil && keys.Type() == rt.MrbTTArray {
				fixedSym := mrb.Intern("fixed_anchor")
				ks := rt.RArraySlice(keys)
				for i := 0; i < len(ks); i++ {
					k := ks[i]
					if k.IsSymbol() && k.Symbol() == fixedSym {
						if fv, err2 := rt.Funcall(mrb, kw, "[]", k); err2 == nil && !fv.IsNil() {
							fixed = fv.Bool()
						}
					} else {
						if ks, err2 := rt.Funcall(mrb, k, "inspect"); err2 == nil && ks.IsString() {
							return mrb.Raise(mrb.EArgumentError(), "unknown keyword: "+ks.String())
						}
						return mrb.Raise(mrb.EArgumentError(), "unknown keyword")
					}
				}
			}
		}
		sc := &scanner{strVal: sv, fixedAnchor: fixed}
		rb.Set(mrb, self, sc)
		mrb.SetIV(self, "@string", sv)
		return self
	}, mrb.ArgsArg(1, 1)|mrb.ArgsKey(0, 1))

	cls.DefineMethodV("initialize_copy", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		otherVal := mrb.GetArgsFirst()
		other := checkSC(mrb, otherVal)
		cp := new(scanner)
		*cp = *other
		cp.strVal = mrb.GetIV(otherVal, "@string")
		cp.loc = append([]int(nil), other.loc...)
		rb.Set(mrb, self, cp)
		mrb.SetIV(self, "@string", cp.strVal)
		return self
	}, mrb.ArgsReq(1))

	cls.DefineMethodV("fixed_anchor?", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		return mrb.BoolValue(checkSC(mrb, self).fixedAnchor)
	}, mrb.ArgsNone())

	cls.DefineMethodV("string", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		_, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		return sv
	}, mrb.ArgsNone())

	cls.DefineMethodV("string=", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		arg := mrb.GetArgsFirst()
		sv, err := toStrArg(mrb, arg)
		if err != nil {
			return mrb.RaiseError(err)
		}
		sc := checkSC(mrb, self)
		sc.strVal = sv
		sc.pos = 0
		sc.clearMatch()
		mrb.SetIV(self, "@string", sv)
		return sv
	}, mrb.ArgsReq(1))

	concatFn := func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		_, cur, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		sv, err := toStrArg(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		if _, err := rt.Funcall(mrb, cur, "<<", sv); err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}
	cls.DefineMethod("concat", concatFn, mrb.ArgsReq(1))
	cls.DefineAlias("<<", "concat")

	posFn := func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		sc, _, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		return rt.MrbFixnumValue(sc.pos)
	}
	cls.DefineMethod("pos", posFn, mrb.ArgsNone())
	cls.DefineAlias("pointer", "pos")

	setPosFn := func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		n, err := toIntArg(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		total := len(view(mrb, sv))
		if n < 0 {
			n += total
		}
		if n < 0 || n > total {
			return mrb.Raise(mrb.ERangeError(), "index out of range")
		}
		sc.pos = n
		return rt.MrbFixnumValue(n)
	}
	cls.DefineMethod("pos=", setPosFn, mrb.ArgsReq(1))
	cls.DefineAlias("pointer=", "pos=")

	cls.DefineMethodV("charpos", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		s := view(mrb, sv)
		p := sc.pos
		if p > len(s) {
			p = len(s)
		}
		if isUTF8Like(sv) {
			return rt.MrbFixnumValue(utf8.RuneCountInString(s[:p]))
		}
		enc := valEncName(mrb, sv)
		if enc == "ASCII-8BIT" || enc == "BINARY" {
			return rt.MrbFixnumValue(p)
		}
		prefix := sc.sliceRuby(mrb, sv, 0, p)
		sz, err := rt.Funcall(mrb, prefix, "size")
		if err != nil {
			return rt.MrbFixnumValue(p)
		}
		return sz
	}, mrb.ArgsNone())

	cls.DefineMethodV("reset", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, _, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		sc.pos = 0
		sc.clearMatch()
		return self
	}, mrb.ArgsNone())

	termFn := func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		sc.pos = len(view(mrb, sv))
		sc.clearMatch()
		return self
	}
	cls.DefineMethod("terminate", termFn, mrb.ArgsNone())

	cls.DefineMethodV("unscan", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, _, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		if !sc.matched {
			return mrb.Raise(errCls, "unscan failed: previous match record not exist")
		}
		sc.pos = sc.prev
		sc.clearMatch()
		return self
	}, mrb.ArgsNone())

	eosFn := func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		return mrb.BoolValue(sc.pos >= len(view(mrb, sv)))
	}
	cls.DefineMethod("eos?", eosFn, mrb.ArgsNone())

	cls.DefineMethodV("rest?", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		return mrb.BoolValue(sc.pos < len(view(mrb, sv)))
	}, mrb.ArgsNone())

	cls.DefineMethodV("rest", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		s := view(mrb, sv)
		if sc.pos >= len(s) {
			return sc.sliceRuby(mrb, sv, len(s), 0)
		}
		return sc.sliceRuby(mrb, sv, sc.pos, len(s)-sc.pos)
	}, mrb.ArgsNone())

	restSizeFn := func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		rem := len(view(mrb, sv)) - sc.pos
		if rem < 0 {
			rem = 0
		}
		return rt.MrbFixnumValue(rem)
	}
	cls.DefineMethod("rest_size", restSizeFn, mrb.ArgsNone())

	bolFn := func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		s := view(mrb, sv)
		if sc.pos > len(s) {
			return mrb.NilValue()
		}
		return mrb.BoolValue(sc.pos == 0 || s[sc.pos-1] == '\n')
	}
	cls.DefineMethod("beginning_of_line?", bolFn, mrb.ArgsNone())
	cls.DefineAlias("bol?", "beginning_of_line?")

	// Core zero-copy scan engine
	doScan := func(mrb *rt.MrbState, self rt.Value, pattern rt.Value, advance, returnString, anchored bool) rt.MrbValue {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		sc.clearMatch()
		s := view(mrb, sv)
		if sc.pos > len(s) {
			return mrb.NilValue()
		}
		utf8Like := isUTF8Like(sv)
		enc := "UTF-8"
		if !utf8Like {
			enc = valEncName(mrb, sv)
		}
		rest := s[sc.pos:]

		var offset, matchLen int
		var loc []int
		var base int

		// no match from within a character; UTF-16 and UTF-32 go with no
		// Regexp at all, which is the error below
		if !isAtCharBoundary(s, sc.pos, enc) && asciiCompatEncName(enc) {
			return mrb.NilValue()
		}

		if re, ok := mrb.Data(pattern).(*rbregexp.Regexp); ok && re != nil {
			sc.byRegexp = true
			sc.lastRe = re

			// Check subject validity (strscan.c / rb_reg_prepare_re raises ArgumentError on broken string).
			renc, fixedEnc := re.EncodingOf(mrb, pattern)
			valid, ascii := sc.subject(mrb, sv, s, enc, fixedEnc && renc != enc)
			if !valid {
				if utf8Like {
					enc = valEncName(mrb, sv)
				}
				return mrb.Raise(mrb.EArgumentError(), "invalid byte sequence in "+enc)
			}
			if renc != enc {
				if utf8Like {
					enc = valEncName(mrb, sv)
				}
				if renc != enc && (!asciiCompatEncName(enc) || !asciiCompatEncName(renc) || (fixedEnc && !ascii)) {
					return rb.Raise(mrb, "Encoding::CompatibilityError", "incompatible encoding regexp match (%s regexp with %s string)", encLabel(renc), encLabel(enc))
				}
			}

			// a scan at the position does not look for a match further on
			var found []int
			var err error
			if sc.fixedAnchor {
				if anchored {
					found, err = re.FindHereBytes(s, sc.pos, enc)
				} else {
					found, err = re.FindAtBytes(s, sc.pos, enc)
				}
				if err != nil {
					return mrb.RaiseError(err)
				}
				if len(found) < 2 {
					return mrb.NilValue()
				}
				offset = found[0] - sc.pos
				if offset < 0 {
					return mrb.NilValue()
				}
				matchLen = found[1] - found[0]
				base = 0
				loc = found
			} else {
				if anchored {
					found, err = re.FindHereBytes(rest, 0, enc)
				} else {
					found, err = re.FindAtBytes(rest, 0, enc)
				}
				if err != nil {
					return mrb.RaiseError(err)
				}
				if len(found) < 2 {
					return mrb.NilValue()
				}
				offset = found[0]
				matchLen = found[1] - found[0]
				base = sc.pos
				loc = found
			}
		} else {
			patVal, err := toStrArg(mrb, pattern)
			if err != nil {
				return mrb.RaiseError(err)
			}
			pat := view(mrb, patVal)
			if patVal != pattern {
				// Ruby ran (to_str); refresh sv/s/enc.
				sv = mrb.GetIV(self, "@string")
				s = view(mrb, sv)
				utf8Like = isUTF8Like(sv)
				if utf8Like {
					enc = "UTF-8"
				} else {
					enc = valEncName(mrb, sv)
				}
			}
			patUTF8Like := isUTF8Like(patVal)
			needCompat := !utf8Like || !patUTF8Like || !isASCIIString(pat)
			if needCompat {
				if utf8Like {
					enc = valEncName(mrb, sv)
				}
				penc := valEncName(mrb, patVal)
				// An ASCII only pattern goes with any ASCII compatible String;
				// Encoding.compatible? would read all of the String to say so.
				if enc != penc && !(asciiCompatEncName(enc) && asciiCompatEncName(penc) && isASCIIString(pat)) {
					if encCls := mrb.ClassGet("Encoding"); !encCls.IsNil() {
						if compat, err := rt.Funcall(mrb, encCls.Value(), "compatible?", sv, patVal); err == nil && compat.IsNil() {
							return rb.Raise(mrb, "Encoding::CompatibilityError", "incompatible character encodings: %s and %s", encLabel(enc), encLabel(penc))
						}
					}
					s = sc.rawString(mrb, self) // again: Ruby ran
				}
			}
			if sc.pos > len(s) {
				return mrb.NilValue()
			}
			rest = s[sc.pos:]
			if len(rest) < len(pat) {
				return mrb.NilValue()
			}
			if anchored {
				if !strings.HasPrefix(rest, pat) {
					return mrb.NilValue()
				}
				offset = 0
			} else {
				scanFrom := 0
				idx := -1
				for scanFrom <= len(rest)-len(pat) {
					found := strings.Index(rest[scanFrom:], pat)
					if found < 0 {
						break
					}
					cand := scanFrom + found
					if isAtCharBoundary(rest, cand, enc) {
						idx = cand
						break
					}
					scanFrom = cand + 1
				}
				if idx < 0 {
					return mrb.NilValue()
				}
				offset = idx
			}
			matchLen = len(pat)
			base = sc.pos
			sc.locBuf[0] = offset
			sc.locBuf[1] = offset + matchLen
			loc = sc.locBuf[:2]
		}

		sc.prev = sc.pos
		sc.matched = true
		sc.matchBase = base
		sc.loc = loc

		consumed := offset + matchLen
		if advance {
			sc.pos += consumed
		}
		if returnString {
			return sc.sliceRubyChecked(mrb, sv, sc.prev, consumed)
		}
		return rt.MrbFixnumValue(consumed)
	}

	defineScanOp := func(name string, advance, returnString, anchored bool) {
		cls.DefineMethod(name, func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			return doScan(mrb, self, mrb.GetArgsFirst(), advance, returnString, anchored)
		}, mrb.ArgsReq(1))
	}
	defineScanOp("scan", true, true, true)
	defineScanOp("match?", false, false, true)
	defineScanOp("skip", true, false, true)
	defineScanOp("check", false, true, true)
	defineScanOp("scan_until", true, true, false)
	defineScanOp("exist?", false, false, false)
	defineScanOp("skip_until", true, false, false)
	defineScanOp("check_until", false, true, false)

	cls.DefineMethod("scan_full", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		a := mrb.GetArgs()
		return doScan(mrb, self, a.Item(0), a.Item(1).Bool(), a.Item(2).Bool(), true)
	}, mrb.ArgsReq(3))

	cls.DefineMethod("search_full", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		a := mrb.GetArgs()
		return doScan(mrb, self, a.Item(0), a.Item(1).Bool(), a.Item(2).Bool(), false)
	}, mrb.ArgsReq(3))

	// Single char / byte helpers
	cls.DefineMethodV("getch", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		sc.clearMatch()
		s := view(mrb, sv)
		if sc.pos >= len(s) {
			return mrb.NilValue()
		}
		clen := 1
		if isUTF8Like(sv) {
			clen = utf8CharLen(s, sc.pos)
		} else {
			enc := valEncName(mrb, sv)
			if enc == "EUC-JP" || enc == "eucJP" {
				clen = eucJPCharLen(s, sc.pos)
			} else if enc == "Shift_JIS" || enc == "Windows-31J" || enc == "CP932" || enc == "SJIS" {
				clen = sjisCharLen(s, sc.pos)
			} else if enc != "ASCII-8BIT" && enc != "BINARY" && enc != "US-ASCII" {
				// Delegate multi-byte legacy encodings to Encoding::Converter.__char_len if available
				convCls := rb.ClassPath(mrb, "Encoding::Converter")
				if !convCls.IsNil() && mrb.RespondTo(convCls.Value(), mrb.Intern("__char_len")) {
					if lv, err := rt.Funcall(mrb, convCls.Value(), "__char_len", sv, rt.MrbFixnumValue(sc.pos), mrb.StrNew(enc)); err == nil && lv.IsInt() && rt.MrbFixnum(lv) > 0 {
						clen = rt.MrbFixnum(lv)
					}
				}
			}
		}
		if sc.pos+clen > len(s) {
			clen = len(s) - sc.pos
		}
		sc.prev = sc.pos
		sc.matched = true
		sc.matchBase = sc.pos
		sc.locBuf[0] = 0
		sc.locBuf[1] = clen
		sc.loc = sc.locBuf[:2]
		sc.pos += clen
		return sc.sliceRubyChecked(mrb, sv, sc.prev, clen)
	}, mrb.ArgsNone())

	getByteFn := func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		sc.clearMatch()
		s := view(mrb, sv)
		if sc.pos >= len(s) {
			return mrb.NilValue()
		}
		sc.prev = sc.pos
		sc.matched = true
		sc.matchBase = sc.pos
		sc.locBuf[0] = 0
		sc.locBuf[1] = 1
		sc.loc = sc.locBuf[:2]
		sc.pos++
		return sc.sliceRubyChecked(mrb, sv, sc.prev, 1)
	}
	cls.DefineMethod("get_byte", getByteFn, mrb.ArgsNone())

	cls.DefineMethodV("scan_byte", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		sc.clearMatch()
		s := view(mrb, sv)
		if sc.pos >= len(s) {
			return mrb.NilValue()
		}
		b := s[sc.pos]
		sc.prev = sc.pos
		sc.matched = true
		sc.matchBase = sc.pos
		sc.locBuf[0] = 0
		sc.locBuf[1] = 1
		sc.loc = sc.locBuf[:2]
		sc.pos++
		return rt.MrbFixnumValue(int(b))
	}, mrb.ArgsNone())

	cls.DefineMethodV("peek_byte", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		s := view(mrb, sv)
		if sc.pos >= len(s) {
			return mrb.NilValue()
		}
		return rt.MrbFixnumValue(int(s[sc.pos]))
	}, mrb.ArgsNone())

	peekFn := func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		n, err := toIntArg(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		s := view(mrb, sv)
		// strscan_peek (strscan.c:1278): check EOS before negative length.
		if sc.pos >= len(s) {
			return sc.sliceRuby(mrb, sv, len(s), 0)
		}
		if n < 0 {
			return mrb.Raise(mrb.EArgumentError(), "negative string size (or size too big)")
		}
		return sc.sliceRuby(mrb, sv, sc.pos, n)
	}
	cls.DefineMethod("peek", peekFn, mrb.ArgsReq(1))

	cls.DefineMethod("scan_integer", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		base := 10
		if kw := mrb.KeywordArgs().Value(); !kw.IsNil() && kw.IsHash() {
			if bv, err := rt.Funcall(mrb, kw, "[]", mrb.SymbolValue(mrb.Intern("base"))); err == nil && !bv.IsNil() {
				if !bv.IsInt() || (bv.Int64() != 10 && bv.Int64() != 16) {
					return mrb.Raise(mrb.EArgumentError(), fmt.Sprintf("Unsupported integer base: %s, expected 10 or 16", mrb.String(bv)))
				}
				base = int(bv.Int64())
			}
		}
		sc.clearMatch()
		if !isUTF8Like(sv) {
			if enc, err := rt.Funcall(mrb, sv, "encoding"); err == nil {
				if ac, err2 := rt.Funcall(mrb, enc, "ascii_compatible?"); err2 == nil && !ac.Bool() {
					return rb.Raise(mrb, "Encoding::CompatibilityError", "ASCII incompatible encoding: %s", valEncName(mrb, sv))
				}
			}
		}
		s := view(mrb, sv)
		if sc.pos >= len(s) {
			return mrb.NilValue()
		}
		i := sc.pos
		if s[i] == '+' || s[i] == '-' {
			i++
		}
		if i >= len(s) {
			return mrb.NilValue()
		}
		// strscan_scan_base16_integer (strscan.c:1376): lowercase '0x' only.
		if base == 16 && i+2 < len(s) && s[i] == '0' && s[i+1] == 'x' && hexDigit(s[i+2]) {
			i += 2
		}
		digStart := i
		for i < len(s) {
			c := s[i]
			if base == 10 {
				if c >= '0' && c <= '9' {
					i++
					continue
				}
			} else if hexDigit(c) {
				i++
				continue
			}
			break
		}
		if i == digStart {
			return mrb.NilValue()
		}
		tok := s[sc.pos:i]
		sc.prev = sc.pos
		sc.matched = true
		sc.matchBase = sc.pos
		sc.locBuf[0] = 0
		sc.locBuf[1] = i - sc.pos
		sc.loc = sc.locBuf[:2]
		sc.pos = i
		// Strip optional 0x prefix for strconv / Ruby to_i
		cleanTok := tok
		if base == 16 {
			cleanTok = strings.Replace(cleanTok, "0x", "", 1)
		}
		if iv, err := strconv.ParseInt(cleanTok, base, 64); err == nil {
			return mrb.Int64Value(iv)
		}
		res, err := rt.Funcall(mrb, mrb.StrNew(tok), "to_i", rt.MrbFixnumValue(base))
		if err != nil {
			return mrb.RaiseError(err)
		}
		return res
	}, mrb.ArgsKey(0, 1))

	// Match data accessors
	cls.DefineMethodV("matched?", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, _, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		return mrb.BoolValue(sc.matched)
	}, mrb.ArgsNone())

	cls.DefineMethodV("matched", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		if !sc.matched || len(sc.loc) < 2 {
			return mrb.NilValue()
		}
		return sc.sliceRubyChecked(mrb, sv, sc.matchBase+sc.loc[0], sc.loc[1]-sc.loc[0])
	}, mrb.ArgsNone())

	cls.DefineMethodV("matched_size", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		if !sc.matched || len(sc.loc) < 2 {
			return mrb.NilValue()
		}
		// Clamped to string length as asserted by gem/strscan/strscan_test.go (shrunk 1..3).
		s := view(mrb, sv)
		start := sc.matchBase + sc.loc[0]
		end := sc.matchBase + sc.loc[1]
		if start < 0 || start > len(s) {
			return mrb.NilValue()
		}
		if end > len(s) {
			end = len(s)
		}
		if end < start {
			return rt.MrbFixnumValue(0)
		}
		return rt.MrbFixnumValue(end - start)
	}, mrb.ArgsNone())

	cls.DefineMethodV("pre_match", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		if !sc.matched || len(sc.loc) < 2 {
			return mrb.NilValue()
		}
		return sc.sliceRubyChecked(mrb, sv, 0, sc.matchBase+sc.loc[0])
	}, mrb.ArgsNone())

	cls.DefineMethodV("post_match", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		if !sc.matched || len(sc.loc) < 2 {
			return mrb.NilValue()
		}
		stop := sc.matchBase + sc.loc[1]
		total := len(view(mrb, sv))
		return sc.sliceRubyChecked(mrb, sv, stop, total-stop)
	}, mrb.ArgsNone())

	groupAt := func(mrb *rt.MrbState, sv rt.Value, sc *scanner, idx rt.Value) (rt.Value, error) {
		if !sc.matched {
			return mrb.NilValue(), nil
		}
		ng := len(sc.loc) / 2
		if idx.IsSymbol() || idx.IsString() {
			want := ""
			if idx.IsSymbol() {
				want = mrb.SymName(idx.Symbol())
			} else {
				want = idx.String()
			}
			names := sc.subexpNames()
			// Find last matching group name (Ruby semantics for duplicate names)
			foundIdx := -1
			for i := 1; i < len(names) && i < ng; i++ {
				if names[i] == want {
					foundIdx = i
				}
			}
			if foundIdx < 0 {
				return mrb.NilValue(), rt.EIndexError("undefined group name reference: %s", want)
			}
			// Pick last participating match with this name, or nil
			for i := len(names) - 1; i >= 1; i-- {
				if i < ng && names[i] == want && sc.loc[2*i] >= 0 {
					return sc.sliceRubyChecked(mrb, sv, sc.matchBase+sc.loc[2*i], sc.loc[2*i+1]-sc.loc[2*i]), nil
				}
			}
			return mrb.NilValue(), nil
		}
		i, err := toIntArg(mrb, idx)
		if err != nil {
			return mrb.NilValue(), err
		}
		if i < 0 {
			i += ng
		}
		if i < 0 || i >= ng {
			return mrb.NilValue(), nil
		}
		s, e := sc.loc[2*i], sc.loc[2*i+1]
		if s < 0 || e < 0 {
			return mrb.NilValue(), nil
		}
		return sc.sliceRubyChecked(mrb, sv, sc.matchBase+s, e-s), nil
	}

	cls.DefineMethodV("[]", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		v, err := groupAt(mrb, sv, sc, mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, mrb.ArgsReq(1))

	cls.DefineMethodV("integer_at", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		args := mrb.GetArgs()
		v, err := groupAt(mrb, sv, sc, args.Item(0))
		if err != nil {
			return mrb.RaiseError(err)
		}
		if v.IsNil() || !v.IsString() || len(v.String()) == 0 {
			return mrb.NilValue()
		}
		base := 10
		if args.Len() > 1 {
			b, bErr := toIntArg(mrb, args.Item(1))
			if bErr != nil {
				return mrb.RaiseError(bErr)
			}
			base = b
		}
		res, rErr := rt.Funcall(mrb, v, "to_i", rt.MrbFixnumValue(base))
		if rErr != nil {
			return mrb.RaiseError(rErr)
		}
		if res.IsInt() && res.Int() == 0 && !startsWithDigit(v.String(), base) {
			return mrb.NilValue()
		}
		return res
	}, mrb.ArgsArg(1, 1))

	cls.DefineMethodV("size", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc, _, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		if !sc.matched {
			return mrb.NilValue()
		}
		return rt.MrbFixnumValue(len(sc.loc) / 2)
	}, mrb.ArgsNone())

	cls.DefineMethod("captures", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		if !sc.matched {
			return mrb.NilValue()
		}
		ng := len(sc.loc) / 2
		ary := mrb.AryNewCapa(ng - 1)
		for i := 1; i < ng; i++ {
			s, e := sc.loc[2*i], sc.loc[2*i+1]
			if s < 0 || e < 0 {
				mrb.AryPush(ary, mrb.NilValue())
			} else {
				mrb.AryPush(ary, sc.sliceRubyChecked(mrb, sv, sc.matchBase+s, e-s))
			}
		}
		return ary
	}, mrb.ArgsNone())

	cls.DefineMethod("values_at", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		if !sc.matched {
			return mrb.NilValue()
		}
		args := mrb.GetArgs().Slice()
		ary := mrb.AryNewCapa(len(args))
		for _, a := range args {
			v, err := groupAt(mrb, sv, sc, a)
			if err != nil {
				return mrb.RaiseError(err)
			}
			mrb.AryPush(ary, v)
		}
		return ary
	}, mrb.ArgsAny())

	cls.DefineMethod("named_captures", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		sc, sv, ok := requireSC(mrb, self)
		if !ok {
			return mrb.NilValue()
		}
		h := mrb.HashNew()
		// strscan_named_captures (strscan.c:2243): iterate p->regex even when !matched.
		names := sc.subexpNames()
		if !sc.byRegexp || len(names) == 0 {
			return h
		}
		ng := len(sc.loc) / 2
		for i := 1; i < len(names); i++ {
			if names[i] == "" {
				continue
			}
			key := mrb.StrNew(names[i])
			if sc.matched && i < ng {
				s, e := sc.loc[2*i], sc.loc[2*i+1]
				if s >= 0 && e >= 0 {
					mrb.HashSet(h, key, sc.sliceRubyChecked(mrb, sv, sc.matchBase+s, e-s))
					continue
				}
			}
			if !mrb.HashKeyP(h, key) {
				mrb.HashSet(h, key, mrb.NilValue())
			}
		}
		return h
	}, mrb.ArgsNone())

	cls.DefineMethodV("inspect", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		sc := checkSC(mrb, self)
		cname := mrb.ClassOf(self).Name()
		if !mrb.GetIV(self, "@string").IsString() {
			return mrb.StrNew(fmt.Sprintf("#<%s (uninitialized)>", cname))
		}
		s := sc.rawString(mrb, self)
		if sc.pos >= len(s) {
			return mrb.StrNew(fmt.Sprintf("#<%s fin>", cname))
		}
		after, before := s[sc.pos:], s[:sc.pos]
		if len(after) > 5 {
			after = after[:5] + "..."
		}
		if len(before) > 5 {
			before = "..." + before[len(before)-5:]
		}
		afterQ, _ := rt.Funcall(mrb, mrb.StrNew(after), "dump")
		if sc.pos == 0 {
			return mrb.StrNew(fmt.Sprintf("#<%s 0/%d @ %s>", cname, len(s), afterQ.String()))
		}
		beforeQ, _ := rt.Funcall(mrb, mrb.StrNew(before), "dump")
		return mrb.StrNew(fmt.Sprintf("#<%s %d/%d %s @ %s>", cname, sc.pos, len(s), beforeQ.String(), afterQ.String()))
	}, mrb.ArgsNone())

	return nil
}
