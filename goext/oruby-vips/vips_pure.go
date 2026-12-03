//go:build oruby_pure

package vips

import (
	_ "embed"

	rt "github.com/oruby/oruby/rt"
)

// The .mrb files are the .rb glue compiled by orubyc (pure cannot compile
// Ruby source without an eval compiler): regenerate them when the .rb
// files change.

//go:embed vips.mrb
var vipsMrb []byte

func loadVipsRuby(mrb *rt.MrbState) {
	if _, err := mrb.LoadIrepBytes(vipsMrb); err != nil {
		panic(err)
	}
}

//go:embed image_processing_fallback.mrb
var imageProcessingFallbackMrb []byte

func loadImageProcessingRuby(mrb *rt.MrbState) {
	if _, err := mrb.LoadIrepBytes(imageProcessingFallbackMrb); err != nil {
		panic(err)
	}
}
