//go:build oruby_pure

package regexp

import (
	"github.com/oruby/oruby/pure"
	rt "github.com/oruby/oruby/rt"
)

// setLastMatchPending leaves $~ pending: pure builds the MatchData when $~
// (or $1, Regexp.last_match, ...) is read.
func setLastMatchPending(mrb *rt.MrbState, p *pendingMatch) { mrb.SetLastMatchLazy(p) }

// Materialize builds the MatchData (pure.LazyValue).
func (p *pendingMatch) Materialize(mrb *pure.MrbState) pure.Value { return p.build(mrb) }

// matchDataLastGroup is $+, which compiles to $~.__last_group: the last group
// that matched.
func matchDataLastGroup(mrb *rt.MrbState, self rt.Value) rt.Value {
	groups := mdToA(mrb, matchDataOf(mrb, self), 1)
	for i := rt.RArrayLen(groups) - 1; i >= 0; i-- {
		if v := mrb.AryRef(groups, i); !v.IsNil() {
			return v
		}
	}
	return rt.Nil
}
