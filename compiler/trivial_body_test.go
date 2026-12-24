package compiler

import "testing"

// TestTrivialBody: the shapes of Rails' html_safe?, SafeBuffer#to_s and
// html_safe? (mrbc's bytecode for them) are recorded; anything else is not.
func TestTrivialBody(t *testing.T) {
	enter := Instruction{Op: OpENTER}
	cases := []struct {
		ops      []Instruction
		syms     []string
		body, iv string
	}{
		{[]Instruction{enter, {Op: OpRETFALSE}}, nil, "AotBodyFalse", ""},
		{[]Instruction{enter, {Op: OpRETTRUE}}, nil, "AotBodyTrue", ""},
		{[]Instruction{enter, {Op: OpRETSELF}}, nil, "AotBodySelf", ""},
		{[]Instruction{enter, {Op: OpLOADFALSE, A: 2}, {Op: OpRETURN, A: 2}}, nil, "AotBodyFalse", ""},
		{[]Instruction{enter, {Op: OpLOADSELF, A: 2}, {Op: OpNOP}, {Op: OpRETURN, A: 2}}, nil, "AotBodySelf", ""},
		{[]Instruction{enter, {Op: OpGETIV, A: 2, B: 0}, {Op: OpSEND0, A: 2, B: 1}, {Op: OpRETURN, A: 2}},
			[]string{"@html_unsafe", "nil?"}, "AotBodyIvarNil", "@html_unsafe"},
		{[]Instruction{enter, {Op: OpSSEND0, A: 2, B: 0}, {Op: OpRETURN, A: 2}}, []string{"hidden"}, "AotBodySelfCall", "hidden"},
		{[]Instruction{enter, {Op: OpSSEND, A: 2, B: 0}, {Op: OpRETURN, A: 2}}, []string{"hidden"}, "AotBodySelfCall", "hidden"},
		// not trivial
		{[]Instruction{enter, {Op: OpSSEND, A: 2, B: 0, C: 1}, {Op: OpRETURN, A: 2}}, []string{"hidden"}, "", ""},
		{[]Instruction{enter, {Op: OpGETIV, A: 2, B: 0}, {Op: OpSEND0, A: 2, B: 1}, {Op: OpRETURN, A: 2}},
			[]string{"@x", "empty?"}, "", ""},
		{[]Instruction{enter, {Op: OpLOADFALSE, A: 2}, {Op: OpRETURN, A: 3}}, nil, "", ""},
		{[]Instruction{{Op: OpENTER, A: 1 << 18}, {Op: OpRETFALSE}}, nil, "", ""},
		{[]Instruction{enter, {Op: OpLOADTRUE, A: 2}, {Op: OpLOADFALSE, A: 2}, {Op: OpRETURN, A: 2}}, nil, "", ""},
	}
	for i, c := range cases {
		body, iv := trivialBody(&IRepUnit{Instructions: c.ops, Syms: c.syms})
		if body != c.body || iv != c.iv {
			t.Errorf("case %d: got %q %q, want %q %q", i, body, iv, c.body, c.iv)
		}
	}
	if b, _ := trivialBody(&IRepUnit{Instructions: []Instruction{enter, {Op: OpRETFALSE}}, Catch: []CatchHandler{{}}}); b != "" {
		t.Errorf("a body with a rescue is %q", b)
	}
}
