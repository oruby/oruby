package pure

import (
	"bytes"
	"testing"
)

// Output buffers grow through reused buffers; the bytes of one that another
// String shares, or that a finished page holds, are never reused.
func TestErbSpareBuffers(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	page := func(c byte, n int) *RString {
		raw := mrb.StrNewBytes(nil).str()
		piece := bytes.Repeat([]byte{c}, 700)
		for len(raw.bytes()) < n {
			mrb.erbAppend(raw, piece)
		}
		return raw
	}
	same := func(what string, b []byte, c byte) {
		t.Helper()
		for i, x := range b {
			if x != c {
				t.Fatalf("%s: byte %d is %q, want %q", what, i, x, c)
			}
		}
	}
	a := page('a', 70000)
	for i, l := range mrb.erbSpare {
		if len(l) != 1 {
			t.Fatalf("%d spare buffers of class %d, want 1", len(l), i)
		}
	}
	b := page('b', 70000)
	same("first page", a.bytes(), 'a')
	same("second page", b.bytes(), 'b')

	// raw became shared while a compiled template held it
	raw := page('c', 20000)
	view := raw.bytes()[:len(raw.bytes()):len(raw.bytes())]
	raw.flags |= strFlagShared
	for len(raw.bytes()) < 40000 {
		mrb.erbAppend(raw, []byte("cccccccc"))
	}
	for range 3 {
		page('d', 70000)
	}
	same("shared view", view, 'c')
	same("buffer that was shared", raw.bytes(), 'c')

	// appending a buffer to itself
	self := page('e', 15000)
	mrb.erbAppend(self, self.bytes())
	same("self append", self.bytes(), 'e')
	if len(self.bytes()) != 2*15400 {
		t.Fatalf("self append made %d bytes", len(self.bytes()))
	}
}

// A page body appended in one piece does not double a large buffer; one
// that grows in small pieces does.
func TestErbRoomForPageBody(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	raw := mrb.StrNewBytes(nil).str()
	for len(raw.bytes()) < 36000 {
		mrb.erbAppend(raw, bytes.Repeat([]byte("h"), 500))
	}
	mrb.erbAppend(raw, bytes.Repeat([]byte("b"), 99000))
	if n, c := len(raw.bytes()), raw.cap(); n != 135000 || c < n+n/8 || c > 160<<10 {
		t.Errorf("%d bytes in a buffer of %d", n, c)
	}
	c := raw.cap()
	for len(raw.bytes()) < c+1 {
		mrb.erbAppend(raw, []byte("footer"))
	}
	if raw.cap() != 256<<10 {
		t.Errorf("grown in small pieces to %d", raw.cap())
	}
	if b := raw.bytes(); b[35999] != 'h' || b[36000] != 'b' || b[134999] != 'b' || b[135000] != 'f' {
		t.Error("wrong bytes")
	}
}
