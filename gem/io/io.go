package io

import (
	"bufio"
	"bytes"
	_ "embed"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"syscall"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

type IoData struct {
	GetStream func(mrb *rt.MrbState, mode int, item rt.Value) (interface{}, error)
	OpenIO    func(mrb *rt.MrbState, fd, mode, opt rt.Value) (interface{}, error)
}

//go:embed io_nonblock.rb
var ioNonblockRb []byte

//go:embed io_methods.rb
var ioMethodsRb []byte

// platformInit adds IO.select and non-blocking IO where supported
var platformInit func(mrb *rt.MrbState, cIO rt.RClass)

func init() {
	rt.Gem("io", func(mrb *rt.MrbState) interface{} {
		cIO := mrb.DefineClass("IO", mrb.ObjectClass())
		cIO.AttachType((*bufio.Writer)(nil))
		cIO.AttachType((*bufio.Reader)(nil))
		cIO.AttachType((*io.PipeWriter)(nil))
		cIO.AttachType((*io.PipeReader)(nil))

		cIO.Include(mrb.ModuleGet("Enumerable"))
		initConsts(mrb, cIO)

		// Not implemented: select and popen with fork command '-')
		cIO.DefineClassMethod("__oruby_copy_stream", ioCopyStream, mrb.ArgsArg(2, 2))
		cIO.DefineClassMethod("foreach", ioForeach, mrb.ArgsArg(1, 3)|mrb.ArgsBlock())
		cIO.DefineClassMethod("_pipe", ioPipe, mrb.ArgsOpt(3))
		cIO.DefineClassMethodV("pipe", func(mrb *rt.MrbState, self rt.Value) rt.Value {
			pair := ioPipe(mrb, self).Value()
			if rt.HasExc(mrb) {
				return mrb.NilValue()
			}
			blk := mrb.GetArgsBlock()
			if blk.IsNil() {
				return pair
			}
			elems := rt.RArraySlice(pair)
			res, err := rt.YieldArgv(mrb, blk.Value(), elems)
			// closed before the block's exception is raised: a close clears
			// what is pending
			for _, e := range elems {
				_, _ = rt.Funcall(mrb, e, "close")
			}
			rt.ClearExc(mrb)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return res
		}, mrb.ArgsAny())
		cIO.DefineClassMethod("readlines", ioSReadlines, mrb.ArgsArg(1, 3)|mrb.ArgsKey(0, 1))
		cIO.DefineClassMethod("open", ioOpen, mrb.ArgsArg(1, 2)|mrb.ArgsBlock())
		cIO.DefineClassMethod("for_fd", ioNew, mrb.ArgsArg(1, 2))

		cIO.DefineMethod("initialize", ioInit, mrb.ArgsArg(1, 2))
		cIO.DefineMethod("initialize_copy", ioInitCopy, mrb.ArgsReq(1))
		cIO.DefineMethod("autoclose=", ioSetAutosclose, mrb.ArgsReq(1))
		cIO.DefineMethod("autoclose?", ioIsAutoclose, mrb.ArgsNone())
		cIO.DefineMethod("binmode", ioBinmode, mrb.ArgsNone())
		cIO.DefineMethod("binmode?", ioIsBinbode, mrb.ArgsNone())
		//cIO.DefineMethod("bytes", ioBytes, mrb.ArgsArg()) // Deprecated
		//cIO.DefineMethod("chars", ioChars, mrb.ArgsArg()) // Deprecated
		cIO.DefineMethod("close", ioClose, mrb.ArgsNone())
		cIO.DefineMethod("close_on_exec=", ioSetCloseOnExec, mrb.ArgsReq(1))
		cIO.DefineMethod("close_on_exec?", ioIsCloseOnExec, mrb.ArgsNone())
		cIO.DefineMethod("closed?", ioIsClosed, mrb.ArgsNone())
		cIO.DefineMethod("each_byte", ioEachByte, mrb.ArgsBlock())
		cIO.DefineMethod("each_char", ioEachChar, mrb.ArgsBlock())
		cIO.DefineMethod("each_codepoint", ioEachCodepoint, mrb.ArgsBlock())
		cIO.DefineAlias("codepoints", "each_codepoint")
		cIO.DefineMethod("eof?", ioIsEof, mrb.ArgsNone())
		cIO.DefineAlias("eof", "eof?")
		cIO.DefineMethodV("external_encoding", ioExternalEncoding, mrb.ArgsNone())
		cIO.DefineMethod("internal_encoding", ioInternalEncoding, mrb.ArgsNone())
		cIO.DefineMethod("__oruby_fcntl", ioFcntl, mrb.ArgsReq(2))
		cIO.DefineMethod("__oruby_buffered?", ioBuffered, mrb.ArgsNone())
		cIO.DefineMethod("__oruby_readable?", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			mode := mrb.GetIV(self, "@mode")
			if mode.IsString() {
				s := mode.String()
				return mrb.BoolValue(strings.Contains(s, "r") || strings.Contains(s, "+"))
			}
			if mode.IsInteger() {
				acc := mode.Int() & 3
				return mrb.BoolValue(acc == 0 || acc == 2)
			}
			return mrb.TrueValue()
		}, mrb.ArgsNone())
		cIO.DefineMethod("__oruby_writable?", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			mode := mrb.GetIV(self, "@mode")
			if mode.IsString() {
				s := mode.String()
				return mrb.BoolValue(strings.Contains(s, "w") || strings.Contains(s, "a") || strings.Contains(s, "+"))
			}
			if mode.IsInteger() {
				acc := mode.Int() & 3
				return mrb.BoolValue(acc == 1 || acc == 2)
			}
			return mrb.TrueValue()
		}, mrb.ArgsNone())
		cIO.DefineClassMethod("__oruby_fd_flags", ioFdFlags, mrb.ArgsReq(1))
		cIO.DefineClassMethod("__oruby_pipe_fds", ioPipeFds, mrb.ArgsNone())
		cIO.DefineClassMethod("__oruby_nlconv", ioNewlineConv, mrb.ArgsReq(2))
		cIO.DefineMethod("__oruby_wflush", ioWflush, mrb.ArgsNone())
		cIO.DefineMethod("__oruby_wbuf?", ioWbufHas, mrb.ArgsNone())
		cIO.DefineMethod("fdatasync", ioFsync, mrb.ArgsNone())
		cIO.DefineMethod("fileno", ioFileno, mrb.ArgsNone())
		cIO.DefineMethod("flush", ioFlush, mrb.ArgsNone())
		cIO.DefineMethod("fsync", ioFsync, mrb.ArgsNone())
		cIO.DefineMethod("getbyte", ioGetbyte, mrb.ArgsNone())
		cIO.DefineMethod("getc", ioGetc, mrb.ArgsNone())
		cIO.DefineMethod("gets", ioGets, mrb.ArgsOpt(3))
		cIO.DefineMethod("inspect", ioInspect, mrb.ArgsNone())
		//cIO.DefineMethod("internal_encoding", ioInternalEncoding, mrb.ArgsNone())
		cIO.DefineMethod("isatty", ioIsTty, mrb.ArgsNone())
		cIO.DefineMethod("lineno", ioLineno, mrb.ArgsNone())
		cIO.DefineMethod("lineno=", ioSetLineno, mrb.ArgsReq(1))
		cIO.DefineMethod("pid", ioPid, mrb.ArgsNone())
		cIO.DefineMethod("pos", ioPos, mrb.ArgsNone())
		cIO.DefineMethod("pos=", ioSetPos, mrb.ArgsReq(1))
		cIO.DefineMethod("pread", ioPread, mrb.ArgsArg(2, 1))
		cIO.DefineMethod("pwrite", ioPwrite, mrb.ArgsReq(2))
		cIO.DefineMethod("read", ioRead, mrb.ArgsOpt(2))
		cIO.DefineMethod("readbyte", ioReadbyte, mrb.ArgsNone())
		cIO.DefineMethod("readchar", ioReadchar, mrb.ArgsNone())
		cIO.DefineMethod("readline", ioReadline, mrb.ArgsOpt(3))
		cIO.DefineMethod("readlines", ioReadlines, mrb.ArgsOpt(2))
		cIO.DefineMethod("readpartial", ioReadpartial, mrb.ArgsArg(1, 1))
		cIO.DefineMethod("rewind", ioRewind, mrb.ArgsNone())
		cIO.DefineMethod("seek", ioSeek, mrb.ArgsArg(1, 1))
		if rt.Pure {
			cIO.DefineMethod("set_encoding", ioSetReadEncoding, mrb.ArgsArg(1, 1)+mrb.ArgsKey(0, 1))
			// cgo's come from mruby-io's io.rb, which pure does not load
			cIO.DefineMethod("each_line", ioEachLine, mrb.ArgsOpt(2)|mrb.ArgsKey(0, 1)|mrb.ArgsBlock())
			cIO.DefineAlias("each", "each_line")
		}
		//cIO.DefineMethod("set_encoding_by_bom", ioSetEncodingByBom, mrb.ArgsNone())
		cIO.DefineMethod("stat", ioStat, mrb.ArgsNone())
		cIO.DefineMethod("sysread", ioSysread, mrb.ArgsArg(1, 1))
		cIO.DefineMethod("sysseek", ioSysseek, mrb.ArgsArg(1, 1))
		cIO.DefineMethod("syswrite", ioSyswrite, mrb.ArgsReq(1))
		if rt.Pure {
			// IO.copy_stream's (io_methods.rb); cgo's is in core_ext
			cIO.DefineMethod("__oruby_go_syswrite", ioRawSyswrite, mrb.ArgsReq(1))
		}
		cIO.DefineMethod("tell", ioPos, mrb.ArgsNone())
		cIO.DefineMethod("to_i", ioFileno, mrb.ArgsNone())
		cIO.DefineMethod("to_io", ioToIo, mrb.ArgsNone())
		cIO.DefineMethod("tty?", ioIsTty, mrb.ArgsNone())
		cIO.DefineMethod("ungetbyte", ioUngetbyte, mrb.ArgsReq(1))
		cIO.DefineMethod("ungetc", ioUngetc, mrb.ArgsReq(1))
		cIO.DefineMethod("write", ioWrite, mrb.ArgsAny())

		ioError := mrb.DefineClass("IOError", mrb.EStandardErrorClass())
		mrb.DefineClass("EOFError", ioError)
		mrb.DefineClassUnder(cIO, "TimeoutError", ioError)
		if platformInit != nil {
			platformInit(mrb, cIO)
			rb.LoadRuby(mrb, "io_nonblock.rb", ioNonblockRb)
		}
		rb.LoadRuby(mrb, "<internal:io>", ioMethodsRb)
		mrb.KernelModule().DefineMethod("display", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			port := mrb.GVGet(mrb.Intern("$stdout"))
			if args := mrb.GetArgs(); args.Len() != 0 {
				port = args.Item(0)
			}
			if _, err := rt.Funcall(mrb, port, "write", self); err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.NilValue()
		}, mrb.ArgsOpt(1))
		// StringIO is provided by stdlib gem (require "stringio")

		return &IoData{getStream, openIO}
	})
}

