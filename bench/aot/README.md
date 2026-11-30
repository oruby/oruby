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
For the core scan: `bin/oruby bench/aot/core_scan.rb` and `ruby bench/aot/core_scan.rb`, then compare line by line.
