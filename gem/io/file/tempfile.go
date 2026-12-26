package file

import (
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	gemIO "github.com/oruby/oruby/gem/io"
	rt "github.com/oruby/oruby/rt"
)

// Tempfile as MRI 4.1's tempfile.rb (with tmpdir.rb's Dir::Tmpname.create),
// in Go. A Tempfile is a File subclass here (MRI's delegates to one): its
// stream is the *os.File of the file it created.
//
//   - the name: tmpdir/prefix + YYYYMMDD-pid-random + suffix (basename is a
//     prefix or [prefix, suffix]; characters other than ,-.0-9A-Za-z_~
//     dropped), a new one while the name exists
//   - opened mode | RDWR|CREAT|EXCL, perm 0600, the other options passed to
//     File#initialize (encodings ...)
//   - #open reopens without truncating, #path stays after #close (nil once
//     unlinked), #size works closed, #_close is protected
//   - Tempfile.create gives a plain File (removed after its block;
//     anonymous: unlinked at once)
//   - files not unlinked are removed when the program ends

const tmpUsable = ",-.0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ_abcdefghijklmnopqrstuvwxyz~"

func initTmpFile(mrb *rt.MrbState, fileClass rt.RClass) {
	tmp := mrb.DefineClass("Tempfile", fileClass)
	tmp.DefineClassMethod("create", tmpCreate, mrb.ArgsAny()|mrb.ArgsBlock())
	tmp.DefineClassMethod("open", tmpOpen, mrb.ArgsAny()|mrb.ArgsBlock())
	tmp.DefineMethod("initialize", tmpInit, mrb.ArgsAny()|mrb.ArgsBlock())
	tmp.DefineMethod("_close", tmpPrivateClose, mrb.ArgsNone())
	tmp.DefineMethod("close", tmpClose, mrb.ArgsOpt(1))
	tmp.DefineMethod("close!", tmpCloseBang, mrb.ArgsNone())
	tmp.DefineMethod("unlink", tmpUnlink, mrb.ArgsNone())
	tmp.DefineMethod("delete", tmpUnlink, mrb.ArgsNone())
	tmp.DefineMethod("open", tmpReopen, mrb.ArgsNone())
	tmp.DefineMethod("path", tmpPath, mrb.ArgsNone())
	tmp.DefineMethod("size", tmpSize, mrb.ArgsNone())
	tmp.DefineMethod("length", tmpSize, mrb.ArgsNone())
	tmp.DefineMethod("inspect", tmpInspect, mrb.ArgsNone())
	tmp.DefineMethod("to_s", tmpInspect, mrb.ArgsNone())
	_, _ = rt.Funcall(mrb, tmp.Value(), "protected", mrb.SymbolValue(mrb.Intern("_close")))
}

// the tempfiles of each state not unlinked yet, removed at exit
var (
	tmpLiveMu sync.Mutex
	tmpLive   = map[*rt.MrbState]map[string]bool{}
)

func tmpTrack(mrb *rt.MrbState, path string) {
	tmpLiveMu.Lock()
	live, ok := tmpLive[mrb]
	if !ok {
		live = map[string]bool{}
		tmpLive[mrb] = live
	}
	live[path] = true
	tmpLiveMu.Unlock()
	if ok {
		return
	}
	// one at_exit handler per state (Kernel#at_exit's list)
	cleanup := mrb.ProcNewCFunc(func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
		tmpLiveMu.Lock()
		paths := tmpLive[mrb]
		delete(tmpLive, mrb)
		tmpLiveMu.Unlock()
		for p := range paths {
			_ = os.Remove(p)
		}
		return mrb.NilValue()
	})
	list := mrb.GetGV("$__at_exit_list__")
	if list.IsNil() {
		l := mrb.AryNew()
		mrb.SetGV("$__at_exit_list__", l.Value())
		list = l.Value()
	}
	_, _ = rt.Funcall(mrb, list, "push", cleanup.Value())
}

func tmpUntrack(mrb *rt.MrbState, path string) {
	tmpLiveMu.Lock()
	defer tmpLiveMu.Unlock()
	delete(tmpLive[mrb], path)
}

