# `mruby-fiber`: `Fiber#transfer` allows transferring to a yielding fiber and loses/cycles the resumer link

Status: **not filed**
Applies to mruby `master` (`644c7c87b`).

## Where

`mrbgems/mruby-fiber/src/fiber.c`, `fiber_switch` (around lines 245–285):

1. When `resume == FALSE` (`Fiber#transfer`), `fiber_switch` does not reject a target fiber in `MRB_FIBER_SUSPENDED` state (a fiber that yielded rather than transferred), whereas CRuby raises `FiberError` (`attempt to transfer to a yielding fiber`).
2. In the `!resume` branch (lines 277–282):
```c
    c->base_level = old_c->base_level;
    old_c->status = MRB_FIBER_TRANSFERRED;
    // c->prev = mrb->root_c;
    c->prev = NULL;
```
Setting `c->prev = NULL` unconditionally drops the resumer chain on onward transfers (`f1.resume` → `f1` transfers to `f2` → `f2` transfers back to `f1` or returns). Also, chained transfers inside a nested VM (`vmexec`) leave `old_c->vmexec` set instead of handing it to `c->vmexec`.

## Minimal repro

```ruby
f1 = Fiber.new { Fiber.yield(:from_f1) }
f1.resume
f1.transfer   # CRuby raises FiberError: attempt to transfer to a yielding fiber
```

And for resumer link loss:

```ruby
f2 = Fiber.new { :done }
f1 = Fiber.new { f2.transfer }
p f1.resume   # should return :done back to the resumer of f1
```

## Fix

- In `fiber_switch`, reject `MRB_FIBER_SUSPENDED` when `!resume` (`"attempt to transfer to a yielding fiber"`).
- Track a transfer-link flag on `c->fib->flags` so onward transfers inherit the resumed `prev` link (avoiding cycles when transferring back) and pass `vmexec` along the transfer chain.
