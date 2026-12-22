# Ibis next targets (agreed 2026-12-21)

Read [IBIS_VISION.md](IBIS_VISION.md) first. This replaces the earlier
route-level plan (islands, native mutations, Go middleware), which the
vision rules out.

## Direction

Ibis replaces slow paths **inside** a Rails request that keeps running;
it does not replace whole routes.

- Before: Go replaces the route, Rails is the fallback. One unknown
  helper, callback or partial loses the whole request (Ducien: 0 of 674
  views native).
- Now: Rails runs every request; Go replaces each idiom it recognizes
  inside it, each with its own guard and Ruby fallback. The fallback unit
  is small: a template, a helper call, a relation.

Kept from the route-level work: `/up`, polls, redirects, caching the app
itself declares, compile + boot + captured state, the Ruby fallback,
workers without a GVL.

## Phases

### Phase 0: idiom profile and go/no-go

Attribute pure's request time to Rails idioms (routing and middleware,
controller callbacks, relation building vs database wait vs row
instantiation, ERB template code, each helper by name, partial lookup and
rendering, I18n, the rest), and MRI's the same way. Apps: Ducien and
Campfire (both run on oruby), plus a scaffold-style app.

- **Go** if a handful of idioms cover at least 60% of pure's request time
  in every app.
- **Stop native work** if the time is spread thin. Ibis's value is then
  deployment (one static binary, small image, Windows service), and speed
  comes only from the VM.

How to measure: `scripts/ibis_idiom_profile.py` buckets folded stacks by
the innermost frame an idiom rule matches. pure writes them with
`-tags pure_rbprof` (`ORUBY_RBPROF=out`, SIGUSR1/SIGUSR2,
`ORUBY_RBPROF_US=1000`) from a build with `ORUBY_AOT_NONE=1`, so gem and app
code keeps its bytecode frames. MRI uses stackprof in wall mode with raw
stacks, written in the same format (staging-only initializer). One Puma
thread, one worker, the Ducien route mix at c=1.

Campfire runs uncached (its response and fragment caches off), with Erubi
instead of Herb (a C extension) on both runtimes, and its own route mix
(room, older messages, sidebar, search) at c=1. The profiler charges a
collection to a `(garbage collection)` leaf, as stackprof does MRI's, and a
Go method's own work to it rather than to a method it calls from Go.
"Ruby time" below is request time without database wait and GC.

#### Ducien result (2026-12-22)

pure 13.0 ms per request (81 rps) against MRI 4.0.10 + YJIT's 8.1 ms
(129 rps). Database wait is 2.7 against 4.4 ms (pure's Go driver against
libpq; the same statements per request), GC 0.45 against 0.38 ms, so Ruby
time is 9.8 against 3.3 ms (2.9x).

| idiom | pure ms/req | MRI ms/req |
|---|---|---|
| AR relation building and Arel to SQL | 3.09 | 0.86 |
| AR adapter, connection, logging | 1.10 | 0.31 |
| AR rows to objects, attributes | 1.01 | 0.33 |
| routing: URL generation | 0.53 | 0.16 |
| I18n | 0.49 | 0.15 |
| all views (templates, render, helpers, buffer) | ~0.6 | ~0.3 |

The top five cover 64% of pure's Ruby time (top eight 75%), and
ActiveRecord alone 53%. The relation bucket is spread over many small Arel
and Relation methods, so the idiom to compile is "relation to SQL and binds
for one call site's shape".

#### Campfire result (2026-12-22)

pure 42.0 ms per request (25 rps) against MRI's 21.4 ms (49 rps; 53
unprofiled). SQLite runs in process (no wait on either). GC is 1.9 against
3.1 ms, so Ruby time is 40 against 18 ms (2.2x).

