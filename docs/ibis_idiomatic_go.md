# Ibis Idiomatic Go Rails Compiler — Architecture

## 1. Motivation & Design Principles

ORuby Pure (`CGO_ENABLED=0`) can already run Rails 8 applications with multiple workers (`ORUBY_WORKERS=4/8`). However, 1-to-1 bytecode-to-Go AOT of Rails gem files hits a hard ceiling: every request still executes the full Rack middleware stack, `ActiveRecord::Relation`/`Arel`, `ActionView::OutputBuffer`, and `I18n` dispatch inside `Value`-boxed Ruby frames.

**Ibis is a build-time compiler for a specific Rails application.** It specializes
the entire supplied application, using its Ruby source, ORuby bytecode and
initialized Rails state to generate idiomatic, typed Go. The compiler runs in
the application's build environment, typically a Docker compiler stage. The
same build must also work locally from the Rails project directory.

- **Zero GVL, zero Ruby Rack stack on compiled routes:** Compiled routes run directly on Go `net/http` goroutines.
- **Typed data & view layers:** Postgres queries run over `pgxpool` directly into generated Go model structs; ERB templates lower into `ibis/view.Template` structs with pooled `*bytes.Buffer`s and build-time constant folding of static HTML, `I18n.t(...)` strings, and named route paths.
- **Compatibility through bytecode fallback:** Uncompiled routes and unsupported request states fall through to the embedded ORuby `pure` worker pool (`SharedRuntime` + `ORUBY_WORKERS`). Native methods and helpers may also invoke Ruby for supported boundaries within a request.

### 1.1 Application build pipeline

1. Supply the Rails application source, locked dependencies, assets and database schema to the compiler. Initialize a disposable build database with the application's migrations when Rails needs a database to boot.
2. Compile the application and its Rails/gem dependencies into the ORuby `.orb` bytecode bundle.
3. Boot that bundle under ORuby Pure with the application's selected Go extensions, eager-load Rails, and capture the initialized application. Combine the Rails semantic snapshot with the executable bytecode and Ruby source. Method capture can supply definitions created by Rails macros at boot.
4. Analyze the actual application's routes, controllers, models, callbacks, views, partials, helpers and configuration. Recognize Rails idioms and lower them into typed Go queries, control flow, functions, methods and structs. Fold application-specific constants and retain guards for request-dependent behavior.
5. Generate a disposable Go project containing the application's specializations, ORuby Pure and the fallback program. Link any application-owned Go extensions. Compile the final executable with `CGO_ENABLED=0`.
6. At runtime, initialize live resources and validate specialization assumptions. The executable serves supported requests directly and delegates unsupported work to the embedded Ruby runtime. String `eval` can use the existing eval compiler.

The optimization rules and runtime packages live in ORuby. Generated SQL, model
layouts, handlers, ERB functions and helper implementations are specialized to
the supplied application and regenerated on each relevant build. Optional
profiling can prioritize which routes to lower. Build-time assumptions must be
derived from source, bytecode and initialized semantics, with runtime guards
where app state can change.

The snapshot is compiler input. Capture class definitions, configuration,
schema and other program structure. Open connections, process state, secrets,
session data and application records are resolved at runtime. A captured
sample response or a representative request can guide specialization and
verification, with current request inputs and database rows determining the
actual output.

### 1.2 Developer-owned Go extensions

The Rails source repository is the project's source of truth. `oruby.yml` and
an optional `ibis/` directory hold its build configuration and hand-written Go
extensions. Generated Go and snapshots live in an ignored build directory or
the Docker compiler stage and may be discarded after linking.

The existing Ibis build imports top-level Go files from a configurable
`compiler.ibis_dir` (default `ibis`). Later extensions can expose stable
interfaces for typed queries, native handlers and view helpers. ORuby Go gems
remain available for extensions callable through Ruby. Both mechanisms can be
linked into a single application executable.

---

## 2. Package Map & Public Interfaces

### `ibis/snapshot`
Boot-time Rails semantic snapshot (`Snapshot` JSON IR) and Ruby extractor (`extract_rails.rb`).

- **Types:** `Snapshot`, `AppConfig`, `SecurityConfig`, `Model`, `Column`, `Association`, `Route`, `View`, `I18nMap`, `AssetTags`.
- **Type mapping:** `GoType(sqlType string, nullable bool) string` maps PostgreSQL/Rails types (`bigint`/`integer` -> `int64`, `string`/`text` -> `string`, `boolean` -> `bool`, `datetime`/`timestamptz` -> `time.Time`, nullable -> `sql.Null*`).
- **Security rule:** Raw `secret_key_base` is never written to `snapshot.json`. Only cookie names, key-derivation parameters, and `app_name` are recorded; `SECRET_KEY_BASE` / `SECRET_KEY_BASE_DUMMY` is resolved at runtime.

