//go:build !oruby_pure

package nokogiri

import (
	_ "embed"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

//go:embed nokogiri.rb
var nokogiriRb []byte

func loadNokogiriRuby(mrb *rt.MrbState) {
	rb.LoadRuby(mrb, "<internal:nokogiri>", nokogiriRb)
}
