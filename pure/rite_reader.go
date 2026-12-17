// Reading RITE (.mrb) binaries.
// Port of: src/load.c, include/mruby/dump.h

package pure

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// RITE binary format constants (dump.h).
const (
	RiteBinaryIdent    = "RITE"
	RiteBinaryMajorVer = "04"
	RiteBinaryMinorVer = "00"
	RiteCompilerName   = "MATZ"
	RiteCompilerVer    = "0000"
	RiteVMVer          = "0400"
	RiteBinaryEOF      = "END\x00"
	RiteSectionIrep    = "IREP"
	RiteSectionDebug   = "DBG\x00"
	RiteSectionLv      = "LVAR"

	riteBinaryHeaderSize = 20 // ident(4) major(2) minor(2) size(4) compiler(4) version(4)
	riteSectionHeaderSz  = 8  // ident(4) size(4)
	riteIrepHeaderSize   = 12 // section header + rite_version(4)
	catchHandlerSize     = 13 // type(1) begin(4) end(4) target(4)
	nullSymLen           = 0xFFFF
	lvNullMark           = 0xFFFF
)

// Load errors (MRB_DUMP_* codes).
var (
	ErrInvalidHeader = errors.New("mruby bytecode: invalid file header")
	ErrReadFault     = errors.New("mruby bytecode: truncated or corrupt data")
	ErrInvalidIrep   = errors.New("mruby bytecode: invalid irep")
)

// RiteHeader is the binary header of a .mrb (struct rite_binary_header).
type RiteHeader struct {
	MajorVersion    string
	MinorVersion    string
	BinarySize      uint32
	CompilerName    string
	CompilerVersion string
}

// Interner is what the loader needs from a State: symbol interning.
type Interner interface {
	Intern(name string) MrbSym
	Name(sym MrbSym) string
}

// LoadedBinary is a read .mrb: its header and its top-level irep.
type LoadedBinary struct {
	Header RiteHeader
	Irep   *Irep
}

// ReadIrep parses a RITE binary (mrb_read_irep_buf). Symbols are interned in
// syms. The returned irep does not alias bin.
func ReadIrep(syms Interner, bin []byte) (*LoadedBinary, error) {
	if len(bin) < riteBinaryHeaderSize {
		return nil, ErrReadFault
	}
	if string(bin[0:4]) != RiteBinaryIdent {
		return nil, ErrInvalidHeader
	}
	// a different major version is incompatible; an older minor is accepted
	if string(bin[4:6]) != RiteBinaryMajorVer || string(bin[6:8]) > RiteBinaryMinorVer {
		return nil, ErrInvalidHeader
	}
	h := RiteHeader{
		MajorVersion:    string(bin[4:6]),
		MinorVersion:    string(bin[6:8]),
		BinarySize:      be32(bin[8:]),
		CompilerName:    string(bin[12:16]),
		CompilerVersion: string(bin[16:20]),
	}
	size := int(h.BinarySize)
	if size < riteBinaryHeaderSize || len(bin) < size {
		return nil, ErrReadFault
	}
	r := &LoadedBinary{Header: h}
	b := bin[riteBinaryHeaderSize:size]
	for len(b) > riteSectionHeaderSz {
		ident := string(b[0:4])
		ssize := int(be32(b[4:]))
		if ssize < riteSectionHeaderSz || ssize > len(b) {
			return nil, ErrReadFault
		}
		sec := b[:ssize]
		switch ident {
		case RiteSectionIrep:
			if ssize < riteIrepHeaderSize {
				return nil, ErrReadFault
			}
			rd := &reader{b: sec, pos: riteIrepHeaderSize, syms: syms}
			ir, err := rd.irepRecord()
			if err != nil {
				return nil, err
			}
			r.Irep = ir
		case RiteSectionDebug:
			if r.Irep == nil {
				return nil, ErrInvalidIrep
			}
			attachLazyDebug(r.Irep, &lazyDebugSection{root: r.Irep, sec: sec})
		case RiteSectionLv:
			if r.Irep == nil {
				return nil, ErrInvalidIrep
			}
			if err := readSectionLv(syms, sec, r.Irep); err != nil {
				return nil, err
			}
		case RiteBinaryEOF:
		default:
			// load.c stops at an unknown section
			return r, nil
		}
		b = b[ssize:]
	}
	if r.Irep == nil {
		return nil, ErrInvalidIrep
	}
	return r, nil
}

type reader struct {
	b    []byte
	pos  int
	syms Interner
	err  error
}