func RaiseEOF(mrb *rt.MrbState) rt.Value {
	return mrb.Raise(mrb.ExcGet("EOFError"), "end of file reached")
}

func RaiseIOError(mrb *rt.MrbState, msg string) rt.Value {
	return mrb.Raise(mrb.ExcGet("IOError"), msg)
}

func RaiseIOErrorf(mrb *rt.MrbState, format string, args ...interface{}) rt.Value {
	return mrb.Raisef(mrb.ExcGet("IOError"), format, args...)
}

func closeStream(s interface{}, isFilePath bool) error {
	if !isFilePath {
		return nil
	}
	if closer, ok := s.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}

func parseCopyStreamInt(mrb *rt.MrbState, v rt.Value) (int64, error) {
	if v.IsInteger() {
		return int64(v.Int()), nil
	}
	if mrb.RespondTo(v, mrb.Intern("to_int")) {
		res, err := rt.Funcall(mrb, v, "to_int")
		if err != nil {
			return 0, err
		}
		if res.IsInteger() {
			return int64(res.Int()), nil
		}
		return 0, rt.ETypeError("can't convert %v into Integer", mrb.TypeName(res))
	}
	return 0, rt.ETypeError("can't convert %v into Integer", mrb.TypeName(v))
}

func resolveStreamArg(mrb *rt.MrbState, v rt.Value) (rt.Value, error) {
	if v.IsString() || (v.Type() == rt.MrbTTCData) {
		return v, nil
	}
	if mrb.RespondTo(v, mrb.Intern("to_path")) {
		res, err := rt.Funcall(mrb, v, "to_path")
		if err != nil {
			return v, err
		}
		if !res.IsString() {
			return v, rt.ETypeError("can't convert %v into String", mrb.TypeName(res))
		}
		return res, nil
	}
	if mrb.RespondTo(v, mrb.Intern("to_io")) {
		res, err := rt.Funcall(mrb, v, "to_io")
		if err != nil {
			return v, err
		}
		return res, nil
	}
	return v, nil
}

