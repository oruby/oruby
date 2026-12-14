# mruby: `return` in a block nested in a `define_method` body

Status: **filed** as https://github.com/mruby/mruby/issues/8039 (2026-12-14), after the repro was verified again against mruby master b54d5747a, unmodified, default build config.
Repro verified 2026-12-08 against mruby master a51fac84c, unmodified, default build config: `return` raises LocalJumpError, while `super()` and
`defined?(super)` in the same kind of block work.

`super` and `defined?(super)` in such a block were fixed upstream by `f9b4ba50b`
(`proc.c`: a block made in a define_method body keeps `ci->mid`). `return` is
what remains: in a block inside a `define_method` body it raises LocalJumpError,
where MRI returns from the defined method.

```ruby
class A; def f = 1; end
class C < A
  define_method(:f) { [1].each { return 5 }; 9 }
end
C.new.f   # MRI: 5     mruby: LocalJumpError
```

Cause not analyzed yet: likely the block's return target is the env of the
method that created the define_method proc, which has already returned. Needs a
root-cause note (where `OP_RETURN` in a block finds its home frame) before this
is a small patch. Not worked around in oruby.
