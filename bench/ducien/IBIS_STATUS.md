# Ibis + Ducien Status & Handoff

## 1. Current State on `ibis` Branch

Ducien production (`RAILS_ENV=production`) boots, connects to local PostgreSQL, and returns HTTP 200 for `/up`, `/en/about`, and `/en/privacy` under Ibis (`pure`, `CGO_ENABLED=0`, `-tags oruby_pure`). The two public pages render ERB and match MRI byte for byte after masking their per-request CSRF tokens.

### Fixes Included Since `b421e20`
- **`gem/marshal/reader.go`, `gem/marshal/writer.go`, `gem/marshal/marshal_pure_test.go`:** `Struct` detection (`isStructObject`) and `to_a` dumping on `pure` (allows MRI and Ibis to share Solid Cache).
- **`pure/array_methods.go`:** `Array.[]` class method (supporting `Array` subclasses).
- **`pure/class_methods.go`:** `module_function :sym` sets `VisPublic` on the singleton method even if the instance method was already private (`Rack::Utils.forwarded_values`).
- **`pure/numeric_methods.go`:** `Float#round(ndigits)` optional digits argument (`ActiveRecord::LogSubscriber#sql`).
- **`gem/erubi/erubi_pure.go`:** `pure.MarkFallbackGem("erubi")` so Rails bundles load their own `erubi` gem for ActionView's `BLOCK_EXPR` ERB subclass hooks.
- **`pure/string_methods.go`:** `String#delete!` (`SecureRandom` / `urlsafe_base64`).

### Latest Ducien Production Build Metrics
- **Generate (`orubyc build --target=ibis`):** ~7.1 s
  - 712 Go files, 121 MB generated project (`g000..g016`), 105 MB embedded `aot_bundle.orb`, 11 `goext` extensions (`bcrypt`, `bcrypt_pbkdf`, `ed25519`, `erb`, `msgpack`, `nio4r`, `nokogiri`, `pg`, `puma`, `ruby-vips`, `websocket-driver`).
- **Go build (`CGO_ENABLED=0 go build -tags oruby_pure`):** ~25.5 s (full) / ~3–4 s (incremental runtime rebuilds) -> ~197 MB binary.

### Matched `/up` Production Benchmark (MRI 4.0.10 + YJIT vs Ibis `pure`)
Local PostgreSQL, 200 warm-up + 3 × 2,000 sequential keep-alive requests, identical 73-byte response (`7e6c9877b2dec7df`):

| Runtime | p50 | p95 | Req/s |
|---|---:|---:|---:|
| **MRI 4.0.10 + YJIT (1 Puma thread)** | **308.6 µs** | **570.2 µs** | **2,822** |
| **Ibis (`pure`, app-only AOT)** | **850.2 µs** | **971.0 µs** | **1,135** |

Ibis is currently **2.75× slower** at single-worker median latency on `/up` (with Rails and all gems still interpreted from `.orb`).

---

## 2. Production ERB and PostgreSQL

`String#setbyte` supports Rails' CSRF token generation. The pure implementation of `Kernel.__oruby_dstr_enc` applies the same ASCII-only source encoding rule as the cgo compiler helper. This lets the rendered HTML complete the Rack response. The AOT string-length shortcut also honors binary encoding.

Measured on the same local setup with one Puma thread, 30 warm-up requests per runtime, and three rounds of 200 sequential keep-alive requests. Both pages returned identical HTML across runtimes after masking the CSRF meta token.

| Route | MRI + YJIT p50 | Ibis p50 | MRI + YJIT req/s | Ibis req/s |
|---|---:|---:|---:|---:|
| `/en/about` | 0.95 ms | 3.14 ms | 983 | 304 |
| `/en/privacy` | 0.87 ms | 4.16 ms | 1,078 | 229 |

The benchmark uses normal warning-level production logging. Earlier error-path runs exposed a `LocalJumpError` in Ducien's `rescue_from` handler and a delegation error in debug-level SQL logging. Those paths still need separate verification.

---

## 3. Roadmap

1. A 12-second Ibis `/en/privacy` profile showed 44.7% of CPU samples in Go's Darwin thread wake-up primitive and 33.3% in the Ruby VM, including its callees. Recheck the scheduler cost on Linux and profile allocations before choosing which parts of the Rails request path to generate as Go.
   On this macOS setup, a repeat comparison with the same Ibis binary showed that `GOMAXPROCS=1` reduced median latency from 6.29 ms to 4.34 ms and increased p95 from 7.01 ms to 14.20 ms.
2. **Correctness gate:** Run Ducien's own `test/` suite under Ibis and diff against MRI.
3. **Other known gaps:** `IPAddr#to_range`, `Fiber#transfer`, Solid Cache / Solid Queue on `pure/thread.go` (`Concurrent::FixedThreadPool`), pure signal delivery, compiled `source_location`/backtraces.
4. **Architecture direction:**
   - Current `--target=ibis` is native AOT exported as a Go module (app-only compiled, Rails/gems interpreted in `.orb`).
   - Next phase: boot and eager-load the Rails application at build time using cgo `oruby`. Let Rails and its gems run their initializers, load modules, and define methods dynamically. Once initialization completes, capture method bytecode (`mrb_irep`) and the runtime metadata needed to reconstruct the definitions, including class and module relationships, method ownership and visibility, and constants referenced by the compiled code.
   - Generate a Go module from that snapshot, initialize its runtime state, and build the executable with `go build`. Recreate database pools, sockets, threads, and environment-dependent state at runtime. Guard compiled assumptions so that later method redefinitions and `eval` can still use Ruby dispatch. Use the captured routes, schemas, and template bytecode to identify hot paths for more direct Go generation.
   - Ignore `../ibis` (the Gin-based Go web framework) for now; only consider it as an optimization target after Ducien boots and serves real data.

---

## 4. Post-Boot Capture Prototype

Run `oruby bench/ducien/capture.rb BOOT_FILE SNAPSHOT_JSON` with a cgo ORuby
executable built from this branch. `BOOT_FILE` must return after initialization,
so use a Rails environment file or a boot harness that does not start a listener.

The prototype records named classes and modules, ancestry, direct instance and
singleton methods, visibility, aliases, source locations, and constant names.
The JSON contains deduplicated RITE method bodies. It marks methods with a captured
environment and counts anonymous modules. Captured values, constant values, and
anonymous module definitions still need serialization before replay.

Zeitwerk still runs during the build-time Rails boot so Rails and its gems can
resolve and eager-load their constants. A replayed snapshot can eventually
restore the captured definitions directly. Runtime autoloads and references to
Rails' autoloader API still require compatibility and must be verified separately.

A Rails 8.1 boot fixture with eager loading yielded 1,652 named definitions,
18,452 methods, and 13,232 distinct RITE images. A method defined by a Rails
initializer went through the existing bytecode-to-Go compiler, built with cgo
disabled, and returned the expected Ruby symbol in a Go test.

Ducien's production cgo boot now captures 7,574 named classes and modules and
66,229 direct method entries, with 40,255 distinct RITE bodies. The capture took
80.09 seconds including boot and produced about 42 MiB of JSON. It flagged
8,638 method entries with a captured environment and counted 8,102 anonymous
modules. The run used the mounted production bundle, the existing Go extension
selection, local PostgreSQL with the test schema, and dummy credentials.

The cgo loader now relocates ORB source paths and gives the bundled dependency
support files precedence. This lets Zeitwerk eager-load from one virtual path
and keeps Rails' application `lib` free of the generated support files. A
production boot probe completed in 80.98 seconds and found exactly one Action
Cable entry in `$LOADED_FEATURES`, at
`/@orb/0/gems/actioncable-8.1.4.1/lib/action_cable.rb`. Bundler setup also came
from the ORB. With the same binary and filesystem gems alone, Bundler still
raises `Bundler::GemNotFound` after rejecting gems with missing extension builds.
The performance baseline continues to use the existing production Ibis build.

The first replay experiment compiles the captured `BookField#jsonb?` body to
Go and installs it after a normal pure-runtime boot. The guard compares
normalized RITE bytecode with the live method and leaves it in place on any
mismatch. The first supported subset is public zero-argument methods without
closures, refinements, or nested bytecode. A later Ruby redefinition replaces
the compiled entry, and a stale snapshot then fails the guard. The standard
`--target=ibis` build still uses its existing file-based AOT path.

## 5. Fast Iteration Workflow

- **Database:** Use the local running PostgreSQL server directly (no separate disposable postgres needed). `ducien_production`, `ducien_production_cache`, `ducien_production_queue`, and `ducien_production_cable` already exist with schemas loaded.
- **Reusable dev workdir:** `/tmp/ducien-ibis-dev` has `app/`, `orubyc`, and `project/` (whose `go.mod` `replace`s `github.com/oruby/oruby` with `/Users/dmajkic/code/oruby`), so runtime/gem Go changes only need:
  ```sh
  cd /tmp/ducien-ibis-dev/project && CGO_ENABLED=0 GOWORK=off go build -p 2 -tags oruby_pure -o /tmp/ducien-ibis-dev/app/ducien-production ./main
  ```
- **Run Ibis:** From `/tmp/ducien-ibis-dev/app` with `RAILS_ENV=production RAILS_WITHOUT_SSL=1 RAILS_LOG_LEVEL=warn RAILS_MAX_THREADS=1 SECRET_KEY_BASE_DUMMY=1 AWS_EC2_METADATA_DISABLED=true AWS_REGION=us-east-1 B2_REGION=us-east-1 B2_ENDPOINT=127.0.0.1:9 B2_ACCESS_KEY_ID=local-benchmark B2_SECRET_ACCESS_KEY=local-benchmark B2_BUCKET=bench-only PORT=45482 ORUBY_EVAL_COMPILER=/tmp/ducien-ibis-dev/orubyc`.
- **Compare** using `bench/ducien/puma.rb` (port `45481`, `RUBY_YJIT_ENABLE=1`) and `python3 bench/ducien/bench.py 45481 45482`. Add `--path /en/privacy --host ducien.com --mask-csrf --warmup 30 --samples 200` for the ERB page.

## 6. Request-scoped send profile

A warmed `/en/privacy` request was profiled with `pure_callprof` around Rack
application dispatch on the Ruby state-owning thread. The response was HTTP
200. It recorded 26,090 sends, of which 8,549 were classified as interpreted,
18 as AOT, and 17,477 as Go (classification is based on the method found when
the report is dumped). The largest interpreted receiver/method counts included
`Hash#delete` (230), `OmniAuth::Strategy::Options#convert_key` (172),
`Concurrent::Map#[]` (165), `ActionDispatch::Request#get_header` (132), and
`String#blank?` (125). Send counts are not CPU time, and the displayed class is
the receiver, not necessarily the method owner. The snapshot compiler's current
zero-argument subset will not support many of these calls.

To reproduce without modifying the generated project or the application, run
`python3 bench/ducien/request_profile_overlay.py /tmp/ibis-profile`, build the
Ibis project with `-overlay /tmp/ibis-profile/rack-callprof-overlay.json` and
`-tags 'oruby_pure pure_callprof'`, and start one worker. Warm the desired route,
then send a request with `X-Ibis-Profile: 1`; the report is written to stderr.
This is an instrumentation build, not a latency benchmark. Use a single worker;
the overlay profiles only the first marked request.

