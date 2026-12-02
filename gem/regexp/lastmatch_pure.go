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
