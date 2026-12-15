# Serving on several cores: processes or in-process workers

A pure (Ibis) interpreter runs one Ruby thread at a time. A Rack app on
`ORuby::Rack::Server` (`Rack::Handler::ORuby`) therefore uses about one
core, however many requests arrive. There are two ways to use more cores:

- **Processes.** Start the binary several times behind a load balancer.
  This is the default and the safest option.
- **In-process workers.** One process runs several interpreters on the
  same port (`ORUBY_WORKERS`). It needs less memory and serves more
  requests per second, but the interpreters are not isolated from each
  other.

Ruby threads in one interpreter (`RAILS_MAX_THREADS`) do not add cores.
They only let one request run while another waits for the database or the
network.

## Measurements

Ducien (Rails 8, public pages, PostgreSQL) on a 10-core Mac, December 2026:

| Setup | req/s at 4 / 8 / 16 clients | RSS |
|---|---|---|
| 1 process | 714 at 4 clients | 441 MB |
| 4 processes | 1750 / 1886 / 1893 | 1741 MB |
| 1 process, `ORUBY_WORKERS=4` | 2062 / 1942 / 2043 | 1215 MB |
| 1 process, `ORUBY_WORKERS=8` | 2386 / 2451 at 8 / 16 clients | 2320 MB |
| MRI 4.1 interpreter, Puma 4 workers | 1786 | 984 MB |

A process holds its live Go heap about twice over (the GC headroom,
`GOGC=100`), plus about 90 MB for the binary and the Go runtime. Ducien's
live heap is 171 MB. Each additional in-process worker adds about 128 MB of
live heap, because the workers share the code.

## Processes

Run one copy of the binary per core you want to use, each on its own port,
behind nginx, HAProxy, a container orchestrator or similar. Each process
boots and runs on its own. A crash or a memory leak stays in one process,
and a supervisor can restart that process alone.

Use processes when:

- the app or its gems change process-wide state (see the risks below);
- one failing worker must not take the others down;
- memory is not the limit.

## In-process workers

```sh
ORUBY_WORKERS=4 ./app server
```

The program boots `ORUBY_WORKERS` interpreters, each in its own goroutine.
They share one `pure.SharedRuntime`, which holds the symbol table, the
parsed and decoded bytecode, and the object shapes. Each interpreter boots
the app itself and has its own Ruby heap, classes, globals and database
connection pool. The first interpreter to call `Server#run` listens on the
address. The others take requests from its queue and serve them with their
own app. A request goes to whichever interpreter is free.

`gem/rack` reads `ORUBY_WORKERS` (any value above 1) to switch
`Server#run` to this attach mode. The program must create the interpreters
itself: `orubyc` does not generate this yet. For a compiled app, a file next
to the generated `main.go` can start them before `main` runs:

```go
func init() {
	n, _ := strconv.Atoi(os.Getenv("ORUBY_WORKERS"))
	if n < 2 || (len(os.Args) > 1 && os.Args[1] != "server") {
		return
	}
	shared := oruby.NewSharedRuntime()
	done := make(chan int, n)
	for i := 0; i < n; i++ {
		go func() {
			mrb := oruby.OpenShared(shared)
			mrb.DefineGlobalConst("ARGV", mrb.Value(os.Args[1:]))
			_, err := Run(mrb) // the generated entry: boots the app, ends in Server#run
			code := 0
			if err != nil {
				code, _ = mrb.ReportException(os.Args[0], err)
			} else {
				code = mrb.FinishProgram(os.Args[0])
			}
			done <- code
		}()
	}
	os.Exit(<-done) // the first interpreter that ends ends the process
}
```

Here `oruby` is `github.com/oruby/oruby/pure`. Set `$0` as the generated
`main` does.

Use in-process workers when:

- memory per core matters (they used 30% less than processes in the
  measurements above);
- the app was checked against the risks below, ideally with a `-race`
  build under load.

Choosing the number of workers:

- Use at most the number of cores left after the database and the other
  services on the machine.
- Throughput rose 4.3x from 1 to 4 workers in Ducien, but only 1.2x more
  from 4 to 8 on a 10-core machine that also ran PostgreSQL and the load
  generator.

Only the pure runtime is supported. With cgo, `OpenShared` opens unrelated
states, so the workers share no code; that setup is untested.

### Risks

- **No isolation.** A Go panic, a fatal error, or one interpreter running
  out of memory ends the whole process. A single worker cannot be
  restarted: restart the process, and run more than one process if you
  need availability while it restarts.
- **Process-wide state.** Several things belong to the process, not to an
  interpreter, so every worker sees what one of them changes:
  - `ENV`;
  - the working directory (`Dir.chdir`);
  - `umask`;
  - signal handlers (`trap`);
  - `$stdout` and `$stderr` file descriptors;
  - `at_exit` and `exit` (an `exit` in one worker ends the process).

  An app that changes these after boot, or a gem that does, can affect
  requests in the other workers.
- **Go gems.** Package-level variables in Go gems (caches, counters) are
  shared by all interpreters. A gem written for one interpreter per process
  may race. Run a `-race` build of the app under load before relying on
  workers. Ducien's pages showed no races (4 parallel boots and 8,000
  requests); other code paths have not been checked.
- **Boot.** All workers boot at the same time, so boot uses about as much
  memory as the workers do after warm-up (Ducien with 4 workers: about
  970 MB right after boot). Each worker has its own database pool, so the
  connection count is workers × pool size, as with processes.
- **One Go GC.** The heap headroom is shared, and so is the GC's CPU time. A
  worker that allocates heavily makes the collector run sooner for all of
  them.

## GC tuning (either setup)

Go's GC lets a process grow to about twice its live heap. A lower `GOGC`
trades throughput for memory (single Ducien process, 4 clients):

| Setting | req/s | RSS |
|---|---|---|
| default (`GOGC=100`) | 736 | 448 MB |
| `GOGC=75` | 722 | 396 MB |
| `GOGC=50` | 693 | 348 MB |
| `GOMEMLIMIT=320MiB` | 671 | 335 MB |

With in-process workers, `GOGC=75` took 4 workers from 1263 MB to 1104 MB
of RSS at 1.5% less throughput. Set `GOMEMLIMIT` well above the live heap:
too close, and the GC runs all the time (Ducien at 250 MiB served 64 req/s).