// methodWriter writes with v's own #write.
type methodWriter struct {
	mrb *rt.MrbState
	v   rt.Value
}

func (w methodWriter) Write(b []byte) (int, error) {
	if _, err := rt.Funcall(w.mrb, w.v, "write", w.mrb.StrNew(string(b))); err != nil {
		return 0, err
	}
	return len(b), nil
}

func ioCopyStream(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	from := args.Item(0)
	to := args.Item(1)

	// copy_stream reads and writes the descriptors: what the IOs buffered
	// goes first
	for _, v := range []rt.Value{from, to} {
		if v.Type() == rt.MrbTTCData {
			if err := wbufFlush(mrb, v); err != nil {
				return mrb.RaiseError(mapWriteErr(err))
			}
			rbufDrop(mrb, v) // and what was read ahead goes back
		}
	}

	fromResolved, err := resolveStreamArg(mrb, from)
	if err != nil {
		return mrb.RaiseError(err)
	}

	streamFn := getStream
	if data := mrb.GemData("io"); data != nil {
		if ioData, ok := data.(*IoData); ok && ioData.GetStream != nil {
			streamFn = ioData.GetStream
		}
	}

	src, err := streamFn(mrb, os.O_RDONLY, fromResolved)
	if err != nil {
		return mrb.RaiseError(err)
	}
	defer closeStream(src, fromResolved.IsString())

	toResolved, err := resolveStreamArg(mrb, to)
	if err != nil {
		return mrb.RaiseError(err)
	}

	dest, err := streamFn(mrb, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, toResolved)
	if err != nil {
		return mrb.RaiseError(err)
	}

	var offset int64
	offsetSpecified := false
	if args.Len() > 3 && !args.Item(3).IsNil() {
		offset, err = parseCopyStreamInt(mrb, args.Item(3))
		if err != nil {
			_ = closeStream(dest, toResolved.IsString())
			return mrb.RaiseError(err)
		}
		offsetSpecified = true
	}

	if offsetSpecified {
		if seeker, ok := src.(io.Seeker); ok {
			// If IO object, and offset is set copy_stream doesn’t move the current file offset
			if !fromResolved.IsString() {
				oldPos, err := seeker.Seek(0, io.SeekCurrent)
				if err != nil {
					_ = closeStream(dest, toResolved.IsString())
					return mrb.RaiseError(err)
				}
				defer func() { _, _ = seeker.Seek(oldPos, io.SeekStart) }()
			}

			if _, err := seeker.Seek(offset, io.SeekStart); err != nil {
				_ = closeStream(dest, toResolved.IsString())
				return mrb.RaiseError(err)
			}
		} else {
			_ = closeStream(dest, toResolved.IsString())
			return mrb.EArgumentError().Raise("source does not support offset seek")
		}
	}

	var length int64 = -1
	if args.Len() > 2 && !args.Item(2).IsNil() {
		length, err = parseCopyStreamInt(mrb, args.Item(2))
		if err != nil {
			_ = closeStream(dest, toResolved.IsString())
			return mrb.RaiseError(err)
		}
	}

	if _, ok := dest.(io.Writer); rt.Pure && !ok && !toResolved.IsString() {
		dest = methodWriter{mrb, toResolved} // pure's sockets
	}
	writer, ok := dest.(io.Writer)
	if !ok || writer == nil {
		_ = closeStream(dest, toResolved.IsString())
		return RaiseIOError(mrb, "destination is not writable")
	}

	reader, ok := src.(io.Reader)
	if !ok || reader == nil {
		_ = closeStream(dest, toResolved.IsString())
		return RaiseIOError(mrb, "source is not readable")
	}

	var ret int64
	if length < 0 {
		ret, err = io.Copy(writer, reader)
	} else {
		ret, err = io.Copy(writer, io.LimitReader(reader, length))
	}
	if err != nil {
		_ = closeStream(dest, toResolved.IsString())
		if errors.Is(err, syscall.EBADF) || errors.Is(err, os.ErrClosed) || notOpened(err) {
			return RaiseIOError(mrb, err.Error())
		}
		return mrb.RaiseError(err)
	}

	// Destination could error on close, discarding writes
	if err = closeStream(dest, toResolved.IsString()); err != nil {
		return mrb.RaiseError(err)
	}

	return rt.Int64(ret)
}

