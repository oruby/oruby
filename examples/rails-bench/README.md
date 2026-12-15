# Rails request benchmark: MRI, ORuby bytecode, ORuby native

A small Rails 8.1 blog (ActiveRecord on SQLite): `Post` has many `Comment`, with
HTML pages (layout, `link_to`, partials, `form_with`) and JSON endpoints for the
CRUD actions. `bench.rb` boots the app, seeds 50 posts with 5 comments each, and
calls the Rack app **in process** (no sockets), so it measures the framework and
the application, not the network.

```sh
# from the repository root
docker build -f examples/rails-bench/Dockerfile --target mri    -t rails-bench:mri .
docker build -f examples/rails-bench/Dockerfile --target compiler -t oruby-compiler:bench .
docker build -f examples/rails-bench/Dockerfile --build-arg ORUBY_COMPILER_IMAGE=oruby-compiler:bench --target orb    -t rails-bench:orb .
docker build -f examples/rails-bench/Dockerfile --build-arg ORUBY_COMPILER_IMAGE=oruby-compiler:bench --target native -t rails-bench:native .

for t in mri orb native; do docker run --rm --tmpfs /data:uid=65532 -e BENCH_N=500 rails-bench:$t; done
```

Without Docker, MRI only: `bundle install && BENCH_N=500 bundle exec ruby bench.rb`.

Endpoints: `GET /health`, `GET /posts` (html and json), `GET /posts/:id` (html and
json), `PATCH /posts/:id.json`, `POST /posts.json`, `POST /posts/:id/comments.json`.
The HTML index lists 20 posts and asks each for its comment count (an N+1 query
pattern, as real pages often have).

## Results (Docker, linux/arm64, N=300, µs per request)

| endpoint | MRI 4.1 | oruby bytecode | native, app only | native, app + gems |
|---|---|---|---|---|
| GET /health | 91 | 441 | 420 | 664 |
| GET /posts (html, 50 posts) | 1320 | 17380 | 16227 | 23954 |
| GET /posts.json | 277 | 4586 | 4784 | 6591 |
| GET /posts/7 (html) | 515 | 4710 | 4910 | 7491 |
| GET /posts/7.json | 290 | 2903 | 2552 | 4331 |
| PATCH /posts/7.json | 178 | 1577 | 1617 | 2644 |
| POST /posts.json | 271 | 1678 | 1569 | 2819 |
| POST comment | 264 | 2047 | 2047 | 3734 |

All four run all 8 endpoints correctly (`--build-arg NATIVE_AOT_SCOPE=all` for the last column).

## Where the time goes (GET /posts html, CPU profile of the request phase, `perf`)

| | bytecode 17.3 ms | native all gems 23.8 ms |
|---|---|---|
| mruby VM executing bytecode | 6.0 | 4.5 |
| mruby GC | 4.2 | 3.7 |
| ivars / hashes / objects in the C core | 3.0 | 3.0 |
| Go glue (aot* call paths, Go gems) | 0.5 | 4.7 |
| Go<->C boundary (cgo) | 0.8 | 3.3 |
| Go allocation/GC | 0.3 | 1.3 |
| other | 2.4 | 3.3 |

Compiling removes only ~1.5 ms of VM time and adds ~8 ms of Go<->C crossing, because
every call into the mruby core (Hash, String, Array, ivars, method lookup, GC) still
crosses cgo. MRI does the whole request in 1.3 ms.

## Profiling

- `BENCH_ONLY="posts (html)"` selects endpoints; `BENCH_PROFILE=/dir` writes a Go CPU
  profile per endpoint (`Kernel.__oruby_cpuprofile`); `BENCH_GC=off|gen|ratio=N`;
  `ORUBY_TRACE_REQUIRE=1` counts requires that search the file system.
- C-level: build the binary unstripped in the build image and run `perf record -D <ms>`
  past boot (needs `--privileged`).

## Work per request: is it crossings or work? (GET /posts html, 2026-11-30)

