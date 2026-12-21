# Ibis & Rails Routing Engine Analysis

This document analyzes how Rails' `ActionDispatch::Journey` routing engine interacts with Ibis today, identifies current bottlenecks and correctness hazards in [ibis/http/router.go](file:///Users/dmajkic/code/oruby/ibis/http/router.go) and [ibis/codegen/routes.go](file:///Users/dmajkic/code/oruby/ibis/codegen/routes.go), and outlines which Rails route idioms can be fast-pathed directly into Go.

---

## 1. Current State & Gaps

### 1.1 Snapshot Extraction ([ibis/snapshot/extract_rails.rb](file:///Users/dmajkic/code/oruby/ibis/snapshot/extract_rails.rb))
Lines 299–318 capture each `Rails.application.routes.routes` entry with:
- `name`, `verb`, `pattern` (`r.path.spec.to_s`), `controller`, `action`
- `required_parts`, `defaults`, `requirements`, `constraints` (stringified)
- `dynamic_constraint`: `r.app.respond_to?(:constraints) && !r.app.constraints.empty?`
- `endpoint`: `r.app.class.name.to_s`

Because `constraints` and `defaults` are flattened with `.transform_values(&:to_s)` and `r.app` internals are not inspected beyond class name, Ibis currently discards rich static information that Rails already resolved at boot (e.g., `ActionDispatch::Routing::Redirect` target/status, host/subdomain constraint strings, and regex constraint sources).

### 1.2 Compile-time Rejection & Precedence ([ibis/codegen/routes.go](file:///Users/dmajkic/code/oruby/ibis/codegen/routes.go))
- `compilePage` (line 94) rejects any route where:
  - `r.Verb != "GET"`
  - `r.DynamicConstraint` is true
  - `len(r.Constraints) != 0`
  - `r.Endpoint != "ActionDispatch::Routing::RouteSet::Dispatcher"`
  - `r.Requirements` has any key other than `controller` / `action`
- `earlierRouteOverlap` (lines 426–473) walks `snap.Routes[:i]` conservatively to preserve Journey's declaration-order precedence. An earlier literal route overlapping a parameterized/slug route forces `p.excludedPaths` runtime checks (`if r.URL.Path == "/articles/new" { return ibishttp.ErrFallback }`), while any earlier route with `*` or `()` disables the later route altogether.

### 1.3 Runtime Dispatch ([ibis/http/router.go](file:///Users/dmajkic/code/oruby/ibis/http/router.go))
- `Router.ServeFast` only accepts `GET` and `HEAD`; everything else increments `Stats.Method` and falls back to Ruby.
- `Router.match` checks `exact map[string]HandlerFunc` first, then linearly scans `rt.pattern []compiledRoute`, calling `strings.Split(trimmed, "/")` on **every** parameterized request (allocating a `[]string` slice + `[]paramPair` per request).
- **Precedence hazard:** Because `exact` is checked before `pattern`, an exact route registered *after* a parameterized route in `config/routes.rb` will win in `ibis/http` even if Journey would have matched the earlier parameterized route first. (Conversely, `excludedPaths` only works around the reverse case.)

---

## 2. Rails Routing Idioms That Can Be Fast-Pathed in Go

Ranked by real-world frequency and ROI:

### 2.1 Static & Parameterized Redirects (Highest ROI, Zero DB / Zero Ruby)
In Rails apps, `get "/old", to: redirect("/new")` and `get "/p/:id", to: redirect("/posts/%{id}", status: 301)` compile to `ActionDispatch::Routing::Redirect` / `OptionRedirect` endpoints (not `Dispatcher`).
- **Snapshot:** When `r.app.is_a?(ActionDispatch::Routing::Redirect)`, capture `status` (301/302/307/308) and `path` / `block` template (rejecting arbitrary Procs).
- **Go fast path:** Emit a zero-allocation `http.Redirect` handler directly in `ibis/http`, substituting `%{param}` from `params.Get(param)` (with `url.PathEscape` / canonical checks). Zero DB, zero session, zero Ruby.

### 2.2 Segment Regex Constraints (`constraints: { id: /\d+/, locale: /en|de/ }`)
`ibis/http/router.go` **already implements** `SegmentConstraint{Param, Pattern *regexp.Regexp}`, and `codegen/routes.go` already emits regexes for integer IDs and slugs — yet `compilePage` rejects routes with `len(r.Constraints) != 0`!
- **Snapshot:** Serialize regex source + flags (e.g., `Regexp#source`, `casefold?`) for `r.constraints` values that are `Regexp` or `String`, verifying RE2 compatibility at build time (falling back only for PCRE-only features like lookahead/backreferences).
- **Go fast path:** Compile the RE2 `regexp.Regexp` once at `init()` and pass it to `SegmentConstraint`. This immediately unlocks `scope ":locale", locale: /en|de|fr/` and constrained resource IDs without Ruby.

