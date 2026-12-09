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
		srcLen := size &^ (1 << 31)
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
		line := int(binary.BigEndian.Uint32(hdr4[:]))
		if line <= 0 {
			line = 1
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
		var status byte
		if compileErr != nil {
			status = 1
			payload = []byte(compileErr.Error())
		}
		if err := w.WriteByte(status); err != nil {
			return 1
		}
		binary.BigEndian.PutUint32(hdr4[:], uint32(len(payload)))
		if _, err := w.Write(hdr4[:]); err != nil {
			return 1
		}
		if len(payload) > 0 {
			if _, err := w.Write(payload); err != nil {
				return 1
			}
		}
		if err := w.Flush(); err != nil {
			return 1
		}
	}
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
		return nil, err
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
