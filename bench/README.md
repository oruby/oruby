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
At this benchmark the catalog had five products and two associations per
product, with filtering/pagination selecting two products on the index.
The fixture has since gained a supplier association and request-driven
queries, measured in the next section.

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


### Rails SQL capture, query parameters and belongs-to joins (2026-12-18)

Primary SQL now comes from the initialized application's ActiveRecord adapter
at build time. Ibis derives the typed projection and relation operations from
the controller bytecode and view usage, then Rails compiles the projection
with its bind-aware Arel visitor. Each captured query is keyed by its
structural fingerprint. Synthetic compile-time inputs are replaced by
positional runtime input references. No application records are captured.

The extended catalog includes a nonnullable supplier association, two
has-many associations and two new dynamic routes. Its search route has a
category filter, multi-column order, limit and offset. Its filter route
uses two typed where predicates. Both use a joined supplier projection
and correlated association counts. All four database-backed native routes
report `sql_source: rails` in their compilation reports. The static about
route is also compiled.

The parity harness validates multiple input values, empty pages, SQL-looking
input as a bound string, noncanonical integer coercion, duplicate and
nested keys, missing keys, and extra parameters. Unexpected request shapes
run through Rails. Both SQLite and PostgreSQL fixtures pass the 15 query
parity scenarios and every measured native request.

```sh
sh bench/rails/create-catalog.sh ibis_catalog_queries
# Use the default SQLite stage, or set IBIS_PRIMARY_DATABASE_URL to a
# disposable PostgreSQL database and pass that URL to run-blog.py.
ORUBYC="$PWD/bin/orubyc" sh bench/rails/build-blog.sh tmp/rails/ibis_catalog_queries
python3 bench/rails/run-blog.py \
  --app /path/to/staged/app --binary /path/to/blog-ibis \
  --compiler "$PWD/bin/orubyc" --workers 1 4 8 --verify-catalog \
  --path / --path '/catalog/search?category=book&limit=2&offset=1' \
  --path '/catalog/filter?category=book&price=900' --path /catalog/3
```

The measurements use five rotated rounds of 200 requests plus 50 warmup
requests per connection, MRI 4.0.10 + YJIT, Rails 8.1.4.1, and the same
disposable data on macOS arm64. Before uses the Ruby fallback of the same
binary. The PostgreSQL comparison uses independently booted MRI Puma
processes for concurrent workers on macOS for the previously documented
fork compatibility issue.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W SQLite `/` p50 (µs) / req/s | 626.7 / 1,535.8 | 1,717.3 / 546.8 | 120.8 / 8,208.2 |
| 1W SQLite `/catalog/search?category=book&limit=2&offset=1` p50 (µs) / req/s | 669.1 / 1,423.7 | 1,812.5 / 524.6 | 124.9 / 7,880.6 |
| 1W SQLite `/catalog/filter?category=book&price=900` p50 (µs) / req/s | 613.0 / 1,358.7 | 1,659.6 / 572.5 | 106.5 / 9,484.9 |
| 1W SQLite `/catalog/3` p50 (µs) / req/s | 553.5 / 1,735.0 | 1,554.7 / 615.4 | 114.4 / 8,897.3 |

Summary. Keep the SQLite lowering. The joined and filtered routes achieve 5.1–7.0× MRI+YJIT at 1W with SQL captured from Rails.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W PostgreSQL `/` p50 (µs) / req/s | 909.7 / 1,077.1 | 2,084.4 / 461.4 | 129.7 / 7,045.3 |
| 1W PostgreSQL `/catalog/search?category=book&limit=2&offset=1` p50 (µs) / req/s | 994.8 / 992.4 | 2,156.9 / 447.4 | 136.0 / 6,923.6 |
| 1W PostgreSQL `/catalog/filter?category=book&price=900` p50 (µs) / req/s | 910.9 / 1,062.5 | 2,005.1 / 480.4 | 139.6 / 7,336.3 |
| 1W PostgreSQL `/catalog/3` p50 (µs) / req/s | 695.8 / 1,377.7 | 1,734.0 / 550.8 | 159.8 / 6,254.2 |
| 4W PostgreSQL `/` p50 (µs) / req/s | 1,290.6 / 2,779.4 | 2,542.1 / 1,428.9 | 154.9 / 22,817.9 |
| 4W PostgreSQL `/catalog/search?category=book&limit=2&offset=1` p50 (µs) / req/s | 1,393.7 / 2,569.9 | 2,651.4 / 1,379.4 | 156.0 / 22,755.9 |
| 4W PostgreSQL `/catalog/filter?category=book&price=900` p50 (µs) / req/s | 1,342.6 / 2,573.9 | 2,527.0 / 1,431.1 | 147.9 / 24,115.5 |
| 4W PostgreSQL `/catalog/3` p50 (µs) / req/s | 1,166.0 / 3,137.4 | 2,304.7 / 1,582.5 | 209.5 / 17,856.8 |
| 8W PostgreSQL `/` p50 (µs) / req/s | 2,721.2 / 2,877.9 | 4,562.4 / 1,623.4 | 228.1 / 32,110.3 |
| 8W PostgreSQL `/catalog/search?category=book&limit=2&offset=1` p50 (µs) / req/s | 2,811.0 / 2,714.5 | 4,770.1 / 1,554.6 | 232.8 / 31,814.0 |
| 8W PostgreSQL `/catalog/filter?category=book&price=900` p50 (µs) / req/s | 2,852.3 / 2,526.8 | 4,522.1 / 1,641.4 | 219.0 / 33,639.2 |
| 8W PostgreSQL `/catalog/3` p50 (µs) / req/s | 2,502.5 / 2,920.1 | 4,185.7 / 1,788.0 | 314.2 / 23,962.8 |

Summary. Keep the PostgreSQL lowering. The expanded query workload achieves 4.5–13.3× MRI+YJIT throughput with exact masked body parity.

#### Shared blog regression

The blog retains all seven native variants, with six database-backed
variants using Rails SQL capture and the new form requiring no query.
The verification also repeats the previous browser, JSON, session, CRUD
and validation parity checks.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/` p50 (µs) / req/s | 702.6 / 1,391.4 | 1,712.3 / 550.3 | 114.3 / 9,098.6 |
| 1W `/articles/1` p50 (µs) / req/s | 690.9 / 1,400.1 | 1,677.4 / 559.4 | 114.7 / 8,602.7 |
| 1W `/articles/new` p50 (µs) / req/s | 497.8 / 1,926.3 | 1,160.6 / 821.8 | 101.8 / 9,994.5 |
| 1W `/articles/1/edit` p50 (µs) / req/s | 528.7 / 1,785.0 | 1,288.7 / 734.5 | 106.8 / 9,638.4 |
| 1W `/articles.json` p50 (µs) / req/s | 420.9 / 2,228.6 | 1,092.9 / 885.5 | 111.7 / 8,979.6 |
| 1W `/articles/1.json` p50 (µs) / req/s | 305.6 / 3,093.3 | 702.9 / 1,375.5 | 98.7 / 9,768.0 |
| 4W `/` p50 (µs) / req/s | 997.2 / 3,165.3 | 2,110.4 / 1,666.4 | 112.1 / 26,895.8 |
| 4W `/articles/1` p50 (µs) / req/s | 1,040.6 / 2,865.2 | 2,099.5 / 1,697.1 | 119.6 / 26,558.8 |
| 4W `/articles/new` p50 (µs) / req/s | 720.7 / 5,006.8 | 1,392.1 / 2,572.3 | 98.6 / 33,447.7 |
| 4W `/articles/1/edit` p50 (µs) / req/s | 752.1 / 4,887.2 | 1,574.5 / 2,249.1 | 103.0 / 32,375.6 |
| 4W `/articles.json` p50 (µs) / req/s | 599.9 / 5,863.6 | 1,292.9 / 2,690.1 | 106.2 / 31,337.6 |
| 4W `/articles/1.json` p50 (µs) / req/s | 432.9 / 8,686.0 | 799.2 / 4,558.5 | 97.5 / 36,196.2 |
| 8W `/` p50 (µs) / req/s | 1,709.5 / 4,042.0 | 3,262.0 / 1,974.9 | 176.8 / 36,999.9 |
| 8W `/articles/1` p50 (µs) / req/s | 1,870.8 / 3,752.4 | 3,265.0 / 1,982.9 | 192.4 / 34,909.0 |
| 8W `/articles/new` p50 (µs) / req/s | 1,270.2 / 5,451.8 | 2,153.6 / 3,072.2 | 142.6 / 47,650.5 |
| 8W `/articles/1/edit` p50 (µs) / req/s | 1,433.4 / 4,887.4 | 2,481.5 / 2,710.1 | 159.3 / 43,354.9 |
| 8W `/articles.json` p50 (µs) / req/s | 1,123.0 / 6,083.1 | 2,048.6 / 3,029.8 | 160.6 / 46,666.6 |
| 8W `/articles/1.json` p50 (µs) / req/s | 836.1 / 7,637.0 | 1,273.1 / 5,085.9 | 145.6 / 52,423.2 |

Summary. Keep Rails SQL capture. The original HTML index and show remain approximately 6–10× MRI+YJIT. All blog variants achieve 3.2–9.3× MRI+YJIT.

#### Isolated SQL capture A/B

For this comparison only, Before is the same native compiler and runtime
generated from the same snapshot without captured SQL templates. After
uses Rails' captured primary statements. Both binaries serve native routes,
use the same staged blog database and are checked against MRI+YJIT. The
`--before-native-binary` option enables this type of comparison.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/` p50 (µs) / req/s | 679.1 / 1,423.5 | 117.6 / 8,968.6 | 91.0 / 10,963.8 |
| 1W `/articles/1.json` p50 (µs) / req/s | 263.9 / 3,609.9 | 72.2 / 13,689.7 | 71.7 / 13,842.2 |
| 8W `/` p50 (µs) / req/s | 1,657.8 / 4,036.6 | 177.8 / 36,641.9 | 177.0 / 36,683.5 |
| 8W `/articles/1.json` p50 (µs) / req/s | 792.4 / 8,826.0 | 150.2 / 51,201.9 | 149.4 / 51,417.5 |

Summary. Keep Rails SQL capture. Both 8W routes retain the native throughput within 0.5% in this interleaved comparison.

### Build-time ActionView helper capture

The catalog fixture now includes application-defined HTML and string helpers
(`catalog_badge` and `catalog_label`), standard `content_tag`, and a
request-dependent helper on a separate fallback route. The previous catalog
query measurements used the earlier fixture. Both current database builds
compile five native routes. The snapshot contains six distinct captured
helper templates, with escaped argument slots and literal fragments derived
from the initialized application's resolved ActionView methods. Generated
helpers write to the page buffer. A constant call is folded into literal HTML.
The verifier checks escaped input and the request-dependent fallback. The
shared blog compiles seven variants with eight distinct helper templates,
including Rails' behavior for a nil link label.

The measurement setup is the same five interleaved rounds and MRI+YJIT
reference as above. Before is the Ruby fallback of the same binary.
All measured responses matched the reference after token masking and every
measured After response used a native route.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W SQLite `/` p50 (µs) / req/s | 619.7 / 1,548.9 | 1,678.4 / 562.7 | 115.4 / 8,644.0 |
| 1W SQLite `/catalog/search?category=book&limit=2&offset=1` p50 (µs) / req/s | 695.4 / 1,333.2 | 1,759.9 / 539.9 | 116.5 / 8,554.9 |
| 1W SQLite `/catalog/filter?category=book&price=900` p50 (µs) / req/s | 593.4 / 1,362.5 | 1,606.0 / 583.7 | 109.7 / 9,314.7 |
| 1W SQLite `/catalog/3` p50 (µs) / req/s | 524.4 / 1,803.9 | 1,501.9 / 623.3 | 86.5 / 11,450.8 |

