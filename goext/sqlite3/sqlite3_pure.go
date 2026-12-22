//go:build oruby_pure

package sqlite3

import (
	_ "embed"

	rt "github.com/oruby/oruby/rt"
)

//go:generate ../../mruby/build/host/bin/mrbc -o sqlite3_ruby.mrb sqlite3_ruby.rb
//go:embed sqlite3_ruby.mrb
var sqlite3RubyMrb []byte

func loadSQLite3Ruby(mrb *rt.MrbState) {
	if _, err := mrb.LoadIrepBytes(sqlite3RubyMrb); err != nil {
		panic(err)
	}
}
