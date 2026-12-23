package pure

import (
	"slices"
	"strings"
)

// AotCallKeywordPairs sends literal keyword pairs. Methods compiled to read
// pairs can consume them directly. All other dispatch uses Ruby's keyword Hash.
func (mrb *MrbState) AotCallKeywordPairs(self, recv Value, mid MrbSym, args, pairs []Value, blk Value, fcall bool, ic *AotIC) (Value, error) {
	entry := mrb.aotLookupIC(ic, mrb.ClassOf(recv), mid)
	if am := entry.m.aot; am != nil && am.keywordPairs && !am.r2kw && (fcall || entry.vis == VisPublic) &&
		(blk.IsNil() || blk.Type() == MrbTTProc) && uniqueSymbolPairs(pairs) {
		// The generated prologue takes the pairs before it can run Ruby.
		if callProfEnabled {
			callProfNote("kw: literal pairs passed directly")
		}
		state := mrb.aot
		state.keywordPairCount = copy(state.keywordPairs[:], pairs)
		result, err := mrb.aotInvoke(recv, mid, entry.m, entry.owner, args, blk, false)
		state.clearKeywordPairs() // also clear on a stack-limit failure
		return result, err
	}
	kind := sendNormal
	if fcall {
		kind = sendSelf
	}
	if mrb.kwUnpackTarget(entry.m, kind) && (blk.IsNil() || blk.Type() == MrbTTProc) &&
		len(pairs) > 0 && len(pairs)%2 == 0 && len(pairs)/2 < callMaxArgs && uniqueSymbolPairs(pairs) {
		if callProfEnabled {
			callProfNote("kw: literal pairs unpacked into a VM frame")
		}
		return mrb.aotCallFramedKwPairs(recv, mid, entry.m, entry.owner, args, pairs, blk)
	}
	if callProfEnabled {
		callProfNote("kw: literal pairs built into a Hash")
		mrb.callProfShape(mrb.ClassOf(recv), mid, callProfKw)
	}
	hash := mrb.AotKwHash(pairs...)
	if mrb.exc != nil {
		return nilValue, mrb.AotErr()
	}
	if p := entry.m.Proc; p != nil && p.snapshot != nil && p.snapshot.spec != nil &&
		p.snapshot.acceptsKw && (fcall || entry.vis == VisPublic) &&
		(blk.IsNil() || blk.Type() == MrbTTProc) &&
		len(args) >= p.snapshot.minArity && len(args) <= p.snapshot.maxArity {
		var blkProc *RProc
		if blk.Type() == MrbTTProc {
			blkProc = blk.proc()
		}
		if val, ok := p.snapshot.spec(mrb, p, recv, args, hash, blkProc); ok {
			if mrb.exc != nil {
				return nilValue, mrb.AotErr()
			}
			return val, nil
		}
	}
	st := mrb.aot
	mark := len(st.argBuf)
	st.argBuf = append(st.argBuf, args...)
	st.argBuf = append(st.argBuf, hash)
	callArgs := st.argBuf[mark:len(st.argBuf):len(st.argBuf)]
	if entry.m.aot != nil && (fcall || entry.vis == VisPublic) {
		st.ownedKw = hash
	}
	res, err := mrb.aotDispatch(self, recv, mid, entry.m, entry.owner, callArgs, blk, fcall, true)
	st.ownedKw = nilValue
	st.release(mark)
	return res, err
}

func uniqueSymbolPairs(pairs []Value) bool {
	if len(pairs) == 0 || len(pairs)%2 != 0 || len(pairs) >= 2*callMaxArgs {
		return false
	}
	for i := 0; i < len(pairs); i += 2 {
		key := pairs[i]
		if !key.IsSym() {
			return false
		}
		for j := 0; j < i; j += 2 {
			if pairs[j].Identical(key) {
				return false
			}
		}
	}
	return true
}

// AotTakeKeywordPairs runs in the prologue of a compatible compiled method.
func (mrb *MrbState) AotTakeKeywordPairs(dst []Value) []Value {
	state := mrb.aot
	n := copy(dst, state.keywordPairs[:state.keywordPairCount])
	state.clearKeywordPairs()
	return dst[:n]
}

func (st *aotState) clearKeywordPairs() {
	clear(st.keywordPairs[:st.keywordPairCount])
	st.keywordPairCount = 0
}

func keywordPair(pairs []Value, sym MrbSym) (Value, bool) {
	key := SymbolValue(sym)
	for i := 0; i < len(pairs); i += 2 {
		if pairs[i].Identical(key) {
			return pairs[i+1], true
		}
	}
	return nilValue, false
}

func (mrb *MrbState) AotKeywordPairArg(pairs []Value, hash Value, sym MrbSym, n int) (Value, int) {
	if len(pairs) == 0 {
		return mrb.AotKArgN(hash, sym, n)
	}
	if v, ok := keywordPair(pairs, sym); ok {
		return v, n + 1
	}
	mrb.exc = mrb.errExc(mrb.errorf(mrb.argumentError, "missing keyword: %s", mrb.inspectString(SymbolValue(sym))))
	return nilValue, n
}

func (mrb *MrbState) AotKeywordPairPresent(pairs []Value, hash Value, sym MrbSym) Value {
	if len(pairs) == 0 {
		return mrb.AotKeyP(hash, sym)
	}
	_, ok := keywordPair(pairs, sym)
	return BoolValue(ok)
}

func (mrb *MrbState) AotKeywordPairsEnd(pairs []Value, hash Value, n int, declared []MrbSym) {
	if len(pairs) == 0 {
		if mrb.AotKwExtra(hash, n) {
			mrb.AotUnknownKw(hash, declared)
		}
		return
	}
	if len(pairs)/2 <= n {
		return
	}
	var unknown []string
	for i := 0; i < len(pairs); i += 2 {
		if k := pairs[i]; !slices.Contains(declared, k.Sym()) {
			unknown = append(unknown, mrb.inspectString(k))
		}
	}
	mrb.raiseUnknownKeywords(unknown)
}

func (mrb *MrbState) raiseUnknownKeywords(unknown []string) {
	msg := "unknown keyword: "
	if len(unknown) > 1 {
		msg = "unknown keywords: "
	}
	mrb.exc = mrb.errExc(mrb.errorf(mrb.argumentError, "%s", msg+strings.Join(unknown, ", ")))
}
