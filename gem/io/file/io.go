package file

import (
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"syscall"

	gemIO "github.com/oruby/oruby/gem/io"
	rt "github.com/oruby/oruby/rt"
)

func init() {
	gemIO.FileStat = fileStatOf // IO#stat as File.stat makes it
}

func initIOMethods(mrb *rt.MrbState) rt.RClass {
	cIO := mrb.ClassGet("IO")
	cIO.DefineClassMethod("sysopen", ioSysopen, mrb.ArgsArg(1, 2))
	cIO.DefineClassMethod("_binread", ioBinreadInternal, mrb.ArgsArg(1, 2))
	cIO.DefineClassMethod("_read", ioReadInternal, mrb.ArgsArg(1, 3))
	cIO.DefineClassMethod("_binwrite", ioBinwriteInternal, mrb.ArgsArg(2, 2))
	cIO.DefineClassMethod("_write", ioWriteInternal, mrb.ArgsArg(2, 2))
	cIO.DefineMethod("__oruby_reopen_io", ioReopenIO, mrb.ArgsReq(1))
	cIO.DefineMethod("__oruby_reopen_path", ioReopenPath, mrb.ArgsReq(3))

	err := evalFileHelper(mrb, "io_rw", ioRwRb)
	if err != nil {
		panic(err)
	}

	ioData := mrb.GemData("io").(*gemIO.IoData)
	ioData.GetStream = fileGetStream
	ioData.OpenIO = fileOpenIO

	return cIO
}

// TODO: this will leak file descriptors, if not properly closed
//
//	this method returns int; MRI closes fd when returned variablee is GC-ed
//	mruby Int/Fixnum is not in GC arena.
//	mruby DATA structure does get free
func ioSysopen(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	path := args.Item(0)
	mode := args.Item(1)
	perm := args.ItemDefInt(2, 0666)

	flags, err := modeToFlags(mrb, mode)
	if err != nil {
		return mrb.RaiseError(err)
	}

	if flags == 0 {
		flags = os.O_RDONLY
	}

	p, err := rt.FSPath(mrb, path.Value())
	if err != nil {
		return mrb.RaiseError(err)
	}
	p = resolveOrbPath(mrb, p)
	f, err := platformOpenFile(p, flags, os.FileMode(perm))
	if err != nil {
		return mrb.SysFail(err)
	}

	return rt.Int(int(int(f)))
}

func binaryStringValue(mrb *rt.MrbState, buf []byte) rt.Value {
	v := mrb.BytesValue(buf)
	if mrb.RespondTo(v, mrb.Intern("force_encoding")) {
		modEnc := mrb.EncodingClass()
		if !modEnc.IsNil() && rt.ConstDefined(mrb, modEnc, mrb.Intern("BINARY")) {
			binEnc := rt.ConstGet(mrb, modEnc, mrb.Intern("BINARY"))
			_, _ = rt.Funcall(mrb, v, "force_encoding", binEnc)
		} else {
			_, _ = rt.Funcall(mrb, v, "force_encoding", mrb.StringValue("ASCII-8BIT"))
		}
	}
	return v
}

func rwNameLenOffset(name string, offset int64, length *int64) (*os.File, error) {
	f, err := osOpenFile(name, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}

	if *length == -1 {
		stat, err := f.Stat()
		if err != nil {
			return f, err
		}

		*length = stat.Size() - offset
	}

	return f, nil
}