## 7. Opt-in snapshot methods

Use the capture from section 4 and select methods by **defining owner**. The
normal Ibis boot runs first. Add `require "ibis/snapshot_methods"` after Rails
has initialized and before the server starts. The Ducien benchmark entrypoint
does this when `IBIS_SNAPSHOT_METHODS=1` is set.

For the production benchmark, copy Ducien's `app`, `config`, `db`, `lib`,
`public`, `Gemfile`, `Gemfile.lock`, and `config.ru` to a scratch directory.
Copy `ibis-production.yml` and `ibis_production.rb` from this directory into
that scratch app. From the scratch app, using `orubyc` built from this branch
and `ORUBY_SRC` pointing to the ORuby checkout, generate and build the project.

```sh
orubyc build --target=ibis --config=ibis-production.yml -o "$out" \
  --go-ext=bcrypt,bcrypt_pbkdf,ed25519,erb,msgpack,nio4r,nokogiri,pg,puma,ruby-vips,websocket-driver \
  --ibis-snapshot=/tmp/ducien-ibis-dev/production-snapshot.json \
  '--ibis-snapshot-method=Object#html_safe?' \
  '--ibis-snapshot-method=NilClass#present?' \
  '--ibis-snapshot-method=NilClass#blank?' \
  '--ibis-snapshot-method=String#blank?'
cd "$out"
CGO_ENABLED=0 GOWORK=off go build -p 2 -tags oruby_pure -o "$bin" ./main
```

Each supported selection gets its own stable package under `main/snapshot`,
named by the SHA-256 of its selector. It contains the captured method bytecode,
generated Go, and the guarded installer. The compiler decodes RITE images only
for selected methods. The initial leaf subset is straight-line, public zero-argument
instance methods without nested bytecode, exception handlers, captured locals,
or Ruby method calls. Consequently `String#blank?` is skipped. A matched
generated body runs inside the original Ruby frame after the VM checks
arguments. The original Proc remains visible to Ruby reflection, and a
redefinition gets a new Proc. The earlier `BookField#jsonb?` proof uses the
separate experimental installer that replaces the method body. The guarded
request-header experiment below adds two narrowly checked call shapes.

To measure actual executions, use the request-scoped profile here with
`IBIS_SNAPSHOT_METHODS=1`. Its `[snapshot: Owner#method]` rows count entries
into generated code. To benchmark, use ordinary builds and run both Ibis
binaries plus MRI/Puma against the same PostgreSQL schema and staged app.

```sh
python3 bench/ducien/bench.py 45481 45482 45483 \
  --path /en/privacy --host ducien.com --mask-csrf --warmup 30 --samples 200
```

### Ducien production measurement

The saved capture was reused. The embedded `BookField#jsonb?` proof body matched
its saved RITE image byte for byte, and the prior replay again passed its
redefinition and stale-body checks. The measured snapshot build generated
`Object#html_safe?`, `NilClass#present?`, and `NilClass#blank?`. On one warmed
`/en/privacy` request, the snapshot entry counters recorded 14 calls to
`NilClass#present?` and one to `NilClass#blank?`. There were no generated
`Object#html_safe?` entries in that request. `String#blank?` remained
interpreted and received 125 sends. A probe in the generated Ducien Go project
redefined `NilClass#present?` after installation. Fresh calls used the new
Ruby definition, an existing Method object still ran the captured definition,
and reinstalling the stale body was rejected.

On Apple M4, using separate output directories and the existing Go build
cache, generation took 5.94 s for baseline and 4.70 s with the method selection.
These are single-run timings and exclude capture.
Go builds took 25.26 s and 27.15 s, respectively. The binaries were
186,579,010 and 186,631,986 bytes. Two independently generated snapshot projects
compared byte for byte. Adding the generated snapshot files to the existing
baseline project and rebuilding in place took 4.50 s. The Go build log showed
compilation of the three snapshot packages and `main`, with the existing app
packages reused from cache.

The primary comparison used 100 warm-up requests per process and three rounds
of 500 sequential keep-alive requests with one worker per runtime. The table
shows the median of each round statistic. All three returned HTTP 200 and the
same 12,994 bytes of HTML after masking the CSRF token.

| Runtime | p50 | p95 | Req/s |
|---|---:|---:|---:|
| MRI 4.0.10 + YJIT | 0.89 ms | 1.16 ms | 1,069 |
| Ibis baseline | 5.05 ms | 5.89 ms | 192 |
| Ibis with snapshot methods | 5.03 ms | 6.46 ms | 184 |

A separate 30-warm-up, three-by-200 run measured baseline Ibis at 3.46 ms p50,
4.21 ms p95, and 270 req/s, and snapshot Ibis at 3.59 ms p50, 5.64 ms p95, and
260 req/s. MRI measured 0.92 ms p50, 1.51 ms p95, and 988 req/s. Across the
two runs the generated subset showed no throughput improvement.

## 8. CPU and allocation hotspots

Profiled the warmed production app on Apple M4 and in a Linux ARM64
container using the same staged Ducien source and local PostgreSQL. The
Linux CPU profiles used the default Go heap sampling rate and separate
12-second single-connection loads. The allocation runs use differences
between two forced-GC heap profiles after warm-up, with Go heap sampling
at 16 KiB. The profiled binaries used the ordinary file-based Ibis build.

### Mixed Hash keys

On Linux, `RHash.findMixed` accounted for 37% of CPU samples on
`/en/privacy` and 56% on `/en/about`, including callees. Most of that path
went through `MrbState.eql` to `Funcall`. On `/en/privacy`, request
instrumentation counted 288 comparisons of Hash objects that resolved to
the default `Kernel#eql?` identity check and eight comparisons that
resolved to Arel's Ruby implementation.

A scratch overlay avoided a Ruby frame only when lookup resolved to the
builtin identity function. Custom equality continued through Ruby dispatch,
and a test verified that redefining `eql?` after the initial Hash lookup
took effect. A same-binary Linux A/B test with 100 warm-up requests and
three rounds of 300 sequential keep-alive requests produced these medians.
Both modes returned HTTP 200 with matching HTML after masking CSRF tokens.

| Route | Baseline p50 | Shortcut p50 | Baseline req/s | Shortcut req/s |
|---|---:|---:|---:|---:|
| `/en/privacy` | 4.70 ms | 4.15 ms | 193 | 228 |
| `/en/about` | 6.62 ms | 5.08 ms | 142 | 187 |

A follow-up eight-second Linux CPU profile of the shortcut on `/en/about`
put mixed Hash lookup at 30% of samples, down from 56% in the baseline
profile. Flat CPU in frame setup fell from 14.8% to 1.3%.

The prototype preserves the current pure runtime behavior. MRI and cgo
mruby define structural `Hash#eql?`. Pure currently inherits the identity
check, so implementing structural equality and measuring it is part of
landing a compatible Hash optimization. The fast path can still apply
where lookup resolves to the genuine identity builtin.

### Action View's rescued `defined?` probes

`asset_path` and `compute_asset_host` each raised three rescued
`NoMethodError` exceptions per warmed privacy request. Bytecode calls
`__defined_method_on?` for explicit-receiver `defined?`, and pure did not
provide the helper. No Ruby `Exception#backtrace` reads were counted on
that request. Eager exception unwinding and trace materialization accounted
for approximately 19% of sampled allocation bytes on both platforms.

A scratch port of the missing helper removed the measured unwind allocation
on this route. In a fixed 800-request macOS comparison, sampled allocations
fell from 1.49 to 1.21 MiB per request. Both privacy and about returned
byte-identical HTML after masking CSRF tokens. A focused test covered
public, private, protected, dynamic and missing methods and a receiver
expression that raises.

### Cache decompression

The privacy request made three `ActiveSupport::Cache::Coder#load` calls.
Inflate accounted for 8.6–8.8% of sampled allocation bytes, largely in
`compress/zlib.NewReader`. Reusing a resettable reader for ordinary zlib
streams removes repeated decompressor allocation. A scratch experiment that
paired reader reuse with cheaper backtrace string formatting cut sampled
allocation bytes 12–13% over two 600-request A/B runs and preserved response
parity. The Ruby zlib and exception smoke tests passed for that overlay.
Fixing the missing helper removes the measured reason to format those
particular backtraces in the first place.

The macOS profile attributed 25% of CPU samples to
`pthread_cond_signal`. On Linux, the main CPU cost was VM dispatch and its
callees, particularly Hash equality and frame setup. Prioritize the missing
helper, a Ruby-compatible Hash comparison path, and reusable zlib readers
before adding more snapshot methods based on send counts.

Raw profiles, benchmark logs and prototype overlays are under
`/tmp/ducien-ibis-hotpaths`. The prototypes were tested through Go build
overlays. Ducien's checkout and Ibis runtime sources were left untouched
during this profiling pass.

### Explicit-receiver defined? helper

Pure now supplies `__defined_method_on?`. It honors visibility, lexical
refinements, and `respond_to_missing?`. The rebuilt cgo-free production app
returned identical masked HTML on `/en/privacy` and `/en/about` against the
previous build. The marked privacy request went from six Action View
`NoMethodError` backtraces to zero.

### Structural Hash comparison in the pure runtime

Pure now supplies structural `Hash#eql?` and `Hash#hash`. Mixed-key
comparisons use the direct path when method lookup resolves to the
builtin identity or structural comparison. Custom `eql?` methods and
later redefinitions go through Ruby dispatch. The focused Ruby fixture
matched MRI for order-independent hashing, recursive Hashes, colliding
custom hashes, exceptions from nested equality, and redefinitions.

The Linux ARM64 A/B build kept the explicit-receiver `defined?` helper
in both binaries. Each process warmed up with 100 requests per route,
followed by three rounds of 300 sequential keep-alive requests. Both
routes returned HTTP 200 and byte-identical HTML after masking CSRF
tokens.

| Route | Baseline p50 | Updated p50 | Baseline p95 | Updated p95 | Baseline req/s | Updated req/s |
|---|---:|---:|---:|---:|---:|---:|
| `/en/privacy` | 4.19 ms | 3.26 ms | 4.70 ms | 3.74 ms | 231 | 293 |
| `/en/about` | 6.60 ms | 3.27 ms | 7.81 ms | 3.74 ms | 142 | 292 |

A repeat on the same processes reversed the test order. Updated medians
stayed at 3.28 ms for privacy and 3.25 ms for about. Baseline medians
rose to 8.22 ms and 10.47 ms. The table reports the first run because
the size of the difference varied with time in the same processes.
The benchmark logs are under `/tmp/ducien-ibis-hash`.

### Zlib reader reuse and Hash iteration

Ordinary zlib inflate calls reuse resettable Go readers. The pool releases
the compressed input reference and discards readers that report errors.
Native `Hash#each` and `each_pair` yield key and value directly to
non-lambda bytecode and AOT blocks with exactly two required positional
parameters. Other block shapes still receive the pair Array.

