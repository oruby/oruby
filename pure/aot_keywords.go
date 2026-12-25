package pure

import (
	"slices"
	"strings"
	"unsafe"
)

// AotCallKw calls a method with literal keyword pairs (key, value, ...)
// after the positional arguments vals. A method compiled to read pairs
// gets them where they are, behind the arguments in the argument buffer;
// every other callee gets Ruby's keyword Hash.
func (mrb *MrbState) AotCallKw(self, recv Value, mid MrbSym, pairs []Value, blk Value, fcall bool, ic *AotIC, vals ...Value) (Value, error) {
	cls := icHeapClass(mrb, recv)
	if cls == nil {
		cls = mrb.ClassOf(recv)
	}
	entry := mrb.aotLookupIC(ic, cls, mid)
	if k := entry.erbKind; k >= erbAotViewT && k <= erbAotI18nTranslate && len(vals) == 1 && len(pairs) == 2 && blk.IsNil() &&
		(fcall || entry.vis == VisPublic) && mrb.trDefaultArg(pairs[0], pairs[1]) {
		if res, ok := mrb.trCall(recv, mid, vals[0], pairs[1], k <= erbAotViewTranslate); ok {
			if mrb.exc != nil {
				return nilValue, mrb.AotErr()
			}
			return res, nil
		}
	}
	if entry.erbKind == erbAotRelation+relFindTarget && len(vals) == 0 && len(pairs) == 2 && pairs[0] == mrb.rel.asyncKey && blk.IsNil() &&
		(fcall || entry.vis == VisPublic) {
		if res, ok := mrb.relFindTargetCall(recv, pairs[1]); ok {
			if mrb.exc != nil {
				return nilValue, mrb.AotErr()
			}
			return res, nil
		}
		entry = mrb.aotLookupIC(ic, cls, mid) // Ruby ran: the site may be another's
	}
	st := mrb.aot
	mark := len(st.argBuf)
	st.argBuf = append(st.argBuf, vals...)
	n := len(st.argBuf)
	if am := entry.m.aot; am != nil && am.keywordPairs && !am.r2kw && (fcall || entry.vis == VisPublic) &&
		(blk.IsNil() || blk.Type() == MrbTTProc) && (len(pairs) == 2 && pairs[0]&0xff == symTag || uniqueSymbolPairs(pairs)) {
		if callProfEnabled {
			callProfNote("kw: literal pairs passed directly")
		}
		if opStatEnabled {
			opStatPaths[pathKwDirect]++
		}
		cx := am.cx
		if am.needCtx {
			name := mid
			if entry.m.name != 0 {
				name = entry.m.name
			}
			cx = am.ctxFor(name, unsafe.Pointer(entry.owner))
		}
		if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
			if err := mrb.aotEnterSlow(st); err != nil {
				st.release(mark)
				return nilValue, err
			}
		}
		st.argBuf = append(st.argBuf, pairs...)
		buf := st.argBuf
		// the generated prologue takes them before anything else runs
		st.kwPairs = buf[n:len(buf):len(buf)]
		st.depth++
		res, err := am.fn(mrb, recv, buf[mark:n:n], blk, cx, nil)
		st.depth--
		st.release(mark)
		return res, err
	}
	res, err := mrb.aotCallKwSlow(self, recv, mid, entry, st.argBuf[mark:n:n], pairs, blk, fcall)
	st.release(mark)
	return res, err
}

// aotCallKwSlow is AotCallKw for a callee that takes no pairs.
func (mrb *MrbState) aotCallKwSlow(self, recv Value, mid MrbSym, entry *aotEntry, args, pairs []Value, blk Value, fcall bool) (Value, error) {
	if opStatEnabled {
		opStatPaths[pathKwOther]++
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

// AotTakeKeywordPairs runs in the prologue of a compatible compiled method:
// the pairs its call passed, valid while the method runs, or none.
func (mrb *MrbState) AotTakeKeywordPairs() []Value {
	st := mrb.aot
	if len(st.kwPairs) == 0 {
		return nil
	}
	p := st.kwPairs
	st.kwPairs = nil
	return p
}

// AotKwIndex is the index in pairs of the value for keyword sym, or -1.
func AotKwIndex(pairs []Value, sym MrbSym) int {
	key := SymbolValue(sym)
	for i := 1; i < len(pairs); i += 2 {
		if pairs[i-1] == key {
			return i
		}
	}
	return -1
}

func (mrb *MrbState) AotKeywordPairArg(pairs []Value, hash Value, sym MrbSym, n int) (Value, int) {
	if len(pairs) == 0 {
		return mrb.AotKArgN(hash, sym, n)
	}
	if i := AotKwIndex(pairs, sym); i >= 0 {
		return pairs[i], n + 1
	}
	mrb.exc = mrb.errExc(mrb.errorf(mrb.argumentError, "missing keyword: %s", mrb.inspectString(SymbolValue(sym))))
	return nilValue, n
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