func ioBinreadInternal(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	rawArgs := mrb.GetArgs().Slice()
	if len(rawArgs) < 1 {
		return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments (given 0, expected 1..3)")
	}

	nameVal := rawArgs[0]
	name, err := pathString(mrb, nameVal)
	if err != nil {
		return raisePathError(mrb, err)
	}

	var hasLength bool
	var length int64
	if len(rawArgs) >= 2 && !rawArgs[1].IsNil() {
		hasLength = true
		length = rawArgs[1].Int64()
		if length < 0 {
			return mrb.Raise(mrb.EArgumentError(), "negative length given")
		}
		if length == 0 {
			return binaryStringValue(mrb, []byte(""))
		}
	}

	var offset int64
	if len(rawArgs) >= 3 && !rawArgs[2].IsNil() {
		offset = rawArgs[2].Int64()
		if offset < 0 {
			return mrb.SysFail(syscall.EINVAL)
		}
	}

	if v, ok := mrb.OrbRelativePath(name); ok {
		name = v
	}
	name = resolveOrbPath(mrb, name)
	if rt.IsOrbVirtualPath(name) {
		data, ok := mrb.OrbReadAsset(name)
		if !ok {
			return mrb.SysFail(&os.PathError{Op: "open", Path: name, Err: syscall.ENOENT})
		}
		fileSize := int64(len(data))
		if offset >= fileSize {
			if hasLength {
				return mrb.NilValue()
			}
			return binaryStringValue(mrb, []byte(""))
		}
		rem := fileSize - offset
		toRead := rem
		if hasLength && length < rem {
			toRead = length
		}
		return binaryStringValue(mrb, data[offset:offset+toRead])
	}

	f, err := osOpenFile(name, os.O_RDONLY, 0)
	if err != nil {
		return mrb.SysFail(err)
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil {
		return mrb.SysFail(err)
	}
	fileSize := stat.Size()

	if offset >= fileSize {
		if hasLength {
			return mrb.NilValue()
		}
		return binaryStringValue(mrb, []byte(""))
	}

	rem := fileSize - offset
	toRead := rem
	if hasLength && length < rem {
		toRead = length
	}

	buf := make([]byte, toRead)
	n, err := f.ReadAt(buf, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return mrb.SysFail(err)
	}

	return binaryStringValue(mrb, buf[:n])
}

func ioReadInternal(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	rawArgs := mrb.GetArgs().Slice()
	if len(rawArgs) < 1 {
		return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments (given 0, expected 1..4)")
	}

	nameVal := rawArgs[0]
	name, err := pathString(mrb, nameVal)
	if err != nil {
		return raisePathError(mrb, err)
	}

	var hasLength bool
	var length int64
	if len(rawArgs) >= 2 && !rawArgs[1].IsNil() {
		hasLength = true
		length = rawArgs[1].Int64()
		if length < 0 {
			return mrb.Raise(mrb.EArgumentError(), "negative length given")
		}
		if length == 0 {
			return binaryStringValue(mrb, []byte(""))
		}
	}

	var offset int64
	if len(rawArgs) >= 3 && !rawArgs[2].IsNil() {
		offset = rawArgs[2].Int64()
		if offset < 0 {
			return mrb.SysFail(syscall.EINVAL)
		}
	}

	var opts rt.Value
	if len(rawArgs) >= 4 && !rawArgs[3].IsNil() {
		opts = rawArgs[3]
		if opts.Type() == rt.MrbTTHash {
			modeVal := mrb.HashGet(opts, mrb.SymbolValue(mrb.Intern("mode")))
			if modeVal.IsNil() {
				modeVal = mrb.HashGet(opts, mrb.StringValue("mode"))
			}
			if !modeVal.IsNil() {
				m := mrb.String(modeVal)
				if m == "w" || m == "w+" || (!strings.Contains(m, "r") && !strings.Contains(m, "+")) {
					return gemIO.RaiseIOError(mrb, "not opened for reading")
				}
			}
		}
	}

	var buf []byte
	var n int
	if v, ok := mrb.OrbRelativePath(name); ok {
		name = v
	}
	name = resolveOrbPath(mrb, name)
	if rt.IsOrbVirtualPath(name) {
		data, ok := mrb.OrbReadAsset(name)
		if !ok {
			return mrb.SysFail(&os.PathError{Op: "open", Path: name, Err: syscall.ENOENT})
		}
		fileSize := int64(len(data))
		if offset >= fileSize {
			if hasLength {
				return mrb.NilValue()
			}
			return mrb.StrNew("")
		}
		rem := fileSize - offset
		toRead := rem
		if hasLength && length < rem {
			toRead = length
		}
		buf = data[offset : offset+toRead]
		n = len(buf)
	} else {
		f, err := osOpenFile(name, os.O_RDONLY, 0)
		if err != nil {
			return mrb.SysFail(err)
		}
		defer f.Close()

		stat, err := f.Stat()
		if err != nil {
			return mrb.SysFail(err)
		}
		fileSize := stat.Size()

		if offset >= fileSize {
			if hasLength {
				return mrb.NilValue()
			}
			return mrb.StrNew("")
		}

		rem := fileSize - offset
		toRead := rem
		if hasLength && length < rem {
			toRead = length
		}

		buf = make([]byte, toRead)
		n, err = f.ReadAt(buf, offset)
		if err != nil && !errors.Is(err, io.EOF) {
			return mrb.SysFail(err)
		}
	}

	if rt.Pure && !hasLength {
		enc, err := gemIO.ReadEncOf(mrb, opts)
		if err != nil {
			return mrb.RaiseError(err)
		}
		text := enc.SkipBOM(buf[:n])
		if offset == 0 { // MRI seeks, which leaves its text mode
			text = enc.Text(text)
		}
		ret, err := enc.Apply(mrb, mrb.StrNew(string(text)).Value())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return ret
	}
	ret := mrb.StrNew(string(buf[:n]))
	if hasLength {
		if mrb.RespondTo(ret, mrb.Intern("force_encoding")) {
			modEnc := mrb.EncodingClass()
			if !modEnc.IsNil() && rt.ConstDefined(mrb, modEnc, mrb.Intern("BINARY")) {
				binEnc := rt.ConstGet(mrb, modEnc, mrb.Intern("BINARY"))
				_, _ = rt.Funcall(mrb, ret, "force_encoding", binEnc)
			}
		}
	} else if !opts.IsNil() && opts.Type() == rt.MrbTTHash {
		encVal := mrb.HashGet(opts, mrb.SymbolValue(mrb.Intern("encoding")))
		if encVal.IsNil() {
			encVal = mrb.HashGet(opts, mrb.StringValue("encoding"))
		}
		if encVal.IsNil() {
			encVal = mrb.HashGet(opts, mrb.SymbolValue(mrb.Intern("external_encoding")))
			if encVal.IsNil() {
				encVal = mrb.HashGet(opts, mrb.StringValue("external_encoding"))
			}
		}
		if !encVal.IsNil() && mrb.RespondTo(ret, mrb.Intern("force_encoding")) {
			_, _ = rt.Funcall(mrb, ret, "force_encoding", encVal)
		}
	}
	return ret
}

func ioBinwriteInternal(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return ioWriteFile(mrb, false)
}

func ioWriteInternal(mrb *rt.MrbState, self rt.Value) rt.MrbValue { return ioWriteFile(mrb, true) }

// ioWriteFile is IO.binwrite, or IO.write (text: Windows text mode applies)
func ioWriteFile(mrb *rt.MrbState, text bool) rt.MrbValue {
	rawArgs := mrb.GetArgs().Slice()
	if len(rawArgs) < 2 {
		return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments (given 0, expected 2..4)")
	}

	nameVal := rawArgs[0]
	name, err := pathString(mrb, nameVal)
	if err != nil {
		return raisePathError(mrb, err)
	}

	strVal := rawArgs[1]
	var strBytes []byte
	if rt.MrbStringP(strVal) {
		strBytes = []byte(mrb.String(strVal))
	} else {
		s, err := rt.Funcall(mrb, strVal, "to_s")
		if err != nil {
			return mrb.Raise(mrb.ETypeError(), "cannot convert to string")
		}
		strBytes = []byte(mrb.String(s))
	}

	hasOffset := len(rawArgs) >= 3 && !rawArgs[2].IsNil()
	var offset int64
	if hasOffset {
		offset = rawArgs[2].Int64()
	}

	flags := os.O_CREATE | os.O_WRONLY
	defaultTrunc := !hasOffset
	perm := 0666

	if len(rawArgs) >= 4 && !rawArgs[3].IsNil() {
		opts := rawArgs[3]
		if opts.Type() == rt.MrbTTHash {
			modeVal := mrb.HashGet(opts, mrb.SymbolValue(mrb.Intern("mode")))
			if modeVal.IsNil() {
				modeVal = mrb.HashGet(opts, mrb.StringValue("mode"))
			}
			if !modeVal.IsNil() {
				m := mrb.String(modeVal)
				if m == "r" || m == "rb" {
					return gemIO.RaiseIOError(mrb, "not opened for writing")
				}
				if strings.Contains(m, "w") {
					defaultTrunc = true
				} else if strings.Contains(m, "a") {
					defaultTrunc = false
					flags |= os.O_APPEND
				}
			}

			flagsVal := mrb.HashGet(opts, mrb.SymbolValue(mrb.Intern("flags")))
			if flagsVal.IsNil() {
				flagsVal = mrb.HashGet(opts, mrb.StringValue("flags"))
			}
			if !flagsVal.IsNil() && flagsVal.Type() == rt.MrbTTFixnum {
				flags |= int(flagsVal.Int())
			}

			permVal := mrb.HashGet(opts, mrb.SymbolValue(mrb.Intern("perm")))
			if permVal.IsNil() {
				permVal = mrb.HashGet(opts, mrb.StringValue("perm"))
			}
			if !permVal.IsNil() && permVal.Type() == rt.MrbTTFixnum {
				perm = int(permVal.Int())
			}
		}
	}

	if defaultTrunc {
		flags |= os.O_TRUNC
	}

	// tmp/, log/ and storage/ of a bundle's app root are on disk
	name = resolveOrbPath(mrb, name)
	fd, err := platformOpenFile(name, flags, os.FileMode(perm))
	if err != nil {
		return mrb.SysFail(err)
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()

	var n int
	if hasOffset {
		n, err = f.WriteAt(strBytes, offset)
	} else if text {
		opts := rt.Nil
		if len(rawArgs) >= 4 {
			opts = rawArgs[3]
		}
		var count int
		if strBytes, count, err = gemIO.WrittenText(mrb, opts, strBytes); err != nil {
			return mrb.RaiseError(err)
		}
		if n, err = f.Write(strBytes); err == nil {
			n = count
		}
	} else {
		n, err = f.Write(strBytes)
	}
	if err != nil {
		return mrb.SysFail(err)
	}

	return rt.Int(int(n))
}

func fileGetStream(mrb *rt.MrbState, mode int, item rt.Value) (interface{}, error) {
	switch item.Type() {
	case rt.MrbTTString:
		p, err := rt.FSPath(mrb, item)
		if err != nil {
			return nil, err
		}
		p = resolveOrbPath(mrb, p)
		ret, err := osOpenFile(p, mode, 0666)
		return ret, err
	case rt.MrbTTCData:
		return mrb.Data(item), nil
	}
	return nil, rt.EArgumentError("IO Stream or name expected")
}

func fileOpenIO(mrb *rt.MrbState, fd, mode, opt rt.Value) (interface{}, error) {
	var ioObject interface{}

	switch fd.Type() {
	case rt.MrbTTString:
		flags, err := parseFlags(mrb, mode, opt)
		if err != nil {
			return nil, err
		}

		if flags == 0 {
			flags = os.O_RDONLY
		}

		p, err := rt.FSPath(mrb, fd)
		if err != nil {
			return nil, err
		}
		p = resolveOrbPath(mrb, p)
		ioObject, err = osOpenFile(p, flags, 0666)
		if err != nil {
			return nil, err
		}
		return ioObject, nil
	case rt.MrbTTFixnum:
		if f := gemIO.ClaimPipeFD(int(fd.Int())); f != nil {
			return f, nil // an end of IO.pipe
		}
		f := os.NewFile(gemIO.FdHandle(int(fd.Int())), "fd")
		if f == nil {
			return nil, rt.EArgumentError("invalid file descriptor")
		}
		return keepFD(f), nil
	case rt.MrbTTCptr:
		f := os.NewFile(rt.Uintptr(fd), "fd")
		if f == nil {
			return nil, rt.EArgumentError("invalid file descriptor")
		}
		return keepFD(f), nil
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
		ret, err := rt.FuncallWithBlock(mrb, fd, "to_io")
		if err == nil {
			return mrb.Data(ret), nil
		}
	}

	return nil, rt.EArgumentError("First argument must be fd or IO object")
}

// io.__oruby_reopen_io(other): self takes other's stream (MRI's io_reopen):
// other's descriptor is duplicated onto self's, at other's position
func ioReopenIO(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	other := mrb.GetArgsFirst()
	f, ok := mrb.Data(self).(*os.File)
	of, ok2 := mrb.Data(other).(*os.File)
	if !ok || !ok2 {
		return mrb.EArgumentError().Raise("reopen supported only for files")
	}
	gemIO.ResetReadBuffer(mrb, self)
	gemIO.DropReadBuffer(mrb, other)
	fd, ofd := gemIO.RawFd(f), gemIO.RawFd(of)
	if fd != ofd {
		if err := dupOnto(ofd, fd); errors.Is(err, errors.ErrUnsupported) {
			// Windows: no dup2, self takes a duplicate of other's handle
			nf, derr := platformDup(of)
			if derr != nil {
				return mrb.SysFail(derr)
			}
			takeOver(f, nf)
			mrb.DataSetInterface(self, nf)
			gemIO.CopyTextMode(mrb, self, other)
			rt.SetIV(mrb, self, "@lineno", 0)
			mrb.ObjSetClass(self, mrb.ObjClass(other))
			return self
		} else if err != nil {
			return mrb.SysFail(err)
		}
	}
	if fd > 2 {
		_ = gemIO.SetCloseOnExec(f, true)
	}
	gemIO.CopyTextMode(mrb, self, other)
	rt.SetIV(mrb, self, "@lineno", 0)
	mrb.ObjSetClass(self, mrb.ObjClass(other))
	return self
}

// io.__oruby_reopen_path(path, mode, opt): self reads/writes the file at
// path (MRI's rb_io_reopen). An open IO keeps its descriptor number (the
// file is duplicated onto it, so exec'd children see it); a closed one gets
// the new descriptor. mode nil: the IO's own open mode.
func ioReopenPath(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	pathV, modeV, optV := mrb.GetArgs3()
	newPath, err := pathString(mrb, pathV)
	if err != nil {
		return raisePathError(mrb, err)
	}
	if modeV.IsNil() && (optV.IsNil() || mrb.HashFetch(optV, mrb.SymbolValue(mrb.Intern("mode")), mrb.NilValue()).IsNil()) {
		modeV, optV = mrb.GetIV(self, "@mode"), mrb.GetIV(self, "@opt")
	} else {
		rt.SetIV(mrb, self, "@mode", modeV)
		rt.SetIV(mrb, self, "@opt", optV)
	}
	flags, err := parseFlags(mrb, modeV, optV)
	if err != nil {
		return mrb.RaiseError(err)
	}
	newPath = resolveOrbPath(mrb, newPath)
	nf, err := osOpenFile(newPath, flags, 0666)
	if err != nil {
		return mrb.SysFail(err)
	}
	gemIO.ResetReadBuffer(mrb, self)
	if !modeV.IsNil() || !optV.IsNil() {
		gemIO.InitTextMode(mrb, self, nf, modeV, optV)
	}
	rt.SetIV(mrb, self, "@lineno", 0)
	rt.SetIV(mrb, self, "@path", pathV)

	f, ok := mrb.Data(self).(*os.File)
	if ok && f != nil && !mrb.GetIV(self, "@closed").Bool() && gemIO.RawFd(f) >= 0 {
		fd := gemIO.RawFd(f)
		err := dupOnto(gemIO.RawFd(nf), fd)
		if !errors.Is(err, errors.ErrUnsupported) { // Windows: self takes nf below
			_ = nf.Close()
			if err != nil {
				return mrb.SysFail(err)
			}
			if fd > 2 {
				_ = gemIO.SetCloseOnExec(f, true)
			}
			return self
		}
		takeOver(f, nf)
	}
	mrb.DataSetInterface(self, nf)
	rt.SetIV(mrb, self, "@closed", mrb.FalseValue())
	return self
}

// notOpenedErr: gem/io's NotOpened (a handle without that access)
func notOpenedErr(err error) bool { return gemIO.NotOpened(err) }

// fdHandle: the handle of Ruby descriptor fd (gem/io's FdHandle)
func fdHandle(fd int) int { return int(gemIO.FdHandle(fd)) }

// takeOver: nf replaces f as the IO's file where there is no dup2
// (Windows), as dup2 would: a standard stream gets nf as the process's
// standard handle, any other f is closed (its file can be deleted then)
func takeOver(f, nf *os.File) {
	if i := gemIO.StdIndex(f); i >= 0 {
		gemIO.SetStdFile(i, nf)
		return
	}
	_ = f.Close()
}

// externalFiles keeps the *os.File values made for descriptor numbers
// passed in from Ruby (IO.new(fd), IO.for_fd) reachable: Go's finalizer would
// otherwise close the number when the value is collected, even after Ruby
// closed it or the number was reused (the Go runtime's own kqueue/epoll
// descriptor included). Ruby code closes them explicitly, as in MRI.
var (
	externalMu    sync.Mutex
	externalFiles []*os.File
)

func keepFD(f *os.File) *os.File {
	externalMu.Lock()
	externalFiles = append(externalFiles, f)
	externalMu.Unlock()
	return f
}