The Linux ARM64 A/B comparison reused the same staged Ducien app and
PostgreSQL database. It used 100 warm-up requests and three rounds of 500
sequential keep-alive requests per route, with both optimizations enabled
in the updated binary. Both routes returned HTTP 200 and byte-identical
HTML after masking CSRF tokens. Allocation estimates came from heap
profile differences over 1,500 warmed requests per route and variant.

| Route | Baseline p50 | Updated p50 | Baseline req/s | Updated req/s | Baseline MiB/request | Updated MiB/request |
|---|---:|---:|---:|---:|---:|---:|
| `/en/privacy` | 3.55 ms | 3.59 ms | 264 | 262 | 1.13 | 1.08 |
| `/en/about` | 3.46 ms | 3.34 ms | 272 | 282 | 1.25 | 1.17 |

Across the allocation runs, sampled bytes under inflate fell from 190 MiB
to 18 MiB on privacy and from 180 MiB to 19 MiB on about. The direct
Hash yield path appeared in both production profiles. An isolated
100-entry Hash iteration on Apple M4 went from 8,000 bytes and 200
allocations per traversal to zero, and median time fell from 7.72 µs to
5.12 µs. The route measurements show a reduction in allocation pressure,
with little change in throughput in these runs. Logs and profiles are
under `/tmp/ducien-ibis-inflate-each`.

### HTTP overhead and Action View compilation

On an Apple M4, a no-op Rack application returned the same two-byte body
over HTTP/1.1 keep-alive. With one request in flight, three rounds of
2,000 requests after warm-up gave Ibis 49.7 µs p50 and 20,019 requests/s,
versus Puma on MRI 4.0.10+YJIT at 57.5 µs and 16,514 requests/s.

A timing overlay sampled 40 warmed requests per route on Ibis. Medians
are in microseconds. The Rails application time includes PostgreSQL.
The HTTP write measurement includes a flush for marked requests.

| Route | Queue handoff | Rack env | Rails app | PostgreSQL | Rack response unpack | HTTP write and flush |
|---|---:|---:|---:|---:|---:|---:|
| `/en/privacy` | 1.21 | 4.44 | 2523.85 | 211.77 | 45.58 | 12.83 |
| `/en/about` | 1.08 | 3.88 | 2412.65 | 165.92 | 45.90 | 13.58 |

Each route made two PostgreSQL calls. An Ibis-only Rails notification
probe measured approximately 1.32 ms of view time for privacy and
1.41 ms for about. This led to a targeted experiment on Action View.

Start from a generated Ibis project and use the recorder overlay to
capture the templates the routes actually render. Run the first command
from the ORuby checkout and the Go build from the generated project.

```sh
python3 bench/ducien/record_erb_overlay.py "$project" "$scratch"
cd "$project"
CGO_ENABLED=0 GOWORK=off go build -overlay "$scratch/record_erb.json" \
  -tags oruby_pure -o "$scratch/ibis-record" ./main
```

Launch the recording binary with the production environment and set
`IBIS_RECORD_ERB_EVALS` to an absolute path for a new JSONL file. Request
the routes, then pass the file to the same project generator by adding
`--ibis-evals="$scratch/templates.jsonl"` to `orubyc build --target=ibis`.
Build the resulting project with `CGO_ENABLED=0`. The `pure_callprof`
build tag reports registrations at runtime under `compiled ERB:`.

Five template definitions were recorded. A trace at the generated body
entry confirmed four template calls per route on the first and warmed
requests. Rails chooses a fresh
method name on every process boot. Ibis matches the complete recorded
source with just that name normalized, then defines the method under the
live name. Changed source and unsupported definitions use ordinary eval.
The regression test verifies source location, the live name, and Ruby
redefinition after installation. Regenerating with different recorded
method names produced 719 byte-identical Go files.

All three variants returned HTTP 200 and byte-identical HTML after masking
CSRF tokens. Medians across three warmed rounds follow.

| Route | MRI+YJIT p50 | Ibis p50 | Ibis with templates p50 | MRI+YJIT req/s | Ibis req/s | Ibis with templates req/s |
|---|---:|---:|---:|---:|---:|---:|
| `/en/privacy` | 0.890 ms | 2.573 ms | 2.593 ms | 1060 | 369 | 370 |
| `/en/about` | 0.970 ms | 2.578 ms | 2.670 ms | 978 | 368 | 358 |

In three paired fresh-process runs, the first render of the second route
after the common layout had warmed went from 6.89 ms median to 5.63 ms.
The first page of each process varied from 80 to 113 ms across both
variants. Compiling the templates skips their runtime source compilation
and showed no warm-throughput gain. Project generation took 6.23 s,
the Go build took 24.82 s, and the binary was 178.2 MiB.
Logs and diagnostic overlays are under
`/tmp/ducien-ibis-boundary`.

### Guarded calls through Rails request headers

A warmed privacy profile recorded 132 calls to
`ActionDispatch::Request#get_header`. The implementation is owned by
`Rack::Request::Env`. Its captured bytecode reads `@env`, indexes it with
the argument, and returns the result. The experiment generates that method
and six callers from the saved production capture.

Start from the staged app and the generation command in section 7.
Replace its snapshot method selectors with the following selectors.

```sh
'--ibis-snapshot-method=Rack::Request::Env#get_header'
'--ibis-snapshot-method=Rack::Request::Helpers#script_name'
'--ibis-snapshot-method=Rack::Request::Helpers#path_info'
'--ibis-snapshot-method=Rack::Request::Helpers#query_string'
'--ibis-snapshot-method=Rack::Request::Helpers#request_method'
'--ibis-snapshot-method=Rack::Request::Helpers#host_authority'
'--ibis-snapshot-method=ActionDispatch::Request#request_id'
```

The single cgo-free binary supports three process modes.

| Mode | `IBIS_SNAPSHOT_METHODS` | `IBIS_SNAPSHOT_DIRECT` |
|---|---|---|
| Ruby bytecode | unset | unset |
| Generated Go with Ruby dispatch | `1` | unset |
| Generated Go with guarded calls | `1` | `1` |

The generated callers read constants through the original Ruby lexical
scope. In direct mode the caller looks up the current method through a
class-serial cache, then enters its generated function without another
Ruby frame. The callee reads string-key Hash storage directly when
`Hash#[]` still resolves to the public builtin. Mixed keys, subclass
overrides, and misses with a default proc go through Ruby dispatch. The
original Proc remains in the method table. A method redefinition or
changed bytecode prevents reuse of the old fast path. The
`pure_callprof` report labels entered bodies as `snapshot:` and frameless
calls as `snapshot direct:`.

The per-request profile recorded the same calls on both pages. In
dispatch mode, the generated `get_header` body ran 146 times. Direct
mode bypassed its Ruby frame 35 times, with 111 calls entering the
framed generated body. The callers that executed were `script_name`
(21 times), `path_info` (10), `query_string` (3), and `request_method`
(1). Neither `host_authority` nor `request_id` appeared among the
generated entries on these requests. A live production probe redefined
`Rack::Request::Env#get_header` after warming the call site. A fresh
call saw the new definition and an existing Ruby `Method` continued to
call the original.

The changes preserved the generated package layout. Two generations
of the staged app yielding the same seven methods produced identical ORBs
and 710 byte-identical Go files outside the snapshot packages.

Final comparison on Apple M4 used the same cgo-free Ibis binary in all
three modes and one Puma thread under MRI 4.0.10+YJIT. The processes
used the same staged application and PostgreSQL database. After 150
warm-up requests per route and mode, three rounds used 1,000 sequential
HTTP/1.1 keep-alive requests per mode. All modes returned HTTP 200 and
byte-identical HTML once CSRF tokens were masked.

| Route | Mode | p50 | p95 | Requests/s |
|---|---|---:|---:|---:|
| `/en/privacy` | MRI+YJIT | 0.869 ms | 1.308 ms | 1,054 |
| | Ibis bytecode | 2.593 ms | 2.870 ms | 371 |
| | Ibis generated, Ruby dispatch | 2.606 ms | 2.998 ms | 367 |
| | Ibis generated, guarded direct | 2.596 ms | 3.271 ms | 360 |
| `/en/about` | MRI+YJIT | 0.957 ms | 1.465 ms | 977 |
| | Ibis bytecode | 2.610 ms | 2.901 ms | 366 |
| | Ibis generated, Ruby dispatch | 2.621 ms | 3.069 ms | 366 |
| | Ibis generated, guarded direct | 2.632 ms | 3.760 ms | 352 |

This header chain showed no request-level speedup. Project generation
took 8.19 s from the existing capture. The final cgo-free build took
29.00 s with a fresh Go cache and produced a 177.8 MiB binary. Logs and
diagnostic overlays are under `/tmp/ibis-rails-chain`.

## 9. Building Ibis with gem AOT

Use `--aot-scope=app` for the snapshot-method workflow in section 7. It
keeps gem methods as Ruby Procs so the snapshot installers can match
their live bytecode. `--aot-scope=all` additionally compiles gem files
and is useful for measuring file-based AOT.

Ibis's `all` scope leaves non-entrypoint files in the ORB when their
payload exceeds 256 KiB or their nested instruction sequences total
more than 24 KiB. For the rest, the compiler splits gem packages at
roughly 2 MiB of Go source before formatting and keeps directly linked
modules in the same package. Generation prints each file left in the
ORB by the size budget. Use `--aot-vm=ORB_PATH` to keep another file in
the VM.

Build the generated project with one package compile at a time and two
Go threads per process.

```sh
CGO_ENABLED=0 GOWORK=off GOMAXPROCS=2 GOMEMLIMIT=1GiB \
  go build -p 1 -tags oruby_pure -o ducien ./main
```

On the Apple M4 Mac mini, the interrupted Ducien export contained
231.2 MB of Go source, including a 32.4 MB Mail parser file. The size
budget kept 18 files in the ORB. The new export contained 172.0 MB of
Go source, and the largest Go package was 2.5 MB, down from 53.5 MB.
Generation took 28.9 seconds. The Go build took 261.4 seconds with no
swap-outs recorded and produced a 467 MiB binary. That binary stopped
during boot because Zeitwerk resolved a Rack path outside the ORB.

The app-only build with captured Rack `get_header` and `script_name`
methods took 70.3 seconds using the same Go cache and produced a 178 MiB
binary. With snapshot methods enabled, it returned HTTP 200 for
`/up`, `/en/privacy`, and `/en/about` against local PostgreSQL.
A test in the generated project verified that both installers matched
the live Rack bytecode and that the installed `script_name` returned
the value from the request's environment.

### Caller locations in gem AOT

Zeitwerk's `Loader.for_gem` uses `caller_locations(1, 1)` to find the
gem's root. With the loader and gem entrypoint compiled to Go, the
runtime skipped both and reported an unrelated Rack frame. The full
Ibis build now records compiled Ruby source frames and merges them
with VM frames in call order. A bundled regression fixture checks
the virtual paths and line numbers through a compiled method, a
bytecode bridge, and a compiled file entrypoint.

