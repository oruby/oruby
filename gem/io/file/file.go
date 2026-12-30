package file

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	gemIO "github.com/oruby/oruby/gem/io"
	"github.com/oruby/oruby/internal/realpath"
	rt "github.com/oruby/oruby/rt"
)

type typeError struct{ msg string }

func (e *typeError) Error() string { return e.msg }

type argumentError struct{ msg string }

func (e *argumentError) Error() string { return e.msg }

type compatibilityError struct{ msg string }

func (e *compatibilityError) Error() string { return e.msg }

func init() {
	rt.Gem("io/file", func(mrb *rt.MrbState) interface{} {
		mrb.Require("io")
		cIO := initIOMethods(mrb)

		fileClass := mrb.DefineClass("File", cIO)
		fileClass.AttachType((*os.File)(nil))

		consts := initFileConsts(mrb, cIO, fileClass)
		fileClass.Include(consts)
		initFileStat(mrb, fileClass)
		initFileTest(mrb)
		initTmpFile(mrb, fileClass)
		initDir(mrb)

		mrb.DefineClassMethod(fileClass, "absolute_path", fileAbsolutePath, mrb.ArgsArg(1, 1))
		mrb.DefineClassMethod(fileClass, "absolute_path?", fileIsAbsolutePath, mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "atime", mrb.ArgsReq(1))
		mrb.DefineClassMethod(fileClass, "basename", fileBasename, mrb.ArgsArg(1, 1))
		proxyClassMethodToStat(fileClass, "birthtime", mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "blockdev?", mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "chardev?", mrb.ArgsReq(1))
		mrb.DefineClassMethod(fileClass, "chmod", fileChmod, mrb.ArgsReq(1)|mrb.ArgsRest())
		mrb.DefineClassMethod(fileClass, "chown", fileChown, mrb.ArgsReq(2)|mrb.ArgsRest())
		proxyClassMethodToStat(fileClass, "ctime", mrb.ArgsReq(1))
		mrb.DefineClassMethod(fileClass, "delete", fileUnlink, mrb.ArgsAny())
		proxyClassMethodToStat(fileClass, "directory?", mrb.ArgsReq(1))
		mrb.DefineClassMethod(fileClass, "dirname", fileDirname, mrb.ArgsArg(1, 1))
		proxyClassMethodToStat(fileClass, "empty?", mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "executable?", mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "executable_real?", mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "exist?", mrb.ArgsReq(1))
		mrb.DefineClassMethod(fileClass, "expand_path", fileExpandPath, mrb.ArgsArg(1, 1))
		mrb.DefineClassMethod(fileClass, "extname", fileExtname, mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "file?", mrb.ArgsReq(1))
		mrb.DefineClassMethod(fileClass, "match?", fileMatch, mrb.ArgsArg(2, 1))
		mrb.DefineClassMethod(fileClass, "fnmatch", fileFnMatch, mrb.ArgsArg(2, 1))
		mrb.DefineClassMethod(fileClass, "fnmatch?", fileFnMatch, mrb.ArgsArg(2, 1))
		mrb.DefineClassMethod(fileClass, "ftype", fileFtype, mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "grpowned?", mrb.ArgsReq(1))
		mrb.DefineClassMethod(fileClass, "identical?", fileIdentical, mrb.ArgsReq(2))
		mrb.DefineClassMethod(fileClass, "join", fileJoin, mrb.ArgsAny())
		mrb.DefineClassMethod(fileClass, "lchown", fileLchown, mrb.ArgsReq(2))
		mrb.DefineClassMethod(fileClass, "link", fileLink, mrb.ArgsReq(2))
		mrb.DefineClassMethod(fileClass, "lstat", fileLStat, mrb.ArgsReq(1))
		mrb.DefineClassMethod(fileClass, "lchmod", fileLchmod, mrb.ArgsReq(1)|mrb.ArgsRest())
		//lutime
		mrb.DefineClassMethod(fileClass, "mkfifo", fileMkfifio, mrb.ArgsArg(1, 1))
		proxyClassMethodToStat(fileClass, "mtime", mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "owned?", mrb.ArgsReq(1))
		mrb.DefineClassMethod(fileClass, "path", filePath, mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "pipe?", mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "readable?", mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "readable_real?", mrb.ArgsReq(1))
		mrb.DefineClassMethod(fileClass, "readlink", fileReadlink, mrb.ArgsReq(1))
		mrb.DefineClassMethod(fileClass, "realdirpath", fileRealdirpath, mrb.ArgsArg(1, 1))
		mrb.DefineClassMethod(fileClass, "realpath", fileRealpath, mrb.ArgsArg(1, 1))
		mrb.DefineClassMethod(fileClass, "rename", fileRename, mrb.ArgsReq(2))
		proxyClassMethodToStat(fileClass, "setgid?", mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "setuid?", mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "size", mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "size?", mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "socket?", mrb.ArgsReq(1))
		mrb.DefineClassMethod(fileClass, "split", fileSplit, mrb.ArgsReq(1))
		mrb.DefineClassMethod(fileClass, "stat", fileStat, mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "sticky?", mrb.ArgsReq(1))
		mrb.DefineClassMethod(fileClass, "symlink", fileSymlink, mrb.ArgsReq(2))
		mrb.DefineClassMethod(fileClass, "symlink?", fileIsSymlink, mrb.ArgsReq(1))
		mrb.DefineClassMethod(fileClass, "truncate", fileTruncate, mrb.ArgsReq(2))
		mrb.DefineClassMethod(fileClass, "umask", fileUmask, mrb.ArgsOpt(1))
		mrb.DefineClassMethod(fileClass, "unlink", fileUnlink, mrb.ArgsAny())
		mrb.DefineClassMethod(fileClass, "utime", fileUtime, mrb.ArgsReq(2)|mrb.ArgsRest())
		mrb.DefineClassMethod(fileClass, "lutime", fileLutime, mrb.ArgsReq(2)|mrb.ArgsRest())
		proxyClassMethodToStat(fileClass, "world_readable?", mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "world_writable?", mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "writable?", mrb.ArgsReq(1))
		proxyClassMethodToStat(fileClass, "writable_real?", mrb.ArgsReq(1))
		// zero? is empty? itself (MRI's alias)
		mrb.DefineAlias(rt.SingletonClass(mrb, fileClass.Value()), "zero?", "empty?")

		evalFileHelper(mrb, "file_open", fileOpenRb)
		mrb.DefineMethod(fileClass, "initialize", fileInit, mrb.ArgsReq(1)|mrb.ArgsOpt(2)|mrb.ArgsKey(0, 1)|mrb.ArgsBlock())

		proxyMethodToStat(fileClass, "atime", mrb.ArgsNone())
		mrb.DefineMethod(fileClass, "chmod", fileFChmod, mrb.ArgsReq(1))
		mrb.DefineMethod(fileClass, "chown", fileFChown, mrb.ArgsReq(2))
		proxyMethodToStat(fileClass, "birthtime", mrb.ArgsNone())
		proxyMethodToStat(fileClass, "ctime", mrb.ArgsNone())
		mrb.DefineMethod(fileClass, "flock", fileFlock, mrb.ArgsReq(1))
		mrb.DefineMethod(fileClass, "lstat", fileFLStat, mrb.ArgsNone())
		proxyMethodToStat(fileClass, "mtime", mrb.ArgsNone())
		proxyMethodToStat(fileClass, "size", mrb.ArgsNone())
		mrb.DefineMethod(fileClass, "to_path", fileToPath, mrb.ArgsNone())
		mrb.AliasMethod(fileClass, mrb.Intern("path"), mrb.Intern("to_path"))
		mrb.DefineMethod(fileClass, "truncate", fileFTruncate, mrb.ArgsReq(1))
		return nil
	})
}

func proxyClassMethodToStat(fileClass rt.RClass, name string, args rt.MrbAspec) {
	fileClass.DefineClassMethod(name, func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		ai := mrb.GCArenaSave()
		defer mrb.GCArenaRestore(ai)

		rawArgs := mrb.GetArgs().Slice()
		if len(rawArgs) != 1 {
			return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1)", len(rawArgs))
		}

		stat, err := getStat(mrb, rawArgs[0])
		if err != nil {
			if _, ok := err.(*typeError); ok {
				return raisePathError(mrb, err)
			}
			if _, ok := err.(*compatibilityError); ok {
				return raisePathError(mrb, err)
			}
			if _, ok := err.(*argumentError); ok {
				return raisePathError(mrb, err)
			}
			// predicates answer false (or nil) for any failed stat, as
			// MRI's do: ENOENT, ENOTDIR, ENAMETOOLONG, ELOOP, EACCES, ...
			var pathErr *os.PathError
			if strings.HasSuffix(name, "?") && (errors.As(err, &pathErr) || os.IsNotExist(err) || errors.Is(err, syscall.ENOENT)) {
				if name == "size?" || name == "world_readable?" || name == "world_writable?" {
					return rt.Nil
				}
				return rt.False
			}
			return mrb.SysFail(err)
		}
		if name == "exist?" || name == "exists?" {
			return rt.True
		}
		statClass := mrb.DataValue(stat)
		ret, err := rt.FuncallWithBlock(mrb, statClass, name)
		if err != nil {
			return mrb.RaiseError(err)
		}

		return ret
	}, args)
}

