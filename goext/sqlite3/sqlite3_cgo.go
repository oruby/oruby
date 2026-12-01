//go:build !oruby_pure

package sqlite3

import rt "github.com/oruby/oruby/rt"

func loadSQLite3Ruby(mrb *rt.MrbState, code string) {
	_, _ = mrb.Eval(code)
	_, _ = mrb.Eval(`module SQLite3; class FunctionProxy; def result=(v); @__set = true; @__res = v; end; def result; @__res; end; def __set?; @__set; end; end; end`)
}