func getIOData(mrb *rt.MrbState, ioClass rt.RClass) *IoData {
	return mrb.GemData("io").(*IoData)
}

func ioInit(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	fd, mode, opt := mrb.GetArgs3()
	isRubyIO := false
	if fd.Type() == rt.MrbTTCData && mrb.ObjIsKindOf(fd, mrb.ClassGet("IO")) {
		f, isFile := mrb.Data(fd).(*os.File)
		if (isFile && (f == os.Stdin || f == os.Stdout || f == os.Stderr)) || !mrb.GetIV(fd, "@mode").IsNil() {
			isRubyIO = true
		}
	}
	if fd.IsNil() || fd.Type() == rt.MrbTTString || isRubyIO {
		name := mrb.TypeName(fd)
		if fd.IsNil() {
			name = "nil"
		}
		return mrb.ETypeError().Raisef("no implicit conversion of %s into Integer", name)
	}
	if fd.Type() != rt.MrbTTFixnum && fd.Type() != rt.MrbTTCptr && fd.Type() != rt.MrbTTCData {
		if !mrb.RespondTo(fd, mrb.Intern("to_int")) {
			return mrb.ETypeError().Raisef("no implicit conversion of %s into Integer", mrb.TypeName(fd))
		}
		v, err := rt.Funcall(mrb, fd, "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if v.Type() != rt.MrbTTFixnum {
			return mrb.ETypeError().Raisef("can't convert %s to Integer (%s#to_int gives %s)", mrb.TypeName(fd), mrb.TypeName(fd), mrb.TypeName(v))
		}
		fd = v
	}
	if fd.Type() == rt.MrbTTFixnum && fd.Int() < 0 {
		return mrb.SysFail(syscall.EBADF)
	}

	ioData := getIOData(mrb, mrb.ClassOf(self))
	ioObject, err := ioData.OpenIO(mrb, fd, mode, opt)
	if err != nil {
		return mrb.RaiseError(err)
	}
	mrb.SetIV(self, "@mode", mode)
	mrb.SetIV(self, "@opt", opt)

	// an open IO initialized again lets go of its stream, as MRI's
	// rb_io_make_open_file (kept with autoclose off, and the standard ones),
	// its write buffer written out first
	if !isClosed(mrb, self) {
		_ = wbufFlush(mrb, self)
	}
	if old, ok := mrb.Data(self).(*os.File); ok && old != nil && !isClosed(mrb, self) && autoclose(mrb, self) {
		nf, isFile := ioObject.(*os.File)
		if (!isFile || RawFd(nf) != RawFd(old)) && StdIndex(old) < 0 &&
			old != os.Stdin && old != os.Stdout && old != os.Stderr {
			_ = closeIOStream(old)
		}
	}
	mrb.DataSetInterface(self, ioObject)
	InitTextMode(mrb, self, ioObject, mode, opt)
	for _, o := range []rt.Value{mode, opt, mrb.KeywordArgsValue()} {
		InitAutoclose(mrb, self, o)
	}
	return self
}

