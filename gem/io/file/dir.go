package file

import (
	"fmt"
	"io"
	"os"
	"os/user"
	"strings"

	rt "github.com/oruby/oruby/rt"
)

func initDir(mrb *rt.MrbState) {
	dirClass := mrb.DefineClass("Dir", mrb.ObjectClass())
	dirClass.Include(mrb.ModuleGet("Enumerable"))
	rt.MrbSetInstanceTT(dirClass, rt.MrbTTCData)

	dirClass.DefineClassMethod("open", dirOpen, mrb.ArgsArg(1, 1)|mrb.ArgsKey(1, 0)|mrb.ArgsBlock())
	dirClass.DefineClassMethod("for_fd", dirForFd, mrb.ArgsReq(1))
	dirClass.DefineClassMethod("fchdir", dirSFchdir, mrb.ArgsReq(1)|mrb.ArgsBlock())
	dirClass.DefineClassMethod("foreach", dirForeach, mrb.ArgsArg(1, 1)|mrb.ArgsKey(1, 0)|mrb.ArgsBlock())
	dirClass.DefineClassMethod("entries", dirEntries, mrb.ArgsArg(1, 1)|mrb.ArgsKey(1, 0))
	dirClass.DefineClassMethod("each_child", dirSEachChild, mrb.ArgsArg(1, 1)|mrb.ArgsKey(1, 0)|mrb.ArgsBlock())
	dirClass.DefineClassMethod("children", dirChildren, mrb.ArgsArg(1, 1)|mrb.ArgsKey(1, 0))

	dirClass.DefineMethod("initialize", dirInitialize, mrb.ArgsArg(1, 1)|mrb.ArgsKey(1, 0))
	dirClass.DefineMethod("chdir", dirChdirInst, mrb.ArgsNone()|mrb.ArgsBlock())
	dirClass.DefineMethod("fileno", dirFileno, mrb.ArgsNone())
	dirClass.DefineMethod("path", dirPath, mrb.ArgsNone())
	dirClass.DefineMethod("to_path", dirPath, mrb.ArgsNone())
	dirClass.DefineMethod("inspect", dirInspect, mrb.ArgsNone())
	dirClass.DefineMethod("read", dirRead, mrb.ArgsNone())
	dirClass.DefineMethod("each", dirEach, mrb.ArgsNone())
	dirClass.DefineMethod("each_child", dirEachChild, mrb.ArgsNone())
	dirClass.DefineMethod("children", dirCollectChildren, mrb.ArgsNone())
	dirClass.DefineMethod("rewind", dirRewind, mrb.ArgsNone())
	dirClass.DefineMethod("tell", dirTell, mrb.ArgsNone())
	dirClass.DefineMethod("seek", dirSeek, mrb.ArgsReq(1))
	dirClass.DefineMethod("pos", dirTell, mrb.ArgsNone())
	dirClass.DefineMethod("pos=", dirSetPos, mrb.ArgsReq(1))
	dirClass.DefineMethod("close", dirClose, mrb.ArgsNone())

	dirClass.DefineClassMethod("chdir", dirChdir, mrb.ArgsOpt(1))
	dirClass.DefineClassMethod("getwd", dirGetwd, 0)
	dirClass.DefineClassMethod("pwd", dirGetwd, 0)
	dirClass.DefineClassMethod("chroot", dirChroot, mrb.ArgsReq(1))
	dirClass.DefineClassMethod("mkdir", dirMkdir, mrb.ArgsArg(1, 1))
	dirClass.DefineClassMethod("rmdir", dirRmdir, mrb.ArgsReq(1))
	dirClass.DefineClassMethod("delete", dirRmdir, mrb.ArgsReq(1))
	dirClass.DefineClassMethod("unlink", dirRmdir, mrb.ArgsReq(1))
	dirClass.DefineClassMethod("home", dirHome, mrb.ArgsOpt(1))

	dirClass.DefineClassMethod("__oruby_glob", dirGlob, mrb.ArgsReq(4))
	dirClass.DefineClassMethod("scan", dirSScan, mrb.ArgsReq(1)|mrb.ArgsKey(1, 0)|mrb.ArgsBlock())
	dirClass.DefineMethod("scan", dirScan, mrb.ArgsNone()|mrb.ArgsBlock())
	dirClass.DefineClassMethod("exist?", dirExist, mrb.ArgsReq(1))
	dirClass.DefineClassMethod("empty?", dirIsEmpty, mrb.ArgsReq(1))
	if err := evalFileHelper(mrb, "dir_glob", dirGlobRb); err != nil {
		panic(err)
	}
}

