//go:build oruby_pure

package marshal_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/gem/marshal"
	_ "github.com/oruby/oruby/gem/regexp"
	"github.com/oruby/oruby/pure"
)

func TestMarshalLoadedStringsOwnTheirBytes(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	marshal := mrb.ModuleGet("Marshal").Value()
	value := mrb.AryNewFromValues(
		mrb.StrNew("first"), mrb.StrNew("second"),
		pure.IntValue(-65536), pure.IntValue(128), pure.IntValue(65536),
	)
	dumped, err := mrb.Funcall(marshal, "dump", value)
	if err != nil {
		t.Fatal(err)
	}
	before := bytes.Clone(dumped.Bytes())
	loaded, err := mrb.Funcall(marshal, "load", dumped)
	if err != nil {
		t.Fatal(err)
	}
	items := loaded.Array()
	if len(items) != 5 || items[2].Int() != -65536 || items[3].Int() != 128 || items[4].Int() != 65536 {
		t.Fatalf("incorrect decoded values: %v", items)
	}
	items[0].Bytes()[0] = 'F'
	if items[1].String() != "second" || !bytes.Equal(dumped.Bytes(), before) {
		t.Fatal("editing one loaded string changed another string or the serialized input")
	}
	clear(dumped.Bytes())
	if items[0].String() != "First" || items[1].String() != "second" {
		t.Fatal("editing the serialized input changed the decoded strings")
	}
}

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

func TestMarshalStructPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	structCls := mrb.ClassGet("Struct")
	pairClsVal, err := mrb.Funcall(structCls.Value(), "new", mrb.SymbolValue(mrb.Intern("a")), mrb.SymbolValue(mrb.Intern("b")))
	if err != nil {
		t.Fatalf("Struct.new: %v", err)
	}
	mrb.DefineGlobalConst("MarshalPair", pairClsVal)

	inst, err := mrb.Funcall(pairClsVal, "new", pure.IntValue(7), mrb.StrNew("ok"))
	if err != nil {
		t.Fatalf("MarshalPair.new: %v", err)
	}

	marshalMod := mrb.ModuleGet("Marshal").Value()
	dumped, err := mrb.Funcall(marshalMod, "dump", inst)
	if err != nil {
		t.Fatalf("Marshal.dump(struct): %v", err)
	}
	if len(dumped.Bytes()) < 3 || dumped.Bytes()[2] != 'S' {
		t.Fatalf("expected 'S' struct tag in marshal stream, got %x", dumped.Bytes())
	}

	loaded, err := mrb.Funcall(marshalMod, "load", dumped)
	if err != nil {
		t.Fatalf("Marshal.load(struct): %v", err)
	}
	eq, err := mrb.Funcall(inst, "==", loaded)
	if err != nil || !eq.Bool() {
		t.Fatalf("struct round-trip mismatch: eq=%v err=%v", eq, err)
	}
}

// TestMarshalReaderGuardedBuiltinCalls: the reader runs the still-installed
// builtins (String#force_encoding) without a Ruby frame and writes Hash
// entries through the primitive (as MRI's rb_hash_aset), but a redefined
// force_encoding must still be seen.
func TestMarshalReaderGuardedBuiltinCalls(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	marshal := mrb.ModuleGet("Marshal").Value()

	dumped, err := mrb.Funcall(marshal, "dump", mrb.StrNew("hello"))
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := mrb.Funcall(marshal, "load", dumped)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.String() != "hello" {
		t.Fatalf("loaded = %v", loaded)
	}

	feCalls := 0
	mrb.StringClass().DefineMethodV("force_encoding", func(mrb *pure.MrbState, self pure.Value) pure.Value {
		feCalls++
		return self
	}, mrb.ArgsReq(1))
	dumped2, err := mrb.Funcall(marshal, "dump", mrb.StrNew("hi"))
	if err != nil {
		t.Fatal(err)
	}
	loaded2, err := mrb.Funcall(marshal, "load", dumped2)
	if err != nil {
		t.Fatal(err)
	}
	if feCalls == 0 {
		t.Fatal("redefined String#force_encoding was not called during load")
	}
	if loaded2.String() != "hi" {
		t.Fatalf("loaded after redefinition = %v", loaded2)
	}

	asetCalls := 0
	mrb.HashClass().DefineMethodV("[]=", func(mrb *pure.MrbState, self pure.Value) pure.Value {
		asetCalls++
		args := mrb.GetArgs()
		mrb.HashSet(self, args.Item(0), args.Item(1))
		return args.Item(1)
	}, mrb.ArgsReq(2))
	h := mrb.HashNew()
	mrb.HashSet(h, mrb.StrNew("a"), pure.IntValue(1))
	dumpedH, err := mrb.Funcall(marshal, "dump", h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.Funcall(marshal, "load", dumpedH); err != nil {
		t.Fatal(err)
	}
	if asetCalls != 0 {
		t.Errorf("Hash#[]= ran %d times during load, want 0 (the primitive writes entries, as MRI's rb_hash_aset)", asetCalls)
	}
}

func TestMarshalEncodingOverrideReceivesFreshNames(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	marshal := mrb.ModuleGet("Marshal").Value()
	input := mrb.AryNewFromValues(mrb.StrNew("first"), mrb.StrNew("second"))
	dumped, err := mrb.Funcall(marshal, "dump", input)
	if err != nil {
		t.Fatal(err)
	}

	binaryCalls := 0
	mrb.StringClass().DefineMethodV("force_encoding", func(mrb *pure.MrbState, self pure.Value) pure.Value {
		name := mrb.GetArgsFirst()
		if name.String() == "ASCII-8BIT" {
			binaryCalls++
			name.Bytes()[0] = 'x'
		}
		return self
	}, mrb.ArgsReq(1))
	if _, err := mrb.Funcall(marshal, "load", dumped); err != nil {
		t.Fatal(err)
	}
	if binaryCalls != 2 {
		t.Fatalf("ASCII-8BIT name arrived intact on %d calls, want 2", binaryCalls)
	}
}

// A NameError's receiver is left out of the dump, as MRI's: Minitest dumps
// a test's error, and a NoMethodError raised in an ActionView template has
// a receiver of an anonymous class. MRI 4.1's output.
func TestMarshalNameErrorReceiverPure(t *testing.T) {
	compiler, _ := filepath.Abs("../../bin/orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	src, err := os.ReadFile("testdata/name_error_receiver.rb")
	if err != nil {
		t.Fatal(err)
	}
	v, err := mrb.EvalString(string(src), "name_error_receiver.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	want := `[NoMethodError, "undefined method 'nope' fo", :nope, NameError, "m", :n, TypeError]`
	if err != nil || v.String() != want {
		t.Fatalf("got %v, %v, want %s", v.String(), err, want)
	}
}
