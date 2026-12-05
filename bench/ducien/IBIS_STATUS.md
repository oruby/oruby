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

Ducien's production cgo boot reaches a dependency packaging issue. Bundler
rejects missing ORuby-native extension builds in the filesystem run. In the
cgo executable that embeds the bundle, Zeitwerk resolves a relative gem source
path against the project directory. Providing that directory for diagnosis
exposes conflicting loads of Action Cable through the filesystem and the ORB.
The performance baseline continues to use the existing production Ibis build.

## 5. Fast Iteration Workflow

- **Database:** Use the local running PostgreSQL server directly (no separate disposable postgres needed). `ducien_production`, `ducien_production_cache`, `ducien_production_queue`, and `ducien_production_cable` already exist with schemas loaded.
- **Reusable dev workdir:** `/tmp/ducien-ibis-dev` has `app/`, `orubyc`, and `project/` (whose `go.mod` `replace`s `github.com/oruby/oruby` with `/Users/dmajkic/code/oruby`), so runtime/gem Go changes only need:
  ```sh
  cd /tmp/ducien-ibis-dev/project && CGO_ENABLED=0 GOWORK=off go build -p 2 -tags oruby_pure -o /tmp/ducien-ibis-dev/app/ducien-production ./main
  ```
- **Run Ibis:** From `/tmp/ducien-ibis-dev/app` with `RAILS_ENV=production RAILS_WITHOUT_SSL=1 RAILS_LOG_LEVEL=warn RAILS_MAX_THREADS=1 SECRET_KEY_BASE_DUMMY=1 AWS_EC2_METADATA_DISABLED=true AWS_REGION=us-east-1 B2_REGION=us-east-1 B2_ENDPOINT=127.0.0.1:9 B2_ACCESS_KEY_ID=local-benchmark B2_SECRET_ACCESS_KEY=local-benchmark B2_BUCKET=bench-only PORT=45482 ORUBY_EVAL_COMPILER=/tmp/ducien-ibis-dev/orubyc`.
- **Compare** using `bench/ducien/puma.rb` (port `45481`, `RUBY_YJIT_ENABLE=1`) and `python3 bench/ducien/bench.py 45481 45482`. Add `--path /en/privacy --host ducien.com --mask-csrf --warmup 30 --samples 200` for the ERB page.

## Structural Hash comparison in the pure runtime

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

## Coverage of warmed Ruby basic blocks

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

### Marshal cache-load allocations

Separate differential Go heap profiles each covered 1,200 unmarked warm
requests at a 16 KiB sampling rate. New Hash wrappers, Array wrappers,
and growing string buffers led the flat profiles. The initial Ruby-frame
counters attributed 507 String wrapper constructions per request on
both routes to `ActiveSupport::Cache::SerializerWithFallback#marshal_load`.
After the separate encoding and Hash dispatch changes in the benchmark workspace,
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