The compiler also relocates `__FILE__` literals to the ORB path,
matching the bytecode loader. This lets compiled files resolve
bundled assets such as OmniAuth's stylesheet relative to their
source file.

With both path changes, the full Ducien build started its Rack
server. The three smoke routes initially returned HTTP 500.
Instrumentation of the controller's rescue handler found a `LocalJumpError`
(`no block given (yield)`) before the attempt to render the error
page. The incremental build after relocating `__FILE__` took
108.7 seconds and no swap-outs were recorded.

The rebuilt app-only binary returned HTTP 200 in both snapshot
modes with matching HTML after masking CSRF tokens. On the Mac mini
with `GOMAXPROCS=2`, 150 warm-ups and three rounds of 500 sequential
requests per mode gave these median p50 measurements.

| Route | App-only AOT | With Rack snapshot methods |
|---|---:|---:|
| `/en/privacy` | 2.501 ms | 2.515 ms |
| `/en/about` | 2.513 ms | 2.523 ms |

### Compiled Proc arity

A breakpoint at the raise located the missing block in
`ActionText::Rendering.with_renderer`. Active Support chooses how
to invoke an around callback from its `Proc#arity`. For the compiled
Action Text callback, it got `-1` and supplied zero arguments. The
callback expects the controller and continuation as two positional
arguments and forwards the continuation as a block. An overlay giving
that callback arity 2 restored HTTP 200 on all three routes with the
same response bodies as app-only AOT after masking CSRF tokens.

Compiled Procs now retain their argument spec and use the same arity
rules as bytecode Procs. The regression fixture exercises a two-argument
callback forwarding its continuation and checks zero, optional and
rest argument arities. It reproduces the incorrect `-1` values before
the fix and passes in the interpreter and compiled modes afterward.

The rebuilt full gem AOT binary, without the overlay, returned HTTP
200 for `/up`, `/en/privacy`, and `/en/about`. The build took 383.5
seconds with no swap-outs recorded and produced a 594 MiB binary.
The app-only build on the same runtime took 76.0 seconds and produced
a 178 MiB binary.

With the same settings and request counts as above, all three
modes returned matching HTML after masking CSRF tokens. Each cell
reports median p50 / p95 in milliseconds across the three rounds.

| Route | App-only AOT | App-only with Rack snapshot methods | Full gem AOT |
|---|---:|---:|---:|
| `/en/privacy` | 2.664 / 3.322 | 2.656 / 3.071 | 2.573 / 3.453 |
| `/en/about` | 2.686 / 3.172 | 2.692 / 3.373 | 2.665 / 3.835 |

## 10. Current app-only AOT on Linux ARM64

The staged Ducien app ran in Docker on Apple M4 against the same local
PostgreSQL fixture in both runtimes. Ibis used two Go scheduler threads
and its app-only export with snapshot method installation disabled. MRI
4.0.10 ran with YJIT and one Puma thread. After 150 warm-up requests,
three alternating rounds of 500 sequential keep-alive requests per
runtime returned identical HTML after masking CSRF tokens.

| Route | MRI+YJIT p50 / p95 | App-only Ibis p50 / p95 |
|---|---:|---:|
| `/en/privacy` | 1.090 / 1.444 ms | 2.969 / 3.865 ms |
| `/en/about` | 1.214 / 1.587 ms | 2.982 / 3.655 ms |

Separate 15-second CPU profiles put 27% of samples directly in
`MrbState.vmExec` on both routes and 82–83% in the VM including its
callees. Frame setup and GC scanning also appeared. The allocation
profiles used 16 KiB sampling and subtracted pre-load from post-load
profiles over 1,200 warmed requests. Removing redundant copies in
`super` forwarding, splat concatenation, and parallel assignment reduced
estimated allocation from 1.045 to 1.004 MiB per privacy request and
from 1.157 to 1.116 MiB per about request. The first implementation
increased privacy p50 from 3.060 to 3.163 ms and p95 from 3.722 to
4.424 ms in a paired run. About p50 stayed at 3.02 ms, with p95 moving
from 3.409 to 3.488 ms.

The second run tested an inline array-to-array fast path and a separate
Go 1.27.4 PGO build of the baseline. The PGO input combined the two CPU
profiles above. Each runtime handled 150 warm-up requests and three
alternating rounds of 800 measured requests. The response lengths and
masked HTML digests matched in all modes.

| Route | MRI+YJIT | App-only Ibis | Inline array fast path | Go PGO |
|---|---:|---:|---:|---:|
| `/en/privacy` | 1.125 / 1.440 ms | 2.830 / 3.079 ms | 3.098 / 3.454 ms | 3.002 / 3.515 ms |
| `/en/about` | 1.258 / 1.665 ms | 2.830 / 3.157 ms | 3.080 / 3.417 ms | 2.998 / 3.476 ms |

The inline array change increased median latency 9–10% on both routes
and was reverted. The PGO cross-build took 94.5 seconds with `-p 1`,
`GOMAXPROCS=2`, and `GOMEMLIMIT=1GiB`. The Mac recorded zero swap-outs.
A repeat with both Ibis processes restarted and 300 warm-up requests
put privacy p50 at 3.012 ms baseline and 2.965 ms with PGO. About p50
went from 2.799 to 2.921 ms. About p95 increased from 3.198 to 3.530 ms.
PGO was not adopted. Both measured routes were used to train the profile.

Raw profiles, benchmark logs, and the array prototype diff are under
`/private/tmp/oruby-ibis-linux-profile`.

### Bytecode dispatch on warmed requests

A temporary Go overlay counted decoded instructions in five marked
requests per route after 150 warm-up requests. Each sequence stayed
within one interpreter frame and advanced through consecutive decoded
instruction indexes. Both routes returned the same masked HTML with
and without the overlay. The counters ran separately from CPU sampling
and timed benchmarks.

| Per request | `/en/privacy` | `/en/about` |
|---|---:|---:|
| Dispatched instructions | 105,856 | 102,275 |
| `MOVE` | 24,511 | 23,612 |
| `MOVE → MOVE` | 5,461 | 5,194 |
| `MOVE → SEND0` | 3,064 | 3,035 |
| `MOVE → SEND` | 2,883 | 2,808 |
| `MOVE → SSEND` | 2,201 | 2,113 |
| `MOVE → MOVE → MOVE` | 895 | 846 |

`MOVE` was 23% of all dispatches. Its register copy line accounted for
3.3% of total CPU samples on privacy and 3.0% on about in the separate
15-second profiles. Consecutive `MOVE`s were the most frequent pair.
The 5% pair count is an upper bound on dispatches saved by fusing pairs
because consecutive pairs can overlap.

The fusion prototype executes two adjacent register copies in order and
keeps both decoded instruction addresses. A jump to the second address
still executes just the second copy. The app-only Go cross-build used
one package at a time and two Go scheduler threads. It took 75.8 seconds
with zero recorded swap-outs.

Each timing run used separate baseline and fused processes, 300 warm-up
requests, and three alternating rounds of 1,500 keep-alive requests per
route and variant. Values are the medians of the round p50s and p95s.

| Run | Route | Baseline p50 / p95 | Fused p50 / p95 |
|---|---|---:|---:|
| Initial | `/en/privacy` | 2.819 / 3.223 ms | 2.761 / 3.035 ms |
| Initial | `/en/about` | 2.846 / 4.118 ms | 2.810 / 3.826 ms |
| Fresh processes, reversed order | `/en/privacy` | 2.864 / 4.181 ms | 2.780 / 3.231 ms |
| Fresh processes, reversed order | `/en/about` | 2.831 / 4.209 ms | 2.784 / 3.396 ms |

Both variants returned the same masked HTML. The fused path lowered p50
in every round on both routes, with median gains of 1.3–2.9% across both
runs. Tail latencies varied between rounds. The runtime now fuses the
pair while decoding bytecode. The stored bytecode is unchanged, and the
regression test verifies ordered copies with overlapping registers and
a branch into the second instruction.

The overlay, raw instruction counts, line-level CPU reports, and A/B logs
are under `/private/tmp/oruby-ibis-linux-profile/opcodes`.

### VM entry, temporary objects, and the MRI control

The same staged app ran under MRI 4.0.10 with and without YJIT and under
the app-only Ibis build with `MOVE`-pair fusion. The two MRI processes
used one Puma thread each. A temporary Rack entrypoint set Rails'
`config.yjit` before initialization and verified `RubyVM::YJIT.enabled?`
after boot. Rails' production defaults can enable YJIT even when it was
disabled at process start. The runs used 400 warm-up requests per mode
and route, then three alternating rounds of 1,500 requests. The masked
HTML digests matched on both routes.

| Route | MRI interpreted p50 / p95 | MRI+YJIT p50 / p95 | Ibis p50 / p95 |
|---|---:|---:|---:|
| `/en/privacy` | 1.814 / 2.185 ms | 1.075 / 1.475 ms | 2.725 / 3.065 ms |
| `/en/about` | 1.940 / 2.287 ms | 1.222 / 1.614 ms | 2.746 / 3.044 ms |

YJIT improves MRI median latency by 37–41%. Ibis still has 42–50% higher
median latency than interpreted MRI. The full gap includes both YJIT's
work and differences between the interpreted runtimes.

Pure already skips method lookup on a class-serial cache hit, runs
certain Go methods and generated attribute accessors without a Ruby
callee frame, and can skip `ENTER` for a strict bytecode method with
the expected required arguments. Literal keyword arguments for methods
with named keywords and without `**rest` stay in a reused frame buffer.
Frozen literals and guarded arithmetic, comparisons, and indexing also
bypass work in the interpreter. Typed AOT can keep proven local Strings,
Arrays and Hashes in Go storage and convert results at the Ruby boundary.
Ordinary interpreted Ruby literals still produce Ruby objects except in
specific fast paths such as frozen Strings.

A second temporary overlay measured five marked requests per route after
150 warm-up requests, with matching masked HTML against the regular Ibis
binary. It produced these per-request counts.

| Metric | `/en/privacy` | `/en/about` |
|---|---:|---:|
| Dispatched instructions after `MOVE` fusion | 101,117 | 97,770 |
| Inline cached bytecode call hits | 6,036 | 5,859 |
| Hits with a simple return, literal, or instance-variable getter | 199 | 192 |
| `MOVE` immediately feeding the receiver register of `SEND0` | 2,410 | 2,407 |
| `String#<<` / `concat` buffer growth capacity in bytes | 79,304 | 94,720 |
| Of that growth capacity, from `OutputBuffer#<<` / `safe_concat` | 71,808 | 87,232 |

The leaf count covers only the observed inline cached bytecode hits
eligible to skip `ENTER`, with no catch table. The String metric sums
each new backing capacity when it grows, rather than retained heap or
total allocation. The older heap profiles put `strConcat` at 7.2–7.8%
of all allocation bytes. The growth attribution identifies Action View
output buffering as the specific path to test next.

Start with reserving capacity for a fresh, private output buffer once
per render and measure the allocation and latency effect separately
from guarded append specialization. The existing AOT `String#<<` helper
already does the in-place Go append for guarded String operands. Larger
compiled render sequences would need to preserve the original Ruby
dispatch for escaping, conversions, overrides, and captured buffers.