// tmpAffix is String.try_convert of a prefix or suffix, its unusable
// characters dropped
func tmpAffix(mrb *rt.MrbState, v rt.Value, what string) (string, error) {
	if !v.IsString() {
		if v.IsNil() || !mrb.RespondTo(v, mrb.Intern("to_str")) {
			return "", rt.EArgumentError("unexpected %s: %s", what, rt.Inspect(mrb, v))
		}
		s, err := rt.Funcall(mrb, v, "to_str")
		if err != nil {
			return "", err
		}
		v = s.Value()
	}
	b := []byte(mrb.String(v))
	out := make([]byte, 0, len(b))
	for _, c := range b {
		for i := 0; i < len(tmpUsable); i++ {
			if c == tmpUsable[i] {
				out = append(out, c)
				break
			}
		}
	}
	return string(out), nil
}

// tmpDir: the directory given (a path), or Dir.tmpdir
func tmpDir(mrb *rt.MrbState, v rt.Value) (string, error) {
	if !v.IsNil() {
		if !v.IsString() && !mrb.RespondTo(v, mrb.Intern("to_path")) && !mrb.RespondTo(v, mrb.Intern("to_str")) {
			return "", rt.ETypeError("no implicit conversion of %s into String", mrb.ClassName(mrb.ObjClass(v)))
		}
		return pathString(mrb, v)
	}
	dir := mrb.ClassGet("Dir").Value()
	if !mrb.RespondTo(dir, mrb.Intern("tmpdir")) {
		_, _ = mrb.Resolve("tmpdir")
	}
	if mrb.RespondTo(dir, mrb.Intern("tmpdir")) {
		if d, err := rt.Funcall(mrb, dir, "tmpdir"); err == nil && d.IsString() {
			return mrb.String(d), nil
		}
		mrb.ExcClear()
	}
	return filepath.Clean(os.TempDir()), nil
}

// errExists: the path is there (a Go error or Errno::EEXIST from Ruby)
func errExists(err error) bool {
	if errors.Is(err, os.ErrExist) {
		return true
	}
	return strings.Contains(err.Error(), "EEXIST") || strings.Contains(err.Error(), "file exists")
}

// tmpCreateFile is Dir::Tmpname.create with the open: open gets candidate
// paths until one is not there yet
func tmpCreateFile(mrb *rt.MrbState, basename, tmpdirV rt.Value, open func(path string) error) (string, error) {
	prefixV, suffixV := basename, mrb.NilValue()
	if basename.IsArray() {
		prefixV, suffixV = mrb.AryEntry(basename, 0), mrb.AryEntry(basename, 1)
	}
	prefix, err := tmpAffix(mrb, prefixV, "prefix")
	if err != nil {
		return "", err
	}
	suffix := ""
	if !suffixV.IsNil() {
		if suffix, err = tmpAffix(mrb, suffixV, "suffix"); err != nil {
			return "", err
		}
	}
	dir, err := tmpDir(mrb, tmpdirV)
	if err != nil {
		return "", err
	}
	t := time.Now().Format("20060102")
	for n := 0; n < 1000; n++ {
		name := prefix + t + "-" + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatUint(uint64(rand.Uint32()), 36)
		if n > 0 {
			name += "-" + strconv.Itoa(n)
		}
		// File.join: "." stays ("./name"), as MRI
		path := dir + "/" + name + suffix
		if strings.HasSuffix(dir, "/") {
			path = dir + name + suffix
		}
		err := open(path)
		if err == nil {
			return path, nil
		}
		if !errExists(err) {
			return "", err
		}
		mrb.ExcClear()
	}
	return "", fmt.Errorf("cannot generate temporary name using '%s' under '%s'", rt.Inspect(mrb, basename), dir)
}

// tmpModeOpts: the Integer mode | RDWR|CREAT|EXCL and the other keyword
// options with perm: 0600 (MRI: a String mode fails on |)
func tmpModeOpts(mrb *rt.MrbState, opts rt.Value) (int, rt.Value, error) {
	mode := 0
	o := mrb.HashNew().Value()
	if opts.IsHash() {
		o = mrb.HashDup(opts)
		m := mrb.HashDeleteKey(o, mrb.SymbolValue(mrb.Intern("mode")))
		if !m.IsNil() {
			if !m.IsInteger() {
				return 0, o, rt.ENoMethodError("undefined method '|' for an instance of %s", mrb.ClassName(mrb.ObjClass(m)))
			}
			mode = int(m.Int())
		}
	}
	mode |= os.O_RDWR | os.O_CREATE | os.O_EXCL
	mrb.HashSet(o, mrb.SymbolValue(mrb.Intern("perm")), rt.Int(0600))
	return mode, o, nil
}

