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
| `data.go`, `fiber.go` | `RData`, `RFiber` (stub) | `data.h`, `mruby-fiber` |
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
     - **Tier A (`pure/concurrency.go`):** Lock-free single-worker shims for `Thread` (inert `Thread.new`/`start`/`fork`, per-state locals), `Mutex`, `Queue`, `SizedQueue`, `Monitor`/`MonitorMixin`, and `Concurrent::{Map,Hash,Array,AtomicBoolean,AtomicFixnum,AtomicReference,ThreadLocalVar,ReentrantReadWriteLock,processor_count}` (registered as `LazyGem`s `"thread"`, `"monitor"`, `"concurrent-ruby"` + sub-path aliases).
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
