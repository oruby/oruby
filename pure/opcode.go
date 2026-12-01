// Opcodes, operand formats and instruction decoding.
// Port of: include/mruby/ops.h, include/mruby/opcode.h

package pure

// Opcode is one RiteVM instruction (mruby/include/mruby/ops.h). The values
// are the bytecode's: their order must match ops.h exactly, which
// TestOpcodeTableMatchesOpsH checks against the submodule. Bytecode opcodes
// are bytes (0-255); values from 256 up are the interpreter's own decoded
// forms (code.go), which never appear in bytecode.
type Opcode uint16

// Operand formats (ops.h: Z, B, BB, BBB, BS, BSS, S, W).
type OperandFormat uint8

const (
	FmtZ   OperandFormat = iota // no operand
	FmtB                        // 8bit
	FmtBB                       // 8+8bit
	FmtBBB                      // 8+8+8bit
	FmtBS                       // 8+16bit
	FmtBSS                      // 8+16+16bit
	FmtS                        // 16bit
	FmtW                        // 24bit
)

const (
	OpNOP        Opcode = iota // no operation
	OpMOVE                     // R[a] = R[b]
	OpLOADL                    // R[a] = Pool[b]
	OpLOADI8                   // R[a] = mrb_int(b)
	OpLOADINEG                 // R[a] = mrb_int(-b)
	OpLOADI__1                 // R[a] = mrb_int(-1)
	OpLOADI_0                  // R[a] = mrb_int(0)
	OpLOADI_1                  // R[a] = mrb_int(1)
	OpLOADI_2                  // R[a] = mrb_int(2)
	OpLOADI_3                  // R[a] = mrb_int(3)
	OpLOADI_4                  // R[a] = mrb_int(4)
	OpLOADI_5                  // R[a] = mrb_int(5)
	OpLOADI_6                  // R[a] = mrb_int(6)
	OpLOADI_7                  // R[a] = mrb_int(7)
	OpLOADI16                  // R[a] = mrb_int(b)
	OpLOADI32                  // R[a] = mrb_int((b<<16)+c)
	OpLOADSYM                  // R[a] = Syms[b]
	OpLOADNIL                  // R[a] = nil
	OpLOADSELF                 // R[a] = self
	OpLOADTRUE                 // R[a] = true
	OpLOADFALSE                // R[a] = false
	OpGETGV                    // R[a] = getglobal(Syms[b])
	OpSETGV                    // setglobal(Syms[b], R[a])
	OpGETSV                    // R[a] = Special[Syms[b]]
	OpSETSV                    // Special[Syms[b]] = R[a]
	OpGETIV                    // R[a] = ivget(Syms[b])
	OpSETIV                    // ivset(Syms[b],R[a])
	OpGETCV                    // R[a] = cvget(Syms[b])
	OpSETCV                    // cvset(Syms[b],R[a])
	OpGETCONST                 // R[a] = constget(Syms[b])
	OpSETCONST                 // constset(Syms[b],R[a])
	OpGETMCNST                 // R[a] = R[a]::Syms[b]
	OpSETMCNST                 // R[a+1]::Syms[b] = R[a]
	OpGETUPVAR                 // R[a] = uvget(b,c)
	OpSETUPVAR                 // uvset(b,c,R[a])
	OpGETIDX                   // R[a] = R[a][R[a+1]]
	OpGETIDX0                  // R[a] = R[b][0]; a+1 for method call
	OpSETIDX                   // R[a][R[a+1]] = R[a+2]
	OpJMP                      // pc+=a
	OpJMPIF                    // if R[a] pc+=b
	OpJMPNOT                   // if !R[a] pc+=b
	OpJMPNIL                   // if R[a]==nil pc+=b
	OpJMPUW                    // unwind_and_jump_to(a)
	OpEXCEPT                   // R[a] = exc
	OpRESCUE                   // R[b] = R[a].isa?(R[b])
	OpRAISEIF                  // raise(R[a]) if R[a]
	OpMATCHERR                 // raise NoMatchingPatternError unless R[a]
	OpSSEND                    // R[a] = self.send(Syms[b],R[a+1]..,R[a+n+1]:R[a+n+2]..) (c=n|k<<4)
	OpSSEND0                   // R[a] = self.send(Syms[b]) (no args)
	OpSSENDB                   // R[a] = self.send(Syms[b],R[a+1]..,R[a+n+1]:R[a+n+2]..,&R[a+n+2k+1])
	OpSEND                     // R[a] = R[a].send(Syms[b],R[a+1]..,R[a+n+1]:R[a+n+2]..) (c=n|k<<4)
	OpSEND0                    // R[a] = R[a].send(Syms[b]) (no args)
	OpSENDB                    // R[a] = R[a].send(Syms[b],R[a+1]..,R[a+n+1]:R[a+n+2]..,&R[a+n+2k+1])
	OpCALL                     // self.call(*, **, &) (tailcall)
	OpBLKCALL                  // R[a] = R[a].call(R[a+1],... ,R[a+b]); direct block call
	OpSUPER                    // R[a] = super(R[a+1],... ,R[a+b+1])
	OpARGARY                   // R[a] = argument array (16=m5:r1:m5:d1:lv4)
	OpENTER                    // arg setup according to flags (24=n1:m5:o5:r1:m5:k5:d1:b1)
	OpKEY_P                    // R[a] = kdict.key?(Syms[b])
	OpKEYEND                   // raise unless kdict.empty?
	OpKARG                     // R[a] = kdict[Syms[b]]; kdict.delete(Syms[b])
	OpRETURN                   // return R[a] (normal)
	OpRETURN_BLK               // return R[a] (in-block return)
	OpRETSELF                  // return self
	OpRETNIL                   // return nil
	OpRETTRUE                  // return true
	OpRETFALSE                 // return false
	OpBREAK                    // break R[a]
	OpBLKPUSH                  // R[a] = block (16=m5:r1:m5:d1:lv4)
	OpADD                      // R[a] = R[a]+R[a+1]
	OpADDI                     // R[a] = R[a]+mrb_int(b)
	OpSUB                      // R[a] = R[a]-R[a+1]
	OpSUBI                     // R[a] = R[a]-mrb_int(b)
	OpADDILV                   // R[a] = R[a]+mrb_int(c); R[b],R[b+1] for method call
	OpSUBILV                   // R[a] = R[a]-mrb_int(c); R[b],R[b+1] for method call
	OpMUL                      // R[a] = R[a]*R[a+1]
	OpDIV                      // R[a] = R[a]/R[a+1]
	OpEQ                       // R[a] = R[a]==R[a+1]
	OpLT                       // R[a] = R[a]<R[a+1]
	OpLE                       // R[a] = R[a]<=R[a+1]
	OpGT                       // R[a] = R[a]>R[a+1]
	OpGE                       // R[a] = R[a]>=R[a+1]
	OpARRAY                    // R[a] = ary_new(R[a],R[a+1]..R[a+b])
	OpARRAY2                   // R[a] = ary_new(R[b],R[b+1]..R[b+c])
	OpARYCAT                   // ary_cat(R[a],R[a+1])
	OpARYPUSH                  // ary_push(R[a],R[a+1]..R[a+b])
	OpARYSPLAT                 // R[a] = ary_splat(R[a])
	OpAREF                     // R[a] = R[b][c]
	OpASET                     // R[b][c] = R[a]
	OpAPOST                    // *R[a],R[a+1]..R[a+c] = R[a][b..]
	OpINTERN                   // R[a] = intern(R[a])
	OpSYMBOL                   // R[a] = intern(Pool[b])
	OpSTRING                   // R[a] = str_dup(Pool[b])
	OpSTRCAT                   // str_cat(R[a],R[a+1])
	OpHASH                     // R[a] = hash_new(R[a],R[a+1]..R[a+b*2-1])
	OpHASHADD                  // hash_push(R[a],R[a+1]..R[a+b*2])
	OpHASHCAT                  // R[a] = hash_cat(R[a],R[a+1])
	OpLAMBDA                   // R[a] = lambda(Irep[b],L_LAMBDA)
	OpBLOCK                    // R[a] = lambda(Irep[b],L_BLOCK)
	OpMETHOD                   // R[a] = lambda(Irep[b],L_METHOD)
	OpRANGE_INC                // R[a] = range_new(R[a],R[a+1],FALSE)
	OpRANGE_EXC                // R[a] = range_new(R[a],R[a+1],TRUE)
	OpOCLASS                   // R[a] = ::Object
	OpCLASS                    // R[a] = newclass(R[a],Syms[b],R[a+1])
	OpMODULE                   // R[a] = newmodule(R[a],Syms[b])
	OpEXEC                     // R[a] = blockexec(R[a],Irep[b])
	OpDEF                      // R[a].newmethod(Syms[b],R[a+1]); R[a] = Syms[b]
	OpTDEF                     // target_class.newmethod(Syms[b],Irep[c]); R[a] = Syms[b]
	OpSDEF                     // R[a].singleton_class.newmethod(Syms[b],Irep[c]); R[a] = Syms[b]
	OpALIAS                    // alias_method(target_class,Syms[a],Syms[b])
	OpUNDEF                    // undef_method(target_class,Syms[a])
	OpSCLASS                   // R[a] = R[a].singleton_class
	OpTCLASS                   // R[a] = target_class
	OpDEBUG                    // print a,b,c (oruby: tagged extension hook)
	OpERR                      // raise(LocalJumpError, Pool[a])
	OpEXT1                     // make 1st operand (a) 16bit
	OpEXT2                     // make 2nd operand (b) 16bit
	OpEXT3                     // make 1st and 2nd operands 16bit
	OpSTOP                     // stop VM

	// NumOpcodes is the number of mruby opcodes. Bytes from here up are free
	// for extensions (see OpInfo / RegisterOpcode in DESIGN.md).
	NumOpcodes
)

