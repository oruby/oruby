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
docker run -d --name rails-speed-verified-orb -p 127.0.0.1:13110:3000 -e RAILS_LOG_LEVEL=warn oruby-rails:rails-smoke-orb
docker run -d --name rails-speed-verified-native -p 127.0.0.1:13111:3000 -e RAILS_LOG_LEVEL=warn oruby-rails:rails-smoke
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
  `oruby build --target=native --aot-scope=app --go-ext=nokogiri` and
  builds the generated Go project. The executable contains Go compiled
  from the project and an embedded archive with the locked gems' Ruby
  bytecode. Compiled methods can report locations through AOT
  frames. Methods that need Ruby locals for string evaluation or binding run
  as bytecode with their lexical scope. Top-level dynamic scope and
  refinements can still require an entire file to stay in the VM. The
  upstream SQLite extension is compiled into the executable and links to
  the same Debian SQLite library.
- Both paths use ORuby's existing Go Nokogiri backend. The ORB and native
  builds each have one application bundle. The native build's input omits
  the Ruby implementation of Nokogiri because that backend replaces it.
- The ORuby runtimes use a glibc-based Distroless image. The build copies in
  the SQLite and libffi runtime libraries and the ORuby standard library.

AOT routes bundled requires through the same loader as the bytecode image.
This preserves ORuby's reentrant Concurrent::Map implementation and uses
one record of in-progress loads during autoload. The loader gives AOT
module execution a Ruby file frame so Rails can determine a railtie's root
in the virtual filesystem. sqlite3 2.10.2 uses `rb_pid_t` in its C
extension. ORuby's C API headers provide that alias as `pid_t`. The
ActiveSupport boot regression came from the AOT hash-membership path, which reported missing keys as
present. It now distinguishes an absent key from a present key with a
`nil` value. The compiler also keeps files that mark methods with
`ruby2_keywords` in the VM so those methods can retain their forwarding
flags.

SQLite's conversion to hash rows uses `Array#zip`. Zipping arrays
without a block now reads their elements directly. The old path left a
suspended enumerator Fiber per SQLite result row and exhausted the native
process's thread limit during a sustained query test.

The Rails fixture defaults to project-only AOT. Set
`--build-arg NATIVE_AOT_SCOPE=all` to compile eligible gem code as well.
General `oruby build --target=native` builds still default to `all`.
Use `--aot-vm=ORB_PATH` to leave a specific archive entry in the VM.
The flag can be repeated. The equivalent project configuration is:

```yaml
compiler:
  aot_scope: all
  aot_vm_files:
    - gems/sqlite3-2.10.2/lib/sqlite3/resultset.rb
```

The native stage defaults to one concurrent Go compiler job. Set
`--build-arg NATIVE_BUILD_JOBS=N` to raise that on a Docker host with more
memory. The runtime uses the Go Rack HTTP handler. The C API binds its
MRI-compatible globals to one Ruby state, so the SQLite configuration in
these images runs one Ruby state per process. The alternative Rack state
pool has coverage with independent Rack apps and compatible Go extensions.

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
| `rails-smoke.orb` | 11,308,718 | |
| `native-input.orb` | 10,796,410 | |
| ORB runtime | 121,288,793 | 29.5 MB |
| Native AOT, project only | 120,087,074 | 29.2 MB |
| Native AOT, all | 253,591,418 | 62.4 MB |
| `oruby-rails:mri` (benchmark image) | 1,582,168,299 | 420 MB |

The full-AOT baseline executable itself was 142,912,664 bytes after
stripping. It contains the AOT code, the embedded application archive,
and the ORuby runtime. Its ELF dependencies are libc, libm, libsqlite3,
and libffi.

The entrypoint, app configuration, routes, controllers, and SQLite
store compile to Go. The full-AOT baseline contains 1,421 Ruby modules.
Of those, 1,388 emit Go and 33 use whole-file bytecode. The compiler
emitted 12,616 Go method bodies and registered 91 bytecode methods
across 60 mixed-tier modules. `rails/engine.rb`,
`active_support/callbacks.rb`, and `action_dispatch/routing/route_set.rb`
have mixed tiers. `action_dispatch/http/request.rb` stays in bytecode
for `ruby2_keywords`, and `active_support/log_subscriber.rb` for
string `class_eval`.

Each generated source file identifies its Ruby module. `AotRunVM`
marks a whole-file fallback, and `AotDefineVMMethod` marks an individual
method registered as bytecode. The counts describe the generated code.
Runtime evaluation can load additional code through the Ruby VM.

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

To measure Rails without HTTP serving or the network, run the in-process
Rack benchmark in fresh containers. It checks the JSON before measuring
five batches of 1,200 requests per route.

```sh
docker run --rm -e RAILS_RACK_BENCH=1 -e RAILS_LOG_LEVEL=warn oruby-rails:rails-smoke-orb
docker run --rm -e RAILS_RACK_BENCH=1 -e RAILS_LOG_LEVEL=warn oruby-rails:rails-smoke
docker run --rm -e RAILS_RACK_BENCH=1 -e RAILS_LOG_LEVEL=warn oruby-rails:mri bundle exec ruby run.rb
```

Both ORuby images passed the 22-request JSON CRUD smoke test. Posts and
comments survived a container restart, and SQLite passed its integrity
check after a cascading delete. Project-only AOT held at nine OS threads
through 2,000 additional requests listing 20 posts.

The Linux ARM64 HTTP test used 900 measured requests per route and runtime
with warm keep-alive connections and two Docker CPUs per container. The
containers used identical data with 20 posts. Each entry shows median / p95
latency in milliseconds.

| Route | ORB | Native AOT, project only | Native AOT, all | MRI/Puma |
| --- | ---: | ---: | ---: | ---: |
| `/health` | 0.761 / 2.282 | 0.781 / 2.269 | 1.042 / 3.096 | 0.385 / 0.582 |
| `/posts` | 0.873 / 2.265 | 0.879 / 2.471 | 1.131 / 3.237 | 0.423 / 0.558 |

Project-only AOT cut median HTTP latency by about 22–25% compared with
full AOT on these requests. ORB and project-only AOT were close across
repeated runs. MRI/Puma remained about twice as fast as project-only AOT
at the median. The native generation and build step took 14 seconds for
project-only AOT and 140 seconds for full AOT on this Docker host, with
one Go compiler job and the local build cache.

The guarded Go implementation of `is_a?` took approximately 9 ns on a
warm method cache, compared with 210 ns through ordinary dispatch on the
Apple M4 host. That measures one operation. Most runtime gains on this
fixture came from keeping Rails and its gems in the same bytecode tier.

The full CLI RubySpec comparison covered 33,040 examples with the same
four baseline failures and zero crashes. Seven focused RubySpec files
passed as AOT executables. The broader AOT Fiber test still reproduces
an existing crash during a regexp match-state write under full GC
stress. The pre-change compiler reproduces the same failure.
