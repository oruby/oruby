//go:build !oruby_pure

package yaml

import (
	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
)

func initPsychRuby(mrb *rt.MrbState, _ rt.RClass) error {
	return rb.LoadRubyE(mrb, "<internal:psych/timestamp>", []byte(psychTimestampRb))
}
