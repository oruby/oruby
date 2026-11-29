# Rails and SQLite on ORuby

This Rails 8.1 blog exposes JSON CRUD for `/posts` and
`/posts/:post_id/comments`. It creates its SQLite schema at boot and stores
the database at `/data/blog.sqlite3`. Mount a separate writable volume at
`/data` for each container to retain its data after removal.

Run from the ORuby repository root with the mruby and Prism submodules populated.

```sh
git submodule update --init --recursive
docker build --progress=plain --target compiler -f examples/rails-docker/Dockerfile -t oruby-compiler:rails-smoke .
docker build --progress=plain --build-arg ORUBY_COMPILER_IMAGE=oruby-compiler:rails-smoke --target orb -f examples/rails-docker/Dockerfile -t oruby-rails:rails-smoke-orb .
docker build --progress=plain --build-arg ORUBY_COMPILER_IMAGE=oruby-compiler:rails-smoke --target rails-smoke -f examples/rails-docker/Dockerfile -t oruby-rails:rails-smoke .
docker run -d --name rails-smoke-orb -p 127.0.0.1:13110:3000 -e RAILS_LOG_LEVEL=warn oruby-rails:rails-smoke-orb
docker run -d --name rails-smoke-native -p 127.0.0.1:13111:3000 -e RAILS_LOG_LEVEL=warn oruby-rails:rails-smoke
```

Both health requests should return HTTP 200 with `{"status":"ok","score":42}`.
With a fresh database, the smoke script exercises creation, reads, updates
and deletes for both resources, plus validation and missing-record responses.

```sh
curl -fsS http://127.0.0.1:13110/health
curl -fsS http://127.0.0.1:13111/health
python3 examples/rails-docker/smoke.py http://127.0.0.1:13110
python3 examples/rails-docker/smoke.py http://127.0.0.1:13111
```

## Packaging and execution

- The ORB image runs one `rails-smoke.orb` containing the app and its locked
  Ruby dependencies with Linux `oruby`. The upstream SQLite extension is
  built by ORuby's `mkmf`, installed as `sqlite3/sqlite3_native.so`, and loaded
  at runtime. Its system library is Debian's `libsqlite3-0`.
- The native image uses the tagged ORuby compiler image for
  `oruby build --target=native --go-ext=nokogiri` and builds the generated Go
  project. The native executable includes the app and Rails. The app's Ruby
  modules and eligible Rails modules compile to Go. Files that need Ruby
  stack frames run as embedded bytecode, including Rails' engine code that
  calls `caller_locations`. The upstream SQLite extension is compiled into
  the executable and links to the same Debian SQLite library.
- Both paths use ORuby's existing Go Nokogiri backend. The ORB and native
  builds each have one application bundle. The native build's input omits
  the Ruby implementation of Nokogiri because that backend replaces it.

AOT routes bundled requires through the same loader as the bytecode image.
This preserves ORuby's reentrant Concurrent::Map implementation and uses
one record of in-progress loads during autoload. The loader gives AOT
module execution a Ruby file frame so Rails can determine a railtie's root
in the virtual filesystem. SQLite's C extension builds against the
`rb_pid_t` alias in ORuby's C API headers.

Export both variants of the archive and inspect the image sizes with the following commands.

```sh
docker build --progress=plain --build-arg ORUBY_COMPILER_IMAGE=oruby-compiler:rails-smoke --target orb-artifacts -f examples/rails-docker/Dockerfile --output type=local,dest=tmp/rails-smoke-artifacts .
wc -c tmp/rails-smoke-artifacts/*.orb
docker image inspect oruby-rails:rails-smoke-orb oruby-rails:rails-smoke --format '{{.RepoTags}} {{.Os}}/{{.Architecture}} {{.Size}}'
```

The Linux ARM64 build produced the following sizes. Image bytes are Docker's
reported disk usage. Content size is the compressed figure from `docker image ls`.

| Artifact | Size in bytes | Compressed image content |
| --- | ---: | ---: |
| `rails-smoke.orb` | 11,306,869 | |
| `native-input.orb` | 10,794,561 | |
| `oruby-rails:rails-smoke-orb` | 221,109,621 | 51.6 MB |
| `oruby-rails:rails-smoke` | 294,315,779 | 68.2 MB |
| `oruby-compiler:rails-smoke` | 2,627,566,042 | 645 MB |

The native compiler emitted 1,318 Go modules and 102 bytecode modules from
1,420 Ruby files. The entrypoint, app configuration, controllers, and SQLite
store all compile to Go. Bytecode modules include `rails/engine.rb` and
ActiveSupport's `core_ext/class/attribute.rb` for `caller_locations`, and
`active_support/log_subscriber.rb` for string `class_eval`. The generated Go
stubs record the reason for each fallback.

Keep Rails and the application together for this deployable image. A shared
Rails bundle could reduce duplicate storage across several apps with the
same locked dependencies. A split adds another artifact to version and load,
and the single-app bundle here is about 11 MB.

## MRI comparison

The reference image runs the same Rails app and pinned gems on MRI with
Puma in single-thread mode. Run the benchmark against fresh databases with
the same log level. The harness warms each endpoint, reuses HTTP connections,
checks the returned JSON, and rotates target order between rounds.

```sh
docker build --progress=plain --target mri -f examples/rails-docker/Dockerfile -t oruby-rails:mri .
docker run -d --name rails-smoke-mri -p 127.0.0.1:13112:3000 -e RAILS_LOG_LEVEL=warn oruby-rails:mri
python3 examples/rails-docker/bench.py orb=http://127.0.0.1:13110 native=http://127.0.0.1:13111 mri=http://127.0.0.1:13112
```

On Docker Desktop Linux ARM64, the first successful health response arrived
1.78 s after `docker run` for ORB, 1.53 s for native, and 1.07 s for MRI.
Both ORuby images passed the 22-request CRUD smoke test and retained posts
and comments across a container restart. The database passed SQLite's
integrity check after deleting the post and cascading its comment.

The warmed benchmark measured 900 requests per route per runtime. Each
entry shows median / p95 latency in milliseconds.

| Route | ORB | Native AOT | MRI/Puma |
| --- | ---: | ---: | ---: |
| `/health` | 0.962 / 3.283 | 1.626 / 4.493 | 0.420 / 0.649 |
| `/posts` | 0.859 / 2.486 | 1.223 / 3.731 | 0.392 / 0.560 |

MRI/Puma was faster on both routes. Replacing the heap walk in
`GC.stat(:total_allocated_objects)` with a cumulative allocation counter
removed a full collection from Rails request telemetry and cut ORB median
health latency from about 6.3 ms in the initial profile to about 1 ms.
Single-core Go scheduling and the optional Go SQLite extension also left
MRI ahead on both routes in the follow-up benchmark.
