# Ibis gate

Decides whether a change makes a real app faster, beyond the run-to-run
noise. Each change runs as an on/off variant of the same binary; a ceiling
fakes a shortcut's full effect first, to show the most it could save.

```sh
# a change behind a switch, against the same binary without it
python3 bench/ibis/gate.py bench/ibis/apps/ducien.json \
    -v base=pure -v skip=pure:ORUBY_IDIOMS_SKIP=camelize

# the gap to MRI 4.0.10 + YJIT (one Puma thread)
python3 bench/ibis/gate.py bench/ibis/apps/campfire.json -v pure=pure -v mri=mri

# Ducien with 2% writes, 4 clients
python3 bench/ibis/gate.py bench/ibis/apps/ducien.json -v pure=pure --mix write -c 4
```

Variants run in alternating rounds (`--rounds`, default 3; `-d` seconds per
run, `-c` clients). The summary gives medians of req/s, p50/p95/p99, errors
and RSS, and each variant's difference to the first one. "beats noise"
means no round of one variant overlapped any round of the other.

- `loadgen/`: the keep-alive load generator (its own module; the gate
  builds it). A mix file has `weight class METHOD path [accept]` lines.
- `apps/*.json`: per app the port, the server commands (`{port}`,
  `{here}`), mixes, loadgen flags and a cleanup command after each run.
  They point at the staging copies in /tmp (`/tmp/ducien-ibis-stage`,
  `/tmp/campfire-ibis-stage`: app/, runtime.env, cookie.txt, serve.sh and
  the pure binary named by `BIN`, `bin-gate` by default). The apps'
  own checkouts are never used.
- `puma-1t.rb`: the MRI baseline's Puma config.

The gate starts and stops its own servers (their process groups) and
refuses to run when the port is taken.
