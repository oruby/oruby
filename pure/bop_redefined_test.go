package pure

import "testing"

// Defining a core method a fast path does not inline (Hash#<, String#[]=,
// as libraries do in Ruby) keeps the Integer fast paths; redefining an
// inlined operator turns them off and takes effect.
func TestBopRedefinedOnlyCoveredOps(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	load := func(src string) {
		t.Helper()
		if _, err := mrb.LoadIrepBytes(compile(t, src, false)); err != nil {
			t.Fatal(err)
		}
	}
	load(`
class Hash; def <(o) = false; end
class String; def []=(*a); nil; end; end
class Array; def <(o) = false; end
`)
	if mrb.bopRedefined {
		t.Fatal("defining Hash#<, String#[]= or Array#< turned the Integer fast paths off")
	}
	load(`class Integer; def +(o) = 42; end`)
	if !mrb.bopRedefined {
		t.Fatal("redefining Integer#+ kept the fast paths")
	}
	v, err := mrb.LoadIrepBytes(compile(t, `a = 1; a + 1`, false))
	if err != nil || !v.IsInt() || v.Int() != 42 {
		t.Fatalf("1 + 1 after redefinition = %v, %v; want 42", v, err)
	}
}