Summary. Keep helper capture. The expanded SQLite catalog reaches 5.6–6.8× MRI+YJIT throughput at 1W.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W PostgreSQL `/` p50 (µs) / req/s | 873.3 / 1,094.7 | 2,019.9 / 471.8 | 147.0 / 6,899.3 |
| 1W PostgreSQL `/catalog/search?category=book&limit=2&offset=1` p50 (µs) / req/s | 932.8 / 1,022.8 | 2,120.1 / 446.7 | 132.3 / 6,926.2 |
| 1W PostgreSQL `/catalog/filter?category=book&price=900` p50 (µs) / req/s | 899.5 / 1,029.5 | 1,975.7 / 468.8 | 123.8 / 7,624.1 |
| 1W PostgreSQL `/catalog/3` p50 (µs) / req/s | 696.0 / 1,392.2 | 1,672.0 / 558.6 | 161.5 / 6,181.5 |
| 4W PostgreSQL `/` p50 (µs) / req/s | 1,458.5 / 2,290.2 | 2,871.4 / 1,207.4 | 157.5 / 22,456.4 |
| 4W PostgreSQL `/catalog/search?category=book&limit=2&offset=1` p50 (µs) / req/s | 1,648.4 / 2,075.3 | 3,183.1 / 1,111.8 | 159.0 / 21,902.9 |
| 4W PostgreSQL `/catalog/filter?category=book&price=900` p50 (µs) / req/s | 1,598.7 / 2,096.1 | 2,914.0 / 1,233.2 | 156.7 / 22,652.5 |
| 4W PostgreSQL `/catalog/3` p50 (µs) / req/s | 1,405.9 / 2,436.2 | 2,761.5 / 1,313.0 | 235.4 / 15,452.7 |
| 8W PostgreSQL `/` p50 (µs) / req/s | 2,892.9 / 2,483.2 | 5,009.9 / 1,472.9 | 242.4 / 29,937.7 |
| 8W PostgreSQL `/catalog/search?category=book&limit=2&offset=1` p50 (µs) / req/s | 3,093.7 / 2,295.2 | 5,528.8 / 1,342.4 | 246.8 / 29,725.0 |
| 8W PostgreSQL `/catalog/filter?category=book&price=900` p50 (µs) / req/s | 3,007.2 / 2,433.3 | 4,995.6 / 1,492.3 | 230.0 / 31,759.4 |
| 8W PostgreSQL `/catalog/3` p50 (µs) / req/s | 2,846.4 / 2,558.5 | 4,503.6 / 1,677.4 | 329.2 / 22,334.2 |

Summary. Keep helper capture. The expanded PostgreSQL catalog reaches 4.4–13.1× MRI+YJIT throughput across the measured routes and worker counts.

#### Shared blog with captured helpers

The verification repeats the earlier browser/session, CRUD, JSON and form
checks and verifies the nil link label against MRI.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/` p50 (µs) / req/s | 713.5 / 1,358.7 | 1,764.8 / 529.0 | 90.6 / 10,951.7 |
| 1W `/articles/1` p50 (µs) / req/s | 695.4 / 1,359.5 | 1,702.4 / 545.4 | 100.2 / 9,879.7 |
| 1W `/articles/new` p50 (µs) / req/s | 486.6 / 1,887.4 | 1,176.2 / 807.6 | 98.0 / 10,496.5 |
| 1W `/articles/1/edit` p50 (µs) / req/s | 515.7 / 1,824.8 | 1,292.0 / 722.6 | 79.5 / 12,509.0 |
| 1W `/articles.json` p50 (µs) / req/s | 427.7 / 2,206.1 | 1,097.1 / 852.2 | 86.2 / 11,593.8 |
| 1W `/articles/1.json` p50 (µs) / req/s | 271.3 / 3,507.7 | 694.6 / 1,380.0 | 73.0 / 13,546.6 |
| 4W `/` p50 (µs) / req/s | 1,096.4 / 3,333.4 | 2,356.0 / 1,501.4 | 112.2 / 26,542.7 |
| 4W `/articles/1` p50 (µs) / req/s | 1,419.3 / 2,321.7 | 2,829.9 / 1,215.8 | 124.7 / 23,500.8 |
| 4W `/articles/new` p50 (µs) / req/s | 743.2 / 5,000.4 | 1,386.7 / 2,528.9 | 98.5 / 34,173.4 |
| 4W `/articles/1/edit` p50 (µs) / req/s | 838.1 / 4,407.7 | 1,662.0 / 2,137.9 | 105.5 / 30,620.8 |
| 4W `/articles.json` p50 (µs) / req/s | 659.0 / 5,651.6 | 1,357.4 / 2,664.1 | 108.5 / 32,096.2 |
| 4W `/articles/1.json` p50 (µs) / req/s | 455.7 / 8,097.8 | 810.4 / 4,123.5 | 98.2 / 36,620.6 |
| 8W `/` p50 (µs) / req/s | 1,897.1 / 3,567.3 | 3,517.9 / 1,860.6 | 180.9 / 35,604.9 |
| 8W `/articles/1` p50 (µs) / req/s | 2,046.6 / 3,510.4 | 3,461.0 / 1,882.9 | 242.6 / 27,055.7 |
| 8W `/articles/new` p50 (µs) / req/s | 1,311.4 / 5,322.4 | 2,229.4 / 2,837.6 | 147.3 / 46,607.7 |
| 8W `/articles/1/edit` p50 (µs) / req/s | 1,654.3 / 4,303.8 | 2,553.5 / 2,668.1 | 159.8 / 42,749.7 |
| 8W `/articles.json` p50 (µs) / req/s | 1,280.7 / 5,531.6 | 2,342.9 / 2,909.8 | 169.3 / 44,485.0 |
| 8W `/articles/1.json` p50 (µs) / req/s | 887.6 / 7,100.6 | 1,480.1 / 4,610.0 | 149.3 / 49,008.8 |

Summary. Keep helper capture. The compiled blog variants achieve 3.9–10.1× MRI+YJIT throughput. The 8W HTML show result is below the previous separate run.

#### Isolated helper capture A/B

Both binaries use captured Rails SQL and the same staged blog database.
Before uses the earlier native helper implementations and After uses
captured ActionView helper templates. Both variants serve native routes
and match the MRI reference on every measured response.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/` p50 (µs) / req/s | 816.8 / 980.7 | 113.2 / 8,933.5 | 90.7 / 11,001.4 |
| 1W `/articles/1` p50 (µs) / req/s | 724.2 / 1,306.8 | 124.5 / 8,348.9 | 99.8 / 9,893.1 |
| 8W `/` p50 (µs) / req/s | 2,050.2 / 3,235.1 | 189.3 / 29,192.2 | 188.1 / 32,524.1 |
| 8W `/articles/1` p50 (µs) / req/s | 1,996.7 / 3,531.6 | 195.1 / 34,508.3 | 194.6 / 34,084.9 |

Summary. Keep helper capture. Throughput improves 18.5–23.1% at 1W and 11.4% for the 8W index, while 8W show throughput declines 1.2%. The p95 latency of both 8W routes increases slightly.

### Authenticated native routes and session-bound SQL

The next catalog fixture adds a protected members page with a verified
session-key before-action and `where(category: "book", member_id: session[:member_id])`.
The two test logins select different member IDs and records. A real Rails
POST login supplies an encrypted Rails session, a signed cookie and a
preference cookie. The benchmark forwards all three cookies on every
request. The same session remains valid on the other compiled pages.

The verifier compares two users' page bodies with MRI, verifies isolation
of their records and rejects request-parameter overrides of the session ID.
It exercises missing, tampered, quoted and duplicate session cookies,
multiple unrelated cookies, flash, native CSRF token use in Rails POST
requests, and logout. Unsupported session states execute the original
Rails route. The compiled path preserves the original session cookie.

Reproduce with the current catalog generator, then the build recipe above
for SQLite or PostgreSQL. The `--catalog-login` option performs login and
adds the three cookies to all timed requests. Use `--path / --path
/catalog/members --path /catalog/3 --workers 1 4 8 --verify-catalog`.
The measurements use five interleaved rounds, MRI 4.0.10 + YJIT and the
Ruby fallback of the same Ibis binary as ORuby Before. All measured
responses have exact masked SHA-256 parity and all After requests are native.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W SQLite `/` p50 (µs) / req/s | 732.9 / 934.7 | 1,926.1 / 389.3 | 123.6 / 7,761.3 |
| 1W SQLite `/catalog/members` p50 (µs) / req/s | 673.8 / 1,413.3 | 1,742.5 / 531.5 | 127.0 / 7,779.5 |

Summary. Keep. The protected SQLite route with per-member SQL achieves 5.5× MRI+YJIT throughput at 1W.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W PostgreSQL `/` p50 (µs) / req/s | 924.7 / 1,053.2 | 2,068.2 / 458.0 | 139.9 / 6,616.8 |
| 1W PostgreSQL `/catalog/members` p50 (µs) / req/s | 929.9 / 1,045.0 | 2,076.9 / 449.0 | 147.2 / 6,689.5 |
| 1W PostgreSQL `/catalog/3` p50 (µs) / req/s | 754.3 / 1,272.8 | 1,824.0 / 498.2 | 162.2 / 5,737.6 |
| 4W PostgreSQL `/` p50 (µs) / req/s | 1,443.5 / 2,519.9 | 2,741.7 / 1,271.1 | 165.3 / 21,527.6 |
| 4W PostgreSQL `/catalog/members` p50 (µs) / req/s | 1,525.2 / 2,327.4 | 2,760.6 / 1,280.8 | 155.1 / 22,327.5 |
| 4W PostgreSQL `/catalog/3` p50 (µs) / req/s | 1,288.3 / 2,908.2 | 2,370.9 / 1,525.4 | 218.8 / 16,950.9 |
| 8W PostgreSQL `/` p50 (µs) / req/s | 2,871.0 / 2,715.3 | 5,004.3 / 1,483.4 | 272.0 / 26,598.3 |
| 8W PostgreSQL `/catalog/members` p50 (µs) / req/s | 2,986.3 / 2,558.3 | 5,188.8 / 1,419.1 | 246.4 / 29,710.6 |
| 8W PostgreSQL `/catalog/3` p50 (µs) / req/s | 2,688.0 / 2,771.1 | 4,579.8 / 1,607.4 | 329.6 / 22,545.9 |

Summary. Keep. The authenticated PostgreSQL route reaches 11.6× MRI+YJIT throughput at 8W, while retaining exact member-specific response parity.

#### Shared blog regression after session-bound queries

