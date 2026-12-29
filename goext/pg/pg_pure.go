//go:build oruby_pure

package pg

import (
	_ "embed"

	"github.com/oruby/oruby/pure"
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
	pg := mrb.ClassGet("PG")
	mrb.DefineTypeMapFast(mrb.ClassGetUnder(pg, "TypeMapByClass"))
	defineColumnMapFast(mrb, mrb.ClassGetUnder(pg, "TypeMapByOid"), mrb.ClassGetUnder(pg, "Result"), mrb.ClassGetUnder(pg, "TypeMapByColumn"))
}

// defineColumnMapFast is TypeMapByOid#build_column_map (types.rb), which runs
// for each result with more than a few rows, without a call per column.
func defineColumnMapFast(mrb *pure.MrbState, byOid, result, byColumn *pure.RClass) {
	symCoders, symDefault := mrb.Intern("@coders"), mrb.Intern("@default_type_map")
	mrb.DefineFastMethod(byOid, "build_column_map", pure.ArgsReq(1), func(mrb *pure.MrbState, self pure.Value, args []pure.Value) (pure.Value, bool) {
		if len(args) != 1 || mrb.ClassOf(args[0]) != result {
			return pure.NilValue(), false
		}
		r, _ := getRes(mrb, args[0])
		byFormat := mrb.IVGet(self, symCoders)
		if r == nil || byFormat.Type() != pure.MrbTTArray {
			return pure.NilValue(), false
		}
		cols := mrb.AryNew()
		for _, f := range r.fields {
			mrb.AryPush(cols, mrb.HashFetch(mrb.AryRef(byFormat, int(f.Format)), mrb.Int64Value(int64(f.DataTypeOID)), pure.NilValue()))
		}
		tm, err := mrb.Funcall(byColumn.Value(), "new", cols)
		if err == nil {
			if d := mrb.IVGet(self, symDefault); d.Bool() {
				_, err = mrb.Funcall(tm, "default_type_map=", d)
			}
		}
		if err != nil {
			return mrb.RaiseError(err).Value(), true
		}
		return tm, true
	})
}
