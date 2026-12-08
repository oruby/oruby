# mruby: class name of a class nested in an anonymous module

Status: **not filed**. Found 2026-11-20. Repro verified 2026-12-08 against mruby master a51fac84c, unmodified, default build config. The earlier repro here (one level, `m::Inner`) does not show it: mruby names that one right; two levels are needed.

Where: `src/class.c`, `mrb_class_name_class`.

A nested path under an anonymous module (`#<Module:0x..>::N::Inner`) is stored in `__classname__` as if permanent. It should set `__outer__` instead when the outer path starts with `#`, so the name becomes real once the outer module is named.

```ruby
n = Module.new
n::A = Module.new
n::A::B = Class.new
p n::A::B.name    # both: "#<Module:0x...>::A::B"
N = n
p N::A::B.name    # MRI: "N::A::B"   mruby: "#<Module:0x...>::A::B"
```

oruby workaround: go-mrb.c `mod_name_assigned` (in `Module#const_added`) drops such strings.
