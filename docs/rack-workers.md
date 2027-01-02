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

A private Rails 8 test application (public pages, PostgreSQL) on a 10-core Mac, December 2026:

| Setup | req/s at 4 / 8 / 16 clients | RSS |
|---|---|---|
| 1 process | 714 at 4 clients | 441 MB |
| 4 processes | 1750 / 1886 / 1893 | 1741 MB |
| 1 process, `ORUBY_WORKERS=4` | 2062 / 1942 / 2043 | 1215 MB |
| 1 process, `ORUBY_WORKERS=8` | 2386 / 2451 at 8 / 16 clients | 2320 MB |
| MRI 4.1 interpreter, Puma 4 workers | 1786 | 984 MB |

A process holds its live Go heap about twice over (the GC headroom,
`GOGC=100`), plus about 90 MB for the binary and the Go runtime. The Rails test application's
live heap is 171 MB. Each additional in-process worker adds about 128 MB of
live heap, because the workers share the code.

Campfire (Rails 8.2.0.alpha, SQLite, signed in), same Mac, January 2027, 4
workers and 8 clients, requests per second:

| Page | pure, `ORUBY_WORKERS=4` | MRI 4.0.10 interpreter | MRI with YJIT |
|---|---|---|---|
| room, from the app's page cache | 5650 | 3560 | 5050 |
| profile, rendered | 730 | 720 | 1090 |

Workers take requests from one Go HTTP server, so the shorter the Ruby part
of a request, the more pure gains from cores. Full renders scale as MRI's do.

## Simple routes

With `fastpath: simple_routes: true` in `oruby.yml`, Go answers the routes of
a Rails app that Rails itself answers, always the same way: the health check
(`rails/health#show`) and redirects to a fixed address. They then need no
interpreter: 70,000 requests per second for `/up` with one worker, instead of
2,300.

- The server finds the routes in the app's route set when it starts. A route
  that an earlier one may take, one with a constraint, a block or a
  parameter, and a health check with callbacks of the app are left out.
- All middleware must be Rails' own. Name middleware of the app or of gems
  that has no part in these answers in `simple_routes_ignore: [Name, ...]`.
  Middleware that counts, blocks or authenticates requests must not be there.
- Rails would log a redirect, so redirects count only when the log level is
  above info; the health check also when it is
  `config.silence_healthcheck_path`.
- Ruby gives the first two answers to each kind of request (host, scheme,
  `Accept`), and one every second after that. Go repeats it in between, with
  its own `X-Request-Id` and `X-Runtime`. When two answers differ, the path
  is Ruby's until the server restarts. When Ruby hangs, so does the health
  check.
- A request with a cookie, a query, a condition or a header the server does
  not know is Ruby's.
- `ORUBY_SIMPLE_ROUTES=log` prints the routes found, or why there are none;
  `off` turns them off.

Routes that run the app's own code, signed in or not, stay in Ruby.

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
`Server#run` to this attach mode. The `main.go` that `oruby build
--target=ibis` generates starts that many interpreters.

Only a server gets workers: the others start when the first one calls
`Server#run`. A command such as a migration runs once, whatever
`ORUBY_WORKERS` says.

Use in-process workers when:

- memory per core matters (they used 30% less than processes in the
  measurements above);
- the app was checked against the risks below, ideally with a `-race`
  build under load.

Choosing the number of workers:

- Use at most the number of cores left after the database and the other
  services on the machine.
- Throughput rose 4.3x from 1 to 4 workers in the Rails test application, but only 1.2x more
  from 4 to 8 on a 10-core machine that also ran PostgreSQL and the load
  generator.

Only the pure runtime is supported. With cgo, `OpenShared` opens unrelated
states, so the workers share no code; that setup is untested.

### Risks

- **Less isolation.** A Go fatal error or running out of memory ends the
  whole process. A Ruby error or a Go panic ends only its worker, which is
  started again (see below).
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
  workers. the Rails test application's pages showed no races (4 parallel boots and 8,000
  requests); other code paths have not been checked.
- **Boot.** The first worker boots alone and serves as soon as it can; the
  others then boot at the same time. Each worker has its own database pool, so
  the connection count is workers × pool size, as with processes.
- **One Go GC.** The heap headroom is shared, and so is the GC's CPU time. A
  worker that allocates heavily makes the collector run sooner for all of
  them.

## When something fails

### What one error takes down

| Error | Effect |
|---|---|
| A Ruby exception in a request | Only that request fails: it gets a 500 and the error is logged. The worker serves the next request. |
| A Go panic in gem code called from Ruby | The VM recovers it and raises a Ruby `RuntimeError` ("Go panic: …"). Only that request fails. |
| A request that never ends | `Timeout` interrupts busy code too. Without one, that worker stays busy and the others keep serving. |
| A Ruby error or Go panic that ends a worker's server loop | That worker is closed and started again; its request gets a 500 and the others keep serving. |
| The first worker's boot fails | The program ends with that error, as with one worker. |
| `exit` outside a request, or a signal, in any worker | The program ends. Requests that run may finish, for up to 8 seconds. |
| A Go panic in a goroutine a gem starts itself; a Go fatal error (out of memory, concurrent map write, a stack over 1 GB) | The whole process ends. Go cannot recover a panic from another goroutine, and nothing can catch a fatal error. |