### 2.3 Optional Segments (`scope "(:locale)"`, `(.:format)`) & `Defaults`
Rails apps heavily use `scope "(:locale)"` so `/about` and `/en/about` hit the same controller action with `params[:locale]` defaulting to `I18n.default_locale`.
- **Snapshot:** Capture `r.path.required_names` / optional groups from Journey's AST (`r.path.spec`) or expand finite optional segment combinations at snapshot/codegen time along with `r.defaults`.
- **Go fast path:** Register each expanded path form (e.g., `/about` with `defaultParams: {"locale": "en"}` and `/:locale/about` with `locale` constraint) in declaration order. Zero runtime regex backtracking needed.

### 2.4 Static Host & Subdomain Constraints (`constraints subdomain: "api"`, `constraints host: ...`)
Multi-tenant and API-split Rails apps routinely wrap routes in `constraints(subdomain: "app")` or `constraints(host: "example.com")`. Today `extract_rails.rb` marks all of these `dynamic_constraint: true` and rejects them.
- **Snapshot:** Inspect `r.app.constraints` when `r.app` is `ActionDispatch::Routing::Mapper::Constraints`. Recognize `ActionDispatch::Routing::Subdomain` / `Host` / string/regex host matchers; leave Proc constraints as `dynamic_constraint: true`.
- **Go fast path:** Evaluate `r.Host` in the Go route guard before matching/running the handler (returning `ErrFallback` or continuing trie search on mismatch).

### 2.5 Declaration-Ordered Radix / Segment Trie (Zero-Alloc Matching + Multi-Verb)
Replacing `exact` + linear `[]compiledRoute` with a **declaration-ordered segment trie**:
- **Correctness:** Preserves Rails' exact top-to-bottom precedence without `exact` leapfrogging `pattern` and without `excludedPaths` hacks.
- **Zero-alloc:** Scan `r.URL.Path` slice-by-slice with `strings.IndexByte` instead of `strings.Split` (zero heap allocations on the hot path; stack-allocated fixed `[8]paramPair` for typical routes).
- **Per-verb dispatch:** Key leaf nodes by HTTP method (`GET`/`HEAD`, `POST`, `PATCH`, `DELETE`, `OPTIONS`), paving the way for native `HEAD` optimization (skip body write) and future native mutations without changing the router architecture.

### 2.6 Built-in Rails Endpoints & Mounted Engine Prefix Isolation
- **Health check (`/up` -> `rails/health#show`):** Rails 7.1+/8 apps include `get "up" => "rails/health#show"`. Fast-pathing `/up` (200 OK `<html>...` or delegating to `ibis/db` `Ping`) avoids hitting Ruby for Kubernetes/load-balancer probes.
- **Mounted engines (`mount MissionControl::Jobs::Engine, at: "/jobs"`):** In `earlierRouteOverlap` (line 466), an earlier mounted endpoint with `len(a) < len(b)` currently blocks later routes unnecessarily if their prefixes don't overlap, and `Propshaft` / `ActionDispatch::Static` assets can be served directly from `public/` before routing.

### 2.7 Glob / Wildcard Segments (`*path`) & Named Path Helpers
- **Wildcards:** Supporting trailing `*path` in the segment trie unlocks catch-all static/CMS pages and fallback-aware SPA shells.
- **Named path helpers (`*_path` / `*_url`):** `pageCompiler.route` in [nativeview.go](file:///Users/dmajkic/code/oruby/ibis/codegen/nativeview.go#L295-L331) currently skips any route with `len(r.Constraints) != 0` or `DynamicConstraint`, and rejects `(:locale)` optional segments. Extending `pageCompiler.route` to inject `locale` / `defaults` and validate constrained segments ensures ERB `link_to` / `form_with` helpers keep working on localized and constrained routes.

---

## 3. Recommended Implementation Sequence

1. **Phase A (Quick Wins, Low Risk):**
   - Enable RE2-compatible `r.Constraints` in `extract_rails.rb` + `compilePage` + `pageCompiler.route`.
   - Fast-path `ActionDispatch::Routing::Redirect` routes and `/up` (`rails/health#show`).
2. **Phase B (Router Core Upgrade):**
   - Replace `exact` + linear `pattern` scan in `ibis/http/router.go` with a declaration-ordered, zero-alloc segment trie with per-verb slots and `defaultParams`.
3. **Phase C (Full Rails Idiom Coverage):**
   - Expand `(:locale)` / optional segments and static `host`/`subdomain` constraints from `extract_rails.rb`, and update `pageCompiler.route` / `routeExpr` to emit localized/constrained URLs.
