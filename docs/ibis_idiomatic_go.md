# Ibis Idiomatic Go Rails Compiler — Architecture

## 1. Motivation & Design Principles

ORuby Pure (`CGO_ENABLED=0`) already achieves 100% SHA-256 parity on Rails 8 (Ducien) with strong multi-worker density (`ORUBY_WORKERS=4/8`). However, 1-to-1 bytecode-to-Go AOT of Rails gem files hits a hard ceiling: every request still executes the full Rack middleware stack, `ActiveRecord::Relation`/`Arel`, `ActionView::OutputBuffer`, and `I18n` dispatch inside `Value`-boxed Ruby frames.

**Ibis** pivots from 1-to-1 VM AOT to **idiomatic, typed Go code generation** driven by a booted Rails application's semantic snapshot:

- **Zero GVL, zero Ruby Rack stack on compiled routes:** Compiled routes run directly on Go `net/http` goroutines.
- **Typed data & view layers:** Postgres queries run over `pgxpool` directly into generated Go model structs; ERB templates lower into `ibis/view.Template` structs with pooled `*bytes.Buffer`s and build-time constant folding of static HTML, `I18n.t(...)` strings, and named route paths.
- **100% compatibility via seamless fallback:** Any uncompiled route, unsupported query parameter, dynamic branding host, or runtime `ErrFallback` transparently falls through to the embedded ORuby `pure` worker pool (`SharedRuntime` + `ORUBY_WORKERS`).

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
  - `HostAuth(allowedHosts []string)` — checks `r.Host` (port-stripped); unknown hosts return `ErrFallback` so dynamic `Branding.find_by_host` works in Ruby.
  - `RequestID` — preserves incoming `X-Request-Id` or generates a random hex ID.
  - `SecurityHeaders` — sets Rails 8 default security headers (`X-Frame-Options`, `X-XSS-Protection`, `X-Content-Type-Options`, `X-Permitted-Cross-Domain-Policies`, `Referrer-Policy`).
- **Session & CSRF:**
  - `SessionCodec` — Rails 8 AES-256-GCM `MessageEncryptor` (`_rails` JSON envelope, PBKDF2-SHA256 1000 iterations, salt `"authenticated encrypted cookie"`) + 88-byte masked CSRF tokens.
  - `SignedCookieVerifier` — Rails 8 `ActiveSupport::MessageVerifier` (PBKDF2-SHA256 1000 iterations, salt `"signed cookie"`, 64-byte HMAC-SHA256/SHA1) for reading `cookies.signed[:session_id]`.
  - `DeriveSecretKeyBase(appName string)` — reads `SECRET_KEY_BASE`, or derives Rails' deterministic dummy key when `SECRET_KEY_BASE_DUMMY` is set.
- **Rack integration:** Registered via `rack.SetCustomFastHandler` in `gem/rack/fastpath_config.go`.

### `ibis/db`
Typed `pgxpool` data layer.

- `Pool`: wraps `*pgxpool.Pool` (`Open`, `OpenFromEnv`, `Ping`, `Close`, `QueryRow`, `Query`). Supports `DATABASE_URL` and `DB_HOST`/`PGHOST` (including Unix domain sockets), `PGPORT`, `PGUSER`, `PGPASSWORD`, `PGDATABASE`.
- Shared once per process (`sync.Once`) even when `ORUBY_WORKERS > 1`.
- Nullable SQL helpers (`NullString`, `NullInt64`, `NullTime`, `NullBool`, `StringOr`, `Int64Or`).

### `ibis/view`
Compiled ERB -> typed Go `Template` runtime.

- **Interface:** `type Template interface { Render(w *bytes.Buffer) error }`
- **Pooling:** `AcquireBuffer() *bytes.Buffer` / `ReleaseBuffer(*bytes.Buffer)` backed by `sync.Pool`, plus `RenderToBytes(t)` and `RenderHTML(w, status, t)`.
- **Escaping:** `WriteEscaped` / `EscapeHTML` matching Rails 8 `ERB::Escape.html_escape` (`&`, `<`, `>`, `"`, `'` -> `&#39;`).
- **Helpers:** `WriteLinkTo`, `WriteContentTag`, `WriteCSRFMetaTags`, `SafeJoin`, `DomID`, `I18nStore` (`%{var}` interpolation), `DateAgo`.
- **Constant folding:** Build-time folding of static HTML chunks, static `t(...)` lookups per locale, static named routes (`privacy_path` -> `"/en/privacy"`), and static Vite asset tags from the snapshot.

### `ibis/ruby`
Narrow embedded ORuby fallback bridge.

- `Bridge` wraps an optional `http.Handler` (for full Rack fallback) and `*rt.MrbState` (`Eval`, `CallHelper`) for dynamic Ruby snippets when needed.

### `ibis/codegen` & `cmd/ibis-gen`
Reads `snapshot.json` and emits formatted Go files (`ibis_models_gen.go`, `ibis_i18n_gen.go`, `ibis_views_gen.go`, `ibis_routes_gen.go`) into the target Go project.

---

## 3. Lowering vs. Fallback Boundaries

A compiled route **must** return `ibishttp.ErrFallback` (causing `Router.ServeFast` to hand the request to ORuby `pure` without writing to `ResponseWriter`) whenever any of the following hold:

1. **Host allowlist miss:** `r.Host` is not in the snapshot's static `config.hosts` (e.g. a custom tenant domain resolved by `Branding.find_by_host`).
2. **Unsupported HTTP method or format:** Non-`GET`/`HEAD`, or non-HTML `Accept` / `.json` format suffix when only HTML is lowered.
3. **Unlowered query parameters:** e.g. `?q=` Ransack search params on `/u/notifications`, or `?per_page=` / custom filter params not handled by the compiled SQL query.
4. **Authentication / session edge cases:** Missing or invalid `session_id` signed cookie on authenticated routes (so Rails handles redirect to `/u/session/new` with `return_to_after_authenticating` or API token auth).
5. **Dynamic / polymorphic data:** Records referencing unsupported polymorphic associations or custom branding state not captured in the static defaults.