func ioNew(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	fd, mode, opt := mrb.GetArgs3()
	if fd.Type() == rt.MrbTTString {
		return mrb.EArgumentError().Raise("IO stream expected")
	}

	ioData := getIOData(mrb, mrb.ClassPtr(self))
	ioObject, err := ioData.OpenIO(mrb, fd, mode, opt)
	if err != nil {
		return mrb.RaiseError(err)
	}

	ret, err := mrb.DataWrapInterface(mrb.ClassPtr(self), ioObject).Value(), error(nil)
	if err != nil {
		return mrb.RaiseError(err)
	}

	mrb.SetIV(self, "@mode", mode)
	mrb.SetIV(self, "@opt", opt)
	InitTextMode(mrb, ret, ioObject, mode, opt)
	for _, o := range []rt.Value{mode, opt, mrb.KeywordArgsValue()} {
		InitAutoclose(mrb, ret, o)
	}

	return ret
}

func ioOpen(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	fd, mode, opt := mrb.GetArgs3()
	block := mrb.GetArgsBlock()

	ioData := getIOData(mrb, mrb.ClassPtr(self))
	ioObject, err := ioData.OpenIO(mrb, fd, mode, opt)
	if err != nil {
		return mrb.RaiseError(err)
	}

	ret, err := mrb.DataWrapInterface(mrb.ClassPtr(self), ioObject).Value(), error(nil)
	if err != nil {
		return mrb.RaiseError(err)
	}

	mrb.SetIV(self, "@mode", mode)
	mrb.SetIV(self, "@opt", opt)
	InitTextMode(mrb, ret, ioObject, mode, opt)

	if block.IsNil() {
		return ret
	}

	obj, yieldErr := rt.Yield1(mrb, block, ret)
	if closer, ok := ioObject.(io.Closer); ok {
		_ = closer.Close()
	}
	if yieldErr != nil {
		return mrb.RaiseError(yieldErr)
	}

	return obj
}

