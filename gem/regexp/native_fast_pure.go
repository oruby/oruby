//go:build oruby_pure

package regexp

import rt "github.com/oruby/oruby/rt"

// The C front ends are cgo only.
func markNative(*rt.MrbState, rt.Value, *Regexp)           {}
func installNativeFast(*rt.MrbState, rt.RClass, rt.RClass) {}
func materializeMatch(*rt.MrbState, rt.Value) *MatchData   { return nil }