func proxyMethodToStat(fileClass rt.RClass, name string, args rt.MrbAspec) {
	fileClass.DefineMethod(name, func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		ai := mrb.GCArenaSave()
		defer mrb.GCArenaRestore(ai)

		rawArgs := mrb.GetArgs().Slice()
		if len(rawArgs) != 0 {
			return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 0)", len(rawArgs))
		}

		if res, err := rt.Funcall(mrb, self, "closed?"); err == nil && res.Bool() {
			return mrb.Raise(mrb.ClassGet("IOError"), "closed stream")
		}
		data := mrb.Data(self)
		if data == nil {
			return mrb.Raise(mrb.ClassGet("IOError"), "closed stream")
		}

		f, ok := data.(*os.File)
		if !ok || f == nil {
			return mrb.Raise(mrb.ClassGet("IOError"), "uninitialized stream")
		}
		if err := gemIO.WbufFlush(mrb, self); err != nil { // File#size sees it
			return mrb.RaiseError(err)
		}

		stat, err := f.Stat()
		if err != nil {
			// predicates answer false (or nil) for any failed stat, as
			// MRI's do: ENOENT, ENOTDIR, ENAMETOOLONG, ELOOP, EACCES, ...
			var pathErr *os.PathError
			if strings.HasSuffix(name, "?") && (errors.As(err, &pathErr) || os.IsNotExist(err) || errors.Is(err, syscall.ENOENT)) {
				if name == "size?" || name == "world_readable?" || name == "world_writable?" {
					return rt.Nil
				}
				return rt.False
			}
			return mrb.SysFail(err)
		}
		if name == "exist?" || name == "exists?" {
			return rt.True
		}

		ret, err := rt.FuncallWithBlock(mrb, mrb.DataValue(stat), mrb.SymName(mrb.GetMID()))
		if err != nil {
			return mrb.RaiseError(err)
		}

		return ret
	}, args)
}

// fileUnlink is File.unlink(*names, recursive: false).
func fileUnlink(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	kw := mrb.KeywordArgs()
	names := gemIO.WithoutKw(mrb.GetArgs(), kw).Slice()
	recursive := false
	if !kw.IsNil() {
		key := mrb.SymbolValue(mrb.Intern("recursive"))
		for _, k := range rt.RArraySlice(mrb.HashKeys(kw.Value()).Value()) {
			if k != key {
				return mrb.Raise(mrb.EArgumentError(), "unknown keyword: "+mrb.String(mrb.Call(k, "inspect")))
			}
			v := mrb.HashGet(kw.Value(), key)
			if v != mrb.TrueValue() && v != mrb.FalseValue() {
				return mrb.Raise(mrb.EArgumentError(), "expected true or false as recursive: "+mrb.String(mrb.Call(v, "inspect")))
			}
			recursive = v == mrb.TrueValue()
		}
	}
	for _, item := range names {
		p, err := pathString(mrb, item)
		if err != nil {
			return raisePathError(mrb, err)
		}
		path := resolveOrbPath(mrb, p)
		if recursive {
			// RemoveAll says nothing of a path that is not there; it removes
			// a link, not what it points to
			if _, err = os.Lstat(path); err == nil {
				err = os.RemoveAll(path)
			}
		} else {
			err = sysUnlink(path)
		}
		if err != nil {
			return sysFailIn(mrb, err, "apply2files", p)
		}
	}
	return rt.Integer(len(names))
}

func fileRename(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) != 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 2)", len(args))
	}
	from, err := pathString(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	to, err := pathString(mrb, args[1])
	if err != nil {
		return raisePathError(mrb, err)
	}
	if err := os.Rename(resolveOrbPath(mrb, from), resolveOrbPath(mrb, to)); err != nil {
		return sysFailIn(mrb, err, "rb_file_s_rename", "("+from+", "+to+")")
	}
	return rt.Integer(0)
}

func fileSymlink(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) != 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 2)", len(args))
	}
	target, err := pathString(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	link, err := pathString(mrb, args[1])
	if err != nil {
		return raisePathError(mrb, err)
	}
	if err := os.Symlink(resolveOrbPath(mrb, target), resolveOrbPath(mrb, link)); err != nil {
		return mrb.SysFail(err)
	}
	return rt.Integer(0)
}

func fileLink(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) != 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 2)", len(args))
	}
	target, err := pathString(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	link, err := pathString(mrb, args[1])
	if err != nil {
		return raisePathError(mrb, err)
	}
	if err := os.Link(resolveOrbPath(mrb, target), resolveOrbPath(mrb, link)); err != nil {
		return mrb.SysFail(err)
	}
	return rt.Integer(0)
}

func parseMode(mrb *rt.MrbState, arg rt.Value) (int, error) {
	if arg.Type() == rt.MrbTTBigInt {
		if z, err := mrb.BigInt(arg); err == nil && z.IsUint64() {
			return int(z.Uint64()), nil
		}
		return 0, rt.ERangeError("bignum too big to convert into 'int'")
	}
	if arg.IsInt() {
		return int(arg.Int()), nil
	}
	if mrb.RespondTo(arg, mrb.Intern("to_int")) {
		v, err := rt.Funcall(mrb, arg, "to_int")
		if err != nil {
			return 0, err
		}
		if v.Type() == rt.MrbTTBigInt {
			if z, err := mrb.BigInt(v); err == nil && z.IsUint64() {
				return int(z.Uint64()), nil
			}
			return 0, rt.ERangeError("bignum too big to convert into 'int'")
		}
		if v.IsInt() {
			return int(v.Int()), nil
		}
	}
	return 0, rt.ETypeError("no implicit conversion of %s into Integer", mrb.ClassOf(arg).Name())
}

func parseID(mrb *rt.MrbState, arg rt.Value) (int, error) {
	if arg.IsNil() {
		return -1, nil
	}
	return parseMode(mrb, arg)
}

// permMode is chmod(2)'s mode in Go, which has its own bits for setuid, setgid
// and sticky.
func permMode(mode int) os.FileMode {
	m := os.FileMode(mode & 0777)
	if mode&04000 != 0 {
		m |= os.ModeSetuid
	}
	if mode&02000 != 0 {
		m |= os.ModeSetgid
	}
	if mode&01000 != 0 {
		m |= os.ModeSticky
	}
	return m
}

func fileChmod(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) < 1 {
		return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments (given 0, expected 1+)")
	}
	modeInt, err := parseMode(mrb, args[0])
	if err != nil {
		return mrb.RaiseError(err)
	}
	mode := permMode(modeInt)
	for _, pathArg := range args[1:] {
		p, err := pathString(mrb, pathArg)
		if err != nil {
			return raisePathError(mrb, err)
		}
		if err := os.Chmod(resolveOrbPath(mrb, p), mode); err != nil {
			return mrb.SysFail(err)
		}
	}
	return rt.Integer(len(args) - 1)
}

func fileChown(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) < 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 2+)", len(args))
	}
	uid, err := parseID(mrb, args[0])
	if err != nil {
		return mrb.RaiseError(err)
	}
	gid, err := parseID(mrb, args[1])
	if err != nil {
		return mrb.RaiseError(err)
	}

	for _, pathArg := range args[2:] {
		p, err := pathString(mrb, pathArg)
		if err != nil {
			return raisePathError(mrb, err)
		}
		if err := chownPath(resolveOrbPath(mrb, p), uid, gid); err != nil {
			return mrb.SysFail(err)
		}
	}
	return rt.Integer(len(args) - 2)
}

func fileLchown(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) < 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 2+)", len(args))
	}
	uid, err := parseID(mrb, args[0])
	if err != nil {
		return mrb.RaiseError(err)
	}
	gid, err := parseID(mrb, args[1])
	if err != nil {
		return mrb.RaiseError(err)
	}

	for _, pathArg := range args[2:] {
		p, err := pathString(mrb, pathArg)
		if err != nil {
			return raisePathError(mrb, err)
		}
		if err := lchownPath(resolveOrbPath(mrb, p), uid, gid); err != nil {
			return mrb.SysFail(err)
		}
	}
	return rt.Integer(len(args) - 2)
}

func fileReadlink(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) != 1 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1)", len(args))
	}
	name, err := pathString(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	ret, err := os.Readlink(resolveOrbPath(mrb, name))
	if err != nil {
		return mrb.SysFail(err)
	}
	val := mrb.StrNew(ret)
	return val // in the file system encoding, as MRI returns it
}

