// MrbState: the interpreter.
// Port of: include/mruby.h (struct mrb_state), src/state.c

package pure

import (
	"io"
	"os"
)

// MrbState is an interpreter (struct mrb_state). It is not goroutine-safe.
type MrbState struct {
	*SymbolTable

	c, rootC *Context
	exc      *RBasic // pending exception or RBreak
	topSelf  Value
	globals  ivTable
	// rootShape is the empty shape all variable tables start from.
	rootShape *shape
	// sym holds the names the interpreter uses while running.
	sym knownSyms
	// fl is the frameless Go method call in progress, if any (args.go)
	fl framelessCall
	// constSerial changes whenever a constant lookup could answer
	// differently (a constant set, a module included); GETCONST caches
	// compare it.
	constSerial uint32

	basicObjectClass *RClass
	objectClass      *RClass
	moduleClass      *RClass
	classClass       *RClass
	procClass        *RClass
	stringClass      *RClass
	arrayClass       *RClass
	hashClass        *RClass
	rangeClass       *RClass
	floatClass       *RClass
	integerClass     *RClass
	numericClass     *RClass
	trueClass        *RClass
	falseClass       *RClass
	nilClass         *RClass
	symbolClass      *RClass
	kernelModule     *RClass
	comparableModule *RClass
	enumerableModule *RClass
	exceptionClass   *RClass
	standardError    *RClass
	runtimeError     *RClass
	argumentError    *RClass
	typeError        *RClass
	nameError        *RClass
	noMethodError    *RClass
	localJumpError   *RClass
	zeroDivError     *RClass
	rangeError       *RClass
	indexError       *RClass
	keyError         *RClass
	frozenError      *RClass
	stopIteration    *RClass
	notImpError      *RClass
	scriptError      *RClass
	floatDomainError *RClass

	// classSerial hands out RClass.serial values (methodsChanged).
	classSerial uint32

	// Stdout and Stderr receive Kernel#puts/print/p and warnings.
	Stdout io.Writer
	Stderr io.Writer

	// OpHooks are extension opcodes (bytes >= NumOpcodes): see RegisterOpcode.
	opHooks map[Opcode]extOp
	// DebugHook receives OP_DEBUG instructions whose tag no extension claims.
	debugHooks map[uint16]DebugHook

	// bopRedefined turns the arithmetic/index fast paths off once a core
	// operator is redefined (mrb->bop_redefined, one bit here).
	bopRedefined bool
}

// maxCallDepth bounds frames per context (MRB_CALL_LEVEL_MAX).
const maxCallDepth = 100000

// Open creates an interpreter with the core classes (mrb_open).
func Open() *MrbState {
	mrb := &MrbState{
		SymbolTable: newSymbolTable(),
		Stdout:      os.Stdout,
		Stderr:      os.Stderr,
	}
	mrb.rootShape = newRootShape()
	mrb.sym.intern(mrb.SymbolTable)
	mrb.constSerial = 1
	mrb.rootC = newContext()
	mrb.c = mrb.rootC
	mrb.initCore()
	return mrb
}

// Close releases the interpreter (mrb_close). Objects are Go-collected; this
// only drops references.
func (mrb *MrbState) Close() {
	mrb.c, mrb.rootC = nil, nil
}

// TopSelf is the top-level `main` object.
func (mrb *MrbState) TopSelf() Value { return mrb.topSelf }

// ObjectClass & co. return the core classes.
func (mrb *MrbState) ObjectClass() *RClass { return mrb.objectClass }

func (mrb *MrbState) ModuleClass() *RClass { return mrb.moduleClass }

func (mrb *MrbState) ClassClass() *RClass { return mrb.classClass }

func (mrb *MrbState) KernelModule() *RClass { return mrb.kernelModule }

func (mrb *MrbState) StringClass() *RClass { return mrb.stringClass }

func (mrb *MrbState) ArrayClass() *RClass { return mrb.arrayClass }

func (mrb *MrbState) HashClass() *RClass { return mrb.hashClass }

// Exception classes (E_* macros).
func (mrb *MrbState) EStandardError() *RClass { return mrb.standardError }

func (mrb *MrbState) ERuntimeError() *RClass { return mrb.runtimeError }

func (mrb *MrbState) EArgumentError() *RClass { return mrb.argumentError }

func (mrb *MrbState) ETypeError() *RClass { return mrb.typeError }

func (mrb *MrbState) ENameError() *RClass { return mrb.nameError }

func (mrb *MrbState) ENoMethodError() *RClass { return mrb.noMethodError }

func (mrb *MrbState) ERangeError() *RClass { return mrb.rangeError }

func (mrb *MrbState) EIndexError() *RClass { return mrb.indexError }

func (mrb *MrbState) EKeyError() *RClass { return mrb.keyError }

func (mrb *MrbState) EFrozenError() *RClass { return mrb.frozenError }

func (mrb *MrbState) ENotImpError() *RClass { return mrb.notImpError }

// SetStdout redirects Kernel output.
func (mrb *MrbState) SetStdout(w io.Writer) { mrb.Stdout = w }
