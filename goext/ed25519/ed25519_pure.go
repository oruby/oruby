//go:build oruby_pure

package ed25519

import (
	_ "embed"

	rt "github.com/oruby/oruby/rt"
)

// ed25519.mrb is ed25519.rb compiled by orubyc (pure cannot compile Ruby
// source without an eval compiler): regenerate it when ed25519.rb changes.
//
//go:embed ed25519.mrb
var ed25519Mrb []byte

func loadEd25519Ruby(mrb *rt.MrbState) {
	if _, err := mrb.LoadIrepBytes(ed25519Mrb); err != nil {
		panic(err)
	}
}
