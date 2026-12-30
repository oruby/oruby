//go:build !oruby_pure

package regexp

import rt "github.com/oruby/oruby/rt"

// markNative gives self, a Regexp of r, the hidden ivar __oruby_rx that the
// C front ends (gem/regexp/full/native_fast.c) match with: the native
// pattern, when matching it as is answers what the Go methods would. That is
// a regexp of the native engine with no timeout of its own, no
// source rewritten for a legacy encoding, and no fixed encoding but UTF-8
// (an ASCII source is US-ASCII, which matchEncoding treats as UTF-8 here);
// any other has the ivar removed. A /n regexp answers for ASCII only subjects
// this way (it warns about others): the pointer's low bit says so. The pattern lives as long as r, which self
// holds.
func markNative(mrb *rt.MrbState, self rt.Value, r *Regexp) {
	key := mrb.Intern("__oruby_rx")
	var p uintptr
	if ne, ok := r.engine.(NativeEngine); ok && nativeInstall != nil &&
		r.timeout == 0 && r.pattern == "" &&
		(r.enc == "" || r.enc == "UTF-8" || r.enc == "US-ASCII" && r.options&FixedEncoding == 0) {
		p = ne.NativePattern()
		if p != 0 && r.options&NoEncoding != 0 {
			p |= 1
		}
	}
	if p == 0 {
		if !mrb.IVGet(self, key).IsNil() {
			mrb.IVRemove(self, key)
		}
		return
	}
	_ = mrb.IVSet(self, key, mrb.CPtrValue(p))
}

// installNativeFast keeps the Go methods the C front ends stand for as
// __oruby_rx_slow_<name> and __oruby_md_slow_<name>, which they go on to for
// what they do not answer, and installs them.
func installNativeFast(mrb *rt.MrbState, rx, str rt.RClass) {
	if nativeInstall == nil {
		return
	}
	rx.DefineAlias("__oruby_rx_slow_match_p", "match?")
	rx.DefineAlias("__oruby_rx_slow_starts", "__starts?")
	rx.DefineAlias("__oruby_rx_slow_eqtilde", "=~")
	rx.DefineAlias("__oruby_rx_slow_eqq", "===")
	rx.DefineAlias("__oruby_rx_slow_match", "match")
	str.DefineAlias("__oruby_rx_slow_match_p", "match?")
	str.DefineAlias("__oruby_rx_slow_eqtilde", "=~")
	str.DefineAlias("__oruby_rx_slow_match", "match")
	md := mrb.ClassGet("MatchData")
	md.DefineAlias("__oruby_md_slow_aref", "[]")
	md.DefineAlias("__oruby_md_slow_group", "__group")
	md.DefineAlias("__oruby_md_slow_pre_match", "pre_match")
	md.DefineAlias("__oruby_md_slow_post_match", "post_match")
	str.DefineAlias("__oruby_rx_slow_sub", "sub")
	str.DefineAlias("__oruby_rx_slow_gsub", "gsub")
	str.DefineAlias("__oruby_rx_slow_scan", "scan")
	str.DefineAlias("__oruby_rx_slow_split", "split")
	rx.DefineClassMethod("__oruby_join_pieces", joinPieces, mrb.ArgsReq(2))
	nativeInstall(mrb.State())
}

// joinPieces is Regexp.__oruby_join_pieces(subject, pieces): the C sub and
// gsub (native_fast.c) hand over their result once a replacement came in an
// encoding of its own, the Strings in order, to be joined as encBuf does
// (MRI's rb_enc_cr_str_buf_cat)
func joinPieces(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	b := encBuf{enc: strEnc(mrb, args.Item(0)), ascii: true}
	for _, piece := range rt.RArraySlice(args.Item(1)) {
		s := mrb.String(piece)
		if exc := b.add(mrb, s, valueEnc(mrb, piece, s)); exc != nil {
			return exc
		}
	}
	return b.result(mrb)
}

// Pending match kinds (native_fast.c): which method matched, for what the
// MatchData carries; pendingNamed is or-ed in for a regexp with named groups
const (
	pendingStrEqTilde = iota
	pendingRxEqTilde
	pendingRxEqq

	pendingKind  = 0xf
	pendingNamed = 0x10
)

// materializeMatch gives a MatchData the C front ends made (native_fast.c)
// its Go MatchData, from the pending match in its hidden ivar __oruby_md:
// [kind, regexp, subject, begin0, end0, begin1, ...], the subject a copy
// taken at the match. It is the one the Go method would have made:
// each gives it the subject's encoding, but === UTF-8 for one that is not
// BINARY (matchEncoding's answer for such a subject). nil for any other object.
func materializeMatch(mrb *rt.MrbState, md rt.Value) *MatchData {
	if !md.IsData() {
		return nil
	}
	items := rt.RArraySlice(mrb.IVGet(md, mrb.Intern("__oruby_md")))
	if len(items) < 3 {
		return nil
	}
	kind := rt.MrbFixnum(items[0]) & pendingKind
	reValue, str := items[1], items[2]
	re := regexpOf(mrb, reValue)
	if re == nil || !str.IsString() {
		return nil
	}
	result := make([]int, len(items)-3)
	for i := range result {
		result[i] = rt.MrbFixnum(items[3+i])
	}
	m := NewMatchData(re, mrb.String(str), result, 0)
	switch kind {
	case pendingRxEqq:
		m.enc = "UTF-8"
		if rt.StrEncoded(str) {
			m.enc = encName(mrb, strEnc(mrb, str))
		}
	case pendingRxEqTilde:
		m.enc = matchDataEnc(mrb, str, "UTF-8")
	default:
		m.enc = encName(mrb, strEnc(mrb, str))
	}
	mrb.DataSetInterface(md, m)
	return m
}

// strASCII reports whether the bytes s of v, a String in UTF-8, are all ASCII.
func strASCII(_ *rt.MrbState, _ rt.Value, s string) bool { return isASCII(s) }