// fileInitialize runs File#initialize on obj (the encodings and options of
// the Ruby side included)
func fileInitialize(mrb *rt.MrbState, obj rt.Value, args ...interface{}) error {
	init, err := rt.Funcall(mrb, mrb.ClassGet("File").Value(), "instance_method", mrb.SymbolValue(mrb.Intern("initialize")))
	if err != nil {
		return err
	}
	_, err = rt.Funcall(mrb, init, "bind_call", append([]interface{}{obj}, args...)...)
	return err
}

// tmpArgs: the positional arguments and the keyword Hash (a trailing Hash)
func tmpArgs(mrb *rt.MrbState) (rt.RArgs, rt.Value, rt.Value) {
	args, block := mrb.GetArgsWithBlock()
	kw := mrb.KeywordArgs().Value()
	return gemIO.WithoutKw(args, mrb.KeywordArgs()), kw, block.Value()
}

// Tempfile.new(basename = "", tmpdir = nil, mode: 0, **options)
func tmpInit(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args, kw, block := tmpArgs(mrb)
	if !block.IsNil() && mrb.RespondTo(mrb.KernelModule().Value(), mrb.Intern("warn")) {
		_, _ = rt.Funcall(mrb, mrb.KernelModule().Value(), "warn", "warning: Tempfile.new doesn't call the given block.")
	}
	if err := tmpInitialize(mrb, self, args.Slice(), kw); err != nil {
		return mrb.RaiseError(err)
	}
	return self
}

func tmpInitialize(mrb *rt.MrbState, self rt.Value, args []rt.Value, kw rt.Value) error {
	if len(args) > 2 {
		return rt.EArgumentError("wrong number of arguments (given %d, expected 0..2)", len(args))
	}
	basename := mrb.StrNew("").Value()
	tmpdirV := mrb.NilValue()
	if len(args) > 0 {
		basename = args[0]
	}
	if len(args) > 1 {
		tmpdirV = args[1]
	}
	mode, opts, err := tmpModeOpts(mrb, kw)
	if err != nil {
		return err
	}
	path, err := tmpCreateFile(mrb, basename, tmpdirV, func(p string) error {
		return fileInitialize(mrb, self, p, mode, opts)
	})
	if err != nil {
		return err
	}
	mrb.HashDeleteKey(opts, mrb.SymbolValue(mrb.Intern("perm")))
	rt.SetIV(mrb, self, "@tmp_mode", mode)
	rt.SetIV(mrb, self, "@tmp_opts", opts)
	rt.SetIV(mrb, self, "@tmp_path", path)
	rt.SetIV(mrb, self, "@unlinked", false)
	tmpTrack(mrb, path)
	return nil
}

// Tempfile.open(*args, **kw): new; with a block, it is closed (not
// unlinked) after the block, whose value is returned
func tmpOpen(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args, kw, block := tmpArgs(mrb)
	// allocated and initialized here: the keywords stay keywords
	tv, err := rt.Funcall(mrb, self, "allocate")
	if err != nil {
		return mrb.RaiseError(err)
	}
	t := tv.Value()
	if err := tmpInitialize(mrb, t, args.Slice(), kw); err != nil {
		return mrb.RaiseError(err)
	}
	if block.IsNil() {
		return t
	}
	result, err := rt.YieldE(mrb, block.Value(), t)
	_, _ = rt.Funcall(mrb, t.Value(), "close")
	if err != nil {
		return mrb.RaiseError(err)
	}
	return result
}

// Tempfile.create(basename = "", tmpdir = nil, mode: 0, anonymous: false,
// **options): a File; with a block it is closed and removed after it
func tmpCreate(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args, kw, block := tmpArgs(mrb)
	if args.Len() > 2 {
		return mrb.ArgnumError(args.Len(), 0, 2)
	}
	basename := args.Item(0)
	if args.Len() == 0 {
		basename = mrb.StrNew("").Value()
	}
	anonymous := false
	if kw.IsHash() {
		kw = mrb.HashDup(kw)
		anonymous = mrb.HashDeleteKey(kw, mrb.SymbolValue(mrb.Intern("anonymous"))).Bool()
	}
	mode, opts, err := tmpModeOpts(mrb, kw)
	if err != nil {
		return mrb.RaiseError(err)
	}
	var file rt.Value
	fileClass := mrb.ClassGet("File").Value()
	path, err := tmpCreateFile(mrb, basename, args.Item(1), func(p string) error {
		f, err := rt.Funcall(mrb, fileClass, "new", p, mode, opts)
		if err == nil {
			file = f.Value()
		}
		return err
	})
	if err != nil {
		return mrb.RaiseError(err)
	}
	if anonymous {
		// no name: unlinked now, its path the directory's
		_ = os.Remove(path)
		rt.SetIV(mrb, file, "@__oruby_path", mrb.StrNew(filepath.ToSlash(filepath.Dir(path))+"/"))
	}
	if block.IsNil() {
		return file
	}
	result, yerr := rt.YieldE(mrb, block.Value(), file)
	if closed, err := rt.Funcall(mrb, file, "closed?"); err == nil && !closed.Bool() {
		_, _ = rt.Funcall(mrb, file, "close")
	}
	if !anonymous {
		_ = os.Remove(path)
	}
	if yerr != nil {
		return mrb.RaiseError(yerr)
	}
	return result
}