func fileIsSymlink(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) != 1 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1)", len(args))
	}
	name, err := pathString(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	stat, err := os.Lstat(resolveOrbPath(mrb, name))
	if err != nil {
		return rt.False
	}
	return rt.Bool(stat.Mode()&os.ModeSymlink != 0)
}

func isFileSep(c byte) bool {
	if runtime.GOOS == "windows" {
		return c == '/' || c == '\\'
	}
	return c == '/'
}

func joinTwoPaths(left, right string) string {
	lEnd := len(left)
	for lEnd > 0 && isFileSep(left[lEnd-1]) {
		lEnd--
	}
	sepLeft := left[lEnd:]
	leftStripped := left[:lEnd]

	rStart := 0
	for rStart < len(right) && isFileSep(right[rStart]) {
		rStart++
	}
	sepRight := right[:rStart]
	rightStripped := right[rStart:]

	var sep string
	if len(sepRight) > 0 {
		sep = sepRight
	} else if len(sepLeft) > 0 {
		sep = sepLeft
	} else {
		sep = "/"
	}

	return leftStripped + sep + rightStripped
}

func resolveOrbPath(mrb *rt.MrbState, p string) string {
	if mrb == nil {
		return p
	}
	if real, ok := mrb.OrbExternalPath(p); ok {
		return real
	}
	return p
}

func pathString(mrb *rt.MrbState, v rt.Value) (string, error) {
	if mrb.NilP(v) {
		return "", &typeError{msg: "no implicit conversion of nil into String"}
	}
	var s string
	var orig rt.Value = v
	if rt.MrbStringP(v) {
		s = v.String()
	} else {
		// rb_get_path: #to_path if v has it, then StringValue of that (#to_str)
		ret, found, err := rt.CheckFuncall(mrb, v, "to_path")
		if err != nil {
			return "", err
		}
		if !found {
			ret = v
		}
		if !rt.MrbStringP(ret) {
			if ret, found, err = rt.CheckFuncall(mrb, ret, "to_str"); err != nil {
				return "", err
			}
			if !found {
				return "", &typeError{msg: fmt.Sprintf("no implicit conversion of %s into String", mrb.ClassOf(v).Name())}
			}
			if !rt.MrbStringP(ret) {
				return "", &typeError{msg: "no implicit conversion into String"}
			}
		}
		orig = ret
		s = ret.String()
	}

	if mrb.RespondTo(orig, mrb.Intern("encoding")) {
		if enc, err := rt.Funcall(mrb, orig, "encoding"); err == nil && !mrb.NilP(enc) {
			if mrb.RespondTo(enc, mrb.Intern("ascii_compatible?")) {
				if compat, err := rt.Funcall(mrb, enc, "ascii_compatible?"); err == nil && !compat.Bool() {
					return "", &compatibilityError{msg: "ASCII incompatible encoding"}
				}
			}
		}
	}
	if strings.Contains(s, "\x00") {
		return "", &argumentError{msg: "path name contains null byte"}
	}
	if rt.MrbStringP(orig) {
		var fserr error
		s, fserr = rt.FSPath(mrb, orig)
		if fserr != nil {
			return "", fserr
		}
	}

	return s, nil
}

func preserveEncoding(mrb *rt.MrbState, src rt.Value, dst rt.Value) rt.Value {
	if rt.MrbStringP(src) && mrb.RespondTo(src, mrb.Intern("encoding")) {
		if enc, err := rt.Funcall(mrb, src, "encoding"); err == nil && !mrb.NilP(enc) {
			// on macOS a non-UTF-8 path was converted to UTF-8 (pathString);
			// the result goes back to the path's encoding, as MRI returns it
			if runtime.GOOS == "darwin" && !isASCII(src.String()) {
				if name, err := rt.Funcall(mrb, enc, "name"); err == nil && name.String() != "UTF-8" && name.String() != "ASCII-8BIT" {
					_, _ = rt.Funcall(mrb, dst, "force_encoding", mrb.StrNew("UTF-8"))
					if back, err := rt.Funcall(mrb, dst, "encode", enc); err == nil && rt.MrbStringP(back) {
						_, _ = rt.Funcall(mrb, dst, "replace", back) // in place: some callers keep dst
						_, _ = rt.Funcall(mrb, dst, "force_encoding", enc)
						return dst
					}
					rt.ClearExc(mrb)
				}
			}
			_, _ = rt.Funcall(mrb, dst, "force_encoding", enc)
		}
	}
	return dst
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func flattenFileJoin(mrb *rt.MrbState, args []rt.Value, seen map[int]bool) ([]string, error) {
	var elements []string

	for _, arg := range args {
		if mrb.ArrayP(arg) {
			id := mrb.ObjID(arg)
			if seen[id] {
				return nil, &argumentError{msg: "recursive array"}
			}
			seen[id] = true
			l := rt.RArrayLen(arg)
			if l == 0 {
				delete(seen, id)
				elements = append(elements, "")
				continue
			}
			sub := make([]rt.Value, l)
			for i := 0; i < l; i++ {
				sub[i] = mrb.AryRef(arg, i)
			}
			res, err := flattenFileJoin(mrb, sub, seen)
			delete(seen, id)
			if err != nil {
				return nil, err
			}
			elements = append(elements, res...)
		} else {
			s, err := pathString(mrb, arg)
			if err != nil {
				if e, ok := err.(*argumentError); ok && e.msg == "path name contains null byte" {
					e.msg = "string contains null byte"
				}
				return nil, err
			}
			elements = append(elements, s)
		}
	}
	return elements, nil
}

func fileJoin(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	seen := make(map[int]bool)
	elements, err := flattenFileJoin(mrb, args, seen)
	if err != nil {
		if _, ok := err.(*typeError); ok {
			return mrb.Raise(mrb.ETypeError(), err.Error())
		}
		if _, ok := err.(*argumentError); ok {
			return mrb.Raise(mrb.EArgumentError(), err.Error())
		}
		return mrb.Raise(mrb.EStandardErrorClass(), err.Error())
	}
	if len(elements) == 0 {
		return mrb.StrNew("")
	}
	res := elements[0]
	for _, elem := range elements[1:] {
		res = joinTwoPaths(res, elem)
	}
	ret := mrb.StrNew(res)
	symEncoding := mrb.Intern("encoding")
	for _, arg := range args {
		if rt.MrbStringP(arg) && mrb.RespondTo(arg, symEncoding) {
			if enc, err := rt.Funcall(mrb, arg, "encoding"); err == nil && !mrb.NilP(enc) {
				_, _ = rt.Funcall(mrb, ret, "force_encoding", enc)
				break
			}
		}
	}
	return ret
}

// fileExpandPath: on Windows the result is C:/dir/name, as MRI's; filepath.ToSlash
// on the results here is the identity on Unix
func fileExpandPath(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) < 1 || len(args) > 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1..2)", len(args))
	}

	if modEnc := mrb.EncodingClass().Value(); !modEnc.IsNil() {
		if mrb.RespondTo(modEnc, mrb.Intern("default_external")) {
			if defExt, err := rt.Funcall(mrb, modEnc, "default_external"); err == nil && !mrb.NilP(defExt) {
				if compat, err := rt.Funcall(mrb, defExt, "ascii_compatible?"); err == nil && !compat.Bool() {
					compatClass := mrb.ClassGetUnder(mrb.ClassPtr(modEnc), "CompatibilityError")
					return mrb.Raise(compatClass, "ASCII incompatible encoding: "+mrb.String(defExt))
				}
			}
		}
	}
	name, err := pathString(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	var dir string
	if len(args) == 2 && !args[1].IsNil() {
		dir, err = pathString(mrb, args[1])
		if err != nil {
			return raisePathError(mrb, err)
		}
	}

	leadingSlashes := 0
	for leadingSlashes < len(name) && name[leadingSlashes] == '/' {
		leadingSlashes++
	}

	expandTilde := func(p string) (string, error) {
		if !strings.HasPrefix(p, "~") {
			return p, nil
		}
		var home string
		envHome, hasHome := os.LookupEnv("HOME")
		if hasHome {
			if envHome == "" {
				return "", &argumentError{msg: "HOME is empty"}
			}
			if !filepath.IsAbs(envHome) {
				return "", &argumentError{msg: "non-absolute home"}
			}
			home = envHome
		} else {
			u, err := user.Current()
			if err != nil || u == nil || u.HomeDir == "" {
				return "", &argumentError{msg: "user home not found"}
			}
			home = u.HomeDir
		}
		if p == "~" {
			return home, nil
		}
		if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "~\\") {
			return filepath.Join(home, p[2:]), nil
		}
		slashIdx := strings.IndexAny(p, "/\\")
		var targetUser string
		var rest string
		if slashIdx == -1 {
			targetUser = p[1:]
		} else {
			targetUser = p[1:slashIdx]
			rest = p[slashIdx+1:]
		}
		u, err := user.Lookup(targetUser)
		if err != nil || u == nil {
			return "", &argumentError{msg: fmt.Sprintf("user %s doesn't exist", targetUser)}
		}
		if rest == "" {
			return u.HomeDir, nil
		}
		return filepath.Join(u.HomeDir, rest), nil
	}

	var pth string
	if strings.HasPrefix(name, "~") {
		exp, err := expandTilde(name)
		if err != nil {
			return raisePathError(mrb, err)
		}
		pth = exp
	} else {
		isAbs := false
		if runtime.GOOS == "windows" {
			isAbs = filepath.IsAbs(name)
		} else {
			isAbs = strings.HasPrefix(name, "/")
		}

		if isAbs {
			pth = name
		} else {
			baseDir := dir
			if baseDir == "" {
				cwd, err := os.Getwd()
				if err != nil {
					return mrb.SysFail(err)
				}
				baseDir = cwd
			} else {
				if strings.HasPrefix(baseDir, "~") {
					exp, err := expandTilde(baseDir)
					if err != nil {
						return raisePathError(mrb, err)
					}
					baseDir = exp
				}
				if !filepath.IsAbs(baseDir) {
					cwd, err := os.Getwd()
					if err != nil {
						return mrb.SysFail(err)
					}
					baseDir = joinDir(cwd, baseDir)
				}
			}
			pth = joinDir(baseDir, name)
		}
	}

	pth = filepath.Clean(pth)
	if leadingSlashes > 1 && strings.HasPrefix(pth, "/") {
		pth = strings.Repeat("/", leadingSlashes) + strings.TrimPrefix(pth, "/")
	}
	ret := mrb.StrNew(filepath.ToSlash(pth))
	return preserveEncoding(mrb, args[0], ret)
}