func toInt(mrb *rt.MrbState, v rt.Value) (int, error) {
	if v.IsInt() {
		return int(v.Int()), nil
	}
	if mrb.RespondTo(v, mrb.Intern("to_int")) {
		ret, err := rt.Funcall(mrb, v, "to_int")
		if err != nil {
			return 0, err
		}
		if ret.IsInt() {
			return int(ret.Int()), nil
		}
		return 0, &typeError{msg: fmt.Sprintf("can't convert %s into Integer (%s#to_int gives %s)",
			mrb.ClassName(mrb.ClassOf(v)), mrb.ClassName(mrb.ClassOf(v)), mrb.ClassName(mrb.ClassOf(ret)))}
	}
	return 0, &typeError{msg: fmt.Sprintf("no implicit conversion of %s into Integer", mrb.ClassName(mrb.ClassOf(v)))}
}

func pathValueAndString(mrb *rt.MrbState, v rt.Value) (rt.Value, string, error) {
	if mrb.NilP(v) {
		return mrb.NilValue(), "", &typeError{msg: "no implicit conversion of nil into String"}
	}
	orig := v
	if !rt.MrbStringP(orig) {
		if mrb.RespondTo(orig, mrb.Intern("to_path")) {
			ret, err := rt.Funcall(mrb, orig, "to_path")
			if err != nil {
				return mrb.NilValue(), "", err
			}
			orig = ret
		}
		if !rt.MrbStringP(orig) && mrb.RespondTo(orig, mrb.Intern("to_str")) {
			ret, err := rt.Funcall(mrb, orig, "to_str")
			if err != nil {
				return mrb.NilValue(), "", err
			}
			orig = ret
		}
		if !rt.MrbStringP(orig) {
			return mrb.NilValue(), "", &typeError{msg: fmt.Sprintf("no implicit conversion of %s into String", mrb.ClassName(mrb.ClassOf(v)))}
		}
	}
	s := orig.String()
	if strings.ContainsRune(s, 0) {
		return mrb.NilValue(), "", &argumentError{msg: "path name contains null byte"}
	}
	p, err := rt.FSPath(mrb, orig)
	if err != nil {
		return mrb.NilValue(), "", err
	}
	return orig, p, nil
}

func dirEncodingOpt(mrb *rt.MrbState) rt.Value {
	if kw := mrb.KeywordArgs(); !kw.IsNil() {
		if v := mrb.HashFetch(kw.Value(), mrb.SymbolValue(mrb.Intern("encoding")), mrb.NilValue()); !v.IsNil() {
			return v
		}
	}
	if h := mrb.GetArgs().Item(1); h.IsHash() {
		return mrb.HashFetch(h, mrb.SymbolValue(mrb.Intern("encoding")), mrb.NilValue())
	}
	return mrb.NilValue()
}

func resolveDirEncoding(mrb *rt.MrbState, enc rt.Value) (rt.Value, bool, error) {
	if !enc.IsNil() {
		if !(enc.Type() == rt.MrbTTCData) {
			e, err := rt.Funcall(mrb, mrb.EncodingClass().Value(), "find", enc)
			if err != nil {
				return mrb.NilValue(), false, err
			}
			return e.Value(), true, nil
		}
		return enc, true, nil
	}
	// External encoding defaults to filesystem/default_external
	if mrb.RespondTo(mrb.EncodingClass().Value(), mrb.Intern("default_external")) {
		if e, err := rt.Funcall(mrb, mrb.EncodingClass().Value(), "default_external"); err == nil && !e.IsNil() {
			return e.Value(), false, nil
		}
	}
	return mrb.NilValue(), false, nil
}

func encodeDirEntry(mrb *rt.MrbState, name string, extEnc rt.Value, explicit bool) rt.Value {
	s := mrb.StrNew(name).Value()
	if !extEnc.IsNil() {
		_, _ = rt.Funcall(mrb, s, "force_encoding", extEnc)
	}
	if !explicit && mrb.RespondTo(mrb.EncodingClass().Value(), mrb.Intern("default_internal")) {
		if di, err := rt.Funcall(mrb, mrb.EncodingClass().Value(), "default_internal"); err == nil && !di.IsNil() {
			converted, err := rt.Funcall(mrb, s, "encode", di.Value())
			if err == nil {
				return converted.Value()
			}
			rt.ClearExc(mrb)
		}
	}
	return s
}

