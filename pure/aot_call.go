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
	mid     MrbSym
	vis     uint8
	goArgc  uint8 // bit n: a Go method that runs frameless with n (0..2) arguments
	erbKind uint8 // erb_fast.go fast path kind (0 = none)
}

func (e *aotEntry) fill(mrb *MrbState, cls *RClass, mid MrbSym) {
	m, owner := mrb.FindMethod(cls, mid)
	*e = aotEntry{cls: cls, serial: cls.serial, mid: mid, vis: m.Vis, m: m, owner: owner, erbKind: mrb.pickErbAotKind(cls, owner, mid, m)}
	if mrb.nurseryStart != 0 && (mrb.isNurseryVal(cls.val) ||
		(owner != nil && mrb.isNurseryVal(owner.val)) ||
		(m.Proc != nil && mrb.isNurseryVal(m.Proc.val))) {
		mrb.noteDirtyAotEntry(e)
	}
	if m.aot != nil && !m.aot.needCtx {
		e.am = m.aot
	} else if m.frameless() {
		for n := 0; n <= 2; n++ {
			if aspecFits(m.Aspec, n) {
				e.goArgc |= 1 << n
			}
		}
	}
}

// aotCallGo calls Go method fn frameless with args (in the argument buffer
// or the caller's own slice).
func (mrb *MrbState) aotCallGo(fn MrbFuncV, recv Value, args []Value) (Value, error) {
	c := mrb.c
	saved := mrb.fl
	mrb.fl = framelessCall{c: c, ci: c.ci, args: args, active: true}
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
	ivc  ivCache       // attr_reader / attr_writer slot
	init aotEntry      // Class#new: initialize of the class last made
	cc   aotConstEntry // OpGETCONST inline cache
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
	e := &ic.ensureExt().init
	if e.cls != klass || e.serial != klass.serial {
		e.fill(mrb, klass, mrb.sym.initialize)
	}
	return e
}

// aotLookup returns the cache entry for mid on receiver class cls: ic's, or
// for a site without one (ic nil) the state's method cache's. The entry is
// read before the call it leads to (a nested call may refill a shared one).
func (mrb *MrbState) aotLookup(ic *AotIC, cls *RClass, mid MrbSym) *aotEntry {
	var e *aotEntry
	if ic != nil {
		e = &ic.aotEntry
	} else {
		h := uint32(uintptr(unsafe.Pointer(cls))>>4) ^ uint32(mid)*0x9e3779b1
		e = &mrb.aot.mcache[(h^h>>16)&(aotMcacheSize-1)]
	}
	if e.cls != cls || e.serial != cls.serial || e.mid != mid || aotNoCache {
		e.fill(mrb, cls, mid)
	}
	return e
}

// aotNoCache (ORUBY_AOT_NOCACHE=1) looks every compiled call up again, to
// tell a stale cached method from a miscompile.
var aotNoCache = os.Getenv("ORUBY_AOT_NOCACHE") == "1"

const aotMcacheSize = 512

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
	e := mrb.aotLookup(nil, mrb.ClassOf(recv), mid)
	return mrb.aotDispatch(self, recv, mid, e.m, e.owner, args, blk, fcall, kw)
}

// AotCall0 calls a method without arguments.
func (mrb *MrbState) AotCall0(self, recv Value, mid MrbSym, fcall bool) (Value, error) {
	return mrb.AotCall0IC(self, recv, mid, fcall, nil)
}

// AotCall1 calls a method with one argument.
func (mrb *MrbState) AotCall1(self, recv Value, mid MrbSym, a Value, fcall bool) (Value, error) {
	return mrb.AotCall1IC(self, recv, mid, a, fcall, nil)
}

// AotCall2 calls a method with two arguments.
func (mrb *MrbState) AotCall2(self, recv Value, mid MrbSym, a, b Value, fcall bool) (Value, error) {
	return mrb.AotCall2IC(self, recv, mid, a, b, fcall, nil)
}