func rubyExtname(path string) string {
	lastSep := -1
	for i := len(path) - 1; i >= 0; i-- {
		if isFileSep(path[i]) {
			lastSep = i
			break
		}
	}
	base := path[lastSep+1:]
	if len(base) == 0 {
		return ""
	}

	allDots := true
	for i := 0; i < len(base); i++ {
		if base[i] != '.' {
			allDots = false
			break
		}
	}
	if allDots {
		return ""
	}

	lastDot := strings.LastIndexByte(base, '.')
	if lastDot <= 0 {
		return ""
	}
	if runtime.GOOS == "windows" && lastDot == len(base)-1 {
		// Windows drops a name's trailing dot: "foo." has no extension (MRI)
		return ""
	}
	return base[lastDot:]
}

// joinDir is dir/name for a name relative to dir. On Windows a name rooted
// without a drive (/usr/bin) is on dir's drive, as MRI resolves it; on Unix
// such a name is absolute and never joined.
func joinDir(dir, name string) string {
	if runtime.GOOS == "windows" && name != "" && os.IsPathSeparator(name[0]) {
		return filepath.Join(filepath.VolumeName(dir), name)
	}
	return filepath.Join(dir, name)
}

func raisePathError(mrb *rt.MrbState, err error) rt.MrbValue {
	if _, ok := err.(*compatibilityError); ok {
		compatClass := mrb.ClassGetUnder(mrb.ClassPtr(mrb.EncodingClass().Value()), "CompatibilityError")
		return mrb.Raise(compatClass, err.Error())
	}
	if _, ok := err.(*typeError); ok {
		return mrb.Raise(mrb.ETypeError(), err.Error())
	}
	if _, ok := err.(*argumentError); ok {
		return mrb.Raise(mrb.EArgumentError(), err.Error())
	}
	return mrb.SysFail(err)
}

func fileExtname(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) != 1 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1)", len(args))
	}
	name, err := pathString(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	res := rubyExtname(name)
	ret := mrb.StrNew(res)
	return preserveEncoding(mrb, args[0], ret)
}

func filePath(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) != 1 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1)", len(args))
	}
	name, err := pathString(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	ret := mrb.StrNew(name)
	return preserveEncoding(mrb, args[0], ret)
}

func getStat(mrb *rt.MrbState, f rt.Value) (os.FileInfo, error) {
	if mrb.RespondTo(f, mrb.Intern("to_io")) {
		if v, err := rt.Funcall(mrb, f, "to_io"); err == nil && !mrb.NilP(v) {
			f = v
		}
	}
	if f.Type() == rt.MrbTTCData {
		if s, ok := mrb.Data(f).(os.FileInfo); ok {
			return s, nil
		}
		if file, ok := mrb.Data(f).(*os.File); ok {
			// File#size and the like see what was written (MRI flushes)
			if err := gemIO.WbufFlush(mrb, f); err != nil {
				return nil, err
			}
			return fileStatOf(file)
		}
	}
	// as in MRI: an IO (to_io) or a path (to_path / String), never obj.stat
	s, err := pathString(mrb, f)
	if err != nil {
		return nil, err
	}
	s = resolveOrbPath(mrb, s)
	if rt.IsOrbVirtualPath(s) {
		return mrb.OrbStat(s)
	}
	fi, err := os.Stat(s)
	return withBirth(fi, err, s, false)
}

func fileIdentical(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) != 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 2)", len(args))
	}
	f1, f2 := args[0], args[1]

	stat1, err1 := getStat(mrb, f1)
	if err1 != nil {
		if _, ok := err1.(*typeError); ok {
			return raisePathError(mrb, err1)
		}
		if _, ok := err1.(*compatibilityError); ok {
			return raisePathError(mrb, err1)
		}
		if _, ok := err1.(*argumentError); ok {
			return raisePathError(mrb, err1)
		}
		return rt.False
	}
	stat2, err2 := getStat(mrb, f2)
	if err2 != nil {
		if _, ok := err2.(*typeError); ok {
			return raisePathError(mrb, err2)
		}
		if _, ok := err2.(*compatibilityError); ok {
			return raisePathError(mrb, err2)
		}
		if _, ok := err2.(*argumentError); ok {
			return raisePathError(mrb, err2)
		}
		return rt.False
	}

	return rt.Bool(os.SameFile(bareInfo(stat1), bareInfo(stat2)))
}

func singleDirname(path string) string {
	if len(path) == 0 {
		return "."
	}
	if runtime.GOOS == "windows" {
		// a UNC path's extra leading separators go (\\\foo is \\foo)
		if i := len(path) - len(strings.TrimLeft(path, "/\\")); i > 2 && i < len(path) {
			path = path[i-2:]
		}
		if d, ok := winUNCDirname(path); ok {
			return d
		}
		if len(path) >= 2 && path[1] == ':' && isASCIILetter(path[0]) {
			// a drive: its root stays (C:/ of C:/foo and of C:/), and a
			// drive-relative path keeps the drive (C:. of C:foo)
			drive, rest := path[:2], path[2:]
			if rest == "" {
				return drive + "."
			}
			if strings.TrimLeft(rest, "/\\") == "" {
				return drive + rest[:1]
			}
			d := singleDirname(rest)
			if d == "." && !isFileSep(rest[0]) {
				return drive + "."
			}
			if d == "/" {
				d = rest[:1] // the root keeps its separator (C:\ of C:\foo)
			}
			return drive + d
		}
	}
	pEnd := len(path)
	for pEnd > 0 && isFileSep(path[pEnd-1]) {
		pEnd--
	}
	if pEnd == 0 {
		return "/"
	}

	stripped := path[:pEnd]
	lastSlash := -1
	for i := len(stripped) - 1; i >= 0; i-- {
		if isFileSep(stripped[i]) {
			lastSlash = i
			break
		}
	}
	if lastSlash < 0 {
		return "."
	}

	for lastSlash > 0 && isFileSep(stripped[lastSlash-1]) {
		lastSlash--
	}
	if lastSlash == 0 {
		return "/"
	}
	res := stripped[:lastSlash]
	if runtime.GOOS != "windows" {
		leadSlashes := 0
		for leadSlashes < len(res) && isFileSep(res[leadSlashes]) {
			leadSlashes++
		}
		if leadSlashes > 1 {
			res = "/" + res[leadSlashes:]
		}
	}
	return res
}

func fileDirname(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) == 0 || len(args) > 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1..2)", len(args))
	}
	name, err := pathString(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	level := 1
	if len(args) == 2 {
		lArg := args[1]
		if lArg.IsInt() {
			level = int(lArg.Int())
		} else if mrb.RespondTo(lArg, mrb.Intern("to_int")) {
			v, err := rt.Funcall(mrb, lArg, "to_int")
			if err != nil {
				return mrb.RaiseError(err)
			}
			level = int(v.Int())
		} else {
			return mrb.Raisef(mrb.ETypeError(), "no implicit conversion of %s into Integer", mrb.ClassOf(lArg).Name())
		}
		if level < 0 {
			return mrb.Raisef(mrb.EArgumentError(), "negative level: %d", level)
		}
	}
	res, masked := dbcsMask(mrb, args[0], name)
	for l := 0; l < level; l++ {
		res = singleDirname(res)
	}
	ret := mrb.StrNew(dbcsUnmask(res, masked))
	return preserveEncoding(mrb, args[0], ret)
}

