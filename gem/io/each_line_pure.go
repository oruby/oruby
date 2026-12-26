//go:build oruby_pure

package io

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"unicode/utf8"

	rt "github.com/oruby/oruby/rt"
)

// ioEachLine is IO#each_line(sep = $/, limit = nil, chomp: false) { |line| }:
// gets until the end, each line yielded. Without a block, an Enumerator of
// the same call (Kernel.__oruby_io_each_enum, io_methods.rb). cgo's comes
// from mruby-io's io.rb, which pure does not load.
func ioEachLine(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	block := mrb.GetArgsBlock()
	if block.IsNil() {
		return linesEnum(mrb, self, "each_line")
	}
	a := mrb.GetArgs()
	how, err := lineArgsOf(mrb, a, mrb.KeywordArgs(), 0, "each_line")
	if err != nil {
		return mrb.RaiseError(err)
	}
	sr, err := ioReader(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}
	for {
		line, err := how.next(ioLines{sr})
		if err != nil {
			if errors.Is(err, io.EOF) {
				return self
			}
			return mrb.RaiseError(err)
		}
		countLine(mrb, self)
		if _, err := rt.Yield1(mrb, block, readStr(mrb, self, string(line))); err != nil {
			return mrb.RaiseError(err)
		}
	}
}

// linesEnum is the Enumerator of this call of meth on self.
func linesEnum(mrb *rt.MrbState, self rt.Value, meth string) rt.MrbValue {
	kw := mrb.GetArgsKw()
	args := WithoutKw(mrb.GetArgs(), mrb.KeywordArgs())
	if kw.IsNil() {
		kw = mrb.HashNew()
	}
	v, err := rt.Funcall(mrb, mrb.ModuleGet("Kernel").Value(), "__oruby_io_each_enum",
		self, mrb.SymbolValue(mrb.Intern(meth)), mrb.AryNewFromValues(args...), kw)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}

// WithoutKw is args without the keyword Hash GetArgs puts last.
func WithoutKw(args rt.RArgs, kwargs rt.RHash) rt.RArgs {
	if n := len(args); n > 0 && !kwargs.IsNil() && args[n-1] == kwargs.Value() {
		return args[:n-1]
	}
	return args
}

// readableCheck is the error for an IO that is closed or not open for
// reading, by the flags of its descriptor (a pipe has no mode here).
func readableCheck(mrb *rt.MrbState, self rt.Value) error {
	if _, err := ioReader(mrb, self); err != nil {
		return err
	}
	f, err := getFile(mrb, self)
	if err != nil {
		return nil
	}
	fl, ok := fdFlags(RawFd(f))
	if v := mrb.GetIV(self, "@__oruby_oflags"); !ok && v.IsInteger() {
		fl, ok = int(v.Int()), true
	}
	if ok && fl&(os.O_WRONLY|os.O_RDWR) == os.O_WRONLY {
		return rt.EError("IOError", "not opened for reading")
	}
	return nil
}

// lineArgs are the arguments of gets, readlines, each_line & co.
type lineArgs struct {
	sep   *string // nil: read everything
	limit int     // negative: none
	chomp bool
}

// lineArgsOf reads (sep = $/, limit = nil, chomp: false) from args, index on.
// A limit of 0 is an error for the methods that read until the end; who names
// them ("" for gets). Port of: io.c (prepare_getline_args) of MRI 4.1.
func lineArgsOf(mrb *rt.MrbState, args rt.RArgs, kwargs rt.RHash, index int, who string) (lineArgs, error) {
	args = WithoutKw(args, kwargs)
	how := lineArgs{limit: -1, chomp: kwargs.Get(mrb.SymbolValue(mrb.Intern("chomp"))).Bool()}
	sep, limit := mrb.GetGV("$/"), rt.Nil
	switch n := args.Len() - index; {
	case n > 2:
		return how, rt.EArgumentError("wrong number of arguments (given %d, expected 0..2)", n)
	case n == 2:
		sep, limit = args.Item(index), args.Item(index+1)
	case n == 1:
		if a := args.Item(index); a.IsNil() || a.IsString() || !a.IsInteger() && mrb.RespondTo(a, mrb.Intern("to_str")) {
			sep = a
		} else {
			limit = a
		}
	}
	if !sep.IsNil() {
		v, err := strArg(mrb, sep)
		if err != nil {
			return how, err
		}
		s := v.String()
		how.sep = &s
	}
	if !limit.IsNil() {
		n, err := offArg(mrb, limit)
		if err != nil {
			return how, err
		}
		if n == 0 && who != "" {
			return how, rt.EArgumentError("invalid limit: 0 for %s", who)
		}
		how.limit = int(n)
	}
	return how, nil
}

