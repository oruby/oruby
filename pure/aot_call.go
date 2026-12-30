// Calls from compiled code: methods, super, blocks, inline caches, argument setup.
// Port of: none (oruby's goaot.go and goaot_fast.go over this runtime); argument layout as src/vm.c

package pure

import (
	"os"
	"unsafe"
)

// A call from compiled code looks the method up (behind the site's AotIC when
// it has one), checks visibility, and then:
//   - a compiled method: calls its Go function directly, no frame;
//   - a Go method taking these arguments: calls it frameless (framelessCall),
//     as the VM's fast call sites do;
//   - anything else (bytecode, a block, keywords, a Go method that inspects
//     its frame): pushes a frame entered from Go (cinfoDirect) and runs it,
//     as Funcall does.

// aotEntry is a cached method lookup: the method found for receiver class
// cls at cls.serial under name mid, and, when it is a compiled method that
// can be called directly (no per-call context), that method.
type aotEntry struct {
	cls    *RClass
	am     *aotMethod // m.aot when callable directly, else nil
	owner  *RClass
	m      Method
	serial uint32
	mid    MrbSym
	vis    uint8
	goArgc uint8 // bit n: a Go method that runs frameless with n (0..2) arguments
	idiom  uint8 // the catalog entry that stands in for m (idioms.go; 0 = none)
	// attrShape and attrIdx are set when m is an attr_reader or attr_writer
	// that ran on an object of that shape with the variable in slot attrIdx
	// (AotAttr0IC, AotAttr1IC)
	attrIdx   uint8
	attrShape uint32
	// captured is the variable the method returns (idiomCaptured)
	captured *Value
}

// capturedVar is the variable method m only returns: m is a define_method
// whose compiled block is `{ value }`. The variable stays where it is while
// the block lives: its env has escaped, so no other frame takes it.
func (m Method) capturedVar() *Value {
	if m.Proc == nil || m.Proc.aot == nil {
		return nil
	}
	bd := m.Proc.aot
	if bd.sig == nil || bd.sig.Capture == 0 || bd.env == nil || !bd.env.escaped || bd.sig.Capture > len(bd.env.R) {
		return nil
	}
	return &bd.env.R[bd.sig.Capture-1]
}

// pickCaptured recognizes the two methods a class_attribute reader consists
// of (ActiveSupport::ClassAttribute, but any code that does the same): the
// define_method of `{ value }`, and the method whose whole body is a call of
// such a method on self (`def name; __class_attr_name; end`), compiled or
// bytecode. A call
// without arguments then reads the variable. Both lookups are on e.cls, so
// e.serial covers them.
func (e *aotEntry) pickCaptured(mrb *MrbState) {
	if callProfEnabled || e.idiom != 0 || idiomsOff {
		return
	}
	if am := e.m.aot; am != nil {
		if am.body == AotBodySelfCall {
			m, _ := mrb.FindMethod(e.cls, am.bodyIV)
			if v := m.capturedVar(); v != nil {
				e.idiom, e.captured = idiomCaptured, v
			}
		}
		return
	}
	p := e.m.Proc
	v := e.m.capturedVar()
	if ir := p.irep; v == nil && ir != nil && len(ir.Iseq) <= 12 && len(ir.Reps) == 0 && len(ir.Catch) == 0 {
		ops, ok := rawInsns(ir)
		if ok && len(ops) > 0 && ops[0].Op == OpENTER && ops[0].A == 0 {
			ops = ops[1:]
		}
		if !ok || len(ops) != 2 || ops[0].Op != OpSSEND0 && (ops[0].Op != OpSSEND || ops[0].C != 0) || ops[1].Op != OpRETURN || ops[0].A != ops[1].A {
			return
		}
		m, _ := mrb.FindMethod(e.cls, ir.Syms[ops[0].B])
		v = m.capturedVar()
	}
	if v != nil {
		e.idiom, e.captured = idiomCaptured, v
	}
}

func (e *aotEntry) fill(mrb *MrbState, cls *RClass, mid MrbSym) {
	if opStatEnabled {
		opStatPaths[pathFill]++
	}
	m, owner := mrb.FindMethod(cls, mid)
	*e = aotEntry{cls: cls, serial: cls.serial, mid: mid, vis: m.Vis, m: m, owner: owner}
	e.idiom = mrb.pickIdiom(cls, mid, m)
	if m.Proc != nil || m.aot != nil && m.aot.body == AotBodySelfCall {
		e.pickCaptured(mrb)
	}
	if mrb.nurseryStart != 0 && (mrb.isNurseryVal(cls.val) ||
		(owner != nil && mrb.isNurseryVal(owner.val)) ||
		(m.Proc != nil && mrb.isNurseryVal(m.Proc.val))) {
		mrb.noteDirtyAotEntry(e)
	}
	if m.aot != nil && !m.aot.needCtx {
		e.am = m.aot
	} else if m.frameless() && m.flags&(methodFlagSend|methodFlagPublicSend) == 0 {
		for n := 0; n <= 2; n++ {
			if aspecFits(m.Aspec, n) {
				e.goArgc |= 1 << n
			}
		}
	}
}

// aotCallGoBlock is aotCallGo for an iterator (methodFlagFramelessBlock)
// with compiled block blk.
func (mrb *MrbState) aotCallGoBlock(fn MrbFuncV, recv Value, mid MrbSym, args []Value, blk Value) (Value, error) {
	if opStatEnabled {
		opStatPaths[pathCallGo]++
	}
	c := mrb.c
	saved := mrb.fl
	mrb.fl = framelessCall{c: c, ci: c.ci, args: args, blk: blk, mid: mid, active: true}
	res := mrb.callGo(fn, recv)
	mrb.fl = saved
	if mrb.exc != nil {
		return nilValue, mrb.AotErr()
	}
	return res, nil
}

// aotCallGo calls Go method fn frameless with args (in the argument buffer
// or the caller's own slice).
func (mrb *MrbState) aotCallGo(fn MrbFuncV, recv Value, mid MrbSym, args []Value) (Value, error) {
	if opStatEnabled {
		opStatPaths[pathCallGo]++
	}
	c := mrb.c
	saved := mrb.fl
	mrb.fl = framelessCall{c: c, ci: c.ci, args: args, mid: mid, active: true}
	res := mrb.callGo(fn, recv)
	mrb.fl = saved
	if mrb.exc != nil {
		return nilValue, mrb.AotErr()
	}
	return res, nil
}

// aotICExt holds the cold per-site caches (attr iv, Class#new init, const)
// allocated lazily only for sites that actually use them.
type aotICExt struct {
	ivc  ivCache        // attr_reader / attr_writer slot
	kind kindSite       // is_a? and Module#===: the last answer
	cc   aotConstEntry  // OpGETCONST inline cache
	mc   aotScopedConst // OpGETMCNST (Base::Name) inline cache
	// init and poly are apart, for the sites that need them: most have only
	// a constant or an attribute, and there are tens of thousands of sites.
	// init is, for Class#new, initialize of the class last made
	init *aotEntry
	// poly holds the lookups for further receiver classes of a site that
	// sees several (filled in turn, next): a polymorphic inline cache
	poly *[3]aotEntry
	next uint8
}

// AotIC is the inline cache of one call site (its name never changes).
type AotIC struct {
	aotEntry
	ext *aotICExt
}

func (ic *AotIC) ensureExt() *aotICExt {
	if ic.ext == nil {
		ic.ext = &aotICExt{}
	}
	return ic.ext
}

// aotInit returns the lookup of initialize for instances of klass, through
// the site's cache when it has one.
func (mrb *MrbState) aotInit(ic *AotIC, klass *RClass) *aotEntry {
	if ic == nil {
		return mrb.aotLookup(nil, klass, mrb.sym.initialize)
	}
	x := ic.ensureExt()
	if x.init == nil {
		x.init = &aotEntry{}
	}
	e := x.init
	if e.cls != klass || e.serial != klass.serial {
		e.fill(mrb, klass, mrb.sym.initialize)
	}
	return e
}

// aotLookup returns the cache entry for mid on receiver class cls: ic's, or
// for a site without one (ic nil) the state's method cache's. The entry is
// read before the call it leads to (a nested call may refill a shared one).
// aotLookupIC is aotLookup for a call site: the site's first entry is
// checked first, the rest out of line (AotCall0IC/1IC/2IC write it out).
// ic must not be nil: a call without a site passes aotNoSite.
func (mrb *MrbState) aotLookupIC(ic *AotIC, cls *RClass, mid MrbSym) *aotEntry {
	if ic.cls == cls && ic.serial == cls.serial && ic.mid == mid {
		return &ic.aotEntry
	}
	return mrb.aotLookup(ic, cls, mid)
}

// aotNoSite is the site of calls that have none (AotCall0, ...): it is
// never filled, so aotLookupIC's check fails and aotLookup uses the shared
// method cache.
var aotNoSite AotIC

func (mrb *MrbState) aotLookup(ic *AotIC, cls *RClass, mid MrbSym) *aotEntry {
	if ic == &aotNoSite {
		ic = nil
	}
	if callProfEnabled {
		mrb.callProfCount(cls, mid)
	}
	var e *aotEntry
	if ic != nil {
		e = &ic.aotEntry
		if (e.cls != cls || e.mid != mid) && e.cls != nil && !aotNoCache {
			// another receiver class: the site's further entries, or the
			// next of them refilled
			x := ic.ensureExt()
			if x.poly == nil {
				x.poly = new([3]aotEntry)
			}
			stale := -1
			for i := range x.poly {
				if p := &x.poly[i]; p.cls == cls && p.mid == mid {
					if p.serial == cls.serial {
						return p
					}
					stale = i // the class changed: its slot is refilled
				}
			}
			if stale >= 0 {
				e = &x.poly[stale]
			} else if x.next < uint8(len(x.poly)) {
				e = &x.poly[x.next]
				x.next++
			} else {
				// megamorphic (Arel's visit(o.class), case/when on
				// classes, a Relation subclass per model): the state's
				// method cache, not a refill of the site per call
				e = mrb.aotMcacheEntry(cls, mid)
			}
		}
	} else {
		e = mrb.aotMcacheEntry(cls, mid)
	}
	if e.cls != cls || e.serial != cls.serial || e.mid != mid || aotNoCache {
		if opStatEnabled && ic != nil {
			switch {
			case e.cls == nil:
				opStatPaths[pathMissCold]++
				mrb.noteFill(cls, mid, 0)
			case e.cls == cls:
				opStatPaths[pathMissSerial]++
				mrb.noteFill(cls, mid, 1)
			case cls.tt == MrbTTSClass:
				opStatPaths[pathMissSingleton]++
				mrb.noteFill(cls, mid, 3)
			default:
				opStatPaths[pathMissClass]++
				mrb.noteFill(cls, mid, 2)
			}
		}
		e.fill(mrb, cls, mid)
		if aotNoCache || callProfEnabled {
			// never matches aotLookupIC's inline check, so every call
			// comes here (to be looked up again, or counted)
			e.serial = ^cls.serial
		}
	}
	return e
}

