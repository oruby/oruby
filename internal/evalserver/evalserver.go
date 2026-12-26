// Package evalserver is the eval compiler of the pure runtime
// (pure.SubprocessEvalCompiler): `orubyc --eval-server` and the eval-only
// `oruby-evalc` both run Serve.
package evalserver

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/oruby/oruby"
)

// Serve runs a persistent length-prefixed binary RPC server over
// in and out (stdin/stdout) that compiles Ruby source strings into RITE
// bytecode (.mrb).
//
// Request frame:
//
//	[u32 BE srcLen][src bytes][u32 BE fileLen][file bytes][u32 BE line]
//
// When the high bit of srcLen is set, a length-prefixed JSON array of
// lexical scopes follows line.
//
// When bit 30 of srcLen is set, the request is a call into the Prism parser
// libmruby carries, for the pure runtime's Ruby::Prism and Ripper (pure has
// no C parser):
//
//	[u32 BE srcLen|1<<30][src bytes][u32 BE optsLen][opts bytes][u32 BE op][u32 BE arg]
//
// answered by the same response frame (see Prism).
// Response frame:
//
//	[1-byte status: 0=ok, 1=err][u32 BE payloadLen][payload bytes]
func Serve(mrb *oruby.MrbState, in io.Reader, out io.Writer) int {
	r := bufio.NewReader(in)
	w := bufio.NewWriter(out)
	var hdr4 [4]byte

	for {
		if _, err := io.ReadFull(r, hdr4[:]); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return 0
			}
			fmt.Fprintf(os.Stderr, "eval-server: read srcLen: %v\n", err)
			return 1
		}
		size := binary.BigEndian.Uint32(hdr4[:])
		scoped := size&(1<<31) != 0
		prism := size&(1<<30) != 0
		srcLen := size &^ (3 << 30)
		if srcLen > 64*1024*1024 {
			fmt.Fprintf(os.Stderr, "eval-server: src too large: %d\n", srcLen)
			return 1
		}
		src := make([]byte, srcLen)
		if srcLen > 0 {
			if _, err := io.ReadFull(r, src); err != nil {
				fmt.Fprintf(os.Stderr, "eval-server: read src: %v\n", err)
				return 1
			}
		}

		if prism {
			payload, err := readPrismRequest(mrb, r, src)
			if err != nil && payload == nil {
				fmt.Fprintf(os.Stderr, "eval-server: prism request: %v\n", err)
				return 1
			}
			if writeResponse(w, payload, err) != nil {
				return 1
			}
			continue
		}

		if _, err := io.ReadFull(r, hdr4[:]); err != nil {
			fmt.Fprintf(os.Stderr, "eval-server: read fileLen: %v\n", err)
			return 1
		}
		fileLen := binary.BigEndian.Uint32(hdr4[:])
		if fileLen > 1024*1024 {
			fmt.Fprintf(os.Stderr, "eval-server: filename too large: %d\n", fileLen)
			return 1
		}
		fileBytes := make([]byte, fileLen)
		if fileLen > 0 {
			if _, err := io.ReadFull(r, fileBytes); err != nil {
				fmt.Fprintf(os.Stderr, "eval-server: read file: %v\n", err)
				return 1
			}
		}

		if _, err := io.ReadFull(r, hdr4[:]); err != nil {
			fmt.Fprintf(os.Stderr, "eval-server: read line: %v\n", err)
			return 1
		}
		line := int(int32(binary.BigEndian.Uint32(hdr4[:])))
		if line == 0 {
			// 0 is no line to the compiler; ERB's source starts there with
			// a comment
			line = 1
			if first, rest, ok := bytes.Cut(src, []byte("\n")); ok && (len(first) == 0 ||
				first[0] == '#' && !bytes.Contains(first, []byte("literal"))) {
				src = rest
			}
		}
		filename := string(fileBytes)
		if filename == "" {
			filename = "(eval)"
		}

		var scopes [][]string
		var compileErr error
		if scoped {
			if _, err := io.ReadFull(r, hdr4[:]); err != nil {
				return 1
			}
			size := binary.BigEndian.Uint32(hdr4[:])
			if size > 1024*1024 {
				return 1
			}
			data := make([]byte, size)
			if _, err := io.ReadFull(r, data); err != nil {
				return 1
			}
			compileErr = json.Unmarshal(data, &scopes)
		}
		var payload []byte
		if compileErr == nil {
			payload, compileErr = Compile(mrb, src, filename, line, scopes)
		}
		if writeResponse(w, payload, compileErr) != nil {
			return 1
		}
	}
}