// ioPipe internally opens os.Pipe, returning os.File for reader and writer
// IO.__oruby_pipe_fds: a pipe's [read fd, write fd]. Their *os.File (Go's
// pollable pipe ends) wait in pendingPipes until IO#initialize(fd) claims
// them, so IO.pipe can make instances the way MRI does: allocate and
// initialize, not new.
// ioWflush is IO#__oruby_wflush: the write buffer written out (sync = true)
func ioWflush(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := wbufFlush(mrb, self); err != nil {
		return raiseWriteErr(mrb, self, err)
	}
	return mrb.NilValue()
}

// ioWbufHas is IO#__oruby_wbuf?: the write buffer holds bytes
func ioWbufHas(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return rt.Bool(wbufHas(mrb, self))
}

// ioNewlineConv is the newline decorators' byte work (core_ext's
// 33_io_encoding.rb), without a gsub per write: IO.__oruby_nlconv(str, mode)
// is a new string of str's bytes with "\n" as "\r\n" (mode 0, crlf and
// Windows text mode written) or "\r" (1, cr), or with "\r\n" and "\r" as
// "\n" (2, universal newline read). The caller sets its encoding.
func ioNewlineConv(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	str, mode := args.Item(0), args.Item(1).Int()
	b := rubyBytesOf(str)
	switch mode {
	case 0:
		b = bytes.ReplaceAll(b, []byte("\n"), []byte("\r\n"))
	case 1:
		b = bytes.ReplaceAll(b, []byte("\n"), []byte("\r"))
	default:
		b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
		b = bytes.ReplaceAll(b, []byte("\r"), []byte("\n"))
	}
	return mrb.StrNew(string(b))
}

