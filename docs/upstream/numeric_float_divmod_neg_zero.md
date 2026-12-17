# `Float#divmod` and `Float#%` lose the sign of `-0.0` remainder

Status: **not filed**
Applies to mruby `master` (`644c7c87b`).

## Where

`src/numeric.c`, `flodivmod` (lines 891–892):

```c
  if (div == 0) div = 0.0;
  if (mod == 0) mod = 0.0;
```

Unconditionally setting `mod = 0.0` when `mod == 0` strips the negative sign bit from `-0.0` (e.g. when `x = -2.0` and `y = 1.0`, `fmod(-2.0, 1.0)` returns `-0.0`, which CRuby's `flodivmod` preserves).

## Minimal repro

```ruby
q, r = (-2.0).divmod(1.0)
p [q, r, 1.0 / r]
# CRuby: [-2, -0.0, -Infinity]
# mruby: [-2,  0.0,  Infinity]
```

## Fix

Remove `if (mod == 0) mod = 0.0;` in `flodivmod`:

```c
  if (div == 0) div = 0.0;
```
