**NEVER submit issues, pull requests, comments, reviews or any other content to third-party repositories or projects (e.g. mruby/mruby), not even under a broad approval such as "do it all". Every single item must first be shown to the user, vetted by them, and explicitly approved for posting. Unvetted AI-written submissions can be seen upstream as misuse of AI. Do not access (not even read) mruby/mruby issues or pull requests without the user's explicit consent for each one.**

# AGENTS.md

Guidance for AI agents working in this repository.

## Project

ORuby (`github.com/oruby/oruby`) is a Go package that embeds [mruby](https://github.com/mruby/mruby) via cgo and exposes Go types/functions to mruby scripts. Status: pre-release, API still changing.

**Ibis (`ibis/`, `--target=ibis`):** before any Ibis work, read [docs/IBIS_VISION.md](docs/IBIS_VISION.md). It is the owner's definition of what Ibis is (a general Rails app compiler that optimizes Rails idioms and slow paths to native Go, with bytecode fallback) and overrides any brief or review that drifts from it.

## Setup & build

mruby is a git submodule (`mruby/`, tracking upstream `master`: the `4.1.0` tag was cut from an older release branch and lacks fixes oruby needs, such as bare `raise`/`$!`, keyword arguments in bare `super`, native `autoload` and refinements) and must be built before any Go code compiles. mruby vendors Prism's C parser in its tree (no nested submodule since mruby f4f3a3f96).

```sh
git submodule update --init                  # populate mruby/
make                                          # builds mruby/build/host/lib/libmruby.a, runs check_api.rb, go build
```

- Requires: Go (see `go.mod`), a C toolchain (clang on macOS), Ruby + rake (mruby build), readline/ncurses.
- `MRUBY_CONFIG` is selected by the Makefile: `scripts/build_config_darwin.rb` on macOS, `scripts/build_config_unix.rb` elsewhere (Windows included). Gems compiled into libmruby are listed in `scripts/oruby.gembox`.
- `make bin` — builds `bin/oruby`, `bin/orbi`, `bin/orubyc`; next to `lib/oruby` they run in-tree. It also writes `gem`, `bundle`, `bundler`, `irb`, `rdoc`, `ri`, `rbs`, `erb`, `syntax_suggest` into `bin/` (`scripts/gen_bin_stubs.rb`): RubyGems stubs with MRI's load-relative prologue, which run the `oruby` beside them, in-tree or installed (`make install` writes them again there). `make install PREFIX=…` installs tools + `lib/oruby`. `oruby`/`orbi` load RubyGems at startup (`--disable-gems` skips it).
- `make check` — `scripts/check_api.rb` lists `MRB_API` functions from mruby headers that oruby does not use (no `C.name(` in a root `.go` file, no call in the `go-*.c`/`go-*.h` shims); its `IGNORED` table holds the ones left out on purpose, with the reason. mruby calls that can raise go through a protected shim in `go-mrb.h` (`_mrb_protected_op` & co.) and come back to Go as an `error`, never as a longjmp across Go frames.
- `make update` — clean, pull latest submodule, rebuild libmruby. Before moving the submodule, `ruby scripts/mruby_patch_check.rb <mruby-tree>` (e.g. a `git -C mruby worktree` at `origin/master`) applies every build-time patch (`scripts/mruby_vm_compat.rb`, `mruby_hash_codes.rb`) without building and lists all the spots whose upstream text drifted, where the build would stop at the first. `make patch-check` runs it on a fresh worktree of `origin/master` (removed afterwards); `make pull` runs it on the submodule after moving it.
- Symbol names: in C use `MRB_SYM(name)` (and `MRB_SYM_Q`, `MRB_IVSYM`, …), in Go the `oruby.Sym_name` constants, rather than interning a literal at run time; a new name becomes a constant after `make` (tools/gensym). A name missing from the table is a compile error, not a wrong symbol.
- Go's build cache does not track mruby's headers or `libmruby.a`: after rebuilding libmruby against a different mruby revision, run `go clean -cache` (or build/test with `-a`), otherwise cached cgo objects with the old struct layout crash at `mrb_open` ("allocation failure").
- Windows: build in an MSYS2 UCRT64 shell (pacman's `make`, `mingw-w64-ucrt-x86_64-gcc`, `ruby`, `libffi`; the Windows Go install on `PATH`) with plain `make`: the Makefile's Windows branch builds libmruby with `build_config_unix.rb` (rake run as `ruby -S rake`) and the programs as `bin/*.exe`, linking libffi and winpthread statically, so `oruby.exe` needs only system DLLs. RubyGems stubs get a `.cmd` beside them. C extensions are not loaded on Windows yet.

## Testing

```sh
make test          # root package + each gem/* package (see Makefile list)
go test ./...      # alternative; gem/signal is excluded in Makefile
go test -run TestName .            # single test, root package
(cd gem/json && go test -run X)    # single gem
```

**Reference Ruby is MRI 4.1 from mise** (`mise install ruby@4.1`), for behavior and for timing. It moves to each 4.1.x fix release as it comes out; mise's `4.1` link points to the installed one, so write `4.1` in paths, not a patch version. Call it by its full path: plain `ruby` is another version (whatever mise or `PATH` has active).

```sh
~/.local/share/mise/installs/ruby/4.1/bin/ruby          # interpreter
~/.local/share/mise/installs/ruby/4.1/bin/ruby --yjit   # YJIT
```

Do not use `4.1.0-preview1` for YJIT figures: it was built without YJIT, and `--yjit` there only prints a warning and runs the interpreter. Check with `ruby --yjit -v`, which must say `+YJIT`.

**Before each commit that changes `pure/` or `compiler/` for speed**, all of these must pass:

```sh
go test ./pure && go test -tags pure_gcverify ./pure
CGO_ENABLED=0 go test -tags oruby_pure ./tools/purerun
go test ./compiler                  # about 2.5 minutes; compiled programs on pure are tested only here
ruby scripts/spec_run.rb -b <new pure binary> -o <dir> -c <results.json of the commit before>
```

The spec run (reference Ruby, `oruby-evalc` beside the binary) must show no file with more failures than before. A fast path must give MRI's result for every input it accepts: encodings, subclasses, `compare_by_identity`, integers at the Fixnum limits (-2**62 .. 2**62-1), redefined methods, and a receiver changed by the block. In `pure/`, never hold `RArray.slice()` (or a String's bytes) while Ruby code can run: iterate with `live()` or copy, and give a buffer back for reuse only in a collection. Judge speed on real Ducien pages, not on micro-benchmarks or `GET /up` alone.

Tests need the built `libmruby.a`; if you see cgo/link errors about `mruby.h` or `-lmruby`, the submodule isn't built.

Test helpers (root package): `Expect`, `ExpectEql`, `ExpectNilError`, `ExpectErr`, `Pending` in `helpers_test.go`. Typical test pattern:

```go
mrb := oruby.MrbOpen()
defer mrb.Close()
v, err := mrb.Eval(`ruby code`)
```

## Layout

| Path | Purpose |
|------|---------|
| `*.go` (root) | Bindings. Files mirror mruby headers: `array.go` ↔ `mruby/array.h`, `string.go`, `hash.go`, `class.go`, `proc.go`, `variable.go`, `compile.go`, `irep.go`, `gc.go`, … `mruby.go` ↔ `mruby.h` (largest; core `MrbState`). |
| `pure_facade.go` | The root package under `-tags oruby_pure`: every other root file has `!oruby_pure`, and this one gives package `pure` the same names, so `import "github.com/oruby/oruby"` works on both runtimes. `rt/` has the calls whose signatures differ (`rt.Funcall`, `rt.Int`, `rt.YieldE`). |
| `go*.go` (root) | Go-side conveniences on top of the raw API: `goclass.go`, `goobject.go`, `goarray.go`, `gohash.go`, `gostring.go`, `goerror.go`, `goprint.go`. |
| `reflections.go`, `value.go`, `args.go` | Go ↔ mruby value conversion (reflection), `Value`/`MrbValue`, argument parsing (`GetArgs*`, `Args*` aspecs). |
| `go-mrb.h`, `go-mrb.c` | C shims: inline wrappers for mruby macros (`_MRB_...`) and Go↔C callback trampolines. |
| `prism.go`, `go-prism.c` | Source rewriter: parses Ruby with Prism (inside libmruby) and rewrites, by exact node span, the constructs mruby's codegen rejects or gets wrong (flip-flops, `A::B \|\|=`, gvar aliases, dynamic alias/undef, `**obj` without `#to_hash`, a brace-less Hash in an Array literal, …) into code it compiles; helpers are `Kernel.__oruby_*__` in `mruby.go`. |
| `scripts/gen_csv.rb` | Writes `gem/stdlib/ruby/csv.rb` from the reference Ruby's csv gem (one file, no documentation). Run it with that Ruby. |
| `scripts/gen_release_libs.rb` | Writes `gem/stdlib/ruby/mri/*.rb`: the reference Ruby's own pure-Ruby libraries, without documentation, and net/http and openssl's `ssl.rb` and `buffering.rb` in `gem/nethttp/mri`. The Go under those (`gem/nethttp/ssl.go`) runs crypto/tls over a memory buffer: a socket is only read and written by Ruby's nonblocking calls, so waits, signals and timeouts are Ruby's. Run it with that Ruby. |
| `scripts/spec_fetch.sh` | Fetches the specs in the reference release's own source into `tmp/spec-4.1`, which `scripts/spec_run.rb` then uses. ruby/spec's master lags behind a release: MRI fails some of it. |
| `scripts/gen_unicode.rb`, `scripts/unicode/`, `internal/ucd/` | The Unicode tables (18.0.0) both runtimes share. `ruby scripts/gen_unicode.rb [UCD dir]`, then `go generate` in `gem/regexp/mrbre`. |
| `tools/purerun/testdata/` | Case files with Ruby 4.1's output (`NAME.txt`), run on pure interpreted and compiled, and in part on standalone (`gem/stdlib/conversions_test.go`). `ruby41.rb` and `ruby41_libs.rb` hold what changed between 4.1's preview and its release. After a new 4.1.x, regenerate: `cat _prelude.rb NAME.rb > x.rb; ruby -W0 x.rb > NAME.txt`. |
| `go-prism-serialize.c`, `scripts/gen_prism.rb`, `scripts/prism/` | MRI 4.1's bundled `Ruby::Prism` (behind `Proc`/`Method`/`UnboundMethod`/`Location#syntax_tree`) and `Ripper` (Prism's Ripper translation). `make bin` runs `gen_prism.rb`, which renders Prism's Ruby lib, at the revision mruby vendors (its `REVISION` file; fetched once from GitHub into `mruby/build/prism-ruby-<rev>`, since mruby vendors only the C parser), into `lib/oruby/4.1.0/ruby/` (generated, git-ignored) with `scripts/prism/oruby.rb` as its backend in place of `ffi.rb`; libmruby leaves Prism's serialization out (`PRISM_BUILD_MINIMAL`), so `go-prism-serialize.c` compiles it (`Kernel.__oruby_prism_*`). |
| `tools/gensym`, `presym_gen.go` | Presyms for oruby: gensym collects the symbol names the Go and cgo C code look up by literal (`Intern("x")`, `mrb_intern_lit(mrb, "x")`, …) into the `scripts/mruby-oruby-presym` gem, so libmruby preallocates them, then writes `presym_gen.go`, a Go constant per name (`Sym_to_s`, `SymQ_nil`, `IvSym_name`, `GvSym_stdout`, `OpSym_add`). `make` runs both steps around the libmruby build; both outputs are generated, do not edit. |
| `signal.go`, `go-signal.c` | Asynchronous requests into Ruby: OS signals (`signal.Notify`) and `Timeout.timeout` deadlines (a Go `context.WithTimeoutCause` per block, derived from the state's current one: `mrb.GoContext()`). A goroutine marks the request and arms a one-shot `code_fetch_hook` (or the injector polls it), which raises at the VM's next instruction (`Signal.__oruby_signal__`, `Timeout.__oruby_expire`). `gem/signal` and `gem/stdlib/ruby/timeout.rb` hold the Ruby side; `cmd/oruby` installs MRI's default signal handlers (`signal.InstallDefaults`). |
| `gems.go` | Go-gem registry: `oruby.Gem(name, initFn)`, `Resolve`, `Require`. |
| `gem/load/` | `require`/`load`/`autoload` (a port of MRI's load.c). A `.rb` file comes from bytecode where it can: `lib/oruby/4.1.0/rubygems.orb` and `stdlib.orb` (`tools/genbytecode`: the stdlib and the bundled gems, memory-mapped, `golayout.go`), else the disk cache (`ORUBY_CACHE_DIR`, default the user cache dir; per oruby executable, an entry per file holding its source's SHA-256). The load path search skips stat calls in directories that do not change while a program runs (ORuby's libraries, installed gems: `dirIndex`), and finds a file added since by searching again without it before a LoadError. Go stand-ins vs the bundle (`extensions.go`): in cgo oruby a bundle gem whose C extension was built here wins over oruby's Go version of it (openssl, psych, date, json, erb/escape, …), unless the app's `oruby.yml` asks for Go (`extensions: go: [openssl]`, or `mode: go` with `c: [...]`); without a built extension, a version newer than an embedded `oruby.GemSpec` wins. A Go gem and its aliases load all from Go or all from the bundle (`GemGroupInitialized`); `yaml` follows psych. Net::HTTP is the release's own Ruby code everywhere (`lib/oruby/4.1.0/net`, or embedded from `gem/nethttp/mri`) and works with either openssl. Keep the Go versions: they are what pure and forced configs use. |
| `gem/<name>/` | Core and MRI 4.1 stdlib gems implemented in Go (base64, json, io, regexp, time, process, zlib, yaml, ffi, fiddle, database (sqlite3), erubi, …). `gem/rb` holds shared Go-gem helpers; `gem/fullcore` blank-imports `gem/stdlib`. |
| `gem/regexp/`, `gem/regexp/full/native_fast.c` | Regexp and MatchData. On cgo, mruby-regexp's engine (`re_exec.c`/`re_compile.c`, the patched copies in `mruby/build/host/oruby-core/regexp/`) runs most patterns. `native_fast.c` answers `=~`, `===`, `match?`, `match`, String's `sub`, `gsub`, `scan` and `split` (with a String separator too) and MatchData's `[]`, `$1`…, `pre_match`/`post_match` in C for a regexp the Go side marked (`markNative`: hidden ivar `__oruby_rx`) and an ASCII or UTF-8 subject; anything else goes to the Go method (`__oruby_rx_slow_*`, `__oruby_md_slow_*`) in the same frame. A C match leaves `$~` a pending Array; go-mrb.c's getter wraps it (`_orb_backref_wrap`) in a MatchData with no Go data yet, which Go fills in on first use: get a MatchData's Go struct with `matchDataOf`, never `mrb.Data(x).(*MatchData)`. A gsub piece in an encoding other than UTF-8 that is not ASCII only sends the pieces to the Go `Regexp.__oruby_join_pieces` (encBuf's rules). Test changes to these against the Go methods, which stay callable as `__oruby_rx_slow_<name>`. |
| `goext/` | Nested Go module (`github.com/oruby/oruby/goext`, own `goext/go.mod`) holding the 30 opt-in Go-based replacements for third-party Ruby gems (pg, mysql2, sqlite3, nokogiri, msgpack, hiredis, nio4r, puma_http11, websocket, bcrypt, argon2, scrypt, rbnacl, ed25519, brotli, zstd, commonmarker, oruby-oj, oruby-vips, oruby-fast_blank, oruby-escape_utils, oruby-xxhash, …). Not linked into standalone `oruby`/`orbi`/`orubyc` (so upstream C extensions build and run naturally via `gem/capi`); linked per-project via `oruby.yml` `extensions:` (`mode: c\|go\|auto`, `go: [...]`, `c: [...]`) or `--go-ext` on `oruby build` (`dev`, `exe`, `native`) and `oruby-compiler`. All but `concurrent-ruby` build on both runtimes; their Ruby glue is a `.rb` with its `.mrb` beside it for pure (`goext/internal/glue`, `go generate` after changing the `.rb`), and their tests run on both (`goext/internal/gemtest`). Metadata catalog is in `compiler/goext.go`; Category A scalar/bytes gems (`fast_blank`, `escape_utils`, `xxhash`, `zstd`, `brotli`) export pure-Go kernels and use guarded zero-cgo direct Go calls in `compiler/intrinsics.go` (`mrb.AotIntrinsicOK` + `mrb.AotStringBytes`). |
| `gem/capi/` | Ruby C API: MRI's extension API (`include/ruby.h`, `ruby/*.h`: own headers with MRI's names, signatures and VALUE layout, not copies) over the mruby C API, for the one `mrb_state` of standalone oruby (`orb_capi_bind`; unbound when it closes). A VALUE is a word as MRI's (immediates encoded as MRI does, an object is its mruby address, others boxed); TypedData `dmark` and `rb_gc_register_address` are GC hooks (`ORubyVMCompat.capi_gc_hooks`). An extension is a Go package that includes its C sources and calls `capi.Extension(name, unsafe.Pointer(C.Init_name))`; `require name` runs Init (a raise in it is the require's error). `gem/capi/testext` tests it. mkmf works against it (`lib/oruby/4.1.0/mkmf.rb`, RbConfig's build settings; `make capi-lib` builds the `lib/liboruby-capi.a` + `lib/libmruby.a` its link tests use). An extension is either compiled in (`oruby build`, below; a Go gem `x.so`, which `require "x"` finds after the load path's files, as MRI finds a `.rb` before a `.so`) or a library mkmf built (`gem install`), which `require` loads with dlopen (`capi.LoadLibrary`: the running oruby exports the `rb_*` functions; `-rdynamic` on Linux). Only a library built against these headers loads: each carries the `oruby_capi_abi_1` marker, so an MRI-built `.bundle` is a LoadError, not a crash. |
| `gem/rbs/` | The rbs gem's C extension (`rbs_extension`) compiled through `gem/capi` from the vendored gem's sources (`lib/oruby/gems/4.1.0/gems/rbs-4.4.0`, unchanged). `cmd/oruby` and `cmd/orbi` import it. A gem whose extension is a Go gem by that name counts as built (`missing_extensions?`, `gem/stdlib/builtin_gemspecs.go`). |
| `gem/oj/` | oj 3.17.8: its C extension and Ruby library vendored unchanged (`gem/oj/ext/oj`, `gem/oj/lib`) and compiled in through `gem/capi`, as rbs (`cmd/oruby/ext_oj.go`, `cmd/orbi/gemfile.go`). The pure-Go Oj lives in `goext/oruby-oj` for opt-in `oruby build` / AOT compiler use (when selected, `oruby build` omits `ext_oj.go` so the two do not collide). |
| `compiler/` | Ruby-to-Go AOT compiler (`compiler.go`, `codegen.go`, `resolver.go`, `goext.go`, `intrinsics.go`). Emits pure-Go unboxed `func <fn>_typed(...)` fast paths for `int64`/`float64`/`bool` methods (`types.go`, `typed_codegen.go`), guided by `.rbs` files or inline `#: (...) -> ...` / `# @rbs` comments (`rbs.go`, `--rbs`, `--check-rbs`) as well as automatic inference, guarded at entry by mruby's 2-way method cache (`AotCompiledMethodOK` / `AotDefineMethodTracked` in `goaot.go`) and operator-redefinition checks (`AotIntCanRun` / `AotFloatCanRun`). Binary size: `-gems all|core|auto` (the web gems — HTTP, Rack, Net::HTTP with TLS, sockets, open-uri; `gem/stdlib/gems_web.go`, `openuri.go` — are behind the `oruby_slim` build tag, 7 MB; `auto` decides from the program's requires, `compiler/gems.go`) and `-strip` (drops DWARF/symbols, 8 MB; off by default so Go debuggers work): a hello world is 29.5 MB, 22.2 slim, 13.9 slim and stripped. `-pkgsize N` splits a bundle into Go packages of about N modules (parallel, cached `go build`); `-progress on|off|auto` reports the stages. |
| `cmd/orbi` | REPL (mirb equivalent). |
| `cmd/oruby` | Script runner (mruby equivalent). |
| `cmd/orubyc` | Compiler (mrbc equivalent), and `oruby init` / `oruby build` (`oruby.yml`, `config.go`). `--target=exe`: one executable, the oruby command with the Gemfile gems' C extensions and opt-in `goext/` Go extensions compiled in and the project's `.orb` (with `lib/oruby/4.1.0` as `stdlib/`) embedded; `--target=dev`: `bin/oruby`, the same without the bundle, using the building ORuby's libraries; `--target=native`: hybrid Go AOT module (`compiler/` + C extensions + opt-in `goext/` Go extensions + generated `go.mod`). Each C extension's `extconf.rb` runs under oruby's mkmf; its Makefile's sources and flags become a generated Go package (`native.go`); the binary is a Go module generated in `<project>/tmp/oruby-build` that replaces `github.com/oruby/oruby` (and `github.com/oruby/oruby/goext` when used) with the source tree (`ORUBY_SRC` or the install prefix) and copies `cmd/oruby`'s sources (`binary.go`). |
| `cmd/oruby-evalc`, `internal/evalserver` | The pure runtime compiles eval strings in a child process (`pure.SubprocessEvalCompiler`, `ORUBY_EVAL_COMPILER`) speaking `internal/evalserver`'s protocol: `orubyc --eval-server` serves it, and so does `oruby-evalc`, which links only the root package and libmruby (6 MB static, vs 26 MB for orubyc) for shipping beside a pure program. |
| `scripts/` | mruby build configs, gembox, API-coverage and `.def` scripts. |
| `lib/oruby/` | Install layout of the Ruby libraries ORuby ships as files: vendored RubyGems/Bundler 4.1.4 (`4.1.0/`), MRI default gem specs (`gems/4.1.0/specifications/default`) and MRI 4.1's bundled gems rbs, rdoc, irb and reline (`gems/4.1.0/gems`, `specifications`). Unmodified upstream copies — do not edit. `golayout.go` finds it from the executable (`<prefix>/bin/oruby`). |
| `mruby/` | Submodule — **do not edit**. |

