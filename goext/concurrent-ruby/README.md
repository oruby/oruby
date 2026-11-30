# Go-backed concurrent-ruby primitives

This experimental ORuby extension implements `Concurrent::Map`,
`AtomicBoolean`, `AtomicFixnum`, `AtomicReference`, `ThreadLocalVar`, and
`ReadWriteLock`. The Rails Docker fixture uses upstream
`concurrent-ruby` 1.3.8 by default.

## Correctness findings

- `Concurrent::Map#compute_if_absent` serializes competing initializers.
  Other Ruby threads wait through ORuby's scheduler. A competing fiber on the
  same thread receives `ThreadError` because it can prevent the initializer
  from resuming. An exception in the initializer releases the map for a retry.
- `AtomicReference#compare_and_set` uses object identity for nonnumeric
  values. Numeric comparison, including the NaN case, follows the tested
  upstream behavior. Ruby equality runs before the atomic identity check and
  store.
- Map slots release replaced and deleted objects. Thread-local cells release
  overwritten values, restore the previous value after a temporary binding,
  and release the thread's values on exit. Iteration keeps its snapshot
  reachable if a callback mutates the map and starts GC.
- The contention tests exposed a scheduler race. `ThreadWait` now captures
  the caller's context before releasing the VM lock, and cancellable waits
  can time out without being counted as deadlocked.

The [regression suite](concurrent_ruby_test.go) passed 20 consecutive runs
under the race detector. The root and `goext` modules passed `go test ./...`
and `go vet ./...`.

```sh
cd goext
go test -race -count=20 ./concurrent-ruby
```

## Rails smoke experiment

The complete Go replacement linked, then failed during Rails boot. I18n
1.15.2 requires `concurrent/hash` to store translations by locale. The
prototype does not provide that feature. Upstream 1.3.8 defines
`Concurrent::Hash` as a subclass of Ruby's `Hash` on ORuby and MRI. A
compatibility implementation could use the same subclass and preserve the
default block I18n uses to initialize missing locales. ActiveSupport also
requires `concurrent/utility/processor_counter`, so the first boot error
does not establish the full set of missing features.

The benchmark used one project-only native AOT image on Linux ARM64. It
kept upstream 1.3.8 and switched `Map`, `AtomicBoolean`, and
`ThreadLocalVar` to the Go implementations before Rails boot in the
experimental mode. Both modes passed all 22 SQLite-backed JSON CRUD checks.
The image was 120.2 MB as reported by `docker image inspect`.

| Measurement | Upstream Ruby | Go primitives |
| --- | ---: | ---: |
| In-process Rack `/health` | 0.579 ms | 0.571 ms |
| In-process Rack `/posts` | 0.573 ms | 0.567 ms |
| HTTP `/health` median | 0.789–0.822 ms | 0.780–0.786 ms |
| HTTP `/posts` median | 0.898–0.908 ms | 0.874–0.883 ms |

Rack results are medians of three fresh processes per mode, each timed over
five batches of 1,200 requests per route. The two HTTP runs each measured
3,000 requests per route and mode on a warm keep-alive connection. The
`/posts` database contained 20 posts. Rack improved by about 1–1.5%.
Measured HTTP request rates rose about 10% for `/health` and 1–4% for
`/posts` in this single-connection test. The `/posts` p95 improved in one
run and worsened in the other. Parallel throughput was outside this test.

The local, Git-ignored directory `tmp/rails-concurrent-test/` contains
`Dockerfile`, `Hybrid.Dockerfile`, `bench-hybrid.sh`, `full-boot.log`,
`rack.log`, and both HTTP result logs. The benchmark and CRUD harnesses
come from the [Rails Docker example](../../examples/rails-docker/README.md).

## Go-only follow-up

Consider [`sync.Map`](https://pkg.go.dev/sync#Map) for Go-owned caches
shared across workers, especially when entries are written once and read
frequently. Keep keys and values Go-owned and materialize Ruby values in
the worker's own runtime. Benchmark against a typed Go map under the
intended workload.

A storage swap inside the current `MrbState` offers little room to reduce
contention because that state already serializes Ruby access. `LoadOrStore`
publishes a value atomically, but callers can still compute competing values
before publishing. A Ruby hash backed by Go also needs Ruby key hashing and
equality, insertion order, default blocks, callback reentrancy, and GC
visibility for live Ruby objects. These design questions are deferred to
the Go-only compiler and runtime research.