| idiom | pure ms/req | MRI ms/req |
|---|---|---|
| rich text: Loofah, ActionText, rails-html-sanitizer, rails_autolink | 12.5 | 8.4 |
| AR rows to objects, attributes | 4.18 | 1.00 |
| view render machinery (lookup, partials, layout) | 3.25 | 0.87 |
| AR relation building and Arel to SQL | 2.69 | 0.80 |
| ActiveSupport (other) | 2.56 | 1.19 |
| app helpers | 1.80 | 1.18 |
| AR adapter (SQLite in process) | 1.44 | 0.18 |
| routing: URL generation | 1.38 | 0.27 |

By the script's fine buckets the top five cover 48% of Ruby time and the
top eight 65%. By idiom family, rich text (31%), ActiveRecord (22%) and
view rendering (21%) cover 74%. Rich text is HTML parsing and scrubbing on
Nokogiri (C libxml2 on MRI, the Go Nokogiri on pure): it is the gem, not
Rails, and only 1.5x MRI's.

#### Gate decision

Go, narrowly: Ducien passes on five idioms, Campfire on eight (or three
families). In both apps the largest Rails idiom family is ActiveRecord
(relation to SQL, rows to objects), then view rendering. Templates
(Phase 2) are a small part of Ducien (~0.6 ms) and a fifth of Campfire.
Order: Phase 1 (the catalog), then Phase 3 (queries: both apps), then
Phase 2.

Measurement fixes made on the way (each skewed Phase 0 numbers):
pure_rbprof charged a Go method's work to the method it called from Go
(Nokogiri's `css` showed as `const_get`) and hid GC in the frame that
triggered it; the classifier missed bundler git checkouts (Rails main) and
MRI's app frames under a staging directory named `app`. Running Campfire
also exposed an Array aliasing the VM registers (`aryValue(GetArgs())` in
multi-value yields), which the nursery GC turned into wrong objects.

### Phase 1: the idiom catalog is the platform

One documented mechanism for the existing per-method fast paths
(`pure/erb_fast.go`, `pure/ibis_tag_helper.go`, `pure/snapshot_spec.go`,
`pure/ibis_hooks.go`, `ibis/codegen/callback_idioms.go`). Each entry has:

- a recognizer (bytecode + captured state, at build time);
- a runtime guard (class serial, method not redefined);
- the Go implementation, with Ruby as the fallback;
- a parity test against the Ruby version.

This is the shareable format other users extend.

#### Phase 1 result (2026-12-22)

Done: `pure/idioms.go` holds the catalog and
[ibis_idioms.md](ibis_idioms.md) documents it. Each entry has a
recognizer/guard, a Go body, a Ruby fallback and a parity test that must
make it run in Go. `ORUBY_IDIOMS=off` turns the catalog off, and
`ORUBY_IDIOM_STATS` counts, per entry, the calls that ran in Go and those
that fell back to Ruby.

Gate (c=1, one worker, catalog off against on): Ducien 72 to 75 rps (+4%),
Campfire 22.5 to 25 rps (+11%).

What the stats found on the first run:
- seven entries no test reached;
- a guard that never held on Rails 8 (`SafeBuffer#html_safe?` is
  `@html_unsafe.nil?`), so `String#html_safe` ran in Go for 0% of calls and
  `OutputBuffer#<<` for 27-47%. Now 100% and 99%.

The gain did not show in throughput: those calls were cheap either way.

### Phase 2: compiled templates inside ActionView

Compile each ERB template to a Go function registered as that template's
render method. Rails still runs the controller, layout and `content_for`.
Recognized expressions (ivar attributes, known helpers, `link_to`, `t`,
route helpers) become Go; anything else is a small call back into Ruby.
Measure the Ruby calls per template: if frequent, the gain drops.

### Phase 3: queries (only if Phase 0 shows Ruby time there)

Precompute SQL per relation shape (no Arel rebuild per request); rows to
objects in Go. ActiveRecord time already matched MRI's on Ducien.

#### Phase 3 ceiling (2026-12-22, measured before starting)

Inclusive share of pure's Ducien request time:

| part | share | ms/req |
|---|---|---|
| `to_sql_and_binds` (Arel to SQL) | 4.9% | 0.64 |
| `build_arel` | 4.7% | 0.61 |
| where-clause building | 5.4% | 0.70 |
| spawn/merge | 4.1% | 0.53 |

The parts overlap. Caching SQL per relation shape removes at most the
first two, about 1.2 ms of 13.0 (under 10%). Relation building around it
is spread over dozens of small methods, none above 1%.

Rows to objects is the larger gap in Campfire: 4.18 ms against MRI's
1.00. In Ducien it is 1.01 against 0.33.

So Phase 3 starts with rows to objects (instantiate and attribute
reads), then SQL per shape. Both need parity tests against a real
adapter, not fixtures.

### Static census (2026-12-22)

Ibis recognizes idioms in the build, from bytecode and captured state only
(no warm-up run). Before building shortcuts, a census measures how much of
the profiled time sits under call sites the build could prepare.

`orubyc build --target=ibis --ibis-rails` now runs it after the snapshot:
`ibis/snapshot/census.rb` collects every app method, every template under
`app/views` (compiled as ActionView does), each scope body and the captured
state (route helpers, models, associations, scopes, instrumentation
listeners); `ibis/census` classifies each call site and writes
`ibis-census.txt` and `ibis-census.json` into the build directory.
`scripts/ibis_census_join.py` joins the JSON with a Phase 0 profile.

A site is **static** when its shape is literal and its model or route is
known (a query with literal condition keys on a known model, a named route
helper, a literal I18n key or partial name); **per-class** when one guard
on the receiver's class would choose the prepared path (`render @record`,
`link_to name, record`); otherwise dynamic. Model roots are followed through
chains, associations, locals reassigned with refinements
(`scope = scope.where(...) if x`), the app's own methods that return a
relation, and instance variables the controllers assign (`@posts`, read in
views). A scope's closure values count as captured state.

