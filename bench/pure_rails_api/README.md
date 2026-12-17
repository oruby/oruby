# Ibis Rails API experiment

The [direct GET experiment](ROUTING_PROFILE.md#ibis-direct-post-experiment)
measures one explicitly opted-in fixture route with a Go HTTP response.

Ibis generates a Go module with `oruby build --target=ibis`. Its default
compiles application files and keeps gem code in the embedded ORB. Use
`--aot-scope=all` to generate Go for eligible gem code as well. An explicit
output directory must be new. Go sources are named after the Ruby files, and
compiled gems get their own directories when their compiled calls stay within
the gem.

```sh
oruby build --target=ibis --ibis-projections=projections.json -o /tmp/rails-ibis /path/to/rails/app
cd /tmp/rails-ibis
CGO_ENABLED=0 go build -tags oruby_pure -o rails-app ./main
```

The projection file is relative to the Rails project unless the path is
absolute. It declares fixed SQLite queries, result columns in SQL order, and
whether the response is an array or the first row. A first-row projection
returns Ruby `nil` on a miss. The supported SQLite storage classes are INTEGER
and TEXT, with optional NULL and an optional buffer capacity in bytes. The
generated code checks the returned column names and rejects type mismatches.

Rails calls the generated code on its leased SQLite connection, for example
`connection.raw_connection.oruby_query_typed_json("posts_by_id", id)`.
The backend prepares the fixed SQL and binds values separately. The fixture
keeps Journey routing, GET and HEAD handling, its normal fallback on an invalid
or missing ID, and the controller path for writes. The prepared read endpoints
are explicitly mounted as Rack callables in all compared modes.

## Docker fixture

Build the compiler image first if it is unavailable. The Ibis fixture image
generates typed projections, records the Rails evals it needs at boot and on
the five fixture routes, then compiles the two Action View render methods it
recorded. The runtime replays the remaining evals from bytecode. Its scratch
stage contains the cgo-free Go executable, the cache, Ruby gem sources and
views. The cache covers the fixture's trained workload and paths. The final
Linux ARM64 image measured 116 MB in `docker image inspect`.

```sh
docker build --target compiler -f examples/rails-docker/Dockerfile -t oruby-compiler:bench .
docker build --target ibis -f bench/pure_rails_api/Dockerfile -t oruby-ibis:rails-api .
docker build --target mri -f bench/pure_rails_api/Dockerfile -t oruby-ibis:mri .
docker run --rm -p 127.0.0.1:18080:8080 oruby-ibis:rails-api
```

The same image with `-e IBIS_JSON=0` uses the generic pure AOT projection.
The MRI target uses MRI + YJIT and Puma with the same Rails routes and
prepared SQL. The Go executable's `-target`, `-route`, `-c`, and `-dur`
options drive the HTTP benchmark. Use equal CPU budgets and worker counts for
all servers. The timed client can run in a Docker container on a separate CPU
set.

For an app with recorded evals, pass `--ibis-evals=evals.jsonl` with JSON
lines containing the source, file and line. For Rails ERB, capture the complete
method Action View generates, including its locals and output buffer. The
compiled method is selected by its source, file and line. Action View still
selects templates and partials and owns their escaping behavior.

## Matched HTTP results

Linux ARM64 under Docker Desktop, with Rails 8.1.4.1, Rack 3.2.8, and MRI
4.1.0preview1 + YJIT on Puma 8.1.2. Each server had one CPU per worker.
The separate Go client reused connections and ran 100 warm-up requests
before each of three two-second samples, rotating target order. One-worker
runs used one client and four-worker runs used 16. Each table cell shows the
median across samples.

| Runtime | `/posts/1` one worker p50 / p95 | `/posts` one worker p50 / p95 | `/posts/1` four workers | `/posts` four workers |
| --- | ---: | ---: | ---: | ---: |
| Ibis, typed projection | 58 / 122 µs | 62 / 131 µs | 53,458 req/s | 47,652 req/s |
| Pure AOT, generic projection | 58 / 122 µs | 63 / 136 µs | 53,569 req/s | 49,129 req/s |
| MRI + YJIT, prepared projection | 40 / 73 µs | 48 / 71 µs | 48,878 req/s | 43,802 req/s |

Ibis delivered about 9% more four-worker throughput than MRI + YJIT on both
routes in this run. The generic pure AOT path already delivered comparable
throughput, and YJIT led on one-worker latency. Typed projection generation
therefore had little effect on end-to-end performance with this small
result set.

In a separate single-worker in-process run the generated path reduced
allocations from 263 to 256 per request for `/posts/1` and from 364 to 353
for `/posts`. A four-second CPU profile of the list route attributed about
27% of sampled CPU cumulatively to the projection call, including SQLite
execution and scanning. The generated row's JSON append method accounted for
about 2% cumulatively.

The smoke run checked matching GET JSON, a percent-encoded route parameter,
HEAD, and the rendered HTML. After timing it verified that a POST appeared in
both JSON read routes and rendered with HTML escaping. The inserted row
included a NULL body, Unicode and quotes. All timed runs had zero HTTP errors.
