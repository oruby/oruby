//go:build !oruby_pure

package regexp

import rt "github.com/oruby/oruby/rt"

// installStartWith: the cgo runtime has go-fast.c's front end instead.
func installStartWith(*rt.MrbState) {}