`MOVE → SEND0` is a compact interpreter candidate. It can remove one
dispatch per eligible hit while retaining normal method lookup and the
copy on fallback. It accounts for at most 2.5% of dispatches on these
routes. The simple leaves account for about 3.3% of observed cached
bytecode hits. Use targeted block or call-chain profiles to decide which
larger sequences justify generated code.

The verified MRI control, instrumentation overlays, and raw counters are
under `/private/tmp/oruby-ibis-linux-profile/entry`.

### Output capacity and `MOVE → SEND0` trials

Pure String append already uses `append` on the String's owned Go byte
slice. The capacity prototype reserves backing storage for each fresh
Action View `OutputBuffer` after the normal String creation and encoding
step. Captures, escaping, and the append methods continue to run through
the existing Ruby paths. The other prototype copies the receiver and
dispatches `SEND0` in one interpreter iteration using the existing
send path, including its lookup and redefinition checks.

Both switches were tested in the same app-only Go executable. Its Linux
ARM64 cross-build took 76.6 seconds, using one package at a time and two
Go scheduler threads. The Mac recorded zero swap-outs. An initial
five-process sweep tested 0, 8 and 16 KiB reservations and the fusion.
The paired runs below used fresh processes, 250 warm-up requests, and
three alternating rounds of 1,200 keep-alive requests per route. The
masked HTML digests matched throughout.

| Trial | Route | Baseline p50 / p95 | Candidate p50 / p95 |
|---|---|---:|---:|
| 16 KiB reservation | `/en/privacy` | 2.816 / 3.195 ms | 2.813 / 3.150 ms |
| 16 KiB reservation | `/en/about` | 2.817 / 3.420 ms | 2.830 / 3.060 ms |
| `MOVE → SEND0` | `/en/privacy` | 2.849 / 3.244 ms | 2.814 / 3.067 ms |
| `MOVE → SEND0` | `/en/about` | 2.840 / 3.217 ms | 2.827 / 3.222 ms |
| `MOVE → SEND0`, fresh processes | `/en/privacy` | 2.835 / 3.098 ms | 2.821 / 3.150 ms |
| `MOVE → SEND0`, fresh processes | `/en/about` | 2.989 / 4.921 ms | 2.868 / 3.958 ms |

The repeat reversed the routes and the starting process order. The
fusion lowered p50 on both routes in both runs, and p95 was mixed. It is
enabled in the interpreter. The regression test covers cached calls,
method redefinition, exception propagation, and a jump directly into
the original send instruction.

Go heap allocation profiles used 1,200 warmed requests per route and
variant with 16 KiB sampling. The totals include the reservations
themselves and other request work.

| Reservation | `/en/privacy` MiB per request | `/en/about` MiB per request |
|---|---:|---:|
| None | 1.040 | 1.152 |
| 8 KiB per buffer | 1.045 | 1.135 |
| 16 KiB per buffer | 1.054 | 1.172 |

The 16 KiB case moved allocation from append into the initial reserve.
It reserved about 80 KiB per request across roughly five buffers and
raised total allocations by 1.4–1.8%. The paired latency test showed
less than 0.5% change in p50 on either route. The 8 KiB case cut about
allocations by 1.5% and raised privacy allocations by 0.5%.

A selective variant marked fresh `OutputBuffer` Strings but let them
grow normally until an append needed more space and brought the length
to at least 4 KiB. At that point it reserved 16 KiB once. Small buffers
kept the ordinary capacity, and appends that already needed 16 KiB or
more used Go's normal growth.

| Route | Baseline p50 / p95 | Selective p50 / p95 | Baseline MiB/request | Selective MiB/request |
|---|---:|---:|---:|---:|
| `/en/privacy` | 2.855 / 4.372 ms | 2.837 / 3.548 ms | 1.043 | 1.019 |
| `/en/about` | 2.851 / 3.233 ms | 2.848 / 3.179 ms | 1.157 | 1.137 |

Selective growth reduced total allocations by 2.3% on privacy and 1.7%
on about, with little change in median latency. It is available as an
opt-in benchmark overlay for the staged Ducien app. A normal Ibis build
uses the regular String growth path. The packaged overlay was rebuilt
with the fused interpreter and passed HTTP and masked HTML parity on
both routes with the capacity hint enabled and disabled.

Generate the overlay from the ORuby checkout, then build from the app-only
Ibis project and set `IBIS_OUTPUT_BUFFER_GROWTH=1` when starting it.

```sh
overlay=$(python3 bench/ducien/output_capacity_overlay.py "$scratch/output-capacity")
cd "$project"
CGO_ENABLED=0 GOWORK=off GOMAXPROCS=2 GOMEMLIMIT=1GiB \
  go build -p 1 -overlay "$overlay" -tags oruby_pure -o ducien ./main
```

The variants, allocation profiles, and timing logs are under
`/private/tmp/oruby-ibis-linux-profile/reserve`.

### Positional sends, branches, and indexed reads

An app-only Go overlay tested four additional interpreter shortcuts.
Each could be enabled separately when decoding an instruction sequence.

| Trial | Runtime path |
|---|---|
| `MOVE → SEND/SSEND` | Copy the receiver or a positional argument and use the existing send handler. |
| `MOVE → JMPNOT` | Copy the tested register and use the existing branch handler. |
| `GETIV → MOVE → GETIDX` | Read the instance variable, copy it to the receiver or index register, and use the guarded indexing path or normal Ruby send. |
| `SEND → JMPIF/JMPNOT` | Consume the conditional continuation after a cached Go send or an ordinary in-place bytecode return. The original branch remains available for slow calls and direct entries. |

The paired Linux ARM64 runs used a single executable with the existing
`MOVE → SEND0` optimization enabled in every process. Each pair started
fresh and used 250 warm-up requests and three alternating rounds of
1,200 sequential requests per route. The trials retained all original
instruction addresses and measured the same HTML after masking CSRF
tokens.

| Trial | `/en/privacy` baseline → trial p50 | `/en/about` baseline → trial p50 |
|---|---:|---:|
| Positional sends | 2.838 → 3.012 ms | 2.818 → 2.998 ms |
| Move and branch | 3.040 → 2.811 ms | 3.024 → 2.802 ms |
| Instance variable and index | 2.987 → 2.853 ms | 3.034 → 2.810 ms |
| Call result and branch | 2.807 → 2.825 ms | 2.816 → 2.823 ms |
| All four | 2.814 → 2.796 ms | 2.819 → 2.799 ms |

The first run overstated the gains from the move-branch and index
shortcuts. The repeats used the same two guest CPUs for both servers,
one separate guest CPU for the load driver, and swapped ports in the
individual comparisons. Two baseline processes running identical code
differed by 7.2% on privacy in the control run.

| Pinned trial | `/en/privacy` baseline → trial p50 | `/en/about` baseline → trial p50 |
|---|---:|---:|
| Identical baselines | 2.791 → 2.992 ms | 2.966 → 3.005 ms |
| Move and branch | 2.805 → 2.790 ms | 2.804 → 2.797 ms |
| Instance variable and index | 2.807 → 2.791 ms | 2.804 → 2.780 ms |
| Move and branch plus index | 2.803 → 2.823 ms | 2.806 → 2.805 ms |

The individual repeats showed gains below 1%. The two candidates
together showed flat about latency and slightly higher privacy latency.
The default interpreter retains its earlier shortcuts. The four new
ones remain in the experiment overlay. Focused checks exercise direct
and self sends, both branch outcomes, Ruby redefinition of `Array#[]`,
Go and bytecode return continuations, and `ensure` during a call.

The overlay generator, Go sources, test fixture and paired benchmark
logs are under `/private/tmp/oruby-ibis-linux-profile/more-fusions`.
Set `IBIS_TRIAL_FUSIONS` in a binary built with that overlay to a
comma-separated selection of `positional`, `move-branch`, `iv-index`,
and `send-branch`. An empty value selects the baseline. The overlay
cross-build took 75.6 seconds with one package at a time and two Go
threads. The Mac recorded zero swap-outs.

### What executes inside YJIT on these requests

MRI 4.0.10 ran the staged app with YJIT verified after Rails boot.
With stats enabled, each measurement covered 40 requests after 400
warm-ups, with matched masked HTML across MRI and Ibis. The counters
below describe work done by YJIT and its exits. They do not provide the
fraction of all MRI instructions that ran in YJIT, since this MRI build
did not expose an interpreter instruction counter.

| Counter per request | `/en/privacy` | `/en/about` |
|---|---:|---:|
| Ruby instructions executed in native code | 138,278 | 135,263 |
| Guard side exits | 10.6 | 8.5 |
| Returns from native code to interpreter callers | 1,578 | 1,546 |
| Sends counted by YJIT | 19,707 | 19,221 |
| C-method sends handled by specialized code | 4,757 of 8,729 | 4,518 of 8,376 |
| Ruby-method sends with inline bodies or leaf builtins | 654 of 8,084 | 654 of 7,986 |
| Allocated Ruby objects, YJIT off / on | 2,808 / 2,816 | 2,831 / 2,841 |

The C-method specialization counter means generated code bypassed
normal Ruby call-frame setup. Some specializations still call a C
helper. The similar MRI allocation counts with YJIT off and on put most
of the measured YJIT advantage elsewhere for these routes. The paired
latency control in this section measured about 0.72–0.74 ms saved.

Separate StackProf CPU runs used regular MRI processes without YJIT
stats, 2,000 warmed requests per mode and route, and a 100 µs requested
sampling interval. Active Record, Active Support, Action Pack and Action
View accounted for 2,628 → 964 flat samples on privacy and 3,591 → 910
on about when enabling YJIT. These are stack sample attributions, which
can move when code is inlined. The savings appear across Rails paths.
Both routes still sampled substantial native work in IO, PostgreSQL,
Nokogiri, and Marshal.

Ibis's operand loads, stores, guards and branches still run through
the VM switch for most Rails code. Even a cached frameless Go call
can build a Go argument window and use the callback path. Code compiled
with YJIT can keep locals and arguments in machine registers across a
sequence and share guards across it. It also makes core iterators such
as `Array#each` available as Ruby bytecode to compile. MRI 4.0.10 reports
no Ruby source for `Array#each` with YJIT disabled and
`<internal:array>:219` with YJIT enabled. For Ibis, staying in the same
interpreter loop across common block calls or compiling connected Rails
blocks would target more of this difference than another opcode pair.

The independent macOS send logs already show part of the extra work
removed by the current shortcut changes. On the marked privacy request,
the Ibis tally fell from 25,820 to 23,241 sends, `__oruby_case_equal`
from 703 to 3, and `Hash#__delete` from 229 to zero. The remaining
`Symbol#<=>` count stayed near 400. OmniAuth's default dispatch tests
the owner of inherited methods. The updated `Method#owner` resolves
included modules to their actual owners, and the same trace's Hashie
`custom_writer` count went from 46 to zero. The trace compares a batch
of changes and does not isolate latency effects.

