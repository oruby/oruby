// Writing RITE (.mrb) binaries, byte for byte as mruby does.
// Port of: src/dump.c

package pure

import (
	"encoding/binary"
	"math"
)

// Dump flags (dump.h MRB_DUMP_*).
const (
	DumpDebugInfo = 1
	DumpStatic    = 2
	DumpNoLvar    = 4
)

// DumpIrep writes ir as a RITE binary (mrb_dump_irep), section for section
// and byte for byte as mruby's dump.c: the IREP section, then DBG (with
// DumpDebugInfo, when every irep has debug info), then LVAR (unless
// DumpNoLvar), then END. compiler is the 8-byte compiler name+version of the
// header; "" writes mruby's "MATZ0000".
func DumpIrep(syms Interner, ir *Irep, flags int, compiler string) []byte {
	if len(compiler) != 8 {
		compiler = RiteCompilerName + RiteCompilerVer
	}
	w := &writer{syms: syms}
	w.buf = make([]byte, riteBinaryHeaderSize, 1024)

	// IREP section
	sec := len(w.buf)
	w.raw([]byte(RiteSectionIrep))
	w.u32(0)
	w.raw([]byte(RiteVMVer))
	w.irepRecord(ir)
	w.patch32(sec+4, uint32(len(w.buf)-sec))

	if flags&DumpDebugInfo != 0 && debugDefined(ir) {
		var files []string
		collectFilenames(ir, &files)
		sec = len(w.buf)
		w.raw([]byte(RiteSectionDebug))
		w.u32(0)
		w.u16(uint16(len(files)))
		for _, f := range files {
			w.u16(uint16(len(f)))
			w.raw([]byte(f))
		}
		w.debugRecord(ir, files)
		w.patch32(sec+4, uint32(len(w.buf)-sec))
	}

	if flags&DumpNoLvar == 0 && lvDefined(ir) {
		var names []MrbSym
		collectLvNames(ir, &names)
		sec = len(w.buf)
		w.raw([]byte(RiteSectionLv))
		w.u32(0)
		w.u32(uint32(len(names)))
		for _, s := range names {
			n := syms.Name(s)
			w.u16(uint16(len(n)))
			w.raw([]byte(n))
		}
		w.lvRecord(ir, names)
		w.patch32(sec+4, uint32(len(w.buf)-sec))
	}

	// footer
	w.raw([]byte(RiteBinaryEOF))
	w.u32(riteSectionHeaderSz)

	// header
	copy(w.buf[0:], RiteBinaryIdent)
	copy(w.buf[4:], RiteBinaryMajorVer)
	copy(w.buf[6:], RiteBinaryMinorVer)
	w.patch32(8, uint32(len(w.buf)))
	copy(w.buf[12:], compiler)
	return w.buf
}

type writer struct {
	buf  []byte
	syms Interner
}

func (w *writer) raw(b []byte) { w.buf = append(w.buf, b...) }

func (w *writer) u8(v uint8) { w.buf = append(w.buf, v) }

func (w *writer) u16(v uint16) { w.buf = binary.BigEndian.AppendUint16(w.buf, v) }

func (w *writer) u32(v uint32) { w.buf = binary.BigEndian.AppendUint32(w.buf, v) }

func (w *writer) patch32(at int, v uint32) {
	binary.BigEndian.PutUint32(w.buf[at:], v)
}