`BENCH_COUNT=1|alloc|types BENCH_COUNT_EV=call,line BENCH_ONLY="posts (html)"` counts, for one request,
TracePoint events and allocated objects; `probe/*.rb` measure single constructs
(`alloc_*.rb` objects per operation, `time_*.rb` ns per operation; run with MRI and oruby).

| per request | MRI 4.1 | oruby bytecode |
|---|---|---|
| Ruby method calls (`:call`) | 28,530 | 25,610 |
| lines executed (`:line`) | 65,708 | 65,648 |
| allocated objects | 5,972 | 35,871 |
| T_ARRAY / T_STRING / T_HASH | 2,249 / 1,440 / 764 | 13,401 / 6,622 / 3,754 |
| procs + envs (IMEMO in MRI) | 575 | 5,723 + 5,190 |

The two runtimes run the same Ruby, so the 13x is cost per operation, not more work, and 6x more
allocation (GC is 24% of the time). Per construct (probe, ns/op, oruby vs MRI): call 35 vs 22, ivar 41 vs 24,
`h[:a]` 32 vs 24, yield 122 vs 33. The VM core is 1.2-1.7x of MRI; the median over 224 constructs is 2.4x.
The big ratios are library methods: `Object#extend` 74x, `singleton_class` 40x, `unpack1` 33x,
`JSON.generate` 25x, `"x".freeze` 23x, `Integer()` 21x, `Thread.current[]` 20x, `take/drop` 19x,
Monitor/Mutex/Set 15-17x, regexp `match?`/`match`/`scan`/`sub` 7-16x, `Time.now` 13x, `Array#any?` 11x,
`Hash#each_pair` 6x. Most are Ruby shims in `gem/core_ext/ruby` (run by the VM, each block adds
a Proc + Env: 2 objects, MRI 0) or Go-gem callbacks.
Tracing `:c_call` crashes oruby (SIGSEGV after boot), so C-call counts exist for MRI only (36k).

## Step log (bytecode oruby, GET /posts html, µs per request, Docker linux/arm64)

| step | µs/req |
|---|---|
| baseline | 17,380 |
| Procs with a side-table ivar: counting filter in front of the GIV lookup (`mruby_vm_compat.rb`, `giv_compaction`); `kh_get_giv` was 10% of the profile | 15,750 |
| GC allocation-path reclaim slack 1/10 → 1/2 of the heap (`gc_heap_slack`, `ORUBY_GC_SLACK_DIV`): the heap had settled at 1.1x the live set, so a full mark of ~100k live objects ran every ~11k allocations | 11,400 |
| method cache 256 → 4096 entries | no gain, reverted |

Other endpoints after both steps: /health 331, posts.json 3350, posts/7 3292, posts/7.json 2032, PATCH 1217, POST 1368, POST comment 1678.
`perf` after the steps: mrb_vm_exec 37%, mrb_vm_find_method 8%, GC ~3%. A Go-implemented method called from the VM costs
~350 ns (Thread.current 364 ns vs Fiber.current 29 ns), so regexp match?/sub!, Thread.current and the other Go-backed core
methods are the next candidates (about 1.5 ms of the request).

`docker build --target orb-perf` + `docker run --privileged rails-bench:orb-perf /perf.sh` gives the C-level profile.

### Native all-gems vs bytecode after the GC/GIV steps (N=300, µs per request)

| endpoint | bytecode | native, app + gems |
|---|---|---|
| GET /health | 331 | 513 |
| GET /posts (html) | 11362 | 19616 |
| GET /posts.json | 3350 | 5411 |
| GET /posts/7 (html) | 3292 | 5635 |
| GET /posts/7.json | 2032 | 3564 |
| PATCH /posts/7.json | 1217 | 2133 |
| POST /posts.json | 1368 | 2421 |
| POST comment | 1678 | 2966 |

Both gained from the runtime fixes (native 23954 -> 19616 on /posts), but native is still ~1.7x SLOWER than bytecode on every
endpoint, so compiling Rails does not pay yet: the ~8 ms of Go glue and cgo crossing is the remaining difference.

