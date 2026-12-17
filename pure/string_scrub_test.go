package pure

import "testing"

func TestStringScrub(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	eval := func(src string) (Value, error) {
		return mrb.LoadIrepBytes(compile(t, src, false))
	}

	// Valid UTF-8 returns a copy (scrub) or self (scrub!).
	v, err := eval(`"hello".scrub`)
	if err != nil || v.String() != "hello" {
		t.Fatalf("valid scrub: %v, %v", v, err)
	}

	// Default replacement U+FFFD.
	v, err = eval(`"a\xFFb".scrub`)
	if err != nil || v.String() != "a\uFFFDb" {
		t.Fatalf("default scrub: %q, %v", v.String(), err)
	}

	// Custom replacement string.
	v, err = eval(`"a\xFFb".scrub("?")`)
	if err != nil || v.String() != "a?b" {
		t.Fatalf("custom repl scrub: %q, %v", v.String(), err)
	}

	// Block replacement.
	v, err = eval(`"a\xFFb".scrub { |c| "<#{c.getbyte(0)}>" }`)
	if err != nil || v.String() != "a<255>b" {
		t.Fatalf("block scrub: %q, %v", v.String(), err)
	}

	// Binary string is always valid and untouched.
	v, err = eval(`s = "a\xFFb".b; [s.valid_encoding?, s.scrub("?") == s]`)
	if err != nil {
		t.Fatalf("binary scrub err: %v", err)
	}
	bary := RArraySlice(v)
	if !bary[0].Bool() || !bary[1].Bool() {
		t.Fatalf("binary valid_encoding?/scrub failed: %v, %v", bary[0], bary[1])
	}

	// scrub! mutates in place.
	v, err = eval(`s = "a\xFFb".dup; r = s.scrub!("_"); [s == "a_b", r.equal?(s)]`)
	if err != nil {
		t.Fatalf("scrub! err: %v", err)
	}
	ary := RArraySlice(v)
	if !ary[0].Bool() || !ary[1].Bool() {
		t.Fatalf("scrub! failed: %v, %v", ary[0], ary[1])
	}

	// scrub! on frozen string raises FrozenError.
	if _, err := eval(`"a\xFFb".freeze.scrub!`); err == nil {
		t.Fatalf("expected FrozenError on frozen scrub!")
	}

	// Encoding#dummy?
	v, err = eval(`[Encoding::UTF_8.dummy?, Encoding::ISO_2022_JP.dummy?]`)
	if err != nil {
		t.Fatalf("Encoding#dummy? err: %v", err)
	}
	dary := RArraySlice(v)
	if dary[0].Bool() || !dary[1].Bool() {
		t.Fatalf("Encoding#dummy? failed: %v, %v", dary[0], dary[1])
	}
}
