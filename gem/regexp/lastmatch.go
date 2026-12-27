package regexp

import rt "github.com/oruby/oruby/rt"

// pendingMatch is a match whose MatchData is built only when $~ is read
// (lastmatch_pure.go); the cgo runtime builds it at once (lastmatch_cgo.go).
// Callers that need only the offsets (=~, ===, String#index) leave one.
type pendingMatch struct {
	re        *Regexp
	s         string
	result    []int
	enc       string   // the MatchData's encoding ("" keeps NewMatchData's)
	regexp    rt.Value // set as @regexp when hasRegexp
	hasRegexp bool
	here      bool // only a match that begins at the position asked about
}

func (p *pendingMatch) build(mrb *rt.MrbState) rt.Value {
	md := newMatchValue(mrb, p.re, p.s, p.result)
	if p.enc != "" {
		matchDataOf(mrb, md).enc = p.enc
	}
	if p.hasRegexp {
		_ = mrb.IVSet(md, mrb.Intern("@regexp"), p.regexp)
	}
	return md
}

// matchLazy matches re in s from byte pos and sets $~ to a pending match:
// the offsets, or nil when there is no match ($~ = nil). On a timeout it
// returns the raised exception and false.
func matchLazy(mrb *rt.MrbState, p pendingMatch, pos int, encoding ...string) ([]int, rt.MrbValue, bool) {
	var result []int
	var err error
	if p.here {
		enc := p.re.enc
		if len(encoding) > 0 {
			enc = encoding[0]
		}
		result, err = p.re.FindHereBytes(p.s, pos, enc)
	} else {
		result, err = p.re.findErr(p.s, pos, encoding...)
	}
	if err != nil {
		return nil, raiseTimeout(mrb, err), false
	}
	if len(result) == 0 {
		setLastMatch(mrb, mrb.NilValue())
		return nil, mrb.NilValue(), true
	}
	p.result = result
	setLastMatchPending(mrb, &p)
	return result, mrb.NilValue(), true
}
