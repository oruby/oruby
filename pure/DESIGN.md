# oruby/pure: mruby in Go

`pure` is the beginning of a pure Go port of mruby. It runs the bytecode
mruby's own `mrbc` writes (RITE `0400`). It builds with `CGO_ENABLED=0` and
cross-compiles, `js/wasm` included. This file covers what the port takes,
what exists now, and the order to do the rest.

## Verdict

The port is worth doing, and bytecode is the right place to split it:

- **The RITE format is self-contained.** A `.mrb` stores symbols by name and
  literals by value. Nothing in it depends on presym ids, pointer layout or
  boxing. `TestLoadDumpRoundTrip` loads mrbc output and writes it back
  **byte for byte**, with and without debug info.
- **Bytecode splits the work into parts that can be tested apart.** The VM
  can be finished and checked against `mrbc` output before any compiler
  work starts. A Go compiler can then be checked by comparing its ireps
  with `mrbc`'s over the same corpus.
- **Go removes whole subsystems instead of porting them:** `gc.c`, the arena,
  write barriers, `mempool`, `khash`, `setjmp`/`longjmp` (`throw.h`), the
  three boxing variants and presym.
- **oruby's Go gems are already Go.** json, yaml, zlib, regexp, time,
  sqlite and the other `gem/*` packages are cgo only because they call the
  cgo API. Behind a shared API (below), they become cgo-free.

## Size of the job

| Area | C today | In Go |
|------|---------|-------|
| VM (`vm.c`) | 5.3k lines | **ported** (`vm*.go`, 2.0k) except fibers and refinements |
| Loader/dumper (`load.c`, `dump.c`, `debug.c`) | 2.1k | **ported** (`rite_reader.go`, `rite_writer.go`, `irep.go`) |
| Disassembler (`codedump.c`) | 0.7k | **ported** (`disasm.go`) |
| Object model (`class.c`, `variable.c`, `object.c`, `proc.c`, `kernel.c`) | 10.3k | core done (`class.go`, `basic.go`, `object.go`, `proc.go`, `state_vars.go`); details pending |
| Core types (`string.c`, `array.c`, `hash.c`, `numeric.c`, `range.c`, `symbol.c`, `error.c`) | 17.0k | subset (`*_methods.go`); Go stdlib (`strconv`, `math/big`, `unicode/utf8`) covers much |
| GC (`gc.c`, `mempool.c`, `allocf.c`) | 3.1k | **not needed** (Go GC) |
| mrblib (Ruby) | 10.4k lines Ruby | **runs as is**: compile with mrbc, load the `.mrb` |
| mrbgems C (excluding compiler) | 54k | mostly Go stdlib; many gems are mostly mrblib Ruby |
| Compiler: `codegen.c` + support | 12k | to port (see Parser) |
| Parser: Prism | 24k C plus generated code | keep upstream C, without cgo (see Parser) |

## What exists now (`pure/`)

Files are organized the Go way: one file per type, named after it. A type's
file holds the struct and its Go API; the Ruby-visible methods of the class
go in `<type>_methods.go`. `MrbState` is the exception and spans several
files by topic. Each file starts with a `// Port of:` line naming the mruby
sources it follows, so `grep "Port of:.*hash.c"` finds the Go side when
upstream changes.