### `ibis/http`
Native Go `net/http` router, fast middleware, and Rails 8 cookie/CSRF codecs.

- **Sentinel:** `var ErrFallback = errors.New("ibis/http: fallback to ruby")`
- **Handler:** `type HandlerFunc func(w http.ResponseWriter, r *http.Request, params Params) error`
- **Router:** `Router` supports exact `GET`/`HEAD` paths, parameterized segments (e.g. `/:locale/privacy` with regex/enum constraints), and `Fallback http.Handler`. `ServeFast(w, r) bool` returns `true` if handled natively, or `false` on route miss / `errors.Is(err, ErrFallback)`.
- **Middleware:**
  - `HostAuth(allowedHosts []string)` — checks `r.Host` (port-stripped); unknown hosts return `ErrFallback` so dynamic host resolution works in Ruby.
  - `RequestID` — preserves incoming `X-Request-Id` or generates a random hex ID.
  - `SecurityHeaders` — sets Rails 8 default security headers (`X-Frame-Options`, `X-XSS-Protection`, `X-Content-Type-Options`, `X-Permitted-Cross-Domain-Policies`, `Referrer-Policy`).
- **Session & CSRF:**
  - `SessionCodec` — Rails 8 AES-256-GCM `MessageEncryptor` (`_rails` JSON envelope, PBKDF2-SHA256 1000 iterations, salt `"authenticated encrypted cookie"`) + 88-byte masked CSRF tokens.
  - `SignedCookieVerifier` — Rails 8 `ActiveSupport::MessageVerifier` (PBKDF2-SHA256 1000 iterations, salt `"signed cookie"`, 64-byte HMAC-SHA256/SHA1) for reading `cookies.signed[:session_id]`.
  - `DeriveSecretKeyBase(appName string)` — reads `SECRET_KEY_BASE`, or derives Rails' deterministic dummy key when `SECRET_KEY_BASE_DUMMY` is set.
- **Rack integration:** Registered via `rack.SetCustomFastHandler` in `gem/rack/fastpath_config.go`.

### `ibis/db`
Typed database access. The generator selects the adapter from the captured
primary model connection. SQLite uses the application's CGO-free driver
through `database/sql`, with bounded read-only connections and prepared
statements. PostgreSQL uses `pgxpool` directly, including pgx's per-connection
prepared statement cache. Both emit projected columns and typed scans. The
live `DATABASE_URL` supplies the runtime primary database.

- `Pool`: wraps `*pgxpool.Pool` (`Open`, `OpenFromEnv`, `Ping`, `Close`, `QueryRow`, `Query`). Supports `DATABASE_URL` and `DB_HOST`/`PGHOST` (including Unix domain sockets), `PGPORT`, `PGUSER`, `PGPASSWORD`, `PGDATABASE`.
- One pool is created during the native Rack handler's initialization and shared across native request goroutines.
- Nullable SQL helpers (`NullString`, `NullInt64`, `NullTime`, `NullBool`, `StringOr`, `Int64Or`).

### `ibis/view`
Compiled ERB -> typed Go `Template` runtime.

- **Interface:** `type Template interface { Render(w *bytes.Buffer) error }`
- **Pooling:** `AcquireBuffer() *bytes.Buffer` / `ReleaseBuffer(*bytes.Buffer)` backed by `sync.Pool`, plus `RenderToBytes(t)` and `RenderHTML(w, status, t)`.
- **Escaping:** `WriteEscaped` / `EscapeHTML` matching Rails 8 `ERB::Escape.html_escape` (`&`, `<`, `>`, `"`, `'` -> `&#39;`).
- **Helpers:** `WriteLinkTo`, `WriteContentTag`, `WriteCSRFMetaTags`, `SafeJoin`, `DomID`, `I18nStore` (`%{var}` interpolation), `DateAgo`.
- **Rails page helpers:** the compiler emits native link and button tags, new and edit form fields, partial rendering with typed locals, collection loops, Turbo stream subscriptions, layout slots, literal translations and per-form CSRF tokens. Static asset helper output is captured at boot from the compiled application.
- **JSON:** conventional Jbuilder scalar projections and collection partials emit typed JSON directly, with Rails' configured HTML and separator escaping and UTC timestamp precision.
- **Constant folding:** Build-time folding of static HTML chunks, static `t(...)` lookups per locale, static named routes (`privacy_path` -> `"/en/privacy"`), and static Vite asset tags from the snapshot.

