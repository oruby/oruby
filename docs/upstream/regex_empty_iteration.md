Status: **merged 2026-12-08** by matz: https://github.com/mruby/mruby/pull/7939 (commit b01abf35d, merge 12b99ad8c), as posted, before the CodeRabbit review findings were addressed. Open follow-ups: `regex_empty_iteration_followup.md`. Found 2026-11-25. Written up in `tmp/regexp_patch`; the patch (`regex_empty_iteration.diff`). Re-checked 2026-12-08 against mruby master a51fac84c, unmodified, default build config: the repros below still fail there; the patch applies cleanly, fixes all three, and mruby's own `rake test` passes with it (3179 OK, 0 KO). ruby/spec `language/regexp/empty_checks_spec.rb` (ruby/spec 47b10f1, 89 expectations), each
expectation run as a script on plain mruby a51fac84c: 89/89 pass with the patch, 84/89 without it
(MRI 4.1: 89/89).

In oruby, mruby-regexp is the primary engine in cgo builds (since 2026-12-08), and
scripts/mruby_vm_compat.rb (`regexp_empty_iteration`) applies this fix at build time
until the PR is merged: `empty_checks_spec.rb` passes. Pure builds still use RE2/regexp2
(80/89 of these expectations).

### mruby-regexp: a loop stops on an empty iteration even when that iteration changed a capture

**Summary**

`(...)*` stops as soon as one iteration ends where it began. Onigmo (CRuby) only treats an iteration as empty if no capture state changed during it (`NULL_CHECK_MEMST`). When an empty iteration changes a capture's state (e.g. unmatched → empty, or non-empty → empty), CRuby keeps looping. `mruby-regexp` stops, so patterns whose later iterations read that capture through a backreference match less than in CRuby.

**Minimal example**

```ruby
/(a|\2b|())*/.match("aaabbb").to_a
# CRuby:        ["aaabbb", "", ""]
# mruby-regexp: ["aaa", "", ""]

/(a|\2b|()|)*/.match("aaabbb").to_a
# CRuby:        ["aaabbb", "", ""]
# mruby-regexp: ["aaa", "", ""]

/(a|\2b|(c?))*/.match("acbbb").to_a
# CRuby:        ["acbbb", "", ""]
# mruby-regexp: ["ac", "", ""]
```

Why CRuby gets `"aaabbb"`:
1. Three iterations match `a`.
2. A fourth iteration takes `()`, consuming nothing but changing group 2 from unmatched to empty `""`.
3. Because capture state changed, the loop continues. `\2` now matches `""`, so `\2b` matches the `b`s.
4. Once an iteration ends at the same position with unchanged capture states, the loop stops.

These come from ruby/spec `language/regexp/empty_checks_spec.rb`.

**Where**

`mrbgems/mruby-regexp/src/re_exec.c`:
- `ITER_EMPTY(m, key, sp)` / `bt_iter_begin()` in `backtrack_exec()` / `bt_match()`.
- `loop_head_seen()` / `re_loop_back()` in `pike_vm()` (for the non-backref greedy edge case `/^(()|()|a)*$/` on `"aaa"`).

**Proposed fix**

See `regex_empty_iteration.diff` in this directory: record a 3-state capture signature (`0 = unmatched`, `1 = non-empty`, `2 = empty`) per loop entry (`entered_sig`) via `bt_log()` and require `(m)->entered_sig[key] == bt_caps_sig(m)` in `ITER_EMPTY`.

Hashing the 3-valued state rather than raw `(start, end)` offsets avoids oscillation when a lookahead writes different non-empty spans into the same group at a fixed position (e.g. `/(?:(?=(?<a>a))|(?=.\g<a>))*b/` on `"aa"`), while still passing all 89/89 expectations of `language/regexp/empty_checks_spec.rb` (on plain mruby; see Status), `e+`/`e+?` variants, and `(a|\2b|(c?))*`.
