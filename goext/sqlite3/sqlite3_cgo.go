//go:build !oruby_pure

package sqlite3

import (
	_ "embed"

	rt "github.com/oruby/oruby/rt"
)

//go:embed sqlite3_ruby.rb
var sqlite3RubySrc string

func loadSQLite3Ruby(mrb *rt.MrbState) {
	_, _ = mrb.Eval(sqlite3RubySrc)
}