| app | sites | query chains static | named URL helpers | I18n keys | render | tag helpers |
|---|---|---|---|---|---|---|
| Ducien | 95,802 in 2,489 methods, 697 templates | 96% of 2,507 | 100% of 1,256 | 97% of 4,290 | 93% of 821 | 73% (+26% per-class) |
| Campfire | 10,465 in 884 methods, 118 templates | 89% of 293 | 100% of 194 | none | 98% of 93 | 79% (+20% per-class) |

Joined with the Phase 0 profiles (ms per request, time in the idiom's
profile buckets; "static" is that time under app frames weighted by the
frame's static share):

| idiom | Ducien time | Ducien static | Campfire time | Campfire static |
|---|---|---|---|---|
| query: relation and SQL building | 3.09 | 2.69 | 2.69 | 1.25 |
| query: rows to objects | 1.01 | 0.91 | 4.18 | 1.86 |
| query: adapter, connection, logging | 1.10 | 0.97 | 1.44 | 0.74 |
| URL generation | 0.53 | 0.48 | 1.38 | 1.36 |
| I18n | 0.49 | 0.48 | 0.04 | 0 |
| render machinery | 0.23 | 0.13 | 3.25 | 3.13 |
| tag helpers | 0.24 | 0.21 | 2.37 | 1.53 (+0.53) |
| all | 6.94 of 12.97 | 5.88 | 15.84 of 42.0 | 9.87 |

Not all time under a static site is removable: binds, rows and output
stay. Assuming relation building and SQL 85% removable, URL generation 80%,
I18n 90%, render machinery 65%, rows 50%, tag helpers 50% and the adapter
40%, the build could save about 4.2 ms of Ducien's 13.0 (about 32%: near
MRI's 8.1) and about 6.3 ms of Campfire's 42 (15%). Those fractions are
assumptions until each shortcut is measured.

What static analysis does not reach:
- Campfire's largest query item (3.3 ms) is the association preloader
  behind the app's own `Page` wrapper (`@relation.preload_associations`):
  the relation arrives as a constructor argument. The preload set comes from
  literal `includes` elsewhere, so following values through objects would
  reach it.
- Enum `not_*` scopes build an Arel node from captured values
  (`predicate_builder[...]`), counted as dynamic.
- Instrumentation: 15 of 18 per-request events in Ducien and 12 of 18 in
  Campfire have no listener at boot. Rails already skips notifying them;
  only payload building is left (0.25 and 0.47 ms of all instrumentation
  time).

Gaps in the census itself: association reads are matched by name; a chain
split across two locals is counted twice; template call sites report one
line late (pure ignores the negative line offset ActionView passes to
`module_eval`).

Suggested order: query SQL per shape plus rows by model (largest in both
apps), then render machinery and URL generation (Campfire), then I18n and
tag helpers.

### Gate and first measured shortcuts (2026-12-22)

`bench/ibis/gate.py` (see `bench/ibis/README.md`) runs variants of one
binary, or pure against MRI, in alternating rounds and reports whether a
difference beats the run-to-run spread. Baseline at c=1, one worker:

| app | pure | MRI 4.0.10 + YJIT |
|---|---|---|
| Ducien (read mix) | 75.5 req/s, p50 13.8 ms | 122 req/s, p50 8.2 ms |
| Campfire | 24.5 req/s, p50 41.2 ms | 52.5 req/s, p50 19.2 ms |

**Association statement cache (built, measured, removed).** The census
proved 47 of 49 declared association scopes in Ducien and 11 of 11 in
Campfire literal, and a generated boot hook sent their reads to Rails'
statement cache. Pages were identical, but neither app got faster: 1-2
such reads per request, and Rails builds the association scope before it
consults the cache. An apparent +13% came from the on/off switch itself
(`ORUBY_IDIOMS_SKIP` was split per call-site fill; it is now resolved once).

**Ceilings, effect faked in Ruby through a staging boot hook:**

| fake | hit rate | Ducien | Campfire |
|---|---|---|---|
| SQL per shape: reuse the Arel tree and SQL of a relation with equal class and values | 82% / 94% | -2.6% | within noise |
| rows to objects: reuse cast attribute sets; only allocate + init_with_attributes run | 35% / 99% | within noise | within noise |

The SQL fake pays for its key (hashing the where clause in Ruby), so it
bounds less than it seems. The rows fake is clean on Campfire (99% hits)
and gains nothing: building attribute sets and casting is not where the
time is. The Phase 0 "rows to objects, attributes" bucket (4.18 ms) is
association readers, `respond_to?`, attribute reads (`_read_attribute`),
`to_key`/`to_param` and the preloader, none above 0.35 ms; instantiation is
0.12 ms. Like relation building, it is per-call cost spread over many small
Ruby methods: no single prepared shortcut removes it.

pure bugs the gate found (fixed, with tests in `pure/vm_test.go`):
- `super` after a runtime `prepend` re-entered the same method: lookups
  cached on included-module iclasses in a subclass's chain survived the
  prepend (PostgreSQLAdapter#initialize looped once a module was prepended
  to AbstractAdapter). `Method#super_method` looped the same way.
- A Struct's or Data's `#hash` (Go code) was ignored for hash keys and
  `Array#hash`: Struct/Data keys never matched, and Rails' where clauses
  (Arel attribute nodes are Structs) hashed by identity.
- Data lacked `==`, `eql?`, `hash`, `inspect`, `with`, `deconstruct` and
  `deconstruct_keys`; hash patterns (`in {x:}`) failed on any receiver
  (`Hash#__pat_values`, `#__except` were not ported).
- A `Thread` started beside the server broke request handling: with one
  worker, requests were dispatched straight from Go's HTTP goroutines and
  ran on whichever Ruby thread's context was current (Go panic in
  `Rails::Application#env_config`). They now go to the main thread's loop
  while other Ruby threads live (`MrbState.OtherRubyThreads`). `Blocking`
  kept the interpreter inline while the server waited for requests, so a
  thread sleeping longer than 50 ms never ran again; it now hands over at
  the next sleeper's deadline. With a background thread requests cost ~3%.