| File | Type / topic | Port of |
|------|--------------|---------|
| `value.go` | `Value`, `Type`; 16-byte `{p, n}` sentinel-pointer layout, zero `Value` is nil | `value.h`, `boxing_no.h` |
| `basic.go` | `RBasic` (object header), instance variables | `object.h`, `variable.c` |
| `object.go`, `object_methods.go` | `RObject`; `BasicObject`/`Object`/`Kernel` instance methods | `object.c`, `kernel.c` |
| `kernel.go` | `Kernel` module functions (`puts`, `p`, `raise`, `loop`, …) | `kernel.c` |
| `class.go`, `class_methods.go` | `RClass`, `Method`, method table, per-class lookup cache and serials, singleton and include classes; `Module`/`Class` methods | `class.c` |
| `callcache.go` | call-site method caches | (MRI's per-call-site cache) |
| `shape.go` | object shapes, the variable table, `GETIV`/`SETIV` caches | (`object.h` iv shapes, `variable.c`) |
| `code.go` | instructions decoded once per irep (pc = instruction index); fused forms | (`opcode.h` FETCH_*) |
| `invoker.go` | cached invokers: the fast call path of a call site | (`vm.c` L_SENDB_SYM, `vm_op_enter`) |
| `aspec.go` | `MrbAspec`, `ArgsReq` & co. | `mruby.h`, `proc.h` |
| `proc.go`, `proc_methods.go` | `RProc`, `REnv`, closures | `proc.c` |
| `string.go`, `array.go`, `hash.go`, `range.go` (+ `_methods.go`) | `RString`, `RArray`, `RHash`, `RRange` | `string.c`, `array.c`, `hash.c`, `range.c` |
| `numeric.go`, `numeric_methods.go`, `bigint.go` | Integer/Float arithmetic, `RBigint` (`math/big`) | `numeric.c`, `mruby-bigint` |
| `symbol.go`, `symbol_methods.go`, `nil_bool_methods.go` | `MrbSym`, `SymbolTable`; Symbol, nil, true, false | `symbol.c`, `object.c` |
| `exception.go`, `exception_methods.go` | `RException`, `RubyError`, `Raise*`, backtraces | `error.c`, `backtrace.c` |
| `data.go`, `fiber.go` | `RData`, `RFiber` with a channel handoff between Go goroutines | `data.h`, `mruby-fiber` |
| `thread.go`, `concurrency.go` | Ruby thread scheduler, queues, mutexes, monitors and condition variables | `thread.go`, `gem/thread` in the cgo runtime |
| `opcode.go` | `Opcode`, `OpTable`, `Insn`, `Decode`; a test checks it against `ops.h` | `ops.h`, `opcode.h` |
| `irep.go` | `Irep`, pool, catch table, debug info, line lookup | `irep.h`, `debug.c` |
| `rite_reader.go`, `rite_writer.go` | `.mrb` IREP/DBG/LVAR sections; byte-exact round trip | `load.c`, `dump.c` |
| `disasm.go` | an `mrbc -v` style listing | `codedump.c` |
| `state.go`, `state_init.go`, `state_vars.go` | `MrbState`, core class bootstrap, globals/constants/class variables | `mruby.h`, `state.c`, `init.c`, `variable.c` |
| `context.go` | `Context`, `CallInfo`, `cipush`/`cipop` | `mruby.h`, `vm.c` |
| `vm.go`, `vm_send.go`, `vm_enter.go`, `vm_unwind.go`, `vm_fast.go` | dispatch loop; sends; argument layout; return/break/raise/ensure; fast paths | `vm.c` |
| `funcall.go`, `args.go` | `Funcall`, `Yield`, `CallProc`, `TopRun`; `GetArgs*` for Go methods | `vm.c`, `class.c` (`mrb_get_args`) |
| `aot.go`, `aot_call.go`, `aot_core.go` | runtime of AOT-compiled code (`compiler/ -runtime pure`): definitions, calls and caches, core guards, `AotOp` | (oruby's `goaot.go`, `goaot_fast.go`) |
| `process.go` | `Process.clock_gettime` | `mruby-process` (`clock.c`) |

### The VM

- It runs every opcode in `ops.h`. A Ruby→Ruby call pushes a frame and
  stays in the same loop, with no Go recursion, as `vm.c` does.
- Catch handlers follow `vm.c`'s protocol. `rescue`, `ensure`, `retry`,
  `return` and `break` through `ensure` (the RBreak tags BREAK, JUMP and
  STOP) all work.
- `break`, `next` and `return` work from blocks, including across Go
  methods: `[..].each { break }`, where `each` is written in Go.
- Arguments: optional, rest, post, keyword, `**kw` and block arguments.
  Packed argument lists (n=15, k=15), `method_missing`, `super`/zsuper
  (`ARGARY`), and Integer → Bigint overflow (`math/big`).
- **Where vm.c longjmps, this code returns a status.** A Go method raises
  with `return mrb.Raise(...)`: the exception is held as pending and the
  loop unwinds once the method returns, like mruby's cfunc epilogue. Go
  calling Ruby (`Funcall`, `Yield`) pushes a frame marked `cinfoDirect`.
  The nested loop returns when that frame returns, or when an exception or
  break unwinds past it, and the error comes back as a Go `error`.
- Registers are addressed by index into the context stack. `REnv` reads
  live slots through `(context, base)`, so growing the stack never needs
  the `envadjust` fix-up.
- A Go panic in a method becomes a Ruby `RuntimeError`.

### Tests (`*_test.go`)

The tests compile Ruby with the submodule's `mrbc`, then load and run the
result. They cover classes, `super`, modules, constants, arguments, blocks,
break/next/return, exceptions, `retry`, loops, bigints, floats, `send`,
`method_missing`, singleton methods, hashes and strings. Every expected
output has been checked against MRI 4.1 (mise `4.1.0-preview1`, the
reference; not the `ruby` on PATH). The test uses that binary by default,
and `RUBY` overrides it:

```sh
PURE_CHECK_MRI=1 go test ./pure/
```

Opcode and type-tag tables are checked against the C headers.

### Speed (first cut, not tuned)

fib(27), Apple M-series, timed inside the process:

| Runtime | Time |
|---------|------|
| C mruby (same `.mrb`) | ~10 ms |
| MRI 4.1.0-preview1 (interpreter; this build has no YJIT) | ~9 ms |
| `pure`, first cut | ~75 ms |
| `pure`, now (warm) | ~17.5 ms |

> **Benchmarking rule:** Future benchmark tables must include **MRI 4.1 + YJIT** as a column alongside the MRI 4.1 interpreter (the local `4.1.0-preview1` build has no YJIT, so a YJIT-enabled MRI 4.1 build is required for the real target bar).

`pure` is about 2× slower than both on this call-heavy test. A slow first
run in a fresh process (about 36 ms) is the CPU ramping up: after a 200 ms
busy loop the first run is as fast as the rest.

Object and block code (`BenchmarkObjects`, `BenchmarkBlocks`), against MRI
4.1 timed in-process:

| | first measured | now | MRI 4.1 |
|---|---|---|---|
| Objects (20k `Point#+`: `new`, ivars, `attr_reader`) | 5.06 ms, 120k allocs | 2.63 ms, 20k allocs | 1.18 ms |
| Blocks (20k yields from `Array#each`) | 1.21 ms, 21k allocs | 0.72 ms, 67 allocs | 0.41 ms |

The gains so far, measured with `go test -bench . ./pure/`:

| Step | Fib25 | DeepDispatch |
|------|-------|--------------|
| first cut | 21.0 ms | 11.2 ms |
| method caches | 18.5 ms | 10.4 ms |
| instructions decoded once | 15.6 ms | 8.75 ms |
| `regs` kept between instructions, no `defer` | 15.4 ms | 8.45 ms |
| cached invokers (fast call path) | 13.0 ms | 7.25 ms |
| compare + jump fused | ~12.2 ms | ~7.1 ms |
| Integer fast paths inline, fast return | ~9.0 ms | ~6.0 ms |
| local-vs-literal compare fused | ~7.55 ms | ~6.1 ms |
| bytecode sends pushed inside the loop | ~6.8–7.1 ms | ~5.7–5.9 ms |
| `pc` kept in a local | ~6.45 ms | ~5.15 ms |
| NOPs dropped, local-arithmetic forms fused | ~5.85 ms | ~3.55 ms |

**Method lookup (done).** Symbols stay `uint32` ids: in a Go map, a
`uint32` key looks up in 2.7–3.8 ns, a `string` key in 6.5–7.9 ns. Ruby's
cost is the walk up the ancestors, so lookups are cached at two levels:

- **Call site** (`callcache.go`). Each send instruction (`SEND*`, `SUPER`,
  and the operator and index instructions when they fall back to a send)
  remembers the receiver class, that class's `serial`, the name and the
  method found. A hit is three compares. Sites are numbered per `Irep` the
  first time it sends.
- **Class** (`RClass.resolved`). `FindMethod` caches its answer, including
  "not found", in the receiver's class.
- **Invalidation.** Every class has a `serial`. A method defined, removed or
  undefined, or a module included, gives the class a new serial and drops
  its `resolved` map. The same happens to every class that depends on it:
  subclasses, singleton classes, and classes that include the module. These
  dependents are held through `weak` pointers, so singleton and anonymous
  classes can still be collected. Classes that don't depend on the change
  keep their caches. `TestRunPrograms/method-cache-invalidation` covers
  redefinition, override, include, a method added to an included module
  (and a negative lookup before it), singleton methods, `remove_method`,
  `undef_method` and `super` under an alias. It is checked against MRI and
  fails if either cache or the module → includer link is broken.

The gain was 12% on `BenchmarkFib25` (21.0 → 18.5 ms) and 8% on
`BenchmarkDeepDispatch`. Lookup is now about 5% of the profile. Defining a
method on `Object` or `Kernel` while the program runs visits every class:
O(classes) for each such definition, the same trade-off MRI makes.

**Instructions decoded once (done).** `code.go`: the first time an irep
runs, its iseq is decoded into fixed-width 16-byte instructions, and the
frame's pc becomes an instruction index. Everything the bytecode states in
byte offsets is converted during that pass:

- jump targets become instruction indexes;
- catch handler ranges are converted the same way;
- `OP_ENTER`'s skip of optional-argument initializers (3 bytes per
  parameter in `vm.c`) is counted in bytes and converted back.

Line numbers and extension hooks read byte offsets from an index → byte
table. The loaded bytecode is unchanged. Each send's call-site cache
index is stored in its instruction.

**`regs` kept between instructions (done).** The register window is
re-derived only when the frame changes or after an instruction that can
run Ruby code while staying in the frame (`reentrantOps` in `vm.go`: a
key's `#hash`, conversions, `inherited`, Funcall fallbacks, hooks), since
that code can grow and move the stack.
`TestRunPrograms/stack-moves-inside-instruction` moves the stack inside
`OP_HASH`; it fails if the refresh is missing.

**Cached invokers: the fast call path (done).** `invoker.go`. When a call
site resolves its method, it also picks an invoker for the pair. The
choice can be made once because everything it depends on is fixed for the
site and method:

- the instruction's argument count, with no splat, keywords or block;
- the kind of send (for visibility);
- the method's kind and argument spec.

Per call, a cache hit costs only the class check, then
`site.invoke(...)`. Function pointers help here but not per instruction: in
Go a handler pointer per instruction measured 2.1× slower than the `switch`
(15.4 vs 7.2 ms for 8M instructions). Go can't inline a call through a
pointer or jump straight from one handler to the next, while a `switch`
becomes a jump table with the loop state kept in registers. A send costs
tens of nanoseconds, so one pointer call is cheap next to the generic work
it skips.

- `invokeIrep` pushes the frame by writing each field once (`pushFrame`,
  no zeroing of the whole `CallInfo`). When the method's `OP_ENTER` takes
  only the required arguments that came, the invoker also does `OP_ENTER`'s
  work and starts the method at its second instruction.
- `invokeGo` calls a Go method whose argument count the site checked when
  it was filled.
- Splats, keywords, blocks, `super`, `method_missing`, and private or
  protected calls with a receiver keep the generic path.
  `TestInvokersEngage` checks both: that the fast paths engage, and that
  these cases stay generic (and still raise as MRI does).

**Specialized instructions (first one done).** Decoding can rewrite
instruction sequences into forms that bytecode never contains: opcodes
from 256 up (`Opcode` is a `uint16`; bytecode opcodes are bytes).

- `opCmpJmpIf` / `opCmpJmpNot` fuse `EQ/LT/LE/GT/GE R[a]` with the
  `JMPIF/JMPNOT R[a]` after it. Fusion is skipped when a jump or a handler
  targets the jump instruction.
- When the comparison falls back to a method send, the jump runs
  afterwards as its own instruction.
- `TestRunPrograms/compare-and-jump` (checked against MRI) fails if the
  fused jump is inverted or the fallback skips the jump.
- `opInvalid` replaces the per-instruction "could not decode" check.

- `opMoveCmpImm` heads `MOVE R[a],R[b]; LOADI R[a+1],imm;
  compare+jump`, which is a local compared with a literal (`n < 2`). When
  `R[b]` is an Integer, the head does all four instructions: it writes the
  same registers, then jumps. Otherwise it does only the `MOVE`, and the
  rest runs as usual. Each `LOADI*` form is covered.
  `TestRunPrograms/compare-local-with-literal` (checked against MRI) covers
  Integer, Float, Bigint, String and nil locals, and fails if the head's
  jump or literal is wrong.

**Integer fast paths inline, fast return (done).**

- `ADD/SUB/ADDI/SUBI` and the comparisons handle Integer–Integer in the
  `switch` case itself (`intAddSub`, `intCompare`, which Go inlines). They
  call `fastArith`/`fastCompare` only for Floats, overflow and the rest.
- `OP_RETURN` (and `RETSELF/RETNIL/RETTRUE/RETFALSE`) pops a plain frame
  in place: one called from bytecode, with no env, no block and no catch
  handlers. Everything else goes through `vmReturn`. `RETURN` keeps a case
  of its own, because sharing a case with the four constant returns cost
  about 4%.

**Bytecode sends inside the loop (done).** For `SEND`/`SSEND` (with and
without arguments), a cache hit whose invoker is the bytecode one pushes the
callee frame in the `switch` case and continues there. There is no
`vmSend` → invoker → `status` round trip. A full frame array still takes
the generic path, which grows it or raises `SystemStackError` (tested).

Fib25 measured 6.77 ms right after this step and about 7.05 ms after the
object work below. None of those changes touches fib's path, and none
reverted alone restores it, so it is attributed to code layout in the large
`vmExec` function.

**Object and block work (done).**

- **No allocation in `OP_ENTER` for blocks** taking required parameters
  only. Missing ones become nil, extra ones are dropped, a single Array is
  still spread over `|a, b|` by the general path. Blocks went from 1.21 to
  0.93 ms, allocations from 21k to 67.
- **Object shapes** (`shape.go`). A variable table, whether an object's
  instance variables, a class's constants and class variables, or the
  globals, is a shape plus a value slice. Shapes form a per-state tree from
  the empty root: adding a name moves the table to the child shape. Objects
  whose variables were set in the same order share a shape and store only
  values.
  - Lookup walks at most 8 parents; larger shapes build an index map.
  - Deleting a name rebuilds the table on a fresh path, so shapes stay
    immutable.
  - `RObject` holds its table inline (one allocation). Its value slice is
    presized from the largest table earlier instances of the class had
    (`RClass.ivHint`).
- **`GETIV`/`SETIV` caches.** Each instruction has an `ivCache`: a shape
  and a slot, plus the last transition (from → to). A hit is a pointer
  compare and an index; adding a known name is an append and a store.
  Frozen objects and non-`RObject` self take the generic path.
- **`Class#new` inline** (`invokeNew`). The object is allocated and
  `initialize` runs in the same loop:
  - a bytecode `initialize` gets a `cinfoNew` frame, whose return leaves
    the object, not the method's result, in the caller's register;
  - a Go `initialize` is called directly;
  - with a block, the generic `Class#new` runs.

  The site caches `initialize` per class and class serial.
- **`attr_reader`/`attr_writer` without a frame.** The methods carry their
  variable (`Method.attr`). Their invokers read or write it through the
  shape cache, as mruby's attr fast path does.
- **Names interned once** (`knownSyms`): operator names, `initialize`,
  `method_missing` and the like are no longer interned on every use.
- Rarely used call-site state moved to `siteExt`, so the fields a send
  reads stay compact (`callCache` was 184 bytes).
- Fixes found by the new tests, checked against MRI: `Object.new(1)`
  raises `ArgumentError` (`BasicObject#initialize` takes no arguments), and
  `Object#inspect` shows the address (`#<O:0x… @a=1>`).

**Inline instance-variable slots, constant cache, cheaper yields (done).**

- **One allocation per object.** As MRI's variable-width allocation embeds
  an object's ivars, `newObject` allocates the object together with room
  for 2, 4 or 8 values (`robj2/4/8`), chosen by the class's `ivHint`. The
  table's slice points into those slots, and an object that outgrows them
  moves its values to the heap on the next append. Objects went from 40k
  to 20k allocations per run, and from 4.0 MB to 2.24 MB.

  The time did not change: neither the second allocation nor the GC was
  the cost. With `GOGC=off` the benchmark is slightly slower, and a run
  does 0.66 collections with about 1.4 MB live. On macOS, the profiler's
  `runtime.kevent` samples come from background runtime threads.
- **`GETCONST` cache** (`constCache`, mruby's `MRB_CONST_CACHE`): the
  value at `constSerial` under the innermost scope proc. The same bytecode
  can run under different scopes, and a proc's scope chain never changes.
  `constSerial` changes when a constant is assigned (an uppercase name in a
  class or module table) and when a module is included. Objects went from
  3.18 to 2.92 ms. `TestRunPrograms/constant-cache` fails if either bump
  is missing.
- **Constant lookup order fixed** (found by that test). The top level is
  not a lexical scope: `Object` is searched as an ancestor, after the
  modules a class includes, so an included module's constant shadows a
  top-level one, as in MRI.
- **Cheaper `CallProc`** (each yield from Go). It clears only the block's
  locals, not its whole register window, and a plain frame entered from Go
  returns straight to it from `OP_RETURN`. Blocks went from 0.93 to
  0.81 ms.
- Tried and reverted: an in-place return for `cinfoNew` frames (no gain
  for Objects, about 5% slower DeepDispatch).

**`pc` kept in a local (done).** The loop used to read the current
instruction index back from `ci.pc` right after storing it: a store-to-load
round trip through memory on every dispatch. `pc` and `npc` are now locals,
which the compiler keeps in registers. `ci.pc` is still written, for
helpers, callees and unwinding. Every point that can change the frame or
its pc re-reads `pc` from `ci.pc`:

- the status and raise handling;
- the in-loop send and the fast returns;
- `OP_ENTER`, which skips the initializers of given optionals;
- `OP_DEBUG` and extension hooks, which may jump
  (`TestExtensionOpcodeAndDebugTag` has a hook that does).

Fib25 −9%, DeepDispatch −14%, Objects −5%.

Measured and not done:

- **Removing the `defer`/`recover` in `callGo`** (each Go method call): no
  measurable gain. Go open-codes the defer.
- **Iterators written in Ruby (mrblib) instead of Go.** `Array#each` and
  `Integer#times` written in Ruby, as mruby's `mrblib` has them, made the
  Blocks benchmark 2.5× *slower* (2.08 vs 0.81 ms). Per element, the Ruby
  version runs more instructions: `i < size` is a Go method call,
  `self[i]` an index, then `yield` (`BLKPUSH` + `BLKCALL`) and `i += 1`,
  each paying dispatch and call cost. Moving iterators to bytecode waits
  until a Ruby-level yield is cheaper than a yield from Go. Ruby code that
  yields is common in libraries, so the `BLKCALL` path is worth its own
  work.

**Blocks yielded from bytecode pushed in the loop (done).** `OP_BLKCALL` on
a bytecode block pushes the frame in the `switch` case, as `vm_call_proc`
does: the block's `self` from its env, the block slot and locals cleared.
The Ruby-iterator variant went from 2.08 to 1.89 ms.
`TestRunPrograms/block-self` (a block run by another object's method, and
nested) fails if `self` is not taken from the env.

**Go methods called without a frame (done).** At a fast call site (cache
hit, positional arguments only, no block), a Go method runs without a frame
of its own, as MRI calls C methods: it reads its arguments in place from the
caller's registers.

- `GetArgs*` check `mrb.fl` (`framelessCall`: the caller's frame index and
  the argument slice). It applies while that frame is current, so Ruby code
  the method calls pushes frames above it, and their Go methods read their
  own. A frameless call has no block or keywords, so `GetArgsBlock` and
  `GetArgsKw` answer nil.
- So any Go method that reads its arguments only through `GetArgs*` runs
  frameless unchanged, gem methods written against the public API
  included.
- The two methods that inspect frames themselves are marked `needsFrame`:
  `Class#new`'s generic path and `block_given?`.
- SEND/SSEND call it through `callGoSite`, without the invoker and the
  status trip. Calling it in the loop's own code was 9% faster for
  Go-call-heavy code, but made the other benchmarks 2–4% slower (the size
  of the hot `SEND` case), so the body sits in a helper.
- The Ruby-iterator variant went 1.89 → 1.74 ms; the other benchmarks are
  within noise. `TestRunPrograms/frameless-go-calls` (checked against MRI)
  covers:
  - callbacks into Ruby and nesting (`join` → user `to_s` → `size`);
  - a default proc writing the Hash;
  - a raise;
  - an arity error (framed path);
  - `block_given?` in a block of a method that got one. It fails without
    `needsFrame`.

**Fused instructions chosen from measured frequencies (done).** A
temporary dispatch counter over the five benchmark programs and the 32
test programs picked the patterns:

- **`NOP`s are dropped while decoding.** A jump or handler naming a NOP's
  offset lands on the next instruction. Jump targets are resolved from the
  jump's own end offset (`in.Next`), not from the next decoded instruction:
  getting that wrong broke the `while`/`until` loops, which the
  compare-and-jump test caught.
- **`opMoveAddImm`**: `MOVE` + `ADDI`/`SUBI` (`n - 1`).
- **`opMoveArith`**: `MOVE` + `ADD`/`SUB` (`s + x`).
- **`opMoveCmpReg`**: `MOVE` + `MOVE` + compare+jump (`i < n`).
- **`opAddILvJmp`/`opSubILvJmp`**: `ADDILV`/`SUBILV` + `JMP`, the
  back edge of `while` loops. Its non-Integer work moved into `addILV`,
  which also shrinks `vmExec`.
- As before, each form handles Integers fully. Otherwise it does its first
  instruction only and lets the rest run, or for the loop form does the
  `ADDILV` and lets the `JMP` run.
- `TestRunPrograms/fused-arithmetic` (checked against MRI) covers Integers,
  the Bigint overflow boundary and Float/String/Array operands. A wrong
  result in any form, a flipped compare-jump, or a loop that doesn't jump
  each make it fail. (Flipping only the stored boolean is not observable:
  that register is a temporary nothing reads.)
- Executed instructions fell 23% (1,348,079 → 1,042,048).
  DeepDispatch −31%, Fib25 −9%, Blocks −7%, Objects −3%.

After this, calls dominate what runs: `SSEND` is 32% of executed
instructions, and the top remaining pairs straddle calls (`→ SSEND`,
`SSEND →`, `RETURN → ENTER`), which fusion can't usefully join. The one
sizable pattern left is `s += x` on an enclosing variable inside a block
(`GETUPVAR` → `MOVE`+`ADD` → `SETUPVAR`, 18% of Blocks).

What remains, in order of the gap to MRI:

1. **Per-call overhead.** About 130 ns per Objects iteration against MRI's
   59. The `vmExec` function is large enough that adding code to a hot
   case slows other cases by a few percent, so further fast paths go into
   helpers or decoded forms. The next step was beyond the interpreter: the
   AOT compiler targeting `pure` (done, below).
2. **Blocks yielded from Go** (`Array#each`, `times`), 1.9× MRI: each yield
   is a nested `vmExec`.
3. **`Value` size (done — 24 → 16 bytes).** `Value` is now `{p unsafe.Pointer, n uint64}`:
   `nil` is `p == nil`; `false`, `true`, `undef`, `Integer`, `Float`, and `Symbol`
   store a sentinel pointer into a static `immTags` `[MrbTTCptr]RBasic` table in `p`
   and their payload in `n`, while heap objects store their pointer in `p` with `n == 0`.
   `IsNil`/`IsInt`/`IsFloat`/`IsSym` are single pointer compares, `Type()` reads `(*RBasic)(v.p).tt`
   uniformly, and `Identical` is `v == w`. Measured before → after (`-count 3`, Apple M4):
   - Interpreter: `Fib25` 5.65 → **5.29 ms** (−6.4%), `DeepDispatch` 3.48 → **3.36 ms** (−3.4%),
     `Objects` 2.55 → **2.44 ms** (−4.3%), `Blocks` 0.73 → **0.71 ms** (−3.1%),
     `HashSymbols` 3.03 → **2.87 ms** (−5.3%), `Hash/insert-int-10000` 516 → **464 µs** (−10.0%).
   - Compiled (`TestAOTBenchmarks`): `DeepDispatch` 0.98 → **0.87 ms**, `Objects` 1.28 → **1.20 ms**,
     `HashSymbols` 1.95 → **1.68 ms**, `HashStrings` 0.83 → **0.77 ms**, `Blocks` 0.13 → **0.098 ms**.

The larger speedup is the AOT compiler, which now targets this runtime: see
the next section.

## The AOT compiler on this runtime (done)

`compiler/` compiles Ruby to Go code that runs on `pure`, built with
`CGO_ENABLED=0`:

```sh
oruby-compiler -runtime pure -bundle=false -build app app.rb
oruby-compiler -runtime pure -bundle=false -pkg app -o app/gen.go app.rb  # a package with Run(mrb)
```

**One code generator, runtime chosen by the import.** The generated code is
the cgo build's, byte for byte, except its import line:
`oruby "github.com/oruby/oruby/pure"`. This package exports every name that
code uses (about 250: the `Aot*` runtime, `AotCore*`/`AotIdx*` slots,
`AotOp*` codes, `MrbOpen`, `NilValue`, …) with the cgo package's signatures.
There is no interface between them, so no indirect call per operation, and
the 4k lines of templates in `codegen.go` stay one copy. `CodeGenOptions.Runtime`
(`RuntimeCgo`, the default, or `RuntimePure`) changes only:

- the import line and the `main()` preamble (no `gem/stdlib`, no signal
  handlers);
- no shadow frames (`AotFramePush` and its `defer`): backtraces show the
  VM's frames only;
- it refuses what this runtime does not have yet: bundles (`require` of other
  files), the debugger hooks, `goext/` Go extensions, embedded directories.

For the cgo runtime the output is unchanged: the generated code of 40
programs (pure's test programs, the benchmarks and `bench/aot/suite.rb`) in
all three emit modes (one file, bundle, package directory) is byte-identical
to the previous compiler's.

**Source goes through mrbc.** For `-runtime pure`, `.rb` files are compiled
by mruby's `mrbc` (`compiler.MrbcCompile`; `-mrbc`, `$ORUBY_MRBC`, or the
tree's `mruby/build/host/bin/mrbc`), not by the cgo compiler with oruby's
source rewrites (`prism.go`), whose helpers (`Kernel.__oruby_*`) exist only in
the cgo build. Compiled and interpreted code start from the same bytecode,
so the interpreter is the reference for the compiled code.

**The runtime** (`aot.go`, `aot_call.go`, `aot_core.go`):

- **Errors** follow this package's protocol: the exception is pending in
  `mrb.exc` while compiled code returns it as a Go error frame by frame
  (`AotErr`); a Go method returning to the VM leaves it pending.
  `Funcall`/`CallProc` take the exception, so their errors are made pending
  again (`aotPend`). A break or non-local return crossing compiled frames is
  an exception of a hidden class (`aotUnwind`, carrying its target and value);
  VM breaks (`RBreak`) cross compiled frames as they cross Go methods.
- **Compiled methods are Go methods** (`Method.Func` is a trampoline,
  `Method.aot` the compiled function). The VM calls them as any Go method,
  frameless at a fast call site. A method that needs `super` context
  (`needCtx`) asks for a frame (`needsFrame`) and reads its name and owner
  from it.
- **Calls from compiled code** look the method up through the site's
  `AotIC`, or the state's 512-entry method cache for a site without one. A
  cache entry (`aotEntry`) holds the method, its owner, and what can be
  called directly: a compiled method (its fixed-arity entry, no frame, Go
  recursion), or a Go method that runs frameless with 0–2 arguments
  (`goArgc`). Arguments go in a per-state buffer, not a slice per call.
  `Class#new` allocates and calls `initialize` directly, cached per site.
  Anything else (bytecode, blocks, keywords, Go methods that inspect their
  frame) pushes a `cinfoDirect` frame as `Funcall` does. Direct calls are
  counted: past 10000 nested ones, `SystemStackError` (Go's stack would
  otherwise grow to its fatal limit).
- **Compiled blocks** are Procs with a Go body (`RProc.aot`). The VM and Go
  iterators yield to them as to any Go proc; compiled code calls their
  function directly. `define_method` marks the method copy
  (`procMethodBody`) and `instance_eval`/`instance_exec` the scope copy
  (`procScope`), so the body knows its `self`, `def` target and `super`.
- **Guards.** `AotCoreOK`/`AotIdxOK` check that the receiver is an exact
  instance of the core class and that the builtin is still the method in
  force: the class serial at which it was last confirmed, else a lookup
  compared by Go function identity. `AotCompiledMethodOK` does the same for
  typed fast paths. `noteRedefinition` gained two flags for the operators
  compiled code also runs inline: Integer `% & | ^ << >> ** <=>`
  (`bopIntBits`) and `Array#<<`/`push` (`bopAryPush`).
- **Constants** are cached per lexical scope and name, valid while
  `constSerial` is unchanged.
- GC, arena, write-barrier and hook calls are no-ops; Go's collector does
  that work.

**Tests.** `TestAOTPrograms` (`aot_test.go`) builds the compiler (cgo), compiles
every `runTests` program and the benchmark programs into one binary with
`CGO_ENABLED=0`, and checks that each prints what the interpreter test
expects (checked against MRI). Every program added to `runTests` is
therefore also checked compiled. `-short` skips it. `aot-calls` covers the call
paths: `Class#new` with 0–2 arguments and `super` in `initialize`, a typed
recursive method redefined with `define_method` (its alias must call the new
one), private and protected calls, `method_missing`, `define_method` and
`instance_eval` blocks, lambda arity, keywords, `block_given?`, `break`.
Each of these was broken on purpose, one at a time, and the test failed:
`initialize` skipped, `break` not caught, `super` searching from the method's own
class, the compiled-method guard ignoring a redefinition, visibility not
checked. The first version of the test missed three of the five.

Differential fuzzing with the compiler's generator
(`scripts/fuzz_aot_gen.rb`: loops, inlined blocks, local
arrays/strings/hashes, overflow edges) runs each program interpreted and
compiled; 40 seeds of 40 methods each now agree. It found one difference:
the `IndexError` of an Array store below
index 0. Both sides were wrong; both now say what MRI says (`index -5 too small
for array; minimum: -2`), tested by `array-store-index-error`.

**Speed.** `PURE_AOT_BENCH=1 go test -run TestAOTBenchmarks -v ./pure/`, the
benchmark programs interpreted and compiled, one run each:

| | interpreted | compiled | |
|---|---|---|---|
| Fib25 | 5.84 ms | 0.46 ms | 12.6× |
| DeepDispatch | 3.51 ms | 0.98 ms | 3.6× |
| Objects | 2.61 ms, 20k allocs | 1.28 ms, 20k allocs | 2.0× |
| Blocks | 0.73 ms | 0.13 ms | 5.6× |

The compiler's suite (`bench/aot/suite.rb`; it needed `Process.clock_gettime`,
`String#ljust`/`rjust`/`+@`/`-@`, now in `process.go` and
`string_methods.go`), all results identical, in ms:

| | pure interpreted | pure compiled | cgo compiled | MRI 4.1 |
|---|---|---|---|---|
| fib(27) | 14 | 2 | 2 | 10 |
| sieve 2M | 206 | 20 | 18 | 115 |
| times_push | 20 | 2 | 2 | 7 |
| range_sum | 14 | 1 | 1 | 6 |
| map_select | 44 | 4 | 4 | 18 |
| inject_sum | 25 | 14 → 5 | 2 | 15 |
| each_with_index | 36 | 15 → 8 | 2 | 19 |
| str_build | 39 | 10 | 12 | 20 |
| str_interp | 44 | 8 | 9 | 21 |
| string param | 40 | 15 | 17 | 27 |
| hash_count | 44 | 3 | 3 | 17 |
| hash_sym | 70 | 2 | 2 | 18 |
| word count | 52 | 6 | 6 | 20 |

Compiled code is as fast as the cgo build's, or faster where it calls
runtime helpers that cross cgo there. The exceptions were `inject_sum` and
`each_with_index` (14 and 15 ms), which fill a 300k-element Array one push at
a time in a loop that is not typed. Three changes brought them to 4–5 and
7–8 ms:

- **Arrays double their capacity** when a push finds them full
  (`aryPush`/`aryCat`/`aryExpand` in `array.go`, as mruby's
  `ary_expand_capa`). Go's `append` grows a large slice by about 1.25×,
  and every new backing array comes from fresh pages (`madvise` was a third
  of the profile). Filling 300k Values took 3.1 ms, 33 allocations and 41 MB;
  doubling takes 1.8 ms, 17 and 25 MB; one exact allocation 0.76 ms. Go
  zeroes memory that holds pointers whatever its capacity, so a capacity
  saves the copies, not the zeroing.
- **Compiled loops reserve** (`emitPushReserve` in `codegen.go`,
  `AotAryReserve`): before an inlined `times`, `upto`/`downto`, or `each` over
  an Array or Integer Range, whose block pushes onto an outer variable exactly
  once (one `<<`/`push`, no jump, `break` or `next`, the variable not assigned),
  the Array gets room for that many elements, at most 1M per loop. Only for
  the pure runtime, so cgo output stays the same.
- **`Array#<<` is appended directly** by compiled calls (`methodAryPush`):
  no Go-method call, frame or `recover`. A frozen Array, a subclass's or
  singleton's own `<<`, or a redefinition take the normal call.

`array-growth-first-last` tests all three (pushes, splats, stores past the
end, the frozen/subclass/singleton/redefined cases), checked against MRI. It
fails when the reservation changes the length or the frozen check is dropped.
It also found that `Array#first(n)`/`#last(n)` ignored `n`, now fixed.

What remains of `each_with_index` is the generic inlined loop (no typed form
for it in the code generator): each iteration clears a 12-register file of
24-byte Values. The cgo build gets the same code.

How the call path got here (Objects / DeepDispatch, compiled):

| Step | Objects | DeepDispatch |
|---|---|---|
| first version (Method copies, `[]Value` per call, `Class#new` through `classNew`) | 3.16 ms, 60k allocs | 1.40 ms |
| argument buffer, method cache, `Class#new` direct | 1.95 ms, 20k allocs | 1.39 ms |
| cache entries by pointer, compiled method precomputed | 1.69 ms | 0.98 ms |
| `initialize` cached per `Class#new` site | 1.28 ms | 0.98 ms |

**Hashes by key kind (done).** Nearly every Hash holds one kind of key:
Symbols (keyword arguments, options, literals), Strings (headers, params,
JSON objects), or Integers (ids, counters). `hash.go` keeps the entries in one
insertion-ordered slice and finds keys by the kind the Hash has held:

- **Symbols or Integers only:** up to 8 entries, a scan comparing the
  8-byte payload; beyond that, an index keyed by it (`numIdx`).
- **Strings only:** a scan comparing the bytes, then an index keyed by Go
  string (`strIdx`). A lookup converts without allocating. Frozen keys are
  stored as they are; unfrozen ones are still copied and frozen.
- **Anything else (mixed):** each entry's key (`hashKey`) is stored beside
  it, so a user's `#hash` runs once per key and `dup` calls none, as MRI's.
  A scan of those, then an index with collisions chained in a slice.
- A Hash becomes mixed, for good, when a key of another kind arrives.
- A deleted entry's key becomes undef until the slice is compacted (more
  than 8 deleted and over half the slice).
- The indexes live in a side struct (`ix`), so a small Hash is one 96-byte
  object plus its entries. A Hash literal of n pairs is sized for n.

An initial capacity was measured and rejected: Go's map already starts with
one group of 8 slots, so a hint of 8 changes nothing, and 32 makes a 2-key
Hash 2.4× slower and 6× larger. Most Ruby Hashes are small. The one place a
size hint is used is an index when it is built (at least 16).

Before → after (`go test -bench Hash ./pure/`):

| | before | after |
|---|---|---|
| new Hash + 2 Integer keys | 197 ns, 9 allocs | 34 ns, 1 |
| new Hash + 8 keys | 611 ns, 19 allocs | 113 ns, 2 |
| 10,000 Integer keys | 1.32 ms, 10,133 allocs | 0.51 ms, 92 |
| get + set of an existing Integer key | 48 ns | 12 ns |
| get by String key | 25 ns + 1 alloc | 5–9 ns, none |

Programs, in ms (`BenchmarkHashSymbols`: an options Hash per call;
`BenchmarkHashStrings`: word counting; the suite's hash lines, interpreted):

| | before | after | compiled | MRI 4.1 |
|---|---|---|---|---|
| HashSymbols | 9.8 | 3.1 | 1.95 | 1.55 |
| HashStrings | 3.0 | 2.0 | 0.83 | 1.31 |
| hash_count | 44 | 30 | 3 | 17 |
| hash_sym | 70 | 36 | 2 | 18 |
| word count | 52 | 34 | 6 | 20 |

What is left in HashSymbols is the interpreter's per-instruction cost and
two allocations per literal, not the Hash.

`hash-kinds` tests each kind past the scan size, deletion and re-adding,
compaction, String key copying, kind switches (Symbol → mixed, Integer →
mixed, a Symbol Hash given an Integer), keys with their own `#hash`/`#eql?`
(colliding), Integer vs equal Float keys, Bigint and Array keys, defaults,
`dup` (counting `#hash` calls), `clear` (added) and keywords. It is checked
against MRI. Ten deliberate breaks were tried; nine failed the test. The
tenth, a Symbol scan ignoring the key's type, cannot be observed: in a
Symbol Hash it only rules out deleted entries, whose payload no Symbol has.

The test found two bugs from the AOT work. A compiled `def hash` was not
taken for a user `#hash`, since the check looked for a bytecode body.
`inherited` and `method_missing` hooks had the same problem. A single
predicate, `Method.rubyCode`, now answers "written in Ruby, compiled or not"
for all three, tested by `ruby-hooks-compiled`. It also found an interpreter
gap: a private method called with a receiver now goes to a Ruby
`method_missing`, as in MRI.

Differential fuzzing of the interpreter against MRI (the 40 fuzz programs)
found that Bigint division by a negative number rounded the wrong way:
`big.Int.DivMod` is Euclidean, and floor division is one less there, not one
more. Fixed and tested by `bigint-floor-division`. The remaining
differences were three missing methods, now ported (`Array#sum` as MRI's
`rb_ary_sum` with Kahan-Babuska summation, `Integer#divmod`, `Integer#digits`,
plus `Float#divmod`, `Float#to_int` and `Math::DomainError`; test
`divmod-digits-sum`). The 40 fuzz programs now print exactly what MRI prints,
interpreted (from 1771 differing lines) and compiled.

**Not done yet:**

- `require`: one file per program (the compiler rejects bundles for this runtime).
- Backtraces through compiled frames (no shadow frames).
- `goext/` intrinsics (`AotIntrinsicOK` is false: the call goes the normal way).
- The compiler's own behavior tests (`compiler/aot_behavior_test.go`) use
  `eval`, `require`, fibers and threads, which the runtime lacks; they run
  on the cgo runtime only.
- Interpreter → compiled calls go through the Go-method trampoline
  (`GetArgs`); an invoker that passes the registers straight to the
  fixed-arity entry would save a few ns per call.

## Bytecode compatibility and extension

- **Loading** accepts RITE major `04` and any minor up to `00`, the same
  rule as `load.c`. The reader stops at an unknown section, as C does. That
  means an extra section placed before `END` (for example `ORBX`, holding
  type hints for the AOT compiler or a source hash) **is ignored by C mruby
  as well**. Extension data can travel in a `.mrb` that vanilla mruby still
  runs.
- **oruby's `mrbc` already extends in-band.** Its compat patches emit
  `OP_DEBUG a, ORUBY_CHILLED_DEBUG_TAG, c` for chilled string literals, and
  `SSEND … n=0` for a call that looks like a variable. In `pure`, each
  `OP_DEBUG` tag goes to the handler registered for it
  (`RegisterDebugTag`); a tag with no handler is a NOP. Vanilla mruby
  prints these instructions, because `MRB_USE_DEBUG_HOOK` is off there.
- **New instructions:** bytes 109–255 are free.
  `RegisterOpcode(op, name, format, hook)` adds one, with
  `EXT1`/`EXT2`/`EXT3` decoding included. C mruby cannot run such code. So
  emit new opcodes only into binaries meant for `pure`, marked by the
  header's compiler name, and keep portable hints in `OP_DEBUG` tags or an
  extra section.

## The four areas

### 1. Parser (and compiler)

mruby master parses with Prism (`mrbgems/mruby-compiler`), then generates
code in `codegen.c` (7.5k lines, about 400 `PM_*` node cases). The plan,
in order of payoff:

1. **Now: mrbc as the build tool.** `.mrb` is the unit you ship: `oruby
   build` already produces bytecode, so `pure` runs those programs as they
   are. What is missing is runtime `eval`, `require "x.rb"`, ERB and YAML
   code; those need the next steps.
2. **Prism without cgo, from upstream C. Two options:**
   - Prism's WASM build (its JavaScript binding uses one) run by `wazero`,
     a pure Go WASM runtime.
   - Prism transpiled to Go with `modernc.org/ccgo`, the tool behind
     cgo-free SQLite.

   Either way Prism stays upstream's code, so its Ruby semantics are exact.
   The AST crosses over in Prism's serialization format. A Go deserializer
   gets generated from `config.yml`, the same way Prism generates its
   Java, JS and Rust deserializers. (`go-prism-serialize.c` already
   compiles that serializer into libmruby.)
3. **Port `codegen.c` to Go**, including oruby's codegen patches from
   `scripts/mruby_vm_compat.rb`. Acceptance test: **identical ireps** to
   `mrbc`'s for the ruby/spec and mruby test corpora, compared with
   `DumpIrep`. The rewrites `prism.go` does today on source text (flip-flops,
   `A::B ||=`, …) can become AST cases in the Go codegen instead.
4. A native Go Prism port (24k lines plus templates) is optional and late.
   Step 2 already makes the stack pure Go.

### 2. VM runner

Next steps, in order:

1. **Run mruby's own mrblib (core `mrblib/*.rb` done).** `pure/mrblib.go` embeds
   `mrblib.mrb` (all 10 files of `mruby/mrblib/*.rb`, 15 KB) via `go:embed` and
   loads it in `Open()` before `pure`'s fast Go overrides (`Array#each`/`map`/`select`,
   `Integer#times`/`upto`/`downto`, `Hash#each`, `Range#each`/`to_a`, `Symbol#to_proc`).
   The C primitives `mrblib` calls (`__update_hash`, `__svalue`, `__svalue_eq`,
   `__method_recursive?`, `__delete`, `__merge`, `__coerce_step_counter`,
   `__num_to_a`, `String#byteindex`/`index`/`getbyte`/`byteslice`/`replace`/`__sub_replace`,
   `Numeric#infinite?`/`Float#infinite?`, `Hash#compare_by_identity?`) are ported,
   giving `Enumerable`, `Comparable`, `NameError`/`NoMethodError`, `Hash#merge`/`delete`/`select`/`reject`,
   `Integer#step`/`Float#step`, and `String#each_line`/`each_byte`/`sub`/`gsub`
   (tested by `mrblib`, checked against MRI 4.1 and AOT compiled).
   Next: gembox `mrblib` files as gems are ported.
2. **Run mruby's test suite** (`mruby/test/t/*.rb` with `test/assert.rb`)
   through mrbc and `pure`, to track a pass rate. Then run ruby/spec
   through `scripts/spec_run.rb` the same way oruby does today.
3. **Fibers.** The loop is not recursive for Ruby→Ruby calls, so a fiber
   whose stack holds no Go frames is just a `Context` switch. A fiber that
   yields from inside a Go method's `Yield` needs its own goroutine.
   oruby's `fiber_go.go` already does goroutine fibers.
4. **Smaller items:**
   - default visibility after a bare `private`
   - frame-local `$~`/`$_` (svars)
   - refinements
   - per-operator redefinition flags; one flag today
   - constant inline cache
   - interrupts for signals and `Timeout` (an atomic flag checked at
     backward jumps and sends; `GoContext()` stays as it is)
   - the call-depth limit
   - `ObjectSpace` (a weak registry), finalizers (`runtime.AddCleanup`),
     `WeakMap` (the `weak` package)
5. **Speed**: the list above.

### 3. Go package API

`pure` uses oruby's names: `MrbState`, `Value`, `MrbSym`, `MrbAspec`,
`ArgsReq`/`ArgsOpt`/…, `DefineClass`, `DefineMethod` (taking `MrbFuncT`),
`DefineMethodV` (taking `MrbFuncV`), `Funcall`, `Yield`, `GetArgs*`,
`Raise`/`RaiseError`, `IVGet`/`IVSet`, `ConstGet`/`ConstSet`, `ClassOf`,
`RespondTo`. The usual gem pattern, `return mrb.Raise(mrb.EArgumentError(),
msg)`, works unchanged. Differences that are inherent:

- A class is `*RClass`, not a struct wrapping a C pointer.
- Nothing is kept alive by hand: no `mrbProcs`/`classmap` pinning maps.
- `MrbState` is still not goroutine-safe. `Inject` comes back as a channel
  the loop polls at safe points.

**To make one gem source build on both backends:**

- Add a thin facade package, `rt`, holding type aliases and wrappers, with
  one implementation per backend: the cgo root package by default, and
  `pure` under build tag `oruby_pure`.
- Gems import `rt`, not the root package.

The 50 most-used calls cover nearly all gem code (counted over `gem/` and
`goext/`). The top ones: `NilValue` 1003, `ArgsNone` 916, `Intern` 911,
`StrNew` 794, `ArgsReq` 794, `Raise` 584, `Funcall` 572, `RaiseError` 523,
`GetArgsFirst` 475, `Eval` 475, `GetArgs` 449. Port the gems in the order
`make test` lists them, and use each gem's existing `_test.go` as its
acceptance test.

### 4. C API (later)

Today `gem/capi` implements MRI's `ruby.h` over mruby's C API. Its headers
are oruby's own, and `RSTRING_PTR` and the like are already **function
calls** (`rb_capi_rstring_ptr`), so the bridge can move to Go:

- **`rb_*` functions** become cgo `//export` functions that call `pure`.
  C extensions need cgo regardless; only programs that load them pay
  for it.
- **A `VALUE` keeps the word encoding it has now** (MRI immediates for
  Fixnum, Symbol, nil, true and false). A heap object becomes a **handle**,
  an index into a table, because cgo rules forbid storing Go pointers in C
  memory.
  - Handles made during one C call are freed when it returns, like JNI
    local references.
  - `rb_gc_register_address`, `rb_global_variable` and `dmark` turn
    handles into global references.
- **String and array memory** given to C is pinned with `runtime.Pinner`
  for the length of the call. `RARRAY_PTR_USE` keeps its write-back
  semantics.
- **Not planned:** bridging *mruby's* `mruby.h` (C mrbgems) to `pure`.
  Released Ruby gems ship MRI extensions, and the MRI layer is what
  oruby already maintains.

## Production Architecture & Concurrency

- **Ultimate goal:** A Docker image that compiles a Rails application into a small native binary, handling HTTP requests with Go concurrency and free of the GVL for a major jump in concurrent request throughput.
- **Concurrency model (Option 2 — Pooled isolated `MrbState`s):** A pool of isolated `MrbState` workers (Ractor / Puma-worker model) backed by Go-level shared, thread-safe I/O and connection pools (HTTP, DB, Redis). Future optimization: frozen / copy-on-write (or channel-shared) initialized class and constant graph so production Rails workers do not duplicate static booted state.
- **Pure-gem compiler hints (beyond RBS):** Method-level annotations/hints on pure gems giving the AOT compiler stronger guarantees than RBS alone (purity, non-escaping, unboxed argument/return forms, no-redefinition / direct-call contracts) to strip Ruby overhead and emit minimal native Go code.
- **Benchmarking rule:** Include **MRI 4.1 + YJIT** in benchmark tables going forward.

## Suggested order

1. **mrblib on `pure` (core done)**, then mruby's `test/t` pass rate. This is mostly
   porting C primitives from `string.c`, `array.c`, `hash.c`, `numeric.c`
   and `kernel.c`, guided by test failures.
2. **The `rt` facade & stdlib gem waves 1–5 (done)** (`rt/cgo.go`, `rt/pure.go`, `pure/gems.go`, `pure/orb.go`):
   - **Stdlib (20 packages + `gem/rb`):** `gem/base64`, `gem/digest`, `gem/zlibgo`, `gem/json`, `gem/env`, `gem/regexp`, `gem/regexp/full`, `gem/uri`, `gem/time` (including full `Time.parse`), `gem/date`, `gem/strscan`, `gem/erubi`, `gem/rack` (`oruby/rack`), `gem/http`, `gem/yaml`, `gem/bigdecimal`, `gem/racc`, `gem/marshal`, `gem/nethttp` (`OpenSSL` core; `Net::HTTP` awaits `gem/socket`), `gem/io` (`StringIO`, `IO`, pure-Go `golang.org/x/sys/unix` descriptors), `gem/io/file` (`File`, `Dir`, `FileTest`), and `gem/rb` (using `precompiled.orb` via pure-Go `.orb` reader) — all build and pass on both cgo and `CGO_ENABLED=0 -tags oruby_pure`.
   - **`goext/`:** `goext/bcrypt`, `goext/nokogiri`, `goext/hiredis`, `goext/msgpack`, and `goext/pg` (`CGO_ENABLED=0 -tags oruby_pure`), plus `goext/sqlite3` (`mattn/go-sqlite3`, explicit cgo exception under `CGO_ENABLED=1 -tags oruby_pure`, still using the pure-Go Ruby VM without libmruby/GVL, with a refcounted shared `*sql.DB` pool + WAL mode + per-worker `*sql.Conn` in `goext/sqlite3/pool.go`).
   - **Pure Concurrency (Two-Tier Model, done):**
     - **Tier A (`pure/thread.go`, `pure/concurrency.go`):** Each Ruby thread runs on a Go goroutine. Channels transfer exclusive ownership of the interpreter at waits, `Thread.pass`, and Go-only `Blocking` calls, including the Rack listener wait. Scheduling is cooperative. A mounted bundle's `concurrent-ruby` supplies its executors, with the built-in Go primitives available for states without that library.
     - **Tier B (`pure/shared_cache.go`, `gem/rack/pool_pure.go`):** Process-wide goroutine-safe `ORuby::SharedCache` (bounded LRU + optional TTL storing immutable `[]byte` values) and reusable `rack.PurePool` (`http.Handler` backed by pooled isolated `pure.MrbState` workers).
3. **Speed, AOT bundles & `oruby build --runtime=pure` (done)**:
   - Predecoding, inline caches, smaller `Value`, `-runtime pure -bundle` multi-file `require` / `require_relative` (verified by `TestAOTBundle`), `oruby build --target=native --runtime=pure` (`runtime: pure` in `oruby.yml`, verified by `TestBuildNativePure`), `oruby build --target=exe --runtime=pure` (verified by `TestBuildExePure`), `oruby build --target=exe|native --runtime=pure --go-ext=...` (with automatic `CGO_ENABLED=1` when any selected `goext` has `PureGo: false` such as `sqlite3` and `CGO_ENABLED=0` otherwise, verified by `TestBuildExePureWithGoExt`), direct recursive-descent `JSON.parse` + zero-copy `JSON.generate` (`StrNewOwned` in `gem/json/json_pure.go`), and AOT `Digest::SHA256.hexdigest` + `Base64.strict_encode64` / `strict_decode64` intrinsics (`pure/aot_core.go`, `compiler/intrinsics.go`).
   - Vertical slice `bench/pure_http/` (`CGO_ENABLED=0 -tags oruby_pure -ldflags="-s -w" -trimpath` over Go `net/http` + pooled `pure.MrbState` workers + AOT-bundled Ruby `handle_request` using `json` + `digest`):
     - **Binary size:** `8,595,074` bytes (`8.2 MiB`)
     - **In-proc (`1` worker):** `1,188,378.8 calls/s` (up **3.04x** from `391,238.5 calls/s`; MRI 4.0 interp: `1,413,691.5 calls/s`; MRI 4.0 + YJIT: `1,672,980.8 calls/s`)
     - **HTTP loopback (`GOMAXPROCS=10`, 10 workers):**
       - `c=1`: `30,556.2 req/s` (`p50=31us`, `p99=75us`) vs MRI+YJIT `36,999.1 req/s` (`p50=26us`, `p99=52us`) vs MRI interp `53,906.4 req/s` (`p50=18us`, `p99=28us`)
       - `c=8`: `104,792.9 req/s` (`p50=69us`, `p99=224us`, **1.34x** MRI+YJIT, **1.80x** MRI interp) vs MRI+YJIT `78,157.5 req/s` (`p50=95us`, `p99=249us`, GVL-bound) vs MRI interp `58,348.5 req/s` (`p50=133us`, `p99=248us`, GVL-bound)
       - `c=32`: `149,721.5 req/s` (`p50=169us`, `p99=991us`, **1.99x** MRI+YJIT) vs MRI+YJIT `75,379.4 req/s` (`p50=391us`, `p99=852us`, GVL-bound)
   - Vertical slice #2 `bench/pure_rack_sqlite/` (`CGO_ENABLED=1 -tags oruby_pure -ldflags="-s -w" -trimpath`, `rack.PurePool` + `goext/sqlite3` shared WAL pool + `ORuby::SharedCache` + `gem/json`, compared against MRI 4.0.10 + YJIT + Puma 8.1.2 `-t 4:10 -w 0`):
     - **Binary size:** `9.4 MiB`
     - `GET /health`: `c=1: 28,957.0 req/s` (`p50=33us`), `c=8: 101,889.7 req/s` (`p50=70us`, **2.37x** Puma+YJIT `42,994.5 req/s`), `c=32: 133,178.7 req/s` (`p50=182us`, **3.02x** Puma+YJIT `44,066.3 req/s`), `err=0`
     - `GET /posts/cached` (`ORuby::SharedCache`): `c=1: 28,199.8 req/s` (`p50=33us`), `c=8: 99,916.9 req/s` (`p50=72us`, **2.57x** Puma+YJIT `38,907.0 req/s`), `c=32: 137,480.4 req/s` (`p50=182us`, **3.24x** Puma+YJIT `42,386.0 req/s`), `err=0`
     - `GET /posts` (SQLite3 WAL `SELECT LIMIT 20` + `JSON.generate`): `c=1: 18,267.0 req/s` (`p50=52us`), `c=8: 67,297.2 req/s` (`p50=102us`), `c=32: 89,834.2 req/s` (`p50=260us`), `err=0`
     - `POST /posts` (SQLite3 WAL `INSERT` + cache delete): `c=1: 16,511.5 req/s` (`p50=52us`), `c=8: 18,981.0 req/s` (`p50=52us`), `err=0`
   - **ActiveSupport 8.1 pure boot climb (`gem/rack/activesupport_pure_test.go`, `CGO_ENABLED=0 -tags oruby_pure`):** Real `activesupport-8.1.4.1` (`version`, `core_ext/object/blank`, `concern`, `inflector`, `core_ext/hash/indifferent_access`) + `i18n-1.15.2` boot and pass assertions (`blank?`/`present?`, `camelize`/`underscore`/`pluralize`, `HashWithIndifferentAccess`), enabled by `Set` (`pure/set.go`), `Module#autoload`/`Kernel#autoload` (`pure/state_vars.go`), `Module#extend_object`/`Kernel#extend` hooks, `Fiber` storage shim (`pure/concurrency.go`), `Kernel#__dir__`, `Kernel#caller`/`caller_locations` + `Thread::Backtrace::Location`, `Encoding::GB18030` & friends, `Kernel.__oruby_regexp_part`, `Array#{compact,compact!,delete,prepend,append,flatten,flatten!}`, `Hash#{update,merge!,merge,replace,store,default,default=,default_proc,default_proc=}`, `String#{capitalize!,tr,tr!}`, and `Symbol#{size,empty?,name}`.
   - **Stdlib wave 6 (`gem/process`, `gem/socket`, `gem/stdlib` on `CGO_ENABLED=0 -tags oruby_pure`):** `gem/process/process_pure.go` (`Process`, `Process::Status`, `pid`/`ppid`/`uid`/`gid`/`clock_gettime`/`spawn`/`wait2`/`kill`/`daemon`), `gem/socket/socket_pure.go` (`SocketError`, `BasicSocket`, `IPSocket`, `TCPSocket`, `TCPServer`, `UDPSocket`, `Socket`, `Addrinfo` over Go `net`), and `gem/stdlib/stdlib_pure.go` (pure stdlib bundle + `SecureRandom`, `FileUtils`, `RbConfig`, `Etc`, `Logger`, `IPAddr`, `OpenStruct`, `CGI`, `Zlib` -> `gem/zlibgo`).
   - **Rails 8.1 `ActionController::API` & `ActiveRecord` pure climbs:**
     - `gem/rack/actionpack_pure_test.go` (`CGO_ENABLED=0 -tags oruby_pure`): Boots real `rack-3.2.8` + `activesupport` + `activemodel` + `actionpack` + `actionview` (`8.1.4.1`), draws routes, and dispatches `PostsController#index` returning HTTP `200`, `application/json`, `{"status":"ok","items":[1,2,3]}`.
     - `goext/sqlite3/activerecord_pure_test.go` (`CGO_ENABLED=1 -tags oruby_pure`): Boots real `ActiveRecord 8.1.4.1` over `goext/sqlite3` (`establish_connection(adapter: "sqlite3", database: ":memory:")`), runs `ActiveRecord::Schema.define` (`create_table :posts` + `InternalMetadata`), and executes `Post.create!`, `where`, `find`, `update!`, and `destroy!`.
     - `goext/sqlite3/rails_api_pure_test.go` (`CGO_ENABLED=1 -tags oruby_pure`, `TestRailsAPIPureConcurrent`): Boots a 4-worker `rack.PurePool` of isolated Rails 8.1 `ActionController::API` + `ActiveRecord` + `ActionDispatch::Routing::RouteSet` workers backed by a temp-file `goext/sqlite3` WAL database, verifying full REST CRUD (`POST`/`GET`/`GET/:id`/`PATCH/:id`/`DELETE/:id`) and 80 concurrent HTTP requests (`8` goroutines) with `0` errors (`0.74s`).
     - **Vertical slice #3 `bench/pure_rails_api/`** (`CGO_ENABLED=1 -tags oruby_pure -ldflags="-s -w" -trimpath`, `rack.PurePool` 10 workers + `ActionDispatch::Routing::RouteSet` + `ActionController::API` + `ActiveRecord 8.1.4.1` + `goext/sqlite3` WAL, compared against MRI 4.0.10 + YJIT + Puma 8.1.2 `-t 4:10 -w 0` on the identical `ruby/app.rb`):
       - **Binary size:** `14.5 MiB` (`15,235,170` bytes); 10-worker pool boot: `851 ms`
       - `GET /health` (`ActionController::API` JSON): `c=1: 7,651.8 req/s` (`p50=123us`), `c=8: 30,014.6 req/s` (`p50=199us`, **1.33x** Puma+YJIT `22,548.3 req/s`), `c=32: 34,745.2 req/s` (`p50=677us`, **1.50x** Puma+YJIT `23,159.4 req/s`), `err=0`
       - `GET /posts` (AR `order(id: :desc).limit(20)` + JSON): `c=1: 1,677.1 req/s` (`p50=559us`), `c=8: 9,304.0 req/s` (`p50=669us`), `c=32: 10,148.1 req/s` (`p50=2242us`, **1.01x** Puma+YJIT `10,056.2 req/s`), `err=0`
       - `GET /posts/1` (AR `find` + JSON): `c=1: 3,691.9 req/s` (`p50=251us`), `c=8: 14,716.3 req/s` (`p50=377us`), `c=32: 15,432.9 req/s` (`p50=1429us`, **0.98x** Puma+YJIT `15,720.0 req/s`), `err=0`
       - `POST /posts` (AR `create!` + JSON): `c=1: 2,148.9 req/s` (`p50=441us`), `c=8: 4,397.5 req/s` (`p50=437us`), `c=32: 5,154.5 req/s` (`p50=4290us`) vs Puma+YJIT `8,096.5 req/s`, `err=0`
       - Added `String#{squeeze,squeeze!}` (`pure/string_methods.go`) and `Symbol#{downcase,upcase,capitalize,swapcase}` (`pure/symbol_methods.go`).
       - Full side-by-side table (also against Puma `-w 4`), profiling method, the three fixes of 2026-12-02 and the remaining bottlenecks: see **Rails 8.1 API benchmark** at the end of this file.
     - **`Net::HTTP` + HTTPS (`gem/nethttp/nethttp_pure_test.go`, `CGO_ENABLED=0 -tags oruby_pure`):** `Net::HTTP.get`, `Net::HTTP.post`, and `Net::HTTP.start(..., use_ssl: true)` over `Net::TLSSocket` (`crypto/tls`) + `BasicSocket#{read_nonblock,write_nonblock,wait_readable,wait_writable,fileno}`, `IO::TimeoutError`, `Kernel#{catch,throw,__implicit}`, and `Hash.try_convert`.
     - **Bounded recursive `\g<...>` pure-Go regexp fallback (`gem/regexp/calls.go`, `gem/regexp/full/native_nocgo.go`):** `TranslateFullBounded(..., 4)` unrolls recursive subexpression calls (such as `ActiveRecord::ConnectionAdapters::SQLite3::Quoting` and `Rack::Lint`) up to depth 4 in pure Go when `oruby_pure` / `!cgo` is active.
     - Core VM & Ruby additions unlocked by Rails 8.1 & `Net::HTTP`: `Enumerator`/`Enumerator::Yielder`, `Method`/`UnboundMethod`, `GC`/`ObjectSpace`/`WeakMap`, `defineClassVM`/`defineModuleVM` triggering pending `autoload`s + `regs` stack reload, lexical `cref` propagation for `class_eval`/`module_eval`/`instance_eval` strings, bare `private`/`public`/`protected` visibility tracking on `CallInfo.vis`, `RClass.AttachType` unwrapping `reflect.Func` return types, `Object#send` keyword argument forwarding (`FuncallArgvKw`), `BasicObject#instance_exec`, `Struct` subclass `new`, `Kernel#{Integer,Float,String,<=>,__callee__,__method__,respond_to_missing?,__oruby_bta?}`, `Thread#status`, `Exception#set_backtrace`, `Enumerable#{first,one?,count,sort_by,reverse_each,filter_map,flat_map,to_h,entries,group_by,each_with_object}`, `Array#zip` & `__case_eqq`, `Hash#{compare_by_identity,transform_keys,transform_values,keep_if,delete_if,select!,reject!}`, `String#{count,ord,valid_encoding?}`, `Symbol#{=~,match,match?}`, and eager `Monitor`/`MonitorMixin` initialization.
     - **Full `rails new --api` skeleton & `oruby build --runtime=pure --go-ext=sqlite3` packaging (`goext/sqlite3/railties_pure_test.go`, `cmd/orubyc/native_test.go`):**
       - `TestRailsNewAPISkeletonPure` (`0.62s`): Boots `Rails.application.initialize!` with real `railties-8.1.4.1` + `zeitwerk-2.8.3`, `config.ru`, `config/application.rb`, `config/environment.rb`, `config/routes.rb`, `config/database.yml` (ERB + YAML), and Zeitwerk-autoloaded `app/models/post.rb` + `app/controllers/{health,posts}_controller.rb`, serving `GET /health`, `POST /posts`, `GET /posts`, and `GET /posts/:id` over `rack.NewPurePool` + `goext/sqlite3`.
       - `TestBuildExePureRailsAPI` (`1.34s`): Packages the `rails new --api` skeleton via `oruby build --target=exe --runtime=pure --go-ext=sqlite3 --no-gems` (with `gem/stdlib` linked in `cmd/orubyc/binary.go` and `mrb.EvalCompiler()` wired into `Kernel#{require,require_relative,load}`), executes the built binary (`ORUBY_EVAL_COMPILER`), and verifies `GET /health`, `POST /posts`, and `GET /posts` JSON responses.
       - VM & stdlib additions unlocked: `Array#pack`/`String#unpack`/`String#unpack1` (`pure/pack.go`), `Module#ruby2_keywords` + `Hash.ruby2_keywords_hash`/`ruby2_keywords_hash?`, `$LOADED_FEATURES`/`$"`/`$LOAD_PATH`/`$:` init in `Open()`, `Kernel#{yield_self,then}`, 3-arg `Kernel#raise`, `Kernel#{require,require_relative,load}` `$LOAD_PATH` + `EvalCompiler` support, `Array#{sort_by!,replace}`, `String#prepend`, `Module#autoload?(name, inherit)`, `Class.new(superclass)` + `inherited` hook, `objDup` `initialize_copy` hook, `Proc#{parameters,source_location}`, `Exception#backtrace_locations`, `Symbol#{[],slice}`, `Encoding.{default_external,default_external=,default_internal,default_internal=,locale_charmap}`, `mrb.Value(time.Time)` `CData` wrapping, `Time.at` 3-arg + `Time#subsec` (`gem/time/time.go`), `YAML.{load,safe_load,unsafe_load,...}` `ArgsKey` (`gem/yaml/yaml.go`), `ERB#{filename,filename=,lineno,lineno=,location=}` (`gem/erubi/erb.go`), `io/console/size` (`gem/stdlib/stdlib_pure.go`), `Concurrent::ReadWriteLock` + `Concurrent::Map#each`/`each_pair`, `GetMID()` frameless fix, `proxyClassMethodToStat` (`gem/io/file/file.go`), `__method__`/`__callee__`/`require_relative` `needsFrame` fix, and `collectCallerFrames` AOT `<main>` bottom frame fallback.
4. **Runtime `eval` / `class_eval` / `instance_eval` (coprocess bridge done; pure-Go Prism+codegen future)**:
   - Pluggable `pure.EvalCompiler` (`pure/eval.go`) + persistent `orubyc --eval-server` coprocess (`cmd/orubyc/eval_server.go`) with `sync.Map` bytecode cache (verified by `TestEvalCompilerSubprocess`). Future: swap in Prism through wazero/ccgo + pure-Go `codegen.go` behind the same `EvalCompiler` interface.
5. **The C-API bridge** over handles.

## Rails 8.1 API benchmark (historical, 2026-12-02)

The original fixture and commands in this historical benchmark were retired. For new Rails comparisons use `scripts/create-blog` to generate a disposable fixture under `tmp/rails/`.

The same `ruby/app.rb` (`ActionDispatch::Routing::RouteSet` +
`ActionController::API` + `ActiveRecord 8.1.4.1`, SQLite3 WAL) runs on
`oruby_pure` (`rack.PurePool`, 10 isolated `pure.MrbState` workers,
`goext/sqlite3`) and on MRI 4.0.10 + YJIT + Puma 8.1.2 (`-e production`,
`-t 4:10`, via `ruby/config.ru`). One Go client drives both
(`-bench` in-process for pure, `-target` for Puma), 3 s per cell, on a Mac
mini with 4 performance + 6 efficiency cores (`GOMAXPROCS=10`). MRI 4.1
with YJIT is not available locally (the `4.1.0-preview1` build has no YJIT,
and the Rails gems are installed under 4.0.10), so 4.0.10 + YJIT stands in
as in the earlier slices.

Binary: `CGO_ENABLED=1 -tags oruby_pure -ldflags="-s -w" -trimpath`,
**15,450,354 bytes (14.7 MiB)**; 10-worker boot 0.8–0.95 s.

req/s, with p50 / p99 latency in µs. *Before* is this morning's build, *after*
has the three fixes below.

| Route | c | pure before | pure after | Puma+YJIT `-w 0` | Puma+YJIT `-w 4` |
|---|---|---|---|---|---|
| `GET /health` | 1 | 7,528 (125 / 211) | 8,014 (120 / 167) | 15,271 (61 / 182) | 13,132 (62 / 246) |
| | 8 | 30,037 (191 / 861) | 32,413 (188 / 741) | 22,577 (341 / 715) | 46,052 (154 / 476) |
| | 32 | 35,198 (673 / 4,399) | **38,087** (627 / 3,936) | 23,178 (1,344 / 1,974) | 56,701 (526 / 1,356) |
| `GET /posts` (20 rows) | 1 | 2,197 (418 / 737) | 2,349 (406 / 639) | 8,351 (110 / 300) | 8,138 (109 / 368) |
| | 8 | 9,319 (654 / 2,862) | 10,286 (538 / 2,483) | 10,011 (769 / 1,457) | 24,575 (291 / 924) |
| | 32 | 10,245 (2,287 / 15,468) | **11,401** (2,044 / 14,321) | 10,208 (3,058 / 4,075) | 27,927 (1,074 / 2,799) |
| `GET /posts/1` | 1 | 3,615 (262 / 551) | 3,917 (257 / 385) | 11,482 (81 / 232) | 11,380 (82 / 228) |
| | 8 | 14,999 (365 / 2,030) | 17,220 (320 / 1,525) | 15,334 (501 / 1,124) | 34,766 (205 / 601) |
| | 32 | 18,394 (1,297 / 8,356) | **20,730** (1,169 / 7,453) | 15,658 (1,973 / 3,028) | 41,300 (724 / 1,865) |
| `POST /posts` | 1 | 1,815 (501 / 916) | 1,979 (483 / 805) | 7,133 (128 / 321) | 6,921 (132 / 320) |
| | 8 | 4,454 (470 / 21,534) | **5,934** (1,202 / 5,319) | 8,275 (910 / 2,086) | 10,819 (210 / 5,592) |
| | 32 | 4,799 (4,721 / 41,390) | **5,835** (4,873 / 18,233) | 7,434 (3,826 / 10,316) | 9,139 (1,556 / 25,135) |

At c=32, pure after the fixes against single-process Puma+YJIT: `/health`
**1.64×**, `/posts` **1.12×**, `/posts/1` **1.32×**, `POST` **0.78×**. Against
4 Puma processes it is 0.67×, 0.41×, 0.50× and 0.64×. Pure wins only
because it has no GVL. Per request it does 2–4× the CPU work of MRI+YJIT
(c=1 column), so multi-process Puma beats it. **CPU per request is the
target.**

### How to profile it (and what not to trust)

- **Go CPU profiles over loopback HTTP are wrong on macOS.** The process-wide
  `SIGPROF` lands on threads coming out of syscalls and cgo calls: 52–73% of
  samples showed up as `syscall.write` (`response.finishRequest`), about
  85 µs per write, which `/usr/bin/time` contradicted (that time was user
  CPU, not sys). In-process, `/posts/1` charged 70% to `sqlite3_step` via
  `runtime.cgocall` the same way.
- **`-inproc`** (`bench/pure_rails_api/main.go`) calls `pool.ServeHTTP`
  directly with `httptest` recorders, with no sockets, and prints µs, allocs
  and bytes per request. `GET /health` has no cgo, so its in-process CPU
  profile is clean. Heap profiles are allocation-sampled and are
  trustworthy. Diff a 1 s and a 4 s run (`pprof -diff_base`) to drop the
  boot's allocations.
- **`-callprof N`** with `-tags pure_callprof` (`pure/callprof_on.go`) counts
  sends per request by `Class#method`, plus sends that found no method
  (`MISSING`). Without the tag, `callProfEnabled` is a `false` constant and
  the counting compiles out (Fib25 / DeepDispatch / Objects / Blocks /
  Hash* unchanged, ±0.5%).

In-process (c=1; `POST` also at c=8), before → after:

| Route | µs / request | allocs / request | bytes / request |
|---|---|---|---|
| `GET /health` | 93.3 → 85.8 | 979 → **745** | 56.4 K → 48.9 K |
| `GET /posts` | 341.6 → 321.0 | 3,694 → **3,000** | 225 K → 204 K |
| `GET /posts/1` | 185.6 → 177.4 | 1,714 → **1,397** | 104 K → 94 K |
| `POST /posts` | 402.9 → 385.1 | 2,923 → **2,369** | 181 K → 163 K |
| `POST /posts` c=8 | 4,583 → **7,235 req/s** | | |

### Fixes (2026-12-02)

1. **Frozen string literals** (`code.go` `opFString`, `string.go`
   `fstringLiteral`, `aot_core.go` `AotFStringLiteral`, compiler
   `foldFrozenLiteral`). Under `# frozen_string_literal: true`, which almost
   every Rails file has, prism.go rewrites each literal to `"lit".-@`.
   oruby's mrbc compiles that to `STRING; DEBUG <chilled>; SEND0 :-@`, which
   made two copies per evaluation where MRI makes none (46 `String#-@` per
   `/health`). The decoder fuses the sequence into `opFString`: one frozen
   String per content per state (MRI's fstring table), cached per site
   under `String`'s method serial. The builtin `-@` is marked
   `methodStrUminus`, so a redefinition or a prepended `-@` falls back to
   `STRING` plus the send. Compiled code (`-runtime pure`) does the same
   through one helper call. Test: `frozen-literal-uminus` (checked against
   MRI, and it fails when the fusion or the serial guard is removed).
   −19% allocations on `/health`.
2. **No argument copy in `vmEnter`** (`vm_enter.go`). The general path
   (optional, rest, post, keyword parameters) copied the arguments to a new
   slice on every call (14% of request allocations). The moves are all
   `copy()`s ordered before anything overwrites their source, and the rest
   Array is a copy. Test: `enter-args-in-place` (rest/post/optional
   overlaps, packed calls, keywords, block auto-splat).
3. **Writer queue for shared SQLite files** (`goext/sqlite3/writer.go`).
   Rails 8 opens write transactions with `BEGIN IMMEDIATE`. With 8 workers,
   the second writer slept in SQLite's busy handler (1, 2, 5 … 100 ms
   back-off) while the lock was free. A per-file Go semaphore is now taken
   at an IMMEDIATE/EXCLUSIVE `BEGIN` and released as soon as the connection
   is back in autocommit. After the busy timeout a writer proceeds without
   it, so nothing can wait forever. Test: `TestSQLite3WriterQueue` (fails
   without the release). `POST` c=8 +33% over HTTP, p99 21.5 → 5.3 ms.

### Compiled apps do not chill string literals (2026-12-02)

A compiled app is a Go app: it is profiled and debugged with Go tools, and
Ruby-level debugging of compiled code will come separately (an unoptimized
runtime that follows the Go code, or similar). The compiler therefore no
longer emits `AotChillString`. A literal in compiled code is a plain
mutable String, with no deprecation warning on mutation and no
`--debug-frozen-string-literal` origin. This removes one cgo call per
literal evaluation on the cgo runtime. oruby's `OP_DEBUG 0xce` tag stays,
as a compile-time marker for the literal folds and type inference.
`pure.AotChilledLiteralTag` (a dead `0x4348`) is gone. `AotChillString`
stays as a no-op for previously generated code.

### Lazy blocks (2026-12-02)

**Measure bytes, not objects.** Go's GC cost follows bytes allocated. Stage
A below (one allocation for a block's `RProc` and its frame's `REnv`, 184
bytes in a 192-byte size class) cut allocations 12–18%, but did not move
the time. Inline env slots, which saved the `unshare` allocation at the
cost of bytes, were neutral, so they were dropped. At c=8, `GOGC=400` alone
gave +20% (RSS 713 MB → 1.76 GB).

**Design** (`proc.go`, `code.go`, `vm_enter.go`, `args.go`, `context.go`):

- An `OP_BLOCK` whose proc goes straight into the next call (`SENDB`,
  `SSENDB` or `SUPER` with that register as the block slot) is **lazy**
  (`procLazy`; the decoder marks it with `c=1`). A frame's first closure is
  allocated together with the frame's env (`procEnv`). For a lazy block,
  `REnv.pe` points back to the pair.
- When the frame returns, `Context.releaseEnv` clears the pair and puts it
  on a per-context free list (64 entries). That skips both the allocation
  and the copy of the locals. This happens only if neither the block nor
  its env **escaped**.
- **Escapes** (`escapeProc` marks the proc, its env, every Proc in that
  env's slots and its `upper` chain):
  - an `&blk` parameter, unless the method only hands the block on
    (below)
  - `BLKPUSH` not immediately followed by `BLKCALL` (plain `yield` does
    not escape)
  - `GetArgsBlock`, the default for all Go code; pure's own iterators
    that only call the block use `iterBlock` instead: Array, Hash (not
    `Hash.new`), `Integer#times`/`upto`/`downto`, `String#each_*`,
    `Range#each`, `Set#each`, `catch`, `loop`, `tap`, `then`, `Mutex`,
    `Monitor`, `Concurrent::Map` (not its `initialize`), `ReadWriteLock`
  - `proc`/`lambda`/`Proc.new` taking the caller's block
  - every non-lazy closure, method body or class body at creation (a
    lambda or a `def` inside a block keeps its env or its lexical
    parents)
- **`&blk` parameters that only hand the block on**
  (`MrbState.blockParamSafe`, decided once per irep on the raw
  bytecode). The parameter's local may be read only by a `MOVE X, L` (or,
  in a closure, `GETUPVAR X, L`) immediately followed by a send or super
  with `X` as its block slot, a `JMPIF`/`JMPNOT`/`JMPNIL X`, or
  `X.call(args)`. Any other mention of the local, a `SETUPVAR` of it, or an
  eval-like send makes the parameter unsafe. A closure that forwards the
  block and then escapes takes the block along through the env slot
  walk.
- **Safety net:** `-tags pure_lazycheck` poisons a pair instead of reusing
  it. Calling a poisoned block (`vmCallProc`, the inlined `BLKCALL`,
  `CallProc`) or reaching its env (`uvenv`) panics with "missed escape".
  The pure tests, all 23 pure gem packages, the sqlite3/Rails tests and the
  Rails bench run clean under it.
- **Accounting:** with `-tags pure_callprof`, `-callprof` also prints env
  pops (recyclable or escaped) and escape reasons per request.

Test: `lazy-block-escapes` in `vm_test.go`. It covers every capture path,
each from its own frame, since only a frame's first block is reused, and it
churns the free list before calling the captured blocks. It is checked
against MRI. Removing any escape rule (non-lazy closures, `GetArgsBlock`,
`&blk`, the env slot walk, the forwarding analysis's `MOVE`, `GETUPVAR`
and `a == L` checks) makes it fail: wrong values in the normal build, a
"missed escape" panic under `pure_lazycheck`.

Envs reused per request: `/posts/1` 88 of 102, `/posts` 217 of 274. The
remaining escapes are mostly `fetch`-style `&blk` methods that store or
return the block.

In-process, before lazy blocks → after (bytes are deterministic; c=1
times are noisy on this machine):

| Route | bytes / request | allocs / request | c=8 req/s |
|---|---|---|---|
| `GET /health` | 48.9 K → **39.0 K** (−20%) | 745 → 622 | 47,759 → 48,962 |
| `GET /posts` | 204 K → **137 K** (−33%) | 3,000 → 2,202 | 11,673 → **13,080** |
| `GET /posts/1` | 93.8 K → **69.6 K** (−26%) | 1,397 → 1,103 | 21,825 → **24,001** |
| `POST /posts` | 163 K → **125 K** (−23%) | 2,369 → 1,886 | 7,196 (writer queue) |

A gap found on the way, unrelated to lazy blocks: a blockless enumerator
chain (`each_with_index.map { }`) raised "no block given". It is fixed
below, under *Gaps fixed*. (An earlier note here, that `yield` from a
closure outliving its method fails, was wrong: that works.)

### Frame-local, lazy `$~` (2026-12-02)

`$1`–`$9`, `$&`, `` $` `` and `$'` were already computed on read (oruby's
mrbc compiles them to `$~.__group(n)`, `$~.pre_match`, …). Only `$~` itself
was eager, and in pure it was a plain global, so a helper method's `=~`
replaced its caller's `$~`. Now (`svar.go`):

- `$~` lives in a **method frame's** `CallInfo.svar`. A block shares its
  method's `$~`; the frame is found through the block's env, as MRI keeps
  svars in the method's local env. A Go method sets and reads its nearest
  Ruby caller's. A block whose method has returned uses its own frame.
  `GVGet`/`GVSet` (and so `GETGV`/`SETGV`) route `$~` there, so gem code
  that sets `$~` became frame-local unchanged. `cipush` and the two
  inlined-call fast paths clear the slot.
- The slot can hold a `LazyValue`. `gem/regexp` (`lastmatch.go`,
  `matchLazy`) leaves a pending match ({regexp, subject, offsets, encoding,
  `@regexp`}) for `String#=~`, `Regexp#=~`, `Regexp#===` and
  `String#index(re)`, which need only the offsets. The MatchData is built
  when `$~`, `$1`, `Regexp.last_match` and so on are read. The cgo runtime
  builds it at once (`lastmatch_cgo.go`), so its behaviour is unchanged.
  `match`, `sub`/`gsub` and `scan` still build eagerly; they return or
  yield the MatchData anyway.
- Test: `gem/regexp` `TestLastMatchFrameLocalLazy`. Its output is MRI
  4.1's: a called method does not replace the caller's `$~`, a block shares
  its method's, a new frame starts with nil, repeated calls through the
  inlined path, `=~`/`===`/`index`/named groups/`Regexp.last_match`. It
  fails with a global `$~`, with blocks owning their own `$~`, with a
  pending match that is never built, or without the fast-path reset.
- `BenchmarkMatchOperator` (1,000 `=~` whose `$~` is never read): 25.9 →
  22.9 allocations per match, 82 fewer bytes per match, about 8% faster.
  The Rails request path makes almost no `=~` (16 `match?`, which never set
  `$~`, and 3 `match`, which return the MatchData), so the Rails numbers do
  not move. The remaining ~23 allocations per match are in the regexp
  engine (regexp2 match objects) and the subject string.

### Lever 1: allocations against MRI (2026-12-02)

Plan (agreed): first get allocations close to MRI's, then compile Rails
ahead of time, then add Go intrinsics for Rails hot paths.

**Per request, by type.** MRI counts Ruby objects with
`ObjectSpace.count_objects` and GC off. `/health`: 42 Arrays, 39 Strings,
22 Hashes, 12 objects, 12 internal (Procs and envs), 9 data, 4 MatchData.
`/posts/1`: 63, 49, 34, 18, 18, 9, 4. pure (heap-profile diff, boot
excluded) makes about twice as many of each: every Array, String and Hash
is a header plus a separate backing allocation, where MRI keeps small ones
inline.

**Harness fix.** `httptest.NewRequest` wraps each request in a 4 KB
`bufio.Reader`, which counted against pure. `-inproc` now uses
`http.NewRequest` and a status-only writer. All numbers below exclude it.

Done, each with a test checked against MRI and confirmed to fail when the
fix is removed:

- **`String#split` with a regexp** probed `__encoding_binary?` by send.
  pure has no such method, so each probe built and rescued a NoMethodError.
  It is now an `rt.StrBinary` flag check (`gem/regexp`, both runtimes).
- **Keyword arguments** (`vm_send.go`, `vm_enter.go`, `CallInfo.kwbuf`):
  - Literal `k: v` pairs sent to a bytecode method with declared keywords
    and no `**rest` are passed **without a Hash**: copied into the new
    frame's reused `kwbuf`. `KARG`/`KEY_P`/`KEYEND` read them, with a
    consumed-bit mask, the last of a repeated key winning, and unknown keys
    raising as before.
  - Go methods, `**rest`, `method_missing`, visibility failures, compiled
    methods and `**h` splats still get a Hash packed for the call. That Hash
    is fresh (`kwFresh`), so the callee no longer copies it.
  - A method with keywords called without any no longer allocates an empty
    Hash, unless it has `**rest`.
  - Call-site fast paths are chosen from the call as written (a keyword
    call never gets one), and they clear `nkw`.
  - Tests: `kwargs-no-copies`, `kwargs-unpacked`. Packed `*args` plus
    keywords plus a block is covered too: an early version put the block in
    the wrong register, which broke ActiveSupport's `mattr_accessor`, and the
    pure Rails tests caught it.
- **`Proc#call` forwards keyword arguments** (`CallProcKw`). It dropped
  them before, so `yield(a: 1)` into `{ |a: 0| }` gave 0. It also no longer
  copies its arguments.
- **zsuper** (`vmArgary`) builds its argument Array at the exact size. It
  used to grow it by `append`, then copy it. Test: `zsuper-argary`.
- **`Symbol#to_s`/`#name`/`#id2name` and `Module#name`** return the
  state's one frozen String per content (`fstring`, shared with frozen
  literals), as MRI 4.1 does. `Symbol#to_s` is frozen in 4.1. Test:
  `name-fstrings`.
