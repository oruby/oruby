# `Proc` refinement activation hardcodes `mrb->proc_class`, breaking `Proc` subclasses

Status: **not filed**
Applies to mruby `master` (`644c7c87b`).

## Where

`src/refinement.c`, line 508 (`mrb_proc_refinements` / refinement activation on `Proc`):

```c
  struct RProc *np = MRB_OBJ_ALLOC(mrb, MRB_TT_PROC, mrb->proc_class);
  mrb_proc_copy(mrb, np, p);
  mrb_proc_set_refscope(mrb, np, mrb_ary_ptr(scope));
  return mrb_obj_value(np);
```

Allocating `np` with `mrb->proc_class` discards the receiver's class when `self` is an instance of a `Proc` subclass.

## Minimal repro

```ruby
class MyProc < Proc; end

module R
  refine Integer do
    def foo = 1
  end
end

using R
pr = MyProc.new { 1.foo }
p pr.class   # expected MyProc, gets Proc when copied with refinement scope
```

## Fix

Use `mrb_obj_class(mrb, self)` instead of `mrb->proc_class`:

```c
  struct RProc *np = MRB_OBJ_ALLOC(mrb, MRB_TT_PROC, mrb_obj_class(mrb, self));
```
