// Port of: src/unicase.c (simple folding).
// See mruby's LICENSE.

package mrbre

type caseRun struct {
	start, end uint32
	stride     uint32
	delta      int32
}

func caseRunFor(runs []caseRun, cp uint32) (caseRun, bool) {
	for lo, hi := 0, len(runs); lo < hi; {
		mid := lo + (hi-lo)/2
		r := runs[mid]
		switch {
		case cp < r.start:
			hi = mid
		case cp > r.end:
			lo = mid + 1
		default:
			return r, (cp-r.start)%r.stride == 0
		}
	}
	return caseRun{}, false
}

func caseFold(cp uint32) uint32 {
	if cp < 128 {
		if 'A' <= cp && cp <= 'Z' {
			return cp + ('a' - 'A')
		}
		return cp
	}
	if r, ok := caseRunFor(uniFoldRuns[:], cp); ok {
		return uint32(int32(cp) + r.delta)
	}
	if r, ok := caseRunFor(uniLowerRuns[:], cp); ok {
		return uint32(int32(cp) + r.delta)
	}
	return cp
}

// caseUnfold writes the remaining members of cp's folding class into out[:0].
func caseUnfold(cp uint32, out []uint32) []uint32 {
	out = out[:0]
	folded := caseFold(cp)
	if folded != cp {
		out = append(out, folded)
	}
	if 'a' <= folded && folded <= 'z' {
		upper := folded - ('a' - 'A')
		if upper != cp {
			out = append(out, upper)
		}
	}
	if cp < 128 {
		for _, pair := range uniFoldToASCII {
			if pair.folded == folded {
				out = append(out, pair.source)
			}
		}
		return out
	}
	out = unfoldFrom(uniFoldRuns[:], cp, folded, out)
	return unfoldFrom(uniLowerRuns[:], cp, folded, out)
}

func unfoldFrom(runs []caseRun, cp, folded uint32, out []uint32) []uint32 {
next:
	for _, r := range runs {
		src := uint32(int32(folded) - r.delta)
		if src < r.start || src > r.end || (src-r.start)%r.stride != 0 {
			continue
		}
		if src == cp || caseFold(src) != folded {
			continue
		}
		for _, other := range out {
			if src == other {
				continue next
			}
		}
		out = append(out, src)
	}
	return out
}
