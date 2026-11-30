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
