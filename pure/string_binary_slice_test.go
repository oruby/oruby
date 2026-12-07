package pure

import "testing"

func TestStringBinarySlice(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
raw = (0...64).map { |i| ((i * 37 + 129) % 256).chr }.join.b
pad = raw[0...32]
enc = raw[32..-1]
[
  raw.bytesize,
  pad.bytesize,
  enc.bytesize,
  pad.encoding.name,
  enc.encoding.name,
  (pad + enc) == raw,
  raw[63].bytesize,
  raw[63].getbyte(0) == raw.getbyte(63),
]
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatalf("eval failed: %v", err)
	}
	want := `[64, 32, 32, "ASCII-8BIT", "ASCII-8BIT", true, 1, true]`
	if got := mrb.inspectString(v); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
