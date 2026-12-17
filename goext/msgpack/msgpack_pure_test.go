//go:build oruby_pure

package msgpack_test

import (
	"testing"

	_ "github.com/oruby/oruby/gem/stdlib"
	_ "github.com/oruby/oruby/goext/msgpack"
	"github.com/oruby/oruby/pure"
)

func TestMessagePackPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("msgpack"); err != nil {
		t.Fatalf("require msgpack: %v", err)
	}

	mpMod := mrb.ModuleGet("MessagePack").Value()

	// Round-trip scalar + array + hash payload
	h := mrb.HashNew()
	mrb.HashSet(h, mrb.StrNew("a"), pure.IntValue(42))
	mrb.HashSet(h, mrb.StrNew("b"), pure.BoolValue(true))
	mrb.HashSet(h, mrb.StrNew("c"), pure.FloatValue(3.5))
	mrb.HashSet(h, mrb.StrNew("d"), mrb.AryNewFromValues(mrb.StrNew("x"), pure.NilValue()))

	packed, err := mrb.Funcall(mpMod, "pack", h)
	if err != nil {
		t.Fatalf("MessagePack.pack: %v", err)
	}
	unpacked, err := mrb.Funcall(mpMod, "unpack", packed)
	if err != nil {
		t.Fatalf("MessagePack.unpack: %v", err)
	}
	eq, err := mrb.Funcall(unpacked, "==", h)
	if err != nil || eq != pure.TrueValue() {
		t.Fatalf("round-trip mismatch: eq=%v err=%v", eq, err)
	}

	// symbolize_keys: true
	kw := mrb.HashNew()
	mrb.HashSet(kw, pure.SymbolValue(mrb.Intern("symbolize_keys")), pure.TrueValue())
	symHash, err := mrb.FuncallArgvKw(mpMod, mrb.Intern("unpack"), []pure.Value{packed}, kw, nil)
	if err != nil {
		t.Fatalf("MessagePack.unpack(symbolize_keys: true): %v", err)
	}
	val, err := mrb.Funcall(symHash, "[]", pure.SymbolValue(mrb.Intern("a")))
	if err != nil || !val.IsInt() || val.Int() != 42 {
		t.Fatalf("symbolize_keys['a'] = %v, %v; want 42", val, err)
	}

	// Packer + Unpacker streaming
	pCls, err := mrb.ConstGet(mrb.ModuleGet("MessagePack"), mrb.Intern("Packer"))
	if err != nil {
		t.Fatal(err)
	}
	uCls, err := mrb.ConstGet(mrb.ModuleGet("MessagePack"), mrb.Intern("Unpacker"))
	if err != nil {
		t.Fatal(err)
	}
	pk, err := mrb.Funcall(pCls, "new")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.Funcall(pk, "pack", pure.IntValue(123456789)); err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.Funcall(pk, "pack", mrb.StrNew("stream")); err != nil {
		t.Fatal(err)
	}
	buf, err := mrb.Funcall(pk, "to_s")
	if err != nil {
		t.Fatal(err)
	}
	up, err := mrb.Funcall(uCls, "new")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.Funcall(up, "feed", buf); err != nil {
		t.Fatal(err)
	}
	v1, err := mrb.Funcall(up, "read")
	if err != nil || !v1.IsInt() || v1.Int() != 123456789 {
		t.Fatalf("stream read 1 = %v, %v", v1, err)
	}
	v2, err := mrb.Funcall(up, "read")
	if err != nil || v2.String() != "stream" {
		t.Fatalf("stream read 2 = %v, %v", v2, err)
	}
}
