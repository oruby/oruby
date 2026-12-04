# Ibis + Ducien Status & Handoff

## 1. Current State on `ibis` Branch

Ducien production (`RAILS_ENV=production`) now **boots completely, connects to PostgreSQL, and serves `GET /up` HTTP 200** under Ibis (`pure`, `CGO_ENABLED=0`, `-tags oruby_pure`).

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

## 2. Exact Next Blockers on `/en/about` & `/en/privacy` (ERB + DB Pages)

Ducien `/en/about` already executes 6 PostgreSQL queries and compiles + renders `public_pages/about.html.erb` within `layouts/public_page.html.erb` (MRI returns HTTP 200: 17,773 bytes for `/en/about`, 13,075 bytes for `/en/privacy`). Under Ibis, `/en/about` hits:

1. **`String#setbyte` missing** in `pure/string_methods.go`:
   ```
   ActionView::Template::Error (undefined method 'setbyte' for an instance of String)
     - /@orb/0/gems/actionpack-8.1.4.1/lib/action_controller/metal/request_forgery_protection.rb:607:in 'xor_byte_strings'
   ```
   (Check `String#getbyte` as well.)
2. **`LocalJumpError (unexpected return)`** inside `ApplicationController`'s `rescue_from Exception` handler when rescuing errors (seen after `ActionView::Template::Error` is caught).
3. **`ArgumentError: not delegated`** in `<internal:delegate.rb>:168:in '__getobj__'` during `RAILS_LOG_LEVEL=debug` SQL logging (`ActiveRecord::Core.inspection_filter`).
4. Pre-existing `TestAOTPrograms/string-dump` failure in `./pure`.

---

## 3. Roadmap

1. **Immediate (ERB + DB pages):** Fix `String#setbyte` (and `getbyte`), investigate `LocalJumpError` in `rescue_from` and `delegate.rb` `__getobj__`, then get `/en/about` and `/en/privacy` returning HTTP 200 and benchmark against MRI 4.0.10 + YJIT.
2. **Correctness gate:** Run Ducien's own `test/` suite under Ibis and diff against MRI.
3. **Other known gaps:** `IPAddr#to_range`, `Fiber#transfer`, Solid Cache / Solid Queue on `pure/thread.go` (`Concurrent::FixedThreadPool`), pure signal delivery, compiled `source_location`/backtraces.
4. **Architecture direction:**
   - Current `--target=ibis` is native AOT exported as a Go module (app-only compiled, Rails/gems interpreted in `.orb`).
   - Next phase: closed-world post-boot snapshot compilation (potentially booting in cgo `oruby` with 99.7% RubySpec + C-API to snapshot finalized classes, `mrb_irep` method tables, ivar shapes, routes, AR schemas, and precompiled ERB templates) with guarded runtime fallback, plus typed/Go-idiomatic lowering of hot paths.
   - Ignore `../ibis` (the Gin-based Go web framework) for now; only consider it as an optimization target after Ducien boots and serves real data.

---

## 4. Fast Iteration Workflow

- **Database:** Use the local running PostgreSQL server directly (no separate disposable postgres needed). `ducien_production`, `ducien_production_cache`, `ducien_production_queue`, and `ducien_production_cable` already exist with schemas loaded.
- **Reusable dev workdir:** `/tmp/ducien-ibis-dev` has `app/`, `orubyc`, and `project/` (whose `go.mod` `replace`s `github.com/oruby/oruby` with `/Users/dmajkic/code/oruby`), so runtime/gem Go changes only need:
  ```sh
  cd /tmp/ducien-ibis-dev/project && CGO_ENABLED=0 GOWORK=off go build -p 2 -tags oruby_pure -o /tmp/ducien-ibis-dev/app/ducien-production ./main
  ```
- **Run Ibis:** From `/tmp/ducien-ibis-dev/app` with `RAILS_ENV=production RAILS_WITHOUT_SSL=1 RAILS_LOG_LEVEL=warn RAILS_MAX_THREADS=1 SECRET_KEY_BASE_DUMMY=1 AWS_EC2_METADATA_DISABLED=true AWS_REGION=us-east-1 B2_REGION=us-east-1 B2_ENDPOINT=127.0.0.1:9 B2_ACCESS_KEY_ID=local-benchmark B2_SECRET_ACCESS_KEY=local-benchmark B2_BUCKET=bench-only PORT=45482 ORUBY_EVAL_COMPILER=/tmp/ducien-ibis-dev/orubyc`.
- **Compare:** Use `bench/ducien/puma.rb` (port `45481`, `RUBY_YJIT_ENABLE=1`) and `bench/ducien/bench.py 45481 45482`.
