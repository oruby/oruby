# `variable.c`: `mrb->giv` khash table never compacts tombstones after GC deletions

Status: **not filed**
Applies to mruby `master` (`644c7c87b`).

## Where

`src/variable.c`, `giv` khash table (line 590, `mrb_giv_set` / `mrb_gc_free_giv`):

`mrb->giv` maps `struct RBasic*` keys to `iv_tbl*` for objects that store instance variables in the global table (such as `String`, `Array`, `Proc`, etc.). When GC collects those objects, `mrb_gc_free_giv` deletes their entries, leaving khash tombstones behind.

Because `giv` only resizes when live `size` approaches `upper_bound`, long-lived states that repeatedly allocate and collect objects with generic ivars accumulate tombstones until nearly every bucket is occupied or deleted, degrading lookups and insertions to linear scans.

## Minimal repro

In a long-lived `mrb_state`, repeatedly attach an instance variable to short-lived objects without inline ivar slots (e.g. `String` or `Proc`) across many GC cycles:

```ruby
200_000.times do |i|
  s = +"k#{i}"
  s.instance_variable_set(:@tag, i)
end
```

`mrb->giv` bucket occupancy grows to near capacity with tombstones and never rehashes to clear them.

## Fix

Track occupied buckets (live + deleted) alongside `kh_giv_t` and rehash in-place (`kh_resize(giv, mrb, h, buckets)`) on insertion in `mrb_giv_set` when occupied buckets reach `buckets - buckets / 8` (where allocating is safe, unlike inside GC finalization).
