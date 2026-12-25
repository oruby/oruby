//go:build oruby_pure

package process

import (
	"strings"

	"github.com/oruby/oruby/pure"
)

// Text mode of IO.popen's streams on Windows: "\r\n" and "\r" are "\n" to
// what reads text (read without a length, gets and the methods over it,
// getc). read(n), readpartial, getbyte and writes are raw, as in MRI there.
// The methods are the stream's own, so other IOs have none of it.

var popenTextRaw = []string{"read", "gets", "getc", "binmode"}

func initPopenText(mrb *pure.MrbState, cIO *pure.RClass) {
	for _, name := range popenTextRaw {
		cIO.DefineAlias("__oruby_raw_"+name, name)
	}
}

func popenText(mrb *pure.MrbState, stream pure.Value) {
	raw := func(self pure.Value, name string, args ...pure.Value) (pure.Value, error) {
		v, err := mrb.Funcall(self, "__oruby_raw_"+name, args...)
		if err != nil {
			return pure.NilValue(), err
		}
		return v.Value(), nil
	}
	// binmode turns the text mode off
	isText := func(self pure.Value) bool { return !mrb.GetIV(self, "@__oruby_popen_bin").Truthy() }
	convert := func(v pure.Value) (pure.Value, error) {
		s := v.String()
		if !strings.Contains(s, "\r") {
			return v, nil
		}
		enc, err := mrb.Funcall(v, "encoding")
		if err != nil {
			return v, err
		}
		r, err := mrb.Funcall(mrb.StrNew(textOutput(s)), "force_encoding", enc)
		if err != nil {
			return v, err
		}
		return r.Value(), nil
	}
	// gets: a line ends at a "\r" too; what follows it goes back
	gets := func(self pure.Value, args []pure.Value) (pure.Value, error) {
		chomp := false
		if n := len(args); n > 0 && args[n-1].IsHash() {
			chomp = mrb.HashGet(args[n-1], mrb.SymbolValue(mrb.Intern("chomp"))).Truthy()
			args = args[:n-1]
		}
		plain := len(args) == 0
		v, err := raw(self, "gets", args...)
		if err != nil || v.IsNil() {
			return v, err
		}
		if s := v.String(); plain && isText(self) {
			if i := strings.IndexByte(s, '\r'); i >= 0 && i+1 < len(s) && s[i:] != "\r\n" {
				if _, err := mrb.Funcall(self, "ungetbyte", mrb.StrNew(s[i+1:])); err != nil {
					return v, err
				}
				if v, err = mrb.Funcall(v, "byteslice", pure.IntValue(0), pure.IntValue(int64(i+1))); err != nil {
					return v, err
				}
			}
		}
		if isText(self) {
			if v, err = convert(v); err != nil {
				return v, err
			}
		}
		if chomp {
			return mrb.Funcall(v, "chomp")
		}
		return v, nil
	}
	getc := func(self pure.Value) (pure.Value, error) {
		v, err := raw(self, "getc")
		if err != nil || v.IsNil() || !isText(self) || v.String() != "\r" {
			return v, err
		}
		next, err := raw(self, "getc")
		if err != nil {
			return v, err
		}
		if !next.IsNil() && next.String() != "\n" {
			if _, err := mrb.Funcall(self, "ungetbyte", next); err != nil {
				return v, err
			}
		}
		return convert(v)
	}
	eof := func() pure.Value { return mrb.Raise(mrb.ClassGet("EOFError"), "end of file reached") }
	def := func(name string, aspec pure.MrbAspec, f func(self pure.Value, args []pure.Value) (pure.Value, error)) {
		mrb.DefineSingletonMethod(stream, name, func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			v, err := f(self, append([]pure.Value(nil), mrb.GetArgs()...))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}, aspec)
	}
	def("binmode", mrb.ArgsNone(), func(self pure.Value, _ []pure.Value) (pure.Value, error) {
		_ = mrb.SetIV(self, "@__oruby_popen_bin", pure.TrueValue())
		return raw(self, "binmode")
	})
	def("read", mrb.ArgsOpt(2), func(self pure.Value, args []pure.Value) (pure.Value, error) {
		v, err := raw(self, "read", args...)
		if err != nil || !v.IsString() || !isText(self) || len(args) > 0 && !args[0].IsNil() {
			return v, err
		}
		s, err := convert(v)
		if err == nil && len(args) > 1 && args[1].IsString() {
			s, err = mrb.Funcall(args[1], "replace", s)
		}
		return s, err
	})
	def("gets", mrb.ArgsAny(), gets)
	def("getc", mrb.ArgsNone(), func(self pure.Value, _ []pure.Value) (pure.Value, error) { return getc(self) })
	def("readline", mrb.ArgsAny(), func(self pure.Value, args []pure.Value) (pure.Value, error) {
		v, err := gets(self, args)
		if err == nil && v.IsNil() {
			return eof(), nil
		}
		return v, err
	})
	def("readchar", mrb.ArgsNone(), func(self pure.Value, _ []pure.Value) (pure.Value, error) {
		v, err := getc(self)
		if err == nil && v.IsNil() {
			return eof(), nil
		}
		return v, err
	})
	def("readlines", mrb.ArgsAny(), func(self pure.Value, args []pure.Value) (pure.Value, error) {
		lines := mrb.AryNew()
		for {
			v, err := gets(self, args)
			if err != nil || v.IsNil() {
				return lines, err
			}
			mrb.AryPush(lines, v)
		}
	})
	each := func(name string, next func(self pure.Value, args []pure.Value) (pure.Value, error)) {
		def(name, mrb.ArgsAny(), func(self pure.Value, args []pure.Value) (pure.Value, error) {
			blk := mrb.GetArgsBlock()
			if blk.IsNil() {
				all := []pure.Value{mrb.SymbolValue(mrb.Intern(name))}
				return mrb.Funcall(self, "to_enum", append(all, args...)...)
			}
			for {
				v, err := next(self, args)
				if err != nil || v.IsNil() {
					return self, err
				}
				if _, err := mrb.Yield(blk.Value(), v); err != nil {
					return self, err
				}
			}
		})
	}
	each("each_line", gets)
	each("each", gets)
	each("each_char", func(self pure.Value, _ []pure.Value) (pure.Value, error) { return getc(self) })
}