### MRI runs with YJIT here

Rails 8.1 enables YJIT at boot (`config.yjit`), so the MRI column is a JIT number. With
`RubyVM::YJIT.enable` stubbed out, MRI (interpreter only) takes, in µs/req:
/health 130, /posts 3626, /posts.json 592, /posts/7 999, /posts/7.json 575, PATCH 418, POST 468.
YJIT is worth about 2.9x on /posts. Against the interpreter, bytecode oruby is about 3.1x slower on
/posts (11.4 vs 3.6 ms), not 9x; native-all is about 5.4x.

### Cheap bets tried after the GC/GIV steps (no gain)

- Native-all profile (`--target native-perf`, `--build-arg NATIVE_AOT_SCOPE=all NATIVE_LDFLAGS=`): flat. mrb_vm_exec 10.8%,
  mrb_vm_find_method 5.7%, cgo bookkeeping (reentersyscall, exitsyscall, asmcgocall, cgoCheck*, DIT) about 14% in
  small pieces, AOT call glue (aotCall*IC, aotReceiverClass, aotDirect) about 8%. No single item over 2% in Go code.
- `GODEBUG=cgocheck=0` and `dataindependenttiming=0`: no change (19.5 vs 21.5 vs 20.0 ms, noise).
- Caching negative method lookups in mrb_vm_find_method: no change (11.7 vs 11.4 ms). The 7.6% in that function in the
  bytecode profile is the cache probe on hits, not misses. Reverted.
- Remaining ideas are each worth about 1-4%: scoped constant lookup (const_get_path/const_lookup, ~4%), C ports of
  Thread.current / regexp match? / Hash#fetch (~5% together), fewer Proc+Env allocations for block literals.

## Docker build with trained HTML templates

The normal Ibis HTML target, `ibis-html`, enables the guarded association size
lookup for `app/views/posts/index.html.erb`.

```sh
docker build -f examples/rails-bench/Dockerfile --target ibis-html -t rails-bench:ibis-html .
docker run --rm --cpus=2 -e GOMAXPROCS=2 -e BENCH_N=600 \
  -e 'BENCH_ONLY=posts (html)' rails-bench:ibis-html
```

To measure ERB compilation alone, compare `ibis-html-erb` with
`ibis-html-control`. Both images use the same app and Go extensions.

```sh
for target in ibis-html-erb ibis-html-control mri; do
  docker build -f examples/rails-bench/Dockerfile --target "$target" -t "rails-bench:$target" .
done
for target in ibis-html-erb ibis-html-control; do
  docker run --rm --cpus=2 -e GOMAXPROCS=2 -e BENCH_N=500 \
    -e 'BENCH_ONLY=posts (html)' "rails-bench:$target"
done
docker run --rm --cpus=2 -e BENCH_N=500 -e 'BENCH_ONLY=posts (html)' \
  rails-bench:mri bundle exec ruby --yjit bench.rb
```

The builder runs the unchanged index and layout against a disposable SQLite
database. It records the template methods Action View generates, feeds them
back to `orubyc build --target=ibis --ibis-evals`, and links the resulting Go.
It checks which templates the second executable selected and compares response
bytes. A second probe varies the rows, route prefix, and helper implementation.
The final image contains the selected app executable, Rails resolver files,
and a small eval compiler for dynamic Ruby. Set `IBIS_TRACE_COMPILED_ERB=1`
to see each compiled template selected during template definition.

For another app, run `scripts/ibis/build-rails-html.sh OUT TRAIN [orubyc build options]`
from its project directory with its gems available. Supply an absolute output
directory and a training command that accepts two arguments, the executable to
exercise and the file in which to save deterministic responses. Use the same
app path and Rails settings in the builder and runtime. The benchmark's
`train-html.sh` shows a one-route workload. Training covers the templates its
requests exercise. Database reads, helper calls, and their inputs remain live.

### HTML index measurements, 2026-12-13

