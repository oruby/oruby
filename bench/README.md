# Rails testing and benchmarking

Generate a disposable Rails blog with the fixture generator adapted from
Roundhouse. Run these commands from the ORuby checkout using MRI with Rails installed.

```sh
scripts/create-blog
cd tmp/rails/blog
bin/rails db:prepare
bin/rails test
bin/rails server
```

The fixture includes articles, nested comments, validations, HTML views, Turbo
broadcasts and seed data. Use the same database and requests for comparisons
between MRI and ORuby runtimes.

Pass another application name to create a separate fixture, or set
`RAILS_NEW_VERSION` to pin an installed Rails version. The generator refuses
to overwrite an existing application. Generated applications live under
`tmp/rails/`, which is ignored by Git.

## Ibis Rails compiler

Ibis specializes each supplied Rails application during its build. The blog is
the immediate development and benchmark target. MRI 4.0.10 + YJIT is the primary
comparison, with other compiler comparisons deferred until Ibis is closer to
completion. See the [Ibis architecture](../docs/ibis_idiomatic_go.md).

Build a staged copy of the shared blog using a current ORuby compiler:

```sh
sh bench/rails/build-blog.sh
```

The helper prepares production SQLite data and assets, runs `oruby build
--target=ibis --ibis-rails` through `orubyc`, and links the generated Go project
with `CGO_ENABLED=0`. It prints the staged app directory, executable, and
semantic snapshot. Set `ORUBYC` to an absolute path to a different compiler.

Run the staged application through the full comparison harness:

```sh
python3 bench/rails/run-blog.py --app /path/to/staged/app \
  --binary /path/to/blog-ibis --compiler "$PWD/bin/orubyc" \
  --workers 1 4 8 --verify
```

This starts MRI+YJIT and the same Ibis executable with native delivery disabled
and enabled. `--verify` exercises browser requests, MRI- and Ibis-issued
sessions, fallback routes, and a temporary comment create/delete through Rails
using native-generated form tokens. Use the disposable staging application.
Each concurrent load client runs in its own Python process and checks the
complete masked response body. Every optimized response must carry the
opt-in diagnostic header `X-Ibis-Native: 1`.

Run both servers from the printed staged app directory with identical runtime
configuration. For example, use `RAILS_ENV=production`, a common signature
key for the disposable fixture, and `DATABASE_URL=sqlite3:<absolute path to
staged app>/storage/production.sqlite3`. Set `CACHE_DATABASE_URL`,
`QUEUE_DATABASE_URL` and `CABLE_DATABASE_URL` to the corresponding staged
production SQLite files as well. Start MRI with YJIT explicitly enabled
(`ruby --yjit -S bundle exec puma -b tcp://127.0.0.1:3000 -t 1:1`) and the Ibis
binary with `PORT=3001 ORUBY_WORKERS=1 ORUBY_EVAL_COMPILER=<absolute path to
orubyc>`. Then run from the ORuby checkout:

```sh
python3 bench/rails/compare.py --mri 3000 --before 3001 \
  --path / --path /articles/1 --mask-csrf
```

Start the optimized binary with `ORUBY_IBIS_FAST=1 ORUBY_IBIS_TRACE=1` and
the same runtime `SECRET_KEY_BASE`. Use `--after` for its port and
`--require-native` to verify native delivery. The client rotates
comparison order, checks masked HTML parity for each request and reports the
median round metrics. Run separate benchmarks for each configured worker count.
Set `--concurrency` to the desired client connection count for multi-worker
tests.

### Initial fallback baseline (2026-12-18)

macOS arm64, Rails 8.1.4.1, MRI 4.0.10 with YJIT enabled, one worker, three
articles and three comments, five rotated rounds of 200 requests per route.
The Ibis binary includes the application's snapshot-driven generated types;
both routes execute through the Rails fallback. Masked response status,
content type and HTML bytes matched the MRI reference.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| `/` p50 (µs) / req/s | 662.5 / 1,295.3 | 1,601.9 / 578.1 | — |
| `/` p95 (µs) | 1,085.2 | 2,795.1 | — |
| `/articles/1` p50 (µs) / req/s | 664.2 / 1,141.5 | 1,593.1 / 582.3 | — |
| `/articles/1` p95 (µs) | 1,202.9 | 2,840.1 | — |

Summary. Keep this verified fallback baseline for subsequent native-route measurements. The idiomatic Go performance gain is still pending on the blog.

### Automatic native blog routes (2026-12-18)

