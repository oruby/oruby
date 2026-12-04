# Ibis + Ducien Status & Handoff

## 1. Current State on `ibis` Branch

This commit saves the pure runtime and compiler compatibility fixes discovered while compiling and booting `../ducien` in production mode (`--target=ibis`), along with the Ducien build/benchmark harness scripts in `bench/ducien/`.

### Key Fixes Included
- **Concurrency:** Pure Ruby thread scheduler on goroutines (`pure/thread.go`, `pure/concurrency.go`) and `Fiber` handoff (`pure/fiber.go`).
- **Core / Stdlib compatibility:**
  - Lexical refinements (`pure/refinement.go`) and `vmtier.go` updates.
  - `Open3` (`gem/stdlib/open3.go`, `gem/stdlib/ruby/open3.rb`, `gem/process/process_pure.go`).
  - `Data.define` (`pure/data.go`).
  - `Struct#initialize` `super` support (`pure/struct.go`).
  - `String#dump`, `%p` formatting, and binary `String#length` (`pure/string.go`, `pure/string_methods.go`, `pure/aot_core.go`).
  - `Rational` value-based hash keys (`pure/rational.go`, `pure/hash.go`, `pure/hash_methods.go`).
  - `Range#step` (`pure/enumerator.go`).
  - `goext/pg` adapter compatibility fixes (`goext/pg/pg.go`).
- **Compiler:** mruby 16-bit jump-offset compatibility lowering (`scripts/mruby_vm_compat.rb`, `compiler/codegen.go`, `compiler/compiler.go`) to handle `aws-sdk-s3` endpoint provider's oversized branches.

### Latest Ducien Production Build Metrics
- **Generate (`orubyc build --target=ibis`):** ~7.1 s
  - 712 Go files, 121 MB generated project (`g000..g016`), 105 MB embedded `aot_bundle.orb`, 11 `goext` extensions (`bcrypt`, `bcrypt_pbkdf`, `ed25519`, `erb`, `msgpack`, `nio4r`, `nokogiri`, `pg`, `puma`, `ruby-vips`, `websocket-driver`).
- **Go build (`CGO_ENABLED=0 go build -tags oruby_pure`):** ~25.5 s -> 197 MB binary.
- **MRI 4.0.10 + YJIT production `/up` baseline:** 3,253 req/s, p50 275 µs, p95 445 µs (test env: 4,420 req/s, p50 218 µs).

---

## 2. Current Status: Production Boot + `/up` 200 Working

The following fixes unblocked full production boot and `GET /up` HTTP 200:
- `gem/time/rtime.go`, `pure/class.go`: Preserved `Time` subclasses in `Time.at`, `now`, `utc`, `local`, `getutc`, `getlocal` (fixes `TZInfo::TimeWithOffset`).
- `gem/stdlib/fileutils.go`: Ported `FileUtils` Go helpers (`__mkdir_p`, `__rm_r`, `__cp`, `__mv`, etc.) to `rt` for `pure`.
- `pure/orb.go`, `orb.go`, `gem/io/file/*`, `gem/stdlib/fileutils.go`: Added `OrbExternalPath` + `SetOrbAppRoot` so `/@orb/<n>/{tmp,log,public,storage}` map to the real app directory outside the read-only bundle (`embed_public: false`).
- `gem/regexp/matchdata.go`, `gem/regexp/regexp.go`: Registered `MatchData` methods (`size`, `length`, `to_s`, `names`, `named_captures`, `inspect`, `==`, `eql?`) explicitly for `pure`.
- `pure/class.go`: Fixed `PrependModule`/`includeModuleAt` so modules that `prepend` keep their methods when included into classes (`ActionDispatch::RequestCookieMethods#have_cookie_jar?`).
- `pure/array_methods.go`: Added optional count argument to `Array#pop(n)` and `Array#shift(n)` (`ActiveSupport::TaggedLogging#pop_tags`).
- `gem/rack/rack.go`: Added Ruby backtrace logging on Rack request errors.

`GET /up` now returns **HTTP 200** (`<!DOCTYPE html><html><body style="background-color: green"></body></html>`), and `GET /` returns **HTTP 302** -> `https://ducien.com/en`.

---

## 3. Known Next Gaps & Roadmap

### Immediate Compatibility (Phase 0)
1. Benchmark `/up` and real ERB/DB-backed routes (`/en/about`, `/en/privacy`, etc.) against MRI 4.0.10 + YJIT.
2. Address remaining known runtime gaps as encountered:
   - `IPAddr#to_range`
   - `Fiber#transfer`
   - Solid Cache / Solid Queue on `pure/thread.go` (`Concurrent::FixedThreadPool`)
   - Pure signal delivery
   - Compiled `source_location` and backtraces
3. **Correctness gate:** Run Ducien's own `test/` suite under Ibis and diff against MRI.

### Architecture Direction
- **Current `--target=ibis`:** Native AOT exported as a Go module (transliterated register machine, app-only compiled, Rails/gems interpreted in `.orb`).
- **Next phase:** Closed-world post-boot snapshot compilation with guarded runtime fallback. Using cgo `oruby` (99.7% RubySpec + C-API) as the build-time boot host (`boot -> snapshot -> generate Go -> go build`) can eliminate boot-time-only compatibility blockers in `pure` by capturing finalized class hierarchies, `mrb_irep` method tables (including generated AR/ERB/concern methods), ivar shapes, routes, and AR schemas after `eager_load!`.
- **Note on `../ibis`:** Ignore `../ibis` (the Gin-based Go web framework) for now; only consider it as an optimization target after Ducien boots and serves real data.

---

## 4. Reproducing

`/tmp/ducien-ibis.9jObaq` was cleaned up to free disk space. Use the reference scripts in `bench/ducien/` (`build-production.sh`, `ibis-production.yml`, `ibis_production.rb`, `runtime.env`, `bench.py`, `puma.rb`, `puma-test.rb`) to spin up a fresh temporary copy of `../ducien` with a disposable PostgreSQL instance.
