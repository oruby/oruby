//go:build !oruby_pure

package time

import "github.com/oruby/oruby/rt"

// the cgo runtime has these methods from gem/core_ext (26_time.rb)
func initMore(*rt.MrbState, rt.RClass) {}

const monthRange = "month out of range"
