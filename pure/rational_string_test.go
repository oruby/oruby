package pure

import "testing"

func TestKernelRationalString(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
[
  Rational("0.123456").to_s,
  Rational("3/4").to_s,
  Rational(" 1_000.5 ").to_s,
  Rational("3", "4").to_s,
  (begin
    Rational("abc")
    "no_err"
  rescue ArgumentError => e
    "ArgumentError"
  end)
]
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatal(err)
	}
	want := `["1929/15625", "3/4", "2001/2", "3/4", "ArgumentError"]`
	if got := mrb.inspectString(v); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