macOS arm64, Rails 8.1.4.1, MRI 4.0.10 + YJIT, production SQLite, three articles
and three comments. Five rotated rounds of 200 requests per connection with
50 warmup requests. The 1W figures are a separate repeat using the same final
executable. Before and After are the same Pure Go binary with native routes
disabled and enabled. Clients use independent processes for 4W and 8W runs.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/` p50 (µs) / req/s | 704.1 / 1,392.7 | 1,666.0 / 564.5 | 111.3 / 9,130.8 |
| 1W `/` p95 (µs) | 860.0 | 2,865.7 | 126.5 |
| 1W `/articles/1` p50 (µs) / req/s | 714.1 / 1,356.4 | 1,605.2 / 594.9 | 116.1 / 8,577.0 |
| 1W `/articles/1` p95 (µs) | 876.2 | 2,648.6 | 133.5 |
| 4W `/` p50 (µs) / req/s | 1,006.1 / 3,706.1 | 2,129.9 / 1,673.4 | 112.4 / 26,775.1 |
| 4W `/` p95 (µs) | 1,449.2 | 3,924.2 | 166.6 |
| 4W `/articles/1` p50 (µs) / req/s | 1,072.3 / 3,494.6 | 2,133.8 / 1,652.8 | 121.5 / 25,553.4 |
| 4W `/articles/1` p95 (µs) | 1,530.5 | 3,846.5 | 189.4 |
| 8W `/` p50 (µs) / req/s | 1,784.6 / 3,868.4 | 3,309.8 / 1,912.4 | 176.6 / 36,978.4 |
| 8W `/` p95 (µs) | 3,262.0 | 6,762.9 | 264.1 |
| 8W `/articles/1` p50 (µs) / req/s | 1,924.1 / 3,652.0 | 3,340.6 / 1,949.0 | 194.6 / 34,352.2 |
| 8W `/articles/1` p95 (µs) | 3,369.9 | 6,525.7 | 297.2 |

Summary. Keep the native lowering. Verified throughput is 6.3–9.6× MRI+YJIT and up to 19.3× the embedded Rails fallback.

Full masked HTML SHA-256 values were identical on every measured request.
The article index and show fingerprints were respectively
`dbf73b82532e859169c777f9c3b8b6d4bea04c14e961cdaaa9bfade8a648af0a` and
`7a43b08bf1420ddd55b1fd74601a7e0894cd69671d3256bfb9a9df8196e43420`.
The native route diagnostic header was present on every optimized response.
The comparison also exposed a Pure SQLite fallback process crash at 8W due to
Ruby GC reflection through the shared Go SQL pool. Explicit GC marking and
Ruby owner references fixed the issue, and the final 8W comparison completed.
The initial Rack POST compatibility issue was fixed by implementing Pure
`Encoding.name_list`. Native-generated CSRF tokens were successfully consumed
by Rails create and delete actions, and MRI-issued sessions worked on the
native route. Native dispatch remains opt-in while the compiler's runtime
invalidation and broader compatibility coverage are developed.


### Expanded native routes and second Rails application (2026-12-18)

MRI 4.0.10 + YJIT, Rails 8.1.4.1 on macOS arm64. Five rotated rounds of
200 measured requests and 50 warmup requests per connection. The same
Pure binary runs with native dispatch disabled (Before) and enabled (After).
Native delivery and complete body parity are checked for every request.
HTML CSRF values are masked. JSON responses match without masking.

The blog uses three articles and three comments in SQLite. Its five native
HTML routes and two native JSON variants are generated from its bytecode
and captured ERB/Jbuilder templates. The root and article index share the
same Rails action; the verification checks both, and the table measures
the root. New/edit GETs use generated forms, while mutations and validation
remain in Rails. The verification creates a temporary article, checks a
validation failure, edits it, verifies HTML and JSON including escaped
content, and deletes it using native-generated tokens. It also checks
comment CRUD, session reuse, unsupported requests and response headers.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/` p50 (µs) / req/s | 675.2 / 1,448.0 | 1,615.0 / 575.9 | 112.6 / 9,096.6 |
| 1W `/articles/1` p50 (µs) / req/s | 670.3 / 1,457.2 | 1,561.7 / 607.1 | 116.5 / 8,718.0 |
| 1W `/articles/new` p50 (µs) / req/s | 474.0 / 2,017.9 | 1,095.2 / 872.4 | 104.7 / 9,489.1 |
| 1W `/articles/1/edit` p50 (µs) / req/s | 510.6 / 1,861.1 | 1,202.6 / 786.5 | 111.6 / 9,164.2 |
| 1W `/articles.json` p50 (µs) / req/s | 409.5 / 2,323.7 | 1,025.9 / 933.1 | 107.2 / 9,319.9 |
| 1W `/articles/1.json` p50 (µs) / req/s | 299.1 / 3,206.6 | 664.6 / 1,456.6 | 88.1 / 11,183.0 |
| 4W `/` p50 (µs) / req/s | 968.7 / 3,450.9 | 2,100.8 / 1,671.0 | 113.8 / 26,635.6 |
| 4W `/articles/1` p50 (µs) / req/s | 1,041.9 / 3,576.0 | 2,083.5 / 1,727.7 | 118.9 / 25,037.2 |
| 4W `/articles/new` p50 (µs) / req/s | 690.2 / 5,374.4 | 1,362.8 / 2,646.3 | 97.9 / 34,786.1 |
| 4W `/articles/1/edit` p50 (µs) / req/s | 766.1 / 4,877.1 | 1,563.8 / 2,275.7 | 101.9 / 32,549.2 |
| 4W `/articles.json` p50 (µs) / req/s | 598.2 / 6,112.2 | 1,243.2 / 2,841.3 | 105.7 / 33,178.9 |
| 4W `/articles/1.json` p50 (µs) / req/s | 432.0 / 8,610.4 | 787.3 / 4,480.8 | 95.8 / 36,346.8 |
| 8W `/` p50 (µs) / req/s | 1,717.6 / 4,016.7 | 3,230.0 / 1,967.6 | 173.9 / 37,063.4 |
| 8W `/articles/1` p50 (µs) / req/s | 1,913.7 / 3,667.6 | 3,288.4 / 1,954.4 | 190.9 / 35,028.7 |
| 8W `/articles/new` p50 (µs) / req/s | 1,326.7 / 5,268.6 | 2,232.7 / 2,887.5 | 144.6 / 47,022.2 |
| 8W `/articles/1/edit` p50 (µs) / req/s | 1,457.6 / 4,773.0 | 2,597.4 / 2,529.7 | 157.7 / 43,235.8 |
| 8W `/articles.json` p50 (µs) / req/s | 1,173.6 / 5,863.2 | 2,063.9 / 3,175.5 | 161.4 / 46,515.1 |
| 8W `/articles/1.json` p50 (µs) / req/s | 836.7 / 8,348.7 | 1,400.3 / 4,606.8 | 147.0 / 52,020.8 |

