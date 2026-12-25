// Ruby methods of Exception.
// Port of: src/error.c

package pure

import "strings"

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
		if len(a) == 0 || a[0].Identical(self) {
			return self
		}
		v, err := mrb.Funcall(self, "clone")
		if err != nil {
			return mrb.RaiseError(err)
		}
		v.exc().mesg = a[0]
		mrb.wb(&v.exc().RBasic, a[0])
		return v
	}, ArgsOpt(1))
	mrb.DefineMethodV(ec, "==", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if o.Identical(self) {
			return trueValue
		}
		if o.Type() != MrbTTException || mrb.ObjClass(o) != mrb.ObjClass(self) {
			return falseValue
		}
		for _, name := range []string{"message", "backtrace"} {
			a, err := mrb.Funcall(self, name)
			if err != nil {
				return mrb.RaiseError(err)
			}
			mrb.GCProtect(a)
			b, err := mrb.Funcall(o, name)
			if err != nil {
				return mrb.RaiseError(err)
			}
			eq, err := mrb.eqValue(a, b)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !eq.Truthy() {
				return falseValue
			}
		}
		return trueValue
	}, ArgsReq(1))
	mrb.DefineMethodV(ec, "initialize", func(mrb *MrbState, self Value) Value {
		if a := mrb.GetArgs(); len(a) > 0 {
			self.exc().mesg = a[0]
		}
		return self
	}, ArgsOpt(1))
	mrb.DefineMethodV(ec, "cause", func(mrb *MrbState, self Value) Value {
		return mrb.GetIV(self, "cause") // hidden, as MRI's id_cause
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
	mrb.DefineMethodV(ec, "detailed_message", exceptionDetailedMessage, ArgsKey(0, true))
	mrb.DefineMethodV(ec, "inspect", func(mrb *MrbState, self Value) Value {
		cls := mrb.ClassName(mrb.ObjClass(self))
		m := mrb.excMessage(self)
		if m == "" || m == cls {
			return mrb.StrNew(cls)
		}
		return mrb.StrNew("#<" + cls + ": " + m + ">")
	}, ArgsNone())
	mrb.DefineMethodV(ec, "backtrace", func(mrb *MrbState, self Value) Value { return mrb.excBacktrace(self.exc()) }, ArgsNone())
	mrb.DefineMethodV(ec, "backtrace_locations", func(mrb *MrbState, self Value) Value { return mrb.excBacktraceLocations(self.exc()) }, ArgsNone())
	mrb.DefineMethodV(ec, "set_backtrace", func(mrb *MrbState, self Value) Value {
		bt := mrb.GetArgsFirst()
		e := self.exc()
		mrb.excBacktrace(e) // backtrace_locations keeps the raised frames
		switch {
		case bt.IsNil():
			e.backtrace = nilValue
		case bt.Type() == MrbTTString:
			e.backtrace = mrb.AryNewFromValues(bt)
		case bt.Type() == MrbTTArray:
			e.backtrace = bt
		default:
			return mrb.Raise(mrb.typeError, "backtrace must be Array of String")
		}
		mrb.wb(&e.RBasic, e.backtrace)
		return e.backtrace
	}, ArgsReq(1))
	mrb.DefineMethodV(ec, "full_message", func(mrb *MrbState, self Value) Value {
		return mrb.StrNew(mrb.excMessage(self) + " (" + mrb.ClassName(mrb.ObjClass(self)) + ")")
	}, ArgsAny())
	mrb.DefineMethodV(mrb.loadError, "path", func(mrb *MrbState, self Value) Value {
		return mrb.GetIV(self, "@path")
	}, ArgsNone())
	mrb.DefineMethodV(mrb.loadError, "path=", func(mrb *MrbState, self Value) Value {
		path := mrb.GetArgsFirst()
		if err := mrb.SetIV(self, "@path", path); err != nil {
			return mrb.RaiseError(err)
		}
		return path
	}, ArgsReq(1))
}

func exceptionDetailedMessage(mrb *MrbState, self Value) Value {
	highlight := FalseValue()
	key := SymbolValue(mrb.Intern("highlight"))
	if kw := mrb.KeywordArgsValue(); kw.IsHash() && mrb.HashKeyP(kw, key) {
		highlight = mrb.HashGet(kw, key)
	}
	if !highlight.IsFalse() && !highlight.IsTrue() {
		return mrb.Raisef(mrb.argumentError, "expected true or false as highlight: %s", mrb.inspectString(highlight))
	}
	message, err := mrb.Funcall(self, "message")
	if err != nil {
		return mrb.RaiseError(err)
	}
	text := mrb.String(message)
	cls := mrb.ObjClass(self)
	name := mrb.ClassName(cls)
	if text == "" {
		if cls == mrb.runtimeError && !self.exc().mesg.IsNil() {
			name = "unhandled exception"
		}
		if highlight.IsTrue() {
			name = "\x1b[1;4m" + name + "\x1b[m"
		}
		return mrb.StrNew(name)
	}
	if cls.name == "" {
		return mrb.StrNew(text)
	}
	lines := strings.Split(text, "\n")
	if highlight.IsTrue() {
		lines[0] = "\x1b[1m" + lines[0] + " (\x1b[1;4m" + name + "\x1b[m\x1b[1m)\x1b[m"
		for i := 1; i < len(lines); i++ {
			lines[i] = "\x1b[1m" + lines[i] + "\x1b[m"
		}
	} else {
		lines[0] += " (" + name + ")"
	}
	return mrb.StrNew(strings.Join(lines, "\n"))
}
