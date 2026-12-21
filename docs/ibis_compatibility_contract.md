# Ibis Rails Compatibility & Versioning Contract

Ibis is a **build-time optimizer** for Rails applications built with ORuby. Its core contract is behavioral equivalence: every route either executes a verified, faster Go fast path or falls back seamlessly to the embedded ORuby Rails runtime (`ORUBY_WORKERS`).

---

## 1. Supported Rails Versions & Gating

- **Supported versions:** Rails **7.1**, **7.2**, **8.0**, and **8.1** (`supportedRailsVersion` in [routes.go](file:///Users/dmajkic/code/oruby/ibis/codegen/routes.go)).
- **Version gating:** `extract_rails.rb` records `app.rails_version` in `rails-snapshot.json`. If a build targets an unsupported Rails major version (e.g. Rails 6.x or 9.x), Ibis disables native lowering cleanly (`unsupported Rails version`) and runs 100% through the embedded ORuby runtime.
- **Snapshot schema:** `Snapshot.Version` is `1`. Additive fields use `omitempty` so older snapshots remain readable by `ibis-gen`.

---

## 2. What Ibis Lowers vs. Automatic Ruby Fallback

| Area | Lowered to Native Go | Falls Back to Ruby (ORuby) |
|---|---|---|
| **Routing** | Exact & parameterized `GET`/`HEAD` routes, RE2 `constraints`, `ActionDispatch::Routing::Redirect`, `/up` (`rails/health#show`), `(/:locale)` & `(.:format)`, declaration-ordered matching | PCRE-only regexes (lookahead/backref), Proc constraints, arbitrary nested optional segments, glob `*path` |
| **HTTP & Caching** | `ETag` + `If-None-Match` (`304 Not Modified`), `HEAD`, `<% cache ..., expires_in: ... do %>` (`DefaultFragmentCache`), `/assets/*` immutable headers | `If-Modified-Since`, `Range`, `Turbo-Frame`, `cache` with `if:`/`unless:`/dynamic TTL |
| **Queries & Auth** | ActiveRecord-compiled SQL, single-RT PostgreSQL fusion, Rails 8 `CookieStore` + `SignedCookieVerifier`, `before_action` context/guards, `CurrentAttributes` | Custom session serializers, `flash` writes, unsupported DB adapters, dynamic scopes |
| **Views & Islands** | Compiled ERB & Jbuilder, `link_to`/`content_tag`/verified helpers, request-independent `before_action` policy islands & non-loop partial islands | Request-dependent helpers (`request.path`), uncached partial islands inside `.each` loops |
| **Mutations** | `POST`/`PATCH`/`DELETE` happy path: CSRF verify, strong params, `presence`/`length`/`inclusion` validation, parameterized SQL, `view.DefaultFragmentCache.Clear()`, `303` redirect | Any validation failure (422), custom model callbacks, `Turbo-Stream` responses, multipart uploads |

---

## 3. Documented Unsupported Idioms

These Ruby/Rails patterns are outside Ibis's native fast path (and in some cases ORuby Pure):
- **`fork` / multi-process Puma clustering:** ORuby Pure uses Go goroutines + `ORUBY_WORKERS` shards instead of `fork`.
- **PCRE-only route regexes:** Go's `regexp` engine is RE2 (linear time); lookaheads/backreferences automatically fall back to Ruby.
- **Custom Rack middleware mutations:** Non-standard middleware in `config.middleware` disables native route lowering and runs requests through the full Ruby Rack stack.

---

## 4. Verifying Your Application (`ibis-verify`)

End users do not need to write Go tests. Use [cmd/ibis-verify](file:///Users/dmajkic/code/oruby/cmd/ibis-verify/main.go) to verify any compiled Ibis binary against its own embedded Ruby fallback:

```sh
# 1. Automated parity check (starts ORUBY_IBIS_FAST=0 and =1 side-by-side)
go run ./cmd/ibis-verify \
  -binary ./blog-ibis \
  -app ./my-rails-app \
  -report ./generated/main/ibis-compilation.json \
  -paths "/articles/1,/articles/1.json"

# 2. Run your existing Rails test suite against the live native binary (sets IBIS_TEST_URL)
go run ./cmd/ibis-verify \
  -binary ./blog-ibis \
  -app ./my-rails-app \
  -cmd "bin/rails test"
```