func fileSplit(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) != 1 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1)", len(args))
	}
	name, err := pathString(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	name, masked := dbcsMask(mrb, args[0], name)
	dir := dbcsUnmask(singleDirname(name), masked)
	base := dbcsUnmask(rubyBasename(name, ""), masked)
	retDir := preserveEncoding(mrb, args[0], mrb.StrNew(dir))
	retBase := preserveEncoding(mrb, args[0], mrb.StrNew(base))
	return mrb.AryNewFromValues(retDir, retBase)
}

func parseTruncateSize(mrb *rt.MrbState, arg rt.Value) (int64, error) {
	if mrb.ClassOf(arg).Name() == "Bignum" {
		return 0, rt.ERangeError("bignum too big to convert into 'int'")
	}
	if arg.IsInt() {
		return int64(int(arg.Int())), nil
	}
	if mrb.RespondTo(arg, mrb.Intern("to_int")) {
		v, err := rt.Funcall(mrb, arg, "to_int")
		if err != nil {
			return 0, err
		}
		if mrb.ClassOf(v).Name() == "Bignum" {
			return 0, rt.ERangeError("bignum too big to convert into 'int'")
		}
		if v.IsInt() {
			return int64(int(v.Int())), nil
		}
	}
	return 0, rt.ETypeError("no implicit conversion of %s into Integer", mrb.ClassOf(arg).Name())
}

func fileTruncate(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) != 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 2)", len(args))
	}
	name, err := pathString(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	size, err := parseTruncateSize(mrb, args[1])
	if err != nil {
		return mrb.RaiseError(err)
	}
	if size < 0 {
		return mrb.SysFail(syscall.EINVAL)
	}
	if err := os.Truncate(resolveOrbPath(mrb, name), size); err != nil {
		return mrb.SysFail(err)
	}
	return rt.Integer(0)
}

func fileStat(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	arg := mrb.GetArgsFirst()
	stat, err := getStat(mrb, arg)
	if err != nil {
		if _, ok := err.(*typeError); ok {
			return raisePathError(mrb, err)
		}
		if _, ok := err.(*compatibilityError); ok {
			return raisePathError(mrb, err)
		}
		if _, ok := err.(*argumentError); ok {
			return raisePathError(mrb, err)
		}
		return mrb.SysFail(err)
	}
	return mrb.DataValue(stat)
}

func fileLStat(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	arg := mrb.GetArgsFirst()
	if arg.Type() == rt.MrbTTCData {
		if file, ok := mrb.Data(arg).(*os.File); ok {
			stat, err := fileStatOf(file)
			if err != nil {
				return mrb.SysFail(err)
			}
			return mrb.DataValue(stat)
		}
	}
	name, err := pathString(mrb, arg)
	if err != nil {
		return raisePathError(mrb, err)
	}
	name = resolveOrbPath(mrb, name)
	var stat os.FileInfo
	name = resolveOrbPath(mrb, name)
	if rt.IsOrbVirtualPath(name) {
		stat, err = mrb.OrbStat(name)
	} else {
		stat, err = os.Lstat(name)
		stat, err = withBirth(stat, err, name, true)
	}
	if err != nil {
		return mrb.SysFail(err)
	}
	return mrb.DataValue(stat)
}

func fileFtype(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	rawArgs := mrb.GetArgs().Slice()
	if len(rawArgs) != 1 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1)", len(rawArgs))
	}
	arg := rawArgs[0]
	var stat os.FileInfo
	var err error
	if arg.Type() == rt.MrbTTCData {
		if file, ok := mrb.Data(arg).(*os.File); ok {
			stat, err = file.Stat()
		}
	}
	if stat == nil {
		name, pErr := pathString(mrb, arg)
		if pErr != nil {
			return raisePathError(mrb, pErr)
		}
		name = resolveOrbPath(mrb, name)
		name = resolveOrbPath(mrb, name)
		if rt.IsOrbVirtualPath(name) {
			stat, err = mrb.OrbStat(name)
		} else {
			stat, err = os.Lstat(name)
		}
	}
	if err != nil {
		return mrb.SysFail(err)
	}

	mode := stat.Mode()
	if mode&os.ModeSymlink != 0 {
		return mrb.StrNew("link")
	}
	if stat.IsDir() {
		return mrb.StrNew("directory")
	}
	if mode&os.ModeCharDevice != 0 {
		return mrb.StrNew("characterSpecial")
	}
	if mode&os.ModeSocket != 0 {
		return mrb.StrNew("socket")
	}
	if mode&os.ModeDevice != 0 {
		return mrb.StrNew("blockSpecial")
	}
	if mode&os.ModeNamedPipe != 0 {
		return mrb.StrNew("fifo")
	}
	if stat.Mode().IsRegular() {
		return mrb.StrNew("file")
	}
	return mrb.StrNew("unknown")
}

func fileFLStat(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if file, ok := mrb.Data(self).(*os.File); ok {
		stat, err := fileStatOf(file)
		if err != nil {
			return mrb.SysFail(err)
		}
		return mrb.DataValue(stat)
	}
	return mrb.Raise(mrb.ClassGet("IOError"), "uninitialized stream")
}

func fileMatch(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	a := mrb.GetArgs()
	p, n := a.Item(0), a.Item(1)
	name := n.String()
	pattern := p.String()
	flags := int(a.Item(2).Int())

	if flags&fnmCasefold != 0 {
		name = strings.ToLower(name)
		pattern = strings.ToLower(pattern)
	}

	if (flags&fnmNoescape != 0) && (runtime.GOOS != "windows") {
		pattern = strings.ReplaceAll(pattern, "\\", "\\\\")
	}

	ok, err := filepath.Match(pattern, name)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return rt.Bool(ok)
}

func isASCIILetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// winUNCDirname: dirname of a path with a Windows UNC root (//host or
// //host/share, the root itself), or of separators only ("//"), as MRI's
// DOSISH dirname
func winUNCDirname(path string) (string, bool) {
	n := len(path)
	if n < 2 || !isFileSep(path[0]) || !isFileSep(path[1]) {
		return "", false
	}
	i := 2
	for i < n && isFileSep(path[i]) {
		i++
	}
	if i == n {
		return path[:2], true
	}
	if i > 2 {
		return "", false // ///x: no UNC name
	}
	hostEnd := i
	for hostEnd < n && !isFileSep(path[hostEnd]) {
		hostEnd++
	}
	j := hostEnd
	for j < n && isFileSep(path[j]) {
		j++
	}
	if j == n {
		return path[:hostEnd], true // //host, //host/
	}
	shareEnd := j
	for shareEnd < n && !isFileSep(path[shareEnd]) {
		shareEnd++
	}
	k := shareEnd
	for k < n && isFileSep(path[k]) {
		k++
	}
	if k == n {
		return path[:shareEnd], true // //host/share is a root too
	}
	return "", false
}

func rubyBasename(path, suffix string) string {
	if len(path) == 0 {
		return ""
	}
	if runtime.GOOS == "windows" && len(path) >= 3 && path[1] == ':' && isFileSep(path[2]) &&
		strings.TrimLeft(path[2:], "/\\") == "" {
		return path[2:3] // a drive's root: C:\ is "\", C:/ is "/"
	}
	pEnd := len(path)
	for pEnd > 0 && isFileSep(path[pEnd-1]) {
		pEnd--
	}
	if pEnd == 0 {
		return "/"
	}

	stripped := path[:pEnd]
	lastSlash := -1
	for i := len(stripped) - 1; i >= 0; i-- {
		if isFileSep(stripped[i]) {
			lastSlash = i
			break
		}
	}
	base := stripped
	if lastSlash >= 0 {
		base = stripped[lastSlash+1:]
	}

	if suffix == ".*" {
		dot := strings.LastIndexByte(base, '.')
		if dot > 0 {
			allDots := true
			for i := 0; i < len(base); i++ {
				if base[i] != '.' {
					allDots = false
					break
				}
			}
			if !allDots {
				base = base[:dot]
			}
		}
	} else if len(suffix) > 0 && strings.HasSuffix(base, suffix) {
		base = base[:len(base)-len(suffix)]
	}

	return base
}

