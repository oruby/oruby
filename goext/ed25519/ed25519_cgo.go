//go:build !oruby_pure

package ed25519

import (
	_ "embed"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

//go:embed ed25519.rb
var ed25519Rb []byte

func loadEd25519Ruby(mrb *rt.MrbState) {
	rb.LoadRuby(mrb, "ed25519.rb", ed25519Rb)
}
