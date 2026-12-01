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
