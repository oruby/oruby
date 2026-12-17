# `Object#kind_of?` returns `true` for unrelated method-less classes because `cl->mt == c->mt` matches `NULL == NULL`

Status: **not filed**
Applies to mruby `master` (`644c7c87b`).

## Where

`src/object.c`, `mrb_obj_is_kind_of` (lines 625–632):

```c
  MRB_CLASS_ORIGIN(c);
  while (cl) {
    if (cl == c || cl->mt == c->mt)
      return TRUE;
    cl = cl->super;
  }
  return FALSE;
```

`cl->mt == c->mt` is intended to match an `ICLASS` that shares its module's method table (`cl->mt`). However, when a class or singleton class has no methods yet, its `mt` pointer is `NULL`. Any class whose ancestor chain passes through a method-less class or singleton class (e.g. `#<Class:Object>`) has `cl->mt == NULL == c->mt` for any other method-less class `c`, so `kind_of?` falsely returns `true`.

## Minimal repro

```ruby
class A; end
class B; end
a_sc = A.singleton_class
b_sc = B.singleton_class
p A.new.kind_of?(b_sc)   # => true (expected false)
```

## Fix

Check for `ICLASS` identity (`cl->c == c`) and guard the `mt` comparison with non-NULL:

```c
    if (cl == c || (cl->tt == MRB_TT_ICLASS && cl->c == c) || (cl->mt && cl->mt == c->mt))
      return TRUE;
```
