//go:build oruby_pure

package file

import (
	"context"
	"time"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

// evalFileHelper loads one of ruby.go's sources (gem/rb's precompiled.orb has
// their bytecode)
func evalFileHelper(mrb *rt.MrbState, name string, code string) error {
	return rb.LoadRubyE(mrb, "<internal:file/"+name+">", []byte(code))
}

// waitFlock waits d, while other threads run (Windows' flock)
func waitFlock(mrb *rt.MrbState, d time.Duration) error {
	rt.BlockingCtx(mrb, func(ctx context.Context) {
		select {
		case <-time.After(d):
		case <-ctx.Done():
		}
	})
	return rt.Interrupted(mrb)
}

func atExit(mrb *rt.MrbState, handler rt.RProc) { mrb.AtExit(handler) }