Summary. Keep the expanded compiler. The original HTML routes retain approximately 6–10× MRI+YJIT throughput, with all measured blog variants achieving 3.5–9.6× MRI+YJIT.

#### Independent PostgreSQL catalog fixture

Create the fixture from the existing blog's Rails boilerplate and locked
gems. PostgreSQL 18.7 and the locally installed MRI pg gem were used.
The catalog has five products and two associations per product, with
filtering/pagination selecting two products on the index. It uses its own
controller actions, models, templates and I18n keys.

```sh
sh bench/rails/create-catalog.sh
# Supply the URL of a disposable PostgreSQL database for this fixture.
IBIS_PRIMARY_DATABASE_URL="$CATALOG_DATABASE_URL" \
  ORUBYC="$PWD/bin/orubyc" sh bench/rails/build-blog.sh tmp/rails/ibis_catalog
python3 bench/rails/run-blog.py \
  --app /path/to/staged/app --binary /path/to/blog-ibis \
  --compiler "$PWD/bin/orubyc" --database-url "$CATALOG_DATABASE_URL" \
  --path / --path /catalog/3 --path /about --workers 1 4 8
```

The build helper runs the migrations and seed data against the supplied
database. PostgreSQL native loaders use direct `pgxpool` queries and scans,
including per-connection prepared statement caching. At 4W and 8W the
macOS MRI reference uses independently booted one-worker Puma processes,
one per load client. This avoids an Objective-C initialization crash in
forked MRI workers using native PostgreSQL/FFI libraries. ORuby runs its
normal single-process worker pool. All requests use the same test data.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/` p50 (µs) / req/s | 807.2 / 1,206.5 | 1,853.5 / 517.8 | 142.5 / 7,115.4 |
| 1W `/catalog/3` p50 (µs) / req/s | 617.8 / 1,557.8 | 1,540.3 / 608.4 | 158.3 / 6,284.1 |
| 1W `/about` p50 (µs) / req/s | 374.6 / 2,585.8 | 875.5 / 1,084.2 | 100.9 / 9,831.1 |
| 4W `/` p50 (µs) / req/s | 1,182.1 / 2,892.7 | 2,314.5 / 1,529.2 | 149.7 / 23,520.8 |
| 4W `/catalog/3` p50 (µs) / req/s | 1,065.4 / 3,149.0 | 2,154.6 / 1,668.6 | 211.5 / 17,386.8 |
| 4W `/about` p50 (µs) / req/s | 505.0 / 6,173.9 | 1,022.2 / 3,429.8 | 94.6 / 35,633.6 |
| 8W `/` p50 (µs) / req/s | 2,515.4 / 2,936.1 | 4,294.4 / 1,727.2 | 227.6 / 32,230.9 |
| 8W `/catalog/3` p50 (µs) / req/s | 2,345.7 / 3,139.2 | 3,972.6 / 1,861.8 | 318.2 / 23,564.8 |
| 8W `/about` p50 (µs) / req/s | 1,105.8 / 6,145.9 | 1,802.7 / 3,672.2 | 161.0 / 44,751.0 |

Summary. Keep the PostgreSQL lowering. The independent application achieves 3.8–11.0× MRI+YJIT throughput with exact masked body parity.

The generated compilation reports are located at
`generated/main/ibis-compilation.json`. The current catalog reports three
native routes, while the blog reports seven native route variants. Both use
the same generic compiler rules. RSS, allocation profiles and production
workload coverage remain to be measured for this phase.