All seven existing native variants remain compiled. The browser verifier
exercises Rails-issued sessions with extra cookies, native CSRF tokens,
CRUD, forms, JSON and the nil link label. A representative final interleaved
comparison uses the same build with the Ruby fallback as Before.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/` p50 (µs) / req/s | 693.1 / 1,397.3 | 1,692.4 / 555.4 | 110.6 / 9,080.1 |
| 1W `/articles/1` p50 (µs) / req/s | 683.0 / 1,408.6 | 1,629.6 / 576.9 | 115.3 / 8,689.4 |
| 1W `/articles/1.json` p50 (µs) / req/s | 301.4 / 3,160.7 | 679.1 / 1,413.4 | 102.5 / 9,804.2 |
| 8W `/` p50 (µs) / req/s | 1,767.9 / 3,911.6 | 3,402.2 / 1,871.8 | 175.3 / 37,338.0 |
| 8W `/articles/1` p50 (µs) / req/s | 1,886.2 / 3,659.1 | 3,496.4 / 1,867.8 | 196.4 / 34,134.2 |
| 8W `/articles/1.json` p50 (µs) / req/s | 855.9 / 7,892.5 | 1,352.5 / 4,855.4 | 146.4 / 51,983.1 |

Summary. Keep. Compared with the earlier SQL-capture benchmark, 8W index, article show and JSON show remain within approximately 2.3% of their original native throughput. Every response matched MRI.

#### Isolated native session regression A/B

A separate same-app comparison uses the previous helper-capture native
binary as Before and the session-aware native binary as After. Both use
the same staged blog database, workers, request workload and MRI+YJIT
reference. This controls for changes in the fixture and the machine's
performance between separate runs.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/` p50 (µs) / req/s | 646.5 / 1,490.9 | 99.3 / 9,817.2 | 91.8 / 10,781.3 |
| 1W `/articles/1` p50 (µs) / req/s | 652.0 / 1,486.1 | 117.2 / 8,650.5 | 102.5 / 9,751.6 |
| 1W `/articles/1.json` p50 (µs) / req/s | 262.8 / 3,615.3 | 75.8 / 12,994.0 | 75.9 / 13,038.3 |
| 8W `/` p50 (µs) / req/s | 1,720.5 / 3,874.1 | 178.2 / 36,487.6 | 177.9 / 36,221.9 |
| 8W `/articles/1` p50 (µs) / req/s | 2,171.2 / 3,145.6 | 195.7 / 32,264.9 | 195.5 / 34,413.2 |
| 8W `/articles/1.json` p50 (µs) / req/s | 862.3 / 7,988.4 | 148.9 / 50,613.8 | 152.4 / 49,026.0 |

Summary. Keep. The apparent 1W slowdown between separate runs does not reproduce in the native A/B. The 8W results range from −3.1% to +6.7%, with identical body parity.

A same-binary SQLite catalog comparison at 1W isolates the cookie cost.
Seven rotated rounds of 1,000 requests and 100 warmups compare the same
HTML body. All responses are native. The anonymous index measures 113.4 µs
p50 and 8,825.8 req/s. The same index with the encrypted session measures
115.1 µs and 8,698.4 req/s. With all three cookies it measures 116.2 µs and
8,482.2 req/s. The protected query with three cookies measures 116.2 µs and
8,606.6 req/s. The observed cookie cost is about 3 µs in this workload.

### Named ActiveRecord scopes

The current catalog fixture expresses its root, search, filtered and
member-specific queries as named scope chains. It also adds an available
books route using the new literal boolean predicate and an intentionally
runtime-dependent scope that stays on the Rails path. Seven native routes
are compiled. The five existing PostgreSQL query statements and positional
bind recipes are identical to the direct-relation version, and the new
available route adds one statement with a boolean bind.

Ibis reads the actual scope lambda from Rails' initialized method wrapper,
proves its supported bytecode, and invokes that scope inside the build-time
Rails relation compiler. The generated handlers continue to use typed
runtime parameter and session bindings. The verifier exercises dynamic
query values, multiple authenticated cookies, member isolation, the boolean
scope's exclusion of an inactive record, and the dynamic scope fallback.

The following runs use `--catalog-login --verify-catalog` with the current
catalog fixture. All timed requests include the three Rails-issued cookies.
Before is the Ruby fallback of the same binary. Every measured body matches
MRI 4.0.10 + YJIT after token masking, and every After response is native.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W SQLite `/` p50 (µs) / req/s | 630.6 / 1,514.3 | 1,728.0 / 546.5 | 130.1 / 7,652.6 |
| 1W SQLite `/catalog/search?category=book&limit=2&offset=1` p50 (µs) / req/s | 658.9 / 1,422.4 | 1,817.8 / 521.0 | 127.4 / 7,701.6 |
| 1W SQLite `/catalog/filter?category=book&price=900` p50 (µs) / req/s | 620.2 / 1,526.9 | 1,671.5 / 565.7 | 114.6 / 8,954.8 |
| 1W SQLite `/catalog/available` p50 (µs) / req/s | 689.8 / 1,365.2 | 1,940.0 / 482.3 | 130.5 / 7,539.3 |
| 1W SQLite `/catalog/members` p50 (µs) / req/s | 651.6 / 1,461.8 | 1,809.9 / 521.5 | 129.8 / 7,542.1 |

Summary. Keep. Named-scope routes achieve 5.1–5.9× MRI+YJIT on SQLite at 1W.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W PostgreSQL `/` p50 (µs) / req/s | 934.4 / 1,046.3 | 2,105.8 / 456.0 | 132.2 / 7,034.9 |
| 1W PostgreSQL `/catalog/search?category=book&limit=2&offset=1` p50 (µs) / req/s | 986.9 / 980.7 | 2,199.9 / 435.0 | 139.4 / 6,957.9 |
| 1W PostgreSQL `/catalog/filter?category=book&price=900` p50 (µs) / req/s | 936.3 / 1,043.3 | 2,053.6 / 470.8 | 131.1 / 6,958.4 |
| 1W PostgreSQL `/catalog/available` p50 (µs) / req/s | 1,004.8 / 963.5 | 2,294.9 / 420.4 | 133.2 / 6,854.9 |
| 1W PostgreSQL `/catalog/members` p50 (µs) / req/s | 938.4 / 1,035.8 | 2,130.8 / 446.6 | 132.9 / 6,882.5 |
| 4W PostgreSQL `/` p50 (µs) / req/s | 1,354.9 / 2,435.1 | 2,680.7 / 1,335.5 | 162.9 / 21,935.5 |
| 4W PostgreSQL `/catalog/search?category=book&limit=2&offset=1` p50 (µs) / req/s | 1,445.4 / 2,425.3 | 2,827.4 / 1,299.2 | 162.5 / 22,118.1 |
| 4W PostgreSQL `/catalog/filter?category=book&price=900` p50 (µs) / req/s | 1,443.2 / 2,563.3 | 2,655.5 / 1,381.7 | 152.8 / 23,431.2 |
| 4W PostgreSQL `/catalog/available` p50 (µs) / req/s | 1,463.7 / 2,272.0 | 2,982.2 / 1,207.4 | 162.9 / 21,692.3 |
| 4W PostgreSQL `/catalog/members` p50 (µs) / req/s | 1,384.6 / 2,758.3 | 2,753.3 / 1,305.0 | 158.2 / 22,524.5 |
| 8W PostgreSQL `/` p50 (µs) / req/s | 3,029.5 / 2,548.3 | 5,238.6 / 1,431.9 | 251.0 / 29,057.5 |
| 8W PostgreSQL `/catalog/search?category=book&limit=2&offset=1` p50 (µs) / req/s | 3,146.9 / 2,353.0 | 5,253.8 / 1,421.7 | 241.5 / 29,157.9 |
| 8W PostgreSQL `/catalog/filter?category=book&price=900` p50 (µs) / req/s | 2,928.2 / 2,652.9 | 5,043.3 / 1,472.1 | 238.2 / 30,504.4 |
| 8W PostgreSQL `/catalog/available` p50 (µs) / req/s | 3,220.8 / 2,394.1 | 5,527.1 / 1,341.9 | 252.3 / 28,560.4 |
| 8W PostgreSQL `/catalog/members` p50 (µs) / req/s | 3,328.8 / 2,306.4 | 5,687.5 / 1,228.9 | 256.2 / 27,779.4 |

Summary. Keep. Named-scope routes achieve 6.6–12.4× MRI+YJIT on PostgreSQL across the measured worker counts.

#### Isolated scope compilation A/B

Before is the earlier native direct-query binary. After uses captured
named scopes. Both run against the same current catalog PostgreSQL database
and authenticated request workload. Their generated SQL statements and
bind recipes for these routes are identical.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/search?category=book&limit=2&offset=1` p50 (µs) / req/s | 915.9 / 816.1 | 125.5 / 7,912.3 | 124.6 / 7,986.8 |
| 1W `/catalog/members` p50 (µs) / req/s | 854.0 / 1,136.3 | 123.2 / 8,087.6 | 123.0 / 8,113.9 |
| 8W `/catalog/search?category=book&limit=2&offset=1` p50 (µs) / req/s | 3,090.9 / 2,498.7 | 239.4 / 30,531.4 | 240.5 / 30,603.2 |
| 8W `/catalog/members` p50 (µs) / req/s | 3,013.7 / 2,574.2 | 235.9 / 30,407.7 | 236.7 / 31,127.8 |

Summary. Keep. The named-scope paths retain native throughput in the controlled A/B, with changes from +0.2% to +2.4% across the four measurements.

#### Shared blog regression

All seven existing blog route variants still compile. The verifier repeats
browser and cookie interoperability, CRUD, CSRF and JSON checks. Before is
the Ruby fallback.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/` p50 (µs) / req/s | 712.3 / 1,336.0 | 1,744.2 / 534.8 | 114.5 / 8,872.7 |
| 1W `/articles/1` p50 (µs) / req/s | 697.0 / 1,386.0 | 1,653.3 / 568.1 | 121.6 / 8,361.6 |
| 1W `/articles/1.json` p50 (µs) / req/s | 310.8 / 3,063.2 | 705.0 / 1,343.2 | 101.3 / 9,899.5 |
| 8W `/` p50 (µs) / req/s | 1,759.8 / 3,866.6 | 3,407.8 / 1,900.9 | 179.0 / 36,170.5 |
| 8W `/articles/1` p50 (µs) / req/s | 2,031.0 / 3,247.8 | 3,389.8 / 1,913.9 | 205.8 / 32,006.6 |
| 8W `/articles/1.json` p50 (µs) / req/s | 862.1 / 8,227.1 | 1,463.4 / 4,626.5 | 146.8 / 51,804.2 |

Summary. Keep. The existing blog continues to deliver exact body parity and native execution for every measured response.

### Automatic PostgreSQL association batching

The catalog fixture now includes a collection page that renders both review
and offer records for each product. The generator queues the parent and
independent child statements together for primary-key lookups, and batches
multiple child queries after a collection's parent IDs are known. Typed
projections, captured Rails SQL and association ordering are preserved.
The compilation report identifies three queued statements on the show route
and two on the collection route. SQLite continues using prepared statements.