- **sqlite3 `Statement#columns`/`#types`** are memoized per statement, as
  the gem does (`@__columns`), and rebuilt only when the names change.
  Test: `TestSQLite3StatementColumnsMemoized`.
- **The Rack dispatcher** resolves `ORuby::Rack` once per worker, not on
  every request.

In-process, per request, from the honest baseline (harness fixed) to now:

| Route | allocs | bytes | MRI objects |
|---|---|---|---|
| `GET /health` | 595 → 541 | 32.7 K → 30.7 K | 153 |
| `GET /posts` | 2,175 → 2,001 | 129.8 K → 120.7 K | 532 |
| `GET /posts/1` | 1,076 → 928 | 63.3 K → 54.9 K | 208 |
| `POST /posts` | 1,853 → 1,632 | 119.0 K → 103.9 K | 333 |

Since the start of the day (before the frozen-literal fix), `/posts/1` has
gone from 1,714 allocations and 104 KB to 928 and 55 KB. Most of what
remains is structural: a 16-byte `Value` (MRI: 8) and two allocations per
Array, String or Hash. Making those inline would cut object counts but not
bytes, which is what Go's GC cost follows. Lever 1 has reached diminishing
returns, so lever 2 (compiled Rails) and lever 3 (Go hot paths) are next.