The cached Hash shortcut initially performed two custom key lookups
before invoking a default proc on a miss. The guard now leaves mixed
keys and default procs on the ordinary method path. The regression test
compares the initial and warmed calls and requires one lookup and one
default proc call each time.

A Linux Ibis overlay counted current runtime activity for five marked
requests per route. Hook counters were kept out of the latency runs.

| Counter per request | `/en/privacy` | `/en/about` |
|---|---:|---:|
| Interpreter dispatches | 87,684 | 84,673 |
| Entries into `vmExec` | 1,991 | 1,969 |
| Cached bytecode calls in the existing loop | 5,334 | 5,164 |
| Of those, calls skipping `ENTER` | 4,765 | 4,620 |
| Cached frameless Go calls | 8,676 | 8,355 |
| Of those, calls handled by a direct builtin operation | 3,742 | 3,584 |

The remaining Ruby and Go work is broad. The `Symbol#<=>` probe is a
specific example of why source-level attribution matters. It counted
329 and 303 calls per request, including 156 on each route whose Go stack
passed through `Array#include?` invoking `==`. Symbols inherited
`Comparable#==`, which calls `<=>`. MRI defines `Symbol#==` and `#===`
by identity, independent of `<=>` and of each other. Pure now supplies
those definitions, with a regression test against MRI's behavior when
the methods are redefined.

The uninstrumented Linux A/B reused the generated app-only project and
PostgreSQL fixture. The baseline was the earlier `MOVE → SEND0` build
with the render capacity hint disabled. The updated binary included
the existing shortcut batch and the Hash guard, before the Symbol
equality fix. The run used three alternating rounds of 1,500 requests
after 300 warm-ups, with both servers on the same two guest CPUs.
Fresh processes swapped ports and route order for the repeat. Both
builds returned matching masked HTML.

| Run | Route | Baseline p50 / p95 | Updated p50 / p95 |
|---|---|---:|---:|
| Initial | `/en/privacy` | 3.071 / 3.671 ms | 2.806 / 3.950 ms |
| Initial | `/en/about` | 3.135 / 4.790 ms | 2.816 / 3.894 ms |
| Reversed | `/en/privacy` | 3.101 / 4.141 ms | 2.821 / 4.908 ms |
| Reversed | `/en/about` | 3.073 / 4.523 ms | 2.786 / 4.225 ms |

The shortcut batch lowered median latency by 8.6–10.2%. Privacy p95 was
higher in both runs and about p95 was lower. The existing benchmark
binary comparison measures the batch. It does not isolate one change,
and it does not measure the subsequent Symbol fix.

Raw MRI counters, CPU profiles, Ibis counters and benchmark logs are
under `/private/tmp/oruby-ibis-linux-profile/yjit-detail`. The independent
macOS send logs are in `tmp/yjit/ibis`.

### Keeping `Array#each` blocks in the interpreter loop

The iterator overlay counted calls entering `vmExec` and calls entering
it from Go through `CallProcKw`. Five marked requests followed 250
warm-ups on each route. The baseline was app-only Ibis with the Symbol
equality and Hash lookup fixes above. Both modes produced matching
masked HTML.

| Per request | `/en/privacy` | `/en/about` |
|---|---:|---:|
| Baseline entries into `vmExec` | 1,732 | 1,726 |
| Baseline entries through `CallProcKw` | 1,382 | 1,373 |
| Of those, the immediate caller named `each` | 477 | 470 |
| Entries avoided by the `Array#each` prototype | 382 | 372 |
| Remaining entries into `vmExec` | 1,350 | 1,354 |

The other `CallProcKw` entries included `Proc#call` (116 and 111),
`any?` (71 each), `delete_if` (60 each), `map` (41 and 55), and
`each_pair` (41 each), attributed to the immediate frame name.

The prototype uses the resolved builtin `Array#each` only for a plain
Array, a bytecode call with no arguments or keywords, and a bytecode
block with an environment. The ordinary path handles other calls,
including enumerator creation and Go or AOT callers. The iterator keeps
its receiver and index in its own frame and reads the current Array on
each step so mutations during a block remain visible. The block uses
normal VM frames and unwinding.

The paired timing runs used fresh app processes on the same two guest
CPUs. After 300 warm-up requests, each mode handled three alternating
rounds of 1,200 HTTP keep-alive requests per route. The repeat swapped
ports and route order.

| Initial prototype | Route | Baseline p50 / p95 | Iterator p50 / p95 |
|---|---|---:|---:|
| First run | `/en/privacy` | 2.443 / 2.743 ms | 2.473 / 2.711 ms |
| First run | `/en/about` | 2.477 / 2.972 ms | 2.487 / 2.680 ms |
| Reversed | `/en/privacy` | 2.460 / 2.758 ms | 2.480 / 2.704 ms |
| Reversed | `/en/about` | 2.464 / 2.658 ms | 2.480 / 3.163 ms |

The initial prototype uses a decoded iteration step followed by
`BLKCALL` and a jump. Median latency was flat to slightly higher despite
the 22% drop in VM entries. The tighter variant shares the `BLKCALL`
handler and resumes directly at the iteration step when the block
returns. Its internal iterator frame is omitted from source backtraces,
matching the original Go implementation.

| Tighter prototype | Route | Baseline p50 / p95 | Iterator p50 / p95 |
|---|---|---:|---:|
| First run | `/en/privacy` | 2.471 / 2.672 ms | 2.476 / 2.836 ms |
| First run | `/en/about` | 2.488 / 2.810 ms | 2.494 / 2.784 ms |
| Reversed | `/en/privacy` | 2.511 / 2.743 ms | 2.471 / 2.667 ms |
| Reversed | `/en/about` | 2.502 / 2.721 ms | 2.496 / 2.818 ms |

Median differences stayed below 2% and changed direction between
runs. Both variants moved roughly the same number of block calls into
the existing interpreter loop. The default VM uses the original
iterator. The tighter overlay passed the pure runtime suite and exercises
nested `break`, `next`, `redo`, `ensure`, nonlocal return, exceptions,
mutation, fallback, method redefinition, and caller locations.

The Go overlays, tests, counts, and logs are under
`/private/tmp/oruby-ibis-linux-profile/iterator`. Build the app-only
project with the desired `iterator-overlay.json`, and set
`IBIS_ARRAY_EACH_LOOP=1` to activate it. The two overlays cross-built in
77.7 and 74.3 seconds with one Go package at a time and two Go threads.

### Frameless Go calls, cached block sends, and compiled predicates

A request-scoped overlay profiled the app-only build with the staged
PostgreSQL fixture. Five marked requests per route followed 350 warm-up
requests. Separate CPU profiles each covered 4,500 warmed requests.
The counters record calls and eligibility. The CPU samples measure time
spent in the interpreter and its helpers.

| Baseline per request | `/en/privacy` | `/en/about` |
|---|---:|---:|
| Generic calls originating in Go | 1,659 | 1,660 |
| Eligible for the frameless Go path | 1,346 | 1,347 |
| Simple bytecode calls with a block operand | 601 | 597 |
| Literal keyword calls already eligible for unpacked keywords, with or without a block | 46 | 46 |

Among the eligible Go calls on each route were 293 calls to
`String#force_encoding` and 117 to `Hash#[]=` through `rt.Funcall`,
plus 156 Symbol comparisons through `Array#include?`. The flat CPU
profiles put `vmExec` at 24.4–24.6%, `cipush` at 2.1–2.5%, and
`FindMethod` at about 1%. These profiles include frames and lookups
from every caller.

The frameless prototype uses the existing Go argument convention and
copies positional arguments into a reusable context buffer. It preserves
the caller's slice, method names, and nested-call argument state.
Keywords, blocks, invalid arity, and frame-sensitive callbacks continue
through the existing call setup. The separate equality shortcut uses the
interned `==` symbol in `Array#include?`, `!=`, and `===`, and returns
identity directly when the live method is the builtin identity operation.

The cached block-send path uses the existing caller register window to
push a bytecode frame when the receiver class and its method serial
match. It accepts a Proc or nil block operand. Block coercion, refinements,
and visibility-dependent calls use the regular path. The keyword trial
caches the unpacking decision for literal keywords. The first overlay
used the block fast path 390 times on privacy and 395 on about.

The first compiled predicate recognized a zero-argument Ruby wrapper
around a builtin predicate. It ran five times per request on both
routes. The next version also recognized Rails' `String#blank?` normal
path, including the empty-string branch and the lexical regexp lookup.
It can run through `String#present?` into `blank?` from a warm call site.
The regexp shortcut requires the gem's original `Regexp#match?`, an
ASCII subject, and the RE2 engine with no deadline. A guard miss resumes
the original Ruby send. The original bytecode handles Unicode, encoding
errors, redefinitions, and cases where constant resolution can run Ruby.

With all four switches on, the tuned overlay used the predicate path
30 times per privacy request and 32 per about request. Each route used
the compiled String predicates only three times per request.
The Rails 8.1 defaults set a regexp timeout. The general timeout path and
the other regexp guard misses limit coverage of the compiled String
path on this workload.

The timing runs kept request counters off. They used Linux ARM64 on the
Mac mini, two guest CPUs for both servers, a separate load-driver CPU,
300 warm-up requests, and three alternating rounds per route. The
repeat used fresh servers and swapped ports and route order. The
original overlay used 1,000 requests per round and the tuned overlay
used 750. Response digests matched after masking the CSRF token.

| Trial | Privacy p50 change, initial / repeat | About p50 change, initial / repeat |
|---|---:|---:|
| Frameless Go calls | −0.9% / +6.4% | −0.9% / −2.6% |
| Cached block and keyword sends | −1.0% / +1.3% | −0.5% / −0.1% |
| Compiled predicates | +1.9% / +0.1% | −0.1% / +0.7% |
| Interned equality and builtin identity | −0.6% / −1.4% | +0.4% / −0.9% |
| All four (tuned overlay) | +0.9% / −0.8% | +0.5% / −1.3% |

All four together produced privacy p50s of 2.512 → 2.534 ms and
2.534 → 2.513 ms. About moved from 2.537 → 2.550 ms and
2.577 → 2.543 ms. Tail latencies varied between runs. The first
combined overlay improved privacy p50 by 1.4–1.5% and changed about by
−0.1% and +0.5%. The gains did not carry across both versions and routes.
These trials remain as opt-in overlays.

The overlays, focused regression tests, profile data, and runners are
under `/private/tmp/oruby-ibis-linux-profile/call-paths`. The first
and tuned cgo-free cross-builds took 98.6 and 75.4 seconds using
`-p 1`, `GOMAXPROCS=2`, and `GOMEMLIMIT=1GiB`. The host swap-out
counter held steady during both builds. The production app was untouched.

#### Boolean regexp matches with a deadline

The CPU profiles showed the timed RE2 path collecting capture offsets
for `Regexp#match?`. The retained Go change asks RE2 for a boolean and
keeps the deadline checks and deadline-aware reader. The APIs that
return match offsets still use the existing capture path. The focused
regression covers a nonzero position after a multibyte prefix, capture
offsets, and an expired deadline.