func ioPipeFds(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	r, w, err := os.Pipe()
	if err != nil {
		return mrb.SysFail(err)
	}
	rfd, wfd := RawFd(r), RawFd(w)
	pendingMu.Lock()
	pendingPipes[rfd] = r
	pendingPipes[wfd] = w
	pendingMu.Unlock()
	return mrb.AryNewFromValues(rt.Int(rfd).Value(), rt.Int(wfd).Value())
}

var (
	pendingMu    sync.Mutex
	pendingPipes = map[int]*os.File{}
)

// ClaimPipeFD is the *os.File of a descriptor IO.__oruby_pipe_fds made, nil
// for any other
func ClaimPipeFD(fd int) *os.File {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	f := pendingPipes[fd]
	delete(pendingPipes, fd)
	return f
}

func ioPipe(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	r, w, err := os.Pipe()
	if err != nil {
		return mrb.SysFail(err)
	}

	cIO := mrb.ClassGet("IO")
	rVal := mrb.DataWrapInterface(cIO, r).Value()
	wVal := mrb.DataWrapInterface(cIO, w).Value()
	SetTextMode(mrb, rVal, TextPipe)
	SetTextMode(mrb, wVal, TextPipe)

	return mrb.AryNewFromValues(rVal, wVal)
}

func ioSReadlines(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if rt.Pure {
		return sReadlinesPure(mrb)
	}
	a := mrb.GetArgs()

	reader, closer, err := openLineReader(mrb, a.Item(0), a, mrb.KeywordArgs(), 1)
	if err != nil {
		return raiseOpenErr(mrb, err)
	}

	enc, err := ReadEncOf(mrb, mrb.KeywordArgs().Value())
	if err != nil {
		return mrb.RaiseError(err)
	}
	ret := mrb.AryNewCapa(15)
	for first := true; reader.Scan(); first = false {
		line, err := lineOf(mrb, enc, reader, first)
		if err != nil {
			return mrb.RaiseError(err)
		}
		rt.AryPush(mrb, ret.Value(), line)
	}
	if closer != nil {
		_ = closer.Close()
	}

	return ret
}

// lineOf is the line r scanned, in the encoding enc.
func lineOf(mrb *rt.MrbState, enc ReadEnc, r *bufio.Scanner, first bool) (rt.Value, error) {
	if !rt.Pure {
		return mrb.StrNew(r.Text()).Value(), nil
	}
	b := r.Bytes()
	if first {
		b = enc.SkipBOM(b)
	}
	return enc.Apply(mrb, mrb.StrNew(string(b)).Value())
}

func ioForeach(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	a := mrb.GetArgs()
	kwargs := rt.GetArgsKwHash(mrb)
	block := mrb.GetArgsBlock()
	if rt.Pure {
		if block.IsNil() {
			return linesEnum(mrb, self, "foreach")
		}
		return sForeachPure(mrb, block.Value())
	}
	reader, closer, err := openLineReader(mrb, a.Item(0), a, kwargs, 1)
	if err != nil {
		return raiseOpenErr(mrb, err)
	}

	enc, err := ReadEncOf(mrb, kwargs.Value())
	if err != nil {
		return mrb.RaiseError(err)
	}
	lines := mrb.AryNewCapa(15)
	for first := true; reader.Scan(); first = false {
		line, err := lineOf(mrb, enc, reader, first)
		if err == nil && block.IsNil() {
			rt.AryPush(mrb, lines.Value(), line)
			continue
		}
		if err == nil {
			_, err = rt.Yield1(mrb, block, line)
		}
		if err != nil {
			if closer != nil {
				_ = closer.Close()
			}
			return mrb.RaiseError(err)
		}
	}
	if closer != nil {
		_ = closer.Close()
	}

	if !block.IsNil() {
		return mrb.NilValue()
	}

	ret, err := rt.FuncallWithBlock(mrb, lines.Value(), "to_enum")
	if err != nil {
		return mrb.RaiseError(err)
	}

	return ret
}

