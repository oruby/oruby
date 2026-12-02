// Ruby methods of Exception.
// Port of: src/error.c

package pure

func (mrb *MrbState) initException() {
	ec := mrb.exceptionClass
	mrb.DefineClassMethodV(ec, "exception", func(mrb *MrbState, self Value) Value {
		v, err := mrb.FuncallArgv(self, mrb.sym.new, mrb.GetArgs(), nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsAny())
	mrb.DefineMethodV(ec, "exception", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if len(a) == 0 {
			return self
		}
		e := *self.exc()
		e.mesg = a[0]
		return e.Value()
	}, ArgsOpt(1))
	mrb.DefineMethodV(ec, "initialize", func(mrb *MrbState, self Value) Value {
		if a := mrb.GetArgs(); len(a) > 0 {
			self.exc().mesg = a[0]
		}
		return self
	}, ArgsOpt(1))
	mrb.DefineMethodV(ec, "cause", func(mrb *MrbState, self Value) Value {
		return mrb.GetIV(self, "@cause")
	}, ArgsNone())
	msg := func(mrb *MrbState, self Value) Value {
		return mrb.StrNew(mrb.excMessage(self))
	}
	mrb.DefineMethodV(ec, "message", func(mrb *MrbState, self Value) Value {
		v, err := mrb.Funcall(self, "to_s")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsNone())
	mrb.DefineMethodV(ec, "to_s", msg, ArgsNone())
	mrb.DefineMethodV(ec, "inspect", func(mrb *MrbState, self Value) Value {
		cls := mrb.ClassName(mrb.ObjClass(self))
		m := mrb.excMessage(self)
		if m == "" || m == cls {
			return mrb.StrNew(cls)
		}
		return mrb.StrNew("#<" + cls + ": " + m + ">")
	}, ArgsNone())
	mrb.DefineMethodV(ec, "backtrace", func(mrb *MrbState, self Value) Value { return self.exc().backtrace }, ArgsNone())
	mrb.DefineMethodV(ec, "backtrace_locations", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsNone())
	mrb.DefineMethodV(ec, "set_backtrace", func(mrb *MrbState, self Value) Value {
		bt := mrb.GetArgsFirst()
		switch {
		case bt.IsNil():
			self.exc().backtrace = nilValue
		case bt.Type() == MrbTTString:
			self.exc().backtrace = mrb.AryNewFromValues(bt)
		case bt.Type() == MrbTTArray:
			self.exc().backtrace = bt
		default:
			return mrb.Raise(mrb.typeError, "backtrace must be Array of String")
		}
		return self.exc().backtrace
	}, ArgsReq(1))
	mrb.DefineMethodV(ec, "full_message", func(mrb *MrbState, self Value) Value {
		return mrb.StrNew(mrb.excMessage(self) + " (" + mrb.ClassName(mrb.ObjClass(self)) + ")")
	}, ArgsAny())
}
