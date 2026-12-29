//go:build !oruby_pure

package uri

import "github.com/oruby/oruby/rt"

func defineFast(*rt.MrbState, rt.RClass) {}
