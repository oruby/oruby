# Regexp engines

`gem/regexp/full` registers mruby-regexp as the primary engine. Cgo uses
mruby's C compiler and executor. Pure uses `gem/regexp/mrbre`, the Go port
of the same bytecode compiler, Pike VM, backtracker, and search windows.
An import of only `gem/regexp` continues to select the RE2 path.

The port tracks mruby revision `a51fac84c`. Run
`go generate ./gem/regexp/mrbre` to regenerate the Unicode 17.0.0
character type, property, script, and simple case-folding tables directly
from the pinned mruby headers. The port always has Unicode data.
The executor also incorporates the capture-sensitive empty-iteration fix
from `scripts/mruby_vm_compat.rb` and polls the search deadline.

The Go engine keeps compiled programs immutable. It borrows workspace
from a `sync.Pool` for each search. Boolean searches such as `match?`
can reuse that workspace without allocating capture results. Searches
that return offsets allocate the result slice so the caller owns it.
`String#rindex` binds `\G` to the requested origin while it moves its
candidate position backwards. The Go executor accepts that origin directly.

## MRI compatibility in Go

The Go engine accepts `(?a)`, `(?d)`, and `(?u)` as scoped groups or as
options for the remainder of an enclosing group. A trailing `/u` sets a
fixed UTF-8 encoding. The compiler builds the selected character-class and
boundary rules into the bytecode.

For Windows-31J, Shift_JIS, and EUC-JP, the Go adapter selects an
encoding-specific compiled pattern. It encodes each Japanese character
code as a distinct internal rune, leaving ASCII syntax intact. The matcher
can distinguish two legacy characters that share a Unicode mapping, such as
Windows-31J `81 E0` and `87 90`. MatchData reports positions and slices in the
original subject. The generator reads the Japanese script and case-fold
tables from MRI 4.1.0-preview1. The main UTF-8 and binary matcher loops use
their existing input representations.

Pure Strings retain Japanese encoding tags and can convert to and from
UTF-8 using the runtime's existing codecs. The regexp representation is
independent of the `String#encode` conversion.

The Go engine's `\X` matches one extended grapheme cluster and can be
combined with the absent operator and other native syntax. Its property
tables come from Unicode 17.0.0. A recursion-level reference such as
`\k<name+1>` uses capture history tracked on the backtracking undo stack.
Successful lookarounds retain captures, and failed alternatives restore
the earlier history. The compiler also records the nested-repeat warning
for a range followed by `+`. Pure Kernel warnings honor Ruby's redirected
`$stderr`. The eval sidecar places startup warnings before the first
rewritten statement and preserves the compiler's bytecode for anonymous
argument forwarding.

The independent MRI checks cover inline modes, legacy literals and escapes,
ranges, script properties, case folding, `\X`, and signed recursion levels.
An exhaustive MRI script-property comparison covered 40,836 characters
and 245,016 checks across the three Japanese encodings, with zero
differences. Unicode GraphemeBreakTest covers all 766 cases. Set
`ORUBY_REGEXP_TABLE_SOURCE` to a directory containing the pinned input files
to regenerate the extension tables offline.

```sh
go generate ./gem/regexp/mrbre

ORUBY_MRI="$HOME/.local/share/mise/installs/ruby/4.1.0-preview1/bin/ruby" \
  CGO_ENABLED=0 go test -count=1 -tags oruby_pure ./gem/regexp/full

ORUBY_GRAPHEME_TEST=/path/to/GraphemeBreakTest.txt \
  go test -count=1 ./gem/regexp/mrbre -run TestUnicodeGraphemeBreakCorpus
```

In five alternating runs of the UTF-8 AOT benchmark, the median short
`match?` miss went from 138 to 144 ns, capture matching went from 749 to
751 ns, and long case-insensitive search stayed at 2,373 ns. The before
and after samples overlapped on all three. The C reference comparison
still passed all 609,640 searches. A 15-second fuzz recheck completed
226,339 executions.

