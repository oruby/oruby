//go:build !oruby_pure

package erubi

import "github.com/oruby/oruby/rt"

func initEngine(_ *rt.MrbState, engine rt.RClass) {
	engine.SetAsGoClass(NewInit)
}
