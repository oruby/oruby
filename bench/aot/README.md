# AOT benchmarks

Three scripts, each runnable under any Ruby:

| File | What it shows |
|---|---|
| `suite.rb` | loops over numbers, strings and hashes a method builds itself (what the compiler keeps in Go) |
| `suite_oo.rb` | everyday object-oriented code: method calls, ivars, Struct, polymorphism, closures, exceptions, sorting |
| `core_scan.rb` | one line per common core method, to spot pathologically slow ones (compare with CRuby) |

Compare the interpreter, compiled code and CRuby (needs `make bin`):

```sh
ORUBY_BENCH=1 ORUBY_BENCH_SUITE=../bench/aot/suite.rb \
  ORUBY_MRI=/path/to/ruby ORUBY_BENCH_OUT=table.md \
  go test -run TestBenchAOT ./compiler
```

`ORUBY_BENCH_SUITE` defaults to `suite.rb`; `ORUBY_MRI` and `ORUBY_BENCH_OUT` are optional. Timers have 1 ms resolution: quote ratios loosely.
To compare MRI, ORuby (`bin/oruby`), the Ibis interpreter and Ibis AOT in one table with a short summary: `ruby bench/aot/compare.rb` (options: `-n` rounds, `--mri`, `--out FILE`, suite names such as `core_scan.rb`; builds go to `tmp/bench-compare`, the Ibis runner is `ibis_run.go`).
For the core scan: `bin/oruby bench/aot/core_scan.rb` and `ruby bench/aot/core_scan.rb`, then compare line by line.

## Regression guard

`ORUBY_BENCH_GUARD=1` makes the runner fail when compiled code loses its edge: on `suite.rb` it must stay at least 2x faster than the interpreter (1 ms of slack), on `suite_oo.rb` it must not be more than 2.5x slower. The thresholds are loose on purpose (the timer has 1 ms resolution and machines are noisy); a failure means a real regression.

## Differential fuzzing

`ORUBY_FUZZ=<seeds> go test -run TestFuzzAOT ./compiler` generates random programs (`scripts/fuzz_aot_gen.rb`: loops, inlined blocks, local arrays/strings/hashes, integer overflow edges), runs each under the interpreter and as compiled code, and fails on any difference in output. `ORUBY_FUZZ_START`, `ORUBY_FUZZ_METHODS` and `ORUBY_FUZZ_OUT` pick seeds, program size and where failing programs are saved; `ORUBY_MRI=/path/to/ruby` also reports interpreter-vs-CRuby differences.
