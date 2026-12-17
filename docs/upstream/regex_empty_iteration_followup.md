Status: **not filed**. 2026-12-14: `regex_empty_iteration_exact_state.diff` no longer applies to master b54d5747a (re_exec.c gained the backtracker trial for Pike-VM patterns); rebase it and measure again before filing. These are follow-ups to mruby PR #7939, which matz merged as posted (b01abf35d, merge 12b99ad8c, 2026-12-08). CodeRabbit's review of it (https://github.com/mruby/mruby/pull/7939) raised two findings, both verified 2026-12-08. A third problem was found while checking them. Each item below is a separate fix, and each can be a small PR of its own.

### mruby-regexp: compare capture states exactly, not by hash, in ITER_EMPTY

**Problem.** #7939 records the capture states at the start of each loop iteration as a 32-bit FNV-1a hash (`bt_caps_sig`), and `ITER_EMPTY` compares hashes. Two different states can hash the same. With up to 32 groups of 3 states each (about 1.9×10¹⁵ states), a 32-bit hash cannot be exact. When states collide, the loop stops as it did before #7939. So this is not a regression against the code before the PR; it is a case the PR still misses.

CodeRabbit's example: the empty-group masks `0xe935c` and `0x2e9f5d` of 22 groups both hash to `0x610c2da7`. They differ only in groups 1, 11, 12 and 22.

```ruby
src = (1..22).map { |i| "(?<g#{i}>)" + ((0xe935c & (1 << (i - 1))) == 0 ? "{0}" : "") }.join
src += '(?:\k<g1>b|\g<g1>\g<g11>\g<g12>\g<g22>)*'
p Regexp.new(src).match("b")[0]
# CRuby 4.1:           "b"
# mruby before #7939:  ""
# mruby with #7939:    ""
# with the fix below:  "b"
```

**Fix.** `regex_empty_iteration_exact_state.diff` (re_exec.c only, +32/−20, against b01abf35d; re_exec.c is unchanged on master up to 7caf4e9f7). It replaces the hash with the exact state, 2 bits per group:
- `bt_caps_state(m, word)`: groups 1–16 go in word 0 (`entered_sig`), groups 17–32 in word 1 (`entered_sig_hi`). The undo log (`bt_log`) saves only `int`-sized values, hence two words.
- `entered_sig_hi` is allocated and saved only for patterns with more than 16 groups (`pat->num_captures > 17`, which counts group 0). Patterns with 16 groups or fewer use the same memory and backtracking stack as #7939.
- Only real groups are compared (`pat->num_captures * 2` slots). The hash also covered `\K`'s internal slot pair, which Onigmo's `NULL_CHECK_MEMST` does not look at.

Verified on a clean build of b01abf35d plus the diff: the example above gives `"b"`, every expectation of #7939's test still matches CRuby, and `rake test` passes (3180 OK, 0 KO). Do not add the example itself as a test: it needs more than the 48 entries of backtracking stack the tests are held to (see the next item), and it cannot be made smaller, because a collision needs about 20 or more groups.

### mruby-regexp: keep the empty-iteration test within RE_TESTS_NEED_STACK

**Problem.** The tests in mrbgems/mruby-regexp/test must pass at `MRB_REGEXP_STACK_LIMIT=48` (`RE_TESTS_NEED_STACK` in backtracking_stack.rb). #7939's test "Regexp - an empty iteration that changed a capture is not empty" raises "stack limit over" there: it matches `"aaabbb"` and `"acbbb"`, and each iteration leaves entries on the stack until the match ends.

**Fix.** Use shorter subjects, which still fail without #7939 (master answered `["a", "", ""]` for the first):

```ruby
  assert_equal ["ab", "", ""], /(a|\2b|())*/.match("ab").to_a
  assert_equal ["acb", "", ""], /(a|\2b|(c?))*/.match("acb").to_a
```

At limit 48, every other line of that test already passes.

To verify, build with:
```ruby
MRuby::Build.new do |conf|
  conf.toolchain
  conf.gembox 'default'
  conf.cc.defines << 'MRB_REGEXP_STACK_LIMIT=48'
  conf.enable_test
  conf.build_dir = File.join(MRUBY_ROOT, "build", "stack48")
end
```
and run `MRUBY_CONFIG=<that file> rake test`.

### mruby-regexp: #7939's extra undo entry pushes an existing test over the stack limit

**Problem.** At `MRB_REGEXP_STACK_LIMIT=48`:
- master before #7939 already fails 2 tests: "Regexp capture slots: a long run of iterations" and "Regexp capture slots: the backtracker holding many entries". These are pre-existing and not caused by #7939.
- With #7939, "Regexp - a capture inside a lookaround is undone with the lookaround" fails too. `bt_iter_begin` now saves one more undo entry (the capture state) at the start of every loop iteration, and that test was just under 48.

The default limit (2048) is unaffected, which is why CI passed.

**Proposed fix (not written yet):** in `bt_iter_begin`, cost nothing where it is not needed.
- Patterns without capture groups (`pat->num_captures <= 1`) have no state to compare: skip `entered_sig` entirely, and have `ITER_EMPTY` skip the comparison. That is master's behaviour and cost exactly.
- Otherwise, call `bt_log` for `entered_sig` (and `entered_sig_hi`) only when the stored value differs from the new one. An equal value needs no undo entry, because restoring it would write the same value. In a typical loop the state repeats, so most iterations add nothing.

This is about 10 lines on top of the exact-state fix. Verify it with the 48-limit build above: the lookaround test must pass again, leaving the same 2 failures as master. Then check `rake test` at the default limit.

Do not make any of this conditional on `MRB_REGEXP_STACK_LIMIT`. It is always defined (default 2048 in re_internal.h), and matching results must not depend on a memory bound: a low limit should raise RegexpError, not answer differently.

Speed, expected (not measured): patterns the Pike VM runs are untouched, and backtracking patterns without groups return to master's cost. With groups, each loop iteration pays a pass over the groups (16 per word) at its start and end, as #7939 already does. Measure master, #7939 and the fix on a few backtracking patterns before filing.

### For ORuby
- The `mruby/` submodule is at 7caf4e9f7 (2026-12-08), which includes #7939; the `regexp_empty_iteration` build patch is gone from scripts/mruby_vm_compat.rb.
- When these follow-ups land upstream, nothing else is needed in oruby. Until then, the exact-state fix can be applied as a build patch (`regexp_executor` in scripts/mruby_vm_compat.rb), if a pattern ever hits a collision.