func (r *reader) need(n int) bool {
	if r.err != nil {
		return false
	}
	if n < 0 || r.pos+n > len(r.b) {
		r.err = ErrReadFault
		return false
	}
	return true
}

func (r *reader) u8() uint8 {
	if !r.need(1) {
		return 0
	}
	v := r.b[r.pos]
	r.pos++
	return v
}

func (r *reader) u16() uint16 {
	if !r.need(2) {
		return 0
	}
	v := binary.BigEndian.Uint16(r.b[r.pos:])
	r.pos += 2
	return v
}

func (r *reader) u32() uint32 {
	if !r.need(4) {
		return 0
	}
	v := binary.BigEndian.Uint32(r.b[r.pos:])
	r.pos += 4
	return v
}

func (r *reader) bytes(n int) []byte {
	if !r.need(n) {
		return nil
	}
	v := bytes.Clone(r.b[r.pos : r.pos+n])
	r.pos += n
	return v
}

func (r *reader) bytesSlice(n int) []byte {
	if !r.need(n) {
		return nil
	}
	v := r.b[r.pos : r.pos+n : r.pos+n]
	r.pos += n
	return v
}

// irepRecord reads one irep and, recursively, its children
// (read_irep_record / read_irep_record_1).
func (r *reader) irepRecord() (*Irep, error) {
	ir := &Irep{}
	r.u32() // record size
	ir.Nlocals = r.u16()
	ir.Nregs = r.u16()
	rlen := r.u16()
	clen := r.u16()
	ilen := r.u32()
	if r.err != nil {
		return nil, r.err
	}
	if ir.Nlocals > ir.Nregs {
		return nil, ErrInvalidIrep
	}
	if ilen > 0 {
		ir.Iseq = r.bytesSlice(int(ilen))
		if clen > 0 {
			ir.Catch = make([]CatchHandler, clen)
			for i := range ir.Catch {
				ir.Catch[i] = CatchHandler{
					Type:   CatchType(r.u8()),
					Begin:  r.u32(),
					End:    r.u32(),
					Target: r.u32(),
				}
			}
		}
	}

	// pool
	plen := int(r.u16())
	if r.err != nil {
		return nil, r.err
	}
	if plen > 0 {
		ir.Pool = make([]PoolValue, plen)
	}
	for i := 0; i < plen; i++ {
		tt := PoolType(r.u8())
		p := &ir.Pool[i]
		switch tt {
		case PoolInt32:
			// load.c widens to INT64 on 64-bit builds; dump narrows it back
			p.Type = PoolInt64
			p.Int = int64(int32(r.u32()))
		case PoolInt64:
			hi := uint64(r.u32())
			lo := uint64(r.u32())
			p.Type, p.Int = PoolInt64, int64(hi<<32|lo)
		case PoolBigint:
			if !r.need(1) {
				return nil, r.err
			}
			n := int(r.b[r.pos]) + 2
			p.Type, p.Big = PoolBigint, r.bytesSlice(n)
		case PoolFloat:
			if !r.need(8) {
				return nil, r.err
			}
			p.Type = PoolFloat
			p.Float = math.Float64frombits(binary.LittleEndian.Uint64(r.b[r.pos:]))
			r.pos += 8
		case PoolStr:
			n := int(r.u16())
			s := r.bytesSlice(n + 1) // with the NUL
			if s != nil {
				s = s[:n:n]
			}
			p.Type, p.Str = PoolStr, s
		default:
			return nil, ErrInvalidIrep
		}
		if r.err != nil {
			return nil, r.err
		}
	}

	// syms
	slen := int(r.u16())
	if slen > 0 {
		ir.Syms = make([]MrbSym, slen)
	}
	for i := 0; i < slen; i++ {
		n := r.u16()
		if r.err != nil {
			return nil, r.err
		}
		if n == nullSymLen {
			continue
		}
		if !r.need(int(n) + 1) {
			return nil, r.err
		}
		ir.Syms[i] = r.syms.Intern(string(r.b[r.pos : r.pos+int(n)]))
		r.pos += int(n) + 1
	}
	if r.err != nil {
		return nil, r.err
	}

	if rlen > 0 {
		ir.Reps = make([]*Irep, rlen)
		for i := range ir.Reps {
			c, err := r.irepRecord()
			if err != nil {
				return nil, err
			}
			ir.Reps[i] = c
		}
	}
	return ir, nil
}

func debugFirstFilename(sec []byte) string {
	r := &reader{b: sec, pos: riteSectionHeaderSz}
	n := int(r.u16())
	if r.err != nil || n == 0 {
		return ""
	}
	l := int(r.u16())
	if r.err != nil || !r.need(l) {
		return ""
	}
	return string(r.b[r.pos : r.pos+l])
}