- `prepend` of a module that a superclass already prepends was skipped
  (MRI prepends it again; only `include` searches superclasses).

**Render and URL ceilings (2026-12-22).** Campfire's render machinery
bucket (3.25 ms) is diffuse like the others: lookup (path set search,
resolver, details keys) about 0.7 ms, partial and template rendering,
`dom_id`, none above 0.21 ms. URL generation (1.38 ms) is concentrated in
the named-route helper and Journey's formatter.

| fake | Ducien | Campfire |
|---|---|---|
| URL per route: the helper's result for equal route, args (`to_param`), options and url_options | +1.4% (-0.3 ms p50) | +8.3% (-2.5 ms p50; base ran low, ~+4-8%) |
| template lookup: the path set's result for equal name, prefixes, partial, details key, locals | within noise | +4.2%, within noise |

A prepared URL formatter per optimized route is the only candidate so far
with a measurable ceiling, and only on Campfire.

### Later

Memory per worker (~250 MB) by sharing code between workers.

**Where pure's time goes (2026-12-22).** The comparison that matters is
MRI's interpreter, not YJIT: at one client YJIT barely helps (Ducien 122
req/s interpreted, 128 with YJIT; Campfire 51.5 and 50.5), and both are
1.6x (Ducien) and 2.1x (Campfire) pure's 75 and 25 req/s.

