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