The follow-up pure RubySpec replay ran 3,809 files. Regexp, MatchData,
and StringScanner failures and errors fell from 149 to 105 against the
earlier full Go-port run. The repetition spec passed all 69 expectations.
The whole suite reported 16,082 failures and errors, down from 16,195,
with the same 72 files missing a tally. `IO#read` reported four additional
failures because it retains EUC-JP when a UTF-8 internal encoding is
requested. The extra SecureRandom failure reproduced on the earlier
binary in an isolated rerun. The replay used the existing scratch
native-width `pack("j")` overlay and split the generated startup tables
into bounded initialization functions.

## Pure IO, SecureRandom, and MatchData follow-up

A focused RubySpec replay covered 116 files. Regexp, MatchData and
StringScanner failures and errors fell from 105 to 64. The fixes cover
MatchData accessors, named captures, deconstruction and allocation,
plus Regexp initializer visibility. They run outside the regexp VM.

Pure `IO#read` now uses the internal encoding for unbounded reads and
retains byte-oriented behavior when a length is supplied. All 14
EUC-JP-to-UTF-8 cases that failed in the previous replay passed.
The broader read spec still reports 148 failures and errors.

All five SecureRandom files passed. SecureRandom returns ASCII-8BIT
strings and samples bounded integers directly from the cryptographic
random reader. The existing formatter uses that integer sampler for
floats and ranges.

The benchmark executable grew by 17,840 bytes (0.09%) with all three
fixes. Linked regexp text accounts for about 5 KiB of that increase.
In five alternating runs with `GOMAXPROCS=1`, named captures measured
537 and 533 ns/op and ordinary capture matching measured 1,086 and
1,092 ns/op. Scan and named-capture timings varied more with the
default Go scheduler setting, with overlapping samples. The matching loops did not change in this follow-up.

## C differential tests

The cgo tests compare compile outcomes, the C diagnostic, capture names,
match errors, and byte offsets against the C engine. The external corpus
combines mruby-regexp's `tools/difftest` patterns and Unicode classifiers,
static regexp literals and constructor calls from its own tests and from
the ruby/spec regexp, MatchData, String and StringScanner directories.

```sh
ruby="$HOME/.local/share/mise/installs/ruby/4.1.0-preview1/bin/ruby"
corpus=$(mktemp)
"$ruby" gem/regexp/full/testdata/mrbre_corpus.rb \
  mruby/mrbgems/mruby-regexp ../oruby_test/spec/ruby > "$corpus"
ORUBY_MRBRE_CORPUS="$corpus" go test ./gem/regexp/full -count=1 -run 'TestMrbre.*Corpus' -v
go test ./gem/regexp/full -run '^$' -fuzz '^FuzzMrbreNative$' -parallel 1 -fuzztime 35s
go test -race ./gem/regexp/mrbre -run TestConcurrentMatch
```

## Results on Apple M4

The C differential run covered 8,378 pattern and flag pairs, 105 Unicode
classifiers, and 609,640 searches. Go fuzzing completed 579,729 executions
across a 35-second run and a 15-second recheck. The race detector passed the concurrent matcher test.

The focused pure AOT run covered 260 regexp, MatchData, String, and
StringScanner files. It cleared four failures, including both failures in
`empty_checks_spec.rb`, which completed all 89 expectations. The full pure
AOT run covered 3,809 files. It cleared five regexp failures, and the same
72 files missed a tally on both builds. An extra `Array#sample` failure and
a change in failing `SecureRandom.random_bytes` examples reproduced on
both builds in repeated runs. Total reported failures and errors moved
from 16,199 to 16,195.

