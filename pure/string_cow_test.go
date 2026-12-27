package pure

import "testing"

func TestStringCopyOnWriteFromFrozen(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
f = "hello".freeze
a = String.new(f)
b = +f
c = String.new("world").replace(f)

a << "!"
b.setbyte(0, 72)
c.concat("_ok")

[f, a, b, c]
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatal(err)
	}
	want := `["hello", "hello!", "Hello", "hello_ok"]`
	if got := mrb.inspectString(v); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestStringCopyOnWriteUnfrozenAndCapacity(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
orig = +"hello"
copy = String.new(orig)
orig << "_orig"
copy2 = String.new(copy)
copy2.setbyte(0, 72)

buf = String.new(capacity: 4096)
[orig, copy, copy2, buf.empty?, buf.encoding.name]
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatal(err)
	}
	want := `["hello_orig", "hello", "Hello", true, "ASCII-8BIT"]`
	if got := mrb.inspectString(v); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestStringCopyOnWriteLongDupAndDerive(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
orig = "pre:" + ("a" * 300) + ":mid:" + ("b" * 300) + "\n"
d = orig.dup
cl = orig.clone
sl = orig[4, 300]
ch = orig.chomp
pre, sep, post = orig.partition(":mid:")
dp = orig.delete_prefix("pre:")

orig.setbyte(4, 90)   # 'Z'
d.setbyte(5, 88)      # 'X'
sl.setbyte(0, 81)     # 'Q'
post.setbyte(0, 87)   # 'W'
dp.setbyte(0, 82)     # 'R'

[
  orig.getbyte(4), orig.getbyte(5),
  d.getbyte(4), d.getbyte(5),
  cl.getbyte(4), cl.getbyte(5),
  sl.getbyte(0),
  ch.getbyte(4),
  pre.getbyte(4),
  sep,
  post.getbyte(0),
  dp.getbyte(0),
]
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatal(err)
	}
	want := `[90, 97, 97, 88, 97, 97, 81, 97, 97, ":mid:", 87, 82]`
	if got := mrb.inspectString(v); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