func dirFile(mrb *rt.MrbState, self rt.Value) (*os.File, error) {
	if mrb.GetIV(self, "@closed").Bool() {
		return nil, &ioClosedError{msg: "closed directory"}
	}
	f, _ := mrb.Data(self).(*os.File)
	if f == nil {
		return nil, &ioClosedError{msg: "closed directory"}
	}
	return f, nil
}

type ioClosedError struct{ msg string }

func (e *ioClosedError) Error() string { return e.msg }

func raiseDirError(mrb *rt.MrbState, err error) rt.MrbValue {
	if ce, ok := err.(*ioClosedError); ok {
		return mrb.Raise(mrb.ClassGet("IOError"), ce.msg)
	}
	return raisePathError(mrb, err)
}

func dirOpen(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args, block := mrb.GetArgsWithBlock()
	var callArgs []interface{}
	for i := 0; i < args.Len(); i++ {
		callArgs = append(callArgs, args.Item(i))
	}
	if kw := mrb.KeywordArgs(); !kw.IsNil() {
		callArgs = append(callArgs, kw.Value())
	}
	ret, err := rt.ObjNew(mrb, mrb.ClassPtr(self), callArgs...)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if block.IsNil() {
		return ret
	}
	result, err := rt.Yield1(mrb, block, ret)
	dirCloseRaw(mrb, ret.Value())
	if err != nil {
		return mrb.RaiseError(err)
	}
	return result
}

func dirInitialize(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	pathVal, dir, err := pathValueAndString(mrb, mrb.GetArgsFirst())
	if err != nil {
		return raisePathError(mrb, err)
	}
	f, err := os.Open(resolveOrbPath(mrb, dir))
	if err != nil {
		return mrb.SysFail(err)
	}
	rt.SetIV(mrb, self, "@path", pathVal)
	rt.SetIV(mrb, self, "@pos", rt.Int(0))
	rt.SetIV(mrb, self, "@closed", rt.False)
	if enc := dirEncodingOpt(mrb); !enc.IsNil() {
		rt.SetIV(mrb, self, "@encoding", enc)
	}
	mrb.DataSetInterface(self, f)

	return self
}

func dirEntries(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	_, dir, err := pathValueAndString(mrb, mrb.GetArgsFirst())
	if err != nil {
		return raisePathError(mrb, err)
	}
	extEnc, explicit, err := resolveDirEncoding(mrb, dirEncodingOpt(mrb))
	if err != nil {
		return mrb.RaiseError(err)
	}
	dir = resolveOrbPath(mrb, dir)
	if rt.IsOrbVirtualPath(dir) {
		entries, err := mrb.OrbReadDir(dir)
		if err != nil {
			return mrb.SysFail(err)
		}
		ret := mrb.AryNewCapa(len(entries) + 2)
		rt.AryPush(mrb, ret.Value(), encodeDirEntry(mrb, ".", extEnc, explicit))
		rt.AryPush(mrb, ret.Value(), encodeDirEntry(mrb, "..", extEnc, explicit))
		for _, e := range entries {
			rt.AryPush(mrb, ret.Value(), encodeDirEntry(mrb, e.Name(), extEnc, explicit))
		}
		return ret
	}
	f, err := os.Open(resolveOrbPath(mrb, dir))
	if err != nil {
		return mrb.SysFail(err)
	}

	files, err := f.Readdirnames(-1)
	_ = f.Close()
	if err != nil {
		return mrb.SysFail(err)
	}
	ret := mrb.AryNewCapa(len(files) + 2)
	rt.AryPush(mrb, ret.Value(), encodeDirEntry(mrb, ".", extEnc, explicit))
	rt.AryPush(mrb, ret.Value(), encodeDirEntry(mrb, "..", extEnc, explicit))
	for _, name := range files {
		rt.AryPush(mrb, ret.Value(), encodeDirEntry(mrb, name, extEnc, explicit))
	}
	return ret
}

