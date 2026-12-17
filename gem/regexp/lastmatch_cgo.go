//go:build !oruby_pure

package regexp

import rt "github.com/oruby/oruby/rt"

// setLastMatchPending sets $~ at once on the cgo runtime.
func setLastMatchPending(mrb *rt.MrbState, p *pendingMatch) { setLastMatch(mrb, p.build(mrb)) }
