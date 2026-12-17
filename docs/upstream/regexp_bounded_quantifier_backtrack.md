# mruby-regexp: Bounded quantifiers `{lo,max}` emit flat `RE_SPLIT` chains and backtrack exponentially

Status: **not filed**
Applies to mruby `master` (`644c7c87b`).

## Where

`mrbgems/mruby-regexp/src/re_compile.c`, bounded quantifier compilation (`compile_quantifier`, around lines 4567–4571):

```c
for (int i = lo; i < max; i++) {
  uint32_t split_pos = emit(c, nongreedy ? RE_SPLITNG : RE_SPLIT, 0, 0);
  emit_atom_copy(c, start, atom_size);
  patch(c, split_pos, c->code_len);
}
```

Each optional copy patches its `RE_SPLIT`/`RE_SPLITNG` alternate edge directly to the instruction immediately after that copy (the next optional copy), forming a flat chain of independent choices. When a following lookahead or anchor fails, the backtracker tries every subset of optional copies (`2^(max - lo)` paths) instead of stopping at the first skipped copy.

## Minimal repro

Patterns with a bounded quantifier followed by a lookahead (e.g. Rails route segment constraints) hit the backtracker step limit on short strings like `"org214/"`:

```ruby
/\A(?=.*[a-z])[a-z0-9]{1,20}\/\z/i.match?("org214/")
```

(When a lookahead forces the engine onto the backtracker, a mismatch after the quantifier explores all `2^19` subsets of the 19 optional copies.)

## Fix

Chain the `RE_SPLIT`/`RE_SPLITNG` alternate offsets through the emitted instructions and patch all of them to the end of the quantifier (`c->code_len`), so skipping an optional copy skips all remaining copies (nested structure):

```c
uint32_t chain = UINT32_MAX;
for (int i = lo; i < max; i++) {
  uint32_t split_pos = emit(c, nongreedy ? RE_SPLITNG : RE_SPLIT, 0, chain);
  chain = split_pos;
  emit_atom_copy(c, start, atom_size);
}
while (chain != UINT32_MAX) {
  uint32_t next = c->pat->code[chain].offset;
  patch(c, chain, c->code_len);
  chain = next;
}
```
