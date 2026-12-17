//go:build !oruby_pure

package msgpack

import (
	_ "embed"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

//go:embed msgpack.rb
var msgpackRb []byte

func loadMsgpackRuby(mrb *rt.MrbState) {
	rb.LoadRuby(mrb, "msgpack.rb", msgpackRb)
}