### Lever 2: compiled Rails on pure (2026-12-02)

`bench/pure_rails_api/gen_aot.sh` compiles `ruby/app.rb` and the Rails
files it reaches into `railsaot/` (generated, ignored): 896 files, about
1.25 M lines of Go in group packages. `-tags railsaot` plus `-aot` boots
each worker from the bundle instead of evaluating the sources. The static
resolver follows `require`. Files that ActiveSupport's `autoload` reaches
are listed in `aot_add.txt`, taken from a `BENCH_TRACE_LOAD=1` run, and
passed to `-add`. A build takes about 25 s and 0.6 GB. The binary is 68 MB.

Fixed to get there. Each fix has a test checked against MRI (runTests
entries also run compiled in `TestAOTPrograms`) or was found and confirmed
on the Rails bench:

- **The resolver compiles pure sources with oruby's rewrites**, the
  `ParseString` path the interpreter's eval compiler uses, not plain
  `mrbc` (`plainMrbc` keeps the old way). Before, compiled code built a
  Regexp for every regexp literal it evaluated (11 compilations per
  request) and ignored `frozen_string_literal`.
- **`require_relative` from bytecode** reaching the compiled `Kernel` hook
  resolves against the calling file (`AotCallerDir`; generated for pure
  only).
- **Constant lookup in compiled code** (`aotConstLookup`) triggers an
  autoload pending in a lexical scope, as `vmConstGet` does, and returns
  what the require raised. Before, `ActionController::API` could not see
  `UrlFor`.
