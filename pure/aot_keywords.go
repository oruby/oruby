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
	if c := &idiomFns[entry.idiom]; entry.idiom != 0 && c.fnKw != nil && len(vals) == int(c.kwArgs) && len(pairs) == 2 && blk.IsNil() &&
		(fcall || entry.vis == VisPublic) {
		arg := undefValue
		if len(vals) == 1 {
			arg = vals[0]
		}
		if res, ok := c.fnKw(mrb, recv, arg, pairs[0], pairs[1]); ok {
			if mrb.exc != nil {
				return nilValue, mrb.AotErr()
			}
			return res, nil
		}
		entry = mrb.aotLookupIC(ic, cls, mid) // Ruby ran: the site may be another's
	} else if entry.idiom != 0 && c.fnPairs != nil && blk.IsNil() && (fcall || entry.vis == VisPublic) {
		if res, ok := c.fnPairs(mrb, recv, vals, pairs); ok {
			if mrb.exc != nil {
				return nilValue, mrb.AotErr()
			}
			return res, nil
		}
		entry = mrb.aotLookupIC(ic, cls, mid)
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
		if am := entry.m.aot; am != nil && strings.Contains(am.params, "keyrest") {
			mrb.callProfShape(mrb.ClassOf(recv), mid, callProfKwRest)
		}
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
	mrb.exc = mrb.errExc(mrb.errorf(mrb.argumentError, "%s", keywordsMessage("unknown", unknown)))
}

// keywordsMessage is CRuby's "unknown keyword: :a", "missing keywords: :a, :b".
func keywordsMessage(what string, keys []string) string {
	s := ""
	if len(keys) != 1 {
		s = "s"
	}
	return what + " keyword" + s + ": " + strings.Join(keys, ", ")
}

func (mrb *MrbState) keywordsExc(what string, keys []Value) Value {
	names := make([]string, len(keys))
	for i, k := range keys {
		names[i] = mrb.inspectString(k)
	}
	return mrb.newExc(mrb.argumentError, keywordsMessage(what, names))
}

func (mrb *MrbState) unknownKeywords(keys []Value) *RBasic {
	return mrb.keywordsExc("unknown", keys).basic()
}

func hashKeysOf(h Value) []Value {
	var keys []Value
	h.hash().each(func(k, _ Value) bool {
		keys = append(keys, k)
		return true
	})
	return keys
}

// missingKeywords is the error of OP_KARG for k, the first required keyword
// the frame's call did not pass: it names all of them.
func (mrb *MrbState) missingKeywords(ci *CallInfo, ir *Irep, k Value) *RBasic {
	kd := nilValue
	if pos := enterKwpos(ir); ci.nkw == 0 && ci.base+pos < len(mrb.c.stack) {
		kd = mrb.c.stack[ci.base+pos]
	}
	missing := []Value{k}
	from := false
	for _, name := range requiredKeywords(mrb, ir) {
		if name == k {
			from = true
			continue
		}
		if !from {
			continue // taken before k
		}
		has := false
		if ci.nkw > 0 {
			has = ci.kwFind(name) >= 0
		} else if kd.Type() == MrbTTHash {
			_, has = kd.hash().get(mrb, name)
		}
		if !has {
			missing = append(missing, name)
		}
	}
	return mrb.keywordsExc("missing", missing).basic()
}

// AotMissingKw completes the error of a compiled method's OP_KARG: declared are
// the required keywords from the missing one on.
func (mrb *MrbState) AotMissingKw(pairs []Value, hash Value, declared []MrbSym) {
	mrb.exc = nil // #inspect below runs without it
	var missing []Value
	for _, sym := range declared {
		k := SymbolValue(sym)
		has := AotKwIndex(pairs, sym) >= 0
		if !has && hash.Type() == MrbTTHash {
			_, has = hash.hash().get(mrb, k)
		}
		if !has {
			missing = append(missing, k)
		}
	}
	mrb.exc = mrb.keywordsExc("missing", missing).basic()
}

// AotEnterKwErr completes the count error of AotEnter with the method's
// required keywords.
func (mrb *MrbState) AotEnterKwErr(err error, required []MrbSym) error {
	_, count, ok := strings.Cut(err.Error(), "wrong number of arguments (")
	if !ok {
		return err
	}
	count, _, _ = strings.Cut(count, ")")
	mrb.exc = nil
	return mrb.AotSetExc(mrb.newExc(mrb.argumentError, "wrong number of arguments ("+count+mrb.requiredNote(required)+")"))
}

// requiredNote is the end of such an error: "; required keyword: a".
func (mrb *MrbState) requiredNote(required []MrbSym) string {
	names := make([]string, len(required))
	for i, k := range required {
		names[i] = mrb.Name(k)
	}
	s := ""
	if len(names) > 1 {
		s = "s"
	}
	return "; required keyword" + s + ": " + strings.Join(names, ", ")
}

// AotNoKwErr is the error of a compiled method with **nil whose AotEnter
// found a wrong count: keywords are the error if the call passed some.
func (mrb *MrbState) AotNoKwErr(err error, args []Value) error {
	if n := len(args); n > 0 && mrb.aot.enterKw && args[n-1].Type() == MrbTTHash {
		mrb.AotNoKeywords()
		return mrb.AotErr()
	}
	return err
}

// AotNoKeywords raises for keywords given to a method with **nil.
func (mrb *MrbState) AotNoKeywords() {
	mrb.exc = mrb.newExc(mrb.argumentError, "no keywords accepted").basic()
}

// requiredKeywords are the Symbols of a method's required keywords.
func requiredKeywords(mrb *MrbState, ir *Irep) []Value {
	var out []Value
	keyreq := SymbolValue(mrb.Intern("keyreq"))
	for _, kv := range irepKeywords(mrb, ir, 1<<30) {
		if a := kv.ary().slice(); a[0] == keyreq {
			out = append(out, a[1])
		}
	}
	return out
}

// irepNoKeywords reports whether the method or block is declared with **nil.
func irepNoKeywords(mrb *MrbState, ir *Irep) bool {
	i := enterKwpos(ir) - 1
	return i < len(ir.Lv) && mrb.Name(ir.Lv[i]) == "**nil"
}
