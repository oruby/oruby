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
