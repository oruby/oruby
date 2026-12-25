package pure

import (
	"math/rand"
	"testing"
)

// Array#| of few plain elements gives what the Hash gives.
func TestArySmallUnionMatchesHash(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	rnd := rand.New(rand.NewSource(1))
	elem := func() Value {
		switch rnd.Intn(6) {
		case 0:
			return nilValue
		case 1:
			return trueValue
		case 2:
			return IntValue(int64(rnd.Intn(4)))
		case 3:
			return SymbolValue(mrb.Intern(string(rune('a' + rnd.Intn(3)))))
		default:
			return mrb.StrNew(string(rune('a' + rnd.Intn(3))))
		}
	}
	for range 5000 {
		x, y := make([]Value, rnd.Intn(9)), make([]Value, rnd.Intn(8))
		seen := mrb.HashNew().hash()
		var want []Value
		for _, vs := range [][]Value{x, y} {
			for i := range vs {
				vs[i] = elem()
				if _, ok := seen.get(mrb, vs[i]); !ok {
					seen.set(mrb, vs[i], trueValue)
					want = append(want, vs[i])
				}
			}
		}
		got, ok := mrb.arySmallUnion(x, y)
		if !ok {
			t.Fatal("not taken")
		}
		g := got.ary().a
		if len(g) != len(want) {
			t.Fatalf("%d elements, want %d", len(g), len(want))
		}
		for i := range g {
			if g[i] != want[i] { // the same object, the first of its equals
				t.Fatalf("element %d differs", i)
			}
		}
	}
	bin := mrb.StrNew("a")
	bin.str().flags |= strFlagBinary
	for name, v := range map[string]Value{
		"float": mrb.Value(1.5), "array": mrb.AryNew(), "other encoding": bin,
	} {
		if _, ok := mrb.arySmallUnion([]Value{mrb.StrNew("a")}, []Value{v}); ok {
			t.Errorf("%s: taken, but it needs the Hash", name)
		}
	}
}

// Array#+ makes a new Array also when an operand is empty.
func TestAryPlusCopies(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	a := mrb.AryNewFromValues(IntValue(1), IntValue(2))
	sum := mrb.Call(a, "+", mrb.AryNew())
	mrb.AryPush(sum, IntValue(3))
	sum.ary().a[0] = IntValue(9)
	if len(a.ary().a) != 2 || a.ary().a[0] != IntValue(1) {
		t.Fatal("the operand changed")
	}
}