// aotSend is the built-in send/__send__/public_send called from compiled
// code: the named method dispatched as a call from recv itself, with no
// frame for send and no second argument copy. ok is false when objSend
// must answer (no name, a name that is no Symbol or String, public_send of a
// method that is not public).
func (mrb *MrbState) aotSend(recv Value, m Method, args []Value, blk Value, kw bool) (Value, error, bool) {
	if len(args) == 0 || (kw && len(args) == 1) {
		return nilValue, nil, false
	}
	var mid MrbSym
	switch args[0].Type() {
	case MrbTTSymbol:
		mid = args[0].Sym()
	case MrbTTString:
		mid = mrb.InternBytes(args[0].str().bytes())
	default:
		return nilValue, nil, false
	}
	e := mrb.aotLookup(nil, mrb.ClassOf(recv), mid)
	if m.flags&methodFlagPublicSend != 0 && (!e.m.Defined() || e.m.Vis != VisPublic) {
		return nilValue, nil, false
	}
	res, err := mrb.aotDispatch(recv, recv, mid, e.m, e.owner, args[1:], blk, true, kw)
	return res, err, true
}

// aotNoCache (ORUBY_AOT_NOCACHE=1) looks every compiled call up again, to
// tell a stale cached method from a miscompile.
var aotNoCache = os.Getenv("ORUBY_AOT_NOCACHE") == "1"

const aotMcacheSize = 32768

// aotMcacheEntry is the state method cache's slot for (cls, mid).
func (mrb *MrbState) aotMcacheEntry(cls *RClass, mid MrbSym) *aotEntry {
	h := uint32(uintptr(unsafe.Pointer(cls))>>4) ^ uint32(mid)*0x9e3779b1
	return &mrb.aot.mcache[(h^h>>16)&(aotMcacheSize-1)]
}

// aotFind is FindMethod behind the state's method cache.
func (mrb *MrbState) aotFind(cls *RClass, mid MrbSym) (Method, *RClass) {
	e := mrb.aotLookup(nil, cls, mid)
	return e.m, e.owner
}

// aotArgs puts call arguments in the state's argument buffer, which saves
// allocating a slice per call: the callee reads them while it runs (as a
// frameless Go method reads the VM's registers) and copies what it keeps.
// release(n) gives the space back.
func (st *aotState) aotArgs(vals ...Value) ([]Value, int) {
	n := len(st.argBuf)
	st.argBuf = append(st.argBuf, vals...)
	return st.argBuf[n:len(st.argBuf):len(st.argBuf)], n
}

func (st *aotState) release(n int) { st.argBuf = st.argBuf[:n] }

// AotCall calls method mid on recv. fcall is true for a call without an
// explicit receiver (private methods allowed); with kw the last element of
// args is the keyword Hash.
func (mrb *MrbState) AotCall(self, recv Value, mid MrbSym, args []Value, blk Value, fcall, kw bool) (Value, error) {
	if opStatEnabled {
		opStatPaths[pathAotCall]++
	}
	if callProfEnabled {
		mrb.callProfArgs(recv, mid, args, kw)
	}
	e := mrb.aotLookup(nil, mrb.ClassOf(recv), mid)
	return mrb.aotDispatch(self, recv, mid, e.m, e.owner, args, blk, fcall, kw)
}

// AotCallN is AotCall for a site with its own inline cache ic whose
// arguments (no splat, no keywords) are given one by one: they go in the
// argument buffer, not in a slice allocated per call.
func (mrb *MrbState) AotCallN(self, recv Value, mid MrbSym, blk Value, fcall bool, ic *AotIC, vals ...Value) (Value, error) {
	if opStatEnabled {
		opStatPaths[pathAotCall]++
	}
	if callProfEnabled {
		mrb.callProfArgs(recv, mid, vals, false)
	}
	if opStatEnabled {
		if blk.IsNil() {
			opStatPaths[pathNNoBlk]++
		} else {
			opStatPaths[pathNBlk]++
		}
	}
	cls := icHeapClass(mrb, recv)
	if cls == nil {
		cls = mrb.ClassOf(recv)
	}
	st := mrb.aot
	args, mark := st.aotArgs(vals...)
	e := mrb.aotLookupIC(ic, cls, mid)
	if c := &idiomFns[e.idiom]; e.idiom != 0 && c.fnN != nil && len(vals) >= int(c.min) && len(vals) <= int(c.max) && blk.IsNil() &&
		(fcall || e.vis == VisPublic) {
		if res, ok := c.fnN(mrb, recv, args); ok {
			st.release(mark)
			if mrb.exc != nil {
				return nilValue, mrb.AotErr()
			}
			return res, nil
		}
		// a call from there may have refilled the site
		e = mrb.aotLookupIC(ic, cls, mid)
	}
	res, err := mrb.aotDispatch(self, recv, mid, e.m, e.owner, args, blk, fcall, false)
	st.release(mark)
	return res, err
}

// AotCall0Blk is AotCallN for a call with a block and no arguments. A
// compiled callee with a fixed-arity function for them, from the site's
// first entry, is called directly, the block passed through, as AotCall0IC
// does (aotDispatch's checks are the entry's: defined, visible here, not
// send).
func (mrb *MrbState) AotCall0Blk(self, recv Value, mid MrbSym, blk Value, fcall bool, ic *AotIC) (Value, error) {
	e := &ic.aotEntry
	if cls := icHeapClass(mrb, recv); cls != nil && e.cls == cls && e.serial == cls.serial && e.mid == mid && (fcall || e.vis == VisPublic) {
		if am := e.am; am != nil && am.fn0 != nil && e.idiom == 0 && !callProfEnabled && !rbProfEnabled &&
			(blk == 0 || Type((blk>>3)&0x1f) == MrbTTProc && blk&7 == 0) {
			st := mrb.aot
			if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
				if err := mrb.aotEnterSlow(st); err != nil {
					return nilValue, err
				}
			}
			if opStatEnabled {
				opStatPaths[pathAotCall]++
				opStatPaths[pathICAotFast]++
			}
			st.depth++
			res, err := am.fn0(mrb, recv, blk, am.cx)
			st.depth--
			return res, err
		}
	}
	return mrb.AotCallN(self, recv, mid, blk, fcall, ic)
}

// AotCall1Blk is AotCall0Blk with one argument.
func (mrb *MrbState) AotCall1Blk(self, recv Value, mid MrbSym, blk Value, fcall bool, ic *AotIC, a Value) (Value, error) {
	e := &ic.aotEntry
	if cls := icHeapClass(mrb, recv); cls != nil && e.cls == cls && e.serial == cls.serial && e.mid == mid && (fcall || e.vis == VisPublic) {
		if am := e.am; am != nil && am.fn1 != nil && e.idiom == 0 && !callProfEnabled && !rbProfEnabled &&
			(blk == 0 || Type((blk>>3)&0x1f) == MrbTTProc && blk&7 == 0) {
			st := mrb.aot
			if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
				if err := mrb.aotEnterSlow(st); err != nil {
					return nilValue, err
				}
			}
			if opStatEnabled {
				opStatPaths[pathAotCall]++
				opStatPaths[pathICAotFast]++
			}
			st.depth++
			res, err := am.fn1(mrb, recv, blk, am.cx, a)
			st.depth--
			return res, err
		}
	}
	return mrb.AotCallN(self, recv, mid, blk, fcall, ic, a)
}

// AotCall2Blk is AotCall0Blk with two arguments.
func (mrb *MrbState) AotCall2Blk(self, recv Value, mid MrbSym, blk Value, fcall bool, ic *AotIC, a, b Value) (Value, error) {
	e := &ic.aotEntry
	if cls := icHeapClass(mrb, recv); cls != nil && e.cls == cls && e.serial == cls.serial && e.mid == mid && (fcall || e.vis == VisPublic) {
		if am := e.am; am != nil && am.fn2 != nil && e.idiom == 0 && !callProfEnabled && !rbProfEnabled &&
			(blk == 0 || Type((blk>>3)&0x1f) == MrbTTProc && blk&7 == 0) {
			st := mrb.aot
			if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
				if err := mrb.aotEnterSlow(st); err != nil {
					return nilValue, err
				}
			}
			if opStatEnabled {
				opStatPaths[pathAotCall]++
				opStatPaths[pathICAotFast]++
			}
			st.depth++
			res, err := am.fn2(mrb, recv, blk, am.cx, a, b)
			st.depth--
			return res, err
		}
	}
	return mrb.AotCallN(self, recv, mid, blk, fcall, ic, a, b)
}

// AotCallSplat is AotCall for a site with a splat (f(*a), f(...)): the
// elements of ary (or ary itself when it is no Array) and the keyword Hash
// kw (none when nil or empty) go in the argument buffer, not in a copy of
// the Array with the Hash appended.
// kwShared: kw is the caller's own Hash (f(...), f(*a, **h)); only a
// compiled callee with keyword parameters gets it uncopied (it copies it
// for **rest, reads it otherwise), any other callee a copy.
func (mrb *MrbState) AotCallSplat(self, recv Value, mid MrbSym, ary, kw, blk Value, fcall, kwShared bool, ic *AotIC) (Value, error) {
	if opStatEnabled {
		opStatPaths[pathAotCall]++
	}
	st := mrb.aot
	mark := len(st.argBuf)
	if ary.Type() == MrbTTArray {
		st.argBuf = append(st.argBuf, ary.ary().slice()...)
		if kw.Type() != MrbTTHash {
			if rest, h, ok := mrb.splatKeywords(st.argBuf[mark:]); ok {
				st.argBuf = st.argBuf[:mark+len(rest)]
				kw, kwShared = h, false
			}
		}
	} else {
		st.argBuf = append(st.argBuf, ary)
	}
	return mrb.aotCallSplatBuf(self, recv, mid, mark, kw, blk, fcall, kwShared, ic)
}

// AotEnterForward binds the arguments of a compiled method
// `def f(*rest, **kw, &blk)` whose rest and keywords only go on to one
// splat call (the compiler proves it; f(...) and delegate): the positional
// arguments as the caller's slice and the keyword Hash (nil when none),
// instead of a rest Array (and a Hash only when keywords were passed). The call that follows
// (AotCallFwd) copies them into the argument buffer.
func (mrb *MrbState) AotEnterForward(args []Value, copyKw bool) ([]Value, Value) {
	st := mrb.aot
	callKw, known := false, false
	if st.enterLast != nil {
		if len(args) > 0 && st.enterLast == &args[len(args)-1] {
			callKw, known = st.enterKw, true
		}
		st.enterLast = nil
	}
	owned := st.ownedKw
	st.ownedKw = nilValue
	// as aotEnter: a trailing Hash is the keywords unless the caller said
	// it passed none. A named **kw is the method's own Hash, so one the
	// caller still holds is copied (code before the send may change it);
	// MRI hands the caller's on for ... and an anonymous **
	if n := len(args); n > 0 {
		if h := args[n-1]; h.Type() == MrbTTHash && (callKw || !known) {
			if copyKw && h != owned && h.hash().size() > 0 {
				h = mrb.hashDup(h)
			}
			return args[: n-1 : n-1], h
		}
	}
	return args[:len(args):len(args)], nilValue
}

// AotCallFwd is AotCallSplat for the forwarded arguments of
// AotEnterForward: the positional ones and the keyword Hash kw (the
// caller's own: kwShared).
func (mrb *MrbState) AotCallFwd(self, recv Value, mid MrbSym, args []Value, kw, blk Value, fcall bool, ic *AotIC) (Value, error) {
	if opStatEnabled {
		opStatPaths[pathAotCall]++
	}
	st := mrb.aot
	mark := len(st.argBuf)
	st.argBuf = append(st.argBuf, args...)
	return mrb.aotCallSplatBuf(self, recv, mid, mark, kw, blk, fcall, true, ic)
}