func dirDoForeach(mrb *rt.MrbState, self rt.Value, dir string, enc rt.Value, skipDots bool) rt.MrbValue {
	block := mrb.GetArgsBlock()
	if block.IsNil() {
		args := mrb.GetArgs()
		if args.Len() > 0 {
			if kw := mrb.KeywordArgs(); !kw.IsNil() {
				return mrb.Call(self, "to_enum", mrb.GetMID(), args.Item(0), kw.Value())
			}
			return mrb.Call(self, "to_enum", mrb.GetMID(), args.Item(0))
		}
		return mrb.Call(self, "to_enum", mrb.GetMID())
	}
	extEnc, explicit, err := resolveDirEncoding(mrb, enc)
	if err != nil {
		return mrb.RaiseError(err)
	}
	err = eachName(mrb, dir, skipDots, func(f string) error {
		_, yerr := rt.Yield1(mrb, block, encodeDirEntry(mrb, f, extEnc, explicit))
		return yerr
	})
	if err != nil {
		return mrb.RaiseError(err)
	}
	if self.Type() == rt.MrbTTClass {
		return mrb.NilValue()
	}
	return self
}

func dirForeachEnum(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	var callArgs []interface{}
	callArgs = append(callArgs, mrb.GetMID())
	for i := 0; i < args.Len(); i++ {
		callArgs = append(callArgs, args.Item(i))
	}
	if kw := mrb.KeywordArgs(); !kw.IsNil() {
		callArgs = append(callArgs, kw.Value())
	}
	return mrb.Call(self, "to_enum", callArgs...)
}

func dirForeach(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if mrb.GetArgsBlock().IsNil() {
		return dirForeachEnum(mrb, self)
	}
	_, dir, err := pathValueAndString(mrb, mrb.GetArgsFirst())
	if err != nil {
		return raisePathError(mrb, err)
	}
	return dirDoForeach(mrb, self, dir, dirEncodingOpt(mrb), false)
}

func dirSEachChild(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if mrb.GetArgsBlock().IsNil() {
		return dirForeachEnum(mrb, self)
	}
	_, dir, err := pathValueAndString(mrb, mrb.GetArgsFirst())
	if err != nil {
		return raisePathError(mrb, err)
	}
	return dirDoForeach(mrb, self, dir, dirEncodingOpt(mrb), true)
}

func dirChildren(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	_, dir, err := pathValueAndString(mrb, mrb.GetArgsFirst())
	if err != nil {
		return raisePathError(mrb, err)
	}
	if dir == "" {
		return mrb.EArgumentError().Raise("ENOENT empty directory not allowed")
	}
	extEnc, explicit, err := resolveDirEncoding(mrb, dirEncodingOpt(mrb))
	if err != nil {
		return mrb.RaiseError(err)
	}
	ret := mrb.AryNew()
	err = eachName(mrb, dir, true, func(f string) error {
		rt.AryPush(mrb, ret.Value(), encodeDirEntry(mrb, f, extEnc, explicit))
		return nil
	})
	if err != nil {
		return mrb.SysFail(err)
	}
	return ret
}

func dirChdir(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	arg := mrb.GetArgs().Item(0)
	block := mrb.GetArgsBlock()
	ret := rt.Int(0)
	var err error
	var dir string

	if arg.IsNil() {
		dir, err = os.UserHomeDir()
		if err != nil {
			if u, uerr := user.Current(); uerr == nil && u.HomeDir != "" {
				dir = u.HomeDir
			} else {
				return mrb.RaiseError(err)
			}
		}
	} else {
		dir, err = pathString(mrb, arg)
		if err != nil {
			return raisePathError(mrb, err)
		}
	}

	if block.IsNil() {
		err = os.Chdir(dir)
		if err != nil {
			return mrb.SysFail(err)
		}

		return ret
	}

	wdir, err := os.Getwd()
	if err != nil {
		return mrb.SysFail(err)
	}

	err = os.Chdir(dir)
	if err != nil {
		return mrb.SysFail(err)
	}

	ret, yerr := rt.YieldArgv(mrb, block.Value(), []rt.Value{mrb.StrNew(dir)})
	if yerr != nil {
		_ = os.Chdir(wdir)
		return mrb.RaiseError(yerr)
	}

	if err := os.Chdir(wdir); err != nil {
		return mrb.SysFail(err)
	}
	return ret
}

func dirGetwd(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	dir, err := os.Getwd()
	if err != nil {
		return mrb.SysFail(err)
	}
	return mrb.StrNew(dir)
}

