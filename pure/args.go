// Arguments of a running Go method.
// Port of: src/class.c (mrb_get_args)

package pure

func (mrb *MrbState) goFrame() *CallInfo { return mrb.c.cis[mrb.c.ci] }

// framelessCall describes the Go method running without a frame of its own
// (invokeGo): its arguments, read in place from the caller's registers. It
// applies while the caller's frame (ci in context c) is the current one; a
// Ruby call the method makes pushes frames above it, whose Go methods read
// their own frames.
type framelessCall struct {
	c      *Context
	ci     int
	args   []Value
	blk    Value // a compiled block (methodFlagFramelessBlock), else nil
	mid    MrbSym
	active bool
}

// frameless reports whether the running Go method was called without a
// frame. Such a call has no block and no keyword arguments (invokeGo only
// makes it for sites with neither).
func (mrb *MrbState) frameless() bool {
	return mrb.fl.c == mrb.c && mrb.fl.ci == mrb.c.ci
}

// rubyCaller is the frame that called the running Go method, whether or not
// the method has one of its own; nil at the bottom of the stack.
func (mrb *MrbState) rubyCaller() *CallInfo {
	i := mrb.c.ci
	if !mrb.frameless() {
		i--
	}
	if i < 0 {
		return nil
	}
	return mrb.c.cis[i]
}

// ValueSlice is []Value with Slice/Len/Item helpers matching oruby's RArgs.
type ValueSlice []Value

func (s ValueSlice) Slice() []Value { return s }
func (s ValueSlice) Len() int       { return len(s) }
func (s ValueSlice) Item(i int) Value {
	if i < 0 || i >= len(s) {
		return nilValue
	}
	return s[i]
}

func (s ValueSlice) ItemDef(i int, def Value) Value {
	if i >= 0 && i < len(s) {
		return s[i]
	}
	return def
}

func (s ValueSlice) ItemDefInt(i, def int) int {
	if i >= 0 && i < len(s) && s[i].IsInt() {
		return int(s[i].Int())
	}
	return def
}

// GetArgsWithBlock returns positional arguments and the block argument.
func (mrb *MrbState) GetArgsWithBlock() (ValueSlice, Value) {
	return mrb.GetArgs(), mrb.GetArgsBlock()
}

// GetArgsWithIterBlock is GetArgsWithBlock for a method that only calls
// its block (or passes it on) before it returns, never keeping it, such as
// String#gsub: the block stays lazy (iterBlock).
func (mrb *MrbState) GetArgsWithIterBlock() (ValueSlice, Value) {
	return mrb.GetArgs(), mrb.iterBlock()
}

// KeywordArgsValue returns the keyword arguments hash for the current frame, or nil.
func (mrb *MrbState) KeywordArgsValue() Value {
	if mrb.frameless() {
		return nilValue
	}
	ci := mrb.goFrame()
	if !ci.kw {
		return nilValue
	}
	kw := mrb.c.stack[ci.base+mrb.kwIndex(ci)]
	if kw.Type() != MrbTTHash {
		return nilValue
	}
	return kw
}

// GetArgs returns the positional arguments. A keyword hash the method does
// not take is the last positional argument.
func (mrb *MrbState) GetArgs() ValueSlice {
	if mrb.fl.c == mrb.c && mrb.fl.ci == mrb.c.ci {
		return mrb.fl.args
	}
	return mrb.getArgsFramed()
}

//go:noinline
func (mrb *MrbState) getArgsFramed() ValueSlice {
	ci := mrb.goFrame()
	args := mrb.frameArgs(ci)
	if ci.kw {
		kw := mrb.c.stack[ci.base+mrb.kwIndex(ci)]
		if kw.Type() == MrbTTHash && kw.hash().size() > 0 {
			args = append(append([]Value(nil), args...), kw)
		}
	}
	return args
}

// positionalArgs is GetArgs without the keyword Hash, for a method that
// takes keywords itself (KeywordArgsValue).
func (mrb *MrbState) positionalArgs() ValueSlice {
	if mrb.fl.c == mrb.c && mrb.fl.ci == mrb.c.ci {
		return mrb.fl.args
	}
	return mrb.positionalArgsFramed()
}

//go:noinline
func (mrb *MrbState) positionalArgsFramed() ValueSlice {
	return mrb.frameArgs(mrb.goFrame())
}

// GetArgsFirst returns the first argument, or nil.
func (mrb *MrbState) GetArgsFirst() Value {
	if mrb.fl.c == mrb.c && mrb.fl.ci == mrb.c.ci {
		if len(mrb.fl.args) > 0 {
			return mrb.fl.args[0]
		}
		return nilValue
	}
	return mrb.getArgsFirstFramed()
}

//go:noinline
func (mrb *MrbState) getArgsFirstFramed() Value {
	a := mrb.getArgsFramed()
	if len(a) == 0 {
		return nilValue
	}
	return a[0]
}

