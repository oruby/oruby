# Rails request benchmarks, 2026-12-12

On the three routes where Ibis produced the same response as MRI, cgo ORuby took 1.5–1.9× as long as Ibis, and Ibis took 2.5–5.0× as long as MRI 4.1 with YJIT. The largest opportunity found was in Ibis garbage collection on the HTTP serving path. A full collection builds a free list that the request nursery immediately discards.

## Warm requests

Apple M4, Linux ARM64 under Docker Desktop, two CPUs per container, one sequential client. MRI was 4.1.0-preview1 with YJIT enabled. The cgo ORuby ORB and app-AOT Ibis binaries were rebuilt from the working tree at `4b1f7f6`, including uncommitted changes. Ibis used `CGO_ENABLED=0` and the Go SQLite extension. ORuby used the sqlite3 gem's C extension. Both Go processes used `GOMAXPROCS=2`.

The workload was the repository's Rails 8.1.4.1 blog fixture, using Action Controller, Action View and Active Record with SQLite. Each process seeded a fresh database with 50 posts and 250 comments. Each route had 50 warmups and 300 timed in-process Rack requests. The runtimes ran sequentially in three rotated rounds. Cells are the median of the three round **means**, in microseconds per request. Boot and seed time are excluded. This measures the current fixture and does not isolate the effect of an individual recent change.

| Route | MRI + YJIT | Ibis | cgo ORuby | Ibis / MRI latency |
|---|---:|---:|---:|---:|
| GET /health | 103 | 261 | 393 | 2.53× |
| GET /posts HTML | 1,508 | 7,530 | 12,196 | 4.99× |
| GET /posts.json | 288 | Wrong JSON | 3,354 | — |
| GET /posts/7 HTML | 650 | Stack error | 3,452 | — |
| GET /posts/7.json | 335 | 1,110 | 2,104 | 3.31× |
| PATCH /posts/7.json | 210 | Wrong JSON | 1,266 | — |
| POST /posts.json | 303 | Wrong JSON | 1,368 | — |
| POST comment JSON | 338 | Wrong JSON | 1,733 | — |

The stock Ibis fixture booted and seeded, but all eight routes raised a missing `MonitorMixin::ConditionVariable#wait_while` on macOS. The Ibis measurements above use a temporary copy of the fixture that defines the method, if missing, using the existing body from `gem/stdlib/ruby/monitor.rb`. MRI and cgo ORuby passed the stock fixture. The fixture checks the status and a body fragment before the timed loop. In a separate Linux comparison, the complete health and index HTML bodies matched byte-for-byte across all three engines. Single-post JSON matched after parsing and normalizing the timestamps created by database seeding.

Four Ibis routes returned the expected HTTP status with a quoted Ruby object description in the body. A method-owner probe found that `ActiveRecord::Relation#to_json` resolved to `Object`. The pure JSON gem defines that method directly and its fallback serializes `to_s`. The successful JSON controller explicitly calls `as_json` on the model and comments. The HTML show trace repeatedly entered Active Support's SafeBuffer `gsub` wrapper at `output_safety.rb:183`, which calls `to_str.gsub`. Ibis's `String#to_str` returns the receiver even for a subclass. These provide separate starting points for restoring route coverage.

## Where to optimize Ibis

1. **Avoid building the full-GC free list when the request nursery will discard it.** A separate Linux profile ran the same HTML index through `Rack::Handler::ORuby` over a persistent HTTP connection, after 100 warmups. All 961 timed responses matched MRI's 4,649-byte body. In the 12-second CPU profile, Ibis `FullGC` accounted for 32.2% cumulatively. Every sampled call to it came from the VM loop. The Go background mark worker accounted for another 20.6%. Before/after heap profiles estimated 15.42 GiB of cumulative allocation. Of that, **13.53 GiB** came from the single append rebuilding `gcFree` in `pure/gc.go`, about 14.4 MiB per response. In nursery mode, the same full collection calls `resetNurseryState`, which sets `gcFree` to nil. Object registration in that mode uses `nurseryFree`. Test skipping the rebuild when the nursery is active and verify object survival, long-run heap size, full/minor collection counts and HTML latency. The allocation figure measures churn. The attainable latency improvement still needs an A/B.
2. **Measure VM method-call work after the GC experiment.** In separate Linux in-process profiles of 2,200 requests per route, `vmExecLoop` took 29.2% flat CPU on both HTML index and single-post JSON. Ibis full collection took 14.3% and 13.0% cumulatively. HTML allocated about 1.57 MiB per request and JSON about 273 KiB. Array, hash and string allocation functions accounted for 41.5% of HTML allocation bytes. The HTML VM line profile concentrated samples around the fused MOVE/SEND0 path, receiver/argument setup, ivar access and return handling. An instruction-level profile of hot call sites would help distinguish operand and frame setup from lookup cost. The in-process loop bypasses the Rack server's nursery initialization, which explains why the HTTP profile is important when choosing GC work.
3. **Give SQLite lower priority on this workload.** On Linux the median of two HTML rounds was 7.36 ms using a file and 7.28 ms using an in-memory database. SQLite statement iteration accounted for 1.5% cumulative CPU in the in-process HTML profile. On macOS, the two default Ibis runs measured 6.83–6.94 ms and two cgo-enabled Ibis runs using the native SQLite driver measured 6.91–6.92 ms, with identical HTML. A macOS sample had attributed considerable CPU to SQLite locking, but neither timing control showed a material end-to-end gain.

