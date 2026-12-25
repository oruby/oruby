//go:build oruby_pure && !windows

package process

import "github.com/oruby/oruby/pure"

func initPopenText(*pure.MrbState, *pure.RClass) {}

func popenText(*pure.MrbState, pure.Value) {}
