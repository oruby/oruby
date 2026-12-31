//go:build oruby_pure

package bcrypt

import (
	_ "embed"

	rt "github.com/oruby/oruby/rt"
)

//go:generate ../../bin/orubyc -o bcrypt.mrb bcrypt.rb

//go:embed bcrypt.mrb
var bcryptMrb []byte

func loadBcryptRuby(mrb *rt.MrbState) {
	if _, err := mrb.LoadIrepBytes(bcryptMrb); err != nil {
		panic(err)
	}
}
