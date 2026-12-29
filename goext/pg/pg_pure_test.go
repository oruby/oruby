//go:build oruby_pure

package pg_test

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/gem/stdlib"
	_ "github.com/oruby/oruby/goext/pg"
	"github.com/oruby/oruby/pure"
)

func TestPGPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("pg"); err != nil {
		t.Fatalf("require pg: %v", err)
	}

	pgMod := mrb.ModuleGet("PG")
	ver, err := mrb.ConstGet(pgMod, mrb.Intern("VERSION"))
	if err != nil || ver.String() == "" {
		t.Fatalf("PG::VERSION = %v, %v", ver, err)
	}

	connCls, err := mrb.ConstGet(pgMod, mrb.Intern("Connection"))
	if err != nil {
		t.Fatal(err)
	}
	esc, err := mrb.Funcall(connCls, "escape_string", mrb.StrNew("O'Reilly"))
	if err != nil || esc.String() != "O''Reilly" {
		t.Fatalf("escape_string = %q, %v; want O''Reilly", esc.String(), err)
	}
	qid, err := mrb.Funcall(connCls, "quote_ident", mrb.StrNew(`my"col`))
	if err != nil || qid.String() != `"my""col"` {
		t.Fatalf("quote_ident = %q, %v", qid.String(), err)
	}

	// TextEncoder::Integer & TextDecoder::Integer
	teMod, err := mrb.ConstGet(pgMod, mrb.Intern("TextEncoder"))
	if err != nil {
		t.Fatal(err)
	}
	tdMod, err := mrb.ConstGet(pgMod, mrb.Intern("TextDecoder"))
	if err != nil {
		t.Fatal(err)
	}
	intEncCls, err := mrb.Funcall(teMod, "const_get", mrb.StrNew("Integer"))
	if err != nil {
		t.Fatal(err)
	}
	intDecCls, err := mrb.Funcall(tdMod, "const_get", mrb.StrNew("Integer"))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := mrb.Funcall(intEncCls, "new")
	if err != nil {
		t.Fatal(err)
	}
	dec, err := mrb.Funcall(intDecCls, "new")
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := mrb.Funcall(enc, "encode", pure.IntValue(42))
	if err != nil || encoded.String() != "42" {
		t.Fatalf("TextEncoder::Integer#encode(42) = %q, %v", encoded.String(), err)
	}
	decoded, err := mrb.Funcall(dec, "decode", mrb.StrNew("42"))
	if err != nil || !decoded.IsInt() || decoded.Int() != 42 {
		t.Fatalf("TextDecoder::Integer#decode('42') = %v, %v", decoded, err)
	}

	// BasicTypeRegistry + TypeMapByColumn
	regCls, err := mrb.ConstGet(pgMod, mrb.Intern("BasicTypeRegistry"))
	if err != nil {
		t.Fatal(err)
	}
	reg, err := mrb.Funcall(regCls, "new")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.Funcall(reg, "register_default_types"); err != nil {
		t.Fatalf("register_default_types: %v", err)
	}
	tmCls, err := mrb.ConstGet(pgMod, mrb.Intern("TypeMapByColumn"))
	if err != nil {
		t.Fatal(err)
	}
	if tmCls.IsNil() {
		t.Fatal("PG::TypeMapByColumn missing")
	}
}

// lookup_coder and build_column_map have Go versions (pg_pure.go): the
// answers are those of types.rb.
func TestPGTypeMapsPure(t *testing.T) {
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	v, err := mrb.EvalString(`
require "pg"
out = []
int = PG::TextEncoder::Integer.new(oid: 20)
str = PG::TextEncoder::String.new(oid: 25)
cmp = PG::TextEncoder::Boolean.new(oid: 16)
tm = PG::TypeMapByClass.new
look = ->(v) { (r = tm.send(:lookup_coder, v)).respond_to?(:oid) ? r.oid : r }
out << look.(1)
tm[Integer] = int
tm[String] = str
tm[Comparable] = cmp
class SubStr < String; end
class Named; def class = Integer; end
class Pre < Array; prepend Comparable; end
out << [look.(1), look.("s"), look.(SubStr.new), look.(1.5), look.(nil), look.([]), look.(Named.new), look.(Pre.new)]
tm[Integer] = nil
tm[Float] = :pick
tm[Kernel] = ->(_) { nil }
out << [look.(1), look.(2.5), look.(nil).class, look.(BasicObject) .class]
out << tm.frozen?
if (conn = PG.connect(dbname: "postgres", host: "127.0.0.1") rescue nil)
  oid = PG::TypeMapByOid.new
  oid.add_coder(PG::TextDecoder::Integer.new(oid: 23))
  oid.max_rows_for_online_lookup = 0
  res = conn.exec("select 1::int4 as a, 'x'::text as b, 2::int8 as c")
  oid.default_type_map = PG::TypeMapAllStrings.new
  m = oid.build_column_map(res)
  ok = [m.class, m.oids, m.default_type_map.class, res.map_types!(oid).values] ==
    [PG::TypeMapByColumn, [23, nil, nil], PG::TypeMapAllStrings, [[1, "x", "2"]]]
  raise "column map: #{[m.class, m.oids, m.default_type_map.class, res.values].inspect}" unless ok
  begin; oid.build_column_map(1); raise "no error"; rescue TypeError => e; raise e.message unless e.message.start_with?("wrong argument type Integer"); end
  conn.close
end
out.inspect
`, "typemaps.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	if want := "[nil, [20, 25, 25, 16, nil, nil, 20, 16], [16, :pick, Proc, Proc], false]"; v.String() != want {
		t.Errorf("got  %s\nwant %s", v.String(), want)
	}
}
