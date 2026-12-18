# Snapshot-guided Ruby-to-Go generation

The current Ibis implementation follows the application-specific Rails build
architecture described in [Ibis Idiomatic Go Rails Compiler](ibis_idiomatic_go.md).
That document governs current implementation and benchmarking. This earlier
proposal explores additional Ruby object and method generation techniques.

This is a research proposal for a separate compilation target, potentially in a
separate project. It is not a proposed change to Pure or Ibis. The target is a
production Rails application whose booted state can inform generation of a
Go project with application-specific structs, fields, and methods.

## Idea

Use two complementary inputs:

1. Ruby source and compiled bytecode describe executable method and block
   bodies, class bodies, and file-level statements.
2. A captured state after Rails boot and eager loading describes the classes,
   modules, method definitions, inheritance, inclusion, and configuration that
   actually resulted from that boot. Optional request or job workloads can
   provide additional observations.

The generator combines these inputs to produce Go code that reflects the
application as it exists after boot, including methods created by Rails macros
and other metaprogramming. The intended result is closer to a Go application
than a bytecode interpreter wrapped in generated source. One Ruby source file
could normally correspond to one generated Go file, with extra generated files
for captured definitions that cannot be attributed to a single source file.
Ruby classes can span multiple source files, and a file can reopen or define
several classes.

For example, an application class could become a concrete Go object:

```go
type Account struct {
    Object
    Balance Value
}

func (account *Account) Initialize(mrb *State, value Value) Value {
    account.Balance = value
    return value
}
```

`Object`, `State`, and `Value` here are illustrative runtime types, not a
specified API. The crucial property is that Ruby's `Account.new` allocates the
generated `Account`, and generated code can access `Balance` directly. Method
bodies can initially execute captured bytecode or be translated to Go; hot
paths may later use more specific Go types and direct calls. Instance-variable
fields need presence tracking if the target preserves Ruby's distinction
between an unset variable and one set to `nil`.

## Execution and dynamic behavior

Generate Go functions or methods for captured definitions and register them
with runtime class and method metadata. The Go implementation and its Ruby
registration are distinct: a method may exist in the binary while a condition
determines whether it is installed. Alternatively, a build may deliberately
specialize to the capture environment and omit definitions absent from that
environment. The selected policy and its configuration assumptions should be
explicit.

Class and module bodies are executable Ruby. A file entry function can execute
top-level statements and invoke generated class-body functions at their
original positions. Those functions execute definitions, macro calls, and other
statements in the appropriate order and context. A class can be reopened, and
`require` and `load` have different semantics. A registry of file entry
functions should preserve the chosen loading semantics; automatically running
all files at process startup would not in general be equivalent.

Captured state offers another route: materialize parts of the post-boot class
and object graph directly rather than replaying the code that constructed
them. A design must identify which effects are restored and which code is
replayed, avoiding duplicated initialization and side effects. The split is a
central research question, not a solved serialization scheme.

The runtime must define how much Ruby dynamism this target supports:

- Known instance variables can be concrete fields; unknown or dynamically
  named variables can use a side table or be rejected in a stricter mode.
  Reflection, setting and removing variables, and field presence must agree.
- Captured methods can be direct Go methods, with method metadata for dynamic
  lookup, aliases, visibility, and redefinition where supported. An alias must
  retain the method entry selected when the alias was created; simply calling
  the original name later can behave differently after redefinition.
- A known `define_method` block can have a generated implementation installed
  under a runtime-selected name. A method generated from a new `eval` string
  still requires a runtime compiler or interpreter, a captured equivalent, or
  an explicit unsupported-operation error.
- Runtime-created classes and methods can use a generic representation, or be
  excluded by an explicitly documented closed-world mode.
- Calls can be direct where the receiver and target are proven, guarded where
  assumptions might change, and dynamically dispatched otherwise. Guards need
  invalidation or a correct fallback when definitions change.

Go embedding alone does not implement Ruby inheritance or overriding. In
particular, a superclass method calling an overridable method must dispatch
according to the actual Ruby receiver. Included and prepended modules, singleton
classes, and built-in subclasses also need a deliberate representation. How
generated layouts compose across inheritance, how allocation finds the right
concrete type, and how methods access it are open design questions.

## Capture boundaries and startup

Post-boot capture is valuable but not a proof of the whole program. Routes,
jobs, input data, or later initialization can create classes, methods, and
instance variables that were not observed. Fields may also be found through
source or bytecode analysis; observed instances alone do not enumerate every
possible variable. Representative workloads improve coverage but cannot prove
completeness. The capture format should record provenance and distinguish
observed facts from assumptions and inferred types.

Live resources such as database connections, sockets, file handles, locks,
threads, and process-specific state generally need fresh initialization in the
generated process. Capture must classify what is program shape, what state is
safe to reconstruct, what resources need recreation, and what initialization
must still run. Configuration and environment dependencies should be recorded
and checked or explicitly baked into the generated build.

The proposal accepts dropping Ruby source locations and Ruby-style backtraces.
Go-level diagnostics and backtraces are the intended direction, but useful
stack traces are not automatic: their quality depends on how generated calls,
errors, and any interpreter fallback are represented. Other compatibility
tradeoffs should be documented as the target is defined.

## Why explore it

Concrete layouts may make common instance-variable access a direct Go field
operation. Captured receiver and method information may enable direct calls,
and observed or inferred types may support specialized operations. This could
give the Go compiler more opportunities to optimize application code.

None of those gains is guaranteed by generating structs or one file per Ruby
file. Generic values, indirect method calls, guards, and Rails framework
operations may still dominate. Capture may also bake in assumptions that do not
hold for other requests or environments. Performance and correctness need to
be measured against the same application and workload, not inferred from how
Go-like the output looks.

## Suggested first experiment

1. Capture a representative eager-loaded Rails application and selected
   request workloads, preserving the original application unchanged.
2. Select a few application classes and generate concrete Go structs,
   allocators, captured method implementations, and enough runtime metadata to
   execute them. Start with generic values and a dynamic fallback.
3. Exercise class reopening, inheritance and overridden calls, dynamically
   added instance variables, aliases, conditional definitions, and a method
   generated by a Rails-style macro. Record unsupported behavior explicitly.
4. Compare responses and relevant side effects against the reference app, then
   benchmark the same requests. Profile field access and dispatch before adding
   typed fields, direct calls, or more aggressive specialization.
5. Use the results to decide whether to expand coverage, retain a hybrid
   runtime, or pursue a stricter application-specific compilation mode.

This document records a design direction and hypotheses, not a claim that a
complete implementation or a performance improvement has been demonstrated.