The comparison uses the same current PostgreSQL catalog and data, with the
previous generated native loader as Before and the batched native loader
as After. All three Rails login cookies are sent on every timed request.
The verification covers the existing session, CSRF, filtering and scope
checks, plus empty collections, childless records and missing parents.
An additional disposable PostgreSQL integration check exercises canceled
contexts, errors when draining a batch and subsequent connection reuse.
All timed responses have identical masked SHA-256 parity and use native Go.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W PostgreSQL `/catalog/3` p50 (µs) / req/s | 737.5 / 1,283.1 | 165.8 / 6,039.5 | 121.9 / 8,160.3 |
| 1W PostgreSQL `/catalog/details?category=book` p50 (µs) / req/s | 843.5 / 1,159.3 | 174.7 / 5,725.9 | 150.8 / 6,565.4 |
| 1W PostgreSQL `/` p50 (µs) / req/s | 812.4 / 1,201.2 | 126.7 / 7,870.4 | 125.4 / 7,950.3 |
| 4W PostgreSQL `/catalog/3` p50 (µs) / req/s | 1,171.8 / 3,236.6 | 219.4 / 16,873.5 | 153.9 / 23,297.3 |
| 4W PostgreSQL `/catalog/details?category=book` p50 (µs) / req/s | 1,489.5 / 2,311.2 | 232.9 / 15,745.8 | 202.7 / 17,991.8 |
| 4W PostgreSQL `/` p50 (µs) / req/s | 1,397.8 / 2,713.6 | 160.2 / 22,280.6 | 160.6 / 22,195.0 |
| 8W PostgreSQL `/catalog/3` p50 (µs) / req/s | 2,491.6 / 3,115.6 | 325.0 / 23,089.2 | 231.9 / 31,430.8 |
| 8W PostgreSQL `/catalog/details?category=book` p50 (µs) / req/s | 2,989.0 / 2,484.7 | 339.4 / 22,099.4 | 289.5 / 25,795.8 |
| 8W PostgreSQL `/` p50 (µs) / req/s | 2,931.9 / 2,659.3 | 230.6 / 31,204.5 | 232.7 / 31,636.3 |

Summary. Keep. Detail throughput improves 35–38% and collection throughput improves 14–17% over the previous native loader. The single-query control remains within 1.4% across worker counts.

#### SQLite compatibility

Before is the Ruby fallback of the same SQLite binary. The expanded
catalog verifier passes on both database adapters.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W SQLite `/catalog/3` p50 (µs) / req/s | 588.3 / 1,631.7 | 1,584.1 / 595.7 | 114.8 / 8,822.3 |
| 1W SQLite `/catalog/details?category=book` p50 (µs) / req/s | 710.3 / 1,364.1 | 1,943.5 / 486.6 | 138.3 / 7,198.0 |

Summary. Keep. The SQLite detail and collection routes achieve 5.4× and 5.3× MRI+YJIT throughput, with exact response parity.

#### Shared blog regression

All seven native variants remain compiled. Before is the Ruby fallback of
the same binary. Browser sessions, native form tokens, CRUD, JSON and masked
body parity all pass.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/` p50 (µs) / req/s | 684.5 / 1,422.1 | 1,654.6 / 568.4 | 113.5 / 8,951.9 |
| 1W `/articles/1` p50 (µs) / req/s | 692.6 / 1,386.0 | 1,605.7 / 590.2 | 117.0 / 8,574.7 |
| 1W `/articles/1.json` p50 (µs) / req/s | 295.9 / 3,183.5 | 670.2 / 1,435.2 | 98.3 / 10,111.9 |
| 8W `/` p50 (µs) / req/s | 1,793.4 / 3,817.8 | 3,277.4 / 1,955.4 | 175.3 / 37,096.8 |
| 8W `/articles/1` p50 (µs) / req/s | 1,887.9 / 3,701.6 | 3,263.9 / 1,984.8 | 191.4 / 35,338.4 |
| 8W `/articles/1.json` p50 (µs) / req/s | 852.5 / 8,425.8 | 1,341.5 / 4,607.3 | 147.3 / 51,844.9 |

Summary. Keep. The shared blog retains its native throughput and exact response body parity.

#### Single-statement fusion experiment

A disposable PostgreSQL loader experiment wrapped the captured primary-key
query in a CTE and used lateral child aggregation into typed column arrays.
The same catalog data, including absent and childless parent records,
produced identical typed records. The 1-worker median of repeated Go
microbenchmark runs took 33.1 µs per batched load and 38.8 µs per fused load.
At eight concurrent benchmark workers, aggregate time per operation was
9.0 µs for batching and 9.8 µs for fusion. The array-aggregation experiment
added database work. Native batching preserves separate
typed result sets with one network round trip.


### Signed-cookie request context and scoped resource lookup (2026-12-19)

The catalog now exercises the Rails authentication generator idiom using
`RequestIdentity`, `LoginRecord` and `Account`, including a delegate and an
additional request-local attribute. Login and logout execute in Rails and
create/delete live session records. Three routes compile from the captured
controller callback chain, signed-cookie configuration, resolved model
schema, actual Rails SQL and ERB. The account-scoped collection and resource
lookup bind the authenticated account ID, and the resource lookup also binds
the route ID. The profile only reads the context and renders its view.

The PostgreSQL production fixture lowered 11 route variants. Verification
compares masked response bodies to MRI, requires native delivery for supported
requests, and tests two accounts, missing/tampered/duplicate/quoted cookies,
query overrides, unauthorized resource IDs, CSRF interoperability, flash,
and replay of a signed cookie after deletion of its session record.

On macOS ARM64, Ruby 4.0.10 + YJIT, 120 samples per worker, 30 warmup requests,
three interleaved rounds. At 4W/8W MRI uses independent single-worker Puma
processes. First comparison uses the same binary with native dispatch disabled
for ORuby Before, and initial native request-context generation for ORuby After.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/signed-members` p50 (µs) / req/s | 1,080.0 / 907.0 | 2,572.4 / 368.1 | 166.3 / 5,662.6 |
| 1W `/catalog/signed-profile` p50 (µs) / req/s | 497.4 / 1,885.3 | 1,178.1 / 817.9 | 115.1 / 8,699.3 |
| 1W `/catalog/signed-items/3` p50 (µs) / req/s | 876.6 / 1,095.0 | 2,127.0 / 450.2 | 193.0 / 5,178.5 |
| 4W `/catalog/signed-members` p50 (µs) / req/s | 1,743.5 / 1,805.9 | 3,306.0 / 1,101.4 | 207.3 / 17,891.1 |
| 4W `/catalog/signed-profile` p50 (µs) / req/s | 832.1 / 4,416.8 | 1,541.0 / 2,382.4 | 144.3 / 24,036.2 |
| 4W `/catalog/signed-items/3` p50 (µs) / req/s | 1,546.0 / 2,484.6 | 2,981.8 / 1,206.9 | 255.6 / 14,550.1 |
| 8W `/catalog/signed-members` p50 (µs) / req/s | 3,696.7 / 1,876.9 | 6,163.2 / 1,230.9 | 303.7 / 24,490.3 |
| 8W `/catalog/signed-profile` p50 (µs) / req/s | 2,138.8 / 3,643.1 | 3,498.9 / 2,085.9 | 224.5 / 32,902.8 |
| 8W `/catalog/signed-items/3` p50 (µs) / req/s | 3,586.9 / 2,120.0 | 5,802.8 / 1,277.5 | 395.3 / 18,755.1 |

Summary — progress. Keep. All three authenticated routes retained exact masked HTML parity and MRI median latency was 4.3–12.2× native latency.

The next comparison isolates batching of the independent child queries after a
scoped parent lookup succeeds. Both binaries use native authenticated routes.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/signed-items/3` p50 (µs) / req/s | 900.7 / 906.0 | 191.2 / 5,205.1 | 173.9 / 5,732.3 |
| 1W `/catalog/signed-members` p50 (µs) / req/s | 981.9 / 846.8 | 156.5 / 6,389.7 | 155.9 / 6,416.7 |
| 1W `/catalog/signed-profile` p50 (µs) / req/s | 491.4 / 1,938.0 | 113.5 / 8,855.8 | 114.0 / 8,805.0 |
| 4W `/catalog/signed-items/3` p50 (µs) / req/s | 1,716.7 / 1,942.3 | 268.3 / 13,836.5 | 233.8 / 15,865.1 |
| 4W `/catalog/signed-members` p50 (µs) / req/s | 1,769.9 / 1,904.8 | 200.8 / 18,020.2 | 200.4 / 18,049.0 |
| 4W `/catalog/signed-profile` p50 (µs) / req/s | 833.8 / 4,541.0 | 144.3 / 24,861.2 | 141.3 / 24,776.1 |
| 8W `/catalog/signed-items/3` p50 (µs) / req/s | 3,111.9 / 2,297.0 | 382.7 / 19,837.4 | 331.0 / 22,693.5 |
| 8W `/catalog/signed-members` p50 (µs) / req/s | 3,662.8 / 1,853.7 | 289.6 / 25,527.9 | 290.4 / 25,557.2 |
| 8W `/catalog/signed-profile` p50 (µs) / req/s | 1,838.9 / 4,188.6 | 209.7 / 35,163.4 | 209.7 / 35,154.7 |

Summary — progress. Keep. Scoped detail latency improved 9–14% versus serial child loads, with the other two authenticated routes within normal measurement variance.

The previous native compiler (before signed-cookie context lowering) was also
compared with the new compiler on the same PostgreSQL fixture and common routes.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/members` p50 (µs) / req/s | 825.0 / 1,160.8 | 125.3 / 7,981.2 | 128.0 / 7,798.3 |
| 1W `/about` p50 (µs) / req/s | 351.3 / 2,639.4 | 77.8 / 12,675.8 | 78.3 / 12,665.9 |
| 1W `/catalog/6` p50 (µs) / req/s | 652.1 / 1,474.6 | 121.0 / 8,232.9 | 120.8 / 8,249.8 |
| 8W `/catalog/members` p50 (µs) / req/s | 2,928.2 / 2,570.7 | 232.3 / 30,847.7 | 229.9 / 31,287.1 |
| 8W `/about` p50 (µs) / req/s | 1,398.5 / 5,270.2 | 149.0 / 47,915.6 | 151.9 / 46,947.3 |
| 8W `/catalog/6` p50 (µs) / req/s | 2,466.6 / 3,060.0 | 227.2 / 32,357.4 | 226.0 / 32,417.9 |

Summary — prior native gains preserved. Keep. Median latency was within 2.2% of the previous compiler on these established routes.


The SQLite build also generated 11 route variants. End-to-end comparison was
blocked by a reproducible SIGBUS in the existing `ncruces/go-sqlite3-wasm/v6`
driver (`sqlite3Get8byte`) during the fallback root-page query. The previous
pre-authentication SQLite binary reproduced the same fault on the same
database, which passed SQLite integrity checking. SQLite authenticated-route
parity remains unverified.

### Authenticated query composition (2026-12-20)

Ibis now combines the captured Rails session lookup and current-account
relation query in one PostgreSQL statement. The resource and detailed
collection projections use ordered typed child arrays, including nullable
columns, without multiplying parent rows. The count-only collection also
uses one statement. The compiler captures additional ordering columns
when needed by the combined query. Small, statically paginated collections
use the initial 32-parent eligibility threshold.

The updated disposable catalog has 12 native route variants, including
three fused routes. It includes a signed detailed collection, a childless
resource, a nullable child field, two reviews and two offers on one
resource, and a signed-in account without any products. Checks cover
native dispatch, exact masked SHA-256 parity, empty collections, child
multiplicity, cookie tampering, cross-account access and live revocation.

