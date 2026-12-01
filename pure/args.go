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
	active bool
}

// frameless reports whether the running Go method was called without a
// frame. Such a call has no block and no keyword arguments (invokeGo only
// makes it for sites with neither).
func (mrb *MrbState) frameless() bool {
	return mrb.fl.active && mrb.fl.ci == mrb.c.ci && mrb.fl.c == mrb.c
}

// GetArgs returns the positional arguments. A keyword hash the method does
// not take is the last positional argument.
func (mrb *MrbState) GetArgs() []Value {
	if mrb.frameless() {
		return mrb.fl.args
	}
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

// GetArgsFirst returns the first argument, or nil.
func (mrb *MrbState) GetArgsFirst() Value {
	a := mrb.GetArgs()
	if len(a) == 0 {
		return nilValue
	}
	return a[0]
}

// GetArgsCount returns the number of positional arguments.
func (mrb *MrbState) GetArgsCount() int { return len(mrb.GetArgs()) }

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

// GetArgsBlock returns the block argument (nil Value when none).
func (mrb *MrbState) GetArgsBlock() Value {
	if mrb.frameless() {
		return nilValue
	}
	ci := mrb.goFrame()
	return mrb.c.stack[ci.base+ciBidx(ci)]
}

// BlockGiven reports whether the running Go method got a block.
func (mrb *MrbState) BlockGiven() bool { return !mrb.GetArgsBlock().IsNil() }
