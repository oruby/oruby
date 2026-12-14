//go:build !oruby_pure

package file

import (
	"time"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

// evalFileHelper loads one of ruby.go's sources, as bytecode when gem/rb's
// precompiled.orb has it
func evalFileHelper(mrb *rt.MrbState, name string, code string) error {
	return rb.LoadRubyE(mrb, "<internal:"+name+">", []byte(code))
}

func waitFlock(mrb *rt.MrbState, d time.Duration) error {
	_, err := mrb.ThreadWait(nil, d, false)
	return err
}
