# Rails routing and controller dispatch profile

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