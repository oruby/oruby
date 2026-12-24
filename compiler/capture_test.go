package compiler

import (
	"strings"
	"testing"
)

func TestWithCapture(t *testing.T) {
	get := Instruction{Op: OpGETUPVAR, A: 2, B: 4}
	ret := Instruction{Op: OpRETURN, A: 2}
	for _, c := range []struct {
		ops  []Instruction
		want bool
	}{
		{[]Instruction{get, ret}, true},
		{[]Instruction{{Op: OpENTER}, get, ret}, true},
		{[]Instruction{{Op: OpENTER, A: 1 << 18}, get, ret}, false},     // takes an argument
		{[]Instruction{{Op: OpGETUPVAR, A: 2, B: 4, C: 1}, ret}, false}, // two frames out
		{[]Instruction{get, {Op: OpRETURN, A: 3}}, false},
		{[]Instruction{get, {Op: OpBREAK, A: 2}}, false},
	} {
		got := withCapture("oruby.AotSig{Known: true}", &IRepUnit{Instructions: c.ops})
		if strings.HasSuffix(got, ", Capture: 5}") != c.want {
			t.Errorf("%v: %s", c.ops, got)
		}
	}
}