The comparison uses the previous native compiler (b78b27d) and the new
compiler built from the same updated fixture. Both use the same live
PostgreSQL database. MRI 4.0.10 runs with YJIT. At 4W and 8W MRI uses
independent single-worker Puma processes. macOS ARM64, 160 samples per
worker, 40 warmup requests and three interleaved rounds.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/signed-items/3` p50 (µs) / req/s | 881.2 / 1,081.4 | 176.0 / 5,695.3 | 133.0 / 7,499.8 |
| 1W `/catalog/signed-items/6` p50 (µs) / req/s | 799.7 / 1,220.2 | 171.4 / 5,852.0 | 130.0 / 7,665.3 |
| 1W `/catalog/signed-details` p50 (µs) / req/s | 932.2 / 1,031.1 | 181.4 / 5,535.3 | 143.6 / 6,939.1 |
| 1W `/catalog/signed-members` p50 (µs) / req/s | 981.0 / 963.7 | 156.2 / 6,354.6 | 134.9 / 7,353.0 |
| 1W `/catalog/signed-profile` p50 (µs) / req/s | 493.4 / 1,926.2 | 114.6 / 8,740.2 | 114.3 / 8,734.3 |
| 1W `/catalog/6` p50 (µs) / req/s | 645.6 / 1,496.1 | 119.4 / 8,358.6 | 119.4 / 8,362.9 |
| 1W `/about` p50 (µs) / req/s | 345.4 / 2,700.7 | 76.5 / 12,973.6 | 76.6 / 13,028.4 |
| 4W `/catalog/signed-items/3` p50 (µs) / req/s | 1,595.2 / 2,329.6 | 231.9 / 15,885.3 | 172.5 / 20,951.1 |
| 4W `/catalog/signed-items/6` p50 (µs) / req/s | 1,500.9 / 2,490.6 | 227.2 / 16,382.9 | 168.4 / 21,292.7 |
| 4W `/catalog/signed-details` p50 (µs) / req/s | 1,729.1 / 2,214.4 | 237.9 / 15,545.0 | 185.2 / 19,624.2 |
| 4W `/catalog/signed-members` p50 (µs) / req/s | 1,860.1 / 2,018.7 | 205.0 / 17,591.7 | 174.2 / 20,477.2 |
| 4W `/catalog/signed-profile` p50 (µs) / req/s | 851.8 / 4,337.3 | 143.2 / 24,153.6 | 146.1 / 24,148.7 |
| 4W `/catalog/6` p50 (µs) / req/s | 1,117.9 / 3,371.4 | 148.6 / 23,470.6 | 152.5 / 23,232.6 |
| 4W `/about` p50 (µs) / req/s | 541.3 / 6,827.2 | 92.9 / 34,609.3 | 94.2 / 34,535.2 |
| 8W `/catalog/signed-items/3` p50 (µs) / req/s | 3,211.1 / 2,350.5 | 332.2 / 22,384.7 | 251.8 / 28,972.3 |
| 8W `/catalog/signed-items/6` p50 (µs) / req/s | 2,967.8 / 2,611.9 | 331.5 / 22,669.6 | 238.2 / 30,911.1 |
| 8W `/catalog/signed-details` p50 (µs) / req/s | 3,484.9 / 2,053.7 | 344.3 / 21,725.2 | 267.9 / 27,713.0 |
| 8W `/catalog/signed-members` p50 (µs) / req/s | 3,574.9 / 2,074.9 | 294.2 / 25,286.6 | 254.8 / 28,870.1 |
| 8W `/catalog/signed-profile` p50 (µs) / req/s | 1,877.3 / 4,157.0 | 207.7 / 35,256.3 | 208.4 / 35,690.3 |
| 8W `/catalog/6` p50 (µs) / req/s | 2,533.6 / 3,033.4 | 222.9 / 33,293.7 | 222.0 / 33,232.7 |
| 8W `/about` p50 (µs) / req/s | 1,066.6 / 6,555.9 | 148.3 / 48,982.8 | 145.8 / 50,550.6 |

Summary — progress. Keep. Fused routes reduced median latency by 14–28% and increased throughput by 14–36% versus the previous native compiler, while the existing profile, public detail and static routes were within 2.7% in median latency.

### Ordered request-context lookups and authorization (2026-12-20)

The catalog now has organization and project lookups through verified
`CurrentAttributes` setters. The organization/project list uses a
current-account-scoped organization lookup, a project lookup and an
explicit ownership equality guard. The alternate project list derives its
organization from the project's belongs-to association and checks the
authenticated account. The overview has an empty action and renders both
context records. All three routes compile from actual callback bytecode,
schema and Rails SQL.

The production fixture has 15 native route variants. The verification
checks multiple path parameters, cross-account and cross-organization
access, missing records, noncanonical route IDs, empty projects, query
overrides, signed-cookie revocation and live organization ownership
transfer with the original valid login cookies. The transfer is reversed
before timing. All checked responses match MRI after CSRF masking.

The first native implementation executes proved context loaders and guards
in callback order. The next implementation composes those lookups and
guards into one prepared statement for the warmed request. The former
requires five database executions for the organization/project items list,
four for the association-derived project list and three for the overview.
The latter requires one each. Both were built from the same fixture and
run against the same PostgreSQL database.

macOS ARM64, MRI 4.0.10 + YJIT, 160 samples per worker, 40 warmup requests
and three interleaved rounds. At 4W and 8W MRI runs independent
single-worker Puma processes. ORuby Before uses serial context lookups
with the existing action association batches. ORuby After uses SQL
composition.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/organizations/1/projects/1/items` p50 (µs) / req/s | 1,113.6 / 863.4 | 233.3 / 4,282.4 | 155.2 / 6,406.4 |
| 1W `/catalog/projects/1/items` p50 (µs) / req/s | 1,091.0 / 879.5 | 206.2 / 4,809.3 | 154.0 / 6,468.1 |
| 1W `/catalog/organizations/1/projects/1/overview` p50 (µs) / req/s | 638.5 / 1,507.0 | 159.4 / 6,288.3 | 117.9 / 8,494.5 |
| 1W `/catalog/signed-items/3` p50 (µs) / req/s | 878.8 / 1,094.5 | 134.2 / 7,387.7 | 132.9 / 7,506.1 |
| 1W `/catalog/signed-details` p50 (µs) / req/s | 946.2 / 1,016.7 | 145.0 / 6,868.3 | 144.4 / 6,870.6 |
| 1W `/catalog/signed-members` p50 (µs) / req/s | 971.3 / 987.2 | 134.7 / 7,374.1 | 135.1 / 7,389.0 |
| 1W `/about` p50 (µs) / req/s | 347.0 / 2,722.4 | 76.6 / 12,948.2 | 77.7 / 12,793.7 |
| 4W `/catalog/organizations/1/projects/1/items` p50 (µs) / req/s | 2,041.8 / 1,686.8 | 313.7 / 12,036.1 | 198.2 / 18,018.3 |
| 4W `/catalog/projects/1/items` p50 (µs) / req/s | 2,184.0 / 1,666.5 | 279.6 / 13,232.0 | 196.3 / 18,047.6 |
| 4W `/catalog/organizations/1/projects/1/overview` p50 (µs) / req/s | 1,107.2 / 3,329.7 | 221.2 / 16,803.4 | 149.9 / 23,444.2 |
| 4W `/catalog/signed-items/3` p50 (µs) / req/s | 1,563.8 / 2,442.4 | 171.7 / 20,705.4 | 169.7 / 20,974.9 |
| 4W `/catalog/signed-details` p50 (µs) / req/s | 1,817.4 / 2,092.6 | 180.9 / 19,790.6 | 182.5 / 19,631.8 |
| 4W `/catalog/signed-members` p50 (µs) / req/s | 1,817.0 / 1,960.4 | 170.2 / 21,231.4 | 171.3 / 20,904.0 |
| 4W `/about` p50 (µs) / req/s | 532.0 / 6,963.2 | 92.0 / 35,336.6 | 93.5 / 34,063.9 |
| 8W `/catalog/organizations/1/projects/1/items` p50 (µs) / req/s | 3,896.3 / 1,882.1 | 453.4 / 16,714.2 | 288.8 / 25,710.1 |
| 8W `/catalog/projects/1/items` p50 (µs) / req/s | 3,879.9 / 1,918.7 | 404.8 / 18,639.3 | 292.6 / 25,149.5 |
| 8W `/catalog/organizations/1/projects/1/overview` p50 (µs) / req/s | 2,432.9 / 3,066.0 | 332.9 / 22,248.1 | 224.5 / 32,996.4 |
| 8W `/catalog/signed-items/3` p50 (µs) / req/s | 3,354.6 / 2,248.9 | 251.9 / 29,451.0 | 248.2 / 29,516.0 |
| 8W `/catalog/signed-details` p50 (µs) / req/s | 3,477.0 / 2,180.5 | 264.3 / 27,720.7 | 265.5 / 27,536.3 |
| 8W `/catalog/signed-members` p50 (µs) / req/s | 3,765.7 / 2,056.4 | 256.0 / 28,579.4 | 257.1 / 28,419.5 |
| 8W `/about` p50 (µs) / req/s | 1,311.9 / 5,445.9 | 152.3 / 46,312.7 | 153.6 / 46,522.8 |

Summary — progress. Keep. The three new context routes reduced median latency by 25–37% versus the serial native context compiler and increased throughput by 34–54%. Their median latencies are 5.4–13.5× faster than MRI with YJIT.

### Membership existence authorization (2026-12-20)

The fixture now includes active and inactive project membership rows,
including an account that has shared access to a project it does not own.
Ibis recognizes both direct `Membership.exists?(...)` callbacks and a
chain of named filter scopes ending in `exists?`. The snapshot captures
the actual Rails existence relation with its bound arguments. The fused
SQL incorporates that relation as a correlated `EXISTS` predicate, and
the typed serial path can execute the same authorization query separately.

The two additional native routes render a shared detailed collection and
a context-only overview. The fixture has 17 native route variants.
Verification checks access for a shared member, denial for inactive or
absent membership, missing projects, two account identities and a
live membership revocation while the original signed session cookie
remains valid. The membership and organization ownership changes are
restored before timing. Body parity is exact after CSRF masking.

