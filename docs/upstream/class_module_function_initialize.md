# `module_function` on `initialize` / `initialize_copy` / `respond_to_missing?` makes the singleton method private

Status: **not filed**
Applies to mruby `master` (`644c7c87b`).

## Where

`src/class.c`, `mrb_define_method_raw` (lines 1213–1220):

```c
  int flags = m.flags;
  mrb_bool modfunc = FALSE;
  if (mid == MRB_SYM(initialize) ||
      mid == MRB_SYM(initialize_copy) ||
      mid == MRB_SYM_Q(respond_to_missing)) {
    MRB_SET_VISIBILITY_FLAGS(flags, MRB_METHOD_PRIVATE_FL);
  }
  else if ((flags & MT_VMASK) == MT_VDEFAULT) {
```

Because `flags` is forced to `MRB_METHOD_PRIVATE_FL` before `module_function` is resolved and copied onto the module's singleton class (`named->tt == MRB_TT_SCLASS`), the singleton method copy inherits `MRB_METHOD_PRIVATE_FL` instead of staying public as CRuby's `module_function` does.

## Minimal repro

```ruby
module M
  module_function
  def respond_to_missing?(name, inc = false) = false
end

p M.respond_to?(:respond_to_missing?)        # => false (expected true)
p M.public_methods(false).include?(:respond_to_missing?) # => false (expected true)
```

## Fix

Resolve `MT_VDEFAULT` visibility (and `modfunc`) first, and apply the `initialize` / `initialize_copy` / `respond_to_missing?` privacy rule only when `named->tt != MRB_TT_SCLASS` before inserting into `named->mt`.
