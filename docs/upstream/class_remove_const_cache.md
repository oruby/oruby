# mruby: `remove_const` does not clear the constant cache

Status: **not filed**. Found 2026-11-20. Repro verified 2026-12-08 against mruby master a51fac84c, unmodified, default build config: it prints 1 and 5. The earlier repro here (`A::X`, `OP_GETMCNST`) gave NameError; a lexical `OP_GETCONST` read keeps the removed value every time.

Where: `src/class.c`, `mrb_mod_remove_const`.

It does not call `mrb_const_cache_clear`, so `OP_GETCONST` returns the removed value. Since d91f4b188 it calls `mrb_const_flags_set` to drop the constant's marks, and that does clear the cache, but returns early when the constant had none, which is the usual case.

```ruby
class A
  X = 1
  def self.g = X     # OP_GETCONST: fills the cache
end
A.g
A.send(:remove_const, :X)
p((A.g rescue $!.class))   # MRI: NameError   mruby: 1

X2 = 5
def top = X2
top
Object.send(:remove_const, :X2)
p((top rescue $!.class))   # MRI: NameError   mruby: 5
```

Fix: one line, call `mrb_const_cache_clear(mrb)` after removing (as `const_set` paths do).

oruby workaround: go-mrb.c `remove_const_w` clears the cache.