// lineReader is a lineSource that can give back what it read last.
type lineReader interface {
	lineSource
	ReadByte() (byte, error)
	Unread(b byte)
}

// ioLines is an IO's buffer as a lineReader.
type ioLines struct{ *streamReader }

func (r ioLines) Unread(b byte) { rbufUnread(r.mrb, r.self, []byte{b}) }

// next is the next line, io.EOF when there is none. Port of: io.c
// (rb_io_getline_0) of MRI 4.1.
func (how lineArgs) next(src lineReader) ([]byte, error) {
	if how.limit == 0 {
		return []byte{}, nil
	}
	var line []byte
	var err error
	sep := []byte("\n")
	paragraph := how.sep != nil && *how.sep == ""
	switch {
	case how.sep == nil && how.limit < 0:
		if line, err = src.ReadAll(); err == nil && len(line) == 0 {
			err = io.EOF
		}
		return line, err
	case how.sep == nil:
		line, err = src.ReadN(how.limit)
	case paragraph:
		if err = skipNewlines(src); err != nil {
			return nil, err
		}
		sep = []byte("\n\n")
		line, err = src.ReadUntil(sep, max(how.limit, 0))
	default:
		sep = []byte(*how.sep)
		line, err = src.ReadUntil(sep, max(how.limit, 0))
	}
	if err != nil {
		return nil, err
	}
	if how.limit > 0 && len(line) >= how.limit {
		line = wholeChar(src, line)
	}
	if how.sep == nil || !bytes.HasSuffix(line, sep) {
		return line, nil
	}
	if paragraph {
		if err := skipNewlines(src); err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
	}
	if how.chomp {
		line = line[:len(line)-len(sep)]
		if string(sep) == "\n" {
			line = bytes.TrimSuffix(line, []byte("\r"))
		}
	}
	return line, nil
}

func skipNewlines(src lineReader) error {
	for {
		b, err := src.ReadByte()
		if err != nil {
			return err
		}
		if b != '\n' {
			src.Unread(b)
			return nil
		}
	}
}

// wholeChar adds to line, cut by a limit, the rest of its last character.
func wholeChar(src lineReader, line []byte) []byte {
	at := len(line) - 1
	for at > 0 && at > len(line)-utf8.UTFMax && !utf8.RuneStart(line[at]) {
		at--
	}
	for !utf8.FullRune(line[at:]) {
		b, err := src.ReadByte()
		if err != nil {
			break
		}
		if utf8.RuneStart(b) {
			src.Unread(b)
			break
		}
		line = append(line, b)
	}
	return line
}

// countLine makes a line read the last one: #lineno and $. (MRI's
// rb_io_getline_1).
func countLine(mrb *rt.MrbState, self rt.Value) {
	no := 1
	if v := mrb.GetIV(self, "@lineno"); v.IsInteger() {
		no = int(v.Int()) + 1
	}
	setLineNo(mrb, self, no)
	mrb.GVSet(mrb.Intern("$."), rt.Int(no).Value())
}

// readLinePure is readLine: one line of the IO fd.
func readLinePure(mrb *rt.MrbState, fd rt.Value, args rt.RArgs, kwargs rt.RHash, index int) ([]byte, error) {
	how, err := lineArgsOf(mrb, args, kwargs, index, "")
	if err != nil {
		return nil, err
	}
	sr, err := ioReader(mrb, fd)
	if err != nil {
		return nil, err
	}
	return how.next(ioLines{sr})
}