func tmpFile(mrb *rt.MrbState, self rt.Value) (*os.File, bool) {
	f, ok := mrb.Data(self).(*os.File)
	return f, ok && f != nil
}

func tmpClosed(mrb *rt.MrbState, self rt.Value) bool {
	c, err := rt.Funcall(mrb, self, "closed?")
	return err == nil && c.Bool()
}

// _close (protected): the stream closes, the file stays
func tmpPrivateClose(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if !tmpClosed(mrb, self) {
		closeM, err := rt.Funcall(mrb, mrb.ClassGet("IO").Value(), "instance_method", mrb.SymbolValue(mrb.Intern("close")))
		if err == nil {
			_, err = rt.Funcall(mrb, closeM, "bind_call", self)
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
	}
	return mrb.NilValue()
}

// close(unlink_now = false)
func tmpClose(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	unlink := mrb.GetArgsFirst().Bool()
	tmpPrivateClose(mrb, self)
	if unlink {
		tmpUnlink(mrb, self)
	}
	return mrb.NilValue()
}

func tmpCloseBang(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	tmpPrivateClose(mrb, self)
	tmpUnlink(mrb, self)
	return mrb.NilValue()
}

// open: reopened read-write, not truncated
func tmpReopen(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	tmpPrivateClose(mrb, self)
	mode := int(mrb.GetIV(self, "@tmp_mode").Int()) &^ (os.O_CREATE | os.O_EXCL | os.O_TRUNC)
	opts := mrb.GetIV(self, "@tmp_opts")
	rt.SetIV(mrb, self, "@closed", rt.False)
	if err := fileInitialize(mrb, self, mrb.GetIV(self, "@tmp_path"), mode, opts); err != nil {
		return mrb.RaiseError(err)
	}
	return self
}

func tmpPath(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if mrb.GetIV(self, "@unlinked").Bool() {
		return mrb.NilValue()
	}
	p := mrb.GetIV(self, "@tmp_path")
	if p.IsNil() {
		if f, ok := tmpFile(mrb, self); ok {
			return mrb.StrNew(f.Name())
		}
	}
	return p
}

// size: of the open stream, or of the file once closed
func tmpSize(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if !tmpClosed(mrb, self) {
		if f, ok := tmpFile(mrb, self); ok {
			if err := gemIO.WbufFlush(mrb, self); err != nil { // as MRI's: flushes
				return mrb.RaiseError(err)
			}
			if st, err := f.Stat(); err == nil {
				return rt.Int64(st.Size())
			}
		}
	}
	st, err := os.Stat(mrb.String(mrb.GetIV(self, "@tmp_path")))
	if err != nil {
		return mrb.SysFail(err)
	}
	return rt.Int64(st.Size())
}

// unlink: the file goes (a missing one is fine); path is nil after
func tmpUnlink(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if mrb.GetIV(self, "@unlinked").Bool() {
		return mrb.NilValue()
	}
	p := mrb.GetIV(self, "@tmp_path")
	if !p.IsString() {
		return mrb.NilValue()
	}
	path := mrb.String(p)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		if errors.Is(err, os.ErrPermission) {
			return mrb.NilValue()
		}
		return mrb.SysFail(err)
	}
	tmpUntrack(mrb, path)
	rt.SetIV(mrb, self, "@unlinked", true)
	return mrb.TrueValue()
}

func tmpInspect(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	name := mrb.ClassName(mrb.ObjClass(self))
	path := mrb.String(tmpPath(mrb, self).Value())
	if tmpClosed(mrb, self) {
		return mrb.StrNew(fmt.Sprintf("#<%s:%s (closed)>", name, path))
	}
	return mrb.StrNew(fmt.Sprintf("#<%s:%s>", name, path))
}