// AotCall0IC is AotCall0 through the site's inline cache ic.
func (mrb *MrbState) AotCall0IC(self, recv Value, mid MrbSym, fcall bool, ic *AotIC) (Value, error) {
	e := mrb.aotLookup(ic, mrb.ClassOf(recv), mid)
	if fcall || e.vis == VisPublic {
		if e.erbKind != 0 {
			if res, ok := mrb.runErbAot0(e.erbKind, recv); ok {
				if mrb.exc != nil {
					return nilValue, mrb.AotErr()
				}
				return res, nil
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
			if am.fn0 != nil {
				res, err = am.fn0(mrb, recv, nilValue, am.cx)
			} else {
				mrb.setEnterKw(nil, false)
				res, err = am.fn(mrb, recv, nil, nilValue, am.cx, nil)
			}
			st.depth--
			return res, err
		}
		if e.goArgc&1 != 0 {
			return mrb.aotCallGo(e.m.Func, recv, nil)
		}
		if e.m.special == methodClassNew {
			klass := recv.class()
			if ie := mrb.aotInit(ic, klass); ie.am != nil && ie.am.fn0 != nil {
				obj := mrb.allocObject(klass)
				if _, err := mrb.aotRun0(ie.am, obj); err != nil {
					return nilValue, err
				}
				return obj, nil
			}
		}
		if e.m.special == methodAttrReader {
			if ic == nil {
				return mrb.IVGet(recv, e.m.attr), nil
			}
			return mrb.getIV(&ic.ensureExt().ivc, recv, e.m.attr), nil
		}
	}
	return mrb.aotDispatch(self, recv, mid, e.m, e.owner, nil, nilValue, fcall, false)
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

// AotCall1IC is AotCall1 through the site's inline cache ic.
func (mrb *MrbState) AotCall1IC(self, recv Value, mid MrbSym, a Value, fcall bool, ic *AotIC) (Value, error) {
	e := mrb.aotLookup(ic, mrb.ClassOf(recv), mid)
	if fcall || e.vis == VisPublic {
		if e.erbKind != 0 {
			if res, ok := mrb.runErbAot1(e.erbKind, recv, a); ok {
				if mrb.exc != nil {
					return nilValue, mrb.AotErr()
				}
				return res, nil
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
		if e.m.special == methodAryPush && recv.Type() == MrbTTArray && !recv.basic().frozen {
			// Array#<<, the builtin: append here (no frame, no Go-method call)
			ra := recv.ary()
			ra.a = aryPush(ra.a, a)
			mrb.wb(&ra.RBasic, a)
			return recv, nil
		}
		if e.goArgc&2 != 0 {
			st := mrb.aot
			args, n := st.aotArgs(a)
			res, err := mrb.aotCallGo(e.m.Func, recv, args)
			st.release(n)
			return res, err
		}
		if e.m.special == methodClassNew {
			klass := recv.class()
			if ie := mrb.aotInit(ic, klass); ie.am != nil && ie.am.fn1 != nil {
				obj := mrb.allocObject(klass)
				if _, err := mrb.aotRun1(ie.am, obj, a); err != nil {
					return nilValue, err
				}
				return obj, nil
			}
		}
		if e.m.special == methodAttrWriter && ic != nil {
			if err := mrb.setIV(&ic.ensureExt().ivc, recv, e.m.attr, a); err != nil {
				return nilValue, mrb.aotPend(err)
			}
			return a, nil
		}
	}
	st := mrb.aot
	args, n := st.aotArgs(a)
	res, err := mrb.aotDispatch(self, recv, mid, e.m, e.owner, args, nilValue, fcall, false)
	st.release(n)
	return res, err
}

// AotCall2IC is AotCall2 through the site's inline cache ic.
func (mrb *MrbState) AotCall2IC(self, recv Value, mid MrbSym, a, b Value, fcall bool, ic *AotIC) (Value, error) {
	e := mrb.aotLookup(ic, mrb.ClassOf(recv), mid)
	st := mrb.aot
	if fcall || e.vis == VisPublic {
		if e.erbKind != 0 {
			if res, ok := mrb.runErbAot2(e.erbKind, recv, a, b); ok {
				if mrb.exc != nil {
					return nilValue, mrb.AotErr()
				}
				return res, nil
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
		if e.goArgc&4 != 0 {
			args, n := st.aotArgs(a, b)
			res, err := mrb.aotCallGo(e.m.Func, recv, args)
			st.release(n)
			return res, err
		}
		if e.m.special == methodClassNew {
			klass := recv.class()
			if ie := mrb.aotInit(ic, klass); ie.am != nil && ie.am.fn2 != nil {
				obj := mrb.allocObject(klass)
				if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
					if err := mrb.aotEnterSlow(st); err != nil {
						return nilValue, err
					}
				}
				st.depth++
				_, err := ie.am.fn2(mrb, obj, nilValue, ie.am.cx, a, b)
				st.depth--
				if err != nil {
					return nilValue, err
				}
				return obj, nil
			}
		}
	}
	args, n := st.aotArgs(a, b)
	res, err := mrb.aotDispatch(self, recv, mid, e.m, e.owner, args, nilValue, fcall, false)
	st.release(n)
	return res, err
}

func (mrb *MrbState) aotRun0(am *aotMethod, recv Value) (Value, error) {
	st := mrb.aot
	if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
		if err := mrb.aotEnterSlow(st); err != nil {
			return nilValue, err
		}
	}
	st.depth++
	res, err := am.fn0(mrb, recv, nilValue, am.cx)
	st.depth--
	return res, err
}

func (mrb *MrbState) aotRun1(am *aotMethod, recv, a Value) (Value, error) {
	st := mrb.aot
	if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
		if err := mrb.aotEnterSlow(st); err != nil {
			return nilValue, err
		}
	}
	st.depth++
	res, err := am.fn1(mrb, recv, nilValue, am.cx, a)
	st.depth--
	return res, err
}

func (mrb *MrbState) aotStackError() error {
	mrb.exc = mrb.newExc(mrb.makeSysStackError(), "stack level too deep").basic()
	return mrb.AotErr()
}

// aotDispatch calls method m (found in owner) on recv.
func (mrb *MrbState) aotDispatch(self, recv Value, mid MrbSym, m Method, owner *RClass, args []Value, blk Value, fcall, kw bool) (Value, error) {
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
		return mrb.aotMissing(recv, mid, args, blk, kw, false)
	}
	if !fcall && m.Vis != VisPublic {
		if m.Vis == VisPrivate || !mrb.IsKindOf(self, realOwner(owner)) {
			if mm, _ := mrb.FindMethod(mrb.ClassOf(recv), mrb.sym.methodMissing); mm.Defined() && mm.rubyCode() {
				return mrb.aotMissing(recv, mid, args, blk, kw, false)
			}
			what := "private"
			if m.Vis == VisProtected {
				what = "protected"
			}
			mrb.exc = mrb.newExc(mrb.noMethodError, what+" method '"+mrb.Name(mid)+"' called for "+mrb.describeForError(recv)).basic()
			return nilValue, mrb.AotErr()
		}
	}
	return mrb.aotInvoke(recv, mid, m, owner, args, blk, kw)
}

// aotInvoke runs a found method m.
func (mrb *MrbState) aotInvoke(recv Value, mid MrbSym, m Method, owner *RClass, args []Value, blk Value, kw bool) (Value, error) {
	if kw && len(args) > 0 {
		if h := args[len(args)-1]; h.Type() == MrbTTHash && h.hash().size() == 0 {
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
		st.depth++
		var res Value
		var err error
		if blk.IsNil() && !kw {
			switch {
			case len(args) == 0 && am.fn0 != nil:
				res, err = am.fn0(mrb, recv, nilValue, cx)
			case len(args) == 1 && am.fn1 != nil:
				res, err = am.fn1(mrb, recv, nilValue, cx, args[0])
			case len(args) == 2 && am.fn2 != nil:
				res, err = am.fn2(mrb, recv, nilValue, cx, args[0], args[1])
			default:
				mrb.setEnterKw(args, false)
				res, err = am.fn(mrb, recv, args, nilValue, cx, nil)
			}
		} else {
			mrb.setEnterKw(args, kw)
			res, err = am.fn(mrb, recv, args, blk, cx, nil)
		}
		st.depth--
		return res, err
	}
	if m.special == methodClassNew && blk.IsNil() && !kw {
		return mrb.aotNew(recv, args)
	}
	if m.frameless() && blk.IsNil() && !kw && aspecFits(m.Aspec, len(args)) {
		return mrb.aotCallGo(m.Func, recv, args)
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
	mm, owner := mrb.FindMethod(mrb.ClassOf(recv), mrb.sym.methodMissing)
	if !mm.Defined() || mm.Func != nil && owner == mrb.basicObjectClass {
		if isSuper {
			mrb.exc = mrb.errExc(mrb.errorf(mrb.noMethodError, "super: no superclass method '%s' for %s", mrb.Name(mid), mrb.describeForError(recv)))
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

// AotSuper calls the super method of the current method context.
func (mrb *MrbState) AotSuper(self Value, cx *AotCtx, args []Value, blk Value, kw bool) (Value, error) {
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
		res, err := bd.fn(mrb, bd.self, args, nilValue, bd.cx, bd.env)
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
	mrb.AotInit()
	if cx == nil {
		cx = mrb.aot.topCx
	}
	// a block is reused with env (when it is released and nothing escaped),
	// up to aotEnvBlocks per env: one made in a loop is left to the GC
	track := !lambda && env != nil && len(env.blocks) < aotEnvBlocks
	var bp *aotBlockProc
	if c := mrb.c; track && len(c.freeAotBlk) > 0 {
		bp = c.freeAotBlk[len(c.freeAotBlk)-1]
		c.freeAotBlk = c.freeAotBlk[:len(c.freeAotBlk)-1]
	} else {
		bp = &aotBlockProc{}
	}
	bd := &bp.bd
	aspec := MrbAspec(sig.Aspec)
	*bd = aotBlock{fn: fn, self: outerSelf, cx: cx, env: env,
		direct:   sig.Direct && lambda && sig.Known && aspec&^ArgsReq(31) == 0,
		pairArgs: sig.Known && aspec == ArgsReq(2), sigKnown: sig.Known, aspec: aspec, params: sig.Params}
	p := &bp.p
	pval := p.val
	*p = RProc{fn: callAotBlockFrame, aot: bd}
	p.tt, p.val = MrbTTProc, pval
	p.setClass(mrb.procClass)
	if !mrb.objOwnsSlot(&p.RBasic) {
		// new, or a pooled proc the GC freed while its frame still ran (the
		// frame's registers are not roots): its id may be another object's
		p.val = 0
		mrb.registerObj(&p.RBasic)
	} else {
		// a reused proc is protected for this frame as a new one is
		mrb.GCProtect(p.val)
	}
	if track {
		env.blocks = append(env.blocks, bp)
	}
	if lambda {
		p.flags |= procStrict
		// a lambda is a value Ruby code can keep; a block goes straight to
		// the call it is written for and escapes only through it
		escapeProc(p)
	}
	if cx.Cref != nil {
		p.tc = cx.Cref.Class.Class()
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

// callAotBlockFrame uses the Proc already installed by the caller. Storing a bound
// method value in the Proc would allocate even when the Proc itself is reused.
func callAotBlockFrame(mrb *MrbState, self Value) Value {
	return mrb.goFrame().proc.aot.call(mrb, self)
}

// call runs a compiled block the VM or a Go method called (Yield, CallProc,
// define_method, instance_exec).
func (bd *aotBlock) call(mrb *MrbState, self Value) Value {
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
			nc := *cx
			if ci.tc != nil {
				nc.DefTarget = ci.tc.Value()
				nc.Mid, nc.Super = ci.mid, unsafe.Pointer(ci.tc)
			}
			cx = &nc
		case p.flags&procScope != 0 && p.tc != nil:
			// instance_exec / class_exec: def goes to the given class
			nc := *cx
			nc.DefTarget = p.tc.Value()
			cx = &nc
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
	c := mrb.c
	if n < len(c.freeAotEnv) {
		if l := c.freeAotEnv[n]; len(l) > 0 {
			env := l[len(l)-1]
			c.freeAotEnv[n] = l[:len(l)-1]
			env.Up, env.Root = up, unsafe.Pointer(c)
			env.ci, env.seq = c.ci, c.aotSeq
			c.aotSeq++
			return env
		}
	}
	c.aotSeq++
	return &AotEnv{R: make([]Value, n), Up: up, Root: unsafe.Pointer(c), ci: c.ci, seq: c.aotSeq - 1}
}

// aotEnvBlocks bounds the blocks an env keeps for reuse.
const aotEnvBlocks = 32

// AotEnvRelease ends the env of a compiled frame that returns (generated
// for the pure runtime after env.Done): unless a block made with it
// escaped, it is cleared and kept for the next frame of that size, as
// Context.releaseEnv does for bytecode.
func (mrb *MrbState) AotEnvRelease(env *AotEnv) {
	if env == nil || env.escaped {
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
	for _, bp := range env.blocks {
		// one the GC freed has a stale id: AotBlockSig registers it again
		if len(c.freeAotBlk) < 4*maxFreePE {
			pval := bp.p.val
			*bp = aotBlockProc{}
			bp.p.val = pval
			bp.p.tt = MrbTTProc
			c.freeAotBlk = append(c.freeAotBlk, bp)
		}
	}
	clear(env.R)
	clear(env.blocks)
	*env = AotEnv{R: env.R, blocks: env.blocks[:0]}
	c.freeAotEnv[n] = append(c.freeAotEnv[n], env)
}

// AotArgs returns the arguments of the running Go method; a keyword Hash is
// the last one.
func (mrb *MrbState) AotArgs() ([]Value, Value) {
	if mrb.frameless() {
		return append([]Value(nil), mrb.fl.args...), nilValue
	}
	return append([]Value(nil), mrb.GetArgs()...), mrb.GetArgsBlock()
}

// AotBlockArgs spreads a single Array argument for a block with more than
// one parameter.
func (mrb *MrbState) AotBlockArgs(args []Value) []Value {
	if len(args) == 1 && args[0].Type() == MrbTTArray {
		return append([]Value(nil), args[0].ary().a...)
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
	if !keywordPairs && kd == 1 && argc > 0 && args[argc-1].Type() == MrbTTHash && (callKw || !known && argc > m1+m2 || args[argc-1].basic().flags&hashFlagRuby2Kw != 0) {
		kdict = args[argc-1]
		if kdictFlag != 0 {
			// **rest: the generated code takes the keywords out of a copy
			// (without **rest it only reads them: AotKArgN)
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
	} else if length > 1 && argc == 1 && args[0].Type() == MrbTTArray {
		args = append([]Value(nil), args[0].ary().a...)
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

// AotSuperForwarded calls bare super with a snapshot of the method's current
// arguments. The compiler uses it when only SUPER consumes ARGARY's results.
func (mrb *MrbState) AotSuperForwarded(self Value, cx *AotCtx, stack []Value, b uint32) (Value, error) {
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
					if am := m.aot; am != nil && !am.r2kw {
						return mrb.aotInvokeSuperFast(self, cx.Mid, m, found, am, stack[1:1+m1], blk)
					}
					if m.frameless() && blk.IsNil() && aspecFits(m.Aspec, m1) {
						return mrb.aotCallGo(m.Func, self, stack[1:1+m1])
					}
				}
			}
		}
	}
	args, keyword, block := aotForwardedArgs(stack, b, true)
	kw := keyword.Type() == MrbTTHash
	if kw {
		args = append(args, keyword)
	}
	return mrb.AotSuper(self, cx, args, block, kw)
}

func (mrb *MrbState) aotInvokeSuperFast(self Value, mid MrbSym, m Method, owner *RClass, am *aotMethod, args []Value, blk Value) (Value, error) {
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
	if blk.IsNil() {
		switch {
		case len(args) == 0 && am.fn0 != nil:
			res, err = am.fn0(mrb, self, nilValue, cx)
		case len(args) == 1 && am.fn1 != nil:
			res, err = am.fn1(mrb, self, nilValue, cx, args[0])
		case len(args) == 2 && am.fn2 != nil:
			res, err = am.fn2(mrb, self, nilValue, cx, args[0], args[1])
		default:
			mrb.setEnterKw(args, false)
			res, err = am.fn(mrb, self, args, nilValue, cx, nil)
		}
	} else {
		mrb.setEnterKw(args, false)
		res, err = am.fn(mrb, self, args, blk, cx, nil)
	}
	st.depth--
	return res, err
}

// AotArgAry implements OP_ARGARY when its results must be placed in registers.
func (mrb *MrbState) AotArgAry(stack []Value, b uint32) (Value, Value, Value) {
	args, keyword, block := aotForwardedArgs(stack, b, false)
	array := mrb.aryValue(args)
	if b&0x10 == 0 {
		return array, block, nilValue
	}
	if keyword.IsNil() {
		keyword = mrb.HashNew() // AotEnter leaves nil when no keywords were given.
	}
	return array, keyword, block
}

func aotForwardedArgs(stack []Value, b uint32, forCall bool) (args []Value, keyword, block Value) {
	m1 := int((b >> 11) & 0x3f)
	rest := int((b >> 10) & 0x1)
	m2 := int((b >> 5) & 0x1f)
	kd := int((b >> 4) & 0x1)
	st := stack[1:]
	var restv []Value
	if rest == 1 && st[m1].Type() == MrbTTArray {
		restv = st[m1].ary().a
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
		args = append(args, st[:m1]...)
		args = append(args, restv...)
		args = append(args, st[m1+rest:m1+rest+m2]...)
	}
	return args, keyword, st[m1+rest+m2+kd]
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
	t := &recv.obj().ivs
	if t.shape == nil {
		return nil, false
	}
	i := t.shape.slot(m.attr)
	if i < 0 {
		return nil, false
	}
	return &t.vals[i], true
}