// readlinesPure is IO#readlines.
func readlinesPure(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	how, err := lineArgsOf(mrb, mrb.GetArgs(), mrb.KeywordArgs(), 0, "readlines")
	if err != nil {
		return mrb.RaiseError(err)
	}
	sr, err := ioReader(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}
	lines := mrb.AryNew()
	for {
		line, err := how.next(ioLines{sr})
		if errors.Is(err, io.EOF) {
			return lines
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		countLine(mrb, self)
		rt.AryPush(mrb, lines.Value(), readStr(mrb, self, string(line)))
	}
}

// fileLines is a file opened by IO.readlines and IO.foreach as a lineReader.
type fileLines struct {
	*bufio.Reader
}

func (r fileLines) Unread(byte) { _ = r.UnreadByte() }

func (r fileLines) ReadAll() ([]byte, error) { return io.ReadAll(r.Reader) }

func (r fileLines) ReadN(n int) ([]byte, error) { return (&plainReader{r.Reader}).ReadN(n) }

func (r fileLines) ReadUntil(sep []byte, limit int) ([]byte, error) {
	if limit > 0 {
		return (&plainReader{r.Reader}).ReadUntil(sep, limit)
	}
	var line []byte
	for {
		part, err := r.ReadBytes(sep[len(sep)-1])
		line = append(line, part...)
		if errors.Is(err, io.EOF) && len(line) > 0 {
			return line, nil
		}
		if err != nil || bytes.HasSuffix(line, sep) {
			return line, err
		}
	}
}

// eachFileLine calls fn with the lines of the file args name first, as
// IO.foreach and IO.readlines (who) read them.
func eachFileLine(mrb *rt.MrbState, args rt.RArgs, kwargs rt.RHash, who string, fn func(line rt.Value) error) error {
	how, err := lineArgsOf(mrb, args, kwargs, 1, who)
	if err != nil {
		return err
	}
	enc, err := ReadEncOf(mrb, kwargs.Value())
	if err != nil {
		return err
	}
	f, err := openIO(mrb, args.Item(0), mrb.NilValue(), kwargs.Value())
	if err != nil {
		return openErr{err}
	}
	r, ok := f.(io.Reader)
	if !ok {
		return rt.EError("IOError", "IO object does not support reading")
	}
	if c, ok := f.(io.Closer); ok && args.Item(0).Type() != rt.MrbTTCData {
		defer c.Close()
	}
	if text := enc.text.chars(); text.on && args.Item(0).Type() != rt.MrbTTCData {
		r = &textSource{r: r, text: text}
	}
	src := fileLines{bufio.NewReader(r)}
	for no := 1; ; no++ {
		b, err := how.next(src)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return mapReadErr(err)
		}
		if no == 1 {
			b = enc.SkipBOM(b)
		}
		mrb.GVSet(mrb.Intern("$."), rt.Int(no).Value())
		line, err := enc.Apply(mrb, mrb.StrNew(string(b)).Value())
		if err == nil {
			err = fn(line)
		}
		if err != nil {
			return err
		}
	}
}

// openErr is a failure to open the file (raiseOpenErr names it).
type openErr struct{ error }

func raiseLinesErr(mrb *rt.MrbState, err error) rt.MrbValue {
	if o, ok := err.(openErr); ok {
		return raiseOpenErr(mrb, o.error)
	}
	return mrb.RaiseError(err)
}

func sReadlinesPure(mrb *rt.MrbState) rt.MrbValue {
	lines := mrb.AryNew()
	err := eachFileLine(mrb, mrb.GetArgs(), mrb.KeywordArgs(), "readlines", func(line rt.Value) error {
		rt.AryPush(mrb, lines.Value(), line)
		return nil
	})
	if err != nil {
		return raiseLinesErr(mrb, err)
	}
	return lines
}

func sForeachPure(mrb *rt.MrbState, block rt.Value) rt.MrbValue {
	err := eachFileLine(mrb, mrb.GetArgs(), rt.GetArgsKwHash(mrb), "foreach", func(line rt.Value) error {
		_, err := rt.Yield1(mrb, block, line)
		return err
	})
	if err != nil {
		return raiseLinesErr(mrb, err)
	}
	return mrb.NilValue()
}
