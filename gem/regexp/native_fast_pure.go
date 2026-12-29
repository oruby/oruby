//go:build oruby_pure

package regexp

import rt "github.com/oruby/oruby/rt"

// The C front ends are cgo only.
func markNative(*rt.MrbState, rt.Value, *Regexp)           {}
func installNativeFast(*rt.MrbState, rt.RClass, rt.RClass) {}

// strASCII reports whether the bytes s of v, a String in UTF-8, are all
// ASCII: v remembers it.
func strASCII(mrb *rt.MrbState, v rt.Value, s string) bool {
	return mrb.StrCoderange(v) == rt.StrASCII
}

func materializeMatch(*rt.MrbState, rt.Value) *MatchData { return nil }