Per request, counted with `-tags pure_callprof` and `-tags pure_opstat`
(`OpStatDump`), the counts gathered on the interpreter by a staging thread:

| | Ducien | Campfire |
|---|---|---|
| instructions | 370k | 1.46M |
| sends | 95k (36k to bytecode, 58k to Go) | 354k |
| `Proc#call` | 330 | 1,369 |
| pure's own GC (`GC.stat(:time)`) | 0.43 ms | 1.8 ms |

`MOVE`, `RETURN`, the sends and jumps are 60% of the instructions. Calls cost
2.2-2.4x MRI's interpreter (micro loops: plain call 18.5 vs 7.6 ns, yield
62 vs 19, `super(x)` 97 vs 24, a two-key Hash literal 48 vs 11). Multiplying
those gaps by the counts explains only ~0.6 ms of Ducien's ~6.5 ms gap, and
no item tried here (inline `Proc#call`, arithmetic refinement check,
`CallInfo` init) is worth more than 1-3%: the cost is per instruction
everywhere.

Compiled code does not have that cost (`PURE_AOT_BENCH=1 go test -run
TestAOTBenchmarks ./pure`): Fib25 0.48 ms compiled, 6.65 interpreted, 3.89
MRI; DeepDispatch 1.79 / 3.78 / 2.51; Blocks 0.16 / 0.78 / 0.39. But the Ibis
target compiles only the app (`aot_scope: app` is its default): the gate
builds compile Ducien's 679 own files and no gem, and only 0.14% of
Ducien's sends reach compiled methods. Compiling the app alone gives 0%.

`--aot-scope=all` compiles 5,273 files (Rails included; bounded, larger
files stay bytecode): a 556 MB binary, 253 s Go build at 3.8 GB RSS. It boots
but does not work: signed-in pages see `current_user` nil (500), and under
load compiled `Concurrent::Map#each_value` (pool_manager) panics with a Go
nil dereference. On pages without sign-in pure runs 439 req/s and MRI's
interpreter 772 (1.76x).

## Rules for every wave

1. One fixed benchmark gate, set before the wave starts: many users,
   2-5% writes, varied parameters, RSS; time split into Go fast paths,
   calls back into Ruby and plain Ruby; compared with MRI+YJIT on the same
   cores. A change stays only if the gate improves.
2. Two real apps in every evaluation. Fixtures written alongside the
   compiler are not evidence.
3. Don't do: more route-level lowering heuristics, response caches the app
   did not declare, rules for a single app, gem AOT (measured ~3%).

## Risk

Beating YJIT on a real app is not guaranteed. Phase 0 exists to learn that
early. If the answer is no, Ibis is still a useful deployment tool.
