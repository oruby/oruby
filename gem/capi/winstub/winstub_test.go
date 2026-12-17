package winstub

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// A stub reads back as a DLL with the exports it was built with: functions
// in code that jumps through a slot of .data, variables in .data
func TestBuildRoundTrip(t *testing.T) {
	exps := []Export{{"rb_define_method", false}, {"rb_cObject", true}, {"rb_ary_new", false}, {"rb_stdout", true}}
	img := Build(Name, exps)
	path := filepath.Join(t.TempDir(), Name)
	if err := os.WriteFile(path, img, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Exports(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []Export{{"rb_ary_new", false}, {"rb_cObject", true}, {"rb_define_method", false}, {"rb_stdout", true}}
	if len(got) != len(want) {
		t.Fatalf("exports %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("exports %v, want %v", got, want)
		}
	}

	f, err := pe.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if f.Characteristics&pe.IMAGE_FILE_DLL == 0 || f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		t.Fatalf("not an x64 DLL: %#x %#x", f.Characteristics, f.Machine)
	}
	text, data := f.Section(".text"), f.Section(".data")
	code, err := text.Data()
	if err != nil {
		t.Fatal(err)
	}
	// each stub jumps through a slot of its own, in .data
	for i := range 2 {
		c := code[i*stubSize:]
		if c[0] != 0xFF || c[1] != 0x25 {
			t.Fatalf("stub %d: % x", i, c[:8])
		}
		slot := text.VirtualAddress + uint32(i*stubSize) + 6 + binary.LittleEndian.Uint32(c[2:])
		if want := data.VirtualAddress + uint32(i*slotSize); slot != want {
			t.Fatalf("stub %d jumps through %#x, want %#x", i, slot, want)
		}
	}
	if !bytes.HasPrefix(img, []byte("MZ")) {
		t.Fatal("no MZ")
	}
}
