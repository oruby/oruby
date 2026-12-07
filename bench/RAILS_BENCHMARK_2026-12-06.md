# Rails benchmarks, 2026-12-06

Apple M4, Linux ARM64 Docker Desktop. The ORuby and Ibis images were built
from the working tree on branch `ibis`; the tree contained uncommitted changes.
MRI was 4.1.0 preview 1 with YJIT; Rails was 8.1.4.1.

## Rails controller fixture: ORuby vs MRI

`examples/rails-bench` runs requests in process through Rack against SQLite.
The current cgo ORuby ORB image and the existing MRI fixture image used two
CPU cores each and ran sequentially, twice each, with 300 requests per route.
The figures are the mean of the two reported mean latencies, in microseconds.
The harness checks each response's status and an expected body fragment; it
does not establish byte-for-byte body parity. Boot times include database seeding.

| Route | MRI + YJIT | ORuby ORB |
|---|---:|---:|
| GET /health | 88 | 380 |
| GET /posts HTML | 1,412 | 11,364 |
| GET /posts.json | 276 | 3,310 |
| GET /posts/7 HTML | 605 | 3,265 |
| GET /posts/7.json | 296 | 1,997 |
| PATCH /posts/7.json | 192 | 1,180 |
| POST /posts.json | 257 | 1,294 |
| POST comment JSON | 346 | 1,590 |

## Prepared-query fixture: Ibis vs MRI

`bench/pure_rails_api` uses explicit prepared Rack projection endpoints, not
the controller routes above. Ibis used app AOT, a pure Go runtime and the
fixture's typed JSON projection. MRI used Puma and YJIT. Each server had one
CPU and one worker; the host client reused HTTP connections. After 300 warmup
requests, three alternating rounds of 1,200 requests produced these medians
of the per-round values. Response bodies matched byte-for-byte on both routes.

| Route | MRI p50 / p95 | Ibis p50 / p95 | MRI / Ibis requests per second |
|---|---:|---:|---:|
| GET /posts/1 | 230 / 293 µs | 210 / 248 µs | 4,087 / 4,614 |
| GET /posts | 248 / 323 µs | 215 / 260 µs | 3,801 / 4,508 |

The full Ibis fixture image could not be built: its `/posts_html` training
request returned HTTP 500 with a Go nil-pointer panic in Rack body collection.
The JSON comparison used a build stopped before that training step, with the
runtime eval compiler enabled. It does not include recorded compiled templates
or the full image's eval cache. Do not extrapolate the JSON results to ordinary
Rails controllers or to production Ducien.

Raw logs from this run are in `/tmp/oruby-bench-20261206/` while that temporary
directory exists. The previous production Ducien staging directory was absent;
no production app or database was modified.

## Staged Ducien production app

A fresh copy of Ducien's app, config, db and lib was staged under
`/tmp/ducien-bench-current`, with its production Vite manifests copied into
the staging directory. Four separate local PostgreSQL databases were created
from schema-only dumps; no existing Ducien database was modified. MRI 4.0.10
with YJIT, the current app-only Ibis build and current cgo ORuby ORB ran on
macOS on Apple M4, with one Puma thread for MRI and `GOMAXPROCS=2` for Ibis
and ORuby. This differs from the
Linux Docker benchmarks above and should not be compared as a controlled A/B
against earlier runs.

Each route used 150 warm-ups and three alternating rounds of 500 sequential
keep-alive requests. Cells show the median of the rounds' p50 and p95. Bodies
matched across all three runtimes after masking the CSRF meta token.

| Route | MRI + YJIT p50 / p95 | Ibis p50 / p95 | ORuby p50 / p95 | MRI / Ibis / ORuby req/s |
|---|---:|---:|---:|---:|
| `/up` | 0.177 / 0.240 ms | 0.457 / 0.501 ms | 0.753 / 0.871 ms | 5,257 / 2,078 / 1,140 |
| `/en/privacy` | 0.869 / 1.099 ms | 2.243 / 2.684 ms | 5.055 / 7.073 ms | 1,100 / 400 / 181 |
| `/en/about` | 0.942 / 1.152 ms | 2.250 / 2.495 ms | 5.972 / 7.724 ms | 1,027 / 402 / 156 |

Raw output is in `/tmp/ducien-bench-current/three-way.log` while the temporary
directory exists. Both public pages use the staged manifests and empty
schema-only databases, not production data.