- **Default visibility of a body**: a bare `private`/`public`/`protected`/
  `module_function` called from a compiled class body used to set the
  visibility of an unrelated interpreted frame, the nearest one, so later
  `def`s there became private. Compiled bodies now keep it in their
  `AotScope`, and bytecode in its frame (`setDefaultVis`). `module_function`
  mode was a class flag that was never cleared, in the interpreter too; it
  now ends with its body. Test: `default-visibility`.
- **`Method#parameters`**: compiled methods report the compiler's list
  (`AotSig.Params`). Interpreted methods list keyword parameters from their
  `KEY_P`/`KARG` instructions. They used to come back as `keyrest`, and the
  block went missing with `**rest`. ActiveSupport's `delegate` builds the
  delegating method from these parameters, so a wrong list generated
  `def column_for_attribute(&)`. Test: `method-parameters`.
- **A call to a method named `debug`** was compiled as a debugger
  breakpoint on both runtimes, which swallowed `LogSubscriber#debug`.
  On cgo it is now a breakpoint only when `debug` is `Kernel`'s. pure has
  no breakpoint form.
- `oruby-compiler -module` sets the import path of `-outdir` group packages.

In-process, c=1, from interpreted to compiled:

| Route | interpreted | compiled | bytes per request |
|---|---|---|---|
| `GET /health` | 87 µs | 77 µs | 30.7 K → 60.7 K |
| `GET /posts` | 325 µs | 310 µs | 121 K → 267 K |
| `GET /posts/1` | 176 µs | 154 µs | 55 K → 121 K |
| `POST /posts` | 397 µs | 338 µs | 104 K → 210 K |