// aotCallSplatBuf ends AotCallSplat and AotCallFwd: the positional
// arguments are in the argument buffer from mark.
func (mrb *MrbState) aotCallSplatBuf(self, recv Value, mid MrbSym, mark int, kw, blk Value, fcall, kwShared bool, ic *AotIC) (Value, error) {
	st := mrb.aot
	e := mrb.aotLookupIC(ic, mrb.ClassOf(recv), mid)
	hasKw := kwPassed(kw)
	if hasKw && e.m.aot != nil && !e.m.aot.acceptsKw {
		hasKw = kw.hash().size() > 0
	}
	if callProfEnabled && hasKw {
		mrb.callProfShape(mrb.ClassOf(recv), mid, callProfKw)
	}
	if hasKw {
		// a call the method's visibility refuses goes to method_missing,
		// which gets the arguments as they are: a copy then too
		if am := e.m.aot; kwShared && (am == nil || !am.acceptsKw || am.r2kw || !fcall && e.vis != VisPublic ||
			kw.basic().flags&hashFlagRuby2Kw != 0) {
			kw = mrb.hashDup(kw)
		}
		st.argBuf = append(st.argBuf, kw)
	}
	args := st.argBuf[mark:len(st.argBuf):len(st.argBuf)]
	res, err := mrb.aotDispatch(self, recv, mid, e.m, e.owner, args, blk, fcall, hasKw)
	st.release(mark)
	return res, err
}

// AotKwSrc is {**x} for the keywords of the splat call that follows
// (AotCallSplat, kwShared): x itself when it is a Hash.
func (mrb *MrbState) AotKwSrc(x Value) Value {
	if x.Type() == MrbTTHash {
		return x
	}
	h := mrb.AotKwHash()
	if mrb.exc != nil {
		return nilValue
	}
	mrb.AotOp(AotOpHashCat, h, x, nilValue, 0)
	return h
}

// AotAryLitHash is `[vals...].hash` without the Array while Array#hash is
// the builtin (the site's cache says so); false: make the Array and send.
func (mrb *MrbState) AotAryLitHash(ic *AotIC, vals ...Value) (Value, bool) {
	e := mrb.aotLookupIC(ic, mrb.arrayClass, mrb.sym.hash)
	if e.m.special != methodAryHash {
		return nilValue, false
	}
	return mrb.elemsHash(vals, nil), true
}

// AotSplatSrc is [*x] for the splat of the call that follows (which copies
// the elements): x itself when it is an Array, else x splatted.
func (mrb *MrbState) AotSplatSrc(x Value) Value {
	if x.Type() == MrbTTArray {
		return x
	}
	v, err := mrb.splat(x)
	if err != nil {
		mrb.aotPend(err)
		return nilValue
	}
	return v
}

// AotYieldN is AotYield with the arguments given one by one (argument
// buffer, no slice per call).
func (mrb *MrbState) AotYieldN(blk Value, vals ...Value) (Value, error) {
	if callProfEnabled {
		callProfNote("yield AotYieldN")
	}
	st := mrb.aot
	args, mark := st.aotArgs(vals...)
	res, err := mrb.AotYield(blk, args)
	st.release(mark)
	return res, err
}

// aotYieldBlock is the compiled, non-strict block blk (what yield calls
// nearly always) with a call begun, or nil: AotYield answers then.
func (mrb *MrbState) aotYieldBlock(blk Value) *aotBlock {
	if blk&7 != 0 || blk == 0 || uint16(blk>>52) != mrb.stateID {
		return nil
	}
	p := (*RProc)(unsafe.Pointer(mrb.objs[uint32(blk>>8)]))
	if p.tt != MrbTTProc || p.aot == nil || p.flags&procStrict != 0 {
		return nil
	}
	if mrb.aot.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
		return nil
	}
	return p.aot
}

// AotYield0 is yield without arguments.
func (mrb *MrbState) AotYield0(blk Value) (Value, error) {
	bd := mrb.aotYieldBlock(blk)
	if bd == nil || callProfEnabled {
		return mrb.AotYield(blk, nil)
	}
	if opStatEnabled {
		opStatPaths[pathYield]++
	}
	st := mrb.aot
	st.depth++
	res, err := bd.fn(mrb, bd.self, nil, nilValue, bd.cx, bd.env)
	st.depth--
	return res, err
}

// AotYield1 is yield with one argument.
func (mrb *MrbState) AotYield1(blk, a Value) (Value, error) {
	bd := mrb.aotYieldBlock(blk)
	if bd == nil || callProfEnabled {
		return mrb.AotYieldN(blk, a)
	}
	if opStatEnabled {
		opStatPaths[pathYield]++
	}
	st := mrb.aot
	n := len(st.argBuf)
	st.argBuf = append(st.argBuf, a)
	st.depth++
	st.enterLast, st.enterKw = &st.argBuf[n], false // a Hash is no keywords (setEnterKw)
	res, err := bd.fn(mrb, bd.self, st.argBuf[n:n+1:n+1], nilValue, bd.cx, bd.env)
	st.enterLast = nil
	st.depth--
	st.argBuf = st.argBuf[:n]
	return res, err
}

// AotYield2 is yield with two arguments.
func (mrb *MrbState) AotYield2(blk, a, b Value) (Value, error) {
	bd := mrb.aotYieldBlock(blk)
	if bd == nil || callProfEnabled {
		return mrb.AotYieldN(blk, a, b)
	}
	if opStatEnabled {
		opStatPaths[pathYield]++
	}
	st := mrb.aot
	n := len(st.argBuf)
	st.argBuf = append(st.argBuf, a, b)
	st.depth++
	st.enterLast, st.enterKw = &st.argBuf[n+1], false
	res, err := bd.fn(mrb, bd.self, st.argBuf[n:n+2:n+2], nilValue, bd.cx, bd.env)
	st.enterLast = nil
	st.depth--
	st.argBuf = st.argBuf[:n]
	return res, err
}

// AotCall0 calls a method without arguments.
func (mrb *MrbState) AotCall0(self, recv Value, mid MrbSym, fcall bool) (Value, error) {
	return mrb.AotCall0IC(self, recv, mid, fcall, &aotNoSite)
}

// AotCall1 calls a method with one argument.
func (mrb *MrbState) AotCall1(self, recv Value, mid MrbSym, a Value, fcall bool) (Value, error) {
	return mrb.AotCall1IC(self, recv, mid, a, fcall, &aotNoSite)
}

// AotCall2 calls a method with two arguments.
func (mrb *MrbState) AotCall2(self, recv Value, mid MrbSym, a, b Value, fcall bool) (Value, error) {
	return mrb.AotCall2IC(self, recv, mid, a, b, fcall, &aotNoSite)
}

// AotCall0IC is AotCall0 through the site's inline cache ic.
func (mrb *MrbState) AotCall0IC(self, recv Value, mid MrbSym, fcall bool, ic *AotIC) (Value, error) {
	if opStatEnabled {
		opStatPaths[pathIC0]++
	}
	e := &ic.aotEntry
	if !mrb.aotHit(recv, mid, ic) {
		e = mrb.aotSiteEntry(recv, mid, ic)
	}
	if fcall || e.vis == VisPublic {
		if e.idiom != 0 {
			if e.idiom == idiomCaptured {
				v := *e.captured
				mrb.GCProtect(v)
				return v, nil
			}
			if fn := idiomFns[e.idiom].fn0; fn != nil {
				if res, ok := fn(mrb, recv); ok {
					if mrb.exc != nil {
						return nilValue, mrb.AotErr()
					}
					return res, nil
				}
			}
		}
		if am := e.am; am != nil {
			st := mrb.aot
			if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
				if err := mrb.aotEnterSlow(st); err != nil {
					return nilValue, err
				}
			}
			st.depth++
			var res Value
			var err error
			if opStatEnabled {
				if am.fn0 != nil {
					opStatPaths[pathICAotFast]++
				} else {
					opStatPaths[pathICAotGen]++
				}
			}
			if am.fn0 != nil {
				res, err = am.fn0(mrb, recv, nilValue, am.cx)
			} else {
				mrb.setEnterKw(nil, false)
				res, err = am.fn(mrb, recv, nil, nilValue, am.cx, nil)
			}
			st.depth--
			return res, err
		}
		if e.m.special == methodClassNew {
			klass := (*RClass)(unsafe.Pointer(mrb.objBasic(recv)))
			if ie := mrb.aotInit(ic, klass); ie.am != nil && ie.am.fn0 != nil {
				if opStatEnabled {
					opStatPaths[pathSiteNew]++
				}
				st := mrb.aot
				if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
					if err := mrb.aotEnterSlow(st); err != nil {
						return nilValue, err
					}
				}
				am := ie.am
				obj := mrb.allocObject(klass)
				st.depth++
				_, err := am.fn0(mrb, obj, nilValue, am.cx)
				st.depth--
				if err != nil {
					return nilValue, err
				}
				return obj, nil
			}
		}
		if e.m.special != methodPlain {
			if e.m.special == methodAttrReader {
				if ic == nil {
					return mrb.IVGet(recv, e.m.attr), nil
				}
				v := mrb.getIV(&ic.ensureExt().ivc, recv, e.m.attr)
				if ic != &aotNoSite {
					mrb.aotAttrFill(e, &ic.ext.ivc, recv)
				}
				return v, nil
			}
			if v, ok := mrb.aotBuiltin0(e.m.special, recv); ok {
				return v, nil
			}
			if e.m.special == methodProcCall && mrb.aotProcDirect(recv) {
				return mrb.AotYield(recv, nil)
			}
		}
		if e.goArgc&1 != 0 {
			return mrb.aotCallGo(e.m.Func, recv, mid, nil)
		}

	}
	if opStatEnabled {
		opStatPaths[pathICFall]++
	}
	return mrb.aotDispatch(self, recv, mid, e.m, e.owner, nil, nilValue, fcall, false)
}

// aotAttrFill makes entry e answer attribute calls for objects like recv,
// from what the variable's cache c learned.
func (mrb *MrbState) aotAttrFill(e *aotEntry, c *ivCache, recv Value) {
	if callProfEnabled || rbProfEnabled {
		return // every call is to be seen
	}
	o := mrb.AotSelfObj(recv)
	if o.shapeID != 0 && c.shapeID == o.shapeID && c.name == e.m.attr && uint32(c.idx) < 256 {
		e.attrShape, e.attrIdx = o.shapeID, uint8(c.idx)
	}
}

// aotAttrObj is recv when site ic ran the same attribute method on an object
// of its class, unchanged since, and shape; else nil.
func (mrb *MrbState) aotAttrObj(recv Value, ic *AotIC) *RObject {
	if recv&0xff != Value(MrbTTObject)<<3 || uint16(recv>>52) != mrb.stateID {
		return nil
	}
	o := mrb.objAt(uint32(recv >> 8))
	c := ic.cls
	if c == nil || o.shapeID != ic.attrShape || o.shapeID == 0 || o.classID != uint32(c.val>>8) || c.serial != ic.serial {
		return nil
	}
	return o
}

// AotAttr0IC is AotCall0IC for a name some attr_reader defines: a site that
// ran one reads the variable again when the receiver has the same class,
// unchanged, and the same shape.
func (mrb *MrbState) AotAttr0IC(self, recv Value, mid MrbSym, fcall bool, ic *AotIC) (Value, error) {
	if v, ok := mrb.AotSelfObj(recv).AotAttr(mrb, ic); ok {
		return v, nil
	}
	return mrb.AotCall0IC(self, recv, mid, fcall, ic)
}

