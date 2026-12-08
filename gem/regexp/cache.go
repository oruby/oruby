package regexp

import "sync"

type sharedRegexpKey struct {
	source  string
	enc     string
	options int
}

var (
	sharedRegexpMu sync.RWMutex
	sharedRegexps  = make(map[sharedRegexpKey]*Regexp, 256)
)

// compileRubyShared returns a shared, immutable *Regexp for (src, enc, opts)
// with zero allocations on cache hit. Callers that need a private mutable
// instance (e.g. non-zero timeout) must call compileRuby directly.
func compileRubyShared(src, pattern, enc string, opts int) (*Regexp, error) {
	key := sharedRegexpKey{source: src, enc: enc, options: opts}
	sharedRegexpMu.RLock()
	r := sharedRegexps[key]
	sharedRegexpMu.RUnlock()
	if r != nil {
		return r, nil
	}

	r, err := compileRubySource(src, pattern, enc, opts&^NoEncoding)
	if err != nil {
		return nil, err
	}
	r.enc = enc
	r.source, r.options = src, opts
	if pattern != src {
		r.pattern = pattern
	}

	sharedRegexpMu.Lock()
	if existing := sharedRegexps[key]; existing != nil {
		sharedRegexpMu.Unlock()
		return existing, nil
	}
	if len(sharedRegexps) < compiledMax {
		sharedRegexps[key] = r
	}
	sharedRegexpMu.Unlock()
	return r, nil
}