| Timed RE2 boolean match | Median ns/op before → after | B/op before → after |
|---|---:|---:|
| Whitespace string | 157.6 → 141.4 | 80 → 64 |
| Nonblank string | 108.1 → 103.4 | 64 → 64 |
| Pattern with three capture groups | 402.9 → 285.4 | 128 → 64 |

These were four 600 ms samples per case on the Mac. Both successful
cases went from two allocations to one.

The staged comparison used the tuned app-only binary with all of its
experimental switches off in both processes. The only production code
difference was the RE2 boolean change. It compared 1,000 requests per
round over three rounds after 300 warm-up requests. Both routes returned
matching masked HTML.

| Route | Initial p50, baseline → updated | Reversed p50, baseline → updated |
|---|---:|---:|
| `/en/privacy` | 2.503 → 2.474 ms | 2.514 → 2.516 ms |
| `/en/about` | 2.555 → 2.492 ms | 2.512 → 2.508 ms |

The improvement on the initial requests did not repeat. The updated
Linux build reused its build cache and linked in 4.2 seconds. The host
swap-out counter held steady. Logs are in the `regexp-deadline`
subdirectory of the experiment.

### Caller-attributed generic-call profile and guarded equality

The generic-call trials above profiled sends by receiver and method. A new
overlay attributes every call that reaches pure's generic dispatch
(`callFoundMethodKw`) by the issuing Go function, the resolved target, and the
argument shape, and counts how many were eligible for the frameless Go path at
record time. The generator is `bench/ducien/caller_profile_overlay.py`; build
with `-tags 'oruby_pure pure_callprof'` and the printed `-overlay` argument,
warm the route, then send `X-Ibis-Profile: 1` on one request. The
instrumentation costs a `runtime.Callers` walk per generic call, so it is not
a latency benchmark.

A warmed `/en/privacy` request recorded 1,755 generic calls originating in Go,
of which 1,448 (82%) were eligible for the frameless Go path, and every top
row was 100% eligible. The largest concentrations were not marshal or Rails
code but pure's own comparison helpers: `Array#include?` resolving `==` to
`Symbol#==` (156 calls), the Marshal reader calling `String#force_encoding`
and `Hash#[]=` (285 across three callers), `!=` and `===` (`objNotEqual`,
`objCaseEq`) resolving to `String#==`, `Symbol#==` and `Integer#==` (about
160), and `respond_to_missing?` probes (75). Together the `==`-shaped calls
were about 400 per request.

The landed change gives those callers a guarded inline comparison instead of a
generic call. `pure.funcall.go` gains `eqValue` and the exported
`TryCallGoDirect` (the same guarded frameless call a cached bytecode send
makes in `invokeGo`). `eqValue` looks `==` up once and, when it still resolves
to the builtin identity (`methodObjEqual`), `String#==` (`methodStrEq`) or
`Integer`/`Float#==` (new `methodNumEqual`), compares in Go; anything else
dispatches through the ordinary path. `!=`, `===`, `Array#include?`, `#==`,
`#count`, `#delete` and `#index`/`#rindex` use it. The Marshal reader calls
`force_encoding` through `TryCallGoDirect` with the encoding name cached per
load and writes Hash entries through the runtime primitive, as MRI's
`rb_hash_aset` does (a redefined `Hash#[]=` no longer runs during load,
matching MRI). Redefinitions replace the method, miss the guard and dispatch
ordinarily; Go-method frames never appear in Ruby backtraces
(`walkSourceFrames` skips `proc == nil`), so the frameless call does not
change them.

The rebuilt profile recorded 903 generic calls per request (from 1,755), with
600 frameless-eligible (from 1,448); the comparison and Marshal rows
disappeared from the report. Focused regression tests cover parity for the
builtin shapes (including `1 == 1.0`, BigInt equality, `nil == false`),
redefinitions seen by every guarded caller on the next call, subclass
overrides, exception propagation, `Method#call`, and the Marshal guard switch;
`gem/marshal` gained a Go-driven test asserting the reader no longer dispatches
`Hash#[]=` and still honors a redefined `force_encoding`. The pure, marshal
(both backends) and compiler suites pass, and `go vet` is clean for the
changed packages.

A same-process-pair macOS comparison (this host, two clean cgo-free binaries
built from the same generated project, the pre-change runtime reconstructed
through a build overlay) measured `/en/privacy` medians of 2,250/2,246 µs for
the guarded build against 2,287/2,270 µs for the baseline across two paired
runs after 100 warm-up requests and 3 × 300 samples, with the guarded build
ahead in every round and byte-identical masked HTML. The margins are near this
host's run-to-run noise; the Linux ARM64 rig remains the reference for
adopting the numbers. Raw A/B binaries, the baseline overlay, and the profile
reports are under `/tmp/ibis-eq-ab` and `/tmp/ibis-caller-profile`.

### Coverage of warmed Ruby basic blocks

The probe recorded decoded instruction counts and the immediate
caller of each Ruby body on the stack. It grouped instructions into
basic blocks using the decoded jump and catch targets. Five marked
requests per route followed 350 warm-up requests. A body label used its
owner, method name, source location and bytecode shape. About 25 labels
per request could combine distinct bodies with matching metadata. Go
send counts cover the generic send path and cached Go sites.

| Coverage estimate | `/en/privacy` | `/en/about` |
|---|---:|---:|
| Dispatches per request | 85,482 | 82,641 |
| Distinct body labels across five requests | 2,254 | 2,212 |
| Basic blocks executed across five requests | 6,437 | 6,306 |
| Hottest single body | 2.3% | 1.9% |
| Hottest 16 bodies, even if disconnected | 17.0% | 15.3% |
| Hottest 32 bodies, even if disconnected | 24.3% | 22.3% |
| Best connected candidate found with 16 bodies | 6.1% | 5.4% |
| Best connected candidate found with 32 bodies | 8.5% | 7.7% |

The connected search used the 100 hottest shared root candidates and a
budget of up to 8 KiB of raw Ruby bytecode. It scored the root's own
dispatches and dispatches reached through recorded direct edges among
the chosen Ruby bodies. The search was greedy. Ruby callbacks reached
through a Go frame were separate edges, and the reported shares are
estimates of candidate coverage. The best 32-body candidate began in the
public-page layout and used 5.1 KiB of raw bytecode before Go generation.
Counting all calls into those same 32 bodies raised coverage to 11.5%
and 10.1%. This candidate was below the 20% trial target, so the study
continued with heap profiles.

I18n's methods and blocks accounted for 12.6% of dispatches on privacy
and 9.9% on about. The busiest privacy body was `I18n::Base#config`.
Its most frequent probed sends were `respond_to?`, `Fiber.current`,
and `!`. Other hot blocks included
`Concurrent::Collection::NonConcurrentMapBackend#[]`,
`Rack::Request::Env#get_header`, and the regexp arm of
`String#blank?`. Both routes returned matching masked HTML.

#### Marshal cache-load allocations

Separate differential Go heap profiles each covered 1,200 unmarked warm
requests at a 16 KiB sampling rate. New Hash wrappers, Array wrappers,
and growing string buffers led the flat profiles. The initial Ruby-frame
counters attributed 507 String wrapper constructions per request on
both routes to `ActiveSupport::Cache::SerializerWithFallback#marshal_load`.
After the separate encoding and Hash dispatch changes described above,
the same counter recorded 240 constructors per route. The counts include
work inside Go callbacks called from that Ruby frame.

Marshal now reuses eight bytes per reader for the header, object tags,
and variable-width integers. The pure backend also lets a loaded String
take ownership of the buffer the reader filled for it. This removes the
second copy and preserves independent mutable values. The cgo backend
still copies string bytes into mruby. The regression covers independent
decoded strings and alternating positive and negative integer widths.

| Route | Estimated bytes/request change | Estimated allocation count/request | Initial p50 | Reversed p50 |
|---|---:|---:|---:|---:|
| `/en/privacy` | +0.4% | 12,556 → 12,480 | 2.435 → 2.407 ms | 2.446 → 2.423 ms |
| `/en/about` | −0.3% | 12,501 → 12,415 | 2.447 → 2.418 ms | 2.483 → 2.440 ms |

Timing used three alternating rounds of 1,000 requests per process and
route after 300 warm-up requests. Both versions included the existing
Marshal encoding and Hash dispatch changes. Both servers ran on the
same two Linux guest CPUs and the load driver used a separate CPU.
Fresh processes swapped ports and route order in the repeat. Median
latency fell by 0.9–1.7% across the comparisons. Tail latency varied.
The sampled allocation count fell by about 76 and 86 objects per request
while the change in allocated bytes stayed within 0.5%. Both routes
matched the reference HTML after masking the CSRF token.

The probe, analysis script, heap profiles and timing logs are under
`/private/tmp/oruby-ibis-linux-profile/hot-blocks`. The cgo-free profiling
build took 68.2 seconds with one package at a time and two Go threads.
The isolated baseline build and cached reader rebuild took 66.3 and
3.4 seconds. The Mac's swap-out counter held steady. The isolated
results and overlays are in the `isolated` subdirectory.

In the focused benchmark, the pure runtime loaded a 512-entry string
Hash. Both versions used the existing Marshal encoding and Hash
dispatch changes. Across five 600 ms samples, the median load time
fell from 269 to 232 µs (14%), allocated bytes from 312,066 to
280,464 (10%), and allocations from 13,868 to 5,673 (59%). This
benchmark isolates decoding and is more allocation-heavy than a
complete Rails request.

### Initial Hash entry capacity

The allocation profile attributed about 6% of sampled privacy bytes to
`RHash.push`. To test the default capacity, a probe followed hashes
whose first observed insertion started with no entry slice. Five warm
requests per route recorded each hash's peak occupied slice length.

| Warm route | Hashes tracked per request | Peak of one or two entries | Modeled entry bytes per request, initial capacity 4 → 2 | Modeled growth allocations per request, 4 → 2 |
|---|---:|---:|---:|---:|
| `/en/privacy` | 188 | 131 | 39,424 → 34,688 | 233 → 290 |
| `/en/about` | 181 | 124 | 38,528 → 34,240 | 226 → 283 |

The model sums the entry slice capacities allocated along the existing
doubling sequence, using 32 bytes per entry on ARM64. A one-entry start
modeled 34,688 and 34,592 bytes per route with 384 and 379 growth
allocations. The two-entry trial had the lowest combined predicted byte
cost and fewer reallocations than the one-entry option.

The profile also resolved part of the growth back to individual
operations. `Hash#merge` and `Hash#merge!` together accounted for about
19.6 MiB of the 71.3 MiB attributed to `RHash.push` across 1,200 privacy
requests after the Marshal change. `Hash#merge` duplicates its receiver
with capacity for the existing entries, so additions to that copy can
grow the slice immediately. This identifies a more specific site where
the caller has information about likely additions.

The two-entry trial used the same instrumented Linux ARM64 binary for
both settings. Marked requests were used for heap sampling only. Timings
used 300 warm-ups and three alternating rounds of 850 requests, with
fresh processes and swapped ports in the repeat. Both settings returned
matching masked HTML.