## Host cross-check and artifacts

Native macOS MRI 4.1.0-preview1 was built without YJIT. With the same fixture, the HTML index measured 3.701 ms on MRI, 6.846 ms on Ibis and 10.773 ms on cgo ORuby. The Linux table provides the matched-platform YJIT comparison. The benchmark used the isolated blog fixture and synthetic data. Ducien was outside this run.

The temporary directory `/tmp/rails-compare.Ka1GwW` holds the staged fixtures, scripts, per-round logs and parity checks. Its `linux` directory contains the Linux logs, CPU profiles and before/after allocator samples. For the HTTP allocation finding, the command in that directory is:

```sh
go tool pprof -alloc_space -base http.before -list='MrbState\).FullGC$' ../ibis-server http.after
```

## Ibis request GC follow-up

Ibis now skips rebuilding the general free-slot list during a full collection when the nursery is active. In a first HTTP A/B, that change alone reduced mean latency from 10.76 to 7.40 ms and p95 from 52.03 to 20.06 ms. With a longer request stream, the handle table still grew. The Rack handler and VM both checked for collection at 131,072 allocations. The VM consistently reached that threshold inside a request, ran a full collection and reset the allocation counter before the Rack handler could run a minor collection.

The Rack handler now checks for a minor collection after restoring the request arena, at half the current full-GC allocation threshold up to the previous 131,072 ceiling. On this fixture that gives the nursery an opportunity to reclaim request objects at 65,536 allocations. Individual large requests can still trigger full collection.

Both changes together were measured against the original behavior using two binaries built from the same frozen working tree. Each process used Linux ARM64, two CPUs, the same seeded SQLite app and a single keep-alive client calling the Ibis Rack server. Every HTML response passed the status and full-body SHA-256 checks against MRI. Each build ran three times, with 100 warmups and 1,000 measured requests per run. Cells are the medians of the three per-run statistics. These HTTP measurements include the Rack handler and client. The earlier three-engine table measures in-process calls.

| GET /posts HTML | Original Ibis | Updated Ibis |
|---|---:|---:|
| Mean latency | 11.80 ms | 6.23 ms |
| p50 | 6.46 ms | 5.80 ms |
| p95 | 56.16 ms | 7.80 ms |
| Sampled Go allocation per request | 16.93 MiB | 0.85 MiB |
| Server peak RSS | 658 MiB | 158 MiB |

Individual p95 values were 54.87–62.55 ms before and 7.48–12.67 ms after. The fixture still uses the temporary monitor compatibility method described above. The A/B scripts, counters and profiles are under `/tmp/ibis-nursery-ab.PJVZSu`.

A separate 2,400-request run counted collections after warmup. The original build ran 224 full and zero minor collections. Its last collection left 30,720,832 handle slots for 68,469 live objects. The updated build ran zero full and 400 minor collections. Its last collection left 209,054 slots for 68,614 live objects. In a 10-second CPU profile on the updated HTTP server, the VM loop accounted for 35.8% flat CPU and minor collection for 3.2% cumulative CPU. VM dispatch is now the largest measured CPU target on this route.

## VM dispatch and Go PGO, 2026-12-13

The warmed HTML index executed about 5,200 qualified constant reads per request. Three VM prototypes broadened the existing register-move/send fusion, cached the slot for a directly stored qualified constant, and combined a lexical constant read with its following qualified read. The slot cache initially looked faster over short runs. Four longer comparisons put median server CPU within 1% of baseline. The fused constant path also had overlapping timings on the quieter rounds. The prototypes stayed in the benchmark directory.

The repeatable build option was Go profile-guided optimization (PGO). A fresh 12-second Linux ARM64 CPU profile captured 2,114 verified HTML responses after warmup. The VM loop accounted for 37.1% of flat CPU. The table compares two Go 1.27.4 app-AOT builds from the same snapshot of the December 13 working tree. The PGO build used the HTML profile. Each route ran in a fresh two-CPU container with 100 warmups, followed by 900 HTML or 1,200 JSON requests per round. Every response matched the MRI reference using the parity rules above. Each cell is the median of four round statistics in milliseconds. Server CPU includes all server threads.