// AotAttr1IC is AotCall1IC for `recv.name = a`, as AotAttr0IC.
func (mrb *MrbState) AotAttr1IC(self, recv Value, mid MrbSym, a Value, fcall bool, ic *AotIC) (Value, error) {
	if o := mrb.aotAttrObj(recv, ic); o != nil && !o.frozen {
		mrb.objSetSlot(o, int(ic.attrIdx), a)
		mrb.wb(&o.RBasic, a)
		return a, nil
	}
	return mrb.AotCall1IC(self, recv, mid, a, fcall, ic)
}

// aotHit reports whether recv is a plain object of the class ic's first entry
// is for, still in force: the usual call of a method written in Ruby.
func (mrb *MrbState) aotHit(recv Value, mid MrbSym, ic *AotIC) bool {
	c := ic.cls
	return c != nil && recv&0xff == Value(MrbTTObject)<<3 && uint16(recv>>52) == mrb.stateID &&
		mrb.objAt(uint32(recv>>8)).classID == uint32(c.val>>8) && c.serial == ic.serial && ic.mid == mid
}

// aotSiteEntry is the entry for recv's class at site ic.
func (mrb *MrbState) aotSiteEntry(recv Value, mid MrbSym, ic *AotIC) *aotEntry {
	cls := icHeapClass(mrb, recv)
	if cls == nil {
		cls = mrb.ClassOf(recv)
	}
	return mrb.aotLookupIC(ic, cls, mid)
}

// aotProcDirect reports whether a Proc#call on recv is what a yield to it
// does (AotYield): a compiled block or lambda, no method body, not run with
// another self.
func (mrb *MrbState) aotProcDirect(recv Value) bool {
	if recv.Type() != MrbTTProc {
		return false
	}
	p := recv.proc()
	if p.aot == nil || p.flags&(procMethodBody|procScope) != 0 || p.r2kw {
		return false
	}
	mrb.takenOut(recv) // its env holds what the block captured
	return true
}

// aotEnterSlow is the rare case of a call into a compiled method: the
// compiled stack is full, or the thread has a request to serve (safepoint),
// a compiled call being its safepoint, as a VM return is.
func (mrb *MrbState) aotEnterSlow(st *aotState) error {
	if st.depth >= aotMaxDepth {
		return mrb.aotStackError()
	}
	return mrb.safepoint()
}

// aotBuiltin0 answers a call of a builtin Go method tagged special on recv
// without calling it, as the VM's callGoSite does for its sites (the caller
// found the method through its inline cache, so it is in force).
func (mrb *MrbState) aotBuiltin0(special uint8, recv Value) (Value, bool) {
	switch special {
	case methodObjNot:
		return BoolValue(!recv.Truthy()), true
	case methodObjNilP:
		return BoolValue(recv.IsNil()), true
	case methodObjClass:
		return mrb.ObjClass(recv).Value(), true
	case methodHashEmptyP:
		if recv.Type() == MrbTTHash {
			return BoolValue(recv.hash().nlive == 0), true
		}
	case methodStrEmptyP:
		if recv.Type() == MrbTTString {
			return BoolValue(len(recv.str().bytes()) == 0), true
		}
	case methodAryEmptyP:
		if recv.Type() == MrbTTArray {
			return BoolValue(len(recv.ary().slice()) == 0), true
		}
	case methodAryMin, methodAryMax:
		if recv.Type() == MrbTTArray && mrb.ClassOf(recv) == mrb.arrayClass {
			return mrb.aryExtremeFast(recv.ary().slice(), special == methodAryMin)
		}
	}
	return nilValue, false
}

// aotBuiltin1 is aotBuiltin0 for a call with one argument a.
func (mrb *MrbState) aotBuiltin1(special uint8, recv, a Value) (Value, bool, error) {
	switch special {
	case methodObjEqual, methodIdentityEql:
		return BoolValue(recv.Identical(a)), true, nil
	case methodObjIsA:
		if kc := a.Class(); kc != nil {
			return BoolValue(mrb.IsKindOf(recv, kc)), true, nil
		}
	case methodModEqq:
		return BoolValue(mrb.IsKindOf(a, recv.class())), true, nil
	case methodObjNotEqual:
		v, err := mrb.eqValue(recv, a)
		if err != nil {
			return nilValue, true, mrb.aotPend(err)
		}
		return BoolValue(!v.Truthy()), true, nil
	case methodObjCaseEq:
		if recv.Identical(a) {
			return trueValue, true, nil
		}
		v, err := mrb.eqValue(recv, a)
		if err != nil {
			return nilValue, true, mrb.aotPend(err)
		}
		return BoolValue(v.Truthy()), true, nil
	case methodHashAref:
		if recv.Type() == MrbTTHash {
			if h := recv.hash(); h.kind != hashMixed && h.defProcID == 0 {
				if v, ok := h.get(mrb, a); ok {
					return v, true, nil
				}
				if mrb.exc != nil {
					return nilValue, true, mrb.AotErr()
				}
				return h.ifnone, true, nil
			}
		}
	case methodHashKeyP:
		if recv.Type() == MrbTTHash && recv.hash().kind != hashMixed {
			_, found := recv.hash().get(mrb, a)
			if mrb.exc != nil {
				return nilValue, true, mrb.AotErr()
			}
			return BoolValue(found), true, nil
		}
	case methodStrEq:
		if recv.Type() == MrbTTString && a.Type() == MrbTTString {
			return BoolValue(strEqual(recv.str(), a.str())), true, nil
		}
	}
	return nilValue, false, nil
}

// AotCall1IC is AotCall1 through the site's inline cache ic.
func (mrb *MrbState) AotCall1IC(self, recv Value, mid MrbSym, a Value, fcall bool, ic *AotIC) (Value, error) {
	if opStatEnabled {
		opStatPaths[pathIC1]++
	}
	if callProfEnabled && a.Type() == MrbTTHash {
		mrb.callProfShape(mrb.ClassOf(recv), mid, callProfOptHash)
	}
	e := &ic.aotEntry
	if !mrb.aotHit(recv, mid, ic) {
		e = mrb.aotSiteEntry(recv, mid, ic)
	}
	if fcall || e.vis == VisPublic {
		if e.idiom != 0 {
			if fn := idiomFns[e.idiom].fn1; fn != nil {
				if res, ok := fn(mrb, recv, a); ok {
					if mrb.exc != nil {
						return nilValue, mrb.AotErr()
					}
					return res, nil
				}
			}
		}
		if am := e.am; am != nil {
			st := mrb.aot
			if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
				if err := mrb.aotEnterSlow(st); err != nil {
					return nilValue, err
				}
			}
			st.depth++
			var res Value
			var err error
			if opStatEnabled {
				if am.fn1 != nil {
					opStatPaths[pathICAotFast]++
				} else {
					opStatPaths[pathICAotGen]++
				}
			}
			if am.fn1 != nil {
				res, err = am.fn1(mrb, recv, nilValue, am.cx, a)
			} else {
				args, n := st.aotArgs(a)
				mrb.setEnterKw(args, false)
				res, err = am.fn(mrb, recv, args, nilValue, am.cx, nil)
				st.release(n)
			}
			st.depth--
			return res, err
		}
		if e.m.special == methodClassNew {
			klass := (*RClass)(unsafe.Pointer(mrb.objBasic(recv)))
			if ie := mrb.aotInit(ic, klass); ie.am != nil && ie.am.fn1 != nil {
				if opStatEnabled {
					opStatPaths[pathSiteNew]++
				}
				st := mrb.aot
				if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
					if err := mrb.aotEnterSlow(st); err != nil {
						return nilValue, err
					}
				}
				am := ie.am
				obj := mrb.allocObject(klass)
				st.depth++
				_, err := am.fn1(mrb, obj, nilValue, am.cx, a)
				st.depth--
				if err != nil {
					return nilValue, err
				}
				return obj, nil
			}
		}
		if e.m.special != methodPlain {
			if e.m.special == methodProcCall && mrb.aotProcDirect(recv) {
				st := mrb.aot
				args, n := st.aotArgs(a)
				res, err := mrb.AotYield(recv, args)
				st.release(n)
				return res, err
			}
			if v, ok, err := mrb.aotBuiltin1(e.m.special, recv, a); ok {
				return v, err
			}
		}
		if e.m.special == methodAryPush && recv.Type() == MrbTTArray && !recv.basic().frozen {
			// Array#<<, the builtin: append here (no frame, no Go-method call)
			mrb.aryPushVal(mrb.ary(recv), a)
			return recv, nil
		}
		if e.goArgc&2 != 0 {
			st := mrb.aot
			args, n := st.aotArgs(a)
			res, err := mrb.aotCallGo(e.m.Func, recv, mid, args)
			st.release(n)
			return res, err
		}

		if e.m.special == methodAttrWriter && ic != nil {
			if err := mrb.setIV(&ic.ensureExt().ivc, recv, e.m.attr, a); err != nil {
				return nilValue, mrb.aotPend(err)
			}
			if ic != &aotNoSite {
				mrb.aotAttrFill(e, &ic.ext.ivc, recv)
			}
			return a, nil
		}
	}
	st := mrb.aot
	args, n := st.aotArgs(a)
	if opStatEnabled {
		opStatPaths[pathICFall]++
	}
	res, err := mrb.aotDispatch(self, recv, mid, e.m, e.owner, args, nilValue, fcall, false)
	st.release(n)
	return res, err
}

// AotCall2IC is AotCall2 through the site's inline cache ic.
func (mrb *MrbState) AotCall2IC(self, recv Value, mid MrbSym, a, b Value, fcall bool, ic *AotIC) (Value, error) {
	if opStatEnabled {
		opStatPaths[pathIC2]++
	}
	if callProfEnabled && b.Type() == MrbTTHash {
		mrb.callProfShape(mrb.ClassOf(recv), mid, callProfOptHash)
	}
	e := &ic.aotEntry
	if !mrb.aotHit(recv, mid, ic) {
		e = mrb.aotSiteEntry(recv, mid, ic)
	}
	st := mrb.aot
	if fcall || e.vis == VisPublic {
		if e.idiom != 0 {
			if fn := idiomFns[e.idiom].fn2; fn != nil {
				if res, ok := fn(mrb, recv, a, b); ok {
					if mrb.exc != nil {
						return nilValue, mrb.AotErr()
					}
					return res, nil
				}
			}
		}
		if am := e.am; am != nil {
			if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
				if err := mrb.aotEnterSlow(st); err != nil {
					return nilValue, err
				}
			}
			st.depth++
			var res Value
			var err error
			if opStatEnabled {
				if am.fn2 != nil {
					opStatPaths[pathICAotFast]++
				} else {
					opStatPaths[pathICAotGen]++
				}
			}
			if am.fn2 != nil {
				res, err = am.fn2(mrb, recv, nilValue, am.cx, a, b)
			} else {
				args, n := st.aotArgs(a, b)
				mrb.setEnterKw(args, false)
				res, err = am.fn(mrb, recv, args, nilValue, am.cx, nil)
				st.release(n)
			}
			st.depth--
			return res, err
		}
		if e.m.special == methodClassNew {
			klass := (*RClass)(unsafe.Pointer(mrb.objBasic(recv)))
			if ie := mrb.aotInit(ic, klass); ie.am != nil && ie.am.fn2 != nil {
				if opStatEnabled {
					opStatPaths[pathSiteNew]++
				}
				st := mrb.aot
				if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
					if err := mrb.aotEnterSlow(st); err != nil {
						return nilValue, err
					}
				}
				am := ie.am
				obj := mrb.allocObject(klass)
				st.depth++
				_, err := am.fn2(mrb, obj, nilValue, am.cx, a, b)
				st.depth--
				if err != nil {
					return nilValue, err
				}
				return obj, nil
			}
		}
		if e.goArgc&4 != 0 {
			args, n := st.aotArgs(a, b)
			res, err := mrb.aotCallGo(e.m.Func, recv, mid, args)
			st.release(n)
			return res, err
		}

	}
	args, n := st.aotArgs(a, b)
	if opStatEnabled {
		opStatPaths[pathICFall]++
	}
	res, err := mrb.aotDispatch(self, recv, mid, e.m, e.owner, args, nilValue, fcall, false)
	st.release(n)
	return res, err
}