Compiled is 11–15% faster but allocates about twice the bytes: a heap env
per compiled method with blocks (`AotNewEnv`), compiled block objects
(`AotBlockSig`), argument arrays and Strings. Methods defined at run time
from strings (`module_eval` in `delegate`, `mattr_accessor`, attribute
methods) still run as bytecode. Next: make compiled closures and arguments
allocate as little as the interpreter does (lazy envs, as for blocks),
then measure at c=8 and c=32, where bytes matter more.

### Lever 2, part 2: compiled code allocates less (2026-12-02)

What the compiled build allocated beyond the interpreter, and the fixes:

- **Compiled envs are reused** (`AotEnvRelease`, generated for pure at
  both exits of a frame with an env). An env goes back to a per-context
  free list by size unless a block made with it escaped. `escapeProc`
  follows a compiled block to its `AotEnv` and up the chain, and walks the
  registers for Procs. Lambdas escape when they are made, and an `&blk`
  parameter escapes in `AotEnter`. `retStmt` reads the result before the
  env is released, since it is usually one of its registers. Under
  `pure_lazycheck`, released envs are poisoned (`R = nil`), and the
  compiled test programs are built with the tag too.
- **Compiled block Procs are reused with their env** (`aotBlockProc`: Proc
  and state in one allocation, at most 32 per env so that a block made in a
  loop is left to the GC). Under lazycheck, a reused block's function
  panics.
- **`AotCtx` for `super` is cached per compiled method** (`ctxFor`). It is
  never written after it is made, and it was allocated on every call.
- **Keyword parameters in compiled methods without `**rest` are read
  without taking them out** (`AotKArgN`, with a count; `AotKwExtra` and
  `AotUnknownKw` at `KEYEND`). `AotEnter` no longer copies the caller's
  Hash for them, and leaves nil when no keywords came. With `**rest` it is
  as before.
- **`AotArgAry`** (compiled zsuper) builds its Array at the exact size.

Each fix has a test that fails when the fix is removed: `lazy-block-escapes`
and `kwargs-*` run compiled in `TestAOTPrograms`, normally and under
lazycheck.

Bytes per request of the compiled build, from before these fixes to now
(interpreted in brackets): `/health` 60.7 K → 36.3 K (30.7 K), `/posts`
267 K → 156 K (121 K), `/posts/1` 121 K → 72 K (55 K), `POST` 210 K → 136 K
(104 K). At c=8 the compiled build leads interpreted on every route (with
`/posts` at 13.6k against 12.4k req/s), though the machine was loaded
(load average 9–11) for the last runs. Still compiled-only: keyword
Hashes packed by compiled callers (`AotKwHash`) and argument arrays.

### Lever 3: compiled boot-time evals (2026-12-02)

What lever 3 was meant to target turned out not to pay: `render json:` is
already one Go call (`Array#to_json` from pure's json gem), and building the
Rack env is about 5% of allocations. What remained interpreted in the
compiled build were the methods Rails generates at boot from strings:
attribute readers, `delegate`, `class_attribute`, `mattr_accessor`, log
subscribers. They run on every request.

- **Recording.** `pure.EvalRecorder` receives every string eval (source,
  file, line). The bench writes the workers' evals, without whole files
  its loader evaluates, to `aot_evals.jsonl`
  (`BENCH_RECORD_EVALS=file` on an `-aot` run, since the file names of
  evals made from compiled code are those of an `-aot` run).
- **Compiling.** `oruby-compiler -evals file.jsonl` compiles each recorded
  source as a unit of its own (`resolveEval`: its file name and starting
  line, with oruby's rewrites). It goes into a table keyed by `EvalKey`,
  FNV-1a 64 of file, line and source. Units that need the VM are skipped.
- **Running** (`eval.go`). `evalStringWithUpper` looks the key up in
  `compiledEvals` (`AotSetCompiledEvals`, installed by the bundle's `Run`)
  before calling the eval compiler. A hit runs the unit as the bytecode
  would: the same `self`, `def`s into the target class (`DefTarget`; a bare
  `private` applies inside the eval through its `AotScope`), and constants
  from the target class and then the caller's lexical scopes.
- Test: `TestAOTCompiledEvals`. The binary has no eval compiler, so a
  recorded `class_eval` works only compiled. It checks `def` target, the
  scope of `private`, singleton `def`, a constant set in the eval, a
  constant from the caller's scope (`Outer::CX`) and the result, against
  MRI. It fails without the lookup or without the caller's scopes.
  Compiled methods report no `source_location` (a gap for every compiled
  method).

The Rails bench compiles 574 boot evals. In-process, all routes, from
interpreted to compiled with evals (load average 15 during the compiled
run, so its numbers are low):

| Route | c=1 interpreted → compiled | c=8 req/s interpreted → compiled |
|---|---|---|
| `GET /health` | 87 µs → 68 µs | 47,403 → **59,513** (+26%) |
| `GET /posts` | 325 µs → 264 µs | 12,439 → **15,075** (+21%) |
| `GET /posts/1` | 176 µs → 140 µs | 21,950 → **29,413** (+34%) |
| `POST /posts` | 397 µs → 316 µs | 6,273 → **8,696** (+39%) |

MRI + YJIT in-process for comparison: 18.2 / 64.3 / 33.5 / 73.6 µs per
request (Puma `-w 0` is one core). pure compiled is still about 3.7–4.3×
MRI + YJIT CPU per request, against about 5× when this work started. With
more cores it now handles more requests than single-process Puma on every
route, `POST` included.

### Where the time goes now (next steps, by expected gain)

**Same work, no sockets, against MRI** (`bench/pure_rails_api/ruby/inproc_bench.rb`:
`Rack::MockRequest` straight into the same app, as pure's `-inproc`;
MRI counts Ruby objects, pure counts Go allocations):

| Route | MRI + YJIT | MRI interpreter | pure (after the fixes above) | pure ÷ YJIT | pure ÷ interp |
|---|---|---|---|---|---|
| `GET /health` | 18.2 µs, 153 objs | 55.2 µs, 150 | 86.5 µs, 622 allocs | 4.8× | 1.6× |
| `GET /posts` | 64.3 µs, 532 | 173.3 µs, 527 | 314.7 µs, 2,202 | 4.9× | 1.8× |
| `GET /posts/1` | 33.5 µs, 208 | 102.5 µs, 205 | 175.2 µs, 1,103 | 5.2× | 1.7× |
| `POST /posts` | 73.6 µs, 333 | 196.7 µs, 328 | 378 µs, 1,886 | 5.1× | 1.9× |

Over HTTP, Puma and the loopback add about 40 µs to each MRI request,
which hid this: MRI + YJIT does a fifth of pure's CPU per request. pure
wins only where its cores do (no GVL, against a single Puma process). At
equal cores, Puma with N workers wins until pure's CPU per request is at
MRI's. pure also makes 4–5× as many allocations as MRI makes objects.


Next steps, after levers 1–3 above (by expected gain):

- **Dispatch in compiled code.** Compiled Rails still makes every Ruby call
  through `AotCall` with a call-site cache. Calls whose receiver class is
  known from the code, and inlining small compiled methods, would remove
  most of that.
- **What compiled callers still allocate:** a keyword Hash per keyword
  call (`AotKwHash`; the interpreter passes them without one), and
  argument Arrays.
- **The `&blk` forwarding analysis for compiled methods** (the interpreter
  has it: `blockParamSafe`). Compiled methods escape any `&blk` parameter
  for now.
- **Structural:** a 16-byte `Value` (MRI: 8), and two allocations per
  Array, String or Hash.
- **Deployment setting:** `GOGC`/`GOMEMLIMIT` for the server (`GOGC=400`
  gave +20% at c=8, for about 2.5× the RSS).
- **A clean HTTP run** (interpreted, compiled, Puma `-w 0`/`-w 4`) on a
  quiet machine, to replace the table at the top of this section. The
  1.25 M generated lines of `railsaot/` make an IDE index them, which
  loaded the machine during the last runs.
- **Open gaps:** compiled methods have no `source_location`, and frames of
  compiled code are missing from backtraces and `caller_locations`, so
  evals made from compiled code report `app.rb`.

### Gaps fixed (2026-12-02)

Each fix has a `runTests` entry checked against MRI 4.1, also run compiled.

- **Iterators called without a block return an Enumerator**
  (`enumerator.go` `enumWithoutBlock`): Array `each_with_index`, `map`,
  `collect`, `flat_map`, `filter_map`, `group_by`, `sort_by(!)`,
  `reverse_each`; Hash `transform_keys(!)` and `transform_values(!)`
  (without arguments), `reject!`; Integer `times`, `upto`, `downto`;
  Range `each`. `each_with_index.map { }`, `map.with_index`, `3.times.to_a`
  and the like raised `LocalJumpError` before. Test:
  `blockless-enumerators`.
- **`transform_keys(mapping)`** (Ruby 3.0) uses the mapping, and the block
  for keys not in it.
- **`String#-@` interns any plain String** (`internString`): one frozen
  String per content, shared with literals and names. Strings made at run
  time are held through `weak` pointers, so interning them does not keep
  them alive. A subclass instance, or a String with instance variables,
  gets a frozen copy of its own class, as in MRI.
- **`dup` of a String, Array or Hash keeps** a subclass's class, the
  instance variables and a String's encoding (the `String#dup` and
  `Array#dup` fast paths go through `Kernel#dup` for those). Test: the
  `-@`/`dup` lines of `process-clock-and-string-padding`.
  Only UTF-8 Strings are interned: a binary one gets a frozen copy, so
  `-"x".b` keeps its encoding. (pure keeps two string encodings, binary
  and UTF-8, so `:sym.name` is UTF-8 where MRI says US-ASCII.)
- **`initialize_copy`** is defined as in MRI: private, a no-op on Kernel,
  `replace` on String, Array and Hash, so a subclass's `initialize_copy`
  can call `super` (`ActiveSupport::SafeBuffer` does). `dup` has already
  copied the contents, so it skips the built-in ones (`methodInitCopyNop`):
  a plain `dup` costs no extra call, and a Hash is not hashed again.
- **`Array#initialize` takes all of MRI's forms:** `(array)` copies
  (`to_ary` too), the size goes through `to_int`, and a negative size or
  a non-Integer raises. Compiled `Class#new` calls `initialize` directly,
  so compiled `Sub.new([1])` was `[]` before. Test:
  `array-new-and-subclass-dup`.

### Review fixes (2026-12-03)

- **`&b` tested in a condition** (`code.go` `blockHandedOn`). A `JMPIF`,
  `JMPNOT` or `JMPNIL` on the copy of `b` counted as handing the block on,
  but `b || default` returns that copy, so `f { }` returned a block whose
  frame was then reused. Now the block's branch (the jump of `JMPIF`, the
  fallthrough of `JMPNOT`/`JMPNIL`, following `JMP`s) must overwrite the
  copy before reading it (`regOverwrittenAt`). The `return x unless b`,
  `b && b.call` and `b ? … : …` forms stay lazy. Test: `or_it`, `guard`
  and `and_it` in `lazy-block-escapes`; under the old rule lazycheck
  reports a missed escape.
- **eval reached through `send`** cannot read a recycled block: eval
  escapes the caller's env and the blocks in it (`evalFromRubyCaller`).
  Test: `TestEvalThroughSendEscapesBlock`. A string `instance_eval` or
  `class_eval` does not see the caller's locals yet (MRI's does).