| Route | Build | Mean | p50 | p95 | Server CPU/request |
|---|---|---:|---:|---:|---:|
| HTML index | Default | 5.896 | 5.510 | 7.240 | 6.106 |
| HTML index | PGO | 5.794 | 5.378 | 7.408 | 5.983 |
| Single-post JSON | Default | 1.122 | 0.982 | 1.879 | 1.108 |
| Single-post JSON | PGO | 1.008 | 0.931 | 1.241 | 1.000 |

HTML p50 improved by 2.4% and p95 increased by 2.3%. JSON was excluded from training. A JSON-only repeat with 2,400 requests per round and two rounds per build measured mean latency of 1.022 ms default and 0.990 ms with PGO (3.1% lower). The corresponding p50 values were 0.955 and 0.932 ms, and p95 was 1.135 and 1.096 ms. That smaller gain is a better planning estimate than the four-round JSON mean, which included two slow baseline rounds. The two binaries differed by 28,332 bytes (0.04%). The profile is opt-in and specific to this SQLite fixture. Results for Ducien on PostgreSQL require a separate measurement.

To reproduce the optimized build, set `ORUBY_SRC` to the repository root and run this command from the generated Ibis Go project. A separate build from the saved profile passed 600 mixed requests across health, HTML and JSON.

```sh
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 GOWORK=off go build -p 2 -trimpath \
  -pgo="$ORUBY_SRC/examples/rails-bench/ibis-linux-arm64.pgo" \
  -tags oruby_pure -o rails-ibis ./main
```

Raw VM experiments are under `/tmp/ibis-vm.08uDGV`. The fresh training profile, comparison logs and holdout results are under `/tmp/ibis-pgo.KLxu4P`.

## PGO Ibis versus MRI over HTTP, 2026-12-13

MRI 4.1.0-preview1 with YJIT used Puma 8.1.2 with one request thread. Ibis used the verified PGO build and its Rack server. Both served the Rails 8.1.4.1 blog with identical seed data under Linux ARM64, with a two-CPU limit and one keep-alive client. Requests were timed through receipt of the full body. The client verified every status and body after timing, normalizing seed timestamps for JSON. Each runtime ran in three fresh processes with 300 warmups per route per round, then 600 HTML, 1,000 JSON and 1,000 health measurements. Cells are medians of the round statistics in milliseconds.

| Route | MRI p50 | Ibis p50 | Ibis / MRI p50 | MRI p95 | Ibis p95 |
|---|---:|---:|---:|---:|---:|
| `/posts` | 1.351 | 5.487 | 4.06× | 2.107 | 8.055 |
| `/posts/7.json` | 0.339 | 0.904 | 2.66× | 0.620 | 1.143 |
| `/health` | 0.143 | 0.281 | 1.97× | 0.243 | 0.319 |

Driver and per-round logs are under `/tmp/ibis-mri-http.eti6bU`.

## HTML specialization experiment, 2026-12-13

A temporary copy of the blog compared the original HTML index with two hand-written versions of the code a Rails-aware compiler could emit. All three served full HTTP responses through the Rails controller stack. The Ibis builds used app AOT with the saved PGO profile. MRI used YJIT and Puma. The driver validated the complete body from every request against MRI. Each mode ran in three fresh processes per engine, with 100 warmups and 450 measured requests per round. The table shows medians of round percentiles in milliseconds.

| HTML index implementation | MRI p50 | Ibis p50 | MRI p95 | Ibis p95 |
|---|---:|---:|---:|---:|
| Original Rails view and helpers | 1.395 | 5.157 | 2.292 | 6.386 |
| Fixed markup and parameterized rows, original Active Record iteration and association counts | 0.930 | 3.318 | 1.339 | 4.238 |
| Same renderer, one SQL projection through the Active Record adapter | 0.259 | 0.544 | 0.490 | 0.676 |

The renderer copies a static layout prefix, emits links using the current numeric post ID, escapes each title, pluralizes the count, and appends a static suffix. It bypasses Action View, format negotiation and the original helper calls for this HTML-only experiment. The second variant obtains the 20 rows using the original relation and per-post association counts. The third reads the ID, title and count with one statement:

```sql
SELECT p.id, p.title,
       (SELECT COUNT(*) FROM comments c WHERE c.post_id = p.id)
FROM posts p ORDER BY p.id LIMIT 20
```

Only markup was precomputed. A separate parity run changed a title to contain angle brackets, an ampersand and quotes, and changed comment counts to zero and one. Both specializations matched the original MRI view on that data. The experiment assumes the fixture's routes, numeric IDs, English labels, empty notice and model semantics. The one-query version also changes query timing and Active Record object instantiation. Automatic derivation, guard selection, driver-native SQL and general Rails compatibility remain open. The staged app, driver, modified-data reference and round logs are in `/tmp/ibis-html-static.7cZitv`.