// writeResponse writes a response frame: payload, or err's message.
func writeResponse(w *bufio.Writer, payload []byte, err error) error {
	var status byte
	if err != nil {
		status = 1
		payload = []byte(err.Error())
	}
	if err := w.WriteByte(status); err != nil {
		return err
	}
	var hdr4 [4]byte
	binary.BigEndian.PutUint32(hdr4[:], uint32(len(payload)))
	if _, err := w.Write(hdr4[:]); err != nil {
		return err
	}
	if _, err := w.Write(payload); err != nil {
		return err
	}
	return w.Flush()
}

// readPrismRequest reads the rest of a Prism request and answers it. A read
// error comes back with a nil payload (the stream is lost); Prism's own with
// a non-nil one.
func readPrismRequest(mrb *oruby.MrbState, r io.Reader, src []byte) ([]byte, error) {
	var hdr4 [4]byte
	if _, err := io.ReadFull(r, hdr4[:]); err != nil {
		return nil, err
	}
	optsLen := binary.BigEndian.Uint32(hdr4[:])
	if optsLen > 1024*1024 {
		return nil, fmt.Errorf("options too large: %d", optsLen)
	}
	opts := make([]byte, optsLen)
	if _, err := io.ReadFull(r, opts); err != nil {
		return nil, err
	}
	var hdr8 [8]byte
	if _, err := io.ReadFull(r, hdr8[:]); err != nil {
		return nil, err
	}
	op := int(binary.BigEndian.Uint32(hdr8[:4]))
	arg := int(int32(binary.BigEndian.Uint32(hdr8[4:])))
	out, err := Prism(mrb, op, arg, src, opts)
	if err != nil {
		return []byte{}, err
	}
	return out, nil
}

// Prism ops: the Kernel.__oruby_prism_* functions of go-prism-serialize.c.
const (
	PrismSerialize = 0 // 0..3: __oruby_prism_serialize(op, src, opts): the bytes
	PrismSuccess   = 4 // __oruby_prism_success?(src, opts): 1 byte, 0 or 1
	PrismErrors    = 5 // __oruby_prism_errors(src, opts, arg): empty for nil, else level byte + text
	PrismQuery     = 6 // __oruby_prism_query(arg, src, opts = encoding name): 1 byte, int8
	PrismVersion   = 7 // __oruby_prism_version: the string
)

// Prism answers a Prism request with the Prism functions of libmruby.
func Prism(mrb *oruby.MrbState, op, arg int, src, opts []byte) ([]byte, error) {
	ai := mrb.GCArenaSave()
	defer mrb.GCArenaRestore(ai)
	k := mrb.KernelModule().Value()
	call := func(name oruby.MrbSym, args ...interface{}) (oruby.Value, error) {
		return mrb.Funcall(k, name, args...)
	}
	s, o := mrb.StrNew(string(src)), mrb.StrNew(string(opts))
	switch {
	case op <= 3:
		v, err := call(oruby.Sym___oruby_prism_serialize, op, s, o)
		if err != nil {
			return nil, err
		}
		return v.Bytes(), nil
	case op == PrismSuccess:
		v, err := call(oruby.SymQ___oruby_prism_success, s, o)
		if err != nil {
			return nil, err
		}
		if v.Bool() {
			return []byte{1}, nil
		}
		return []byte{0}, nil
	case op == PrismErrors:
		v, err := call(oruby.Sym___oruby_prism_errors, s, o, arg)
		if err != nil || v.IsNil() {
			return []byte{}, err
		}
		level := mrb.AryRef(v, 0).Int()
		return append([]byte{byte(int8(level))}, mrb.AryRef(v, 1).Bytes()...), nil
	case op == PrismQuery:
		v, err := call(oruby.Sym___oruby_prism_query, arg, s, string(opts))
		if err != nil {
			return nil, err
		}
		return []byte{byte(int8(v.Int()))}, nil
	case op == PrismVersion:
		v, err := call(oruby.Sym___oruby_prism_version)
		if err != nil {
			return nil, err
		}
		return v.Bytes(), nil
	}
	return nil, fmt.Errorf("unknown prism op %d", op)
}