// GetArgs2 returns the first two arguments, or nil (or defaults if given).
func (mrb *MrbState) GetArgs2(defaults ...any) (Value, Value) {
	a := mrb.GetArgs()
	v1, v2 := nilValue, nilValue
	if len(a) > 0 {
		v1 = a[0]
	} else if len(defaults) > 0 {
		v1 = mrb.Value(defaults[0])
	}
	if len(a) > 1 {
		v2 = a[1]
	} else if len(defaults) > 1 {
		v2 = mrb.Value(defaults[1])
	}
	return v1, v2
}

// GetArgsCount returns the number of positional arguments.
func (mrb *MrbState) GetArgsCount() int {
	if mrb.fl.c == mrb.c && mrb.fl.ci == mrb.c.ci {
		return len(mrb.fl.args)
	}
	return mrb.getArgsCountFramed()
}

//go:noinline
func (mrb *MrbState) getArgsCountFramed() int {
	return len(mrb.frameArgs(mrb.goFrame()))
}

// GetArgsKw returns the keyword argument hash, or nil.
func (mrb *MrbState) GetArgsKw() Value {
	if mrb.frameless() {
		return nilValue
	}
	ci := mrb.goFrame()
	if !ci.kw {
		return nilValue
	}
	return mrb.c.stack[ci.base+mrb.kwIndex(ci)]
}

// GetArgsBlock returns the block argument (nil Value when none). The block
// counts as captured (escapeProc): the method may keep it. A method that
// only calls it while it runs uses iterBlock.
func (mrb *MrbState) GetArgsBlock() Value {
	blk := mrb.iterBlock()
	if callProfEnabled {
		mid := mrb.fl.mid
		if !mrb.frameless() {
			mid = mrb.goFrame().mid
		}
		mrb.noteEscape(blk, "Go method", mid)
	}
	escapeValue(blk)
	return blk
}

// iterBlock returns the block argument for a method that only calls it (or
// passes it to another call) before it returns, never keeping it: an
// iterator such as Array#each. The block stays lazy.
func (mrb *MrbState) iterBlock() Value {
	if mrb.frameless() {
		return mrb.fl.blk
	}
	ci := mrb.goFrame()
	return mrb.c.stack[ci.base+ciBidx(ci)]
}

// getArgsIterBlock is GetArgsWithBlock for an iterator (see iterBlock).
func (mrb *MrbState) getArgsIterBlock() (ValueSlice, Value) {
	return mrb.GetArgs(), mrb.iterBlock()
}

// BlockGiven reports whether the running Go method got a block.
func (mrb *MrbState) BlockGiven() bool { return !mrb.iterBlock().IsNil() }

// HashRef is a Value-compatible handle to an RHash for oruby's gem API.
type HashRef struct {
	mrb *MrbState
	h   *RHash
}

func (hr HashRef) Value() Value {
	if hr.h == nil {
		return nilValue
	}
	return hr.h.Value()
}

func (hr HashRef) Size(_ Value) int {
	if hr.h == nil {
		return 0
	}
	return hr.h.size()
}

func (hr HashRef) EmptyP() bool { return hr.h == nil || hr.h.size() == 0 }

func (hr HashRef) KeyP(k Value) bool {
	if hr.h == nil {
		return false
	}
	_, ok := hr.h.get(hr.mrb, k)
	return ok
}

func (hr HashRef) Get(k Value) Value {
	if hr.h == nil {
		return nilValue
	}
	v, ok := hr.h.get(hr.mrb, k)
	if !ok {
		return hr.h.ifnone
	}
	return v
}

// KeywordArgs returns the keyword argument hash passed to the current Go method.
func (mrb *MrbState) KeywordArgs() HashRef {
	kw := mrb.GetArgsKw()
	if kw.Type() != MrbTTHash {
		return HashRef{mrb: mrb}
	}
	return HashRef{mrb: mrb, h: kw.hash()}
}

func (mrb *MrbState) ArgsReq(n int) MrbAspec    { return ArgsReq(uint32(n)) }
func (mrb *MrbState) ArgsOpt(n int) MrbAspec    { return ArgsOpt(uint32(n)) }
func (mrb *MrbState) ArgsArg(r, o int) MrbAspec { return ArgsArg(uint32(r), uint32(o)) }
func (mrb *MrbState) ArgsNone() MrbAspec        { return ArgsNone() }
func (mrb *MrbState) ArgsAny() MrbAspec         { return ArgsAny() }
func (mrb *MrbState) ArgsRest() MrbAspec        { return ArgsRest() }
func (mrb *MrbState) ArgsBlock() MrbAspec       { return ArgsBlock() }
func (mrb *MrbState) ArgsKey(n, d int) MrbAspec { return ArgsKey(uint32(n), d != 0) }

func (mrb *MrbState) GetAllArgs() []Value { return mrb.GetArgs() }

func (mrb *MrbState) GetArgs3() (Value, Value, Value) {
	a := mrb.GetArgs()
	return a.Item(0), a.Item(1), a.Item(2)
}

func (mrb *MrbState) RHash(v Value) HashRef {
	if v.Type() != MrbTTHash {
		return HashRef{}
	}
	return HashRef{mrb: mrb, h: v.hash()}
}

func (h HashRef) IsNil() bool { return h.h == nil }