func fileBasename(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) == 0 || len(args) > 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1..2)", len(args))
	}
	name, err := pathString(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	suffix := ""
	if len(args) == 2 {
		s, err := pathString(mrb, args[1])
		if err != nil {
			return raisePathError(mrb, err)
		}
		suffix = s
	}
	name, masked := dbcsMask(mrb, args[0], name)
	res := dbcsUnmask(rubyBasename(name, suffix), masked)
	ret := mrb.StrNew(res)
	return preserveEncoding(mrb, args[0], ret)
}

func fileRealpath(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	rawArgs := mrb.GetArgs().Slice()
	if len(rawArgs) < 1 || len(rawArgs) > 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1..2)", len(rawArgs))
	}
	pth, err := pathString(mrb, rawArgs[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	if pth == "/" {
		ret := mrb.StrNew("/")
		return preserveEncoding(mrb, rawArgs[0], ret)
	}
	if !filepath.IsAbs(pth) {
		var dir string
		if len(rawArgs) == 2 && !rawArgs[1].IsNil() {
			dir, err = pathString(mrb, rawArgs[1])
			if err != nil {
				return raisePathError(mrb, err)
			}
		}
		if dir == "" {
			dir, _ = os.Getwd()
		} else if !filepath.IsAbs(dir) {
			pwd, _ := os.Getwd()
			dir = joinDir(pwd, dir)
		}
		pth = joinDir(dir, pth)
	}
	pth = resolveOrbPath(mrb, pth)
	if rt.IsOrbVirtualPath(pth) {
		cleaned := filepath.ToSlash(filepath.Clean(pth))
		if _, err := mrb.OrbStat(cleaned); err != nil {
			return mrb.SysFail(err)
		}
		ret := mrb.StrNew(cleaned)
		return preserveEncoding(mrb, rawArgs[0], ret)
	}
	realPth, err := realpath.EvalSymlinks(pth)
	if err != nil {
		return mrb.SysFail(err)
	}
	absPth, err := filepath.Abs(realPth)
	if err != nil {
		return mrb.SysFail(err)
	}
	ret := mrb.StrNew(filepath.ToSlash(absPth))
	return preserveEncoding(mrb, rawArgs[0], ret)
}

func resolveRealdirpath(pth string) (string, error) {
	curr := pth
	visited := make(map[string]bool)
	for i := 0; i < 64; i++ {
		fi, err := os.Lstat(curr)
		if err != nil {
			// curr does not exist
			break
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			// Exists and is not a symlink!
			realPth, err := realpath.EvalSymlinks(curr)
			if err != nil {
				return "", err
			}
			return filepath.Abs(realPth)
		}
		// It is a symlink
		if visited[curr] {
			return "", syscall.ELOOP
		}
		visited[curr] = true
		linkTarget, err := os.Readlink(curr)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(linkTarget) {
			curr = filepath.Join(filepath.Dir(curr), linkTarget)
		} else {
			curr = linkTarget
		}
	}
	if visited[curr] {
		return "", syscall.ELOOP
	}
	// curr does not exist. Its directory must exist, and base is appended.
	dirPart := filepath.Dir(curr)
	basePart := filepath.Base(curr)
	realDir, err := realpath.EvalSymlinks(dirPart)
	if err != nil {
		return "", err
	}
	absDir, err := filepath.Abs(realDir)
	if err != nil {
		return "", err
	}
	return filepath.Join(absDir, basePart), nil
}

func fileRealdirpath(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	rawArgs := mrb.GetArgs().Slice()
	if len(rawArgs) < 1 || len(rawArgs) > 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1..2)", len(rawArgs))
	}
	pth, err := pathString(mrb, rawArgs[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	if pth == "/" {
		ret := mrb.StrNew("/")
		return preserveEncoding(mrb, rawArgs[0], ret)
	}
	var dir string
	if len(rawArgs) == 2 && !rawArgs[1].IsNil() {
		dir, err = pathString(mrb, rawArgs[1])
		if err != nil {
			return raisePathError(mrb, err)
		}
	}
	if !filepath.IsAbs(pth) {
		if dir == "" {
			dir, _ = os.Getwd()
		} else if !filepath.IsAbs(dir) {
			pwd, _ := os.Getwd()
			dir = joinDir(pwd, dir)
		}
		pth = joinDir(dir, pth)
	}
	pth = resolveOrbPath(mrb, pth)
	if rt.IsOrbVirtualPath(pth) {
		cleaned := filepath.ToSlash(filepath.Clean(pth))
		if _, err := mrb.OrbStat(cleaned); err != nil {
			parent := filepath.ToSlash(filepath.Dir(cleaned))
			if _, perr := mrb.OrbStat(parent); perr != nil {
				return mrb.SysFail(perr)
			}
		}
		ret := mrb.StrNew(cleaned)
		return preserveEncoding(mrb, rawArgs[0], ret)
	}
	realPth, err := resolveRealdirpath(pth)
	if err != nil {
		return mrb.SysFail(err)
	}
	ret := mrb.StrNew(filepath.ToSlash(realPth))

	// Check encoding
	if rt.MrbStringP(rawArgs[0]) {
		src := rawArgs[0]
		encVal, _ := rt.Funcall(mrb, src, "encoding")
		encName := ""
		if !mrb.NilP(encVal) {
			if s, err := rt.Funcall(mrb, encVal, "to_s"); err == nil && rt.MrbStringP(s) {
				encName = s.String()
			}
		}
		hasNonAscii := false
		for i := 0; i < len(realPth); i++ {
			if realPth[i] >= 0x80 {
				hasNonAscii = true
				break
			}
		}
		if hasNonAscii && (strings.Contains(encName, "ISO") || strings.Contains(encName, "ASCII")) {
			if len(rawArgs) == 2 && !rawArgs[1].IsNil() {
				preserveEncoding(mrb, rawArgs[1], ret)
			}
		} else {
			preserveEncoding(mrb, src, ret)
		}
	}
	return ret
}

func fileExist(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	rawArgs := mrb.GetArgs().Slice()
	if len(rawArgs) != 1 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1)", len(rawArgs))
	}
	_, err := getStat(mrb, rawArgs[0])
	if err != nil {
		if _, ok := err.(*typeError); ok {
			return raisePathError(mrb, err)
		}
		if _, ok := err.(*compatibilityError); ok {
			return raisePathError(mrb, err)
		}
		if _, ok := err.(*argumentError); ok {
			return raisePathError(mrb, err)
		}
		return rt.False
	}
	return rt.True
}

func fileAbsolutePath(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) < 1 || len(args) > 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1..2)", len(args))
	}
	name, err := pathString(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}

	var dir string
	if len(args) == 2 && !args[1].IsNil() {
		dir, err = pathString(mrb, args[1])
		if err != nil {
			return raisePathError(mrb, err)
		}
	}

	var isAbs bool
	if runtime.GOOS == "windows" {
		isAbs = filepath.IsAbs(name)
	} else {
		isAbs = strings.HasPrefix(name, "/")
	}

	var pth string
	if isAbs {
		pth = filepath.Clean(name)
	} else {
		baseDir := dir
		if baseDir == "" {
			cwd, err := os.Getwd()
			if err != nil {
				return mrb.SysFail(err)
			}
			baseDir = cwd
		} else if !filepath.IsAbs(baseDir) {
			cwd, err := os.Getwd()
			if err != nil {
				return mrb.SysFail(err)
			}
			baseDir = joinDir(cwd, baseDir)
		}
		pth = filepath.Clean(joinDir(baseDir, name))
	}

	ret := mrb.StrNew(filepath.ToSlash(pth))
	return preserveEncoding(mrb, args[0], ret)
}

func fileIsAbsolutePath(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) != 1 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1)", len(args))
	}
	name, err := pathString(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	if runtime.GOOS == "windows" {
		return rt.Bool(filepath.IsAbs(name))
	}
	return rt.Bool(strings.HasPrefix(name, "/"))
}

func fileFTruncate(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if res, err := rt.Funcall(mrb, self, "closed?"); err == nil && res.Bool() {
		return mrb.Raise(mrb.ClassGet("IOError"), "closed stream")
	}
	data := mrb.Data(self)
	if data == nil {
		return mrb.Raise(mrb.ClassGet("IOError"), "closed stream")
	}
	f, ok := data.(*os.File)
	if !ok || f == nil {
		return mrb.Raise(mrb.ClassGet("IOError"), "uninitialized stream")
	}
	args := mrb.GetArgs().Slice()
	if len(args) != 1 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1)", len(args))
	}
	if err := gemIO.WbufFlush(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	size, err := parseTruncateSize(mrb, args[0])
	if err != nil {
		return mrb.RaiseError(err)
	}
	if size < 0 {
		return mrb.SysFail(syscall.EINVAL)
	}

	if err := f.Truncate(size); err != nil {
		if errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.EBADF) || notOpenedErr(err) {
			return mrb.Raise(mrb.ClassGet("IOError"), "not opened for writing")
		}
		return mrb.SysFail(err)
	}
	return rt.Integer(0)
}