func (mrb *MrbState) aotStackError() error {
	mrb.exc = mrb.newExc(mrb.makeSysStackError(), "stack level too deep").basic()
	return mrb.AotErr()
}

// aotDispatch calls method m (found in owner) on recv.
func (mrb *MrbState) aotDispatch(self, recv Value, mid MrbSym, m Method, owner *RClass, args []Value, blk Value, fcall, kw bool) (Value, error) {
	if opStatEnabled {
		opStatPaths[pathDispatch]++
	}
	if rbProfEnabled {
		rbProfPoll(mrb)
	}
	if !blk.IsNil() && blk.Type() != MrbTTProc {
		v, err := mrb.toProc(blk)
		if err != nil {
			return nilValue, mrb.aotPend(err)
		}
		blk = v
	}
	if !m.Defined() {
		if self == AotVcall {
			return mrb.aotMissingVcall(recv, mid)
		}
		return mrb.aotMissing(recv, mid, args, blk, kw, false)
	}
	if !fcall && m.Vis != VisPublic {
		if m.Vis == VisPrivate || !mrb.IsKindOf(self, realOwner(owner)) {
			if mm, _ := mrb.FindMethod(mrb.ClassOf(recv), mrb.sym.methodMissing); mm.Defined() && mm.rubyCode() {
				return mrb.aotMissing(recv, mid, args, blk, kw, false)
			}
			mrb.exc = mrb.errExc(mrb.visibilityErr(recv, mid, m.Vis, args))
			return nilValue, mrb.AotErr()
		}
	}
	if m.flags&(methodFlagSend|methodFlagPublicSend) != 0 {
		if res, err, ok := mrb.aotSend(recv, m, args, blk, kw); ok {
			return res, err
		}
	}
	return mrb.aotInvoke(recv, mid, m, owner, args, blk, kw)
}

// aotInvoke runs a found method m.
func (mrb *MrbState) aotInvoke(recv Value, mid MrbSym, m Method, owner *RClass, args []Value, blk Value, kw bool) (Value, error) {
	if opStatEnabled {
		opStatPaths[pathInvoke]++
	}
	if kw && len(args) > 0 {
		if h := args[len(args)-1]; h.Type() == MrbTTHash && h.hash().size() == 0 &&
			(m.aot != nil && !m.aot.acceptsKw || !h.hash().notPlain()) {
			args, kw = args[:len(args)-1], false // **{} passes nothing
		}
	}
	if am := m.aot; am != nil {
		if am.r2kw && kw && len(args) > 0 && args[len(args)-1].Type() == MrbTTHash {
			args[len(args)-1].basic().flags |= hashFlagRuby2Kw
		}
		st := mrb.aot
		if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
			if err := mrb.aotEnterSlow(st); err != nil {
				return nilValue, err
			}
		}
		cx := am.cx
		if am.needCtx {
			name := mid
			if m.name != 0 {
				name = m.name
			}
			cx = am.ctxFor(name, unsafe.Pointer(owner))
		}
		if opStatEnabled {
			switch {
			case kw:
				opStatPaths[pathInvAotBlk]++
			case len(args) == 0 && am.fn0 != nil, len(args) == 1 && am.fn1 != nil, len(args) == 2 && am.fn2 != nil:
				opStatPaths[pathInvAotFast]++
			default:
				opStatPaths[pathInvAotGen]++
			}
		}
		st.depth++
		var res Value
		var err error
		if !kw {
			// a fixed-arity function takes the block too: the generic one
			// only checks the count and passes it on
			switch {
			case len(args) == 0 && am.fn0 != nil:
				res, err = am.fn0(mrb, recv, blk, cx)
			case len(args) == 1 && am.fn1 != nil:
				res, err = am.fn1(mrb, recv, blk, cx, args[0])
			case len(args) == 2 && am.fn2 != nil:
				res, err = am.fn2(mrb, recv, blk, cx, args[0], args[1])
			default:
				mrb.setEnterKw(args, false)
				res, err = am.fn(mrb, recv, args, blk, cx, nil)
			}
		} else {
			mrb.setEnterKw(args, kw)
			res, err = am.fn(mrb, recv, args, blk, cx, nil)
		}
		st.depth--
		return res, err
	}
	if m.special == methodClassNew && blk.IsNil() && !kw {
		if opStatEnabled {
			opStatPaths[pathInvNew]++
		}
		return mrb.aotNew(recv, args)
	}
	if !kw && aspecFits(m.Aspec, len(args)) {
		if blk.IsNil() {
			if m.frameless() {
				if opStatEnabled {
					opStatPaths[pathInvGo]++
				}
				return mrb.aotCallGo(m.Func, recv, mid, args)
			}
		} else if blk.Type() == MrbTTProc && blk.proc().aot != nil && m.framelessBlock() {
			if opStatEnabled {
				opStatPaths[pathInvGoBlk]++
			}
			// a compiled block: its break unwinds as an error (AotBreak), not
			// to a frame (vmBreak needs the iterator's frame)
			return mrb.aotCallGoBlock(m.Func, recv, mid, args, blk)
		}
	}
	if p := m.Proc; p != nil && p.aot != nil && p.flags&procMethodBody != 0 && owner != nil {
		name := mid
		if m.name != 0 {
			name = m.name
		}
		if opStatEnabled {
			opStatPaths[pathInvBody]++
		}
		return mrb.aotInvokeBody(p, recv, name, owner, args, blk, kw)
	}
	return mrb.aotCallFramed(recv, mid, m, owner, args, blk, kw)
}

// aotNew is Class#new: the object, then initialize called directly (a
// compiled one without a frame, a Go one frameless, a bytecode one framed).
func (mrb *MrbState) aotNew(recv Value, args []Value) (Value, error) {
	klass := recv.class()
	obj := mrb.allocObject(klass)
	im, iowner := mrb.aotFind(klass, mrb.sym.initialize)
	if _, err := mrb.aotInvoke(obj, mrb.sym.initialize, im, iowner, args, nilValue, false); err != nil {
		return nilValue, err
	}
	return obj, nil
}

// aotCallFramed pushes a frame entered from Go for m and runs it
// (FuncallArgv with a found method and keyword arguments).
func (mrb *MrbState) aotCallFramed(recv Value, mid MrbSym, m Method, owner *RClass, args []Value, blk Value, kw bool) (Value, error) {
	if opStatEnabled {
		opStatPaths[pathFramed]++
	}
	c := mrb.c
	saved := c.ci
	cur := c.cis[c.ci]
	n := len(args)
	kwv := nilValue
	if kw {
		n--
		kwv = args[n]
		args = args[:n]
	}
	cc := uint16(n)
	if n >= callMaxArgs {
		cc = callMaxArgs
	}
	if kw {
		cc |= callMaxArgs << 4
	}
	var bp *RProc
	if blk.Type() == MrbTTProc {
		bp = blk.proc()
	}
	ci, ok := mrb.cipush(frameTop(cur), cinfoDirect, owner, nil, bp, mid, cc)
	if !ok {
		c.ci = saved
		return nilValue, mrb.AotErr()
	}
	c.stackExtend(ci.base, n+4)
	regs := c.stack[ci.base:]
	regs[0] = recv
	i := 1
	if cc&0xf == callMaxArgs {
		regs[1] = mrb.AryNewFrom(args)
		i = 2
	} else {
		copy(regs[1:], args)
		i = n + 1
	}
	if kw {
		regs[i] = kwv
		i++
	}
	regs[i] = blk
	v, err := mrb.runFrame(ci, m, recv, saved)
	if err != nil {
		return nilValue, mrb.aotPend(err)
	}
	return v, nil
}

// aotCallFramedKwPairs pushes a frame for a bytecode kwUnpackTarget method,
// passing literal keyword pairs via ci.kwbuf without allocating a Hash.
func (mrb *MrbState) aotCallFramedKwPairs(recv Value, mid MrbSym, m Method, owner *RClass, args, pairs []Value, blk Value) (Value, error) {
	c := mrb.c
	saved := c.ci
	cur := c.cis[c.ci]
	n := len(args)
	cc := uint16(n)
	if n >= callMaxArgs {
		cc = callMaxArgs
	}
	var bp *RProc
	if blk.Type() == MrbTTProc {
		bp = blk.proc()
	}
	ci, ok := mrb.cipush(frameTop(cur), cinfoDirect, owner, nil, bp, mid, cc)
	if !ok {
		c.ci = saved
		return nilValue, mrb.AotErr()
	}
	ci.kwbuf = append(ci.kwbuf[:0], pairs...)
	ci.nkw = uint8(len(pairs) / 2)
	c.stackExtend(ci.base, n+4)
	regs := c.stack[ci.base:]
	regs[0] = recv
	i := 1
	if cc&0xf == callMaxArgs {
		regs[1] = mrb.AryNewFrom(args)
		i = 2
	} else {
		copy(regs[1:], args)
		i = n + 1
	}
	regs[i] = blk
	if m.name != 0 {
		ci.mid = m.name
	}
	v, err := mrb.runFrame(ci, m, recv, saved)
	if err != nil {
		return nilValue, mrb.aotPend(err)
	}
	return v, nil
}

// aotMissing calls method_missing(mid, *args), or raises NoMethodError.
func (mrb *MrbState) aotMissing(recv Value, mid MrbSym, args []Value, blk Value, kw, isSuper bool) (Value, error) {
	st := mrb.aot
	outer := st.vcall
	st.vcall = vcallSite{}
	v, err := mrb.aotMissing1(recv, mid, args, blk, kw, isSuper)
	st.vcall = outer
	return v, err
}

// AotVcall is what compiled code passes as self (which a call on self does
// not need) for one written as a variable, `mid`: a missing method is then
// an undefined local variable, a NameError.
const AotVcall = undefValue

// aotMissingVcall is aotMissing for a call written as a variable.
func (mrb *MrbState) aotMissingVcall(recv Value, mid MrbSym) (Value, error) {
	mm, owner := mrb.FindMethod(mrb.ClassOf(recv), mrb.sym.methodMissing)
	if !mm.Defined() || mm.Func != nil && owner == mrb.basicObjectClass {
		mrb.exc = mrb.errExc(mrb.undefinedLocalErr(recv, mid))
		return nilValue, mrb.AotErr()
	}
	st := mrb.aot
	outer := st.vcall
	st.vcall = vcallSite{recv, mid}
	v, err := mrb.aotMissing1(recv, mid, nil, nilValue, false, false)
	st.vcall = outer
	return v, err
}

func (mrb *MrbState) aotMissing1(recv Value, mid MrbSym, args []Value, blk Value, kw, isSuper bool) (Value, error) {
	mm, owner := mrb.FindMethod(mrb.ClassOf(recv), mrb.sym.methodMissing)
	if !mm.Defined() || mm.Func != nil && owner == mrb.basicObjectClass {
		if isSuper {
			mrb.exc = mrb.errExc(mrb.noSuperErr(recv, mid, args))
		} else {
			mrb.exc = mrb.errExc(mrb.noMethodErr(recv, mid))
		}
		return nilValue, mrb.AotErr()
	}
	all := make([]Value, 0, len(args)+1)
	all = append(all, SymbolValue(mid))
	all = append(all, args...)
	return mrb.aotInvoke(recv, mrb.sym.methodMissing, mm, owner, all, blk, kw)
}

