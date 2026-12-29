//go:build windows && oruby_pure

package process

// closeOthers: os/exec's child inherits only the handles it is given
func closeOthers(map[int]int) func() { return func() {} }
