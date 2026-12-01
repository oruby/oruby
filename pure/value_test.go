package pure

import (
	"math"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"unsafe"
)

func TestTypeOrderMatchesValueH(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(mrubyDir, "include/mruby/value.h"))
	if err != nil {
		t.Skip("mruby submodule not present")
	}
	re := regexp.MustCompile(`f\((MRB_TT_\w+),`)
	ms := re.FindAllStringSubmatch(string(src), -1)
	want := []Type{MrbTTFalse, MrbTTTrue, MrbTTSymbol, MrbTTUndef, MrbTTFree, MrbTTFloat, MrbTTInteger,
		MrbTTCptr, MrbTTObject, MrbTTClass, MrbTTModule, MrbTTSClass, MrbTTHash, MrbTTCData, MrbTTException,
		MrbTTIClass, MrbTTProc, MrbTTArray, MrbTTString, MrbTTRange, MrbTTEnv, MrbTTFiber, MrbTTStruct,
		MrbTTIStruct, MrbTTBreak, MrbTTComplex, MrbTTRational, MrbTTBigInt, MrbTTBacktrace, MrbTTSet, MrbTTSVar}
	if len(ms) != len(want) || int(MrbTTMaxDefine) != len(ms) {
		t.Fatalf("value.h has %d types, Go %d", len(ms), len(want))
	}
	for i, m := range ms {
		if int(want[i]) != i {
			t.Errorf("%s: Go value %d, want %d", m[1], want[i], i)
		}
	}
}

func TestValueLayoutAndSentinels(t *testing.T) {
	if sz := unsafe.Sizeof(Value{}); sz != 16 {
		t.Fatalf("sizeof(Value) = %d, want 16", sz)
	}

	var zero Value
	if !zero.IsNil() || zero.IsFalse() || zero.IsTrue() || zero.Truthy() ||
		zero.Type() != MrbTTFalse || !zero.Immediate() || zero.Ptr() != nil {
		t.Fatalf("zero Value failed nil invariants: %+v", zero)
	}
	if !zero.Identical(NilValue()) {
		t.Fatal("zero Value not identical to NilValue()")
	}

	fv := FalseValue()
	if fv.IsNil() || !fv.IsFalse() || fv.Truthy() || fv.Type() != MrbTTFalse || !fv.Immediate() || fv.Ptr() != nil {
		t.Fatalf("FalseValue failed invariants: %+v", fv)
	}
	if fv.Identical(zero) {
		t.Fatal("FalseValue must not be identical to NilValue")
	}

	tv := TrueValue()
	if !tv.IsTrue() || !tv.Truthy() || tv.Type() != MrbTTTrue || !tv.Immediate() || tv.Ptr() != nil {
		t.Fatalf("TrueValue failed invariants: %+v", tv)
	}

	uv := UndefValue()
	if !uv.IsUndef() || uv.Type() != MrbTTUndef || !uv.Immediate() || uv.Ptr() != nil {
		t.Fatalf("UndefValue failed invariants: %+v", uv)
	}

	for _, n := range []int64{0, -1, 42, math.MinInt64, math.MaxInt64} {
		iv := IntValue(n)
		if !iv.IsInt() || iv.Type() != MrbTTInteger || !iv.Immediate() || iv.Ptr() != nil || iv.Int() != n {
			t.Fatalf("IntValue(%d) failed: %+v", n, iv)
		}
		if !iv.Identical(IntValue(n)) {
			t.Fatalf("IntValue(%d) not identical to itself", n)
		}
	}

	fl := FloatValue(1.5)
	if !fl.IsFloat() || fl.Type() != MrbTTFloat || !fl.Immediate() || fl.Ptr() != nil || fl.Float() != 1.5 {
		t.Fatalf("FloatValue(1.5) failed: %+v", fl)
	}

	sym := SymbolValue(42)
	if !sym.IsSym() || sym.Type() != MrbTTSymbol || !sym.Immediate() || sym.Ptr() != nil || sym.Sym() != 42 {
		t.Fatalf("SymbolValue(42) failed: %+v", sym)
	}

	x := 123
	y := 456
	cp1 := CptrValue(unsafe.Pointer(&x))
	cp2 := CptrValue(unsafe.Pointer(&x))
	cp3 := CptrValue(unsafe.Pointer(&y))
	if cp1.Type() != MrbTTCptr || !cp1.Immediate() || cp1.Ptr() != unsafe.Pointer(&x) {
		t.Fatalf("CptrValue failed: %+v", cp1)
	}
	if !cp1.Identical(cp2) || cp1.Identical(cp3) {
		t.Fatal("CptrValue Identical failed")
	}

	mrb := Open()
	defer mrb.Close()
	idNil := objID(mrb, NilValue()).Int()
	idFalse := objID(mrb, FalseValue()).Int()
	if idNil == idFalse {
		t.Fatalf("nil and false object_id collided: %d", idNil)
	}
}
