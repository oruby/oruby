//go:build !regexp_stat

// Port of: (none; oruby profiling aid)

package regexp

import "time"

func reStatStart() time.Time { return time.Time{} }

func (r *Regexp) reStatDone(t0 time.Time, op string, subject int) {}
