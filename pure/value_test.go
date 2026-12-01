package pure

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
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
