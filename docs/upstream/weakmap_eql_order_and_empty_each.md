# `mruby-objectspace-weakmap`: `WeakKeyMap` calls `mrb_eql` with reversed arguments, and `each` checks block before emptiness

Status: **not filed**
Applies to mruby `master` (`644c7c87b`).

## Where

`mrbgems/mruby-objectspace-weakmap/src/weakmap.c`:

1. Line 184 (`wkm_lookup`):
```c
mrb_bool eq = mrb_eql(mrb, k, key);
```
`k` is the stored key and `key` is the lookup key; CRuby calls `key.eql?(k)` (`mrb_eql(mrb, key, k)`), not `k.eql?(key)`.

2. `wkm_each` (around `if (mrb_nil_p(blk)) mrb_raise(mrb, E_LOCALJUMP_ERROR, ...)`):
`wkm_each` checks for a missing block before checking whether the map is empty, whereas CRuby's `WeakKeyMap#each` (or empty map iteration) checks emptiness first.

## Minimal repro

```ruby
class K
  def hash = 1
  def eql?(other) = other.is_a?(String)
end

m = ObjectSpace::WeakKeyMap.new
s = +"a"
m[s] = 1
p m[K.new]   # CRuby calls K.new.eql?(s) => true; mruby calls s.eql?(K.new) => false
```

## Fix

Swap the arguments to `mrb_eql`:

```c
mrb_bool eq = mrb_eql(mrb, key, k);
```

and check `if (!m || !m->size) return self;` before raising `LocalJumpError` when `!blk`.