The comparison uses the same PostgreSQL database and fixture for the
serial policy compiler and fused compiler. Both execute native routes.
macOS ARM64, MRI 4.0.10 + YJIT, 120 samples per worker, 30 warmup requests
and three interleaved rounds. At 4W and 8W MRI uses independent
single-worker Puma processes.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/projects/1/shared-items` p50 (µs) / req/s | 1,184.6 / 815.9 | 234.8 / 4,240.6 | 158.9 / 6,279.7 |
| 1W `/catalog/projects/1/shared-overview` p50 (µs) / req/s | 743.6 / 1,276.4 | 165.0 / 6,048.3 | 121.9 / 8,153.2 |
| 1W `/catalog/organizations/1/projects/1/items` p50 (µs) / req/s | 1,088.7 / 888.0 | 155.5 / 6,406.4 | 155.6 / 6,404.2 |
| 1W `/catalog/organizations/1/projects/1/overview` p50 (µs) / req/s | 653.7 / 1,452.7 | 121.3 / 8,245.7 | 120.0 / 8,277.2 |
| 1W `/catalog/signed-members` p50 (µs) / req/s | 999.9 / 962.3 | 135.6 / 7,336.8 | 134.1 / 7,423.0 |
| 1W `/about` p50 (µs) / req/s | 345.5 / 2,748.6 | 76.0 / 13,055.5 | 76.2 / 13,068.0 |
| 4W `/catalog/projects/1/shared-items` p50 (µs) / req/s | 2,028.9 / 1,882.7 | 316.2 / 11,976.1 | 196.8 / 18,297.0 |
| 4W `/catalog/projects/1/shared-overview` p50 (µs) / req/s | 1,239.6 / 2,982.5 | 226.4 / 16,494.6 | 154.8 / 22,696.3 |
| 4W `/catalog/organizations/1/projects/1/items` p50 (µs) / req/s | 1,921.4 / 1,975.5 | 195.9 / 18,270.2 | 197.5 / 18,453.6 |
| 4W `/catalog/organizations/1/projects/1/overview` p50 (µs) / req/s | 1,132.8 / 3,242.5 | 155.7 / 23,244.9 | 155.2 / 23,082.7 |
| 4W `/catalog/signed-members` p50 (µs) / req/s | 2,011.3 / 1,873.1 | 216.1 / 16,282.1 | 198.6 / 18,121.7 |
| 4W `/about` p50 (µs) / req/s | 594.3 / 5,413.7 | 174.2 / 20,337.8 | 104.8 / 29,189.4 |
| 8W `/catalog/projects/1/shared-items` p50 (µs) / req/s | 4,078.4 / 1,755.3 | 451.3 / 16,856.1 | 284.9 / 25,834.1 |
| 8W `/catalog/projects/1/shared-overview` p50 (µs) / req/s | 2,597.1 / 2,781.8 | 319.5 / 23,711.3 | 220.6 / 33,121.0 |
| 8W `/catalog/organizations/1/projects/1/items` p50 (µs) / req/s | 3,802.6 / 1,986.7 | 284.1 / 25,857.0 | 282.2 / 25,931.2 |
| 8W `/catalog/organizations/1/projects/1/overview` p50 (µs) / req/s | 2,295.0 / 3,225.9 | 218.7 / 33,667.4 | 217.4 / 33,598.4 |
| 8W `/catalog/signed-members` p50 (µs) / req/s | 3,480.2 / 2,206.4 | 249.3 / 29,425.6 | 254.2 / 28,596.6 |
| 8W `/about` p50 (µs) / req/s | 1,091.7 / 6,358.6 | 148.6 / 47,201.9 | 147.2 / 48,890.4 |

Summary — progress. Keep. Membership-protected routes improved 26–38% in median latency and 35–53% in throughput versus serial native authorization, with existing native routes preserving their gains. The shared collection reaches 14.3× MRI median speed at 8W.


### Tenant slug lookup and compound policy (2026-12-20)

Two more native routes prove association-scoped tenant/project lookup
and composite-slug lookup with an owner-or-active-member policy.
Ibis derives the association foreign-key constraint from the booted
Rails reflection and captures the resulting relation and binds in
Rails. The generated Go handler normalizes ASCII path strings and
executes one PostgreSQL statement for session authentication,
tenant/project resolution, policy and action. The serial loader and
fused compiler both require exactly one candidate on each slug lookup.

The snapshot-driven compiler lowered 19 of 52 route variants. The
fixture exercises uppercase slugs, duplicate and absent rows,
earlier literal route dispatch, query overrides, account isolation,
live ownership transfer and membership revocation, including an
owner with inactive membership. Exact SHA-256 response parity after
CSRF masking passed, including authenticated native requests.

macOS ARM64, MRI 4.0.10 + YJIT, 120 samples per worker, 30 warmup requests
and three interleaved rounds. At 4W and 8W MRI uses independent
single-worker Puma processes. ORuby Before is the same app-specific
compiler with fusion disabled only for the new slug lookup routes.
ORuby After executes the fused statement.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/tenants/bird/projects/roadmap/items` p50 (µs) / req/s | 1,158.6 / 825.3 | 238.7 / 4,183.6 | 159.4 / 6,246.8 |
| 1W `/catalog/lookup/bird/roadmap/shared-items` p50 (µs) / req/s | 1,179.3 / 783.7 | 211.9 / 4,671.8 | 159.1 / 6,249.9 |
| 1W `/catalog/organizations/1/projects/1/items` p50 (µs) / req/s | 1,124.3 / 865.4 | 158.8 / 6,256.6 | 157.5 / 6,300.9 |
| 1W `/catalog/projects/1/shared-items` p50 (µs) / req/s | 1,339.2 / 666.7 | 158.1 / 6,270.7 | 159.5 / 6,215.1 |
| 1W `/catalog/signed-members` p50 (µs) / req/s | 1,004.2 / 971.0 | 135.7 / 7,351.7 | 135.0 / 7,346.6 |
| 1W `/about` p50 (µs) / req/s | 349.2 / 2,763.6 | 75.8 / 12,987.1 | 76.8 / 12,888.5 |
| 4W `/catalog/tenants/bird/projects/roadmap/items` p50 (µs) / req/s | 2,408.0 / 1,438.1 | 320.5 / 11,678.5 | 205.6 / 17,522.8 |
| 4W `/catalog/lookup/bird/roadmap/shared-items` p50 (µs) / req/s | 2,284.2 / 1,516.0 | 280.6 / 13,177.3 | 202.2 / 17,607.3 |
| 4W `/catalog/organizations/1/projects/1/items` p50 (µs) / req/s | 2,146.9 / 1,664.0 | 196.8 / 18,166.4 | 200.7 / 18,127.0 |
| 4W `/catalog/projects/1/shared-items` p50 (µs) / req/s | 2,410.8 / 1,394.6 | 200.7 / 17,731.1 | 195.9 / 18,129.1 |
| 4W `/catalog/signed-members` p50 (µs) / req/s | 1,903.9 / 2,006.6 | 174.6 / 20,415.5 | 174.5 / 20,322.7 |
| 4W `/about` p50 (µs) / req/s | 586.9 / 6,111.5 | 93.6 / 33,334.4 | 94.1 / 33,426.5 |
| 8W `/catalog/tenants/bird/projects/roadmap/items` p50 (µs) / req/s | 4,342.0 / 1,674.5 | 474.4 / 15,897.5 | 304.8 / 23,997.6 |
| 8W `/catalog/lookup/bird/roadmap/shared-items` p50 (µs) / req/s | 4,319.5 / 1,746.3 | 411.6 / 17,896.1 | 304.2 / 23,847.4 |
| 8W `/catalog/organizations/1/projects/1/items` p50 (µs) / req/s | 3,965.8 / 1,982.9 | 289.6 / 25,421.4 | 286.0 / 25,852.5 |
| 8W `/catalog/projects/1/shared-items` p50 (µs) / req/s | 4,179.5 / 1,774.4 | 293.2 / 24,747.5 | 296.7 / 25,019.8 |
| 8W `/catalog/signed-members` p50 (µs) / req/s | 3,583.6 / 2,174.7 | 252.4 / 29,235.6 | 248.2 / 29,329.4 |
| 8W `/about` p50 (µs) / req/s | 1,135.2 / 6,155.2 | 149.5 / 49,162.7 | 152.3 / 48,343.7 |

Summary — progress. Keep. The new routes reduce median latency by 25–36% and increase throughput by 33–51% versus serial native lookups, reaching 7.3–14.2× MRI+YJIT median speed. Existing native controls remain within 2% of their previous throughput.

A separate 1W run compares the same compiled executable with the native
router disabled for ORuby Before. In this run the native route achieved
approximately 15× bytecode-fallback throughput.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/tenants/bird/projects/roadmap/items` p50 (µs) / req/s | 1,240.5 / 774.0 | 3,186.0 / 306.6 | 211.8 / 4,807.4 |
| 1W `/catalog/lookup/bird/roadmap/shared-items` p50 (µs) / req/s | 1,274.1 / 750.5 | 3,013.5 / 315.5 | 210.4 / 4,848.2 |

Summary — progress. Keep. Both paths match MRI after token masking and deliver 6.2–6.5× MRI+YJIT throughput and 15.4–15.7× fallback throughput.


### Conditional browser and API authentication (2026-12-20)

The catalog fixture now selects between signed browser cookies and API
token authentication in a prepended resume callback, then checks
authentication before loading the requested data. Its API-only callback
sets a response header. The compiler proves the successful cookie
branch and the memoized request predicate from the application's
bytecode. It also respects leading action filters before unrecognized
dynamic callback conditions, so the unrelated dynamic helper remains in
Rails while the ordinary pages retain native handlers.

The snapshot-driven compiler lowered 20 of 53 route variants. The
conditional collection uses one PostgreSQL statement for authentication,
typed data and associated rows. The verification checks valid signed
cookies with preferences, native browser negotiation, absent/revoked
cookies, API token precedence over cookies, unauthorized tokens, API
content types and an unrelated dynamic callback. SHA-256 body parity
after CSRF masking passed across all measured requests.

macOS ARM64, MRI 4.0.10 + YJIT, 120 samples per worker, 30 warmup requests
and three interleaved rounds. At 4W and 8W MRI uses independent
single-worker Puma processes. ORuby Before is the same executable with
native routing disabled, matching the former bytecode-only path on
the conditional route.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/conditional-items` p50 (µs) / req/s | 1,051.0 / 918.0 | 2,567.6 / 375.4 | 187.8 / 5,401.9 |
| 4W `/catalog/conditional-items` p50 (µs) / req/s | 1,712.8 / 1,958.5 | 3,386.1 / 1,080.6 | 185.3 / 19,552.1 |
| 8W `/catalog/conditional-items` p50 (µs) / req/s | 3,501.4 / 2,138.4 | 6,024.5 / 1,238.3 | 270.8 / 26,974.6 |

Summary — progress. Keep. Up to 12.9× lower median latency and 12.6× higher throughput than MRI+YJIT, with 14.4–21.8× bytecode fallback throughput.

