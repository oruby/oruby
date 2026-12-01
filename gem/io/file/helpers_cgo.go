//go:build !oruby_pure

package file

import (
	"time"

	rt "github.com/oruby/oruby/rt"
)

func evalFileHelper(mrb *rt.MrbState, _ string, code string) error {
	_, err := mrb.Eval(code)
	return err
}

func waitFlock(mrb *rt.MrbState, d time.Duration) error {
	_, err := mrb.ThreadWait(nil, d, false)
	return err
}