- **sqlite3 writer semaphore** (`goext/sqlite3/writer.go`):
  - `Statement#execute`, `Database#query`, `#get_first_row` and
    `#get_first_value` take and give back the writer too.
  - A writer waits at most the busy timeout, then raises
    `SQLite3::BusyException` (code 5) instead of a second wait in SQLite.
  - The wait also ends on `mrb.GoContext()` (`Timeout.timeout`) and on a
    signal.
  - `busy_timeout: 0` means no wait. The DSN used to drop a timeout of 0,
    so mattn's 5000 ms applied.

  Test: `TestSQLite3WriterQueue`.
- Checked and left as they are:
  - The `opFString` cache is per irep, as the call-site, ivar and
    constant caches are, and an irep belongs to one state (`ReadIrep`
    per state).
  - Chilling is a no-op in compiled code on the cgo runtime too, by
    decision (see *Compiled apps do not chill*).

### Compiled block and keyword allocations

Compiled blocks share a Go entry function that reads the active Proc frame.
This removes the allocation for the bound Go method even when the Proc was
already being reused. The pure compiler uses the interpreter's block-use
analysis for `&block` forwarding and keeps eager escape for reflective sends
and calls on the Proc itself. The scoped eval server accepts caller-local
register names so interpreted eval can read and update those live locals.
Literal reflective eval calls in pure AOT keep their enclosing method in the
VM tier.

Literal keywords travel as pairs when the actual compiled method accepts
declared keywords without a rest Hash or argument forwarding. Other calls
use the normal Hash and dispatch. Keep a callee-local copy of the pairs so
an optional argument's default expression can itself make a keyword call.

In the short single-worker Rails API run on macOS ARM64, the three changes
reduced compiled `GET /posts` from 3,101 to 2,641 Go allocations and from
about 166 to 141 kB per request. Mean request time across the two samples
per build was 272 µs before and 260 µs after. The follow-up allocation profile
put Array creation first. Further work should distinguish VM argument
packing from Arrays that Active Record returns or otherwise exposes to Ruby.

### Bare super argument forwarding

Pure AOT can emit one call for an adjacent `ARGARY` and `SUPER` when their
registers and argument layouts match. It snapshots positional values
directly into a Go slice and uses the usual super dispatch for keywords,
blocks, and lookup. The VM still creates its rest Array, with a single
copy of the source values.

The matched macOS ARM64 Rails API runs measured 2,641 allocations per
`GET /posts` request at baseline, 2,606 with super forwarding, and 2,561
after removing the redundant VM copies. The final eight-worker HTTP
smoke had zero request errors.

### Active Record query specialization experiment

The 20-row `GET /posts` benchmark spent about 125 µs loading models in the
pure AOT build and 33 µs under MRI 4.0.10 + YJIT. Instrumented wall time
split that work as follows on macOS ARM64, in µs per request.

| Load stage | Pure AOT | MRI + YJIT |
| --- | ---: | ---: |
| Construct the relation | 19.2 | 4.8 |
| Build the Arel tree | 7.9 | 2.0 |
| Generate SQL and binds | 9.9 | 2.6 |
| SQLite adapter call | 33.2 | 11.8 |
| Instantiate records | 32.0 | 6.8 |
| Remaining load work, including timing overhead | 22.7 | 5.2 |

Using `pluck` for the same 20-row payload reduced pure AOT request time
from about 254 to 192 µs. For a single-row request, stock `Post.find(id)`
already uses Active Record's statement cache for eligible IDs and scopes.
On the same connection, a scoped experiment produced these request times.

| `GET /posts/1` implementation | Pure AOT | MRI + YJIT |
| --- | ---: | ---: |
| Stock `Post.find` | 128.5 µs | 33.5 µs |
| Active Record fixed SQL with binds and a model result | 120.8 µs | 31.1 µs |
| Go prepared statement, then `Post.instantiate` | 89.9 µs | — |
| Go prepared projection into a row struct and JSON | 83.4 µs | — |

A query-only loop already holding the Rails connection took about 47 µs
for pure `Post.find` plus attribute reads, 7 µs for the Go statement plus
Ruby model instantiation and attribute reads, and 2.3 µs for the Go
projection and JSON. MRI + YJIT took about 10 µs for `Post.find` plus
attribute reads. The Go modes skip parts of the Active Record query
pipeline. These are short local measurements with different request
harnesses for pure and MRI.

The scratch prototype cached prepared statements on the leased SQLite
connection. It used separate fixed templates for the two optional-title
shapes and bound every ID and title. It passed output parity, missing
rows, and transaction read-after-write and rollback checks. The route
comparisons used the same seeded dataset and matching JSON payloads.

An initial feature should expose explicit fixed projections with typed
binds. To specialize `Model.find` transparently, guard the actual method
and model, scope, adapter, connection, and schema before executing SQL.
Preserve Rails type casting, STI, initialization and find callbacks,
query-cache and notification behavior, and missing-record errors for the
model result. Use the normal Rails path when the guards do not hold.

### Prepared projections and request controls

The Go SQLite adapter provides two opt-in methods for application-owned
`SELECT` or `WITH` SQL. `oruby_query_json(sql, *binds)` returns a JSON array
of row objects. `oruby_query_first_json(sql, *binds)` returns the first row
as a JSON object or `nil` when no row matches. Use unique column names or
aliases and SQL values suitable for JSON. A binary column is rejected
unless the SQL first converts it to text. Bind values use the adapter's
normal positional or named argument conversion.

For example, with the Go SQLite adapter selected:

```ruby
Post.with_connection do |adapter|
  db = adapter.raw_connection
  db.oruby_query_first_json(
    "SELECT id, title, body FROM posts WHERE id = :id LIMIT 1", {id: id}
  )
end
```

Statements are cached by SQL text on the leased connection, limited to 16
cached shapes, and closed with the connection. An additional shape beyond
that limit is prepared for the call and then closed. Separate fixed SQL
templates can represent optional predicates. Use a different template with
an additional bound value when the predicate is present. SQLite checks the
statement's read-only status before execution. This is a projection API
that uses the application's current database transaction and skips Active
Record model instantiation, query-cache, and notification processing.

Rebuild the Rails benchmark with `bench/pure_rails_api/gen_aot.sh` and select
a mode at startup with `RAILS_BENCH_MODE`. The modes `rails-static` and
`rack-static` serve pre-encoded JSON for the seeded `/posts` and `/posts/1`
responses. Both use the same Go Rack pool. `rails-lease` uses the Rails
static response and also acquires the Active Record connection.
`projection` uses live prepared SQL on both read routes. The default
runs the original controllers.

Same-host, macOS ARM64, single-worker in-process request times in µs.
Pure values are averages of two interleaved samples per mode.

| Read path | Pure `/posts/1` | Pure `/posts` | MRI + YJIT `/posts/1` | MRI + YJIT `/posts` |
| --- | ---: | ---: | ---: | ---: |
| Stock Rails | 132.2 | 258.0 | 33.6 | 64.6 |
| Pre-encoded through Rails | 68.3 | 67.0 | 18.8 | 18.2 |
| Pre-encoded through Rails, with connection lease | 77.8 | 75.2 | 19.7 | 19.0 |
| Pre-encoded through minimal Rack | 2.8 | 2.6 | — | — |
| Prepared projection through Rails | 85.5 | 93.1 | — | — |

The 20-row prepared projection closes most of the gap to the pure Rails
dispatch time. The minimal Rack result places the larger remaining cost
inside the Rails request path exercised by this fixture. The static
responses are benchmark controls tied to the seeded routes.

### Rails route and controller dispatch

The same pre-encoded `GET /posts/1` response was tested through the
following paths. These are same-host, single-worker in-process measurements
in µs from the Rails API fixture.

| Response path | Pure AOT | MRI 4.0.10 + YJIT |
| --- | ---: | ---: |
| Minimal Rack on the Go pool | 2.8 | — |
| Rails route mapped to a Rack callable (`rails-route`) | 11.8 | 3.6 |
| Controller assigns `response_body` (`rails-body`) | 59.3 | 15.7 |
| Controller calls `render body:` (`rails-static`) | 66.6 | 18.5 |

The timed controller stages were nested. On pure AOT, instance dispatch
took about 47 µs, including 41 µs in `process_action`, 18 µs in
`run_callbacks`, and 11 µs in the call to the action itself. Response
finalization took about 4 µs. On MRI those stages took 14, 13, 6, 4,
and 1 µs respectively. The timers include their own call overhead.
A simpler controller response saved about 7 µs. Getting below that
controller path calls for optimizing ActionController itself or selecting
a smaller endpoint contract.

Use `RAILS_BENCH_MODE=projection-endpoint` to mount the two existing
prepared projections as Rack callables on Rails' normal journey router.
The endpoint uses the decoded Rails path ID and the Active Record lease.
HEAD, unsupported IDs, and missing rows use the original controller.
POST remains on its original route. Successful endpoint reads use a
fixed JSON response and skip ActionController callbacks, middleware
attached to the controller, and controller instrumentation. Use
`projection` for the rendering controller or `projection-body` for the
direct-body controller when those hooks are part of the route contract.

On the rebuilt pure benchmark, the prepared controller took 90.3 µs for
`/posts/1` and 95.2 µs for `/posts`. The prepared Rails endpoints took
28.8 µs and 39.9 µs respectively in paired single-worker runs. Stock
Rails on MRI + YJIT took 32.7 µs and 64.6 µs on the same host. Go
allocations fell from 743 to 281 and from 902 to 456. In the HTTP smoke,
the endpoint matched stock payloads for the seeded routes and decoded IDs,
matched stock behavior on HEAD and missing records, saw a new post created
through the normal controller, and completed 80 concurrent reads.

### Matched Linux prepared-projection benchmark

The Rails API fixture runs the same prepared SQL, integer binds, connection
lease, Journey route, and JSON fields on ORuby and MRI. MRI prepares the two
queries on each leased SQLite connection and serializes the rows with
`JSON.generate`. ORuby uses the Go SQLite adapter and emits JSON directly
from the scanned columns. Each run starts with a fresh SQLite database and
20 identical posts. The SQLite libraries were 3.39.4 for ORuby and 3.40.1
for MRI. The stock controls use `Post.find` or materialize up to
20 Active Record objects. The fixture's `/health` checks Rails dispatch.
The older Rails Docker example has a separate `SELECT 42` health route.

The initial HTTP comparison used Linux ARM64 under Docker Desktop, Go 1.27.4,
MRI 4.1.0preview1, Puma 8.1.4, Rails 8.1.4.1, and Rack 3.2.8. The servers
had one pinned vCPU and one worker, or four pinned vCPUs and four workers.
Each Puma worker ran one request thread. The Go load client ran on separate
vCPUs, reused HTTP connections, and warmed each route for one second.
Values are medians across three two-second samples. The allocation
measurements below use separate in-process runs.

| Mode | One worker, `/posts/1` p50 / p95 (µs) | One worker, `/posts` p50 / p95 (µs) | Four workers, `/posts/1` req/s | Four workers, `/posts` req/s |
| --- | ---: | ---: | ---: | ---: |
| Pure AOT, stock | 216 / 432 | 363 / 1,116 | 17,079 | 9,179 |
| MRI, stock | 216 / 329 | 303 / 435 | 12,037 | 8,957 |
| MRI + YJIT, stock | 98 / 196 | 133 / 245 | 26,279 | 19,200 |
| Pure AOT, prepared endpoint | 62 / 143 | 84 / 203 | 50,440 | 42,227 |
| MRI, prepared endpoint | 102 / 205 | 111 / 307 | 26,051 | 25,428 |
| MRI + YJIT, prepared endpoint | 53 / 153 | 63 / 166 | 43,547 | 38,452 |

The 4-worker runs used 16 concurrent clients. The prepared endpoint gave
pure AOT 16% higher throughput on `/posts/1` and 10% higher throughput
on `/posts` against MRI + YJIT in this pass. The corresponding p95s were
847 vs 824 µs and 975 vs 921 µs. With one worker the YJIT endpoint had
lower p50 on both routes. The stock controller still trails YJIT on both
routes. Boot to the first HTTP response was about 0.45 s with one pure
endpoint worker and 0.65 s with one Puma/YJIT worker. Both measurements
include Docker exec, schema seeding, and readiness polling.

The Go projection encoder now appends integers, nulls, and unescaped ASCII
strings directly to the response buffer. Other strings retain the existing
`encoding/json` escapes. In a paired in-process rerun the 20-row endpoint
went from 456 to 330 Go allocations per request and from 62.5 to 52.0 µs.
The prepared controller made the same 126 fewer allocations (796 to 670).
The controller list improved in that run and the row did not. A separate
MRI + YJIT in-process run allocated 70 Ruby objects for the row endpoint
and 235 for the list. The request harness and what each runtime counts as
an allocation differ.

The HTTP repeat with the scalar encoder compared three builds on the same
prepared route. The four-worker latency includes queuing at concurrency 16.

