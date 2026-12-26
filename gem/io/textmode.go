package io

import (
	"bytes"
	"errors"
	"io"
	"os"
	"runtime"
	"strings"

	rt "github.com/oruby/oruby/rt"
)

// Windows text mode on pure: a file not opened as binary has "\r\n" read as
// "\n" and "\n" written as "\r\n". With cgo, core_ext's Ruby does it
// (33_io_encoding.rb).
//
// The read buffer (rbuf.go) keeps the file's own bytes, so positions stay
// exact; what takes text out of it converts. As in MRI there, #read(length),
// #pread and IO.copy_stream give the file's own bytes.

// TextMode turns the conversion on: on Windows, and in tests.
var TextMode = rt.Pure && runtime.GOOS == "windows"

// textBits is how a stream converts, kept in its @__wintext (none: binary).
type textBits uint8

const (
	// textFile: as the C runtime's text mode. "\r\n" is read as "\n" and
	// Ctrl-Z ends the file; "\n" is written as "\r\n".
	textFile textBits = 1 << iota
	// textUniversal: what reads characters and lines takes a "\r" alone as
	// "\n" too, and Ctrl-Z is a character. MRI does so for "rt", for a
	// conversion between encodings, and once any option is given.
	textUniversal
	// textWriteLF: write "\n" as it is (newline: :lf, :universal).
	textWriteLF
	// textReadRaw: characters and lines are read as they are (newline: :lf).
	textReadRaw
)

// TextPipe is a pipe's text mode: it converts only what is read as text.
const TextPipe = textUniversal

// textModeOf is the text mode of a stream opened with mode (a String,
// Integer or nil) and opts (a Hash or nil).
func textModeOf(mrb *rt.MrbState, mode, opts rt.Value) textBits {
	opt := func(name string) rt.Value {
		if !opts.IsHash() {
			return rt.Nil
		}
		return mrb.HashFetch(opts, mrb.SymbolValue(mrb.Intern(name)), mrb.NilValue())
	}
	const binary = 0x8000 // File::BINARY
	bits := textFile
	if mode.IsNil() {
		mode = opt("mode")
	}
	if mode.IsString() {
		access, codes, _ := strings.Cut(mode.String(), ":")
		if strings.Contains(access, "b") {
			return 0
		}
		if _, internal, _ := strings.Cut(codes, ":"); strings.Contains(access, "t") || internal != "" && internal != "-" {
			bits |= textUniversal
		}
	}
	for _, v := range []rt.Value{mode, opt("flags")} {
		if v.IsInteger() && v.Int()&binary != 0 {
			return 0
		}
	}
	if opt("binmode").Type() == rt.MrbTTTrue {
		return 0
	}
	if opts.IsHash() {
		// any other option makes MRI convert itself
		n := mrb.HashSize(opts)
		for _, name := range []string{"mode", "flags", "perm"} {
			if mrb.HashKeyP(opts, mrb.SymbolValue(mrb.Intern(name))) {
				n--
			}
		}
		if enc := mrb.SymbolValue(mrb.Intern("encoding")); mrb.HashKeyP(opts, enc) && opt("encoding").IsNil() {
			n--
		}
		if n > 0 {
			bits |= textUniversal
		}
	}
	newline := ""
	if v := opt("newline"); v.Type() == rt.MrbTTSymbol {
		newline = mrb.SymName(v.Symbol())
	}
	switch {
	case newline == "universal" || opt("universal_newline").Bool():
		return textFile | textUniversal | textWriteLF
	case newline == "lf" || opt("lf_newline").Bool():
		return textFile | textReadRaw | textWriteLF
	case newline == "crlf" || opt("crlf_newline").Bool():
		return textFile
	}
	return bits
}

// InitTextMode gives self, just opened on stream, its text mode. A pipe has
// that of a pipe, a socket none.
func InitTextMode(mrb *rt.MrbState, self rt.Value, stream interface{}, mode, opts rt.Value) {
	if !TextMode {
		return
	}
	bits := textModeOf(mrb, mode, opts)
	if f, ok := stream.(*os.File); ok && bits != 0 {
		if isSocketFile(f) {
			bits = 0
		} else if st, err := f.Stat(); err == nil && st.Mode()&os.ModeNamedPipe != 0 {
			bits = TextPipe
		}
	}
	SetTextMode(mrb, self, bits)
}