func (w *writer) irepRecord(ir *Irep) {
	start := len(w.buf)
	w.u32(0) // record size of this irep alone, patched below
	w.u16(ir.Nlocals)
	w.u16(ir.Nregs)
	w.u16(uint16(len(ir.Reps)))
	// iseq block
	w.u16(uint16(len(ir.Catch)))
	w.u32(uint32(len(ir.Iseq)))
	w.raw(ir.Iseq)
	for _, c := range ir.Catch {
		w.u8(uint8(c.Type))
		w.u32(c.Begin)
		w.u32(c.End)
		w.u32(c.Target)
	}
	// pool block
	w.u16(uint16(len(ir.Pool)))
	for i := range ir.Pool {
		p := &ir.Pool[i]
		switch p.Type {
		case PoolInt32, PoolInt64:
			if p.Int < math.MinInt32 || p.Int > math.MaxInt32 {
				w.u8(uint8(PoolInt64))
				w.u32(uint32(uint64(p.Int) >> 32))
				w.u32(uint32(p.Int))
			} else {
				w.u8(uint8(PoolInt32))
				w.u32(uint32(p.Int))
			}
		case PoolBigint:
			w.u8(uint8(PoolBigint))
			w.raw(p.Big)
		case PoolFloat:
			w.u8(uint8(PoolFloat))
			w.buf = binary.LittleEndian.AppendUint64(w.buf, math.Float64bits(p.Float))
		default:
			w.u8(uint8(PoolStr))
			w.u16(uint16(len(p.Str)))
			w.raw(p.Str)
			w.u8(0)
		}
	}
	// syms block
	w.u16(uint16(len(ir.Syms)))
	for _, s := range ir.Syms {
		if s == 0 {
			w.u16(nullSymLen)
			continue
		}
		n := w.syms.Name(s)
		w.u16(uint16(len(n)))
		w.raw([]byte(n))
		w.u8(0)
	}
	w.patch32(start, uint32(len(w.buf)-start))
	for _, c := range ir.Reps {
		w.irepRecord(c)
	}
}

func debugDefined(ir *Irep) bool {
	ir.ensureDebug()
	if ir.Debug == nil {
		return false
	}
	for _, c := range ir.Reps {
		if !debugDefined(c) {
			return false
		}
	}
	return true
}

func lvDefined(ir *Irep) bool {
	if ir.Lv != nil {
		return true
	}
	for _, c := range ir.Reps {
		if lvDefined(c) {
			return true
		}
	}
	return false
}

func collectFilenames(ir *Irep, files *[]string) {
	for i := range ir.Debug.Files {
		f := &ir.Debug.Files[i]
		found := false
		for _, x := range *files {
			if x == f.Filename {
				found = true
				break
			}
		}
		if !found {
			*files = append(*files, f.Filename)
		}
	}
	for _, c := range ir.Reps {
		collectFilenames(c, files)
	}
}

func collectLvNames(ir *Irep, names *[]MrbSym) {
	for _, s := range ir.Lv {
		if s == 0 {
			continue
		}
		found := false
		for _, x := range *names {
			if x == s {
				found = true
				break
			}
		}
		if !found {
			*names = append(*names, s)
		}
	}
	for _, c := range ir.Reps {
		collectLvNames(c, names)
	}
}

func (w *writer) debugRecord(ir *Irep, files []string) {
	start := len(w.buf)
	w.u32(0)
	w.u16(uint16(len(ir.Debug.Files)))
	for i := range ir.Debug.Files {
		f := &ir.Debug.Files[i]
		w.u32(f.StartPos)
		idx := 0
		for i, x := range files {
			if x == f.Filename {
				idx = i
				break
			}
		}
		w.u16(uint16(idx))
		switch f.LineType {
		case DebugLineAry:
			w.u32(uint32(len(f.Ary)))
			w.u8(uint8(f.LineType))
			for _, l := range f.Ary {
				w.u16(l)
			}
		case DebugLineFlatMap:
			w.u32(uint32(len(f.FlatMap)))
			w.u8(uint8(f.LineType))
			for _, e := range f.FlatMap {
				w.u32(e.StartPos)
				w.u16(e.Line)
			}
		default:
			w.u32(uint32(len(f.PackedMap)))
			w.u8(uint8(DebugLinePackedMap))
			w.raw(f.PackedMap)
		}
	}
	w.patch32(start, uint32(len(w.buf)-start))
	for _, c := range ir.Reps {
		w.debugRecord(c, files)
	}
}

func (w *writer) lvRecord(ir *Irep, names []MrbSym) {
	for i := 0; i+1 < int(ir.Nlocals); i++ {
		var s MrbSym
		if i < len(ir.Lv) {
			s = ir.Lv[i]
		}
		if s == 0 {
			w.u16(lvNullMark)
			continue
		}
		for j, x := range names {
			if x == s {
				w.u16(uint16(j))
				break
			}
		}
	}
	for _, c := range ir.Reps {
		w.lvRecord(c, names)
	}
}