A separate interleaved control compares the executable from the preceding
slug/policy round against the current executable. Both use native routes
and the same database.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/lookup/bird/roadmap/shared-items` p50 (µs) / req/s | 1,189.5 / 825.0 | 158.7 / 6,258.9 | 158.6 / 6,254.4 |
| 1W `/catalog/signed-members` p50 (µs) / req/s | 1,032.7 / 811.1 | 136.2 / 7,346.1 | 136.5 / 7,307.6 |
| 1W `/about` p50 (µs) / req/s | 356.0 / 2,610.8 | 76.5 / 12,909.5 | 76.1 / 13,024.1 |
| 4W `/catalog/lookup/bird/roadmap/shared-items` p50 (µs) / req/s | 2,028.7 / 1,883.3 | 204.5 / 17,850.3 | 202.5 / 17,883.0 |
| 4W `/catalog/signed-members` p50 (µs) / req/s | 1,792.4 / 2,105.3 | 173.7 / 20,461.3 | 173.4 / 20,611.2 |
| 4W `/about` p50 (µs) / req/s | 534.2 / 6,787.9 | 95.7 / 33,572.4 | 95.9 / 34,039.4 |
| 8W `/catalog/lookup/bird/roadmap/shared-items` p50 (µs) / req/s | 3,889.7 / 1,851.6 | 295.4 / 25,136.6 | 295.3 / 25,075.9 |
| 8W `/catalog/signed-members` p50 (µs) / req/s | 3,466.8 / 2,165.5 | 251.0 / 29,176.3 | 253.5 / 29,109.3 |
| 8W `/about` p50 (µs) / req/s | 1,051.4 / 6,538.4 | 150.4 / 48,523.2 | 147.0 / 48,922.9 |

Summary — progress. Keep. Previous native-route throughput stays within 1.4% of the preceding compiler across all worker counts, with exact masked response parity.


### Through associations, joins and relation subqueries (2026-12-20)

The catalog now includes authenticated project listings using a
membership through-association, explicit and implicit primary-key
subqueries, a multi-table through join with `distinct`, and ownership
through a has-many chain. It also has a joined membership authorization
callback, a parameterized named scope over an inner join and a left
join with a null predicate. Ibis extracts the actual reflection chain,
replays the proven relation operations inside Rails during the build,
and preserves the typed bind mapping across nested relations.
Authenticated routes fuse the live session and action query, including
the joined existence policy, into one PostgreSQL statement.

The compiler lowered 28 of 62 route variants. Verification exercises
account isolation, duplicate elimination, live membership and ownership
changes, canonical parameters and the unmatched rows from a left join.
A filtered joined eager-load deliberately stays in Rails because the
matching child collection has different preload semantics. All measured
HTML matches MRI after token masking. The final strengthened snapshot
proof produced byte-identical generated Go routes and compilation
diagnostics to the benchmarked build.

macOS ARM64, MRI 4.0.10 + YJIT, 120 samples per worker, 30 warmup requests
and three interleaved rounds. At 4W and 8W MRI uses independent
single-worker Puma processes. ORuby Before uses the same app with
native routing disabled, corresponding to the previous bytecode path
for the new routes.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/linked-projects` p50 (µs) / req/s | 927.8 / 1,068.8 | 2,069.0 / 456.8 | 177.2 / 5,716.2 |
| 1W `/catalog/subquery-projects` p50 (µs) / req/s | 844.3 / 1,089.8 | 2,008.9 / 479.3 | 171.2 / 5,812.1 |
| 1W `/catalog/association-subquery-projects` p50 (µs) / req/s | 903.6 / 1,052.2 | 2,112.7 / 458.5 | 182.1 / 5,525.6 |
| 1W `/catalog/joined-projects` p50 (µs) / req/s | 1,118.2 / 854.4 | 2,588.9 / 367.4 | 186.8 / 5,372.2 |
| 1W `/catalog/owned-projects` p50 (µs) / req/s | 871.3 / 1,094.3 | 2,060.2 / 458.4 | 162.5 / 6,127.9 |
| 1W `/catalog/projects/1/joined-items` p50 (µs) / req/s | 1,455.8 / 692.1 | 3,300.5 / 291.5 | 210.3 / 4,968.3 |
| 1W `/catalog/organization-items?organization_id=1` p50 (µs) / req/s | 1,357.6 / 713.5 | 3,060.8 / 312.6 | 172.9 / 5,921.1 |
| 1W `/catalog/unreviewed` p50 (µs) / req/s | 1,039.3 / 941.5 | 2,247.5 / 427.3 | 166.5 / 6,011.2 |
| 4W `/catalog/linked-projects` p50 (µs) / req/s | 1,367.4 / 2,683.5 | 2,661.5 / 1,350.6 | 169.6 / 21,488.8 |
| 4W `/catalog/subquery-projects` p50 (µs) / req/s | 1,315.2 / 2,633.8 | 2,573.5 / 1,387.7 | 165.8 / 21,607.2 |
| 4W `/catalog/association-subquery-projects` p50 (µs) / req/s | 1,441.7 / 2,594.7 | 2,787.6 / 1,281.7 | 169.6 / 20,753.0 |
| 4W `/catalog/joined-projects` p50 (µs) / req/s | 1,750.6 / 2,108.4 | 3,460.7 / 1,047.7 | 176.7 / 20,529.6 |
| 4W `/catalog/owned-projects` p50 (µs) / req/s | 1,415.2 / 2,550.9 | 2,729.7 / 1,305.4 | 163.7 / 22,016.5 |
| 4W `/catalog/projects/1/joined-items` p50 (µs) / req/s | 2,249.4 / 1,475.0 | 4,303.8 / 884.6 | 200.6 / 17,885.5 |
| 4W `/catalog/organization-items?organization_id=1` p50 (µs) / req/s | 2,124.6 / 1,795.7 | 3,982.9 / 933.1 | 169.1 / 21,183.7 |
| 4W `/catalog/unreviewed` p50 (µs) / req/s | 1,626.0 / 2,323.1 | 2,903.3 / 1,231.4 | 153.0 / 23,007.8 |
| 8W `/catalog/linked-projects` p50 (µs) / req/s | 3,000.8 / 2,543.6 | 4,915.3 / 1,503.0 | 241.5 / 30,000.5 |
| 8W `/catalog/subquery-projects` p50 (µs) / req/s | 2,761.0 / 2,761.0 | 4,574.2 / 1,667.3 | 236.4 / 31,489.0 |
| 8W `/catalog/association-subquery-projects` p50 (µs) / req/s | 2,967.1 / 2,607.1 | 4,903.1 / 1,503.7 | 247.0 / 29,257.6 |
| 8W `/catalog/joined-projects` p50 (µs) / req/s | 3,433.5 / 2,196.4 | 5,702.4 / 1,293.4 | 249.6 / 29,502.2 |
| 8W `/catalog/owned-projects` p50 (µs) / req/s | 2,840.2 / 2,717.7 | 4,769.1 / 1,574.5 | 233.5 / 31,456.8 |
| 8W `/catalog/projects/1/joined-items` p50 (µs) / req/s | 4,376.1 / 1,761.5 | 7,173.9 / 1,039.4 | 294.8 / 24,931.9 |
| 8W `/catalog/organization-items?organization_id=1` p50 (µs) / req/s | 4,164.4 / 1,806.9 | 6,863.6 / 1,080.1 | 244.7 / 29,891.6 |
| 8W `/catalog/unreviewed` p50 (µs) / req/s | 3,262.1 / 2,369.3 | 4,972.8 / 1,452.0 | 219.8 / 33,116.1 |

Summary — progress. Keep. The new routes reach 17.0× MRI+YJIT median speed and 16.5× throughput, with 12.1–27.7× bytecode fallback throughput.

A separate interleaved control uses the preceding conditional-authentication
executable as ORuby Before. Both executables deliver the same previously
compiled native routes from the same database.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/conditional-items` p50 (µs) / req/s | 960.1 / 993.2 | 146.1 / 6,801.5 | 145.5 / 6,834.1 |
| 1W `/catalog/lookup/bird/roadmap/shared-items` p50 (µs) / req/s | 1,125.4 / 861.9 | 159.0 / 6,264.5 | 158.2 / 6,296.4 |
| 1W `/catalog/signed-members` p50 (µs) / req/s | 981.7 / 974.1 | 137.6 / 7,273.7 | 138.1 / 7,223.7 |
| 1W `/about` p50 (µs) / req/s | 351.9 / 2,661.6 | 77.5 / 12,815.4 | 76.9 / 12,900.9 |
| 4W `/catalog/conditional-items` p50 (µs) / req/s | 1,712.6 / 1,822.4 | 184.7 / 19,370.9 | 184.1 / 19,582.8 |
| 4W `/catalog/lookup/bird/roadmap/shared-items` p50 (µs) / req/s | 2,090.4 / 1,537.6 | 201.4 / 18,118.3 | 200.2 / 17,936.6 |
| 4W `/catalog/signed-members` p50 (µs) / req/s | 1,728.2 / 2,224.5 | 173.7 / 20,290.4 | 174.5 / 20,363.8 |
| 4W `/about` p50 (µs) / req/s | 541.3 / 6,638.1 | 94.8 / 33,476.6 | 93.1 / 33,785.8 |
| 8W `/catalog/conditional-items` p50 (µs) / req/s | 3,395.8 / 2,131.1 | 266.0 / 27,848.2 | 266.7 / 27,614.1 |
| 8W `/catalog/lookup/bird/roadmap/shared-items` p50 (µs) / req/s | 3,853.7 / 1,878.3 | 291.5 / 25,003.5 | 291.3 / 25,453.7 |
| 8W `/catalog/signed-members` p50 (µs) / req/s | 3,421.5 / 2,169.8 | 251.7 / 28,961.7 | 248.3 / 29,307.9 |
| 8W `/about` p50 (µs) / req/s | 1,008.0 / 6,588.6 | 147.8 / 48,834.5 | 146.9 / 49,727.3 |

Summary — progress. Keep. Existing native throughput changes range from -1.0% to +1.8%, with exact masked response parity.


### Conditional queries and default scopes (2026-12-20)

The compiler now specializes a relation built in a local or instance
variable and conditionally reassigned under proved `params[:key].present?`
and `blank?` tests. Rails compiles each query shape and its typed bind
recipe during the build. At runtime the generated dispatcher parses the
query once, evaluates the presence mask and selects one prepared variant
before authentication or SQL execution.

The catalog adds optional product filtering (eight combinations),
authenticated through-association project filtering with an if/else
branch (four combinations), and notice listings with two default scopes
(literal nullable timestamp predicate and ordering). The all-notices
variant removes the default read-state predicate while the read-notices
scope replaces it with a non-null predicate. A dynamic default scope
continues through Rails. Scope bytecode, order, typed binds and request
conditions are recorded in the app-specific compilation diagnostics.

Native coverage is 32 of 67 Rails routes, or 43 of 78 route/query
variants. Integration verification covers every conditional combination,
blank and malformed parameters, membership and session revocation,
account isolation, default ordering, live notice read-state updates
and dynamic default-scope fallback. All measured responses match MRI
after token masking.

macOS ARM64, MRI 4.0.10 + YJIT, 120 samples per worker, 30 warmup requests
and three interleaved rounds. At 4W and 8W MRI uses independent
single-worker Puma processes. ORuby Before uses the same executable
with native routing disabled, corresponding to the previous bytecode
path for the new routes.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/optional-items` p50 (µs) / req/s | 1,044.5 / 914.4 | 2,432.1 / 388.4 | 206.3 / 5,011.0 |
| 1W `/catalog/optional-items?show_archived=1&category=book&price=2500` p50 (µs) / req/s | 934.2 / 1,057.1 | 2,067.9 / 462.3 | 167.9 / 5,864.9 |
| 1W `/catalog/optional-projects` p50 (µs) / req/s | 917.3 / 1,041.2 | 2,109.7 / 451.1 | 171.6 / 5,815.3 |
| 1W `/catalog/optional-projects?org=1&nickname=roadmap` p50 (µs) / req/s | 949.5 / 1,024.8 | 2,184.9 / 441.5 | 171.8 / 5,755.2 |
| 1W `/catalog/notices` p50 (µs) / req/s | 741.9 / 1,273.2 | 1,689.5 / 562.9 | 163.4 / 6,085.9 |
| 1W `/catalog/notices?all=1` p50 (µs) / req/s | 728.2 / 1,272.7 | 1,725.3 / 539.7 | 169.0 / 5,902.0 |
| 1W `/catalog/read-notices` p50 (µs) / req/s | 763.9 / 1,267.5 | 1,705.2 / 550.6 | 145.9 / 6,847.4 |
| 4W `/catalog/optional-items` p50 (µs) / req/s | 1,535.2 / 2,239.2 | 3,019.7 / 1,176.3 | 202.0 / 17,358.9 |
| 4W `/catalog/optional-items?show_archived=1&category=book&price=2500` p50 (µs) / req/s | 1,438.4 / 2,542.9 | 2,600.8 / 1,368.8 | 155.3 / 22,829.5 |
| 4W `/catalog/optional-projects` p50 (µs) / req/s | 1,614.4 / 2,351.0 | 2,803.6 / 1,280.3 | 158.0 / 22,870.6 |
| 4W `/catalog/optional-projects?org=1&nickname=roadmap` p50 (µs) / req/s | 1,657.5 / 2,339.0 | 2,879.1 / 1,246.1 | 158.8 / 22,558.4 |
| 4W `/catalog/notices` p50 (µs) / req/s | 1,220.1 / 3,131.8 | 2,214.2 / 1,586.7 | 152.0 / 23,464.1 |
| 4W `/catalog/notices?all=1` p50 (µs) / req/s | 1,277.9 / 2,892.1 | 2,259.0 / 1,624.4 | 154.5 / 23,058.4 |
| 4W `/catalog/read-notices` p50 (µs) / req/s | 1,364.6 / 2,693.0 | 2,330.0 / 1,541.0 | 150.5 / 23,386.0 |
| 8W `/catalog/optional-items` p50 (µs) / req/s | 3,193.0 / 2,181.9 | 5,415.9 / 1,366.0 | 298.2 / 24,155.7 |
| 8W `/catalog/optional-items?show_archived=1&category=book&price=2500` p50 (µs) / req/s | 2,811.9 / 2,708.1 | 4,725.1 / 1,616.7 | 225.4 / 31,631.6 |
| 8W `/catalog/optional-projects` p50 (µs) / req/s | 3,162.6 / 2,454.0 | 5,027.6 / 1,458.6 | 239.8 / 31,073.1 |
| 8W `/catalog/optional-projects?org=1&nickname=roadmap` p50 (µs) / req/s | 3,231.6 / 2,303.8 | 5,016.9 / 1,528.9 | 236.0 / 31,393.7 |
| 8W `/catalog/notices` p50 (µs) / req/s | 2,579.9 / 3,008.7 | 4,202.1 / 1,807.8 | 225.0 / 32,589.8 |
| 8W `/catalog/notices?all=1` p50 (µs) / req/s | 2,591.6 / 2,967.7 | 4,062.9 / 1,786.8 | 229.0 / 32,263.2 |
| 8W `/catalog/read-notices` p50 (µs) / req/s | 2,601.4 / 2,988.2 | 3,978.6 / 1,844.2 | 220.8 / 32,975.1 |

