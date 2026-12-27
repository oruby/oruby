//go:build oruby_pure

package pure

import "testing"

func TestStrCoderangeCacheInvalidation(t *testing.T) {
	mrb := MrbOpen()
	defer mrb.Close()

	s := mrb.StrNew("hello")
	if got := mrb.StrCoderange(s); got != StrASCII {
		t.Fatalf("ascii = %d, want %d", got, StrASCII)
	}
	if s.str().flags&strFlagCRMask != strCRASCII {
		t.Fatalf("expected strCRASCII cached")
	}

	// Appending non-ASCII UTF-8 must invalidate the cached ASCII coderange.
	mrb.StrCatCstr(s, "é")
	if got := mrb.StrCoderange(s); got != StrValid {
		t.Fatalf("valid utf8 = %d, want %d", got, StrValid)
	}

	// Setting an invalid UTF-8 byte must invalidate the cached Valid coderange.
	if _, err := mrb.Funcall(s, "setbyte", IntValue(0), IntValue(0xff)); err != nil {
		t.Fatalf("setbyte: %v", err)
	}
	if got := mrb.StrCoderange(s); got != StrBroken {
		t.Fatalf("broken utf8 = %d, want %d", got, StrBroken)
	}

	// force_encoding("ASCII-8BIT") must invalidate StrBroken -> StrBytes.
	if _, err := mrb.Funcall(s, "force_encoding", mrb.StrNew("ASCII-8BIT")); err != nil {
		t.Fatalf("force_encoding: %v", err)
	}
	if got := mrb.StrCoderange(s); got != StrBytes {
		t.Fatalf("binary = %d, want %d", got, StrBytes)
	}

	// force_encoding("EUC-JP") with invalid bytes must return StrBroken.
	if _, err := mrb.Funcall(s, "force_encoding", mrb.StrNew("EUC-JP")); err != nil {
		t.Fatalf("force_encoding EUC-JP: %v", err)
	}
	if got := mrb.StrCoderange(s); got != StrBroken {
		t.Fatalf("broken euc-jp = %d, want %d", got, StrBroken)
	}

	// Truncating to valid ASCII with force_encoding("UTF-8") must recompute StrASCII.
	mrb.StrResize(s, 0)
	if _, err := mrb.Funcall(s, "force_encoding", mrb.StrNew("UTF-8")); err != nil {
		t.Fatalf("force_encoding UTF-8: %v", err)
	}
	if got := mrb.StrCoderange(s); got != StrASCII {
		t.Fatalf("empty utf8 = %d, want %d", got, StrASCII)
	}

	// AotStrConcatInPlace appending non-ASCII UTF-8 must invalidate strCRASCII.
	if !mrb.AotStrConcatInPlace(s, mrb.StrNew("é")) {
		t.Fatal("AotStrConcatInPlace declined")
	}
	if got := mrb.StrCoderange(s); got != StrValid {
		t.Fatalf("after AotStrConcatInPlace = %d, want %d", got, StrValid)
	}
}
