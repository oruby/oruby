//go:build !oruby_pure

package regexp

import rt "github.com/oruby/oruby/rt"

// setLastMatchPending sets $~ at once on the cgo runtime.
func setLastMatchPending(mrb *rt.MrbState, p *pendingMatch) { setLastMatch(mrb, p.build(mrb)) }

// matchDataLastGroup is pure's: here gem/core_ext has it in Ruby.
func matchDataLastGroup(_ *rt.MrbState, _ rt.Value) rt.Value { return rt.Nil }
