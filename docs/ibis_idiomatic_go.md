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
4. Analyze the actual application's routes, controllers, models, callbacks, views, partials, helpers and configuration. Recognize Rails idioms and derive typed projections, control flow and request inputs. While the build-time Rails VM is still initialized, compile the relation plans through ActiveRecord's bind-aware Arel visitor, using the application's adapter. Capture the SQL and the mapping of typed request inputs and literals to positional binds. Compile verified helper calls in the application's resolved ActionView context into static HTML fragments and escaped argument slots. Fold application-specific constants and retain guards for request-dependent behavior.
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

- **Types:** `Snapshot`, `AppConfig`, `SecurityConfig`, `Model`, `Column`, `Association`, `Route`, `View`, `I18nMap`, `AssetTags`, `QuerySpec` and `CapturedQuery`.
- **Relation compilation:** `compile_queries.rb` reconstitutes a proven relation from the compiler's typed plan and calls the actual adapter's `to_sql_and_binds` on its Arel tree. Two sets of typed, synthetic inputs verify stable SQL and identify its bind positions. The snapshot stores the SQL, literal binds and input references. It records a structural fingerprint covering the model mapping, projected columns, predicates, ordering, paging and association projections.
- **Request context:** the snapshot records resolved controller methods, framework-generated `CurrentAttributes` accessors and verified delegates, signed-cookie configuration, and compatible executor hooks. Method bytecode and lexical constant resolution identify the Rails authentication callback chain even when application classes, methods and cookie keys use different names.
- **Helper compilation:** `compile_helpers.rb` renders verified helper invocations in the actual booted controller view context. Distinct typed probes, including empty values, identify escaped argument slots and invariant HTML fragments. Resolved application helper bytecode identifies safe string interpolation and direct `content_tag` wrappers. Helper fingerprints include the invoked definition, controller, constant arguments and slot layout.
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
  - `CompiledPageSession` — preserves a valid Rails session and verifies the integer keys required by the generated route. `PageTokens.SessionInteger` supplies those live values to typed SQL loaders.
  - `SignedCookieVerifier` — Rails 8 `ActiveSupport::MessageVerifier` (PBKDF2-SHA256 1000 iterations, salt `"signed cookie"`, 64-byte HMAC-SHA256/SHA1). Generated authentication requires the configured digest, matching cookie-specific purpose, an unexpired positive integer payload and unambiguous Rack-compatible cookie syntax. Missing, invalid and legacy cookies return to Rails.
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
- PostgreSQL read-only handlers batch independent association statements on a single pooled connection, preserving typed result sets and checking the final batch error before committing the HTTP response.
- Nullable SQL helpers (`NullString`, `NullInt64`, `NullTime`, `NullBool`, `StringOr`, `Int64Or`).

### `ibis/view`
Compiled ERB -> typed Go `Template` runtime.

- **Interface:** `type Template interface { Render(w *bytes.Buffer) error }`
- **Pooling:** `AcquireBuffer() *bytes.Buffer` / `ReleaseBuffer(*bytes.Buffer)` backed by `sync.Pool`, plus `RenderToBytes(t)` and `RenderHTML(w, status, t)`.
- **Escaping:** `WriteEscaped` / `EscapeHTML` matching Rails 8 `ERB::Escape.html_escape` (`&`, `<`, `>`, `"`, `'` -> `&#39;`).
- **Helpers:** `WriteLinkTo`, `WriteContentTag`, `WriteCSRFMetaTags`, `SafeJoin`, `DomID`, `I18nStore` (`%{var}` interpolation), `DateAgo`.
- **Rails page helpers:** the compiler emits native link and button tags, new and edit form fields, partial rendering with typed locals, collection loops, Turbo stream subscriptions, layout slots, literal translations and per-form CSRF tokens. `link_to`, `content_tag` and verified application helpers now use ActionView's captured output shape. Constant calls become literal HTML. Dynamic calls become named Go rendering functions writing their escaped string arguments directly into a pooled buffer. Nullable arguments have separate captured variants so Rails' nil semantics are preserved. Static asset helper output is captured at boot from the compiled application.
- **JSON:** conventional Jbuilder scalar projections and collection partials emit typed JSON directly, with Rails' configured HTML and separator escaping and UTC timestamp precision.
- **Constant folding:** Build-time folding of static HTML chunks, static `t(...)` lookups per locale, static named routes (`privacy_path` -> `"/en/privacy"`), and static Vite asset tags from the snapshot.