Linux/arm64 Docker on Apple M4, two CPUs, Rails 8.1.4.1, SQLite, and one
in-process Rack client. Each process warmed the route with 50 requests before
timing 500. The table shows mean milliseconds per request in each process.
The MRI and two Ibis configurations rotated order across rounds. The cgo ORuby
reference ran separately. MRI was 4.1.0-preview1 with YJIT enabled.

| Runtime | Round 1 | Round 2 | Round 3 | Median of means |
| --- | ---: | ---: | ---: | ---: |
| MRI + YJIT | 1.516 | 1.368 | 1.392 | 1.392 |
| Ibis control | 6.756 | 6.819 | 6.783 | 6.783 |
| Ibis with trained index and layout | 6.781 | 6.803 | 6.786 | 6.786 |
| cgo ORuby bytecode | 11.467 | 10.965 | 10.842 | 10.965 |

The compiled templates were selected, and enabling them changed the median
by 3 microseconds, inside the run-to-run variation. MRI and both Ibis images
produced identical bytes for all four test bodies. Replacing the index file
after the build produced the edited HTML and retained the compiled layout.
An Active Record SQL notification trace on MRI counted one posts query and
20 uncached comment-count queries on one warmed index request.

### Batching association counts in an HTML loop

```sh
docker build -f examples/rails-bench/Dockerfile --target ibis-html-counts -t rails-bench:ibis-html-counts .
docker run --rm --cpus=2 -e GOMAXPROCS=2 -e BENCH_N=500 \
  -e 'BENCH_ONLY=posts (html)' rails-bench:ibis-html-counts
docker run --rm -e BENCH_COUNT_SQL=batch -e BENCH_HTML_VERIFY=/tmp/bodies rails-bench:ibis-html-counts
```

The count target stages the ordinary Rails sources and runs
`scripts/ibis/prepare-association-counts.py app/views/posts/index.html.erb`
before training and compiling ERB. An application can opt in a read-only view
where all counts in a render may share one database snapshot. The pass recognizes
a direct association `.size` in a single ERB `.each` loop, either emitted
directly or passed to `pluralize` with a literal label.

For a loaded page of 2–256 persisted owners with integer keys, the pass waits
for the first ordinary Active Record count. On Rails 8.1.4.1 with SQLite, it
recognizes the exact bound foreign-key count in the enabled Rails query cache,
issues a bound grouped count on the same connection, and fills cache entries
for the page. Missing keys get zero. The remaining association readers still
execute. Active Record retains its loaded-target, unsaved-record, zero-count
and query-cache invalidation behavior. Each render observes the grouped counts
as of the first count query. Scoped associations, custom readers, counter caches
and other SQL shapes follow their ordinary paths. A disabled query cache also
uses ordinary counts.

The build checks full HTML against the unmodified view. The SQL probe counts
uncached SELECTs on a warmed request. It expects two for the ordinary index,
21 for the scoped association, and one for the overridden reader and empty
index. The latter two only read the posts table.

In six Linux/arm64 Docker rounds (two CPUs, 50 warm-up requests, 750 timed
in-process requests per round, all six runtime orders), the seeded index gave
the following results. Times are milliseconds per request.

| Runtime | Uncached reads | Median of round means | Range of round means |
| --- | ---: | ---: | ---: |
| MRI 4.1.0-preview1 + YJIT | 21 | 1.418 | 1.354–1.505 |
| Ibis with compiled ERB | 21 | 6.581 | 6.456–6.865 |
| Ibis with compiled ERB and grouped counts | 2 | 6.486 | 6.263–6.920 |

Batching lowered the median by 0.095 ms (1.4%) and won four of six paired
rounds. The overlapping ranges support a clear reduction in SQL work and
leave the end-to-end latency gain uncertain. All six HTML response bodies
matched MRI byte for byte.

### Profiling the 19 cached association counts

Mount a probe in the count image to time one method boundary per process.
Use `PROFILE_KIND=site`, `size`, `calculate`, or `cache`.

