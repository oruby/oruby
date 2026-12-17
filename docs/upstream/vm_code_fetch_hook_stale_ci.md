# VM keeps a stale `ci`/`regs` after `code_fetch_hook`

`mrb_vm_exec` caches the current frame in `ci` and `regs`. If a
`code_fetch_hook` runs Ruby that calls deep enough, `cipush` reallocates
`mrb->c->cibase` and the value stack may move too. The loop then carries on
with pointers into freed memory and crashes (SIGSEGV in `mrb_vm_exec`).

Reproduced on `master` 7caf4e9f7 (macOS arm64, clang). Filed as
mruby/mruby#7943 (2026-12-08).

## Example

Build mruby with `conf.defines << 'MRB_USE_DEBUG_HOOK'`, then:

```c
#include <mruby.h>
#include <mruby/compile.h>

static void
hook(mrb_state *mrb, const struct mrb_irep *irep, const mrb_code *pc, mrb_value *regs)
{
  mrb->code_fetch_hook = NULL;   /* run once */
  mrb_funcall(mrb, mrb_top_self(mrb), "deep", 1, mrb_fixnum_value(100));
}

int
main(void)
{
  mrb_state *mrb = mrb_open();
  mrb_load_string(mrb, "def deep(n) = n == 0 ? 0 : deep(n - 1)");
  mrb->code_fetch_hook = hook;
  mrb_load_string(mrb, "p 1 + 1");
  mrb_close(mrb);
  return 0;
}
```

```sh
clang -Iinclude -Ibuild/host/include -DMRB_USE_DEBUG_HOOK t.c build/host/lib/libmruby.a -lm && ./a.out
```

Expected `2`; gets `Segmentation fault: 11`.

## Fix

Read the frame again in the `MRB_USE_DEBUG_HOOK` version of `CODE_FETCH_HOOK`
(`vm_code_fetch_hook_stale_ci.diff`). `code_fetch_hook` exists only under that
define, so builds without it don't change:

```c
#define CODE_FETCH_HOOK(mrb, irep, pc, regs) if ((mrb)->code_fetch_hook) { (mrb)->code_fetch_hook((mrb), (irep), (pc), (regs)); ci = (mrb)->c->ci; regs = ci->stack; }
```

The hook returns to the same frame, so `irep` and `insn` stay valid. Only the
addresses of `ci` and its stack can change. With this change the example
prints `2`, and `rake all test` passes with the default and `host-debug`
configs.
