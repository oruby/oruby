# Ibis Rails Compatibility & Versioning Contract

Ibis is a **build-time optimizer** for Rails applications built with ORuby. Its core contract is behavioral equivalence: every route either executes a verified, faster Go fast path or falls back seamlessly to the embedded ORuby Rails runtime (`ORUBY_WORKERS`).

---

## 1. Supported Rails Versions, Schema Versioning & Build Metadata

- **Supported Rails versions:** Rails **7.1**, **7.2**, **8.0**, and **8.1** (`supportedRailsVersion` in [routes.go](file:///Users/dmajkic/code/oruby/ibis/codegen/routes.go)).
- **Version gating:** `extract_rails.rb` records `app.rails_version` in `rails-snapshot.json`. If a build targets an unsupported Rails major version (e.g. Rails 6.x or 9.x), Ibis disables native lowering cleanly (`unsupported Rails version`) and runs 100% through the embedded ORuby runtime.
- **Snapshot schema (`Snapshot.Version`):** `snapshot.SchemaVersion` is **`1`**. Additive fields use `omitempty` so older v1 snapshots remain readable; mismatched schema versions fail cleanly (`unsupported snapshot schema version`) and fall back to Ruby.
- **Compiler & runtime metadata (`IbisVersion`):** `codegen.IbisVersion` (currently `0.1.0-dev`) and `BuildInfo` (`IbisVersion`, `SchemaVersion`, `RailsVersion`, `Environment`, `NativeRoutes`, `TotalRoutes`) are embedded into every compiled binary via `ibishttp.SetBuildInfo(...)`. Set `IBIS_INFO_PATH=/__ibis_info` to inspect it at runtime.

---

## 2. What Ibis Lowers vs. Automatic Ruby Fallback

| Area | Lowered to Native Go | Falls Back to Ruby (ORuby) |
|---|---|---|
| **Security & Middleware** | `HostPolicy` (exact, `.subdomain` strings, RE2 `Regexp`, IPv4/IPv6 `IPAddr` CIDRs), static & per-request nonce `Content-Security-Policy` + `csp_meta_tag`, pass-through middleware probes (`exclude_prefix`) | `Proc` / PCRE-only `config.hosts` entries on unmatched hosts, `csp_nonce_auto` / dynamic per-controller CSP, header-mutating unknown middleware |
| **Routing** | Exact & parameterized `GET`/`HEAD` routes, RE2 & leading negative-lookahead `constraints` (`SegmentConstraint.Exclude`), `ActionDispatch::Routing::Redirect`, `/up` (`rails/health#show`), `(/:locale)` & `(.:format)`, `format: "html" \| "json"`, declaration-ordered matching | Multi-segment PCRE lookaheads/backreferences, Proc constraints, arbitrary nested optional segments, glob `*path` |
| **Callbacks & Layouts** | Framework callbacks (`allow_browser: :modern`, CSRF, Turbo), Proc & `action_name`-branched method layouts, optional `resume_session` (`HasCookie`), Tier 1 unset-`Current` / GET-only callback proofs, Tier 2 TTL-cached `EvalHostGuard` & `EvalPolicyCached` | Unresolved dynamic `if:`/`unless:` conditions, non-host-only stateful callbacks, custom `default_url_options` on routes calling named path helpers |
| **HTTP & Response Caching** | `ETag` + `If-None-Match` (`304 Not Modified`), `HEAD`, `<% cache ..., expires_in: ... do %>` (`DefaultFragmentCache`), `PublicResponseCache` (`Cache-Control: public, max-age=N` JSON), CSRF-templated `AnonymousHTMLCache` (`ibis_cache_routes` or public `max-age`), `/assets/*` immutable headers | `If-Modified-Since`, `Range`, `Turbo-Frame`, `cache` with `if:`/`unless:`/dynamic TTL, HTML pages with `<input name="authenticity_token">` forms, authenticated cookies |
| **Queries & Auth** | ActiveRecord-compiled SQL, single-RT PostgreSQL fusion, Rails 8 `CookieStore` + `SignedCookieVerifier`, Devise/Warden `"warden.user.<scope>.key"` (`WardenKey` + `VerifyWardenSalt`), `CurrentAttributes` | Custom session serializers, `flash` writes, unsupported DB adapters, dynamic scopes |
| **Views & Islands** | Compiled ERB & Jbuilder, `link_to`/`content_tag`/verified helpers, request-independent `before_action` policy islands & non-loop partial islands | Request-dependent helpers (`request.path`), uncached partial islands inside `.each` loops |
| **Mutations** | `POST`/`PATCH`/`DELETE` happy path: CSRF verify, strong params, `presence`/`length`/`inclusion` validation, parameterized SQL, `view.DefaultFragmentCache.Clear()`, `303` redirect | Any validation failure (422), custom model callbacks, `Turbo-Stream` responses, multipart uploads |

---

## 3. `oruby.yml` Configuration & Runtime Environment Flags

### `oruby.yml` (`compiler:`)
- `ibis_rails: true` — enable Ibis Rails semantic snapshot capture and Go lowering.
- `pgo: cpu.pprof` (or `--pgo=cpu.pprof`; `target: native` and `ibis`) — lets Go's compiler optimize for a CPU profile of the program (Campfire: 2-4% less time). `pgo: record` builds a program that makes the profile: run it under its usual load with `ORUBY_CPU_PROFILE=cpu.pprof`, and it writes its first `ORUBY_CPU_PROFILE_SECONDS` (60) there. Record on Linux; macOS profiles blame the wrong functions.
- `gc_percent: 200` (or `--gc-percent=200`; `target: native` and `ibis`) — the program's default `GOGC`: collect garbage less often in exchange for memory (Ducien at 200: about 4% fewer instructions per request, +200 MB). Unset keeps Go's 100; a `GOGC` environment variable at run time wins.
- `ibis_middleware_ignore: [...]` — Rack middleware class names to allow through without disabling native lowering.
- `ibis_fallback_prefixes: [...]` — URL path prefixes (e.g. `/auth`, `/admin`) always routed to Ruby.
- `ibis_cache_routes: [...]` — anonymous HTML routes to accelerate with `AnonymousHTMLCache` (e.g. `"/:locale/privacy=120"`, default TTL `60`s).

### Runtime Environment Variables
- `ORUBY_IBIS_FAST=1` (`0` disables native fast paths and runs 100% through ORuby Rails).
- `ORUBY_IBIS_TRACE=1` — adds `X-Ibis-Native: 1` header on natively handled responses.
- `IBIS_STATS_PATH=/__ibis_stats` — exposes `RouterStats` JSON counters (`handled`, `not_modified`, `method`, `miss`, `fallback`, `island_calls`, `island_errors`).
- `IBIS_INFO_PATH=/__ibis_info` — exposes `BuildInfo` JSON metadata (`ibis_version`, `schema_version`, `rails_version`, `environment`, `native_routes`, `total_routes`).
- `RAILS_MASTER_KEY` — automatically loaded from `<appDir>/config/master.key` by `ibis/verify` when unset.
- `IBIS_TEST_URL` — set by `cmd/ibis-verify -cmd`; activates [rails_test_proxy.rb](file:///Users/dmajkic/code/oruby/ibis/verify/rails_test_proxy.rb) via `RUBYOPT` to forward Rails integration/Capybara tests over HTTP to the live native binary.

---

## 4. Documented Unsupported Idioms

These Ruby/Rails patterns are outside Ibis's native fast path (and in some cases ORuby Pure):
- **`fork` / multi-process Puma clustering:** ORuby Pure uses Go goroutines + `ORUBY_WORKERS` shards instead of `fork`.
- **Arbitrary PCRE-only route regexes:** Go's `regexp` engine is RE2 (linear time); non-leading-lookahead PCREs/backreferences automatically fall back to Ruby.
- **Custom header-mutating Rack middleware:** Non-standard middleware that mutates response headers disables native route lowering and runs requests through the full Ruby Rack stack.

---

## 5. Verifying Your Application (`ibis-verify`)

End users do not need to write Go tests. Use [cmd/ibis-verify](file:///Users/dmajkic/code/oruby/cmd/ibis-verify/main.go) to verify any compiled Ibis binary against its own embedded Ruby fallback or run your existing Rails test suite:

```sh
# 1. Automated parity check (starts ORUBY_IBIS_FAST=0 and =1 side-by-side)
go run ./cmd/ibis-verify \
  -binary ./ducien-ibis \
  -app ./my-rails-app \
  -host ducien.com \
  -report ./generated/main/ibis-compilation.json \
  -paths "/up,/plans,/en/privacy,/en/privacy"

# 2. Run your existing Rails test suite against the live native binary
#    (automatically sets IBIS_TEST_URL and loads rails_test_proxy.rb via RUBYOPT)
go run ./cmd/ibis-verify \
  -binary ./ducien-ibis \
  -app ./my-rails-app \
  -cmd "bin/rails test"
```
