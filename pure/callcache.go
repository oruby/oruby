// Call-site (inline) method caches.
// Port of: no mruby counterpart (mruby has one global method cache,
// vm.c/class.c mrb_method_cache); the scheme is MRI's per-call-site cache.

package pure

// callCache remembers the method a send instruction found last time: for
// receiver class cls at cls.serial, under name mid. Each send instruction
// of an irep owns one (code.sites, numbered when the irep is decoded). A hit costs three
// compares and skips FindMethod entirely; any change that could alter the
// lookup moves cls.serial (methodsChanged), so a stale entry never matches.
type callCache struct {
	cls    *RClass
	serial uint32
	mid    MrbSym // super reuses one site under the names a method is called by
	m      Method
	owner  *RClass

	// the fast call path chosen for this site and method (invoker.go);
	// picked is set once the choice was made, nil invoke meaning "generic"
	invoke    invoker
	picked    bool
	skipEnter bool
	argc      uint8
	// inlineIrep: invoke is invokeIrep, which the dispatch loop does itself
	// for SEND/SSEND (vm.go), without a call
	inlineIrep bool
	// inlineGo: invoke is invokeGo for a method that runs frameless, which
	// the dispatch loop calls itself for SEND/SSEND
	inlineGo bool

	// state of the special invokers (Class#new, attr_*), apart so that the
	// fields every send reads stay within two cache lines
	ext *siteExt
}

// siteExt is the extra state of a Class#new or attr_reader/attr_writer site.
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
	if cc != nil && cc.cls == cls && cc.serial == cls.serial && cc.mid == mid {
		return cc.m, cc.owner
	}
	m, owner := mrb.FindMethod(cls, mid)
	if cc != nil {
		*cc = callCache{cls: cls, serial: cls.serial, mid: mid, m: m, owner: owner}
	}
	return m, owner
}