func dirMkdir(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	dir, err := pathString(mrb, args.Item(0))
	if err != nil {
		return raisePathError(mrb, err)
	}
	perm := int(os.ModePerm)
	if args.Len() > 1 {
		perm, err = toInt(mrb, args.Item(1))
		if err != nil {
			return raisePathError(mrb, err)
		}
	}
	// os.Mkdir takes the sticky and set-id bits as FileMode flags, not as the
	// raw 01000/02000/04000 of mkdir(2)
	mode := os.FileMode(perm & 0777)
	if perm&01000 != 0 {
		mode |= os.ModeSticky
	}
	if perm&02000 != 0 {
		mode |= os.ModeSetgid
	}
	if perm&04000 != 0 {
		mode |= os.ModeSetuid
	}
	err = os.Mkdir(resolveOrbPath(mrb, dir), mode)
	if err != nil {
		return mrb.SysFail(err)
	}
	return rt.Int(0)
}

func dirRmdir(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	dir, err := pathString(mrb, mrb.GetArgsFirst())
	if err != nil {
		return raisePathError(mrb, err)
	}
	err = dirSysRmdir(resolveOrbPath(mrb, dir))
	if err != nil {
		return mrb.SysFail(err)
	}
	return rt.Int(0)
}

func dirHome(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	usr := mrb.GetArgsFirst()
	if usr.IsNil() {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			u, uerr := user.Current()
			if uerr != nil {
				return mrb.EArgumentError().Raise("couldn't find HOME environment -- expanding `~'")
			}
			home = u.HomeDir
		}
		return mrb.StrNew(home)
	}

	name, err := pathString(mrb, usr)
	if err != nil {
		return raisePathError(mrb, err)
	}
	if name == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			if u, uerr := user.Current(); uerr == nil {
				home = u.HomeDir
			}
		}
		return mrb.StrNew(home)
	}
	foundUser, err := user.Lookup(name)
	if err != nil {
		return mrb.EArgumentError().Raisef("user %s doesn't exist", name)
	}
	return mrb.StrNew(foundUser.HomeDir)
}

// Dir.__oruby_glob(pattern, flags, base, sort): the paths pattern matches
// (glob.go); Dir.glob and Dir.[] (dirGlobRb) sort out the arguments
func dirGlob(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	a := mrb.GetArgs()
	pat, flags, base, sorted := a.Item(0), a.Item(1), a.Item(2), a.Item(3)
	b := ""
	if base.IsString() {
		b = mrb.String(base)
	}
	paths := globPatterns(mrb, []string{mrb.String(pat)}, int(flags.Int()), b, b != "", sorted.Bool())
	ret := mrb.AryNewCapa(len(paths))
	for _, p := range paths {
		rt.AryPush(mrb, ret.Value(), mrb.StrNew(p))
	}
	return ret
}

const dirGlobRb = `
class Dir
  # a NUL byte: a lone String pattern is MRI's old NUL-separated list, an
  # element of several a path name with a NUL in it
  def self.__oruby_glob_pattern(pat, single)
    pat = pat.to_path if !(String === pat) && pat.respond_to?(:to_path)
    pat = pat.to_str if !(String === pat) && pat.respond_to?(:to_str)
    raise TypeError, "no implicit conversion of #{pat.class} into String" unless String === pat
    if pat.include?("\0")
      raise ArgumentError, single ? "nul-separated glob pattern is deprecated" : "path name contains null byte"
    end
    pat
  end

  def self.__oruby_glob_run(pats, flags, base, sort, single)
    raise ArgumentError, "expected true or false as sort: #{sort.inspect}" unless true.equal?(sort) || false.equal?(sort)
    unless base.nil?
      base = base.path if Dir === base
      base = base.to_path if !(String === base) && base.respond_to?(:to_path)
      raise TypeError, "no implicit conversion of #{base.class} into String" unless String === base
      base = nil if base.empty?
    end
    out = []
    pats.each do |pat|
      pat = __oruby_glob_pattern(pat, single)
      enc = pat.encoding
      unless enc.respond_to?(:ascii_compatible?)
        # no Encoding support loaded: bytes in, bytes out
        out.concat(__oruby_glob(pat, flags, base, sort))
        next
      end
      raise Encoding::CompatibilityError, "incompatible character encodings: #{enc} and US-ASCII" unless enc.ascii_compatible?
      # the file system's names are UTF-8: a pattern in another encoding is
      # matched as UTF-8, the paths come back in its encoding
      conv = !pat.ascii_only? && enc != Encoding::UTF_8 && enc != Encoding::BINARY
      __oruby_glob(conv ? pat.encode(Encoding::UTF_8) : pat, flags, base, sort).each do |r|
        out << (conv ? r.force_encoding(Encoding::UTF_8).encode(enc) : r.force_encoding(enc))
      end
    end
    out
  end

  # MRI's dir_s_glob: flags positionally or as flags: (which wins)
  def self.glob(pattern, pflags = 0, flags: nil, base: nil, sort: true, &block)
    flags = pflags if flags.nil?
    unless Integer === flags
      raise TypeError, "no implicit conversion of #{flags.class} into Integer" unless flags.respond_to?(:to_int)
      flags = flags.to_int
    end
    r = __oruby_glob_run(Array === pattern ? pattern : [pattern], flags, base, sort, !(Array === pattern))
    return r unless block
    r.each(&block)
    nil
  end

  def self.[](*patterns, base: nil, sort: true)
    __oruby_glob_run(patterns, 0, base, sort, patterns.size == 1)
  end
end
`

