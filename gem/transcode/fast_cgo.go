//go:build !oruby_pure

package transcode

import "github.com/oruby/oruby"

func installFast(mrb *oruby.MrbState) { mrb.InstallFastPath("String", "encode") }
