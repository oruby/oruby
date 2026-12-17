# Rails routing and controller dispatch profile

## Ibis direct post experiment

The prepared Rails fixture mounts its post read as a Rack endpoint on a
standalone Journey route set. This route has no middleware or authorization
to run before the read. The direct endpoint is enabled only when that exact
Rack application opts in through `IBIS_DIRECT_POST_APP`. It accepts a
canonical `GET /posts/1` without query parameters, an authorization header
or cookies. Rails still handles HEAD, noncanonical paths such as
`/posts/%31`, requests with credentials, misses, errors and writes.
This opt-in is specific to the fixture; an app with middleware,
request-dependent scopes or authorization must retain those checks.

The hand-written control uses the same bound SQL and Go's JSON encoder.
The generated variant uses Ibis's SQL declaration and typed encoder.
Both read on a separate read-only SQLite connection pool. The Rails
comparison uses the original Active Record lease.

```sh
docker build --target ibis -f bench/pure_rails_api/Dockerfile -t oruby-ibis:route-control .
docker run --rm --cpuset-cpus 0 oruby-ibis:route-control \
  -aot -workers 1 -gems-dir /gems -eval-cache /out/ibis.cache \
  -inproc -c 1 -dur 700ms -route 'GET /posts/1' -route-stages
docker run --rm -p 127.0.0.1:18080:8080 oruby-ibis:route-control \
  -aot -workers 1 -gems-dir /gems -eval-cache /out/ibis.cache \
  -addr :8080 -go-post-generated
```

Use `-go-post-control` for the hand-written control or
`-e BENCH_FIXED_POST=1` with the in-process command and without
`-route-stages` for the fixed-response Rails route. The latter still builds
the Rack environment, routes the request through Journey and converts the
Rack response, with the query and JSON prepared before timing.

### Request phases

In one Linux ARM64 run, routing through Rails with a live query averaged
58.1 µs in process. The same route serving a fixed body averaged 35.5 µs,
and the native control averaged 3.6 µs. The instrumented run measured
3.39 µs building the Rack environment, 55.04 µs in the Rails call,
and 0.63 µs converting the response. Within that Rails call, acquiring
the lease and raw connection took 12.45 µs, SQLite and JSON took 6.36 µs,
and releasing the lease took 5.40 µs. The clocks add overhead and the Rails
call includes the nested timings.

### Matched HTTP results

One pinned Linux ARM64 CPU per server, one keep-alive client on separate
CPUs, and three two-second samples with rotated target order. The MRI
comparison used the same prepared Rails route on MRI 4.1.0preview1 + YJIT
and Puma 8.1.2. The table shows the median of the three samples.

| `GET /posts/1` path | p50 | p95 | Requests/s |
| --- | ---: | ---: | ---: |
| Ibis, generated projection over direct Go HTTP | 25 µs | 36 µs | 32,339 |
| Hand-written Go HTTP control | 25 µs | 36 µs | 32,046 |
| MRI + YJIT, prepared Rails route | 40 µs | 70 µs | 18,679 |
| Ibis, typed projection through Rails | 58 µs | 123 µs | 14,436 |

The generated path passed the gate with 37.5% lower p50 and 49% lower p95
than YJIT. Its latency matched the hand-written Go control. The direct
paths matched the Rails status, entity headers and body for the canonical
request, HEAD, encoded and zero-padded IDs, a query string, credential
headers and missing records. Parsed read responses also matched YJIT.
All four variants handled writes and had zero timed HTTP errors.

## MRI + YJIT controls

The controls use the same frozen response with the Rails app called in process,
without sockets. The response path changes by `RAILS_BENCH_MODE`.

| Control | MRI + YJIT (µs/request) | Requests | Difference from previous control |
|---|---:|---:|---:|
| Rails route mapped directly to a Rack callable (`rails-route`) | 4.11 | 730,308 | — |
| Controller action assigning `response_body` (`rails-body`) | 15.67 | 191,407 | +11.56 µs |
| Controller action using `render body:` (`rails-static`) | 17.97 | 166,941 | +2.30 µs |