// Dir.scan(path, encoding: nil) / Dir#scan (Ruby 4.1): [name, type] of
// each entry but "." and "..", type from the directory listing (:file,
// :directory, :link, :fifo, :socket, :characterSpecial, :blockSpecial,
// :unknown); names in the given encoding, Encoding.default_internal, or the
// filesystem one. With a block each pair is yielded and nil returned.
func dirSScan(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args, block := mrb.GetArgsWithBlock()
	path, err := pathString(mrb, args.Item(0))
	if err != nil {
		return raisePathError(mrb, err)
	}
	enc := mrb.NilValue()
	if kw := mrb.KeywordArgs(); !kw.IsNil() {
		enc = mrb.HashFetch(kw.Value(), mrb.SymbolValue(mrb.Intern("encoding")), mrb.NilValue())
	}
	return scanDir(mrb, path, enc, block.Value())
}

func dirScan(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	block := mrb.GetArgsBlock()
	return scanDir(mrb, mrb.String(mrb.GetIV(self, "@path")), mrb.GetIV(self, "@encoding"), block.Value())
}

func scanType(m os.FileMode) string {
	switch {
	case m.IsDir():
		return "directory"
	case m&os.ModeSymlink != 0:
		return "link"
	case m&os.ModeNamedPipe != 0:
		return "fifo"
	case m&os.ModeSocket != 0:
		return "socket"
	case m&os.ModeCharDevice != 0:
		return "characterSpecial"
	case m&os.ModeDevice != 0:
		return "blockSpecial"
	case m.IsRegular():
		return "file"
	}
	return "unknown"
}

func scanDir(mrb *rt.MrbState, path string, enc rt.Value, block rt.Value) rt.MrbValue {
	var entries []os.DirEntry
	var err error
	path = resolveOrbPath(mrb, path)
	if rt.IsOrbVirtualPath(path) {
		entries, err = mrb.OrbReadDir(path)
	} else {
		entries, err = os.ReadDir(path)
	}
	if err != nil {
		return mrb.SysFail(err)
	}
	// the names' encoding: the option, the default internal one, or none
	// to set (UTF-8: the filesystem encoding)
	if enc.IsNil() {
		if mrb.RespondTo(mrb.EncodingClass().Value(), mrb.Intern("default_internal")) {
			if e, err := rt.Funcall(mrb, mrb.EncodingClass().Value(), "default_internal"); err == nil {
				enc = e.Value()
			}
		}
	} else if !(enc.Type() == rt.MrbTTCData) {
		e, err := rt.Funcall(mrb, mrb.EncodingClass().Value(), "find", enc)
		if err != nil {
			return mrb.RaiseError(err) // an unknown encoding name, as MRI
		}
		enc = e.Value()
	}
	ret := mrb.AryNew()
	for _, e := range entries {
		name := mrb.StrNew(e.Name())
		if !enc.IsNil() {
			_, _ = rt.Funcall(mrb, name, "force_encoding", enc)
		}
		pair := mrb.AryNewFromValues(name.Value(), mrb.SymbolValue(mrb.Intern(scanType(e.Type()))))
		if block.IsNil() {
			rt.AryPush(mrb, ret.Value(), pair.Value())
		} else if _, yerr := rt.YieldE(mrb, block, pair.Value()); yerr != nil {
			// break, a non-local return or an exception in the block
			return mrb.RaiseError(yerr)
		}
	}
	if !block.IsNil() {
		return mrb.NilValue()
	}
	return ret
}

func dirExist(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	dir, err := rt.FSPath(mrb, mrb.GetArgsFirst())
	if err != nil {
		return mrb.RaiseError(err)
	}
	dir = resolveOrbPath(mrb, dir)
	if rt.IsOrbVirtualPath(dir) {
		stat, err := mrb.OrbStat(dir)
		if err != nil {
			return rt.False
		}
		return rt.Bool(stat.IsDir())
	}
	stat, err := os.Stat(dir)
	if err != nil {
		return rt.False
	}
	return rt.Bool(stat.IsDir())
}

