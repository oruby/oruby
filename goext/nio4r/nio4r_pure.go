//go:build oruby_pure

package nio4r

import (
	_ "embed"

	rt "github.com/oruby/oruby/rt"
)

// The .mrb files are the .rb glue compiled by orubyc (pure cannot compile
// Ruby source without an eval compiler): regenerate them when the .rb
// files change.

//go:embed nio4r.mrb
var nio4rMrb []byte

func loadNIORuby(mrb *rt.MrbState) {
	if _, err := mrb.LoadIrepBytes(nio4rMrb); err != nil {
		panic(err)
	}
}