// syntaxError is err, of compiling src, with the file and line of the first
// error in front, as SyntaxError#message has them.
func syntaxError(mrb *oruby.MrbState, c *oruby.MrbCcontext, src []byte, filename string, line int, err error) error {
	p, perr := mrb.ParseStringWith(string(src), c, &oruby.PreprocessOptions{Filename: filename})
	if perr != nil {
		mrb.ExcClear()
		return err
	}
	defer p.Free()
	if p.NErr() == 0 {
		return err
	}
	m := p.ErrorBuffer(0)
	return fmt.Errorf("%s:%d: %s", filename, line+m.LineNo-1, m.Message)
}

// Compile compiles src at filename:line, inside the lexical scopes given
// innermost first, into RITE bytecode with debug info.
func Compile(mrb *oruby.MrbState, src []byte, filename string, line int, scopes [][]string) ([]byte, error) {
	ai := mrb.GCArenaSave()
	defer mrb.GCArenaRestore(ai)

	c := mrb.MrbCcontextNew()
	defer c.Free()
	c.SetNoExec(true)
	c.SetCaptureErrors(true)
	c.Filename(filename)
	c.SetLineNo(line)
	if len(scopes) > 0 {
		upper, err := evalScopeProcs(mrb, scopes)
		if err != nil {
			return nil, err
		}
		c.SetUpper(upper)
	}

	if len(src) == 0 {
		src = []byte("nil")
	}
	procVal, err := c.LoadEvalBytes(src)
	if err != nil {
		mrb.ExcClear()
		return nil, syntaxError(mrb, c, src, filename, line, err)
	}
	if procVal.IsNil() || mrb.UndefP(procVal) {
		return nil, fmt.Errorf("syntax error in %s:%d", filename, line)
	}

	var buf bytes.Buffer
	st, dumpErr := mrb.DumpIrepBinary(mrb.RProc(procVal).IRep(), oruby.MrbDumpDebugInfo, &buf)
	if st != oruby.MrbDumpOK || dumpErr != nil {
		return nil, fmt.Errorf("dump irep failed (%d): %v", st, dumpErr)
	}
	return buf.Bytes(), nil
}

// evalScopeProcs reconstructs the caller's lexical register names for the
// parser and code generator. No stand-in scope is executed.
func evalScopeProcs(mrb *oruby.MrbState, scopes [][]string) (upper oruby.RProc, err error) {
	for i := len(scopes) - 1; i >= 0; i-- {
		names := scopes[i]
		var src strings.Builder
		for j := range names {
			fmt.Fprintf(&src, "slot%d=nil;", j)
		}
		src.WriteString("nil")
		c := mrb.MrbCcontextNew()
		c.SetNoExec(true)
		value, err := c.LoadBytes([]byte(src.String()))
		c.Free()
		if err != nil {
			return oruby.RProc{}, err
		}
		proc := mrb.RProc(value)
		irep := proc.IRep()
		if irep.NLocals() != len(names)+1 {
			return oruby.RProc{}, fmt.Errorf("eval scope has %d registers, expected %d", irep.NLocals(), len(names)+1)
		}
		for j, name := range names {
			var sym oruby.MrbSym
			if name != "" {
				sym = mrb.Intern(name)
			}
			irep.SetLv(j, sym)
		}
		if !upper.IsNil() {
			proc.FlagUnset(oruby.MrbProcScope)
			proc.SetUpper(upper)
		}
		upper = proc
	}
	return upper, nil
}
