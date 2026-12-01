//go:build oruby_pure

package marshal_test

import (
	"testing"

	_ "github.com/oruby/oruby/gem/marshal"
	_ "github.com/oruby/oruby/gem/regexp"
	"github.com/oruby/oruby/pure"
)

func TestMarshalPure(t *testing.T) {
	mrb := pure.Open()

	// Round-trip core primitives, arrays, hashes, ranges, symbols, strings
	orig := mrb.HashNew()
	mrb.HashSet(orig, mrb.SymbolValue(mrb.Intern("nil")), pure.NilValue())
	mrb.HashSet(orig, mrb.SymbolValue(mrb.Intern("t")), pure.BoolValue(true))
	mrb.HashSet(orig, mrb.SymbolValue(mrb.Intern("f")), pure.BoolValue(false))
	mrb.HashSet(orig, mrb.SymbolValue(mrb.Intern("int")), pure.IntValue(123456))
	mrb.HashSet(orig, mrb.SymbolValue(mrb.Intern("neg")), pure.IntValue(-42))
	mrb.HashSet(orig, mrb.SymbolValue(mrb.Intern("flt")), mrb.FloatValue(3.5))
	mrb.HashSet(orig, mrb.SymbolValue(mrb.Intern("str")), mrb.StrNew("hello marshal"))
	arr := mrb.AryNewFromValues(pure.IntValue(1), mrb.StrNew("two"), mrb.RangeNew(pure.IntValue(1), pure.IntValue(5), false))
	mrb.HashSet(orig, mrb.SymbolValue(mrb.Intern("arr")), arr)

	marshalMod := mrb.ModuleGet("Marshal").Value()
	dumped, err := mrb.Funcall(marshalMod, "dump", orig)
	if err != nil {
		t.Fatalf("Marshal.dump: %v", err)
	}
	if len(dumped.Bytes()) < 2 || dumped.Bytes()[0] != 4 || dumped.Bytes()[1] != 8 {
		t.Fatalf("unexpected marshal header: %x", dumped.Bytes())
	}

	loaded, err := mrb.Funcall(marshalMod, "load", dumped)
	if err != nil {
		t.Fatalf("Marshal.load: %v", err)
	}
	eq, err := mrb.Funcall(orig, "==", loaded)
	if err != nil || !eq.Bool() {
		os, _ := mrb.Inspect(orig)
		ls, _ := mrb.Inspect(loaded)
		t.Fatalf("round-trip mismatch: orig=%s loaded=%s err=%v", os, ls, err)
	}

	// Invalid marshal header should error cleanly
	if _, err := mrb.Funcall(marshalMod, "load", mrb.StrNew("\x00\x00bad")); err == nil {
		t.Fatal("expected error for invalid marshal header")
	}
}
