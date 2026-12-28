package pure

import (
	"math/rand"
	"slices"
	"testing"
)

// Array#|, #& and #- of few plain elements give what the Hash gives.
func TestArySmallSetOpsMatchHash(t *testing.T) {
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
	set := func(vs []Value) *RHash {
		h := mrb.HashNew().hash()
		for _, v := range vs {
			h.set(mrb, v, trueValue)
		}
		return h
	}
	for range 5000 {
		x, y := make([]Value, rnd.Intn(9)), make([]Value, rnd.Intn(8))
		for _, vs := range [][]Value{x, y} {
			for i := range vs {
				vs[i] = elem()
			}
		}
		if !mrb.arySmallPlain(x, y) {
			t.Fatal("not taken")
		}
		var or, and, diff []Value
		inY, seenOr, seenAnd := set(y), set(nil), set(nil)
		for _, v := range append(append([]Value(nil), x...), y...) {
			if _, ok := seenOr.get(mrb, v); !ok {
				seenOr.set(mrb, v, trueValue)
				or = append(or, v)
			}
		}
		for _, v := range x {
			if _, ok := inY.get(mrb, v); !ok {
				diff = append(diff, v)
			} else if _, ok := seenAnd.get(mrb, v); !ok {
				seenAnd.set(mrb, v, trueValue)
				and = append(and, v)
			}
		}
		for op, c := range map[string][2][]Value{
			"|": {mrb.arySmallUnion(x, y).ary().slice(), or},
			"&": {mrb.arySmallAnd(x, y).ary().slice(), and},
			"-": {mrb.arySmallDiff(x, y).ary().slice(), diff},
		} {
			// the same objects, the first of their equals, in order
			if !slices.Equal(c[0], c[1]) {
				t.Fatalf("%s: %d elements, want %d, or others", op, len(c[0]), len(c[1]))
			}
		}
	}
	bin := mrb.StrNew("a")
	bin.str().flags |= strFlagBinary
	for name, v := range map[string]Value{
		"float": mrb.Value(1.5), "array": mrb.AryNew(), "other encoding": bin,
	} {
		if mrb.arySmallPlain([]Value{mrb.StrNew("a")}, []Value{v}) {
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
	sum.ary().slice()[0] = IntValue(9)
	if len(a.ary().slice()) != 2 || a.ary().slice()[0] != IntValue(1) {
		t.Fatal("the operand changed")
	}
}

// aryValue does not take a dead Array's buffer, which stays for aryBuf and
// the makers that fill one in; what is handed out is never shared.
func TestAryBuffersReusedOnce(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	mrb.BeginNursery()
	ai := mrb.GCArenaSave()
	for range 4 {
		mrb.AryNewFromValues(IntValue(1), IntValue(2), IntValue(3), IntValue(4), IntValue(5), IntValue(6))
	}
	mrb.AryNew()
	mrb.GCArenaRestore(ai)
	mrb.MinorGC()
	if got := len(mrb.freeAryBufs); got != 4 {
		t.Fatalf("%d dead Array buffers pooled, want 4", got)
	}
	own := mrb.aryValue([]Value{IntValue(9)})
	if len(mrb.freeAryBufs) != 4 {
		t.Fatal("aryValue took a buffer it does not use for inline array")
	}
	a := append(mrb.aryBuf(6), IntValue(1), IntValue(2), IntValue(3), IntValue(4), IntValue(5), IntValue(6))
	x := mrb.aryValue(a)
	y := mrb.AryNewFromValues(IntValue(7), IntValue(8), IntValue(9), IntValue(10), IntValue(11), IntValue(12))
	if len(mrb.freeAryBufs) != 2 {
		t.Fatalf("%d dead Array buffers left, want 2", len(mrb.freeAryBufs))
	}
	if own.ary().slice()[0] != IntValue(9) || x.ary().slice()[5] != IntValue(6) || y.ary().slice()[0] != IntValue(7) || len(y.ary().slice()) != 6 {
		t.Fatal("Arrays share a buffer")
	}
	if b := mrb.aryBuf(100); cap(b) < 100 || len(b) != 0 {
		t.Fatal("aryBuf too small")
	}
}
