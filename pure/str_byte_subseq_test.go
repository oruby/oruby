//go:build oruby_pure

package pure

import (
	"strings"
	"testing"
)

func TestStrByteSubseq(t *testing.T) {
	mrb := MrbOpen()
	defer mrb.Close()

	// Normal ASCII, UTF-8, and mid-character byte ranges
	s := mrb.StrNew("a\u00e9b") // bytes: 'a', 0xc3, 0xa9, 'b'
	sub, err := mrb.StrByteSubseq(s, 1, 2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sub.String() != "\u00e9" {
		t.Fatalf("got %q, want %q", sub.String(), "\u00e9")
	}
	mid, err := mrb.StrByteSubseq(s, 1, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(mid.str().bytes()) != 1 || mid.str().bytes()[0] != 0xc3 {
		t.Fatalf("got bytes %x, want c3", mid.str().bytes())
	}

	// Empty slices
	empty, err := mrb.StrByteSubseq(s, len(s.str().bytes()), 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if empty.String() != "" {
		t.Fatalf("got %q, want empty", empty.String())
	}

	// Encoding preservation (BINARY, EUC-JP, UTF-16LE)
	for _, enc := range []string{"ASCII-8BIT", "EUC-JP", "UTF-16LE"} {
		ev, err := mrb.Funcall(mrb.StrNew("abcd"), "force_encoding", mrb.StrNew(enc))
		if err != nil {
			t.Fatalf("force_encoding %s: %v", enc, err)
		}
		got, err := mrb.StrByteSubseq(ev, 0, 2)
		if err != nil {
			t.Fatalf("StrByteSubseq %s: %v", enc, err)
		}
		encV, err := mrb.Funcall(got, "encoding")
		if err != nil {
			t.Fatalf("encoding %s: %v", enc, err)
		}
		nameV, err := mrb.Funcall(encV, "name")
		if err != nil {
			t.Fatalf("encoding.name %s: %v", enc, err)
		}
		if nameV.String() != enc {
			t.Fatalf("encoding = %q, want %q", nameV.String(), enc)
		}
	}

	// Copy-on-write isolation: mutating original does not affect sub and vice versa
	orig := mrb.StrNew("hello world")
	kept, err := mrb.StrByteSubseq(orig, 6, 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	mrb.StrCatCstr(orig, "!")
	if _, err := mrb.Funcall(orig, "setbyte", IntValue(6), IntValue('X')); err != nil {
		t.Fatalf("setbyte orig: %v", err)
	}
	if kept.String() != "world" {
		t.Fatalf("after orig mutation, kept = %q, want %q", kept.String(), "world")
	}

	orig2 := mrb.StrNew("hello world")
	kept2, err := mrb.StrByteSubseq(orig2, 0, 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := mrb.Funcall(kept2, "setbyte", IntValue(0), IntValue('J')); err != nil {
		t.Fatalf("setbyte kept2: %v", err)
	}
	if kept2.String() != "Jello" {
		t.Fatalf("kept2 = %q, want %q", kept2.String(), "Jello")
	}
	if orig2.String() != "hello world" {
		t.Fatalf("after kept2 mutation, orig2 = %q, want %q", orig2.String(), "hello world")
	}

	// Shared storage (256 bytes or more): isolated both ways too
	long := mrb.StrNew(strings.Repeat("a", 300) + "tail")
	shared, err := mrb.StrByteSubseq(long, 1, 299)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := mrb.Funcall(long, "setbyte", IntValue(1), IntValue('X')); err != nil {
		t.Fatalf("setbyte long: %v", err)
	}
	mrb.StrCatCstr(long, "!")
	if got := shared.String(); got != strings.Repeat("a", 299) {
		t.Fatalf("after long mutation, shared = %q...", got[:8])
	}
	if _, err := mrb.Funcall(shared, "setbyte", IntValue(0), IntValue('Y')); err != nil {
		t.Fatalf("setbyte shared: %v", err)
	}
	mrb.StrCatCstr(shared, "?")
	if got := long.String(); got != "aX"+strings.Repeat("a", 298)+"tail!" {
		t.Fatalf("after shared mutation, long = %q", got)
	}
	if got := shared.String(); got != "Y"+strings.Repeat("a", 298)+"?" {
		t.Fatalf("shared = %q", got)
	}

	// Errors
	if _, err := mrb.StrByteSubseq(IntValue(42), 0, 0); err == nil || !strings.Contains(err.Error(), "expected String") {
		t.Fatalf("non-String error = %v", err)
	}
	for _, tc := range [][2]int{{-1, 1}, {0, -1}, {3, 10}, {13, 0}} {
		if _, err := mrb.StrByteSubseq(orig, tc[0], tc[1]); err == nil || !strings.Contains(err.Error(), "outside string") {
			t.Fatalf("range (%d,%d) error = %v", tc[0], tc[1], err)
		}
	}
}