// OpInfo describes an opcode: its ops.h name and operand format.
type OpInfo struct {
	Name   string
	Format OperandFormat
}

// OpTable is ops.h as data, indexed by Opcode.
var OpTable = [NumOpcodes]OpInfo{
	{"NOP", FmtZ}, {"MOVE", FmtBB}, {"LOADL", FmtBB}, {"LOADI8", FmtBB},
	{"LOADINEG", FmtBB}, {"LOADI__1", FmtB}, {"LOADI_0", FmtB}, {"LOADI_1", FmtB},
	{"LOADI_2", FmtB}, {"LOADI_3", FmtB}, {"LOADI_4", FmtB}, {"LOADI_5", FmtB},
	{"LOADI_6", FmtB}, {"LOADI_7", FmtB}, {"LOADI16", FmtBS}, {"LOADI32", FmtBSS},
	{"LOADSYM", FmtBB}, {"LOADNIL", FmtB}, {"LOADSELF", FmtB}, {"LOADTRUE", FmtB},
	{"LOADFALSE", FmtB}, {"GETGV", FmtBB}, {"SETGV", FmtBB}, {"GETSV", FmtBB},
	{"SETSV", FmtBB}, {"GETIV", FmtBB}, {"SETIV", FmtBB}, {"GETCV", FmtBB},
	{"SETCV", FmtBB}, {"GETCONST", FmtBB}, {"SETCONST", FmtBB}, {"GETMCNST", FmtBB},
	{"SETMCNST", FmtBB}, {"GETUPVAR", FmtBBB}, {"SETUPVAR", FmtBBB}, {"GETIDX", FmtB},
	{"GETIDX0", FmtBB}, {"SETIDX", FmtB}, {"JMP", FmtS}, {"JMPIF", FmtBS},
	{"JMPNOT", FmtBS}, {"JMPNIL", FmtBS}, {"JMPUW", FmtS}, {"EXCEPT", FmtB},
	{"RESCUE", FmtBB}, {"RAISEIF", FmtB}, {"MATCHERR", FmtB}, {"SSEND", FmtBBB},
	{"SSEND0", FmtBB}, {"SSENDB", FmtBBB}, {"SEND", FmtBBB}, {"SEND0", FmtBB},
	{"SENDB", FmtBBB}, {"CALL", FmtZ}, {"BLKCALL", FmtBB}, {"SUPER", FmtBB},
	{"ARGARY", FmtBS}, {"ENTER", FmtW}, {"KEY_P", FmtBB}, {"KEYEND", FmtZ},
	{"KARG", FmtBB}, {"RETURN", FmtB}, {"RETURN_BLK", FmtB}, {"RETSELF", FmtZ},
	{"RETNIL", FmtZ}, {"RETTRUE", FmtZ}, {"RETFALSE", FmtZ}, {"BREAK", FmtB},
	{"BLKPUSH", FmtBS}, {"ADD", FmtB}, {"ADDI", FmtBB}, {"SUB", FmtB},
	{"SUBI", FmtBB}, {"ADDILV", FmtBBB}, {"SUBILV", FmtBBB}, {"MUL", FmtB},
	{"DIV", FmtB}, {"EQ", FmtB}, {"LT", FmtB}, {"LE", FmtB},
	{"GT", FmtB}, {"GE", FmtB}, {"ARRAY", FmtBB}, {"ARRAY2", FmtBBB},
	{"ARYCAT", FmtB}, {"ARYPUSH", FmtBB}, {"ARYSPLAT", FmtB}, {"AREF", FmtBBB},
	{"ASET", FmtBBB}, {"APOST", FmtBBB}, {"INTERN", FmtB}, {"SYMBOL", FmtBB},
	{"STRING", FmtBB}, {"STRCAT", FmtB}, {"HASH", FmtBB}, {"HASHADD", FmtBB},
	{"HASHCAT", FmtB}, {"LAMBDA", FmtBB}, {"BLOCK", FmtBB}, {"METHOD", FmtBB},
	{"RANGE_INC", FmtB}, {"RANGE_EXC", FmtB}, {"OCLASS", FmtB}, {"CLASS", FmtBB},
	{"MODULE", FmtBB}, {"EXEC", FmtBB}, {"DEF", FmtBB}, {"TDEF", FmtBBB},
	{"SDEF", FmtBBB}, {"ALIAS", FmtBB}, {"UNDEF", FmtB}, {"SCLASS", FmtB},
	{"TCLASS", FmtB}, {"DEBUG", FmtBBB}, {"ERR", FmtB}, {"EXT1", FmtZ},
	{"EXT2", FmtZ}, {"EXT3", FmtZ}, {"STOP", FmtZ},
}

