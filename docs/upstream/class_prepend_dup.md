# `Module#dup` of a prepended module discards the copied prepended chain, and `prepend` searches past `MRB_FL_CLASS_IS_ORIGIN`

Status: **not filed**
Applies to mruby `master` (`644c7c87b`).

## Where

1. `src/class.c`, `mrb_mod_init_copy` (lines 5259–5274):

```c
    c1->super = mrb_class_ptr(mrb_obj_dup(mrb, mrb_obj_value(c0)));
    c1->super->flags |= MRB_FL_CLASS_IS_ORIGIN;
  }
  if (sc->mt) {
    ...
  }
  dc->super = sc->super;   /* <- overwrites the copied prepended chain! */
  dc->flags = sc->flags;
  dc->frozen = 0;
}
```

After duplicating the prepended `ICLASS` chain and creating the duplicated origin `c1->super` (without setting `c1->super->c = dc` or a write barrier), `dc->super = sc->super;` overwrites `dc->super` with the original module's `super`, discarding the copied chain and sharing the original's prepended entries.

2. `src/class.c`, `include_module_at` (around `while (p) { if (c == p) original_seen = TRUE; ... }`):
When checking whether a module is already prepended, the loop walks past `MRB_FL_CLASS_IS_ORIGIN`, so a module already included further up (e.g. via another module's `prepend`) is wrongly treated as already prepended on the target class.

## Minimal repro

```ruby
module P
  def foo = :p
end

module M
  prepend P
  def foo = [:m, super]
end

M2 = M.dup
# M2's origin/super chain still points at M's chain instead of M2's own copy
```

## Fix

In `mrb_mod_init_copy`:
- Set `c1->super->c = dc;` and call `mrb_field_write_barrier(mrb, (struct RBasic*)c1->super, (struct RBasic*)dc);`.
- Only copy `dc->super = sc->super` when `!(sc->flags & MRB_FL_CLASS_IS_PREPENDED)`.

In `include_module_at`:
- Track `mrb_bool prepending = !search_super && ins_pos == c;` and break the `while (p)` duplicate check when `prepending && (p->flags & MRB_FL_CLASS_IS_ORIGIN)`.
