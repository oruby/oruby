package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"

	"github.com/oruby/oruby"
)

// runEvalServer runs a persistent length-prefixed binary RPC server over
// stdin/stdout that compiles Ruby source strings into RITE bytecode (.mrb).
//
// Request frame:
//
//	[u32 BE srcLen][src bytes][u32 BE fileLen][file bytes][u32 BE line]
//
// Response frame:
//
//	[1-byte status: 0=ok, 1=err][u32 BE payloadLen][payload bytes]
func runEvalServer(mrb *oruby.MrbState) int {
	r := bufio.NewReader(os.Stdin)
	w := bufio.NewWriter(os.Stdout)
	var hdr4 [4]byte

	for {
		if _, err := io.ReadFull(r, hdr4[:]); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return 0
			}
			fmt.Fprintf(os.Stderr, "orubyc --eval-server: read srcLen: %v\n", err)
			return 1
		}
		srcLen := binary.BigEndian.Uint32(hdr4[:])
		if srcLen > 64*1024*1024 {
			fmt.Fprintf(os.Stderr, "orubyc --eval-server: src too large: %d\n", srcLen)
			return 1
		}
		src := make([]byte, srcLen)
		if srcLen > 0 {
			if _, err := io.ReadFull(r, src); err != nil {
				fmt.Fprintf(os.Stderr, "orubyc --eval-server: read src: %v\n", err)
				return 1
			}
		}

		if _, err := io.ReadFull(r, hdr4[:]); err != nil {
			fmt.Fprintf(os.Stderr, "orubyc --eval-server: read fileLen: %v\n", err)
			return 1
		}
		fileLen := binary.BigEndian.Uint32(hdr4[:])
		if fileLen > 1024*1024 {
			fmt.Fprintf(os.Stderr, "orubyc --eval-server: filename too large: %d\n", fileLen)
			return 1
		}
		fileBytes := make([]byte, fileLen)
		if fileLen > 0 {
			if _, err := io.ReadFull(r, fileBytes); err != nil {
				fmt.Fprintf(os.Stderr, "orubyc --eval-server: read file: %v\n", err)
				return 1
			}
		}

		if _, err := io.ReadFull(r, hdr4[:]); err != nil {
			fmt.Fprintf(os.Stderr, "orubyc --eval-server: read line: %v\n", err)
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

		payload, compileErr := compileEvalBytes(mrb, src, filename, line)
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

func compileEvalBytes(mrb *oruby.MrbState, src []byte, filename string, line int) ([]byte, error) {
	ai := mrb.GCArenaSave()
	defer mrb.GCArenaRestore(ai)

	c := mrb.MrbCcontextNew()
	defer c.Free()
	c.SetNoExec(true)
	c.SetCaptureErrors(true)
	c.Filename(filename)
	c.SetLineNo(line)

	if len(src) == 0 {
		src = []byte("nil")
	}
	procVal, err := c.LoadBytes(src)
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