The cgo suite reported the same two existing failures in 3,809 files.
`make test` and cgo `go vet ./...` passed. The pure runtime and regexp
packages passed vet with `oruby_pure` alone and with each profiler tag.
A repository-wide cgo-disabled vet is blocked by the existing
`gem/zlib/internal/native` build constraints.
The pure spec runners used the same `-runtime pure` generated sources on
both sides with `gem/stdlib` and `gem/signal` imported. Both runners used
a scratch overlay for native-width `Array#pack("j")` on arm64 so MSpec could
start, and the same eval compiler for dynamic source.

The pure `rxbench.rb` runs use the same AOT build, with only the old engine
registration overlaid for the baseline. Output formatting was changed in
the scratch copy because the pure AOT runner does not provide `printf`.

| Ruby benchmark, ns/op | Previous pure | Go port | C engine |
|---|---:|---:|---:|
| Anchored digits | 275 | 389 | 907 |
| Short `match?` miss | 146 | 134 | 934 |
| Captures | 434 | 699 | 1,452 |
| HTML escaping with `gsub` | 13,901 | 11,981 | 23,904 |
| Comma and space split | 1,070 | 1,122 | 2,152 |
| Word scan | 1,636 | 1,607 | 3,525 |
| Literal search on 5.4 KB | 6,342 | 6,122 | 4,192 |
| `/NEEDLE/i` on 5.4 KB | 47,316 | 2,388 | 1,481 |
| Substitution with a block | 935 | 751 | 2,219 |
| Named captures | 423 | 549 | 1,591 |
| End-anchored alternation on 5.4 KB | 92,770 | 2,730 | 1,565 |
| Lookahead | 543 | 694 | 983 |

The Go-only boolean benchmarks reported zero allocations per operation.
The CPU profile was led by the Pike VM's input walk and thread closure,
the backtracking loop, and Go's byte search.

The staged the Rails test application `/u/` benchmark alternated two eight-second runs per
engine with one client thread. All four returned HTTP 200 and the same
masked body SHA-256,
`fc8270d13d929bd2bfe6e2c9a143bd215bcc71ee7a475c13b1ddefbf6bfa5d98`.

| Engine | p50 latency, ms | CPU time, ms/request | Requests in eight seconds |
|---|---:|---:|---:|
| Previous pure, run 1 | 16.28 | 17.65 | 451 |
| Go port, run 1 | 16.17 | 17.44 | 454 |
| Previous pure, run 2 | 16.67 | 17.84 | 440 |
| Go port, run 2 | 16.66 | 17.57 | 448 |

The average of the p50s moved from 16.48 to 16.42 ms, a 0.4% reduction.
Average CPU time per request fell 1.4%. Both are within the fixture's
±1.5% noise.

## Fallbacks

The Ruby translator, RE2, and regexp2 still provide fallback coverage for
constructs the primary engine rejects. The older bounded call translation
also remains available through regexp2. Inline range options, grapheme
clusters, and recursion-level backreferences are extensions of the Go
engine. The C differential tests use the C-compatible `mrbre.Compile`
entry point.

Removing the legacy engines would remove the approximately 44 KiB in
`translate.go` and `calls.go`, the regexp2 adapter and module, and the
documented RE2-only path for embedders importing `gem/regexp`. Some syntax
currently handled by fallback would then raise `RegexpError`. Go's
standard `regexp` package may still be linked by other dependencies.
In the measured the Rails test application binary, `go tool nm -size` accounted for 289 KiB in
regexp2 symbols and 49 KiB in translator symbols. These are linked symbol
sizes. An exact binary saving would require a relink. Adding the Go engine
alongside the fallback grew the the Rails test application executable by 326 KiB.

Selecting the Go engine for cgo builds would remove the cgo call and the
C engine's global mutex from searches. In the same cgo test process,
four workers matching short captured strings took 108–113 ns/op with the
Go engine and 519–532 ns/op with the C engine. With one worker, the same
search measured 279–284 ns/op in Go and 287–307 ns/op in C. These benchmark
numbers cover the engine calls. The C engine remains available as the
differential reference.