### `ibis/ruby`
Narrow embedded ORuby fallback bridge.

- `Bridge` wraps an optional `http.Handler` (for full Rack fallback) and `*rt.MrbState` (`Eval`, `CallHelper`) for dynamic Ruby snippets when needed.

### `ibis/codegen` & `cmd/ibis-gen`
Emits formatted application-specific Go files (`ibis_models_gen.go`, `ibis_i18n_gen.go`, `ibis_views_gen.go`, `ibis_routes_gen.go`) into the generated project. `cmd/ibis-gen` supports inspection and regeneration from an existing semantic snapshot. The application build entry point is `oruby build --target=ibis`; the `--ibis-rails` option (or `compiler.ibis_rails: true`) runs the semantic capture and generator as part of that build. The generated project also contains `main/ibis-compilation.json`. It records the native or fallback decision for each inspected route and supported format variant, including the rejected callback, route constraint, template expression or configuration when encountered. Database-backed routes record `sql_source: rails` when their primary SQL and bind recipe were captured from ActiveRecord. The `captured_helpers` count records distinct helper templates used on a route.

---

## 3. Lowering vs. Fallback Boundaries

A compiled route **must** return `ibishttp.ErrFallback` (causing `Router.ServeFast` to hand the request to ORuby `pure` without writing to `ResponseWriter`) whenever any of the following hold:

1. **Host allowlist miss:** `r.Host` is not in the snapshot's static `config.hosts` (e.g. a custom tenant domain).
2. **Unsupported HTTP method or format:** Non-`GET`/`HEAD`, or non-HTML `Accept` / `.json` format suffix when only HTML is lowered.
3. **Unlowered query parameters:** e.g. `?q=` search params or `?per_page=` / custom filter params not handled by the compiled SQL query.
4. **Authentication / session edge cases:** Missing or invalid required session keys, unsupported authentication callbacks, flash, or malformed and duplicate session cookies. Rails handles the original authorization and redirect behavior.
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
  translations and data. Its five routes compile on SQLite and PostgreSQL,
  including request-driven filtering and pagination, multi-column ordering,
  two independent has-many counts and a belongs-to supplier projection.
  The catalog also uses captured application-defined HTML and string helpers.
  Its about page has an empty controller action and no SQL. A separate
  request-dependent helper page demonstrates fallback to Rails.
- `ibis/codegen/query.go` recognizes straight-line relation chains of
  `where` with supported literal values and typed scalar request parameters,
  `includes` with unscoped associations, multi-column `order`, literal or
  request-driven `limit` and `offset`, primary-key `find` and zero-argument
  model construction. A compiled dynamic query accepts its exact flat set of
  required scalar parameters. Duplicate or nested keys, missing values and
  noncanonical integer coercions fall through to Rails.
  Projection fields and association loads are derived from actual view usage.
  A count-only association becomes a correlated SQL count. Full has-many
  associations use typed collection loads. A first-level, nonnullable
  belongs-to lookup projects fields through a left join, with missing related
  records falling back to Rails.
  PostgreSQL primary-key lookups batch the parent query and all full has-many
  queries using the known route ID. Collection queries first load the parents,
  then batch two or more independent child queries using one shared typed ID
  slice and parent index. Count-only association projections and belongs-to
  joins remain in the primary SQL. Empty collections skip child queries.
  The generated report records `batched_queries` for eligible routes.
- Primary queries are now compiled by Rails itself in the temporary capture
  executable. The actual ORB initializes the application, the Go compiler
  derives query specifications, then the booted Ruby VM compiles them with
  the live ActiveRecord adapter. The final executable binds live request
  values directly to these statements. A normal application build requires
  a successful Rails SQL capture for a database-backed native route.
  The legacy standalone generator can still read earlier snapshots.
