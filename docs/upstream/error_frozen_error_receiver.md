# mruby: `FrozenError#receiver` is not set

Status: **filed** as https://github.com/mruby/mruby/issues/8036 (2026-12-14), after the repro was verified again against mruby master b54d5747a, unmodified, default build config.

Where: `src/error.c`, `frozen_error`.

It raises without recording the frozen object, so `FrozenError#receiver` has nothing to return.

```ruby
begin; "a".freeze << "b"; rescue FrozenError => e; p e.receiver; end  # MRI: "a"
```

Fix: pass the object to `frozen_error` and set it as `@receiver` (as NameError does).

oruby workaround: `_orb_frozen_fix` finds the object again from the frame (self or the OP_DEF/OP_SDEF/OP_TDEF target).
