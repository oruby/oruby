# Ibis Next Targets: Ruby Islands (#3), Happy-Path Mutations (#4), and Middleware Trade-offs (#5)

This note evaluates the next two high-ROI targets (**#3** and **#4**) and lays out a pragmatic, low-maintenance stance on **#5** (Go-handled Rack middleware) so Ibis stays a fast, drop-in build-time optimizer rather than a second Rails framework to maintain.

---

## 1. #3 — Expanding Ruby Islands to Partials & Policy Callbacks

Today, [ibis/codegen/islands.go](file:///Users/dmajkic/code/oruby/ibis/codegen/islands.go) handles **request-independent application helpers** via `bridge.RenderHelperHTML(...)` over the pooled `ORuby::Rack` workers. Two high-impact extensions share the same pooled boundary:

### 1.1 Policy / Authorization Callback Islands (`before_action` → `bool`)
In real apps (e.g., Ducien's subscription checks, Pundit policies, or custom role guards), a route often has one non-lowerable `before_action` predicate while the rest of the query and ERB view are completely standard.
- **Boundary contract:** Add `bridge.EvalPolicy(ctx, controllerClass, methodName, identityID int64, resourceIDs ...int64) (bool, error)` (or pass a small JSON/scalar map of verified context IDs).
- **Semantics:**
  - If `EvalPolicy` returns `(true, nil)`, the native Go handler continues with its 1-RT fused SQL and compiled ERB view.
  - If `EvalPolicy` returns `(false, nil)` or an error, the Go handler **immediately returns `ibishttp.ErrFallback`** so Rails executes the real redirect, 403/404 status, or flash message.
- **Why it wins:** Denials and edge cases are rare; 99% of authorized requests keep native Go speed for SQL + view rendering, and Rails remains the single source of truth for authorization failure behavior.

### 1.2 Unlowered Partial Islands (`render "shared/widget", item: @item`)
When a page has one complex partial (e.g., a third-party gem helper, markdown renderer, or polymorphic partial), rejecting the whole route throws away native auth, fused SQL, and the surrounding layout.
- **Boundary contract:**
  - For partials taking **scalar locals** or a **single model**, marshal only the projected scalar fields (`id`, `title`, `slug`, etc.) into a lightweight `OpenStruct` / `Data.define` / `Struct` proxy on the Ruby worker (avoiding a redundant `SELECT` in Ruby), and invoke `ApplicationController.render(partial: ..., locals: ...)`.
  - **Guardrail against N+1 worker hops:** Never emit a partial island *inside* a collection loop (`@articles.each`) unless the collection is statically bounded or wrapped in a single `<% cache ... do %>` fragment (now supported via `view.RenderCachedErr`). Crossing the Go→Ruby boundary once per page (~50–150 µs) is a huge win over full Rack (~1,600 µs); crossing it 50 times in a loop is slower than Rack.

---

## 2. #4 — Native Happy-Path Mutations (`POST` / `PATCH` / `DELETE`)

Read-only routes are now 6–10× faster than MRI+YJIT, but 100% of writes still hit the ~1,600 µs Ruby fallback. Lowering the **happy path** of standard CRUD mutations (`create`, `update`, `destroy`) captures most write traffic without duplicating Rails' complex callback/error machinery:

### 2.1 Execution Flow
1. **Route & CSRF Guard (Go):**
   - Match `POST` / `PATCH` / `PUT` / `DELETE` in [ibis/http/router.go](file:///Users/dmajkic/code/oruby/ibis/http/router.go).
   - Verify the encrypted session cookie via `SessionCodec` and validate `authenticity_token` (form param or `X-CSRF-Token` header) against `PageTokens.Form(path, method)` / `PageTokens.Global()`. Any mismatch returns `ErrFallback` (let Rails return 422 InvalidAuthenticityToken).
2. **Strong Parameters & Standard Validations (Go):**
   - Capture `permit(...)` keys from controller bytecode (`params.require(:article).permit(:title, :body)`). Unexpected/nested keys return `ErrFallback`.
   - Capture standard ActiveModel validations from `extract_rails.rb` (`validates :title, presence: true, length: { minimum: 3, maximum: 200 }`, `numericality`, `inclusion`).
   - **Crucial rule:** On **any** validation failure, custom `before_save`/`after_commit` callback, or Turbo Stream `format.turbo_stream` request, **immediately return `ErrFallback`**. Rails renders the 422 form with `errors`, runs callbacks, and broadcasts Turbo Streams.
3. **Prepared SQL Write + `303 See Other` Redirect (Go):**
   - Run the ActiveRecord-captured `INSERT` / `UPDATE` / `DELETE` (with `created_at`/`updated_at` timestamps) over `pgxpool` or `database/sql` (read-write pool).
   - Mint/update the session cookie if needed (or set a standard flash notice if supported) and return `303 See Other` to the captured redirect target (`/articles/:id` or `/articles`).

### 2.2 Why "Happy-Path Only" Fits Ibis
- Validation errors, complex callbacks, file uploads (ActiveStorage), and Turbo broadcasts are the minority of requests and are where Rails' semantics are richest. Falling back to Ruby on those cases keeps the Go codegen small, deterministic, and easy to verify.

---

## 3. #5 — Go-Handled Rack Middleware & Architectural Guardrails

Moving Rack middleware (`Static`/`Propshaft`, `HostAuthorization`, `RequestId`, `RemoteIp`, `SecurityHeaders`) into Go can shave ~100–300 µs off fallback requests—but **only** if it doesn't turn Ibis into "rebuilding Rails in Go."

### Recommended Stance for a Solo Maintainer
1. **Measure *after* #1–#4 first:**
   - Once fragment caching (#1), Phase A routing (#2), partial/policy islands (#3), and happy-path mutations (#4) are in place, benchmark a realistic mixed workload (e.g. 85–90% native + 10–15% fallback) against MRI+YJIT.
   - If p95 is already 4–8× MRI+YJIT, rebuilding ActionDispatch middleware in Go is **not** worth the maintenance burden.
2. **Only take "zero-semantic-drift" low-hanging fruit:**
   - **Static assets (`public/assets/*`, `public/packs/*`):** `PoolServer.serveHTTP` already checks `PublicDir` in Go (`serveStaticOrHealth`). Ensuring `Propshaft` fingerprinted assets (`Cache-Control: public, max-age=31536000, immutable`) are served directly by Go before hitting Ruby is ~20 lines and 100% Rails-version-independent.
   - **Do NOT** reimplement `ActionDispatch::ShowExceptions`, `Cookies`/`Flash` edge cases, or `Executor`/`Reloader` in Go—those change across Rails minor versions and are exactly what the embedded ORuby fallback already handles faithfully.
3. **Rails-Versioned Compatibility & User Test Reuse (Future Gate):**
   - Before any deeper Rails-semantic lowering (#4 or #5), two lightweight investments pay for themselves:
     1. **Versioned capability checks in `extract_rails.rb`:** Record `rails_version` (major.minor) in `Snapshot` and gate version-sensitive assumptions explicitly so an unsupported Rails upgrade cleanly falls back to Ruby rather than silently misbehaving.
     2. **Parity test harness (`oruby test --verify-ibis` / `bench/rails/run-blog.py` pattern):** Run the target app's existing Rails integration/system tests against the compiled Ibis binary (`ORUBY_IBIS_FAST=1`) and compare status, headers, and masked body against `ORUBY_IBIS_FAST=0` (pure Ruby fallback). That turns the user's *own* Rails test suite into the compatibility oracle without inventing a new Go test framework.