// SetTextMode sets self's text mode; 0 is binary.
func SetTextMode(mrb *rt.MrbState, self rt.Value, bits textBits) {
	if !TextMode {
		return
	}
	v := rt.Nil
	if bits != 0 {
		v = rt.Int(int(bits)).Value()
	}
	_ = mrb.IVSet(self, ioSymsOf(mrb).conv[3], v)
}

// CopyTextMode gives self the text mode of other (reopen).
func CopyTextMode(mrb *rt.MrbState, self, other rt.Value) {
	SetTextMode(mrb, self, textModeSet(mrb, other))
}

// InitStdTextMode: the standard streams are text.
func InitStdTextMode(mrb *rt.MrbState, stdin, stdout, stderr rt.Value) {
	if !TextMode {
		return
	}
	in := textFile | textUniversal
	if st, err := os.Stdin.Stat(); err == nil && st.Mode()&os.ModeNamedPipe != 0 {
		in = TextPipe
	}
	SetTextMode(mrb, stdin, in)
	SetTextMode(mrb, stdout, textFile)
	SetTextMode(mrb, stderr, textFile)
}

func textModeSet(mrb *rt.MrbState, self rt.Value) textBits {
	if !TextMode {
		return 0
	}
	if v := mrb.IVGet(self, ioSymsOf(mrb).conv[3]); v.IsInteger() {
		return textBits(v.Int())
	}
	return 0
}

// newlines is how bytes read become text.
type newlines struct {
	on    bool // "\r\n" is "\n"
	cr    bool // and "\r" alone
	ctrlZ bool // Ctrl-Z is the end
}

// chars is for what reads characters and lines, bytes for the rest.
func (b textBits) chars() newlines {
	if b&textReadRaw != 0 {
		return newlines{}
	}
	uni := b&textUniversal != 0
	return newlines{on: b != 0, cr: uni, ctrlZ: b&textFile != 0 && !uni}
}

func (b textBits) bytes() newlines { return newlines{on: b&textFile != 0, ctrlZ: b&textFile != 0} }

const ctrlZ = 0x1A

// add converts v onto out up to and including sep, or to limit bytes
// (limit > 0). used is how much of v that took: a last "\r" waits for more
// unless eof. done: sep, limit or the end (Ctrl-Z, which stays) is reached.
func (n newlines) add(out, v []byte, eof bool, sep []byte, limit int) (res []byte, used int, done bool) {
	for i := 0; i < len(v); {
		c, size := v[i], 1
		switch {
		case c == '\r':
			if i+1 == len(v) && !eof {
				return out, i, false
			}
			if i+1 < len(v) && v[i+1] == '\n' {
				c, size = '\n', 2
			} else if n.cr {
				c = '\n'
			}
		case c == ctrlZ && n.ctrlZ:
			return out, i, true
		}
		out = append(out, c)
		i += size
		if limit > 0 && len(out) >= limit || len(sep) > 0 && c == sep[len(sep)-1] && bytes.HasSuffix(out, sep) {
			return out, i, true
		}
	}
	return out, len(v), false
}

// all is b as text.
func (n newlines) all(b []byte) []byte {
	if !n.on || bytes.IndexByte(b, '\r') < 0 && (!n.ctrlZ || bytes.IndexByte(b, ctrlZ) < 0) {
		return b
	}
	out, _, _ := n.add(make([]byte, 0, len(b)), b, true, nil, 0)
	return out
}

// readText is ReadUntil, ReadN and ReadByte of a stream in text mode.
func (s *streamReader) readText(sep []byte, limit int) ([]byte, error) {
	var out []byte
	eof := false
	for {
		v := rbufView(s.mrb, s.self)
		if len(v) > 0 {
			var used int
			var done bool
			out, used, done = s.text.add(out, v, eof, sep, limit)
			rbufTake(s.mrb, s.self, used)
			if done {
				break
			}
		}
		if eof {
			break
		}
		more, err := s.fill()
		if err != nil {
			if len(out) > 0 {
				return out, nil
			}
			return nil, err
		}
		eof = !more
	}
	if len(out) == 0 {
		return nil, io.EOF
	}
	return out, nil
}