```sh
docker run --rm --cpus=2 -e GOMAXPROCS=2 -e 'BENCH_ONLY=posts (html)' \
  -e BENCH_N=202 -e PROFILE_KIND=site \
  -v "$PWD/examples/rails-bench/probe/association_counts.rb:/app/config/initializers/zz_count_probe.rb:ro" \
  rails-bench:ibis-html-counts
```

The report separates the first count, which issues the grouped query, from
the 19 later counts. The times below are inclusive elapsed milliseconds per
page for those 19 calls, using the median of three 200-page measurement
windows on Linux/arm64 Docker. Each boundary was timed in a separate run.

| Boundary | ms/page for later calls |
| --- | ---: |
| Complete template count expression, including association reader | 2.884 |
| CollectionProxy#size | 2.413 |
| Relation#calculate | 1.308 |
| SQLite adapter's cache_sql | 0.383 |

For the seeded fixture, `probe/association_count_lookup.rb` is a diagnostic
initializer that lets the first count run normally, captures the grouped
rows, and reads the remaining counts from a hash on the page relation.
Mount it at the same initializer path **by itself** and use `BENCH_N=500`.
This diagnostic assumes stable associations during the loop and has no
invalidation for mid-render writes, loaded targets, or custom readers.

Across three runs of 500 warmed requests per configuration, with execution
order rotated, median mean latency was 5.908 ms for normal batched Ibis,
2.874 ms with direct lookups, and 1.323 ms for MRI 4.1-preview1 + YJIT.
All three produced byte-identical seeded HTML. The direct lookup saved
3.034 ms per request on this fixture. Production use would need to validate
association state and handle invalidation.

### Profiling Rails link helpers

The seeded index renders 64 anchors per page. Each of 20 rows has a title,
Edit and Delete link. The layout and index contribute four fixed-destination
links. Profile one boundary per process with the following command.
Choose `link_to`, `url_target`, `content_tag` or `named_path`.

```sh
docker run --rm --cpus=2 -e GOMAXPROCS=2 -e 'BENCH_ONLY=posts (html)' \
  -e BENCH_N=200 -e LINK_PROFILE=link_to \
  -v "$PWD/examples/rails-bench/probe/link_to.rb:/app/config/initializers/zz_links.rb:ro" \
  rails-bench:ibis-html-counts
```

The probe times 200 pages after warm-up with a monotonic clock. These are
median per-page totals over three processes per boundary, in milliseconds.
The sampled response body matched the seeded MRI reference in every run.

| Measured method | Ibis, grouped counts | Ibis, diagnostic direct counts | MRI 4.1-preview1 + YJIT |
| --- | ---: | ---: | ---: |
| link_to | 0.908 | 0.897 | 0.251 |
| url_target inside link_to | 0.516 | 0.462 | 0.130 |
| content_tag for anchors | 0.393 | 0.391 | 0.116 |
| Named route helper calls | 0.693 | 0.462 | 0.141 |

The timings overlap. In particular, the title and Delete links each resolve
`post_path` **inside** `link_to`. Edit and the four fixed links evaluate their
named paths **before** entering `link_to`. On grouped-count Ibis, the 40
`post_path` calls took 0.501 ms/page, the 20 `edit_post_path` calls took
0.177 ms, and the four fixed-path calls together took about 0.016 ms.
Building the Delete anchors, which include two Turbo data attributes, took
0.210 ms/page in `content_tag` alone.

A fixture-only experiment reused the title link's resolved path for the
same row's Delete link. Rails still generated both anchors. With direct
diagnostic counts and the timers removed, three alternating pairs of
600-request runs gave median whole-page means of 2.887 ms normally and
2.666 ms with reuse. All six seeded responses sampled before timing
matched MRI. A separate verification on the grouped-count image matched
all six fixture bodies, including the mounted path. Generalizing reuse
requires guards for routing and helper overrides, custom `to_param`, and
changes to URL options between the two calls.

### Guarded per-row route path reuse