With processes, the last row ends only the process it happens in.

### Restarting

- **A failed worker restarts by itself,** after 1 second, then 2, 4 and up to
  30 when it keeps failing. The address belongs to no worker, so requests wait
  for the others meanwhile. Closing a worker ends its threads, closes its
  database connections and frees its memory (Campfire: no growth after 12
  restarts). A thread stuck in Go code cannot be ended: after 10 seconds it is
  left behind, with that worker's memory, and a line on stderr says so.
- **A worker stuck in a request** is not restarted. Use `Timeout` or
  `Rack::Timeout`.
- **Restart the process.** Let a supervisor (systemd, a Docker restart
  policy, Kubernetes) start it again. A the Rails test application process boots in a few seconds.
  To keep serving during a restart, run at least two processes behind a load
  balancer.
- **Mix processes and workers,** for example 2 processes × 4 workers. A crash
  then takes down half the capacity, and memory stays close to the
  workers' figure.
- **Restarting one worker** inside the process is not implemented. A worker
  that ends on a Ruby error, or on a panic on its own goroutine, could be
  closed and booted again on the same `SharedRuntime` (cheaper than a first
  boot, as the code is loaded). This would never cover the last row of the
  table.

### Crash reports (optional, for debugging)

None of these is on by default.

| Setting | Effect |
|---|---|
| `GOTRACEBACK=all` | Go's own setting. A crash report has the stacks of all goroutines (so every worker's), not only the failing one's. |
| `GOTRACEBACK=crash` | As `all`, then the process aborts so the OS writes a core dump, which `dlv core` can open. Core dumps must be enabled (`ulimit -c unlimited`). |
| `ORUBY_CRASH_LOG=path` | Appends the crash report to `path` as well as stderr: an unrecovered panic or a Go fatal error. Each start writes a line with the process id and time, so a report can be matched to its run. Without `GOTRACEBACK`, it also turns on `all`. |
| `ORUBY_PANIC_STACK=1` | Prints the Go stack of a panic the VM recovers into a Ruby `RuntimeError`. Otherwise only the Ruby backtrace is kept. |

Without any of these, Go still prints the report of a crash to stderr,
with the failing goroutine's stack. Under a supervisor that keeps stderr,
that is usually enough.

#### Under Docker and Kamal

Docker keeps the stdout and stderr of a container's main process. Rails logs
(`RAILS_LOG_TO_STDOUT`) and Go crash reports (stderr) end up in the same
container log:

- `kamal app logs` shows it from every host: `-f` follows it, `-n 500`
  shows more lines, `--grep "fatal error"` searches, `--since 1h` limits
  the time.
- On a host, `docker logs <container>` shows the same thing.

Where a report survives, and where it may not:

- **The container restarts after a crash.** Kamal starts app containers
  with a restart policy, so Docker restarts the same container. Its log
  keeps the crash report, followed by the next boot.
- **Deploys replace the container.** Kamal stops the old container and keeps
  a few stopped ones (`retain_containers`). `docker ps -a` lists them, and
  `docker logs` reads them until they are pruned.
- **The log rotates by size.** The default `json-file` driver keeps a
  limited amount of log per container (set in `logging:` in
  `config/deploy.yml`). Request logs can push out a crash report, and a
  `GOTRACEBACK=all` report with many goroutines is long.

To keep crash reports regardless, write them to a file on a volume:

```yaml
# config/deploy.yml
env:
  clear:
    ORUBY_CRASH_LOG: /rails/log/crash.log
volumes:
  - /var/log/app:/rails/log
```

The file stays on the host across restarts, deploys and log rotation. Kamal's
`logging:` setting can also send container logs to `journald`, `syslog` or a
log service.

What a report cannot show:

- **Ruby methods.** Interpreted Ruby appears as VM functions
  (`vmExecLoop`, …). Compiled Ruby appears under generated names
  (`g000.Mod_0_IRep_0`) that map to Ruby files only through the generated
  `main.go`.
- **The request being served.** No code runs at a fatal error. To know
  which request it was, log requests as they start, for example at debug
  log level.

## GC tuning (either setup)

Go's GC lets a process grow to about twice its live heap. A lower `GOGC`
trades throughput for memory (single the Rails test application process, 4 clients):

| Setting | req/s | RSS |
|---|---|---|
| default (`GOGC=100`) | 736 | 448 MB |
| `GOGC=75` | 722 | 396 MB |
| `GOGC=50` | 693 | 348 MB |
| `GOMEMLIMIT=320MiB` | 671 | 335 MB |

With in-process workers, `GOGC=75` took 4 workers from 1263 MB to 1104 MB
of RSS at 1.5% less throughput. Set `GOMEMLIMIT` well above the live heap:
too close, and the GC runs all the time (the Rails test application at 250 MiB served 64 req/s).