// IO#__oruby_fcntl(cmd, arg): fcntl with an integer argument (IO#fcntl,
// io_methods.rb, checks the arguments)
func ioFcntl(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	cmd, arg := mrb.GetArgs2()
	f, err := getFile(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}
	r, err := platformFcntl(f, int(cmd.Int()), int(arg.Int()))
	if err != nil {
		return mrb.SysFail(err)
	}
	return rt.Int(r)
}

// IO.__oruby_fd_flags(fd): the status flags of descriptor fd (F_GETFL), or
// nil where they are not known
func ioFdFlags(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	fl, ok := fdFlags(int(mrb.GetArgsFirst().Int()))
	if !ok {
		return mrb.NilValue()
	}
	return rt.Int(fl)
}

func getStream(mrb *rt.MrbState, mode int, item rt.Value) (interface{}, error) {
	switch item.Type() {
	case rt.MrbTTCData:
		return mrb.Data(item), nil
	}
	return nil, rt.EArgumentError("IO Stream or name expected")
}

// raiseOpenErr raises err: an OS error as its Errno (Errno::ENOENT), as
// File.read does, anything else as is.
func raiseOpenErr(mrb *rt.MrbState, err error) rt.MrbValue {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return mrb.SysFail(err)
	}
	return mrb.RaiseError(err)
}

// openPath opens a path to read, a mounted bundle's file too (as File.read
// does: a virtual path, or the relative name a bundle's code was compiled
// under); a compiled .rb file reads as its source (OrbReadAsset).
func openPath(mrb *rt.MrbState, p string) (interface{}, error) {
	if v, ok := mrb.OrbRelativePath(p); ok {
		p = v
	}
	if rt.IsOrbVirtualPath(p) {
		data, ok := mrb.OrbReadAsset(p)
		if !ok {
			return nil, &os.PathError{Op: "open", Path: p, Err: syscall.ENOENT}
		}
		return bytes.NewReader(data), nil
	}
	return os.Open(p)
}

func openIO(mrb *rt.MrbState, fd, mode, opt rt.Value) (interface{}, error) {
	var ioObject interface{}

	switch fd.Type() {
	case rt.MrbTTString:
		p, err := rt.FSPath(mrb, fd)
		if err != nil {
			return nil, err
		}
		return openPath(mrb, p)
	case rt.MrbTTCData:
		ioObject = mrb.Data(fd)
		switch ioObject.(type) {
		case io.Reader, io.Writer, *os.File, *io.PipeReader, *io.PipeWriter:
			return ioObject, nil
		default:
			ret, err := rt.FuncallWithBlock(mrb, fd, "to_io")
			if err == nil {
				return mrb.Data(ret), nil
			}
		}
	case rt.MrbTTObject:
		if path, err := rt.Funcall(mrb, fd, "to_path"); err == nil && path.IsString() {
			p, err := rt.FSPath(mrb, path)
			if err != nil {
				return nil, err
			}
			return openPath(mrb, p)
		}
		if path, err := rt.Funcall(mrb, fd, "to_str"); err == nil && path.IsString() {
			p, err := rt.FSPath(mrb, path)
			if err != nil {
				return nil, err
			}
			return openPath(mrb, p)
		}
		ret, err := rt.FuncallWithBlock(mrb, fd, "to_io")
		if err == nil {
			return mrb.Data(ret), nil
		}
	}

	return nil, rt.EArgumentError("First argument must be fd or IO object")
}