func attachLazyDebug(ir *Irep, ld *lazyDebugSection) {
	if ir == nil {
		return
	}
	ir.lazyDebug = ld
	for _, c := range ir.Reps {
		attachLazyDebug(c, ld)
	}
}

func readSectionDebug(sec []byte, top *Irep) error {
	r := &reader{b: sec, pos: riteSectionHeaderSz}
	n := int(r.u16())
	filenames := make([]string, 0, n)
	for i := 0; i < n; i++ {
		l := int(r.u16())
		if !r.need(l) {
			return ErrReadFault
		}
		filenames = append(filenames, string(r.b[r.pos:r.pos+l]))
		r.pos += l
	}
	if r.err != nil {
		return r.err
	}
	if err := r.debugRecord(top, filenames); err != nil {
		return err
	}
	if r.pos != int(be32(sec[4:])) {
		return ErrReadFault
	}
	return nil
}

func (r *reader) debugRecord(ir *Irep, filenames []string) error {
	if ir.Debug != nil {
		return ErrInvalidIrep
	}
	start := r.pos
	d := &DebugInfo{PCCount: uint32(len(ir.Iseq))}
	ir.Debug = d
	recordSize := int(r.u32())
	flen := int(r.u16())
	if flen > 0 {
		d.Files = make([]DebugFile, flen)
	}
	for i := 0; i < flen; i++ {
		f := &d.Files[i]
		f.StartPos = r.u32()
		fi := int(r.u16())
		cnt := int(r.u32())
		f.LineType = DebugLineType(r.u8())
		if r.err != nil {
			return r.err
		}
		if fi >= len(filenames) {
			return ErrReadFault
		}
		f.Filename = filenames[fi]
		switch f.LineType {
		case DebugLineAry:
			if !r.need(cnt * 2) {
				return ErrReadFault
			}
			f.Ary = make([]uint16, cnt)
			for j := range f.Ary {
				f.Ary[j] = r.u16()
			}
		case DebugLineFlatMap:
			if !r.need(cnt * 6) {
				return ErrReadFault
			}
			f.FlatMap = make([]DebugLine, cnt)
			for j := range f.FlatMap {
				f.FlatMap[j] = DebugLine{StartPos: r.u32(), Line: r.u16()}
			}
		case DebugLinePackedMap:
			f.PackedMap = r.bytesSlice(cnt)
		default:
			return ErrReadFault
		}
		if r.err != nil {
			return r.err
		}
	}
	if r.pos-start != recordSize {
		return ErrReadFault
	}
	for _, c := range ir.Reps {
		if err := r.debugRecord(c, filenames); err != nil {
			return err
		}
	}
	return nil
}

func readSectionLv(syms Interner, sec []byte, top *Irep) error {
	r := &reader{b: sec, pos: riteSectionHeaderSz}
	n := int(r.u32())
	if r.err != nil || n > (len(sec)-r.pos)/2 {
		return ErrReadFault
	}
	names := make([]MrbSym, n)
	for i := range names {
		l := int(r.u16())
		if !r.need(l) {
			return ErrReadFault
		}
		names[i] = syms.Intern(string(r.b[r.pos : r.pos+l]))
		r.pos += l
	}
	if err := r.lvRecord(top, names); err != nil {
		return err
	}
	if r.pos != int(be32(sec[4:])) {
		return ErrReadFault
	}
	return nil
}

func (r *reader) lvRecord(ir *Irep, names []MrbSym) error {
	if ir.Nlocals == 0 {
		return ErrInvalidIrep
	}
	ir.Lv = make([]MrbSym, ir.Nlocals-1)
	for i := range ir.Lv {
		idx := r.u16()
		if r.err != nil {
			return r.err
		}
		if idx == lvNullMark {
			continue
		}
		if int(idx) >= len(names) {
			return ErrReadFault
		}
		ir.Lv[i] = names[idx]
	}
	for _, c := range ir.Reps {
		if err := r.lvRecord(c, names); err != nil {
			return err
		}
	}
	return nil
}

func be32(b []byte) uint32 { return binary.BigEndian.Uint32(b) }

// String describes the header, as "RITE0400 MATZ0000 (N bytes)".
func (h RiteHeader) String() string {
	return fmt.Sprintf("RITE%s%s %s%s (%d bytes)", h.MajorVersion, h.MinorVersion,
		h.CompilerName, h.CompilerVersion, h.BinarySize)
}