## Conventions

- **Naming:** mruby C `mrb_foo_bar(mrb, ...)` → Go `mrb.FooBar(...)` on `*MrbState` (or on `RClass`, etc.). Keep argument order, drop the `mrb_state*`. Each wrapper should call `C.mrb_foo_bar(` literally, or a `go-mrb.h` shim that does, so `check_api.rb` detects it.
- Put a new binding in the root file named after the mruby header that declares it (`mruby.h` APIs may also live in `class.go`).
- mruby macros can't be called from cgo — add a `static inline` `_MACRO_NAME` wrapper in `go-mrb.h`.
- Method callbacks have signature `func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue` (`MrbFuncT`). Raise errors with `return mrb.Raise(mrb.EArgumentError(), msg)`.
- **New gem:** create `gem/<name>/` package, register in `init()` via `oruby.Gem("<name>", func(mrb *oruby.MrbState) interface{} {...})`, add a `_test.go`, add it to the `test` target in `Makefile`, and optionally to `gem/fullcore`.
- Platform-specific code uses `_unix.go` / `_windows.go` / `_darwin.go` / `_linux.go` suffixes.
- cgo flags are in `mruby.go`. Note the `MRB_INT64 … MRB_NO_BOXING` CFLAGS apply to 64-bit platforms (`amd64` and `arm64`); they must match how libmruby was built (`scripts/build_config_*.rb` + gems).
- Go sources use LF; `Makefile`, `README.mkd` and `scripts/*` use CRLF. Preserve existing line endings when editing.
- Format with `gofmt`; run `go vet ./...` before finishing.

