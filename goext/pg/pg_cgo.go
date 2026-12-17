//go:build !oruby_pure

package pg

import (
	_ "embed"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

//go:embed pg.rb
var pgRb []byte

//go:embed types.rb
var typesRb []byte

func loadPGRuby(mrb *rt.MrbState) {
	rb.LoadRuby(mrb, "<internal:pg>", pgRb)
}

func loadPGTypesRuby(mrb *rt.MrbState) {
	rb.LoadRuby(mrb, "<internal:pg/types>", typesRb)
}
