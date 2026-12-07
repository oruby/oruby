package io

import (
	"errors"
	rt "github.com/oruby/oruby/rt"
	"io"
	"os"
)

type stringio struct {
	mrb    *rt.MrbState
	value  rt.Value
	pos    int
	closed bool
}

func (sio *stringio) GCMark(mark func(rt.Value)) {
	mark(sio.value)
}

func (sio *stringio) Write(p []byte) (int, error) {
	if sio.closed {
		return 0, os.ErrClosed
	}

	v := sio.value.String()
	if len(v) > sio.pos {
		sio.mrb.StrResize(sio.value, 0)
		wr := v[:sio.pos] + string(p)

		if sio.pos+len(p) < len(v) {
			wr += v[sio.pos+len(p):]
		}
		sio.mrb.StrCatCstr(sio.value, wr)
	} else {
		sio.mrb.StrCatBytes(sio.value, p)
	}

	sio.pos += len(p)
	return len(p), nil
}

func (sio *stringio) WriteString(s string) (int, error) {
	return sio.Write([]byte(s))
}

func (sio *stringio) Close() error {
	if sio.closed {
		return os.ErrClosed
	}
	sio.closed = true
	return nil
}

func (sio *stringio) Read(p []byte) (int, error) {
	if sio.closed {
		return 0, os.ErrClosed
	}

	v := sio.value.String()
	if sio.pos >= len(v) {
		return 0, io.EOF
	}
	n := copy(p, v[sio.pos:])
	sio.pos += n
	return n, nil
}

// Seek seeks in the buffer of this WriterSeeker instance
func (sio *stringio) Seek(offset int64, whence int) (int64, error) {
	if sio.closed {
		return 0, os.ErrClosed
	}

	l := rt.RStringLen(sio.value)

	newPos, offs := 0, int(offset)
	switch whence {
	case io.SeekStart:
		newPos = offs
	case io.SeekCurrent:
		newPos = sio.pos + offs
	case io.SeekEnd:
		newPos = l - offs
	}
	if newPos < 0 {
		return 0, errors.New("negative result pos")
	} else if newPos >= l {
		newPos = l - 1
	}
	sio.pos = newPos
	return int64(newPos), nil
}

func initStringIO(mrb *rt.MrbState, cIO rt.RClass) {
	stringIO := mrb.DefineClass("StringIO", cIO)
	stringIO.DefineClassMethod("open", sioOpen, mrb.ArgsReq(1))
	stringIO.DefineMethod("initialize", sioInit, mrb.ArgsReq(1))
	stringIO.DefineMethod("tty?", sioIsTty, mrb.ArgsNone())
	stringIO.DefineMethod("fileno", sioFileno, mrb.ArgsNone())
	stringIO.DefineMethodV("fcntl", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		return mrb.Raise(mrb.ENotImplementedError(), "not implemented")
	}, mrb.ArgsNone())
	stringIO.DefineAlias("isatty", "tty?")
	stringIO.DefineMethod("truncate", sioTruncate, mrb.ArgsNone())
	stringIO.DefineMethod("size", sioSize, mrb.ArgsNone())
	stringIO.DefineMethod("string=", sioSetString, mrb.ArgsReq(1))
	stringIO.DefineMethod("string", sioString, mrb.ArgsReq(1))
}

func sioOpen(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	arg := mrb.GetArgs().Item(0)
	block := mrb.GetArgsBlock()
	ret, err := mrb.ObjNew(mrb.ClassPtr(self), arg)
	if err != nil {
		return mrb.RaiseError(err)
	}

	if block.IsNil() {
		return ret
	}

	v, err := rt.Yield1(mrb, block, ret)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}

func sioInit(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	arg := mrb.GetArgs().Item(0)

	switch arg.Type() {
	case rt.MrbTTString:
	case rt.MrbTTFalse:
		arg = mrb.StrNew("")
	default:
		return mrb.EArgumentError().Raisef("No implicit conversion of %v into String", mrb.TypeName(arg))
	}

	mrb.SetIV(self, "@string", arg)
	sio := &stringio{
		mrb,
		arg,
		0,
		false,
	}

	//_, err := sio.Buffer.Write(arg.Bytes())
	//if err != nil {		return mrb.RaiseError(err)	}

	mrb.DataSetInterface(self, sio)
	return self
}

func sioTruncate(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	sio := mrb.Data(self).(*stringio)
	if sio.closed {
		return mrb.Raise(mrb.ESystemCallError(), os.ErrClosed.Error())
	}
	sio.pos = 0
	sio.mrb.StrResize(sio.value, 0)
	return rt.Int(0)
}

func sioSize(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	length := mrb.GetIV(self, "@string").Len()
	return rt.Int(length)
}

func sioIsTty(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.FalseValue()
}

func sioFileno(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.NilValue()
}

func sioString(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.GetIV(self, "@string")
}

func sioSetString(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	str := mrb.GetArgsFirst()
	if !str.IsString() {
		return mrb.ETypeError().Raisef("no implicit conversion of %v into String", mrb.TypeName(str))
	}

	mrb.SetIV(self, "@string", str)

	sio := mrb.Data(self).(*stringio)
	sio.value = str
	sio.pos = 0
	sio.closed = false

	return str
}