### `ibis/ruby`
Narrow embedded ORuby fallback bridge.

- `Bridge` wraps an optional `http.Handler` (for full Rack fallback) and `*rt.MrbState` (`Eval`, `CallHelper`) for dynamic Ruby snippets when needed.

### `ibis/codegen` & `cmd/ibis-gen`
Emits formatted application-specific Go files (`ibis_models_gen.go`, `ibis_i18n_gen.go`, `ibis_views_gen.go`, `ibis_routes_gen.go`) into the generated project. `cmd/ibis-gen` supports inspection and regeneration from an existing semantic snapshot. The application build entry point is `oruby build --target=ibis`; the `--ibis-rails` option (or `compiler.ibis_rails: true`) runs the semantic capture and generator as part of that build. The generated project also contains `main/ibis-compilation.json`. It records the native or fallback decision for each inspected route and supported format variant, including the rejected callback, route constraint, template expression or configuration when encountered.

---

## 3. Lowering vs. Fallback Boundaries

A compiled route **must** return `ibishttp.ErrFallback` (causing `Router.ServeFast` to hand the request to ORuby `pure` without writing to `ResponseWriter`) whenever any of the following hold:

1. **Host allowlist miss:** `r.Host` is not in the snapshot's static `config.hosts` (e.g. a custom tenant domain).
2. **Unsupported HTTP method or format:** Non-`GET`/`HEAD`, or non-HTML `Accept` / `.json` format suffix when only HTML is lowered.
3. **Unlowered query parameters:** e.g. `?q=` search params or `?per_page=` / custom filter params not handled by the compiled SQL query.
4. **Authentication / session edge cases:** Missing or invalid `session_id` signed cookie on authenticated routes (so Rails handles redirects or API token authentication).
5. **Dynamic / polymorphic data:** Records referencing unsupported polymorphic associations or custom branding state not captured in the static defaults.


## 4. Development target and benchmark

The shared disposable Rails blog is the immediate Ibis development target.
It exercises real Rails conventions, including associations, partials, layouts,
route helpers, forms, validations and Turbo broadcasts. The primary performance
reference throughout development is **MRI 4.0.10 + YJIT**. Use the same locked
Rails version, seeded data, assets and request mix on both runtimes. Comparison
against Spinel and Roundhouse comes later, when Ibis approaches completion.

The target is 5–20× MRI+YJIT performance on native routes, subject to verified
request semantics and measured native execution coverage. Measure p50, p95,
throughput, RSS at 1/4/8 workers, build/startup time and native/fallback counts.
Check response status, headers and body (mask only request-dependent tokens and
validate those tokens independently), plus database and Turbo behavior for
mutations. Preserve the native-route performance as optimization coverage grows.

Ducien is the potential first production deployment. Its local prototype is a
reference for the previously reported gains from idiomatic Go lowering. The
blog is the current implementation and benchmark target. Return to Ducien once
the blog demonstrates sufficient compatibility and performance.

Generate a blog from the repository root using MRI and its installed Rails generator:

```sh
scripts/create-blog
cd tmp/rails/blog
bin/rails db:prepare
bin/rails test
bin/rails server
```

The script creates articles, nested comments, Turbo broadcasts, validation, seed data
and generated Rails tests. Optional app names create separate fixtures under
`tmp/rails/`. The generator refuses an existing destination. Set
`RAILS_NEW_VERSION` to pin the installed Rails generator when needed.
All generated source, dependency manifests, databases and assets are ignored by Git.

To inspect an existing semantic snapshot while developing the generator:

```sh
# Run from tmp/rails/blog after preparing the database:
bin/rails runner ../../../ibis/snapshot/extract_rails.rb snapshot.json
cd ../../..
go run ./cmd/ibis-gen -snapshot tmp/rails/blog/snapshot.json -out tmp/rails/blog/generated -pkg bloggen
CGO_ENABLED=0 go build ./tmp/rails/blog/generated
```

For the actual application build, configure the Rails repository's ORuby
entrypoint, included paths, gem groups and Go extensions. Run the compiler
from the Rails repository after preparing its build database and assets:

```sh
oruby build --target=ibis --ibis-rails --ext-mode=go -o /tmp/ibis-blog-build
cd /tmp/ibis-blog-build
CGO_ENABLED=0 GOWORK=off go build -tags oruby_pure -o blog ./main
```