// AotMethodIsKernel reports whether self's method mid is Kernel's.
func (mrb *MrbState) AotMethodIsKernel(self Value, mid MrbSym) bool {
	_, owner := mrb.FindMethod(mrb.ClassOf(self), mid)
	return realOwner(owner) == mrb.kernelModule
}

// AotSuperSelf is the check of a super in a compiled block, which
// instance_eval and the like can run with an object that has no such super.
func (mrb *MrbState) AotSuperSelf(self Value, cx *AotCtx) error {
	if cx == nil || cx.Super == nil {
		return nil
	}
	owner := (*RClass)(cx.Super)
	if mrb.superSelfOK(self, owner) {
		return nil
	}
	home := self
	if p := mrb.goFrame().proc; p != nil && p.aot != nil {
		home = p.aot.self
	}
	return mrb.AotSetExc(mrb.superSelfExc(self, owner, home))
}

// AotSuper calls the super method of the current method context.
func (mrb *MrbState) AotSuper(self Value, cx *AotCtx, args []Value, blk Value, kw bool) (Value, error) {
	if callProfEnabled {
		callProfNote("super")
	}
	if opStatEnabled {
		opStatPaths[pathSuper]++
	}
	var mid MrbSym
	var owner *RClass
	if cx != nil {
		mid, owner = cx.Mid, (*RClass)(cx.Super)
	}
	if mid == 0 || owner == nil {
		if ci := mrb.c.cis[mrb.c.ci]; ci.mid != 0 && ci.tc != nil {
			mid, owner = ci.mid, ci.tc
		}
	}
	if mid == 0 || owner == nil {
		return nilValue, mrb.AotSetExc(mrb.newExc(mrb.noMethodError, "super called outside of method"))
	}
	if !blk.IsNil() && blk.Type() != MrbTTProc {
		v, err := mrb.toProc(blk)
		if err != nil {
			return nilValue, mrb.aotPend(err)
		}
		blk = v
	}
	var m Method
	var found *RClass
	if owner.super != nil {
		m, found = mrb.FindMethod(owner.super, mid)
	} else if mrb.superAtClass(self, owner, mid) {
		m, found = mrb.FindMethod(mrb.ClassOf(self), mid)
	}
	if !m.Defined() {
		return mrb.aotMissing(self, mid, args, blk, kw, true)
	}
	return mrb.aotInvoke(self, mid, m, found, args, blk, kw)
}

// --- blocks ---------------------------------------------------------------------

// procSelf is the self a block runs with when yielded to.
func procSelf(p *RProc) Value {
	if p.aot != nil {
		return p.aot.self
	}
	if p.env != nil {
		return p.env.get(0)
	}
	return nilValue
}

// AotYield calls block blk with args (OP_BLKCALL).
func (mrb *MrbState) AotYield(blk Value, args []Value) (Value, error) {
	if callProfEnabled {
		callProfNote("yield AotYield")
	}
	if opStatEnabled {
		opStatPaths[pathYield]++
	}
	if blk.Type() != MrbTTProc {
		if blk.IsNil() {
			return nilValue, mrb.AotSetExc(mrb.newExc(mrb.localJumpError, "no block given (yield)"))
		}
		return nilValue, mrb.AotSetExc(mrb.newExc(mrb.typeError, "wrong type (expected Proc)"))
	}
	p := blk.proc()
	if bd := p.aot; bd != nil {
		st := mrb.aot
		if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
			if err := mrb.aotEnterSlow(st); err != nil {
				return nilValue, err
			}
		}
		st.depth++
		strict := p.strict() && p.flags&procScope == 0
		if strict {
			st.directStrict = append(st.directStrict, aotStrictFrame{p: p, ci: mrb.c.ci, seq: mrb.c.aotSeq})
		}
		mrb.setEnterKw(args, false)
		res, err := bd.fn(mrb, bd.self, args, nilValue, bd.cx, bd.env)
		st.enterLast = nil
		if strict {
			st.directStrict = st.directStrict[:len(st.directStrict)-1]
			if err != nil {
				if v, ok := mrb.aotCatchUnwind(st.returnClass, unsafe.Pointer(p), 0); ok {
					st.depth--
					return v, nil
				}
			}
		}
		st.depth--
		return res, err
	}
	v, err := mrb.CallProc(p, procSelf(p), args, nil)
	if err != nil {
		return nilValue, mrb.aotPend(err)
	}
	return v, nil
}

// AotBlock creates the block (or lambda) Proc of compiled function fn.
func (mrb *MrbState) AotBlock(fn AotFunc, outerSelf Value, cx *AotCtx, env *AotEnv, lambda bool) Value {
	return mrb.AotBlockSig(fn, outerSelf, cx, env, lambda, AotSig{})
}

// AotBlockSig is AotBlock with the block's signature.
func (mrb *MrbState) AotBlockSig(fn AotFunc, outerSelf Value, cx *AotCtx, env *AotEnv, lambda bool, sig AotSig) Value {
	if mrb.aot == nil {
		mrb.AotInit()
	}
	if lambda || env == nil {
		return mrb.aotBlockMake(fn, outerSelf, cx, env, lambda, &sig)
	}
	return mrb.AotBlockLit(fn, outerSelf, cx, env, &sig)
}

// AotLambdaLit is AotBlockSig for a lambda literal whose signature is
// static data of the generated code.
func (mrb *MrbState) AotLambdaLit(fn AotFunc, outerSelf Value, cx *AotCtx, env *AotEnv, sig *AotSig) Value {
	return mrb.aotBlockMake(fn, outerSelf, cx, env, true, sig)
}

// AotBlockLit is AotBlockSig for a block literal in a frame with env; sig
// is static data of the generated code. The block this site made in this
// frame before (a loop runs it again) is taken again as it is: that call
// has returned, so unless it escaped its Proc is free.
func (mrb *MrbState) AotBlockLit(fn AotFunc, outerSelf Value, cx *AotCtx, env *AotEnv, sig *AotSig) Value {
	if cx == nil {
		cx = mrb.aot.topCx
	}
	key := aotFuncKey(fn)
	for i := len(env.blocks) - 1; i >= 0; i-- {
		b := env.blocks[i]
		if aotFuncKey(b.bd.fn) != key || b.bd.self != outerSelf || b.bd.cx != cx || b.p.flags != 0 || b.p.aot != &b.bd {
			continue
		}
		id := uint32(b.p.val >> 8)
		if int(id) >= len(mrb.objs) || mrb.objs[id] != &b.p.RBasic {
			break // the GC freed it (the frame's registers are not roots)
		}
		if opStatEnabled {
			opStatPaths[pathBlockSig]++
			opStatPaths[pathBlkReuse]++
		}
		// protected for this frame as a new one is (a loop that makes it
		// again finds it still at the arena's end)
		if a := mrb.gcArena; len(a) == 0 || a[len(a)-1] != id {
			if !mrb.arenaTailHas(id) {
				mrb.gcArena = append(a, id)
			}
		}
		if id < mrb.nurseryStart {
			mrb.addOldAotEnv(env)
		}
		return b.p.val
	}
	return mrb.aotBlockMake(fn, outerSelf, cx, env, false, sig)
}

// aotBlockMake makes the Proc of a block or lambda, from the pool when it
// can go back there (AotEnvRelease): one for a frame with an env, up to
// aotEnvBlocks per env.
func (mrb *MrbState) aotBlockMake(fn AotFunc, outerSelf Value, cx *AotCtx, env *AotEnv, lambda bool, sig *AotSig) Value {
	if callProfEnabled {
		callProfNote("block made")
	}
	if opStatEnabled {
		opStatPaths[pathBlockSig]++
	}
	if cx == nil {
		cx = mrb.aot.topCx
	}
	track := !lambda && env != nil && len(env.blocks) < aotEnvBlocks
	var bp *aotBlockProc
	if c := mrb.c; track && len(c.freeAotBlk) > 0 {
		if opStatEnabled {
			opStatPaths[pathBlkPool]++
		}
		// releaseAotBlock left what every compiled block has in common
		n := len(c.freeAotBlk) - 1
		bp = c.freeAotBlk[n]
		c.freeAotBlk = c.freeAotBlk[:n]
	} else {
		if callProfEnabled {
			callProfNote("block made: new proc")
		}
		if opStatEnabled {
			opStatPaths[pathBlkAlloc]++
		}
		bp = &aotBlockProc{}
		bp.p.fn, bp.p.aot = callAotBlockFrame, &bp.bd
		bp.p.tt = MrbTTProc
		bp.p.setClass(mrb.procClass)
	}
	bd, p := &bp.bd, &bp.p
	bd.fn, bd.self, bd.cx, bd.env, bd.sig = fn, outerSelf, cx, env, sig
	if !mrb.objOwnsSlot(&p.RBasic) {
		// new, or a pooled proc the GC freed while its frame still ran (the
		// frame's registers are not roots): its id may be another object's
		p.val = 0
		mrb.registerObj(&p.RBasic)
	} else {
		// a reused proc is protected for this frame as a new one is
		mrb.gcArena = append(mrb.gcArena, uint32(p.val>>8))
	}
	if track {
		env.blocks = append(env.blocks, bp)
	}
	if callProfEnabled {
		switch {
		case lambda:
			callProfNote("block made: lambda")
		case env == nil:
			callProfNote("block made: no env")
		}
	}
	if lambda {
		p.flags |= procStrict
		// a lambda is a value Ruby code can keep; a block goes straight to
		// the call it is written for and escapes only through it
		escapeProc(p)
	}
	if cx.Cref != nil {
		p.tc = cx.Cref.class()
	}
	if mrb.nurseryStart != 0 && uint32(p.val>>8) < mrb.nurseryStart {
		mrb.wb(&p.RBasic, outerSelf)
		if p.tc != nil {
			mrb.wb(&p.RBasic, p.tc.val)
		}
		if env != nil {
			mrb.addOldAotEnv(env)
		}
	}
	return p.Value()
}

// releaseAotBlock puts a block that did not escape in the pool. Nothing
// but its call saw it, so only what aotBlockMake and the call set is reset;
// one the GC freed (its memory may serve another Proc) is left alone.
func (c *Context) releaseAotBlock(bp *aotBlockProc) {
	if bp.p.aot != &bp.bd || len(c.freeAotBlk) >= 4*maxFreePE {
		return
	}
	bp.bd.self, bp.bd.cx, bp.bd.env = nilValue, nil, nil
	if bp.bd.bodyCx != nil {
		bp.bd.bodyCx = nil
	}
	bp.p.tc, bp.p.flags = nil, 0
	c.freeAotBlk = append(c.freeAotBlk, bp)
}

// methodCtx is the context of the block as the body of method mid of class
// tc (define_method): def and super go to that method's.
func (bd *aotBlock) methodCtx(tc *RClass, mid MrbSym) *AotCtx {
	if b := bd.bodyCx; b != nil && b.Super == unsafe.Pointer(tc) && b.Mid == mid && b.Cref == bd.cx.Cref {
		return b
	}
	nc := *bd.cx
	nc.DefTarget = tc.Value()
	nc.Mid, nc.Super = mid, unsafe.Pointer(tc)
	bd.bodyCx = &nc
	return &nc
}

