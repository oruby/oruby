// Ruby methods of Proc.
// Port of: src/proc.c, mrbgems/mruby-proc-ext

package pure

func (mrb *MrbState) initProc() {
	pc := mrb.procClass
	mrb.DefineClassMethodV(pc, "new", func(mrb *MrbState, self Value) Value {
		blk := mrb.GetArgsBlock()
		if blk.Type() != MrbTTProc {
			blk = callerBlock(mrb)
			escapeValue(blk)
		}
		if blk.Type() != MrbTTProc {
			return mrb.Raise(mrb.argumentError, "tried to create Proc object without a block")
		}
		return blk
	}, ArgsAny())
	sc := mrb.singletonClassOf(&pc.RBasic)
	newSym := mrb.Intern("new")
	m := sc.mt.m[newSym]
	m.flags |= methodFlagNeedsFrame
	mrb.DefineMethodRaw(sc, newSym, m)
	call := func(mrb *MrbState, self Value) Value {
		if self.Type() != MrbTTProc {
			return mrb.Raise(mrb.typeError, "wrong argument type (expected Proc)")
		}
		p := self.proc()
		var blk *RProc
		if b := mrb.GetArgsBlock(); b.Type() == MrbTTProc {
			blk = b.proc()
		}
		// the arguments go to a new frame above this one: no copy needed
		v, err := mrb.CallProcKw(p, procSelf(p), mrb.positionalArgs(), mrb.KeywordArgsValue(), blk)
		if err != nil {
			// a break/return out of a lambda or targeting this frame ends here;
			// a non-local return targeting an enclosing frame must keep unwinding.
			if re, ok := err.(*RubyError); ok && re.exc.tt == MrbTTBreak {
				b := (*RBreak)(unsafePointer(re.exc))
				if p.strict() || b.ciIndex >= mrb.c.ci {
					return b.val
				}
			}
			return mrb.RaiseError(err)
		}
		return v
	}
	mrb.DefineMethodV(pc, "call", call, ArgsAny())
	mrb.DefineMethodV(pc, "[]", call, ArgsAny())
	mrb.DefineMethodV(pc, "yield", call, ArgsAny())
	mrb.DefineMethodV(pc, "===", call, ArgsAny())
	mrb.DefineMethodV(pc, "to_proc", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	mrb.DefineMethodV(pc, "lambda?", func(mrb *MrbState, self Value) Value { return BoolValue(self.proc().strict()) }, ArgsNone())
	mrb.DefineMethodV(pc, "arity", func(mrb *MrbState, self Value) Value {
		p := self.proc()
		var a MrbAspec
		switch {
		case p.aot != nil && p.aot.sigKnown:
			a = p.aot.aspec
		case p.irep != nil && len(p.irep.Iseq) >= 4 && Opcode(p.irep.Iseq[0]) == OpENTER:
			a = MrbAspec(uint32(p.irep.Iseq[1])<<16 | uint32(p.irep.Iseq[2])<<8 | uint32(p.irep.Iseq[3]))
		default:
			return IntValue(-1)
		}
		req := a.req() + a.post()
		if a.rest() != 0 || (p.strict() && a.opt() > 0) {
			return IntValue(int64(-req - 1))
		}
		return IntValue(int64(req))
	}, ArgsNone())
	mrb.DefineMethodV(pc, "parameters", func(mrb *MrbState, self Value) Value {
		return methodParameters(mrb, Method{Proc: self.proc()})
	}, ArgsNone())
	mrb.DefineMethodV(pc, "source_location", func(mrb *MrbState, self Value) Value {
		return methodSourceLocation(mrb, Method{Proc: self.proc()})
	}, ArgsNone())
}
