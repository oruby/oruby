# `mruby-compiler`: `JMPLINK_START` jump-chain sentinel fails with `"too big jump offset"` past 32 KB of bytecode

Status: **not filed**
Applies to mruby `master` (`644c7c87b`).

## Where

1. `mrbgems/mruby-compiler/src/codegen.c`, `gen_jmpdst` (lines 847–858):

```c
static void
gen_jmpdst(mrc_codegen_scope *s, uint32_t pc)
{
  if (pc == JMPLINK_START) {
    pc = 0;
  }
  uint32_t pos2 = s->pc+2;
  int32_t off = pc - pos2;

  if (off > INT16_MAX || INT16_MIN > off) {
    codegen_error(s, "too big jump offset");
  }
  gen_S(s, (uint16_t)off);
}
```

When `pc == JMPLINK_START` (the end of an unpatched jump chain), `gen_jmpdst` rewrites `pc` to `0` and emits a relative offset `0 - (s->pc + 2)`. Once `s->pc` exceeds `32765` (`-INT16_MIN - 2`), `off < INT16_MIN` triggers `codegen_error(s, "too big jump offset")` even though the sentinel only needs to mark the end of the pending link list (zero offset `0` in `dispatch()`).

2. `mrbgems/mruby-compiler/src/codegen.c`, `PM_ALTERNATION_PATTERN_NODE` (line 3294):

```c
int16_t prev_offset = (int16_t)PEEK_S(s->iseq + left_fail);
int32_t next_addr = (int32_t)(left_fail + 2) + prev_offset;
uint32_t prev_link = (next_addr == 0) ? JMPLINK_START : (uint32_t)next_addr;
```

With a zero-offset end-of-chain sentinel, `prev_link` must check `prev_offset == 0` instead of `next_addr == 0`.

## Minimal repro

Compile a single Ruby scope/method whose bytecode exceeds 32 KB and contains a branch/jump chain (such as a pattern-matching alternation or `if`/`else` chain past 32 KB). `gen_jmpdst(..., JMPLINK_START)` fails with `too big jump offset`.

## Fix

Encode `JMPLINK_START` as a `0` sentinel directly (matching `dispatch()`'s `n == 0` check) and check `prev_offset == 0` when unlinking:

```c
  if (pc == JMPLINK_START) {
    /* The end of a pending jump chain is encoded as a zero offset. */
    gen_S(s, 0);
    return;
  }
```

and at line 3294:

```c
uint32_t prev_link = (prev_offset == 0) ? JMPLINK_START : (uint32_t)next_addr;
```