## Gotchas

- `MrbState` is not goroutine-safe; it carries a `sync.Mutex`, and code from other goroutines/signal handlers should go through `mrb.Inject` / `mrb.InjectFunc` rather than calling the state directly.
- Values returned to mruby must stay reachable; the state keeps Go callbacks/objects in maps (`mrbProcs`, `classmap`, `funcs`) to keep them from being GC'd. Follow existing patterns rather than passing Go pointers into C directly.
- Always `defer mrb.Close()` in tests and examples.
- Ruby that oruby runs at every start belongs in a `.rb` file, not a Go string: `gem/rb.LoadRuby` (and `MrbOpen`'s `oruby_internal.rb`, through the `oruby.PrecompiledLoader` hook gem/rb sets) loads it from `gem/rb/precompiled.orb` by the source's SHA-256, so it is not parsed at run time. `go run ./tools/genbytecode -core-ext` (part of `make`) rebuilds that file; a source that changed since is compiled at run time, still correct.
- `gem/core_ext/core_ext.orb` (core_ext's Ruby as bytecode, `go run ./tools/genbytecode -core-ext`, which `make` runs) is used for each source whose size matches its manifest; there is no hash at run time. After editing `gem/core_ext/ruby/*.rb`, run `make` (a plain `go build` compiles a changed-size file from source, and a same-size edit is caught only by `TestCoreExtOrbFresh`).
- A signal or a `Timeout.timeout` deadline reaches Ruby only when the VM runs its next instruction. A Go method that blocks for long should wait on `mrb.GoContext()` (pass it to `net/http`, a `net.Conn` deadline, a `select`) and on `mrb.SignalWake()`; when either fires it returns `mrb.RaiseError(err)` for a non-nil `mrb.ContextErr(ctx)` / `mrb.CheckSignals()`. Otherwise the timeout or Ctrl-C waits until the call returns (a second SIGINT still ends the process).
