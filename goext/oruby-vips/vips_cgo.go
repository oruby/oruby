//go:build !oruby_pure

package vips

import (
	_ "embed"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

//go:embed vips.rb
var vipsRb []byte

func loadVipsRuby(mrb *rt.MrbState) {
	rb.LoadRuby(mrb, "<internal:vips>", vipsRb)
}

//go:embed image_processing_fallback.rb
var imageProcessingFallbackRb []byte

func loadImageProcessingRuby(mrb *rt.MrbState) {
	rb.LoadRuby(mrb, "<internal:image_processing>", imageProcessingFallbackRb)
}
