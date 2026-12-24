package pure

import "testing"

// String#html_safe (erbStrHtmlSafe) shares the receiver's bytes with the
// SafeBuffer: a write to either side must not show in the other.
func TestErbHtmlSafeSharesBytes(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	if _, err := mrb.LoadIrepBytes(compile(t, `
module ActiveSupport
  class SafeBuffer < String
    def html_safe?
      true
    end
    def to_s
      self
    end
  end
end
`, false)); err != nil {
		t.Fatal(err)
	}
	mrb.erbFast.refresh(mrb)
	mk := func(s string) Value {
		v := mrb.StrNew(s + "")
		mrb.StrCatBytes(v, []byte("def")) // spare capacity past len
		return v
	}
	s := mk("abc")
	b, ok := mrb.erbStrHtmlSafe(s)
	if !ok {
		t.Fatal("SafeBuffer not recognized")
	}
	mrb.StrCatBytes(s, []byte("XYZ"))
	mrb.StrCatBytes(b, []byte("123"))
	if got := s.String(); got != "abcdefXYZ" {
		t.Errorf("receiver = %q", got)
	}
	if got := b.String(); got != "abcdef123" {
		t.Errorf("buffer = %q", got)
	}
	// shrink then append: must not write over the other side's bytes
	s2 := mk("hello")
	b2, _ := mrb.erbStrHtmlSafe(s2)
	mrb.StrResize(s2, 2)
	// compiled String#<< appends without unsharing (a shared view has no
	// spare capacity, so append copies)
	if !mrb.AotStrConcatInPlace(s2, mrb.StrNew("ZZZZ")) {
		t.Fatal("concat not taken")
	}
	if got := b2.String(); got != "hellodef" {
		t.Errorf("buffer after receiver resize = %q", got)
	}
	if got := s2.String(); got != "heZZZZ" {
		t.Errorf("receiver after resize = %q", got)
	}
	if mrb.ClassOf(b2) != mrb.erbFast.safeBufCls {
		t.Error("not a SafeBuffer")
	}
}
