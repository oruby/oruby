// Irep, the compiled scope, with its pool, catch table and debug info.
// Port of: include/mruby/irep.h, include/mruby/debug.h, src/debug.c

package pure

import (
	"math/big"
	"sync"
	"sync/atomic"
)

// PoolType is the type tag of a literal pool entry (irep.h irep_pool_type).
type PoolType uint8

const (
	PoolStr    PoolType = 0 // IREP_TT_STR
	PoolInt32  PoolType = 1 // IREP_TT_INT32
	PoolSStr   PoolType = 2 // IREP_TT_SSTR (static string; same as Str here)
	PoolInt64  PoolType = 3 // IREP_TT_INT64
	PoolFloat  PoolType = 5 // IREP_TT_FLOAT
	PoolBigint PoolType = 7 // IREP_TT_BIGINT
)

// PoolValue is one literal pool entry (mrb_irep_pool). Strings keep their
// bytes as written; a bigint keeps the dump encoding (len, base, digits)
// so that a load/dump round trip is byte exact.
type PoolValue struct {
	Type  PoolType
	Str   []byte  // PoolStr
	Int   int64   // PoolInt32, PoolInt64
	Float float64 // PoolFloat
	Big   []byte  // PoolBigint: raw "len base digits..." (len+2 bytes)
}

// BigInt decodes a PoolBigint entry (mrb_bint_new_str(s+2, len, base)).
func (p *PoolValue) BigInt() *big.Int {
	if p.Type != PoolBigint || len(p.Big) < 2 {
		return nil
	}
	n := int(p.Big[0])
	base := int(int8(p.Big[1]))
	neg := base < 0
	if neg {
		base = -base
	}
	digits := p.Big[2:]
	if n < len(digits) {
		digits = digits[:n]
	}
	z, ok := new(big.Int).SetString(string(digits), base)
	if !ok {
		return nil
	}
	if neg {
		z.Neg(z)
	}
	return z
}

// CatchType is the kind of a catch handler (enum mrb_catch_type).
type CatchType uint8

const (
	CatchRescue CatchType = 0
	CatchEnsure CatchType = 1
)

// CatchHandler is one entry of an irep's catch handler table
// (struct mrb_irep_catch_handler), which the .mrb stores after the iseq.
type CatchHandler struct {
	Type   CatchType
	Begin  uint32 // first pc the handler covers
	End    uint32 // pc past the covered range
	Target uint32 // where to jump
}

// DebugLineType is the encoding of a debug line table (mrb_debug_line_type).
type DebugLineType uint8

const (
	DebugLineAry DebugLineType = iota
	DebugLineFlatMap
	DebugLinePackedMap
)

// DebugLine is one flat-map entry (mrb_irep_debug_info_line).
type DebugLine struct {
	StartPos uint32
	Line     uint16
}

// DebugFile is the line info of one file within an irep
// (mrb_irep_debug_info_file).
type DebugFile struct {
	StartPos  uint32
	Filename  string
	LineType  DebugLineType
	Ary       []uint16    // DebugLineAry
	FlatMap   []DebugLine // DebugLineFlatMap
	PackedMap []byte      // DebugLinePackedMap (varint pc delta, line delta)
}

// DebugInfo is mrb_irep_debug_info.
type DebugInfo struct {
	PCCount uint32
	Files   []DebugFile
}

type lazyDebugSection struct {
	once         sync.Once
	root         *Irep
	sec          []byte
	relocateFrom string
	relocateTo   string
}

// Irep is a compiled scope: method, block, class body or top level
// (struct mrb_irep). Symbols are interned in the State (or SharedRuntime)
// that loaded it. Immutable once published to a SharedRuntime.
type Irep struct {
	Nlocals uint16
	Nregs   uint16
	Flags   uint8
	Iseq    []byte
	Catch   []CatchHandler
	Pool    []PoolValue
	Syms    []MrbSym // 0 for a null symbol
	Reps    []*Irep
	Lv      []MrbSym // local variable names, len Nlocals-1 (nil when absent)
	Debug   *DebugInfo

	lazyDebug *lazyDebugSection

	// aotBody is the method body compiled to Go that OP_DEF defines in
	// place of this irep (AotRunVMMethods)
	aotBody *aotVMBody

	// id is a dense 1-based identifier for per-MrbState execution state
	// (mrb.irepCodes[id], mrb.irepGCGen[id]). Assigned before publication
	// when shared, or lazily on first decode/GC when private.
	id uint32

	// sharedCode holds the immutable decoded instruction stream, shared
	// across all MrbState workers in a SharedRuntime.
	decodeMu   sync.Mutex
	sharedCode atomic.Pointer[decodedCode]
}