| Endpoint | One worker, `/posts/1` p50 / p95 (µs) | One worker, `/posts` p50 / p95 (µs) | Four workers, `/posts/1` req/s and p95 (µs) | Four workers, `/posts` req/s and p95 (µs) |
| --- | ---: | ---: | ---: | ---: |
| Pure AOT, before encoding change | 68 / 178 | 101 / 232 | 28,877 / 1,580 | 27,532 / 1,626 |
| Pure AOT, scalar encoder | 68 / 185 | 80 / 198 | 36,962 / 1,191 | 30,502 / 1,512 |
| MRI + YJIT | 51 / 151 | 61 / 151 | 30,119 / 1,200 | 28,538 / 1,210 |

Absolute HTTP rates varied between passes under Docker Desktop. Both
passes found lower one-worker median latency with YJIT and higher
four-worker median throughput for the fastest pure build on both routes.
On the optimized build the four-worker list tail was still higher than
YJIT's.

The pre-encoded controller profile showed `vmExec` on 42% of sampled CPU
stacks, with 5% spent directly in it. A per-site cache for general AOT sends
and recompilation of 249 additional Linux-recorded eval sites each failed
to give a repeatable controller improvement across both routes. The
controller did not meet the 15 µs reduction target. For a general Rails
speedup, the next measurement should identify exactly which interpreted
methods the controller calls on each request, then target the hottest ones
and measure callback and notification parity.

The optimized binary is 78.5 MB stripped. The smoke-tested Debian-based
prototype image (`oruby-projection:pure-bench`) is 286.7 MB as reported
by Docker. It includes the 22.7 MB stripped
`orubyc` eval helper and the Rails sources used by the loader. The VM and
controller execute in Go. SQLite still calls C, and the benchmark exits
during schema setup if the eval helper is absent. The image is a prototype
for the Rails request path. A cgo-free deployment and compiler-free boot
are separate gates.

HTTP parity covered status and JSON for seed rows and lists, leading zeros,
an encoded digit, and a format suffix. It also covered HEAD, invalid and
out-of-range IDs, missing rows, a POST containing Unicode and escaped
characters, reads following that write, and concurrent reads. JSON was
compared after decoding, since the serializers can escape the same
characters differently. A separate AOT HTTP probe observed a
`before_action` header and a `process_action.action_controller` event on
the direct-body controller. The Rack callable left both absent on a
successful projected read. The CLI RubySpec regression check used the same
local suite checkout and showed the same two failures and six errors in
34,718 examples before and after. That is a gate for the existing CLI.
Pure interpreter and AOT program tests use the suite under `pure/`.

The existing ORB and hybrid images were also smoke-tested separately
against their original in-process Rails benchmark. That fixture seeds
50 posts and five comments per post and exercises ERB in addition to
JSON. A 200-request sample produced these averages. The benchmark
checked the response and ran 50 warm-up requests per route.

| Runtime | `/health` (µs) | `/posts.json` (µs) | `/posts` ERB (µs) |
| --- | ---: | ---: | ---: |
| ORB | 398 | 4,753 | 15,409 |
| Hybrid AOT, project only | 712 | 7,714 | 23,367 |
| Hybrid AOT, full | 561 | 6,740 | 29,259 |
| MRI | 74 | 311 | 1,744 |
| MRI + YJIT | 124 | 296 | 2,153 |

The HTTP driver accepts `-target` and reports p50, p95, p99, request counts,
and errors. For example, run the pure binary with
`RAILS_BENCH_MODE=projection-endpoint`, `-aot`, `-workers 1`, and
`-addr :8080`. Run the same `ruby/config.ru` in Puma with
`RAILS_BENCH_MODE=projection-endpoint` and a fresh `RAILS_BENCH_DB`.
For the matched runs, activate Rack 3.2.8 before Puma loads and select
`--yjit` or `--disable-yjit` on Ruby. Use the same client for each server.

```sh
./pure_rails_api -target http://SERVER:PORT -route 'GET /posts' -c 1 -dur 2s
./pure_rails_api -target http://SERVER:PORT -route 'GET /posts' -c 16 -dur 2s
```

### Interpreted work on the Rails controller path

A Linux ARM64 profiling build attached the active Ruby bytecode frame's
method, file, and line to CPU samples. On the pre-encoded `/posts/1`
controller, the largest labels were `ActionDispatch::Request#controller_class_for`
(8.7% of all samples), the generated `ActionView::ViewPaths#formats=`
delegate (5.4%), and the generated `ActionController::Metal#content_type=`
delegate (4.0%). On the stock route,
`ActiveRecord::ConnectionAdapters::AbstractAdapter#with_raw_connection`
was the largest labelled frame at 7.6%.

Labels include the Go and compiled Ruby calls made below the bytecode
frame. Only 0.01 s of the 0.61 s attributed to `controller_class_for` in
the pre-encoded run was spent directly in the interpreter loop. Much of
the work was in inflection, including regular expression predicates.
Compiling the method body alone cannot remove that downstream work.

`String#match?` and `Regexp#match?` now use a boolean search when the
selected engine is RE2 and the search has no deadline. Engine selection
still accounts for offsets, anchors, and the converted subject encoding.
On the Linux host a matching inflection pattern went from 86.7 ns and
one 16-byte allocation to 64.7 ns and zero allocations.

Median wall time and allocation counts from three paired uninstrumented
single-worker runs are below. All rows use the normal controller.

| Mode and route | Before (µs) | Boolean search (µs) | Go allocations |
| --- | ---: | ---: | ---: |
| Pre-encoded `/posts/1` | 79.7 | 77.9 | 522 → 518 |
| Pre-encoded `/posts` | 78.9 | 75.9 | 507 → 503 |
| Prepared `/posts/1` | 97.2 | 96.9 | 625 → 620 |
| Prepared `/posts` | 102.5 | 103.6 | 670 → 666 |
| Stock `/posts/1` | 178.4 | 173.2 | 1,116 → 1,111 |
| Stock `/posts` | 344.3 | 342.0 | 2,492 → 2,487 |

Allocation reductions were consistent. Timing differences were small
relative to the variation in these runs. The optimized AOT controller
passed the HTTP probe for both its `before_action` response header and
its `process_action.action_controller` notification.

### Compiler-free Rails fixture and cgo-free SQLite

The Rails API fixture can replay an eval bytecode cache without starting
`orubyc`. Training records the existing RITE output keyed by source digest,
file, line, and caller locals. Replay reports a cache miss at its original
location. The artifact covers the workload that trained it and must be
regenerated when the application, build, or dependency inputs change.
The fixture can read bundled Ruby source files through the cache. General
string eval still needs a compiler when its input is absent from the cache.

Rails builds delegation source from `Module#public_instance_methods`.
Returning that method set in a stable order avoids generating a different
eval source on every worker. Cold route order still matters. A `find`,
list, or write can initialize different Rails methods first. Training
merges successful compilations from fresh runs into one cache. Run it
with the same absolute app and gem paths, SQLite backend, and route mode
that the deployed process uses.

The fixture seeds a temporary database directly through Go for benchmarks.
Pass `-db PATH` to use a database provisioned by Rails migrations. The
`CGO_ENABLED=0 -tags oruby_pure` build of `goext/sqlite3` uses
`github.com/ncruces/go-sqlite3` v0.38.2. The cgo build continues to use
`github.com/mattn/go-sqlite3`. The shim keeps transaction state, statement
read-only checks, error classes, and Ruby SQL functions behind the same
SQLite gem API. A pooled connection rolls back an open transaction before
returning to the pool. Connections with Ruby SQL callbacks are discarded
on close so the next lease starts with its own callback state.

The stock Active Record SQLite adapter retains its connection lease,
statement cache, bind handling, and instrumentation. The cgo-free
backend reads `changes`, `total_changes`, and `last_insert_row_id` from
the same leased connection, avoiding three kinds of bookkeeping
`SELECT`. Statement iteration also reuses its scan buffers. The
integration test checks the SQL notification's row and affected-row
counts alongside CRUD and concurrency tests.

From `bench/pure_rails_api`, generate the Rails bundle with the build-time
compiler before building the static executable. For a stock fixture
cache, exercise each cold route in a fresh process. The following trains
the JSON read and write paths.

```sh
GEMS_DIR=/gems sh gen_aot.sh
CGO_ENABLED=0 go build -p 2 -tags 'oruby_pure railsaot' -ldflags '-s -w' -o rails-api .
for route in 'GET /health' 'GET /posts' 'GET /posts/1' 'POST /posts'; do
    RAILS_BENCH_MODE=stock ./rails-api -aot -workers 1 -gems-dir /gems \
        -orubyc ../../bin/orubyc -inproc -c 1 -route "$route" -dur 50ms \
        -record-eval-cache rails-stock.cache
done
```

For HTTP training, start a fresh server with the same cache output flag,
exercise the required requests, and send SIGTERM so the server drains and
saves the archive. Repeat with a different first request when cold
controllers can reach different code. Run subsequent processes with
`-eval-cache rails-stock.cache` and without the helper. A production
deployment can use `-db PATH` to start from its migrated database.

The Linux ARM64 fixture built with `CGO_ENABLED=0` and produced a
statically linked 82.2 MB executable. The `scratch` prototype image
(`oruby-projection:pure-static`) was 125.9 MB as reported by Docker. It
contained the executable, Rails library sources, and the three trained
caches, each under 0.5 MB. Four-worker HTTP checks passed in stock,
prepared controller, and prepared endpoint modes. Each run checked
seeded and encoded reads, HEAD, invalid and missing routes, 32 concurrent
reads, and 12 concurrent writes, with `orubyc` absent.

Three paired single-worker in-process runs on the stock controller
isolated the connection-counter change. Timings are medians of the
per-run mean in µs, with allocations per request in parentheses.

| Route | cgo SQLite, counter queries | cgo-free SQLite, counter queries | cgo-free SQLite, direct counters |
| --- | ---: | ---: | ---: |
| GET `/posts/1` | 183.0 (1,109) | 183.3 (1,115) | 178.2 (1,095) |
| GET `/posts` | 358.8 (2,447) | 362.3 (2,530) | 339.0 (2,510) |
| POST `/posts` | 389.3 (2,115) | 398.1 (2,089) | 375.0 (2,019) |

The counter optimization removed 20 allocations from each read and
about 70 from a create. Stock Active Record still has substantial Ruby
work after the SQLite call.

## A real Rails app on pure (2026-12-03)

A production Rails 8.1 app was built as a pure executable, without changing
it: an untouched copy with its gems installed for MRI 4.1 (216 gems: pg,
Hotwire, Active Storage with vips, Solid Queue/Cache/Cable, ActiveModel
Serializers, Kamal). It boots on MRI 4.1. `oruby build --target=native
--runtime=pure --aot-scope=app` (the app compiled to Go, gems as bytecode
in the bundle) generates 442k lines that build in 11 s into a 144 MB
cgo-free executable. It loads Bundler's stand-in and about 390 gem files,
then stops in Rails' railtie setup (below).

Fixed on the way, each with a test checked against MRI 4.1 or the gem's C
extension, and a break check:

- **C extensions with Go replacements** for pure builds. `goext/erb` is
  erb's `erb/escape`: the same String back when nothing needs escaping,
  the encoding kept. It is in the catalog as ExtOnly.
- **Six goext packages ported to pure** (`rt`): nio4r, puma_http11,
  websocket, oruby-vips, bcrypt_pbkdf and ed25519. Their Ruby glue is
  embedded as orubyc-compiled `.mrb` on pure. Each has a pure test whose
  expected output is MRI 4.1's with the gem's own C extension.
  `bcrypt_pbkdf` now returns nil for invalid input, as the C extension does
  (it raised ArgumentError).
- **A gem registered under a name takes precedence over a GemAlias of that
  name**, in either order (`gems.go`, `pure/gems.go`): goext/erb's
  `erb/escape` over gem/erubi's alias to its whole `erb`.
- **"too big jump offset"** in a build: huge generated tables
  (aws-sdk-s3's endpoint rules, marcel's MIME tables) overflow mruby's
  16-bit jumps once the frozen-literal rewrite adds a send per literal. The
  compiler's `compileSource` parses once more without the per-literal
  rewrites, as the runtime loader does. The root package gained
  `ParseStringWith` (rewrite options) for this.
- **Mounted bundles on pure**:
  - `MountOrbBytes` adds the bundle's virtual load paths to `$LOAD_PATH`,
    its lib first.
  - `requireFromOrbs` searches them in `$LOAD_PATH` order.
  - `require_relative` keeps the caller's directory when it falls back to
    the bundle.
  - Each bundle has its own mount root.
- `RbConfig::CONFIG` on pure has `bindir`, `ruby_install_name` (the running
  executable, as `RbConfig.ruby`) and the version keys.
- An uncaught exception on pure prints MRI's
  `where: message (Class)` and `from` lines.

Second round (bundle as a filesystem and what it unblocked). The app now
loads Rails, Zeitwerk loaders and most of its gems from the bundle; it
stops in oauth2 (see Open). Each fix has a test checked against MRI 4.1
(or the C gem, or RubyGems) and a break check:

- **The bundle as a filesystem.** `OrbStat`, `OrbReadDir` and
  `OrbRelativePath` are ported (orb.go), with the directories the entry
  paths imply. Bundle bytecode runs under its virtual path (`loadOrbIrep`
  relocates the debug file names and the `__FILE__` literals), so
  `caller_locations`, `__dir__`, backtraces and Zeitwerk's `for_gem` see
  `/@orb/<n>/...`. Rails finds engine roots, and Zeitwerk lists gem
  directories. Tests: `TestOrbFilesystem`, `TestBundleAsFilesystem`
  (gem/io/file), `TestOrbBytecodeRunsUnderVirtualPath`.
- **Errors keep their class.** `errExc` finds a Ruby exception wrapped in
  `AotError` or `%w`. Before, re-raising one from compiled code made a new
  RuntimeError with the message as text and no backtrace.
- **Core semantics:**
  - `Module#const_added` (Zeitwerk's namespaces). The VM reloads its
    registers after `SETCONST`, since a hook may move the stack:
    `TestConstAddedLargeFrame` reproduces i18n's failure without that.
  - `Module#const_source_location`.
  - `const_defined?` with `inherit` and pending autoloads.
  - An autoload stays registered after a failed load, also through a
    lexical lookup.
  - `defined?(A::B)` works (`__defined_const_path?` read its arguments
    wrongly, so every path answered nil; interpreted and compiled).
  - `Dir.scan` keeps `break`, `return` and exceptions from its block
    (both runtimes).
- **Missing core pieces:**
  - The `RUBY_*` constants.
  - `exit`, `exit!`, `abort`, `at_exit` and `SystemExit`, with MRI's
    program end (`TestProgramExit`).
  - `Signal` (`list`, `signame`, `trap`; pure does not deliver signals
    yet).
  - `Integer#size` and 19 other Integer methods.
  - 17 Array methods mruby keeps in C (array_ext.go).
  - `RbConfig` keys.
- **mruby's extension gems' Ruby** (`mrbgems.mrb`): loaded after pure's Go
  methods, adding only the missing ones. A method that needs a C helper
  pure lacks is dropped, so the inherited one stays. About 100 methods
  became available (Enumerable from 27 missing to 8).
- **Builds:**
  - The pure build links `gem/process`, `gem/socket` and `gem/signal`.
  - The Bundler stand-in's `Gem` has `win_platform?`/`java_platform?`,
    `Gem::Requirement`, and a `Gem::Specification` of the bundled gems,
    which also fills `Gem.loaded_specs`.

Open, in the order the app reaches them:

0. **Ruby source read as data.** The bundle stores a `.rb` file as
   bytecode, so `File.read` of it returns bytecode. anonymous_loader
   (oauth2) evaluates `File.read(path)`. Options:
   - pack the source next to the bytecode;
   - let eval run a RITE string;
   - pack source only for files read at run time.
1. **Core methods.** About 150 are still missing in the pure executable
   (a list from the probe: String 50, Kernel 33, Module 17, Integer,
   Float, Hash ...).
- (done) **Bundled files as a filesystem.** Rails finds an engine's root by
   walking up from where its class was defined (`caller_locations`,
   `File.directory?`, `File.exist?`, `File.realpath`). Files loaded from
   the bundle report relative paths, and pure's File and Dir do not know
   virtual paths. Zeitwerk, i18n and view lookup scan directories the
   same way. cgo maps them (`@__oruby_source_paths`, orb-aware File and
   Dir).
2. **Rails commands:** `bin/rails runner` was taken for a rake task, since
   the command lookup does not find its file in the bundle.
3. **`oruby build --entry`** does not pack a file outside the project's
   includes, and a missing entry silently runs the first module (the
   Gemfile).
4. **String evals** need `ORUBY_EVAL_COMPILER` (orubyc) at run time,
   unless they are compiled in (`-evals`) or replayed from the eval cache.
