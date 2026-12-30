# Task: retarget oruby's AOT compiler (`compiler/`) at the cgo-free `pure` runtime

## Context
oruby (this repo) embeds C mruby through cgo. `pure/` is a cgo-free Go port of
mruby's runtime that runs the bytecode mruby's `mrbc` writes (RITE 0400). Read
`pure/DESIGN.md` first: it has the architecture, every speed step with its
measurements, and the remaining plan. Also read `AGENTS.md`.

State of `pure` (master, last commit `1072775`):
- Loader/dumper (byte-exact round trip with `mrbc`) and a VM covering every
  opcode. Not done yet: fibers and refinements.
- Speed work so far:
  - instructions decoded once per method, with fused forms;
  - call-site method caches and cached invokers;
  - object shapes with instance variables stored inside the object;
  - constant cache;
  - Go methods called without a frame;
  - `pc` kept in a register.
- fib(27) about 17–19 ms (C mruby / MRI 4.1 about 9–10 ms). Objects benchmark
  2.63 ms vs MRI 1.18 ms.
- Calls now dominate execution: the self-call instruction is 32% of
  everything executed, and fusing instructions has stopped paying. The next
  step is the AOT compiler: compile Ruby methods into Go functions that call
  `pure` directly.

The existing AOT compiler:
- `compiler/` (about 18k lines; `codegen.go` is the core) reads the same
  `.mrb` bytecode (`compiler/decoder.go`).
- It emits Go code against the **cgo root package**:
  - the compiled-function type is `AotFunc` (`goaot.go`);
  - the runtime helpers are about 177 `Aot*` functions and types in the root
    `goaot*.go` files (about 4.5k lines). The most used are `AotCall`,
    `AotFixnum`, `AotErr`, `AotNeedBackEdge`, `AotCoreOK`, `AotBackEdge`,
    `AotAryLen`, `AotOp`, `AotAryRef`, `AotStringBytes` and `AotIntrinsicOK`.

## Goal
Generated code that imports `github.com/oruby/oruby/pure` instead of the
root package, builds with `CGO_ENABLED=0`, and is clearly faster than the
`pure` interpreter on `pure`'s benchmarks (`pure/bench_test.go`: Fib25,
DeepDispatch, Objects, Blocks) and on the compiler's own benchmarks. The
cgo output must keep working as it does today.

## Suggested start (propose a plan and confirm it with me before large changes)
1. List exactly which `Aot*` calls and types generated code uses, and what
   each one assumes about the runtime: Value layout, frames, method cache,
   error model.
2. Decide how to choose the runtime: a separate backend in the compiler, or
   one codegen over a small runtime interface. Ask me if unsure.
3. Implement the needed runtime surface in `pure` (for example
   `pure/aot*.go`) on `pure`'s own machinery:
   - call-site caches and invokers (`callcache.go`, `invoker.go`);
   - shapes and instance-variable caches (`shape.go`);
   - frameless Go calls (`args.go`);
   - `Raise` sets pending `mrb.exc`; `Funcall`/`Yield` return `error`.
4. Start with the simplest compiled functions (integer methods like fib),
   compare their output with the interpreter, then widen coverage.

## Working rules (from the previous session; please keep them)
- **No commits unless I ask.** I review each step, then say "commit".
- **Reference Ruby is MRI 4.1:**
  `~/.local/share/mise/installs/ruby/4.1/bin/ruby` (`--yjit` for YJIT;
  `4.1.0-preview1` has none). Never the `ruby` on PATH (another version). Use it for behaviour checks and for timing.
- **Correctness discipline:**
  - every optimisation or new path gets a test program in
    `pure/vm_test.go` `runTests`, checked against MRI with
    `PURE_CHECK_MRI=1 go test ./pure/`;
  - then deliberately break the new code and confirm the test fails. Several
    times the first test version missed a case.
- **Measure, don't assume:**
  - `go test -run XXX -bench . -count 5 ./pure/`;
  - `vmExec` is large enough that adding code to a hot case can slow other
    cases by a few percent, so check all benchmarks after each change;
  - profiles on macOS charge background-thread time to `runtime.kevent`.
- **`pure/` layout:**
  - one file per type (`hash.go`), and the class's Ruby-visible methods in
    `<type>_methods.go`;
  - `MrbState` spans `state*.go`, `context.go`, `vm*.go`, `funcall.go`,
    `args.go`;
  - every file starts with a `// Port of: <mruby sources>` line.
- **Compiler scope:** change the compiler, and `pure`, freely. Anything in the
  shared cgo root package needs my approval first. After touching anything
  shared, verify oruby (`make test`, the spec baseline).
- **Dependencies:** Go stdlib and `golang.org/x` only, no third-party modules.
- **Build and run:**
  - `mrbc` is `mruby/build/host/bin/mrbc`. It's oruby-patched: it emits
    `OP_DEBUG` chilled-string tags and `SSEND n=0` for calls written like a
    variable.
  - `pure` must keep building with `CGO_ENABLED=0`.
- **Test machine:** 16 GB Mac mini. Keep test runs small; the Go build
  cache fills the disk.
- Keep `pure/DESIGN.md` up to date with results and decisions.