func (ir *Irep) ensureDebug() {
	if ir == nil || ir.lazyDebug == nil {
		return
	}
	ld := ir.lazyDebug
	ld.once.Do(func() {
		if ld.sec != nil {
			_ = readSectionDebug(ld.sec, ld.root)
			if ld.relocateFrom != "" {
				relocateDebugFiles(ld.root, ld.relocateFrom, ld.relocateTo)
			}
		}
	})
}

func relocateDebugFiles(ir *Irep, from, to string) {
	if ir == nil {
		return
	}
	if ir.Debug != nil {
		for i := range ir.Debug.Files {
			f := &ir.Debug.Files[i]
			if f.Filename == from {
				f.Filename = to
			}
		}
	}
	for _, c := range ir.Reps {
		relocateDebugFiles(c, from, to)
	}
}

// Line returns the source line of the instruction at pc, or -1
// (mrb_debug_get_line).
func (ir *Irep) Line(pc int) int {
	ir.ensureDebug()
	f := ir.debugFile(pc)
	if f == nil {
		return -1
	}
	switch f.LineType {
	case DebugLinePackedMap:
		p := f.PackedMap
		pos, line := uint32(0), uint32(0)
		for len(p) > 0 {
			d, n := packedIntDecode(p)
			p = p[n:]
			pos += d
			ld, n2 := packedIntDecode(p)
			p = p[n2:]
			if uint32(pc) < pos {
				break
			}
			line += ld
		}
		return int(line)
	case DebugLineAry:
		i := uint32(pc) - f.StartPos
		if int(i) < len(f.Ary) {
			return int(f.Ary[i])
		}
	case DebugLineFlatMap:
		line := -1
		for _, e := range f.FlatMap {
			if e.StartPos > uint32(pc) {
				break
			}
			line = int(e.Line)
		}
		return line
	}
	return -1
}

// Filename returns the source line's file of the instruction at pc, or "".
func (ir *Irep) Filename(pc int) string {
	if f := ir.debugFile(pc); f != nil {
		return f.Filename
	}
	return ""
}

// FirstFilename returns the first filename in debug info without decoding line tables.
func (ir *Irep) FirstFilename() string {
	if ir == nil {
		return ""
	}
	if ir.lazyDebug != nil {
		if ir.lazyDebug.relocateTo != "" {
			return ir.lazyDebug.relocateTo
		}
		return debugFirstFilename(ir.lazyDebug.sec)
	}
	if ir.Debug != nil {
		return ir.Filename(0)
	}
	return ""
}

func (ir *Irep) debugFile(pc int) *DebugFile {
	ir.ensureDebug()
	if ir == nil || ir.Debug == nil || len(ir.Debug.Files) == 0 || pc < 0 || pc >= len(ir.Iseq) {
		return nil
	}
	files := ir.Debug.Files
	if len(files) == 1 {
		return &files[0]
	}
	// files are ordered by start position; take the last one at or below pc
	var f *DebugFile
	for i := range files {
		if files[i].StartPos > uint32(pc) {
			break
		}
		f = &files[i]
	}
	if f == nil {
		f = &files[0]
	}
	return f
}

// packedIntDecode reads a little-endian base-128 varint
// (mrb_packed_int_decode).
func packedIntDecode(p []byte) (uint32, int) {
	var n uint32
	i, shift := 0, uint(0)
	for {
		if i >= len(p) {
			break
		}
		n |= uint32(p[i]&0x7f) << shift
		i++
		shift += 7
		if shift >= 32 || p[i-1]&0x80 == 0 {
			break
		}
	}
	return n, i
}