// partialText is one read of n bytes of a file in text mode (readpartial,
// sysread). A "\r" cut from its "\n" is left out: the "\n" comes next.
func (s *streamReader) partialText(n int) ([]byte, error) {
	var b, next []byte
	view := rbufView(s.mrb, s.self)
	buffered := len(view) > 0
	if buffered {
		b, next = view[:min(n, len(view))], view[min(n, len(view)):]
	} else {
		b = make([]byte, n)
		m, err := s.r.Read(b)
		if m == 0 {
			if err == nil || errors.Is(err, io.EOF) {
				return nil, io.EOF
			}
			return nil, mapReadErr(err)
		}
		b = b[:m]
	}
	take := len(b)
	if b[len(b)-1] == '\r' {
		if !buffered {
			next = make([]byte, 1)
			m, _ := s.r.Read(next)
			next = next[:m]
		}
		if f, ok := s.mrb.Data(s.self).(io.Seeker); ok && !buffered && len(next) > 0 && !(next[0] == '\n' && len(b) == 1) {
			_, _ = f.Seek(-1, io.SeekCurrent)
		}
		if len(next) > 0 && next[0] == '\n' {
			if len(b) == 1 {
				b, take = next[:1], 2
			} else {
				b = b[:len(b)-1]
			}
		}
	}
	out := append([]byte(nil), textFile.bytes().all(b)...)
	if buffered {
		rbufTake(s.mrb, s.self, take)
	}
	if len(out) == 0 {
		return nil, io.EOF
	}
	return out, nil
}

// textFileReader is the reader of self if it is a file in text mode.
func textFileReader(mrb *rt.MrbState, self rt.Value) *streamReader {
	if textModeSet(mrb, self)&textFile == 0 {
		return nil
	}
	sr, err := ioReader(mrb, self)
	if err != nil {
		return nil
	}
	return sr
}

// textWritten is b as a file in text mode gets it.
func textWritten(mrb *rt.MrbState, self rt.Value, b []byte) []byte {
	if textModeSet(mrb, self)&textFile == 0 {
		return b
	}
	return crlfBytes(b)
}

// textSource reads a whole file in text mode, for IO.foreach and readlines.
type textSource struct {
	r    io.Reader
	text newlines
	raw  []byte // read and not converted yet
	out  []byte // converted and not taken yet
	err  error
}

func (t *textSource) Read(p []byte) (int, error) {
	for len(t.out) == 0 {
		if t.err != nil {
			return 0, t.err
		}
		chunk := make([]byte, rbufChunk)
		n, err := t.r.Read(chunk)
		t.raw, t.err = append(t.raw, chunk[:n]...), err
		var used int
		var end bool
		t.out, used, end = t.text.add(nil, t.raw, err != nil, nil, 0)
		t.raw = t.raw[used:]
		if end {
			t.err = io.EOF
		}
	}
	n := copy(p, t.out)
	t.out = t.out[n:]
	return n, nil
}

// Text is b, a file read whole, as the text of it.
func (r ReadEnc) Text(b []byte) []byte { return r.text.chars().all(b) }

// WrittenText is b as IO.write writes it with opts. count is what the call
// returns when all is written: MRI counts the "\r" only if there is an
// encoding.
func WrittenText(mrb *rt.MrbState, opts rt.Value, b []byte) (text []byte, count int, err error) {
	if !TextMode {
		return b, len(b), nil
	}
	enc, err := ReadEncOf(mrb, opts)
	if err != nil {
		return nil, 0, err
	}
	text = b
	if enc.text&textFile != 0 && enc.text&textWriteLF == 0 {
		text = crlfBytes(b)
	}
	if enc.ext.IsNil() {
		return text, len(b), nil
	}
	return text, len(text), nil
}
