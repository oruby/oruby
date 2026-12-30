//go:build (darwin || linux || freebsd) && !oruby_pure

package process

func threadClock(id int32) int32 { return id }
