# regexp gem

Ruby `Regexp`, `MatchData`, and the regexp-aware `String` methods (`=~`,
`match`, `match?`, `[]`, `slice`, `slice!`, `[]=`, `index`, `rindex`,
`byteindex`, `byterindex`, `sub`, `gsub`, `scan`, `split`, `partition`,
`rpartition`, `start_with?`).

## Engines

| Package | Engine | Imported by | Use |
|---|---|---|---|
| `gem/regexp` | Go `regexp` (RE2) | everything that needs regexps | embedded oruby in Go apps |
| `gem/regexp/full` | mruby's regexp engine in C or Go, regexp2 | `gem/stdlib` (standalone ORuby, compiler) | full Ruby syntax and semantics |

Importing `gem/regexp/full` registers mruby-regexp as the primary engine.
Cgo builds compile the pinned C source. Pure builds use the Go compiler and
executor in `gem/regexp/mrbre`, with Unicode tables generated from the same
source. Go matches use per-search workspace and compiled patterns can be
shared across goroutines.

Pure supports `(?a)`, `(?d)`, and `(?u)`, extended grapheme
clusters (`\X`), and recursion-level backreferences (`\k<name+1>`).
For Windows-31J, Shift_JIS, and EUC-JP, the Go matcher preserves distinct
encoded characters and uses MRI's script properties, standard character
classes, case folds, and word-boundary rules. Matches retain offsets in
the original string.

RE2 and regexp2 handle patterns the primary engine rejects.

Programs that import only `gem/regexp` translate Ruby syntax to RE2 and keep
its linear-time guarantee for untrusted input. Patterns RE2 cannot express
raise `RegexpError`, for example
`lookahead (?=...) requires the full regexp engine`.

### Ruby semantics that differ from RE2 / .NET, handled by the translator

- `^` and `$` are always line anchors; `/m` (and `(?m)`) means "dot matches newline".
- `\w`, `\d` and `\s` are ASCII, and `\s` includes `\v`; `\h` is a hex digit.
- POSIX classes like `[[:alpha:]]` and `\p{Alpha}` are Unicode.
- With named groups, plain `(...)` does not capture.
- `/x` comments and whitespace; `{,n}`; `a{2}+` is a repeat of a repeat.
- Inline option groups `(?imx-imx)` and `(?imx-imx:...)`.

### Needs the full engine (RE2 path)

Lookahead and lookbehind, atomic groups `(?>...)`, possessive quantifiers,
backreferences `\1` and `\k<name>`, `\K`, `\G`, `\Z`, `\R`, `\X`, conditionals,
character class intersection `[a-z&&[^aeiou]]`, and repeat counts over 1000.
RE2 cannot start a search part-way through a string, so `match(re, pos)` with
`pos > 0` and a pattern using `^`, `\A` or `\b` also uses the full engine when
it is loaded.

Recursive subexpression calls (`\g<name>`) and the absent operator
(`(?~...)`) use the mruby engine through `gem/regexp/full`. Both builds
use the same ORuby Regexp and MatchData classes.

Binary, Windows-31J, Shift_JIS and EUC-JP input is matched by encoded character, and
MatchData keeps the original bytes and offsets.

### Regexp.timeout

`Regexp.timeout=` sets the process-wide limit for matching, including existing
regexps. `Regexp.new(source, timeout: seconds)` sets an instance limit. Timed
RE2 and native searches check the deadline during matching. The regexp2
fallback also checks elapsed time, with its internal interruption resolution
limited by regexp2's clock. Exceeding a deadline or the backtracking limit
raises `Regexp::TimeoutError`.

## Tests

`go test ./gem/regexp/...`. See [the engine notes](../../docs/regexp-engines.md)
for the MRI differential tests and Unicode grapheme corpus.
