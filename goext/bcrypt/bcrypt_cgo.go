//go:build !oruby_pure

package bcrypt

import (
	_ "embed"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

//go:embed bcrypt.rb
var bcryptRb []byte

func loadBcryptRuby(mrb *rt.MrbState) {
	rb.LoadRuby(mrb, "bcrypt.rb", bcryptRb)
}
