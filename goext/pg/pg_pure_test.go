//go:build oruby_pure

package pg_test

import (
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