Summary — progress. Keep. The new routes reach 13.7× MRI+YJIT median speed and 13.6× throughput, with 10.8–21.3× bytecode fallback throughput.

The following interleaved control compares the preceding through/join
compiler executable with the current compiler. Both execute previously
native routes using the same freshly seeded PostgreSQL database.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/association-subquery-projects` p50 (µs) / req/s | 889.9 / 1,077.7 | 133.8 / 7,479.4 | 133.5 / 7,436.4 |
| 1W `/catalog/conditional-items` p50 (µs) / req/s | 974.0 / 970.7 | 146.6 / 6,799.4 | 146.3 / 6,803.6 |
| 1W `/catalog/lookup/bird/roadmap/shared-items` p50 (µs) / req/s | 1,134.0 / 849.2 | 160.2 / 6,207.6 | 160.1 / 6,240.3 |
| 1W `/about` p50 (µs) / req/s | 354.9 / 2,691.5 | 76.9 / 12,852.0 | 75.4 / 13,077.5 |
| 4W `/catalog/association-subquery-projects` p50 (µs) / req/s | 1,519.3 / 2,483.4 | 170.3 / 21,220.2 | 167.9 / 21,062.6 |
| 4W `/catalog/conditional-items` p50 (µs) / req/s | 1,858.0 / 1,889.7 | 185.5 / 19,458.7 | 186.9 / 19,246.2 |
| 4W `/catalog/lookup/bird/roadmap/shared-items` p50 (µs) / req/s | 2,307.5 / 1,507.0 | 204.3 / 17,519.6 | 203.4 / 17,846.5 |
| 4W `/about` p50 (µs) / req/s | 551.7 / 6,540.6 | 96.5 / 33,425.9 | 94.6 / 33,534.0 |
| 8W `/catalog/association-subquery-projects` p50 (µs) / req/s | 3,264.9 / 2,386.5 | 246.6 / 29,423.5 | 247.8 / 29,564.6 |
| 8W `/catalog/conditional-items` p50 (µs) / req/s | 3,772.5 / 1,823.5 | 272.6 / 26,736.5 | 273.5 / 26,607.3 |
| 8W `/catalog/lookup/bird/roadmap/shared-items` p50 (µs) / req/s | 4,157.3 / 1,648.2 | 296.6 / 24,987.3 | 292.7 / 24,956.8 |
| 8W `/about` p50 (µs) / req/s | 1,063.1 / 6,614.3 | 150.9 / 47,976.4 | 148.4 / 49,076.7 |

Summary — progress. Keep. Existing native throughput changes range from -1.1% to +2.3%, with exact masked response parity.

### Request-local locale and branding (PostgreSQL)

Seven additional Rails routes lower from the captured callback and ERB bytecode.
The catalog now has 39 native routes out of 74, representing 50 of 85
route/query variants. All measured HTML matches MRI+YJIT after token
masking. The verification also exercises concurrent locale requests, absent
translations, parameter ambiguity, multiple cookies, host changes, account
isolation and live account language and branding updates.

macOS ARM64, MRI 4.0.10 + YJIT, 120 samples per worker, 30 warmup requests
and three interleaved rounds. ORuby Before uses the same executable with
native routing disabled. At 4W and 8W MRI runs independent single-worker
Puma processes. Absolute authenticated throughput at 8W was lower than at
4W for all three implementations during this run.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/localized?locale=fr` p50 (µs) / req/s | 387.7 / 2,396.0 | 992.4 / 960.6 | 66.6 / 14,777.4 |
| 1W `/catalog/localized/fr` p50 (µs) / req/s | 407.6 / 2,298.4 | 1,027.3 / 924.0 | 97.6 / 10,133.3 |
| 1W `/catalog/localized-member` p50 (µs) / req/s | 876.3 / 1,065.6 | 2,199.5 / 413.1 | 150.3 / 6,624.3 |
| 1W `/catalog/localized-member/fr` p50 (µs) / req/s | 978.5 / 983.7 | 2,203.3 / 427.9 | 165.9 / 5,987.1 |
| 1W `/catalog/branded` p50 (µs) / req/s | 746.6 / 1,298.4 | 1,600.2 / 587.2 | 138.6 / 7,150.2 |
| 1W `/catalog/branded/fr` p50 (µs) / req/s | 644.4 / 1,483.6 | 1,538.0 / 604.3 | 123.4 / 8,003.9 |
| 1W `/catalog/organization-branded/1` p50 (µs) / req/s | 755.3 / 1,304.5 | 1,805.6 / 495.4 | 121.5 / 8,188.1 |
| 4W `/catalog/localized?locale=fr` p50 (µs) / req/s | 765.5 / 4,500.6 | 1,491.0 / 2,323.5 | 116.5 / 27,455.8 |
| 4W `/catalog/localized/fr` p50 (µs) / req/s | 737.6 / 4,749.0 | 1,352.9 / 2,684.0 | 103.5 / 30,499.1 |
| 4W `/catalog/localized-member` p50 (µs) / req/s | 1,809.9 / 2,028.6 | 3,146.3 / 1,148.1 | 175.4 / 20,241.8 |
| 4W `/catalog/localized-member/fr` p50 (µs) / req/s | 1,543.1 / 2,245.2 | 3,039.5 / 1,188.1 | 169.9 / 20,992.1 |
| 4W `/catalog/branded` p50 (µs) / req/s | 1,355.7 / 2,677.8 | 2,566.5 / 1,382.4 | 202.4 / 17,683.4 |
| 4W `/catalog/branded/fr` p50 (µs) / req/s | 1,576.7 / 2,335.2 | 2,978.8 / 1,220.0 | 214.1 / 16,791.3 |
| 4W `/catalog/organization-branded/1` p50 (µs) / req/s | 2,187.9 / 1,705.0 | 4,007.5 / 894.8 | 244.1 / 14,596.2 |
| 8W `/catalog/localized?locale=fr` p50 (µs) / req/s | 1,900.3 / 3,998.0 | 3,659.2 / 1,896.1 | 276.2 / 18,631.6 |
| 8W `/catalog/localized/fr` p50 (µs) / req/s | 1,462.2 / 4,826.7 | 2,370.0 / 2,742.2 | 169.9 / 42,261.8 |
| 8W `/catalog/localized-member` p50 (µs) / req/s | 9,653.3 / 782.7 | 19,444.1 / 350.4 | 927.4 / 7,937.0 |
| 8W `/catalog/localized-member/fr` p50 (µs) / req/s | 8,270.0 / 876.1 | 23,897.8 / 311.9 | 932.3 / 7,470.4 |
| 8W `/catalog/branded` p50 (µs) / req/s | 9,646.7 / 762.0 | 18,639.5 / 376.0 | 1,038.5 / 5,558.2 |
| 8W `/catalog/branded/fr` p50 (µs) / req/s | 9,128.4 / 780.5 | 18,602.9 / 386.5 | 1,168.7 / 6,169.5 |
| 8W `/catalog/organization-branded/1` p50 (µs) / req/s | 10,042.1 / 725.2 | 23,737.9 / 308.5 | 1,148.0 / 4,575.4 |

Summary — progress. Keep. New native routes reach 4.4–10.1× MRI+YJIT throughput with matching masked HTML.

Interleaved controls against the preceding optional-query compiler binary.
Both Ibis binaries use native routing and the same freshly seeded database.
The machine was under substantial unrelated CPU load, particularly during
the 1W and 8W measurements. The four control routes generate identical
handler bodies and SQL in both builds.

| Metric | MRI 4.0.10 | ORuby Before | ORuby After |
|---|---:|---:|---:|
| 1W `/catalog/optional-projects?org=1&nickname=roadmap` p50 (µs) / req/s | 6,831.0 / 144.7 | 505.3 / 1,839.0 | 473.7 / 1,848.4 |
| 1W `/catalog/notices?all=1` p50 (µs) / req/s | 5,473.0 / 179.1 | 469.3 / 1,989.4 | 474.9 / 1,576.0 |
| 1W `/catalog/association-subquery-projects` p50 (µs) / req/s | 6,924.1 / 142.7 | 556.9 / 1,517.9 | 715.6 / 1,324.4 |
| 1W `/about` p50 (µs) / req/s | 2,856.1 / 327.6 | 238.3 / 3,643.9 | 216.1 / 4,081.7 |
| 4W `/catalog/optional-projects?org=1&nickname=roadmap` p50 (µs) / req/s | 10,110.7 / 366.4 | 970.9 / 3,980.2 | 948.9 / 3,889.2 |
| 4W `/catalog/notices?all=1` p50 (µs) / req/s | 8,878.9 / 438.8 | 982.0 / 3,781.6 | 928.9 / 3,756.4 |
| 4W `/catalog/association-subquery-projects` p50 (µs) / req/s | 11,988.6 / 310.9 | 1,215.8 / 2,888.5 | 1,212.0 / 2,824.8 |
| 4W `/about` p50 (µs) / req/s | 5,291.1 / 720.6 | 603.8 / 5,739.5 | 601.9 / 5,527.2 |
| 8W `/catalog/optional-projects?org=1&nickname=roadmap` p50 (µs) / req/s | 16,741.0 / 413.2 | 1,134.9 / 5,209.1 | 1,198.3 / 5,130.3 |
| 8W `/catalog/notices?all=1` p50 (µs) / req/s | 13,193.2 / 512.0 | 1,056.4 / 5,769.1 | 1,132.1 / 5,409.7 |
| 8W `/catalog/association-subquery-projects` p50 (µs) / req/s | 15,735.0 / 404.4 | 1,359.6 / 4,776.2 | 1,262.0 / 4,943.9 |
| 8W `/about` p50 (µs) / req/s | 7,284.5 / 916.6 | 754.8 / 8,282.5 | 542.4 / 8,448.6 |

Summary — keep the new coverage. Control throughput varied from -20.8% to +12.0% under load, so unchanged performance requires a quiet-machine repeat. All measured responses matched.
