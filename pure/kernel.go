// Kernel module functions (puts, p, raise, loop, ...).
// Port of: src/kernel.c, mrbgems/mruby-io (puts/print/p)

package pure

import (
	"bytes"
	"fmt"
)

func (mrb *MrbState) initKernel() {
	k := mrb.kernelModule
	mrb.DefineModuleFunctionV(k, "puts", kernelPuts, ArgsAny())
	mrb.DefineModuleFunctionV(k, "print", kernelPrint, ArgsAny())
	mrb.DefineModuleFunctionV(k, "p", kernelP, ArgsAny())
	mrb.DefineModuleFunctionV(k, "raise", kernelRaise, ArgsOpt(2))
	mrb.DefineModuleFunctionV(k, "block_given?", kernelBlockGiven, ArgsNone())
	// block_given? reads its caller's frame, so it needs a frame of its own
	bg := mrb.Intern("block_given?")
	for _, c := range []*RClass{k, mrb.singletonClassOf(&k.RBasic)} {
		m := c.mt.m[bg]
		m.needsFrame = true
		mrb.DefineMethodRaw(c, bg, m)
	}
	mrb.DefineModuleFunctionV(k, "loop", kernelLoop, ArgsNone())
	mrb.DefineModuleFunctionV(k, "lambda", kernelLambda, ArgsNone())
	mrb.DefineModuleFunctionV(k, "proc", kernelLambda, ArgsNone())
	mrb.DefineModuleFunctionV(k, "format", kernelFormat, ArgsAny())
	mrb.DefineModuleFunctionV(k, "sprintf", kernelFormat, ArgsAny())
}

func (mrb *MrbState) writeOut(b []byte) {
	if mrb.Stdout != nil {
		mrb.Stdout.Write(b)
	}
}

func kernelPuts(mrb *MrbState, self Value) Value {
	var buf bytes.Buffer
	args := mrb.GetArgs()
	if len(args) == 0 {
		buf.WriteByte('\n')
	}
	var put func(v Value) error
	put = func(v Value) error {
		if v.Type() == MrbTTArray {
			if len(v.ary().a) == 0 {
				buf.WriteByte('\n')
			}
			for _, e := range v.ary().a {
				if err := put(e); err != nil {
					return err
				}
			}
			return nil
		}
		s, err := mrb.objAsString(v)
		if err != nil {
			return err
		}
		buf.Write(s)
		if len(s) == 0 || s[len(s)-1] != '\n' {
			buf.WriteByte('\n')
		}
		return nil
	}
	for _, a := range args {
		if err := put(a); err != nil {
			return mrb.RaiseError(err)
		}
	}
	mrb.writeOut(buf.Bytes())
	return nilValue
}

func kernelPrint(mrb *MrbState, self Value) Value {
	for _, a := range mrb.GetArgs() {
		s, err := mrb.objAsString(a)
		if err != nil {
			return mrb.RaiseError(err)
		}
		mrb.writeOut(s)
	}
	return nilValue
}

func kernelP(mrb *MrbState, self Value) Value {
	args := mrb.GetArgs()
	for _, a := range args {
		s, err := mrb.Inspect(a)
		if err != nil {
			return mrb.RaiseError(err)
		}
		mrb.writeOut([]byte(s + "\n"))
	}
	switch len(args) {
	case 0:
		return nilValue
	case 1:
		return args[0]
	}
	return mrb.AryNewFrom(args)
}

func kernelRaise(mrb *MrbState, self Value) Value {
	args := mrb.GetArgs()
	switch len(args) {
	case 0:
		if cur := mrb.GVGet(mrb.sym.errinfo); cur.Type() == MrbTTException {
			return mrb.RaiseValue(cur)
		}
		return mrb.Raise(mrb.runtimeError, "unhandled exception")
	case 1:
		if args[0].Type() == MrbTTString {
			return mrb.Raise(mrb.runtimeError, args[0].String())
		}
	}
	// raise Class[, msg] / raise exc[, msg]: exc = arg.exception(msg)
	ex, err := mrb.FuncallArgv(args[0], mrb.sym.exception, args[1:], nil)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if ex.Type() != MrbTTException {
		return mrb.Raise(mrb.typeError, "exception class/object expected")
	}
	return mrb.RaiseValue(ex)
}

func kernelBlockGiven(mrb *MrbState, self Value) Value {
	// the block of the frame that called block_given?
	c := mrb.c
	if c.ci < 1 {
		return falseValue
	}
	caller := c.cis[c.ci-1]
	// a block's frame asks about its home method's block
	if caller.proc != nil && caller.proc.env != nil && !caller.proc.isScope() {
		e := caller.proc.env
		for p := caller.proc; p != nil && !p.isScope(); p = p.upper {
			e = p.env
		}
		if e != nil {
			for i := c.ci - 1; i >= 0; i-- {
				if c.cis[i].env == e {
					caller = c.cis[i]
					break
				}
			}
		}
	}
	if caller.proc == nil || caller.proc.irep == nil {
		return falseValue
	}
	// after OP_ENTER, n/kw describe the laid-out frame, so ci_bidx is the
	// block's register
	return BoolValue(!c.stack[caller.base+ciBidx(caller)].IsNil())
}

func kernelLoop(mrb *MrbState, self Value) Value {
	blk := mrb.GetArgsBlock()
	if blk.IsNil() {
		return mrb.Raise(mrb.argumentError, "loop without block")
	}
	for {
		if _, err := mrb.Yield(blk); err != nil {
			if re, ok := err.(*RubyError); ok && re.exc.tt == MrbTTException &&
				mrb.includes(re.exc.c, mrb.stopIteration) {
				return nilValue
			}
			return mrb.RaiseError(err)
		}
	}
}

func kernelLambda(mrb *MrbState, self Value) Value {
	blk := mrb.GetArgsBlock()
	if blk.IsNil() {
		return mrb.Raise(mrb.argumentError, "tried to create Proc object without a block")
	}
	return blk
}

func kernelFormat(mrb *MrbState, self Value) Value {
	args := mrb.GetArgs()
	if len(args) == 0 || args[0].Type() != MrbTTString {
		return mrb.Raise(mrb.argumentError, "too few arguments")
	}
	vals := make([]any, 0, len(args)-1)
	for _, a := range args[1:] {
		switch a.Type() {
		case MrbTTInteger:
			vals = append(vals, a.Int())
		case MrbTTFloat:
			vals = append(vals, a.Float())
		case MrbTTString:
			vals = append(vals, a.String())
		default:
			s, _ := mrb.ToS(a)
			vals = append(vals, s)
		}
	}
	return mrb.StrNew(fmt.Sprintf(args[0].String(), vals...))
}