The first substantial increment is entering the controller path: assigning
`response_body` costs 11.56 µs more than the direct Rack callable in this
measurement. `render body:` adds another 2.30 µs over direct response-body
assignment. This identifies controller dispatch/lifecycle as the first area to
profile further; it does not separate callbacks, instrumentation, and other
controller work.

## Pure AOT controls

In-process (`-aot -inproc -workers 1 -c 1 -dur 3s`) on `oruby_pure` with `railsaot/`:

### `GET /posts/1`

| Control | Pure AOT (µs/req) | Delta vs previous | Allocs/req | Bytes/req | Req/s |
|---|---:|---:|---:|---:|---:|
| Minimal Rack (`rack-static`) | 2.5 | — | 94 | 5,392 | 403,407 |
| Rails route -> Rack callable (`rails-route`) | 11.2 | +8.7 µs | 167 | 11,067 | 88,922 |
| Controller `response_body=` (`rails-body`) | 57.1 | +45.9 µs | 532 | 30,446 | 17,513 |
| Controller `render body:` (`rails-static`) | 64.8 | +7.7 µs | 643 | 35,541 | 15,438 |
| Prepared projection `response_body=` (`projection-body`) | 72.8 | — | 648 | 36,523 | 13,732 |
| Prepared projection `render body:` (`projection`) | 82.1 | +9.3 µs | 759 | 41,657 | 12,188 |
| Stock Rails (`default`) | 124.5 | — | 1,132 | 65,536 | 8,029 |

### `GET /posts`

| Control | Pure AOT (µs/req) | Delta vs previous | Allocs/req | Bytes/req | Req/s |
|---|---:|---:|---:|---:|---:|
| Minimal Rack (`rack-static`) | 2.3 | — | 92 | 5,328 | 436,122 |
| Rails route -> Rack callable (`rails-route`) | 9.1 | +6.8 µs | 153 | 10,158 | 109,349 |
| Controller `response_body=` (`rails-body`) | 56.9 | +47.8 µs | 517 | 29,528 | 17,570 |
| Controller `render body:` (`rails-static`) | 63.1 | +6.2 µs | 628 | 34,625 | 15,852 |
| Prepared projection `response_body=` (`projection-body`) | 81.9 | — | 806 | 40,067 | 12,204 |
| Prepared projection `render body:` (`projection`) | 89.5 | +7.6 µs | 917 | 45,144 | 11,171 |
| Stock Rails (`default`) | 239.9 | — | 2,561 | 139,093 | 4,168 |

Both runtimes agree: controller dispatch (`rails-body` − `rails-route`, +45.9 µs / +365 allocs on `GET /posts/1` and +47.8 µs / +364 allocs on `GET /posts`) is the dominant component.

## Baselines and additional controls

| Measurement | Runtime / path | µs/request | Notes |
|---|---|---:|---|
| Pre-encoded Rails response | Pure AOT Rails | 68.3 | Previously recorded baseline; pure-AOT versions of the three controls above were not measured. |
| Minimal Rack response | Pure runtime | 2.8 | Previously recorded baseline; not the same app path as the Rails controls. |
| Prepared 20-row projection | Pure Rails | 93.1 | Previously recorded end-to-end result, down from 258 µs. |
| `rack-static` mode | MRI + YJIT, `Rack::MockRequest` | 32.99 | Outlier versus the Rails callable control; not a reliable routing comparison. |
| `rails-route` raw `app.call` | MRI + YJIT | 3.38 | Bypasses `Rack::MockRequest`; 888,754 requests. |
| `rack-static` raw `app.call` | MRI + YJIT | 31.87 | Bypasses `Rack::MockRequest`; 94,121 requests; confirms the `rack-static` outlier. |

## Measurement notes

- The Rails controls were warmed up for 2,000 requests and then measured for
  three seconds per mode. YJIT was enabled for every run.
- The displayed control values are from a repeated run; an earlier run measured
  4.02, 15.72, and 17.89 µs/request respectively, showing similar results.
- The pure-AOT control split remains unverified. Therefore, the MRI result is
  evidence for where to investigate next, not proof that the pure-AOT route has
  the same cost breakdown.
- These measurements do not include SQLite or JSON encoding in the frozen
  response controls. Transparent `Model.find` lowering remains outside this
  profiling step.
