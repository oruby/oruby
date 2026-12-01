package pure

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestOpcodeTableMatchesOpsH(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(mrubyDir, "include/mruby/ops.h"))
	if err != nil {
		t.Skip("mruby submodule not present")
	}
	re := regexp.MustCompile(`(?m)^OPCODE\((\w+),\s*(\w+)\)`)
	fmts := map[string]OperandFormat{"Z": FmtZ, "B": FmtB, "BB": FmtBB, "BBB": FmtBBB, "BS": FmtBS, "BSS": FmtBSS, "S": FmtS, "W": FmtW}
	ms := re.FindAllStringSubmatch(string(src), -1)
	if len(ms) != int(NumOpcodes) {
		t.Fatalf("ops.h has %d opcodes, Go table %d", len(ms), NumOpcodes)
	}
	for i, m := range ms {
		if OpTable[i].Name != m[1] || OpTable[i].Format != fmts[m[2]] {
			t.Errorf("opcode %d: ops.h %s/%s, Go %s/%d", i, m[1], m[2], OpTable[i].Name, OpTable[i].Format)
		}
	}
}
