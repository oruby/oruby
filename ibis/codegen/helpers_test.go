package codegen

import (
	"bytes"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestApplicationHTMLHelperProof(t *testing.T) {
	method := relationMethod(t, "badge", []string{"span", "class", "title", "content_tag"}, []byte{
		byte(pure.OpENTER), 8, 0, 0,
		byte(pure.OpLOADSYM), 5, 0,
		byte(pure.OpMOVE), 6, 1,
		byte(pure.OpLOADSYM), 7, 1,
		byte(pure.OpSTRING), 8, 0,
		byte(pure.OpDEBUG), 8, 0xce, 0,
		byte(pure.OpLOADSYM), 9, 2,
		byte(pure.OpMOVE), 10, 2,
		byte(pure.OpSSEND), 4, 3, 34,
		byte(pure.OpRETURN), 4,
	}, pure.PoolValue{Type: pure.PoolStr, Str: []byte("badge")})
	vm := pure.MrbOpen()
	defer vm.Close()
	if !contentTagWrapper(vm, method, 2) {
		t.Fatal("direct helper wrapper rejected")
	}
	if contentTagWrapper(vm, method, 1) {
		t.Fatal("wrong argument shape accepted")
	}
	method.Closure = true
	if contentTagWrapper(vm, method, 2) {
		t.Fatal("closure accepted")
	}
}

func TestApplicationStringHelperProof(t *testing.T) {
	code := []byte{
		byte(pure.OpENTER), 8, 0, 0,
		byte(pure.OpSTRING), 4, 0,
		byte(pure.OpMOVE), 5, 1,
		byte(pure.OpSTRCAT), 4,
		byte(pure.OpSTRING), 5, 1,
		byte(pure.OpSTRCAT), 4,
		byte(pure.OpMOVE), 5, 2,
		byte(pure.OpSTRCAT), 4,
		byte(pure.OpRETURN), 4,
	}
	pools := []pure.PoolValue{{Type: pure.PoolStr, Str: []byte("Item: ")}, {Type: pure.PoolStr, Str: []byte(" — ")}}
	method := relationMethod(t, "label", nil, code, pools...)
	vm := pure.MrbOpen()
	defer vm.Close()
	if !stringHelper(vm, method, 2) {
		t.Fatal("string interpolation rejected")
	}
	code[20] = byte(pure.OpADD)
	if stringHelper(vm, relationMethod(t, "label", nil, code, pools...), 2) {
		t.Fatal("unproven operator accepted")
	}
}

func TestCapturedHelperVariants(t *testing.T) {
	controller := &snapshot.Controller{Name: "EntriesController"}
	snap := &snapshot.Snapshot{}
	compiler := &pageCompiler{controller: controller, snap: snap, capturePlanning: true}
	operands := []helperOperand{
		{expr: "entry.Title.String", valid: "entry.Title.Valid"},
		helperPath("entryPath"),
	}
	var out strings.Builder
	if !compiler.emitHelper(&out, "w", "link_to", "", operands) || len(compiler.helpers) != 2 {
		t.Fatalf("expected nil and string variants: %+v", compiler.helpers)
	}
	regular, nilLabel := compiler.helpers[0], compiler.helpers[1]
	if helperSlots(regular) != 2 || helperSlots(nilLabel) != 1 {
		t.Fatal("incorrect helper slot count")
	}
	zero, one := 0, 1
	snap.Helpers = map[string]snapshot.CapturedHelper{
		regular.Key:  {Parts: []snapshot.HelperPart{{Text: "<a href=\""}, {Slot: &one}, {Text: "\">"}, {Slot: &zero}, {Text: "</a>"}}},
		nilLabel.Key: {Parts: []snapshot.HelperPart{{Text: "<a href=\""}, {Slot: &zero}, {Text: "\">"}, {Slot: &zero}, {Text: "</a>"}}},
	}
	compiler.capturePlanning = false
	compiler.helpers = nil
	out.Reset()
	if !compiler.emitHelper(&out, "w", "link_to", "", operands) {
		t.Fatal("captured helper variants rejected")
	}
	if !strings.Contains(out.String(), "if entry.Title.Valid") || !strings.Contains(out.String(), helperName(nilLabel)+"(w, entryPath)") {
		t.Fatalf("missing nil helper branch: %s", out.String())
	}
	var source bytes.Buffer
	emitHelperFunctions(&source, snap, []*compiledPage{{helpers: compiler.helpers}})
	if strings.Count(source.String(), "view.WriteEscaped(w, arg0)") != 3 {
		t.Fatalf("missing escaped slot reuse: %s", source.String())
	}
}