// aotInvokeBody calls a compiled define_method body p directly, as a
// compiled method is called: no frame (aotCallFramed and the block call
// would push one).
func (mrb *MrbState) aotInvokeBody(p *RProc, recv Value, mid MrbSym, owner *RClass, args []Value, blk Value, kw bool) (Value, error) {
	bd := p.aot
	if p.r2kw && kw && len(args) > 0 && args[len(args)-1].Type() == MrbTTHash {
		args[len(args)-1].basic().flags |= hashFlagRuby2Kw
	}
	st := mrb.aot
	if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
		if err := mrb.aotEnterSlow(st); err != nil {
			return nilValue, err
		}
	}
	st.depth++
	// return in the body returns from the method: the body is the target
	// AotReturn finds (as a VM frame of it would be)
	strict := p.strict() && p.flags&procScope == 0
	if strict {
		st.directStrict = append(st.directStrict, aotStrictFrame{p: p, ci: mrb.c.ci, seq: mrb.c.aotSeq})
	}
	mrb.setEnterKw(args, kw)
	res, err := bd.fn(mrb, recv, args, blk, bd.methodCtx(owner, mid), bd.env)
	if strict {
		st.directStrict = st.directStrict[:len(st.directStrict)-1]
	}
	st.depth--
	if err != nil && strict {
		if v, ok := mrb.aotCatchUnwind(st.returnClass, unsafe.Pointer(p), 0); ok {
			return v, nil
		}
	}
	return res, err
}

// AotCtxMethod is __method__ in a compiled block outside a method: the name
// of the method it is the body of (define_method), else nil.
func (mrb *MrbState) AotCtxMethod(cx *AotCtx) Value {
	if cx != nil && cx.Mid != 0 {
		return SymbolValue(cx.Mid)
	}
	return nilValue
}

// callAotBlockDirect runs a compiled block a Go method yields to (Yield,
// CallProc) without a frame, as compiled code yields (AotYield): no
// keywords, no block argument, not a method body or instance_exec.
func (mrb *MrbState) callAotBlockDirect(p *RProc, bd *aotBlock, self Value, args []Value) (Value, error) {
	st := mrb.aot
	if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
		if err := mrb.aotEnterSlow(st); err != nil {
			return nilValue, mrb.aotTake(err)
		}
	}
	st.depth++
	strict := p.strict()
	if strict {
		st.directStrict = append(st.directStrict, aotStrictFrame{p: p, ci: mrb.c.ci, seq: mrb.c.aotSeq})
	}
	mrb.setEnterKw(args, false)
	res, err := bd.fn(mrb, self, args, nilValue, bd.cx, bd.env)
	if strict {
		st.directStrict = st.directStrict[:len(st.directStrict)-1]
	}
	st.depth--
	if err != nil {
		if strict {
			if v, ok := mrb.aotCatchUnwind(st.returnClass, unsafe.Pointer(p), 0); ok {
				return v, nil
			}
		}
		return nilValue, mrb.aotTake(err)
	}
	return res, nil
}

// aotTake turns an error of compiled code into the error a Go caller of
// CallProc gets (the pending exception taken).
func (mrb *MrbState) aotTake(err error) error {
	mrb.aotPend(err)
	return mrb.takeError()
}

// aotFuncKey identifies a compiled function (Go func values do not compare).
func aotFuncKey(fn AotFunc) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&fn)) }

// callAotBlockFrame uses the Proc already installed by the caller. Storing a bound
// method value in the Proc would allocate even when the Proc itself is reused.
func callAotBlockFrame(mrb *MrbState, self Value) Value {
	return mrb.goFrame().proc.aot.call(mrb, self)
}

// call runs a compiled block the VM or a Go method called (Yield, CallProc,
// define_method, instance_exec).
func (bd *aotBlock) call(mrb *MrbState, self Value) Value {
	if opStatEnabled {
		opStatPaths[pathBlockCall]++
	}
	args := mrb.GetArgs()
	blk := mrb.GetArgsBlock()
	cx := bd.cx
	ci := mrb.goFrame()
	if p := ci.proc; p != nil {
		if p.r2kw && ci.kw && len(args) > 0 && args[len(args)-1].Type() == MrbTTHash {
			// a define_method body marked ruby2_keywords (Capybara::DSL):
			// the keywords stay keywords when splatted on
			args[len(args)-1].basic().flags |= hashFlagRuby2Kw
		}
		switch {
		case p.flags&procMethodBody != 0:
			// a method body (define_method): super is that method's
			if ci.tc != nil {
				cx = bd.methodCtx(ci.tc, ci.mid)
			}
		case p.flags&procScope != 0 && p.tc != nil:
			// instance_exec / class_exec: def goes to the given class
			if b := bd.bodyCx; b != nil && b.DefTarget == p.tc.Value() && b.Mid == cx.Mid && b.Super == cx.Super && b.Cref == cx.Cref {
				cx = b
			} else {
				nc := *cx
				nc.DefTarget = p.tc.Value()
				bd.bodyCx = &nc
				cx = &nc
			}
		}
	}
	// whether the caller passed keywords is known here: a trailing Hash is
	// not guessed to be keywords (lambda { |a = nil, k: 1| }.call({x: 2}))
	mrb.AotInit()
	mrb.setEnterKw(args, ci.kw)
	res, err := bd.fn(mrb, self, args, blk, cx, bd.env)
	if err != nil {
		if p := ci.proc; p != nil && p.strict() && p.flags&procScope == 0 {
			if v, ok := mrb.aotCatchUnwind(mrb.aot.returnClass, unsafe.Pointer(p), 0); ok {
				return v
			}
		}
		return mrb.AotRaiseValue(err)
	}
	return res
}

// AotBlockGiven is block_given? for a frame whose block is blk.
func AotBlockGiven(blk Value) Value {
	if blk.IsNil() {
		return falseValue
	}
	return trueValue
}

// AotNewEnv allocates the register file of n registers blocks capture.
func (mrb *MrbState) AotNewEnv(n int, up *AotEnv) *AotEnv {
	if callProfEnabled {
		callProfNote("env made")
	}
	if opStatEnabled {
		opStatPaths[pathNewEnv]++
	}
	c := mrb.c
	if n < len(c.freeAotEnv) {
		if l := c.freeAotEnv[n]; len(l) > 0 {
			if opStatEnabled {
				opStatPaths[pathEnvPool]++
			}
			env := l[len(l)-1]
			c.freeAotEnv[n] = l[:len(l)-1]
			env.Up, env.Root = up, unsafe.Pointer(c)
			env.ci, env.seq = c.ci, c.aotSeq
			c.aotSeq++
			return env
		}
	}
	if callProfEnabled {
		callProfNote("env made: new")
	}
	c.aotSeq++
	env := &AotEnv{R: make([]Value, n), Up: up, Root: unsafe.Pointer(c), ci: c.ci, seq: c.aotSeq - 1}
	env.blocks = env.blocksBuf[:0]
	return env
}

// aotEnvBlocks bounds the blocks an env keeps for reuse.
const aotEnvBlocks = 32

// AotEnvRelease ends the env of a compiled frame that returns (generated
// for the pure runtime after env.Done): unless a block made with it
// escaped, it is cleared and kept for the next frame of that size, as
// Context.releaseEnv does for bytecode.
func (mrb *MrbState) AotEnvRelease(env *AotEnv) {
	if env == nil {
		return
	}
	if callProfEnabled {
		if env.escaped {
			callProfNote("env release: escaped")
		} else if c := (*Context)(env.Root); c != nil && (len(env.R) >= len(c.freeAotEnv) || len(c.freeAotEnv[len(env.R)]) >= maxFreePE) {
			callProfNote("env release: pool full or too big")
		} else {
			callProfNote("env release: pooled")
		}
	}
	if env.escaped {
		mrb.aotReleaseLocalBlocks(env)
		return
	}
	if lazyCheck {
		poisonAotEnv(env)
		return
	}
	c := (*Context)(env.Root)
	n := len(env.R)
	if c == nil || n >= len(c.freeAotEnv) || len(c.freeAotEnv[n]) >= maxFreePE {
		return
	}
	for i, bp := range env.blocks {
		c.releaseAotBlock(bp)
		env.blocks[i] = nil
	}
	env.blocks = env.blocks[:0]
	clear(env.R)
	// ci and seq are set when it is taken again (AotNewEnv)
	env.Ary, env.Up, env.Root = 0, nil, nil
	env.Active, env.Done = 0, false
	env.gcOld, env.gcScan = false, false
	c.freeAotEnv[n] = append(c.freeAotEnv[n], env)
}

// aotReleaseLocalBlocks pools the blocks of an escaped env that did not
// escape themselves: the env lives on for the ones that did, but a block
// that only went to the call it was written for is free once the frame
// returns (AotBlockSig reuses one in a loop on the same rule).
func (mrb *MrbState) aotReleaseLocalBlocks(env *AotEnv) {
	c := (*Context)(env.Root)
	if c == nil || len(env.blocks) == 0 {
		return
	}
	kept := env.blocks[:0]
	for _, bp := range env.blocks {
		if bp.p.flags&procEscaped != 0 || bp.p.aot != &bp.bd {
			kept = append(kept, bp)
			continue
		}
		if lazyCheck {
			poisonAotBlock(bp)
			continue
		}
		c.releaseAotBlock(bp)
	}
	clear(env.blocks[len(kept):])
	env.blocks = kept
}

// AotArgs returns the arguments of the running Go method; a keyword Hash is
// the last one.
func (mrb *MrbState) AotArgs() ([]Value, Value) {
	if mrb.frameless() {
		return append([]Value(nil), mrb.fl.args...), mrb.GetArgsBlock()
	}
	return append([]Value(nil), mrb.GetArgs()...), mrb.GetArgsBlock()
}

// AotBlockArgs spreads a single Array argument for a block with more than
// one parameter: the Array's own elements, not a copy. The block (codegen's
// only use, required parameters alone) reads them into its registers before
// any Ruby code runs, so nothing can change the Array in between.
func (mrb *MrbState) AotBlockArgs(args []Value) []Value {
	if len(args) == 1 && args[0].Type() == MrbTTArray {
		return args[0].ary().slice()
	}
	return args
}

// AotEnter implements OP_ENTER: fills registers r from args and blk as
// aspec says and returns how many optional arguments were given.
func (mrb *MrbState) AotEnter(r []Value, args []Value, blk Value, aspec uint32, strict bool) (int, error) {
	return mrb.aotEnter(r, args, blk, aspec, strict, false, true)
}

// AotEnterOptimized binds arguments for a method with literal keyword pairs
// or a block parameter proven to be used only for forwarding.
func (mrb *MrbState) AotEnterOptimized(r []Value, args []Value, blk Value, aspec uint32, strict, keywordPairs, forwardBlock bool) (int, error) {
	return mrb.aotEnter(r, args, blk, aspec, strict, keywordPairs, !forwardBlock)
}

// setEnterKw records, for the compiled method called next with args, whether
// the call passed keywords (as args' last element).
func (mrb *MrbState) setEnterKw(args []Value, kw bool) {
	st := mrb.aot
	if len(args) == 0 {
		st.enterLast = nil
		return
	}
	st.enterLast, st.enterKw = &args[len(args)-1], kw
}