func (op Opcode) String() string {
	if op < NumOpcodes {
		return OpTable[op].Name
	}
	return "OP_" + itoa(int(op))
}

// Insn is one decoded instruction (struct mrb_insn_data).
type Insn struct {
	Op      Opcode
	A       uint32
	B, C    uint16
	Ext     uint8 // 0, or 1..3 for an OP_EXTn prefix
	Addr    int   // offset of the instruction (of its EXT prefix, if any)
	Next    int   // offset of the next instruction
	Invalid bool  // truncated or unknown opcode
}

// fetch reads the operands of op at iseq[pc:] in the given format and
// extension mode (opcode.h FETCH_*, FETCH_*_1/2/3). It returns the offset
// after the operands, or -1 when iseq is truncated.
func fetch(iseq []byte, pc int, f OperandFormat, ext uint8) (a uint32, b, c uint16, next int) {
	rb := func() uint16 {
		if pc >= len(iseq) {
			pc = -1 << 30
			return 0
		}
		v := iseq[pc]
		pc++
		return uint16(v)
	}
	rs := func() uint16 {
		if pc+2 > len(iseq) || pc < 0 {
			pc = -1 << 30
			return 0
		}
		v := uint16(iseq[pc])<<8 | uint16(iseq[pc+1])
		pc += 2
		return v
	}
	a1 := ext&1 != 0 // 1st operand 16bit (EXT1, EXT3)
	b2 := ext&2 != 0 // 2nd operand 16bit (EXT2, EXT3)
	switch f {
	case FmtZ:
	case FmtB:
		if a1 {
			a = uint32(rs())
		} else {
			a = uint32(rb())
		}
	case FmtBB, FmtBBB:
		if a1 {
			a = uint32(rs())
		} else {
			a = uint32(rb())
		}
		if b2 {
			b = rs()
		} else {
			b = rb()
		}
		if f == FmtBBB {
			c = rb()
		}
	case FmtBS:
		if a1 {
			a = uint32(rs())
		} else {
			a = uint32(rb())
		}
		b = rs()
	case FmtBSS:
		// FETCH_BSS_1 reads a 16bit a; EXT2 leaves BSS unchanged.
		if a1 {
			a = uint32(rs())
		} else {
			a = uint32(rb())
		}
		b = rs()
		c = rs()
	case FmtS:
		a = uint32(rs())
	case FmtW:
		if pc+3 > len(iseq) || pc < 0 {
			return 0, 0, 0, -1
		}
		a = uint32(iseq[pc])<<16 | uint32(iseq[pc+1])<<8 | uint32(iseq[pc+2])
		pc += 3
	}
	if pc < 0 {
		return 0, 0, 0, -1
	}
	return a, b, c, pc
}

// Decode decodes the instruction at iseq[pc], following an OP_EXTn prefix.
func Decode(iseq []byte, pc int) Insn {
	in := Insn{Addr: pc}
	if pc >= len(iseq) {
		in.Invalid = true
		in.Next = len(iseq)
		return in
	}
	op := Opcode(iseq[pc])
	pc++
	if op >= OpEXT1 && op <= OpEXT3 {
		in.Ext = uint8(op-OpEXT1) + 1
		if pc >= len(iseq) {
			in.Op, in.Invalid, in.Next = op, true, len(iseq)
			return in
		}
		op = Opcode(iseq[pc])
		pc++
	}
	in.Op = op
	if op >= NumOpcodes {
		in.Invalid = true
		in.Next = pc
		return in
	}
	a, b, c, next := fetch(iseq, pc, OpTable[op].Format, in.Ext)
	if next < 0 {
		in.Invalid = true
		in.Next = len(iseq)
		return in
	}
	in.A, in.B, in.C, in.Next = a, b, c, next
	return in
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
