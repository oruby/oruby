//go:build oruby_pure

package pg

import (
	_ "embed"

	rt "github.com/oruby/oruby/rt"
)

//go:embed pg.mrb
var pgMrb []byte

//go:embed types.mrb
var typesMrb []byte

func loadPGRuby(mrb *rt.MrbState) {
	if _, err := mrb.LoadIrepBytes(pgMrb); err != nil {
		panic(err)
	}
}

func loadPGTypesRuby(mrb *rt.MrbState) {
	if _, err := mrb.LoadIrepBytes(typesMrb); err != nil {
		panic(err)
	}
}