- Named ActiveRecord scopes are captured from the resolved Rails scope
  wrapper's original lambda. The compiler checks the lambda bytecode for
  straight-line `where`, `order`, `limit` and `offset` calls, with literal
  values and positional string or integer arguments used in predicates.
  Boolean literal predicates are supported. The initialized Rails instance
  invokes the actual named scopes in their original chain order during SQL
  capture. Request and session values remain positional binds in the final
  Go executable. Arbitrary computation, captured mutable state or relation
  extensions require Rails fallback. Compilation diagnostics record the
  named scopes used by a native route.
- `ibis/codegen/nativeview.go` lowers conventional ERB into direct Go writes,
  typed loops, explicit/model partials with typed locals, collection
  conditions, standard path helpers, form fields, locale constants and layout
  slots. GET forms construct or read records with empty validation errors.
- `ibis/codegen/helpers.go` verifies a supported helper's actual bytecode or
  standard ActionView definition, captures its HTML shape during Rails boot
  and emits reusable typed Go functions. The custom catalog badge calls
  `content_tag`; the label interpolates two strings. A helper reading
  `request.path` remains on the Ruby route. The blog's nullable link text
  has a captured nil variant that uses the URL label as Rails does.
- Native GET pages with verified standard session access can reuse the
  application's existing encrypted CookieStore session, including application
  keys and additional signed or ordinary cookies. The compiler checks the
  resolved action, callbacks, helpers and rendering before generating this
  path. The session cookie stays unchanged. Flash, malformed or duplicate
  session cookies, and unsupported cookie settings fall back to Rails.
  `ibis/codegen/session.go` recognizes a before-action whose bytecode reads
  a session key and returns immediately on a truthy value. Generated handlers
  require a verified encrypted session containing a positive integer for
  that key. The actual Rails callback handles absent or unsupported values
  and any denial or redirect. The catalog fixture exercises this with a
  Rails login issuing three cookies and a protected native members page.
  The relation analyzer also recognizes integer `where` values read from
  `session[:key]`. The generated handler binds them from the verified live
  session into Rails' captured SQL. Two fixture members see their own
  distinct records. The report records the required session keys.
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
middleware and model/controller semantics, and a supported Rails CookieStore
session. Verified session-key guards and signed-cookie authentication
callbacks can admit authenticated requests. The compiler recognizes the Rails
authentication generator's `resume_session || request_authentication` and
early-return forms, the generated `CurrentAttributes` memoization accessor,
and the session primary-key lookup. At request time a typed loader reads
the session and required account fields from the live database. The derived
identity supplies relation predicates, scoped primary-key lookups and
typed ERB expressions. Each request performs a fresh session lookup, including
after a previous successful request. Missing sessions, revoked sessions,
invalid cookies, custom current-context accessors and unsupported callbacks
use the original Rails request.

Query-driven routes validate their declared parameters before executing the
captured SQL. Scoped `find` queries preserve both the account predicate and
route ID, and load child records only after the authorized parent is found.
Other authentication schemes, authorization policies, request-dependent
helpers, flash, other query parameters, conditional requests, arbitrary
formats and mutations continue through Rails. Runtime invalidation for Ruby redefinition and verification of
mutable boot assumptions remain requirements before production use.

### 5.2 Next milestones

1. Broaden the relation analyzer to recognize composed and branching scopes, optional filters,
   additional joins, nested and nullable associations, aggregation and more
   scalar types. Reuse ActiveRecord's build-time relation compiler and bind
   extraction for these shapes. Retain typed projections, direct pgx/SQLite
   execution and the existing native association optimizations.
2. Build a reusable Ruby/ERB semantic lowering layer over captured bytecode
   and parsed source, including additional helper methods, partial options,
   form configurations and branching. Extend helper analysis to composed
   calls and typed computations. Capture actual resolved helper dependencies,
   including locale and request-dependent state. Stateful form and button
   helpers require runtime token generation and contextual semantics.
3. Extend the request-context compiler to dependency-ordered resource and tenant
   lookups, conditional authentication and policy decisions. Add runtime
   invalidation of generated specializations and request-scoped Ruby boundaries
   for additional authentication schemes, authorization, dynamic layouts,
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