func fileFChmod(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	f := mrb.Data(self).(*os.File)
	args := mrb.GetArgs().Slice()
	if len(args) != 1 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1)", len(args))
	}
	modeInt, err := parseMode(mrb, args[0])
	if err != nil {
		return mrb.RaiseError(err)
	}

	if err := f.Chmod(permMode(modeInt)); err != nil {
		return mrb.SysFail(err)
	}
	return rt.Integer(0)
}

func fileFChown(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	f := mrb.Data(self).(*os.File)
	args := mrb.GetArgs().Slice()
	if len(args) < 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 2)", len(args))
	}
	uid, err := parseID(mrb, args[0])
	if err != nil {
		return mrb.RaiseError(err)
	}
	gid, err := parseID(mrb, args[1])
	if err != nil {
		return mrb.RaiseError(err)
	}

	if err := chownFile(f, uid, gid); err != nil {
		return mrb.SysFail(err)
	}

	return rt.Integer(0)
}

func fileToPath(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	data := mrb.Data(self)
	if data == nil {
		return mrb.Raise(mrb.ClassGet("IOError"), "closed stream")
	}
	f, ok := data.(*os.File)
	if !ok || f == nil {
		return mrb.Raise(mrb.ClassGet("IOError"), "uninitialized stream")
	}
	if rt.Pure {
		// the path of a reopened IO, whose *os.File keeps its first name
		if p := mrb.GetIV(self, "@__oruby_path"); p.IsString() {
			return preserveEncoding(mrb, p, mrb.StrNew(p.String()))
		}
	}
	ivPath := mrb.GetIV(self, "@path")
	if !mrb.NilP(ivPath) && ivPath.IsString() && rt.IsOrbVirtualPath(ivPath.String()) {
		return ivPath
	}
	ret := mrb.StrNew(f.Name())
	if !mrb.NilP(ivPath) {
		return preserveEncoding(mrb, ivPath, ret)
	}
	return ret
}

func openFile(mrb *rt.MrbState, args rt.RArgs) (*os.File, error) {
	if args.Len() == 0 {
		return nil, &argumentError{msg: "wrong number of arguments (given 0, expected 1..3)"}
	}
	if args.Len() > 3 {
		return nil, &argumentError{msg: fmt.Sprintf("wrong number of arguments (given %d, expected 1..3)", args.Len())}
	}
	first := args.Item(0)
	if first.IsInt() || (!first.IsNil() && mrb.RespondTo(first, mrb.Intern("to_int"))) {
		fd := int(first.Int())
		if !first.IsInt() {
			v, err := rt.Funcall(mrb, first, "to_int")
			if err != nil {
				return nil, err
			}
			fd = int(v.Int())
		}
		if fd < 0 {
			return nil, syscall.EBADF
		}
		fd = fdHandle(fd) // Windows: 0, 1, 2 are the standard handles
		if err := fdStat(fd); err != nil {
			return nil, err
		}
		if args.Len() > 1 && (args.Item(1).IsString() || args.Item(1).IsInteger()) {
			flags, err := modeToFlags(mrb, args.Item(1))
			if err != nil {
				return nil, err
			}
			if err := checkFdMode(fd, flags); err != nil {
				return nil, err
			}
		}
		f := os.NewFile(uintptr(fd), fmt.Sprintf("fd:%d", fd))
		return keepFD(f), nil
	}
	name, err := pathString(mrb, first)
	if err != nil {
		return nil, err
	}
	flags := 0
	optFlags := 0
	perm := 0666

	var optHash rt.Value
	kw := mrb.KeywordArgs()
	if !kw.IsNil() && mrb.HashSize(kw.Value()) > 0 {
		optHash = kw.Value()
	} else if args.Len() > 0 {
		last := args.Item(args.Len() - 1)
		if last.IsHash() {
			optHash = last
		} else if mrb.RespondTo(last, mrb.Intern("to_hash")) {
			h, err := rt.Funcall(mrb, last, "to_hash")
			if err == nil && h.IsHash() {
				optHash = h
			}
		}
	}

	if !optHash.IsNil() {
		optFlags, err = modeToFlags(mrb, optHash)
		if err != nil {
			return nil, err
		}
	}

	switch args.Len() {
	case 2:
		if args.Item(1).IsString() || args.Item(1).IsInteger() {
			flags, err = modeToFlags(mrb, args.Item(1))
			if err != nil {
				return nil, err
			}
		}
	case 3:
		flags, err = modeToFlags(mrb, args.Item(1))
		if err != nil {
			return nil, err
		}
		if args.Item(2).IsInteger() {
			perm = int(args.Item(2).Int())
		}
	}

	flags = flags | optFlags
	if flags == 0 {
		flags = os.O_RDONLY
	}
	// perm: as a keyword (File.open(path, "w", perm: 0o700))
	if !optHash.IsNil() {
		if p := mrb.HashFetch(optHash, mrb.SymbolValue(mrb.Intern("perm")), mrb.NilValue()); p.IsInteger() {
			perm = int(p.Int())
		}
	}

	var f *os.File
	if flags&(os.O_WRONLY|os.O_RDWR|os.O_APPEND|os.O_CREATE|os.O_TRUNC) == 0 {
		if v, ok := mrb.OrbRelativePath(name); ok {
			name = v // a bundle's __FILE__ (rt.OrbRelativePath)
		}
	}
	name = resolveOrbPath(mrb, name)
	if rt.IsOrbVirtualPath(name) {
		if flags&(os.O_WRONLY|os.O_RDWR|os.O_APPEND|os.O_CREATE|os.O_TRUNC) != 0 {
			return nil, &os.PathError{Op: "open", Path: name, Err: syscall.EROFS}
		}
		data, ok := mrb.OrbReadAsset(name)
		if !ok {
			return nil, &os.PathError{Op: "open", Path: name, Err: syscall.ENOENT}
		}
		tmp, err := os.CreateTemp("", "oruby-orb-*")
		if err != nil {
			return nil, err
		}
		_ = os.Remove(tmp.Name())
		if _, err := tmp.Write(data); err != nil {
			_ = tmp.Close()
			return nil, err
		}
		if _, err := tmp.Seek(0, 0); err != nil {
			_ = tmp.Close()
			return nil, err
		}
		return tmp, nil
	}
	mrb.Blocking(func() {
		f, err = osOpenFile(name, flags, os.FileMode(perm))
	})
	return f, err
}

// :mode Same as mode parameter
// :flags Specifies file open flags as integer. If mode parameter is given, this parameter will be bitwise-ORed.
// :external_encoding External encoding for the IO.
// :internal_encoding Internal encoding for the IO. “-” is a synonym for the default internal encoding.
//
//	If the value is nil no conversion occurs.
//
// :encoding Specifies external and internal encodings as “extern:intern”.
// :textmode If the value is truth value, same as “t” in argument mode.
// :binmode  If the value is truth value, same as “b” in argument mode.
// :autoclose If the value is false, the fd will be kept open after this IO instance gets finalized.
func fileOpen(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args, block := mrb.GetArgsWithBlock()
	raw := args.Slice()
	newArgs := make([]interface{}, len(raw))
	for i, v := range raw {
		newArgs[i] = v
	}
	kw := mrb.KeywordArgs()
	if !kw.IsNil() && mrb.HashSize(kw.Value()) > 0 {
		if len(raw) == 0 || !raw[len(raw)-1].IsHash() {
			newArgs = append(newArgs, kw.Value())
		}
	}
	file, err := rt.Funcall(mrb, self, "new", newArgs...)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if rt.HasExc(mrb) {
		return mrb.Exc()
	}
	if block.IsNil() {
		return file
	}

	res, yieldErr := rt.Yield1(mrb, block, file)

	ret, err := rt.Funcall(mrb, file, "close")
	_ = ret
	if yieldErr != nil {
		return mrb.RaiseError(yieldErr)
	}

	if err != nil {
		if strings.Contains(err.Error(), "closed stream") {
			rt.ClearExc(mrb)
		} else {
			return mrb.RaiseError(err)
		}
	}

	if rt.HasExc(mrb) {
		return mrb.Exc()
	}
	return res
}

