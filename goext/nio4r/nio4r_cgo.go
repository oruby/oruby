//go:build !oruby_pure

package nio4r

import (
	_ "embed"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

//go:embed nio4r.rb
var nio4rRb []byte

func loadNIORuby(mrb *rt.MrbState) {
	rb.LoadRuby(mrb, "<internal:nio4r>", nio4rRb)
}
