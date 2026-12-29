// Ruby methods of Exception.
// Port of: src/error.c

package pure

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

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
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err) // a clone of it would be frozen too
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
		if m := self.exc().mesg; m.IsString() {
			return m // the String itself, as in MRI
		}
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
		m, err := mrb.ToS(self) // #to_s, which the class may override
		if err != nil {
			return mrb.RaiseError(err)
		}
		if m == "" {
			return mrb.StrNew(cls)
		}
		if strings.Contains(m, "\n") {
			return mrb.StrNew("#<" + cls + ":" + StrInspect([]byte(m)) + ">")
		}
		return mrb.StrNew("#<" + cls + ": " + m + ">")
	}, ArgsNone())
	mrb.DefineMethodV(ec, "backtrace", func(mrb *MrbState, self Value) Value { return mrb.excBacktrace(self.exc()) }, ArgsNone())
	mrb.DefineMethodV(ec, "backtrace_locations", func(mrb *MrbState, self Value) Value { return mrb.excBacktraceLocations(self.exc()) }, ArgsNone())
	mrb.DefineMethodV(ec, "set_backtrace", func(mrb *MrbState, self Value) Value {
		bt := mrb.GetArgsFirst()
		e := self.exc()
		lines, ok := mrb.backtraceArg(bt)
		if !ok {
			return mrb.Raise(mrb.typeError, "backtrace must be an Array of String or an Array of Thread::Backtrace::Location")
		}
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		mrb.excBacktrace(e) // backtrace_locations keeps the raised frames
		if e.backtrace = lines; !lines.IsNil() && !lines.Identical(bt) && !bt.IsString() {
			e.locations = bt
			mrb.wb(&e.RBasic, bt)
		}
		mrb.wb(&e.RBasic, e.backtrace)
		return e.backtrace
	}, ArgsReq(1))
	mrb.DefineMethodV(ec, "full_message", exceptionFullMessage, ArgsKey(0, true))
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

// backtraceArg is what set_backtrace keeps of bt: nil, an Array of String, or
// the text of Thread::Backtrace::Locations. Port of: error.c
// (rb_check_backtrace, exc_set_backtrace) of MRI 4.1.
func (mrb *MrbState) backtraceArg(bt Value) (Value, bool) {
	switch {
	case bt.IsNil():
		return nilValue, true
	case bt.IsString():
		return mrb.AryNewFromValues(bt), true
	case bt.Type() != MrbTTArray:
		return nilValue, false
	}
	elems := slices.Clone(bt.ary().slice())
	if !slices.ContainsFunc(elems, func(v Value) bool { return !v.IsString() }) {
		return bt, true
	}
	out := make([]Value, len(elems))
	for i, v := range elems {
		if v.Type() != MrbTTObject || mrb.ClassName(mrb.ObjClass(v)) != "Thread::Backtrace::Location" {
			return nilValue, false
		}
		s, err := mrb.Funcall(v, "to_s")
		if err != nil {
			mrb.ClearExc()
			return nilValue, false
		}
		mrb.GCProtect(s)
		out[i] = s
	}
	return mrb.aryValue(out), true
}

// exceptionFullMessage is Exception#full_message(highlight:, order:): the
// message with the backtrace and the causes, as an uncaught exception prints.
// Port of: eval_error.c (rb_error_write), error.c (exc_full_message) of MRI 4.1.
func exceptionFullMessage(mrb *MrbState, self Value) Value {
	if n := len(mrb.positionalArgs()); n > 0 {
		return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 0)", n)
	}
	kw := mrb.HashNew()
	if given := mrb.KeywordArgsValue(); given.IsHash() {
		for _, e := range RHashEntries(given) {
			mrb.HashSet(kw, e[0], e[1])
		}
	}
	hlKey, orderKey := SymbolValue(mrb.Intern("highlight")), SymbolValue(mrb.Intern("order"))
	highlight := mrb.HashGet(kw, hlKey)
	if highlight.IsNil() {
		highlight = falseValue
		if tty, err := mrb.Funcall(mrb.GVGet(mrb.Intern("$stderr")), "tty?"); err == nil {
			highlight = BoolValue(tty.Truthy())
		} else {
			mrb.ClearExc()
		}
	}
	if !highlight.IsFalse() && !highlight.IsTrue() {
		return mrb.Raisef(mrb.argumentError, "expected true or false as highlight: %s", mrb.inspectString(highlight))
	}
	bottom := false
	switch o := mrb.HashGet(kw, orderKey); {
	case o.IsNil():
	case o.IsSym() && mrb.Name(o.Sym()) == "top":
	case o.IsSym() && mrb.Name(o.Sym()) == "bottom":
		bottom = true
	default:
		return mrb.Raisef(mrb.argumentError, "expected :top or :bottom as order: %s", mrb.inspectString(o))
	}
	mrb.HashDeleteKey(kw, orderKey)
	mrb.HashSet(kw, hlKey, highlight)

	var b strings.Builder
	if bottom {
		if highlight.IsTrue() {
			b.WriteString("\x1b[1mTraceback\x1b[m (most recent call last):\n")
		} else {
			b.WriteString("Traceback (most recent call last):\n")
		}
	}
	var shown []Value
	var write func(exc Value) error
	write = func(exc Value) error {
		shown = append(shown, exc)
		msg, err := mrb.FuncallArgvKw(exc, mrb.Intern("detailed_message"), nil, kw, nil)
		if err != nil {
			return err
		}
		text := mrb.excMessage(exc)
		if msg.IsString() {
			text = msg.String()
		}
		bt, err := mrb.Funcall(exc, "backtrace")
		if err != nil {
			return err
		}
		mrb.GCProtect(bt)
		var lines []Value
		if bt.Type() == MrbTTArray {
			lines = slices.Clone(bt.ary().slice())
		}
		info := func() {
			if len(lines) > 0 {
				b.WriteString(mrb.String(lines[0]))
			} else if f := collectCallerFrames(mrb, 0, 1, true); len(f) > 0 {
				b.WriteString(fmt.Sprintf("%s:%d:in 'full_message'", f[0].file, f[0].line))
			}
			b.WriteString(": ")
			b.WriteString(text)
			if !strings.HasSuffix(text, "\n") {
				b.WriteByte('\n')
			}
		}
		cause := func() error {
			c, err := mrb.Funcall(exc, "cause")
			if err != nil || c.Type() != MrbTTException || slices.ContainsFunc(shown, c.Identical) {
				return err
			}
			return write(c)
		}
		if bottom {
			if err := cause(); err != nil {
				return err
			}
			width := len(strconv.Itoa(len(lines)))
			for i := len(lines) - 1; i > 0; i-- {
				fmt.Fprintf(&b, "\t%*d: from %s\n", width, i, mrb.String(lines[i]))
			}
			info()
			return nil
		}
		info()
		for i := 1; i < len(lines); i++ {
			b.WriteString("\tfrom " + mrb.String(lines[i]) + "\n")
		}
		return cause()
	}
	if err := write(self); err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.StrNew(b.String())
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
			if lines[i] != "" {
				lines[i] = "\x1b[1m" + lines[i] + "\x1b[m"
			}
		}
	} else {
		lines[0] += " (" + name + ")"
	}
	return mrb.StrNew(strings.Join(lines, "\n"))
}