func dirIsEmpty(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	arg := mrb.GetArgsFirst()
	if strings.ContainsRune(arg.String(), 0) {
		return mrb.EArgumentError().Raise("string contains null byte")
	}
	dir, err := rt.FSPath(mrb, arg)
	if err != nil {
		return mrb.RaiseError(err)
	}
	dir = resolveOrbPath(mrb, dir)
	if rt.IsOrbVirtualPath(dir) {
		entries, err := mrb.OrbReadDir(dir)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return rt.Bool(len(entries) == 0)
	}

	f, err := os.Open(resolveOrbPath(mrb, dir))
	if err != nil {
		return mrb.RaiseError(err)
	}

	files, err := f.Readdirnames(1)
	_ = f.Close()

	return rt.Bool(err == io.EOF && len(files) == 0)
}

func dirCloseRaw(mrb *rt.MrbState, self rt.Value) error {
	if mrb.GetIV(self, "@closed").Bool() {
		return nil
	}
	rt.SetIV(mrb, self, "@closed", rt.True)
	f, _ := mrb.Data(self).(*os.File)
	if f != nil {
		return f.Close()
	}
	return nil
}

func dirClose(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := dirCloseRaw(mrb, self); err != nil {
		return raiseDirErrno(mrb, err, "closedir")
	}
	return mrb.NilValue()
}

func dirCollectChildren(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if _, err := dirFile(mrb, self); err != nil {
		return raiseDirError(mrb, err)
	}
	ret, _ := rt.FuncallWithBlock(mrb, mrb.ClassOf(self).Value(), "children", mrb.GetIV(self, "@path"))
	if enc := mrb.GetIV(self, "@encoding"); !enc.IsNil() && ret.Value().IsArray() {
		entryEncoding(mrb, ret.Value(), enc)
	}
	return ret
}

// entryEncoding gives the names in ary encoding enc (an Encoding or a
// name), or Encoding.default_internal when enc is nil
func entryEncoding(mrb *rt.MrbState, ary, enc rt.Value) {
	if enc.IsNil() {
		if mrb.RespondTo(mrb.EncodingClass().Value(), mrb.Intern("default_internal")) {
			if e, err := rt.Funcall(mrb, mrb.EncodingClass().Value(), "default_internal"); err == nil {
				enc = e.Value()
			}
		}
		if enc.IsNil() {
			return
		}
	} else if !(enc.Type() == rt.MrbTTCData) {
		e, err := rt.Funcall(mrb, mrb.EncodingClass().Value(), "find", enc)
		if err != nil {
			return
		}
		enc = e.Value()
	}
	for i := 0; i < rt.RArrayLen(ary); i++ {
		_, _ = rt.Funcall(mrb, mrb.AryEntry(ary, i), "force_encoding", enc)
	}
}

func dirPath(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.GetIV(self, "@path")
}

func dirInspect(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := fmt.Sprintf("#<Dir:%v>", mrb.GetIV(self, "@path"))
	return mrb.StrNew(s)
}

func dirSetPos(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	f, err := dirFile(mrb, self)
	if err != nil {
		return raiseDirError(mrb, err)
	}
	newPos := mrb.GetArgs().Item(0)
	if !newPos.IsInt() {
		return mrb.EArgumentError().Raise("integer position expected")
	}

	pos := mrb.GetIV(self, "@pos").Int()

	delta := newPos.Int() - pos

	if delta == 0 {
		return newPos
	} else if delta < 0 {
		dirRewind(mrb, self)
		if rt.HasExc(mrb) {
			return mrb.NilValue()
		}
		f, _ = mrb.Data(self).(*os.File)
		delta = newPos.Int()
	}

	if delta > 0 {
		// first two entries are "." and ".."
		skip := delta
		if pos < 2 {
			avail := 2 - pos
			if skip <= avail {
				skip = 0
			} else {
				skip -= avail
			}
		}
		if skip > 0 {
			_, err := f.Readdirnames(int(skip))
			if err != nil && err != io.EOF {
				return mrb.SysFail(err)
			}
		}
	}

	rt.SetIV(mrb, self, "@pos", newPos)
	return newPos
}

func dirSeek(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	dirSetPos(mrb, self)
	return self
}