The opt-in `ibis-html-paths` Docker target stages the count-optimized app
and Action Pack 8.1.4.1. The build pass recognizes two `link_to` expressions
targeting the same record in one ERB loop. A row-local slot holds the first
formatted route path. On the second link, Journey can return a copy when the
formatter, literal prefix, escaped segment, optional suffix and their supported
encodings match. Route selection, `to_param`, escaping, helper overrides,
mount prefixes and URL options still execute. An `ensure` restores the previous
slot after the pair, including during exceptions and nested rendering.

```sh
for target in ibis-html-counts ibis-html-paths; do
  docker build -f examples/rails-bench/Dockerfile --target "$target" -t "rails-bench:$target" .
done
sh examples/rails-bench/probe/check-row-paths.sh
```

On 2026-12-14 both Ibis images were built from one source snapshot at
`673afc2` including the working-tree Pure VM, GC, collection and string changes.
Each timed Docker process used two CPUs and one Rack client, warmed the route
50 times and timed 600 requests. Values are median round means in milliseconds.
Three rounds per configuration completed without concurrent builds. An initial
round that overlapped a compiler build was discarded and repeated.

| GET /posts configuration | Ordinary routing | Guarded path reuse |
| --- | ---: | ---: |
| Ibis with grouped counts | 6.081 | 6.230 |
| Ibis with diagnostic direct counts | 2.867 | 2.839 |
| MRI 4.1-preview1 + YJIT, ordinary Rails | 1.420 | — |

The normal index had 20 path hits per page and two uncached SQL reads. The
six existing verification bodies and the three mid-row changes (slug, named
helper, and trailing slash) matched MRI. The slug and custom helper produced
zero hits. The trailing slash used the matching base path and changed the final
href. On the grouped-count workload the pass cost 0.149 ms/page. It stays
experimental; the earlier diagnostic also bypassed route dispatch and measured
a larger saving.

### Compiling the Rails tag helper

The opt-in `ibis-html-tags` Docker target adds Action View's original
`tag_helper.rb` to the grouped-count build. In an app-scoped build, list
individual gem paths from the ORB under `compiler.aot_gem_files` in
`oruby.yml`. The resolver checks each path and rejects conflicts with
`aot_vm_files`. This experiment compiles Rails' implementation of the
tag builder. It still constructs the Turbo attributes on each call.

On 2026-12-14, three rotated rounds per image used two Docker CPUs, one
client, 50 warm-ups and 600 timed requests per process. The Delete column
comes from separate instrumented runs, each covering 4,000 Delete anchors
across 200 pages. All times are milliseconds per page. Parentheses give the
range of the three run means.

| Configuration | GET /posts, median (range) | Delete content_tag, median (range) |
| --- | ---: | ---: |
| Ibis, grouped counts | 5.948 (5.944–6.077) | 0.196 (0.193–0.201) |
| Ibis, grouped counts + tag helper AOT | 6.133 (5.921–6.515) | 0.257 (0.256–0.259) |
| MRI 4.1-preview1 + YJIT, ordinary Rails | 1.363 (1.332–1.369) | 0.063 (0.056–0.064) |

The full-page ranges overlap, but the Delete anchors consistently cost
more with the helper compiled. The normal index and a variant with a
changed Turbo method, custom confirmation and an overridden
`prefix_tag_option` matched MRI byte for byte on both Ibis images.
The variant exercised quotes, angle brackets and ampersands on all 20 links.
To reproduce it, mount `examples/rails-bench/probe/tag_attributes.rb` as
`/app/config/initializers/zz_tag_attributes.rb` and set `BENCH_BODY` to a
writable path for comparison. The tag target also compares all six existing
HTML fixtures during the Docker build.

### Guarded lookup of batched association counts