The capture uses the build environment (`RAILS_ENV`, database configuration,
etc.) and requires the app's `config/environment.rb` in the ORB. It runs in a
temporary Pure executable with the application's selected extensions. The
generated project retains `rails-snapshot.json` for compiler diagnostics. The
same steps belong in a multi-stage Docker build, with the final image receiving
the compiled binary, required assets and runtime eval compiler.

The [shared blog build helper](../bench/rails/build-blog.sh) stages a copy,
prepares production SQLite databases and assets, and performs this entire
compiler build using the application's actual Rails dependencies. The existing
[benchmark client](../bench/rails/compare.py) compares the running MRI+YJIT
server and Ibis executables, checking status, content type and the complete
masked response body before accepting each measured request.

## 5. Implementation status and next milestones

The automatic compiler has now been exercised end to end on two separate Rails
applications. The initial Ducien idiomatic proof remains a reference for
runtime techniques. The compiler captures the application from its original
ORB in a temporary Pure runtime, analyzes it, and emits the disposable Go
project as part of the application build.

### 5.1 Implemented lowering

- The blog's five HTML GET routes (root, index, show, new and edit) and two
  explicit JSON variants (index and show) compile automatically. The capture
  contains 38 Rails routes, 18 controllers and 12 HTML/Jbuilder templates.
- The independent catalog fixture has its own controllers, models, layout,
  translations and data. Its three routes compile from a PostgreSQL-backed
  snapshot including filtered, ordered, paginated queries and two independent
  associations. Its about page has an empty controller action and no SQL.
- `ibis/codegen/query.go` recognizes straight-line relation chains of
  `where` with supported literal values, `includes` with one or more
  unscoped has-many associations, `order`, `limit`, `offset`, primary-key
  `find(params.expect(...))` and zero-argument model construction.
  Query parameters are bound to SQL; projection fields and association loads
  are derived from actual view usage. A count-only association becomes a
  correlated SQL count. Full associations use typed collection loads.
- `ibis/codegen/nativeview.go` lowers conventional ERB into direct Go writes,
  typed loops, explicit/model partials with typed locals, collection
  conditions, standard path helpers, form fields, locale constants and layout
  slots. GET forms construct or read records with empty validation errors.
- `ibis/codegen/jsonview.go` recognizes conventional Jbuilder collection
  and record partials, scalar extracts, UTC timestamps and named JSON URLs.
  The explicit `.json` variants use the request host and do not mint a
  session for anonymous JSON requests.
- Both fixtures achieved exact response body parity with MRI 4.0.10 + YJIT
  at 1, 4 and 8 workers. HTML checks mask request-specific CSRF tokens.
  JSON body bytes match directly. The blog verification also checks headers,
  session interoperability, native form tokens, Rails validation failures
  and create/update/delete actions, and live database visibility.

During this compatibility phase, native dispatch is enabled with
`ORUBY_IBIS_FAST=1` and a runtime `SECRET_KEY_BASE`.
`ORUBY_IBIS_TRACE=1` exposes the native delivery header for verification.
The native path requires supported request shapes, captured standard
middleware and model/controller semantics, and a fresh or simple anonymous
Rails session. Unsupported query parameters, authentication, flash,
conditional requests, arbitrary formats and mutations continue through
Rails. Runtime invalidation for Ruby redefinition and verification of
mutable boot assumptions remain requirements before production use.

### 5.2 Next milestones

1. Broaden relation lowering to named scopes, dynamic typed filters (query
   parameters), joins, belongs-to and nested associations, multi-column
   ordering, additional scalar types and aggregations. Retain the typed
   projection and direct pgx/SQLite execution paths.
2. Build a reusable Ruby/ERB semantic lowering layer over captured bytecode
   and parsed source, including additional helper methods, partial options,
   form configurations and branching. Capture actual resolved helpers and
   their dependencies, including locale and request-dependent state.
3. Add runtime invalidation of generated specializations and request-scoped
   Ruby boundaries for authentication, authorization, dynamic layouts,
   helpers and unsupported controller operations. Preserve callbacks and
   request state across these boundaries.
4. Lower mutations when validation, transaction, redirect, callback and
   Turbo broadcast semantics can be represented. Keep the existing
   read-only native paths and real Rails persistence interoperable.
5. Measure mixed-route coverage, allocation profiles, RSS, build size and
   native-route throughput against MRI+YJIT. Use the blog as the common
   benchmark and the independent catalog as a portability check. Compare
   other compilers when Ibis is closer to completion, and then return to
   the staged Ducien deployment.

The [benchmark report](../bench/README.md) contains the reproduction commands
and measured results. No application-specific lowering rule is required
for the blog or catalog.