func dirTell(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if _, err := dirFile(mrb, self); err != nil {
		return raiseDirError(mrb, err)
	}
	return mrb.GetIV(self, "@pos")
}

func dirRewind(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	f, err := dirFile(mrb, self)
	if err != nil {
		return raiseDirError(mrb, err)
	}
	pathVal := mrb.GetIV(self, "@path")
	if !pathVal.IsNil() {
		_ = f.Close()
		p, err := rt.FSPath(mrb, pathVal)
		if err != nil {
			return mrb.RaiseError(err)
		}
		f, err = os.Open(resolveOrbPath(mrb, p))
		if err != nil {
			return mrb.SysFail(err)
		}
		mrb.DataSetInterface(self, f)
	}

	rt.SetIV(mrb, self, "@pos", rt.Int(0))
	return self
}

func dirReadOne(mrb *rt.MrbState, self rt.Value) (rt.Value, bool, error) {
	f, err := dirFile(mrb, self)
	if err != nil {
		return mrb.NilValue(), false, err
	}
	pos := mrb.GetIV(self, "@pos").Int()
	var ret string

	switch pos {
	case 0:
		ret = "."
	case 1:
		ret = ".."
	default:
		files, err := f.Readdirnames(1)
		if err == io.EOF {
			return mrb.NilValue(), false, nil
		} else if err != nil {
			return mrb.NilValue(), false, err
		}
		ret = files[len(files)-1]
	}

	rt.SetIV(mrb, self, "@pos", rt.Int(int(pos+1)))
	extEnc, explicit, err := resolveDirEncoding(mrb, mrb.GetIV(self, "@encoding"))
	if err != nil {
		return mrb.NilValue(), false, err
	}
	return encodeDirEntry(mrb, ret, extEnc, explicit), true, nil
}

func dirRead(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	v, ok, err := dirReadOne(mrb, self)
	if err != nil {
		return raiseDirError(mrb, err)
	}
	if !ok {
		return mrb.NilValue()
	}
	return v
}

func dirEach(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	block := mrb.GetArgsBlock()
	if block.IsNil() {
		return mrb.Call(self, "to_enum", mrb.GetMID())
	}
	if _, err := dirFile(mrb, self); err != nil {
		return raiseDirError(mrb, err)
	}
	if mrb.GetIV(self, "@pos").Int() > 0 {
		dirRewind(mrb, self)
		if rt.HasExc(mrb) {
			return mrb.NilValue()
		}
	}
	for {
		v, ok, err := dirReadOne(mrb, self)
		if err != nil {
			return raiseDirError(mrb, err)
		}
		if !ok {
			break
		}
		if _, yerr := rt.Yield1(mrb, block, v); yerr != nil {
			return mrb.RaiseError(yerr)
		}
	}
	return self
}

func dirEachChild(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	block := mrb.GetArgsBlock()
	if block.IsNil() {
		return mrb.Call(self, "to_enum", mrb.GetMID())
	}
	if _, err := dirFile(mrb, self); err != nil {
		return raiseDirError(mrb, err)
	}
	if mrb.GetIV(self, "@pos").Int() > 0 {
		dirRewind(mrb, self)
		if rt.HasExc(mrb) {
			return mrb.NilValue()
		}
	}
	for {
		v, ok, err := dirReadOne(mrb, self)
		if err != nil {
			return raiseDirError(mrb, err)
		}
		if !ok {
			break
		}
		s := v.String()
		if s == "." || s == ".." {
			continue
		}
		if _, yerr := rt.Yield1(mrb, block, v); yerr != nil {
			return mrb.RaiseError(yerr)
		}
	}
	return self
}

func eachName(mrb *rt.MrbState, dir string, skipDots bool, f func(s string) error) error {
	var names []string
	dir = resolveOrbPath(mrb, dir)
	if rt.IsOrbVirtualPath(dir) {
		entries, err := mrb.OrbReadDir(dir)
		if err != nil {
			return err
		}
		names = make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
	} else {
		fd, err := os.Open(dir)
		if err != nil {
			return err
		}
		var err2 error
		names, err2 = fd.Readdirnames(-1)
		if err2 != nil {
			_ = fd.Close()
			return err2
		}
		defer fd.Close()
	}

	if !skipDots {
		if err := f("."); err != nil {
			return err
		}
		if err := f(".."); err != nil {
			return err
		}
	}

	for _, name := range names {
		if err := f(name); err != nil {
			return err
		}
	}
	return nil
}