The opt-in `ibis-html-count-lookup` Docker target uses the Rails 8.1.4.1
SQLite count pass with `prepare-association-counts.py --lookup`. Each
rendered loop gets a fresh plan. The first grouped count records the SQL,
model, table, foreign key, bind type and connection that produced it.
Later rows call the application’s association reader and Rails’ ordinary
`size`. For a synchronous `count(:all)` on the same model with only a
matching foreign-key equality, the calculation can look up the bound SQL
in the live Rails query cache before rebuilding the aggregate query.
Rails emits its cache-hit notification. A cache miss follows the ordinary
calculation. Loaded collections, unsaved records, and the zero-count
loaded-state transition continue through the association code.

From the repository root, build and verify the candidate with the same
seeded SQLite app used for the grouped-count and MRI references.

```sh
for target in ibis-html-counts ibis-html-count-lookup mri; do
  docker build -f examples/rails-bench/Dockerfile --target "$target" -t "rails-bench:$target" .
done
sh examples/rails-bench/probe/check-count-lookup.sh
```

The build compares six HTML responses with the grouped-count control and
checks uncached SELECT counts. The separate probe compares full responses
with MRI and counts cache hits. On a 20-row page it expects 19 hits. A write
or explicit cache clear at row two yields zero hits. Loading the second
row’s association, replacing its reader, scoping its count, or disabling
the cache around its size call yields 18. Building an unsaved comment
retains all 19 hits and adds the unsaved record to the rendered count.

On 2026-12-14 the two Ibis images were built together from a frozen copy
of the working tree at `19b2d4d`. Each timed Docker process used two CPUs
and one in-process Rack client, warmed `GET /posts` 50 times and timed 600
requests. Six rounds covered all runtime orders. Times are milliseconds
per request, summarized across process means.

| Runtime | Median | Range |
| --- | ---: | ---: |
| Ibis with grouped counts | 6.511 | 6.166–7.210 |
| Ibis with guarded lookup | 6.088 | 5.726–11.860 |
| MRI 4.1.0-preview1 + YJIT, ordinary Rails | 1.420 | 1.351–1.440 |

The candidate had lower latency in five of six rounds. The median fell
0.423 ms (6.5%). The 11.860 ms candidate run is included. This guarded
implementation preserves the association and relation calls leading up
to the aggregate query. The earlier 51% diagnostic bypassed those calls.

### Positive association sizes

The fixture’s `ibis-html` target inherits `ibis-html-size-lookup` and uses
`prepare-association-counts.py --size-lookup` on the posts index.
After the first grouped count, the render plan keeps the bound SQL cache
keys for the page. The application still calls its association reader and
the proxy’s `size`. At the collection association, the fast path accepts
an untouched, unloaded has-many association with an empty target, the
captured reflection and an eligible owner key. It checks the current
scope, default scopes, counter cache, association methods, connection and
Rails query cache. Only a live positive integer count can return early.
The cache hit emits a Rails SQL notification. On a miss the existing
calculation-level optimization is still available to Rails.

The experiment targets stock Rails 8.1.4.1 association and SQLite query
construction. Build `ibis-html`, `ibis-html-count-lookup`, and
`mri` with the fixture Dockerfile. To check response parity and actual hits:

```sh
sh examples/rails-bench/probe/check-count-lookup.sh rails-bench:mri rails-bench:ibis-html size
```

The probe checks eleven scenarios, including a scoped count and a custom
`count_records` method. On the zero-count row it asserts the association
was unloaded just before the count and loaded immediately afterward.

Six Linux/arm64 Docker rounds covered all three runtime orders, with two
CPUs, one Rack client, 50 warm-up requests and 600 timed requests per
process. Both Ibis builds used the frozen runtime source from the preceding
paired experiment. Each number below summarizes full-page process means
in milliseconds, with profiling disabled.

| GET /posts | Median | Range |
| --- | ---: | ---: |
| Ibis, calculation-level lookup | 5.680 | 5.609–5.975 |
| Ibis, positive size lookup | 4.089 | 4.038–4.629 |
| MRI 4.1-preview1 + YJIT | 1.380 | 1.368–1.467 |

The earlier return saved 1.591 ms per page (28.0%) and won all six
rounds. The normal page made two uncached reads and took the size shortcut
19 times. Its median time remained 2.96 times the MRI reference.