| Route | Initial p50, four → two | Reversed p50, four → two | Sampled allocated bytes change |
|---|---:|---:|---:|
| `/en/privacy` | 2.440 → 2.439 ms | 2.432 → 2.464 ms | −0.5% |
| `/en/about` | 2.452 → 2.467 ms | 2.441 → 2.471 ms | −0.5% |

The smaller first slice reduced sampled bytes by about 0.5% but increased
median latency in three of four comparisons. The experiment remains an
overlay, with four entries as the runtime default. The build took 68.0
seconds with one package at a time and two Go threads. The Mac recorded
no additional swap-outs. The probe, model, heap profiles and timing logs
are under `/private/tmp/oruby-ibis-linux-profile/hash-growth`.

### Reserving space for Hash merge

An overlay tested two versions of `Hash#merge` with one Hash argument and no conflict
block. Both limited the argument to eight occupied slots and required
homogeneous Symbol, Integer, or String keys. They checked incoming keys
against the receiver to count additions. The first version gave the
duplicate enough capacity for the additions before calling the existing
merge loop. The second version used the recorded matches to build the
result in one slice and build its lookup index once. Other call shapes
used the ordinary path.

The focused tests exercised insertion order, default procs, String keys,
deleted slots, merging across the index threshold, conflict blocks,
coercion, and mixed keys. In the four-entry Integer microbenchmark, the
disjoint case saved one allocation. The overlapping case kept the same
allocation count.

| Four entries on each side | Baseline | Reserve | Build result directly |
|---|---:|---:|---:|
| Disjoint, median ns/op | 143.9 | 130.5 | 114.9 |
| Disjoint, bytes/op | 496 | 368 | 368 |
| Overlapping, median ns/op | 98.5 | 107.4 | 95.1 |
| Overlapping, bytes/op | 240 | 240 | 240 |

| Warm route | Merge calls per request | Eligible | Eligible calls that added keys |
|---|---:|---:|---:|
| `/en/privacy` | 63 | 61 | 43 |
| `/en/about` | 60 | 57 | 39 |

Five marked requests per route produced the same counts. Separate heap
profiles sampled 1,200 warm requests per mode and route. Building the
result directly dropped sampled bytes attributed to `RHash.push` by
14.6% on privacy and 15.6% on about. Sampled allocated bytes per request
across the whole process fell 0.7% and 0.6%, respectively. Both
experiment modes matched the current baseline HTML after masking CSRF
tokens.

| Variant | Privacy p50, initial / repeat | About p50, initial / repeat |
|---|---:|---:|
| Reserve | 2.421 → 2.413 / 2.437 → 2.458 ms | 2.479 → 2.459 / 2.420 → 2.466 ms |
| Build result directly | 2.421 → 2.445 / 2.622 → 2.502 ms | 2.489 → 2.508 / 2.516 → 2.560 ms |

Each pair used the same Linux ARM64 binary, 300 warm-up requests and
three alternating rounds of 850 requests. Fresh processes swapped ports
and route order for the repeat. The privacy direction reversed for both
trials and the direct build raised about p50 in both runs. The variants
remain opt-in experiments. The bounded build took 68.2 seconds and the
Mac's swap-out counter held steady. The test fixture, source overlay and
logs are under `/private/tmp/oruby-ibis-linux-profile/hash-merge`.

### Guarded internal calls and an I18n branch

The internal call trial checks the resolved methods before returning the
builtin result for the default `respond_to_missing?`, Symbol conversion
during interpolation, and zero-argument String calls through
`MrbState.Call`. The counted String method on both routes was
`bytesize`. Ruby overrides still use the normal invocation path.

The connected trial recognized the live bytecode for a one-argument
method returning `@ivar == argument`. At a warm send site it can read the
instance variable and compare it in Go, then consume the caller's
builtin `!` and matching conditional branch. Rails hits this shape in
`I18n::Base#config` through `I18n::Config#owned_by?`. The trial uses the
receiver class and method serial guard, accepts only a fixed bytecode
shape with no capture or exception handler, and checks the live equality
and negation operations. The original execution path handles guard
misses. The trial still writes the result to the caller's register.

| Eligible operations per warm request | `/en/privacy` | `/en/about` |
|---|---:|---:|
| Default `respond_to_missing?` probes | 85 | 93 |
| Builtin Symbol conversions | 29 | 29 |
| `MrbState.Call` to builtin String methods | 31 | 31 |
| Compiled comparison and caller branch | 91 | 71 |

Five marked requests per route produced the same counts. All four
switch combinations matched the current baseline HTML after masking
CSRF tokens. The two cgo-free builds took 68.2 and 68.5 seconds with
one Go package at a time and two Go threads.

| Trial | Privacy p50, initial / repeat | About p50, initial / repeat |
|---|---:|---:|
| Internal calls | 2.476 → 2.450 / 2.464 → 2.454 ms | 2.514 → 2.553 / 2.472 → 2.471 ms |
| Connected comparison and branch | 2.481 → 2.468 / 2.480 → 2.496 ms | 2.501 → 2.504 / 2.506 → 2.519 ms |
| Both | 2.490 → 2.491 / 2.515 → 2.522 ms | 2.496 → 2.528 / 2.552 → 2.515 ms |

The paired runs used one Linux ARM64 binary, 300 warm-ups and three
alternating rounds of 800 requests. Fresh processes swapped ports and
route order in the repeat. The internal call shortcuts improved the
privacy median by 0.4–1.1% and were mixed on about. The connected trial
had no repeatable request-level gain and remains an overlay. The
builds recorded no additional host swap-outs.

Review also corrected two behaviors in the working tree. Errors from
Go-backed equality methods now propagate through the shortcut. Marshal
limits cached encoding-name values to the builtin `force_encoding`
implementation and gives overrides a fresh argument. The timing
binary included the equality correction and predates the Marshal
argument fix. The focused Marshal regression exercises an override
that mutates its argument. Overlay sources and logs are under
`/private/tmp/oruby-ibis-linux-profile/internal-call`.

Five 250 ms microbenchmark samples per case put builtin
`respond_to_missing?` probing at 82 → 54 ns, warmed Symbol conversion at
38 → 14 ns, and `MrbState.Call` to `String#bytesize` at 49 → 24 ns.
The targeted call shortcuts remain in the working tree.

## 11. Memory, uncached throughput and Time (2026-12-07)

Measured with `compare_auth.py` (4 workers, 8 client threads, 5 s per
route) on `ducien-phaseU` and on Puma `-w 4 -t 1:1` with YJIT (Ruby
4.0.10). The copy that adds the `BENCH_GOGC` / `BENCH_GOMEMLIMIT`
overrides, the process-group RSS and a heap dump from `:6060` is
`/private/tmp/claude-501/s/810893007896/scratchpad/heap/compare_auth_heap.py`.

**The YJIT RSS baseline was the Puma master alone.** `compare_auth.py`
reads `ps -o rss= -p <pid>`. For Puma that is the master (58 MB), not
its four forked workers. Summed over the process group, YJIT is
**1,012,976 KB** (5 processes; the sum counts copy-on-write pages
more than once). ORuby, one process plus the eval compiler, was
1,105,600 KB at `GOGC=100`. The old 254 MB target does not exist.

**RSS is set by GC pacing; the live heap is 430 MB.** At `GOGC=100` the
live heap at the last GC was 430 MB (pprof `inuse_space`), HeapAlloc
777 MB, NextGC 913 MB, HeapSys 1.05 GB. Settings compared:

| Setting | RSS, cached routes | req/s cached | req/s uncached (vs `GOGC=100`) |
|---|---|---|---|
| `GOGC=100` | 1,105,600 KB | 18.3k–19.1k | 179–429 |
| `GOGC=50` | 815,232 KB | 18.3k–19.4k | −3% to −14% |
| `GOGC=30` | 704,192 KB | 17.3k–19.1k | −8% to −20% |
| `GOGC=50 GOMEMLIMIT=700MiB` | 700,976 KB | 18.2k–18.9k | −30% to −45% |
| `GOGC=100 GOMEMLIMIT=600MiB` | 645,424 KB | 15.5k–16.3k | not run |

"Cached" means `IBIS_AUTH_FASTPATH=1`: the AuthHTMLCache serves the
page, so Ruby barely runs and GC costs nothing there. "Uncached" means
`IBIS_AUTH_FASTPATH` unset. A memory limit near the live heap (about
540 MB while rendering) makes the GC run all the time. `GOGC=50` is the
setting to use: HeapSys 816 MB instead of 1.10 GB, and 3% slower on most
uncached routes.

**Uncached, Ruby renders slower than YJIT.** Without the auth cache,
ORuby served 180 / 183 / 179 / 429 / 187 req/s (`/u/`, `/benchorg/`,
`/benchorg/bench1`, `/u/notifications`, `/u/devices`). YJIT served
306 / 451 / 429 / 1016 / 565. The 18–19k req/s figures are HTML-cache
hits.

Top `inuse_space` retainers (430 MB, 4 workers): `registerObj` 27.7 MB,
`allocProc` 27.5, `DefineMethodRaw` 27.3, `newProcEnv` 25.0,
`aryExpand` 21.6, `allocStr` 21.0, `AotInitPkg` 19.8 (28.8 cum),
`newObject` 19.5, `shape.slot` 18.7, `reader.irepRecord` 18.6,
`allocClass` 17.5, `allocAry` 16.0, `allocHash` 10.0,
`noteConstLocation` 9.0, `Irep.decoded` 8.5 (17.6 cum). 52% of the
retained bytes are reached through `CallProcUnder`: the Ruby heap that
each worker builds while booting Rails.

**Time on pure (fixed in `gem/time`).** Pure does not load
`core_ext/26_time.rb`, so `Time.utc` / `Time.new` ran Go's `timeCreate`
alone. It turned Rational seconds into 0, stored a Float second's
fraction as microseconds in the nanosecond field, ignored `Time.new`'s
utc_offset argument and `in:`, and read `Time.new("yyyy-mm-dd hh:mm:ss")`
as year 0. The pg text decoders build timestamps as
`Time.new(y, m, d, h, mi, sec + Rational(frac), tz)`. Every rendered
timestamp therefore lost its seconds and shifted to local time:
`14:07:51.191Z` came out as `13:07:00.000Z`. After the fix
(`gem/time/civil.go`, `timeInit`, `Time#inspect` with the fraction,
`TestTimeCivilPure`) the `/u/`, `/benchorg/`, `/benchorg/bench1` and
`/u/notifications` bodies are byte-identical to YJIT's with CSRF tokens
masked. `/u/devices` differs only by the session rows that each
benchmark login adds. In cgo mode `26_time.rb` redefines these methods,
so standalone oruby is unchanged.

**`/u/projects/1` is an app bug.** YJIT fails the same way:
`No route matches {action: "admin", controller: "projects", id: "1"},
missing required keys: [:nickname, :shortcode]` from
`projects/show.html.erb:5`. The `shortcode:` edit in
`ducien/app/views/projects/show.html.erb` is uncommitted. The phaseU
bundle predates it. Regenerating needs the phaseU `orubyc build` flags
and a new `main_u.go` overlay, because the overlay replaces `main.go`
entirely.
