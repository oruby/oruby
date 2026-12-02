//go:build oruby_pure

package msgpack

import (
	_ "embed"

	rt "github.com/oruby/oruby/rt"
)

//go:embed msgpack.mrb
var msgpackMrb []byte

func loadMsgpackRuby(mrb *rt.MrbState) {
	if _, err := mrb.LoadIrepBytes(msgpackMrb); err != nil {
		panic(err)
	}
}
