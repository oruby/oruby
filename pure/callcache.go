// Call-site (inline) method caches.
// Port of: no mruby counterpart (mruby has one global method cache,
// vm.c/class.c mrb_method_cache); the scheme is MRI's per-call-site cache.

package pure

const (
	inlineNone uint8 = iota
	inlineIrep
	inlineGoNoFL     // 0-arg Go method that never reads mrb.fl (no mrb.fl save/restore)
	inlineGoPlain    // Go method (methodPlain) called via small callGoPlain helper
	inlineGoSpecial  // Go method with special != 0 called via callGoSpecial helper
	inlineAttrReader // attr_reader: inline shape check + ivs.vals[slot]
	inlineAttrWriter // attr_writer: inline shape check + ivs.vals[slot] write + wb
)

// callCache remembers the method a send instruction found last time: for
// receiver class cls at cls.serial, under name mid. Each send instruction
// of an irep owns one (code.sites, numbered when the irep is decoded). A hit costs three
// compares and skips FindMethod entirely; any change that could alter the
// lookup moves cls.serial (methodsChanged), so a stale entry never matches.
//
// Hot dispatch fields (cls, serial, mid, inlineKind, argc, skipEnter, leaf,
// cd, owner, m.Proc, m.Func) are packed into the first 64-byte cache line.
type callCache struct {
	cls        *RClass
	classID    uint32
	serial     uint32
	mid        MrbSym // super reuses one site under the names a method is called by
	inlineKind uint8
	argc       uint8
	skipEnter  bool
	leaf       bool
	// picked is set once the fast call path was chosen, nil invoke meaning "generic"
	picked bool
	// listed: the site is in mrb.dirtyCallCaches (once: a site whose
	// nursery class survives misses again and again until a full GC)
	listed bool
	_      [2]byte
	// cd: with inlineIrep, the method's decoded code in this state
	cd    *code
	owner *RClass
	m     Method

	invoke invoker
	// state of the special invokers (Class#new, attr_*), apart so that the
	// fields every send reads stay compact
	ext *siteExt
}

type picEntry struct {
	cls        *RClass
	classID    uint32
	serial     uint32
	mid        MrbSym
	inlineKind uint8
	argc       uint8
	skipEnter  bool
	leaf       bool
	picked     bool
	cd         *code
	owner      *RClass
	m          Method
	invoke     invoker
}

func swapPicEntry(cc *callCache, e *picEntry) {
	cc.cls, e.cls = e.cls, cc.cls
	cc.classID, e.classID = e.classID, cc.classID
	cc.serial, e.serial = e.serial, cc.serial
	cc.mid, e.mid = e.mid, cc.mid
	cc.inlineKind, e.inlineKind = e.inlineKind, cc.inlineKind
	cc.argc, e.argc = e.argc, cc.argc
	cc.skipEnter, e.skipEnter = e.skipEnter, cc.skipEnter
	cc.leaf, e.leaf = e.leaf, cc.leaf
	cc.picked, e.picked = e.picked, cc.picked
	cc.cd, e.cd = e.cd, cc.cd
	cc.owner, e.owner = e.owner, cc.owner
	cc.m, e.m = e.m, cc.m
	cc.invoke, e.invoke = e.invoke, cc.invoke
}

// pickedForOtherArgc reports whether the site or one of its polymorphic
// entries chose its fast path for a call with other than argc arguments.
// The invokers take the argument count from the entry, so a site whose
// count varies (opSplatSend) must not reach such an entry. The primary
// entry alone is not enough: a minor GC that frees the primary's class
// clears only the primary and keeps the polymorphic entries, so the next
// call can pick a new primary for this argc while an old entry still
// holds another (a stale register then went in as an argument).
func (cc *callCache) pickedForOtherArgc(argc uint8) bool {
	if cc.picked && cc.argc != argc {
		return true
	}
	if cc.ext != nil {
		for i := uint8(0); i < cc.ext.picLen; i++ {
			if e := &cc.ext.pic[i]; e.picked && e.argc != argc {
				return true
			}
		}
	}
	return false
}

// siteExt is the extra state of a Class#new, attr_reader/attr_writer, or polymorphic site.
type siteExt struct {
	// Class#new (invokeNew): the initialize of class initFor at
	// initFor.serial, and how to run it
	initFor    *RClass
	initSerial uint32
	initM      Method
	initOwner  *RClass
	initKind   uint8 // 0 generic (Class#new itself), 1 bytecode, 2 Go
	initSkip   bool  // the bytecode initialize's OP_ENTER can be skipped

	// attr_reader/attr_writer: the variable's slot
	ivc ivCache

	// 4-way PIC: primary entry on callCache + up to 3 secondary entries here.
	pic     [3]picEntry
	picLen  uint8
	picNext uint8
}

// isSendOp reports whether op can send a method (so gets a call site).
func isSendOp(op Opcode) bool {
	switch op {
	case OpSEND, OpSEND0, OpSENDB, OpSSEND, OpSSEND0, OpSSENDB, OpSUPER,
		OpGETIDX, OpGETIDX0, OpSETIDX,
		OpADD, OpSUB, OpMUL, OpDIV, OpADDI, OpSUBI,
		OpEQ, OpLT, OpLE, OpGT, OpGE:
		return true
	}
	return false
}

// lookupAt is FindMethod behind the call-site cache cc (nil for sends that
// come from Go).
func (mrb *MrbState) lookupAt(cc *callCache, cls *RClass, mid MrbSym) (Method, *RClass) {
	if cc != nil {
		if cc.cls == cls && cc.serial == cls.serial && cc.mid == mid {
			return cc.m, cc.owner
		}
		if cc.ext != nil {
			for i := uint8(0); i < cc.ext.picLen; i++ {
				e := &cc.ext.pic[i]
				if e.cls == cls && e.serial == cls.serial && e.mid == mid {
					swapPicEntry(cc, e)
					return cc.m, cc.owner
				}
			}
		}
	}
	m, owner := mrb.FindMethod(cls, mid)
	if cc != nil {
		ext := cc.ext
		if cc.cls != nil {
			if ext == nil {
				ext = &siteExt{}
			}
			var idx uint8
			if ext.picLen < 3 {
				idx = ext.picLen
				ext.picLen++
			} else {
				idx = ext.picNext
				ext.picNext = (ext.picNext + 1) % 3
			}
			ext.pic[idx] = picEntry{
				cls: cc.cls, classID: cc.classID, serial: cc.serial, mid: cc.mid, m: cc.m, owner: cc.owner,
				invoke: cc.invoke, picked: cc.picked, skipEnter: cc.skipEnter,
				argc: cc.argc, inlineKind: cc.inlineKind, leaf: cc.leaf, cd: cc.cd,
			}
		}
		*cc = callCache{cls: cls, classID: classIDOf(cls), serial: cls.serial, mid: mid, m: m, owner: owner, ext: ext, listed: cc.listed}
		if mrb.nurseryStart != 0 && ((cls != nil && mrb.isNurseryVal(cls.val)) ||
			(owner != nil && mrb.isNurseryVal(owner.val)) ||
			(m.Proc != nil && mrb.isNurseryVal(m.Proc.val))) {
			mrb.noteDirtyCallCache(cc)
		}
	}
	return m, owner
}