func (mrb *MrbState) aotEnter(r []Value, args []Value, blk Value, aspec uint32, strict, keywordPairs, escapeBlock bool) (int, error) {
	// whether the call passed keywords, when its caller said (setEnterKw);
	// otherwise a trailing Hash beyond the required arguments is taken
	callKw, known := false, false
	if st := mrb.aot; st.enterLast != nil {
		if len(args) > 0 && st.enterLast == &args[len(args)-1] {
			callKw, known = st.enterKw, true
		}
		st.enterLast = nil
	}
	if escapeBlock && aspec&1 != 0 { // an &blk parameter: the block becomes a local the code can keep
		escapeValue(blk)
	}
	m1 := int((aspec >> 18) & 0x1f)
	o := int((aspec >> 13) & 0x1f)
	rest := int((aspec >> 12) & 0x1)
	m2 := int((aspec >> 7) & 0x1f)
	key := int((aspec >> 2) & 0x1f)
	kdictFlag := int((aspec >> 1) & 0x1)
	noblock := (aspec>>23)&0x1 != 0
	kd := 0
	if key > 0 || kdictFlag > 0 {
		kd = 1
	}
	length := m1 + o + rest + m2
	if noblock && !blk.IsNil() {
		return 0, mrb.AotSetExc(mrb.newExc(mrb.argumentError, "no block accepted"))
	}
	kdict := nilValue
	argc := len(args)
	owned := mrb.aot.ownedKw
	mrb.aot.ownedKw = nilValue
	if !keywordPairs && kd == 1 && argc > 0 && args[argc-1].Type() == MrbTTHash && (callKw || !known && (argc > m1+m2 || args[argc-1].basic().flags&hashFlagRuby2Kw != 0)) {
		kdict = args[argc-1]
		if kdictFlag != 0 && kdict != owned {
			// **rest: the generated code takes the keywords out of a copy
			// (without **rest it only reads them: AotKArgN), unless the
			// call made the Hash for this call alone (ownedKw)
			kdict = mrb.hashDup(kdict)
		}
		args = args[:argc-1]
		argc--
	}
	if strict {
		if argc < m1+m2 || (rest == 0 && argc > length) {
			hi := length
			if rest != 0 {
				hi = -1
			}
			return 0, mrb.AotArgnumError(argc, m1+m2, hi)
		}
	} else if length > 1 && (m1+m2 > 0 || o > 1) && argc == 1 && // not |a=1, *b|
		kdict.IsNil() && args[0].Type() == MrbTTArray {
		args = append([]Value(nil), args[0].ary().slice()...)
		argc = len(args)
	}
	skip := 0
	if argc < length {
		mlen := m2
		if argc < m1+m2 {
			mlen = 0
			if m1 < argc {
				mlen = argc - m1
			}
		}
		for i := 0; i < argc-mlen; i++ {
			r[i+1] = args[i]
		}
		for i := argc; i < m1; i++ {
			r[i+1] = nilValue
		}
		for i := 0; i < mlen; i++ {
			r[length-m2+1+i] = args[argc-mlen+i]
		}
		for i := mlen; i < m2; i++ {
			r[length-m2+1+i] = nilValue
		}
		if rest == 1 {
			r[m1+o+1] = mrb.AryNew()
		}
		if o > 0 && argc > m1+m2 {
			skip = argc - m1 - m2
		}
	} else {
		for i := 0; i < m1+o; i++ {
			r[i+1] = args[i]
		}
		rnum := 0
		if rest == 1 {
			rnum = argc - m1 - o - m2
			r[m1+o+1] = mrb.AryNewFrom(args[m1+o : m1+o+rnum])
		}
		if m2 > 0 && argc-m2 > m1 {
			for i := 0; i < m2; i++ {
				r[m1+o+rest+1+i] = args[m1+o+rnum+i]
			}
		}
		skip = o
	}
	kwPos := length + kd
	blkPos := kwPos + 1
	if blkPos < len(r) {
		r[blkPos] = blk
	}
	if kd == 1 {
		if kdict.IsNil() && kdictFlag != 0 {
			kdict = mrb.HashNew() // **rest is a Hash; without it nil is no keywords
		}
		r[kwPos] = kdict
	}
	return skip, nil
}

// AotApost implements OP_APOST: *r[a], r[a+1]..r[a+post] = ary[pre..].
func (mrb *MrbState) AotApost(r []Value, a, pre, post int) {
	r[a] = mrb.vmApost(r[a], r[a:], pre, post)
}

// AotSplatKw is splatKeywords for super(*args): the arguments with the marked
// Hash replaced by the keywords to pass, and whether there are any.
func (mrb *MrbState) AotSplatKw(args []Value) ([]Value, bool) {
	rest, kw, ok := mrb.splatKeywords(args)
	if !ok {
		return args, false
	}
	return append(rest, kw), true
}

// AotSuperForwarded calls bare super with a snapshot of the method's current
// arguments. The compiler uses it when only SUPER consumes ARGARY's results.
func (mrb *MrbState) AotSuperForwarded(self Value, cx *AotCtx, stack []Value, b uint32) (Value, error) {
	if callProfEnabled {
		callProfNote("super forwarded")
	}
	if opStatEnabled {
		opStatPaths[pathSuperFwd]++
	}
	m1 := int((b >> 11) & 0x3f)
	rest := int((b >> 10) & 0x1)
	m2 := int((b >> 5) & 0x1f)
	kd := int((b >> 4) & 0x1)
	if rest == 0 && m2 == 0 && m1 <= 2 && (kd == 0 || stack[1+m1].Type() != MrbTTHash) &&
		cx != nil && cx.Mid != 0 && cx.Super != nil {
		blk := stack[1+m1+kd]
		if blk.IsNil() || blk.Type() == MrbTTProc {
			owner := (*RClass)(cx.Super)
			if owner.super != nil {
				m, found := mrb.FindMethod(owner.super, cx.Mid)
				if m.Defined() {
					// the callee gets the values, or a copy of them: a slice
					// of stack would move the register file of every method
					// with a bare super to the heap (TestSuperForwardedKeepsRegsOnStack)
					if am := m.aot; am != nil && !am.r2kw {
						var a [2]Value
						copy(a[:], stack[1:1+m1])
						return mrb.aotInvokeSuperFast(self, cx.Mid, m, found, am, m1, a[0], a[1], blk)
					}
					if m.frameless() && blk.IsNil() && aspecFits(m.Aspec, m1) {
						return mrb.aotCallGo(m.Func, self, cx.Mid, append([]Value(nil), stack[1:1+m1]...))
					}
				}
			}
		}
	}
	args, keyword, block, err := mrb.aotForwardedArgs(stack, b, true)
	if err != nil {
		return nilValue, err
	}
	kw := keyword.Type() == MrbTTHash
	if kw {
		args = append(args, keyword)
	} else if rest != 0 && m2 == 0 {
		args, kw = mrb.AotSplatKw(args)
	}
	return mrb.AotSuper(self, cx, args, block, kw)
}

// aotInvokeSuperFast calls compiled method am with n (at most 2) arguments.
func (mrb *MrbState) aotInvokeSuperFast(self Value, mid MrbSym, m Method, owner *RClass, am *aotMethod, n int, a0, a1, blk Value) (Value, error) {
	st := mrb.aot
	if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
		if err := mrb.aotEnterSlow(st); err != nil {
			return nilValue, err
		}
	}
	cx := am.cx
	if am.needCtx {
		name := mid
		if m.name != 0 {
			name = m.name
		}
		cx = am.ctxFor(name, unsafe.Pointer(owner))
	}
	st.depth++
	var res Value
	var err error
	switch {
	case n == 0 && blk.IsNil() && am.fn0 != nil:
		res, err = am.fn0(mrb, self, nilValue, cx)
	case n == 1 && blk.IsNil() && am.fn1 != nil:
		res, err = am.fn1(mrb, self, nilValue, cx, a0)
	case n == 2 && blk.IsNil() && am.fn2 != nil:
		res, err = am.fn2(mrb, self, nilValue, cx, a0, a1)
	default:
		var args []Value
		switch n {
		case 1:
			args = []Value{a0}
		case 2:
			args = []Value{a0, a1}
		}
		mrb.setEnterKw(args, false)
		res, err = am.fn(mrb, self, args, blk, cx, nil)
	}
	st.depth--
	return res, err
}

// AotArgAry implements OP_ARGARY when its results must be placed in registers.
// The error is that of the to_a of a value assigned to the *rest parameter.
func (mrb *MrbState) AotArgAry(stack []Value, b uint32) (Value, Value, Value, error) {
	args, keyword, block, err := mrb.aotForwardedArgs(stack, b, false)
	if err != nil {
		return nilValue, nilValue, nilValue, err
	}
	array := mrb.aryValue(args)
	if b&0x10 == 0 {
		return array, block, nilValue, nil
	}
	if keyword.IsNil() {
		keyword = mrb.HashNew() // AotEnter leaves nil when no keywords were given.
	}
	return array, keyword, block, nil
}

func (mrb *MrbState) aotForwardedArgs(stack []Value, b uint32, forCall bool) (args []Value, keyword, block Value, err error) {
	m1 := int((b >> 11) & 0x3f)
	rest := int((b >> 10) & 0x1)
	m2 := int((b >> 5) & 0x1f)
	kd := int((b >> 4) & 0x1)
	st := stack[1:]
	var restv []Value
	front := st[:m1]
	if rest == 1 {
		v := st[m1]
		if v.Type() != MrbTTArray {
			// the method assigned another value to *rest; its to_a is Ruby
			// code: the parameters in front are read before it, as MRI does
			front = append([]Value(nil), front...)
			for _, a := range front {
				mrb.GCProtect(a)
			}
			if v, err = mrb.splat(v); err != nil {
				return nil, nilValue, nilValue, mrb.AotSetExc(objValue(mrb.errExc(err)))
			}
			mrb.GCProtect(v)
		}
		restv = v.ary().slice()
	}
	keyword = nilValue
	size := m1 + len(restv) + m2
	if kd == 1 {
		keyword = st[m1+rest+m2]
		if forCall && keyword.Type() == MrbTTHash {
			size++
		}
	}
	if size != 0 {
		args = make([]Value, 0, size)
		args = append(args, front...)
		args = append(args, restv...)
		args = append(args, st[m1+rest:m1+rest+m2]...)
	}
	return args, keyword, st[m1+rest+m2+kd], nil
}

// AotBlkPush implements OP_BLKPUSH: the block of the register file.
func (mrb *MrbState) AotBlkPush(stack []Value, b uint32) (Value, error) {
	m1 := int((b >> 11) & 0x3f)
	rest := int((b >> 10) & 0x1)
	m2 := int((b >> 5) & 0x1f)
	kd := int((b >> 4) & 0x1)
	off := m1 + rest + m2 + kd + 1
	if off >= len(stack) || stack[off].IsNil() {
		return nilValue, mrb.AotSetExc(mrb.newExc(mrb.localJumpError, "no block given (yield)"))
	}
	return stack[off], nil
}

// AotResolvePureAccessor returns a pointer to the slot an attr_reader of recv
// reads, for a loop that makes no calls while it uses it.
func (mrb *MrbState) AotResolvePureAccessor(recv Value, mid MrbSym) (*Value, bool) {
	m, _ := mrb.FindMethod(mrb.ClassOf(recv), mid)
	if m.special != methodAttrReader || recv.Type() != MrbTTObject {
		return nil, false
	}
	o := mrb.obj(recv)
	if o.shapeID == 0 {
		return nil, false
	}
	i := shapeByID(o.shapeID).slot(m.attr)
	if i < 0 {
		return nil, false
	}
	return &mrb.objVals(o)[i], true
}