func fileInit(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args, block := mrb.GetArgsWithBlock()
	if !block.IsNil() {
		_, _ = rt.Funcall(mrb, mrb.KernelModule().Value(), "warn", mrb.StrNew("warning: File::new() does not take block; use File::open() instead"))
	}
	f, err := openFile(mrb, args)
	if err != nil {
		return raisePathError(mrb, err)
	}

	// the open flags, which the C API's rb_io_mode reports (FMODE_CREATE, FMODE_TRUNC)
	if args.Len() > 1 {
		m := args.Item(1)
		if m.IsString() {
			if fl, err := modestrToFlags(m.String()); err == nil {
				rt.SetIV(mrb, self, "@__oruby_oflags", rt.Integer(fl))
			}
		} else if m.IsInt() {
			rt.SetIV(mrb, self, "@__oruby_oflags", m)
		}
	}
	first := args.Item(0)
	if first.IsInt() || (!first.IsNil() && mrb.RespondTo(first, mrb.Intern("to_int"))) {
		rt.SetIV(mrb, self, "@path", mrb.NilValue())
	} else {
		rt.SetIV(mrb, self, "@path", first)
	}

	var extEnc, intEnc rt.Value
	modeStr := ""
	if args.Len() > 1 && args.Item(1).IsString() {
		modeStr = args.Item(1).String()
	}
	opt := mrb.KeywordArgs()
	var optHash rt.Value
	if !opt.IsNil() && mrb.HashSize(opt.Value()) > 0 {
		optHash = opt.Value()
	} else if args.Len() > 0 && args.Item(args.Len()-1).IsHash() {
		optHash = args.Item(args.Len() - 1)
	}
	if rt.Pure && modeStr == "" && !optHash.IsNil() {
		if mode := mrb.HashFetch(optHash, mrb.SymbolValue(mrb.Intern("mode")), mrb.NilValue()); mode.IsString() {
			modeStr = mode.String()
		}
	}
	if _, codes, ok := strings.Cut(modeStr, ":"); ok {
		ext, internal, _ := strings.Cut(codes, ":")
		extEnc, intEnc = findEncoding(mrb, ext), findEncoding(mrb, internal)
	}
	if !optHash.IsNil() {
		gemIO.InitAutoclose(mrb, self, optHash)
		encVal := mrb.HashFetch(optHash, mrb.SymbolValue(mrb.Intern("encoding")), mrb.NilValue())
		if encVal.IsString() {
			parts := strings.Split(encVal.String(), ":")
			extEnc = findEncoding(mrb, parts[0])
			if len(parts) >= 2 {
				intEnc = findEncoding(mrb, parts[1])
			}
		} else if !encVal.IsNil() {
			extEnc = encVal
		}
		extVal := mrb.HashFetch(optHash, mrb.SymbolValue(mrb.Intern("external_encoding")), mrb.NilValue())
		if !extVal.IsNil() {
			extEnc = extVal
		}
		intVal := mrb.HashFetch(optHash, mrb.SymbolValue(mrb.Intern("internal_encoding")), mrb.NilValue())
		if !intVal.IsNil() {
			intEnc = intVal
		}
	}
	if rt.Pure {
		if extEnc.IsString() {
			extEnc = findEncoding(mrb, extEnc.String())
		}
		if intEnc.IsString() {
			intEnc = findEncoding(mrb, intEnc.String())
		}
	}

	isBinary := false
	// the access part only: "w:ascii-8bit" is no binmode
	if access, _, _ := strings.Cut(modeStr, ":"); strings.Contains(access, "b") {
		isBinary = true
	}
	if args.Len() > 1 && args.Item(1).IsInteger() {
		if args.Item(1).Int()&0x8000 != 0 { // File::BINARY
			isBinary = true
		}
	}
	if !optHash.IsNil() {
		bm := mrb.HashFetch(optHash, mrb.SymbolValue(mrb.Intern("binmode")), mrb.NilValue())
		if bm.Type() == rt.MrbTTTrue {
			isBinary = true
		}
		tm := mrb.HashFetch(optHash, mrb.SymbolValue(mrb.Intern("textmode")), mrb.NilValue())
		if tm.Type() == rt.MrbTTTrue {
			isBinary = false
		}
		flagsVal := mrb.HashFetch(optHash, mrb.SymbolValue(mrb.Intern("flags")), mrb.NilValue())
		if flagsVal.IsInteger() && flagsVal.Int()&0x8000 != 0 {
			isBinary = true
		}
		nl := mrb.HashFetch(optHash, mrb.SymbolValue(mrb.Intern("newline")), mrb.NilValue())
		if !nl.IsNil() && isBinary {
			// MRI checks before it opens: the file is not kept
			if !args.Item(0).IsInteger() {
				_ = f.Close()
			}
			return mrb.Raise(mrb.EArgumentError(), "newline decorator with binary mode")
		}
	}

	if isBinary {
		rt.SetIV(mrb, self, "@binmode", rt.True)
		if extEnc.IsNil() {
			encClass := mrb.EncodingClass().Value()
			extEnc, _ = rt.Funcall(mrb, encClass, "find", mrb.StrNew("ASCII-8BIT"))
		}
	}

	if !extEnc.IsNil() {
		rt.SetIV(mrb, self, "@external_encoding", extEnc)
	}
	if !intEnc.IsNil() {
		rt.SetIV(mrb, self, "@internal_encoding", intEnc)
	}

	if rt.Pure {
		// "BOM|": a file read from its start is read after its mark
		spec := modeStr
		if !optHash.IsNil() {
			if v := mrb.HashFetch(optHash, mrb.SymbolValue(mrb.Intern("encoding")), mrb.NilValue()); v.IsString() {
				spec += ":" + v.String()
			}
		}
		if strings.Contains(strings.ToUpper(spec), ":BOM|") {
			var mark [3]byte
			if n, _ := f.ReadAt(mark[:], 0); n == 3 && string(mark[:]) == "\uFEFF" {
				_, _ = f.Seek(3, 0)
			}
		}
	}
	mrb.DataSetInterface(self, f)
	mode := rt.Nil
	if args.Len() > 1 && !args.Item(1).IsHash() {
		mode = args.Item(1)
	}
	gemIO.InitTextMode(mrb, self, f, mode, optHash)
	return self
}

func fileFnMatch(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) < 2 || len(args) > 3 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 2..3)", len(args))
	}
	pattern, err := pathString(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	name, err := pathString(mrb, args[1])
	if err != nil {
		return raisePathError(mrb, err)
	}
	flags := 0
	if len(args) == 3 {
		fInt, err := parseMode(mrb, args[2])
		if err != nil {
			return mrb.RaiseError(err)
		}
		flags = int(fInt)
	}

	ret, err := fnmatch(name, pattern, flags)
	if err != nil {
		return rt.False
	}

	return rt.Bool(ret)
}

func parseTimeArg(mrb *rt.MrbState, val rt.Value) (time.Time, error) {
	if mrb.NilP(val) {
		return time.Now(), nil
	}
	if val.Type() == rt.MrbTTCData {
		if t, ok := mrb.Data(val).(time.Time); ok {
			return t, nil
		}
	}
	if val.IsInteger() {
		return time.Unix(val.Int64(), 0), nil
	}
	if val.IsFloat() {
		f := val.Float64()
		sec := int64(f)
		nsec := int64((f - float64(sec)) * 1e9)
		return time.Unix(sec, nsec), nil
	}
	if mrb.RespondTo(val, mrb.Intern("to_f")) {
		if fv, err := rt.Funcall(mrb, val, "to_f"); err == nil {
			if fl, err := mrb.Float(fv); err == nil {
				f := fl.Float64()
				sec := int64(f)
				nsec := int64((f - float64(sec)) * 1e9)
				return time.Unix(sec, nsec), nil
			}
		}
	}
	if mrb.RespondTo(val, mrb.Intern("to_i")) {
		if iv, err := rt.Funcall(mrb, val, "to_i"); err == nil && iv.IsInteger() {
			return time.Unix(iv.Int64(), 0), nil
		}
	}
	return time.Time{}, &typeError{msg: fmt.Sprintf("can't convert %s into Time", mrb.ClassOf(val).Name())}
}

func fileUtime(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) < 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 2+)", len(args))
	}
	atime, err := parseTimeArg(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	mtime, err := parseTimeArg(mrb, args[1])
	if err != nil {
		return raisePathError(mrb, err)
	}
	paths := args[2:]
	for _, p := range paths {
		name, err := pathString(mrb, p)
		if err != nil {
			return raisePathError(mrb, err)
		}
		if err := setTimes(resolveOrbPath(mrb, name), atime, mtime, false); err != nil {
			return mrb.SysFail(err)
		}
	}
	return rt.Integer(len(paths))
}

// findEncoding resolves an encoding named in an open mode or encoding:
// option: "BOM|" is dropped, "-" (no conversion) and an empty name give nil,
// and an unknown name is ignored, as MRI ignores it with a warning.
func findEncoding(mrb *rt.MrbState, name string) rt.Value {
	if len(name) >= 4 && strings.EqualFold(name[:4], "BOM|") {
		name = name[4:]
	}
	if name == "" || name == "-" {
		return mrb.NilValue()
	}
	v, err := rt.Funcall(mrb, mrb.EncodingClass().Value(), "find", mrb.StrNew(name))
	if err != nil {
		mrb.ExcClear()
		return mrb.NilValue()
	}
	return v
}
