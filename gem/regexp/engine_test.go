package regexp

import (
	"slices"
	"testing"
	"time"
)

func TestBooleanMatchWithDeadline(t *testing.T) {
	pattern, err := compileRuby(`(x+)(y+)`, 0)
	if err != nil {
		t.Fatal(err)
	}
	pattern.timeout = time.Second
	for _, test := range []struct {
		pos  int
		want bool
	}{{2, true}, {4, false}} {
		got, err := pattern.matches("éxxyy!", test.pos, "UTF-8")
		if err != nil || got != test.want {
			t.Fatalf("match at byte %d = %t, %v, want %t", test.pos, got, err, test.want)
		}
	}
	indices, err := pattern.findErr("éxxyy!", 2, "UTF-8")
	if want := []int{2, 6, 2, 4, 4, 6}; err != nil || !slices.Equal(indices, want) {
		t.Fatalf("capture indices = %v, %v, want %v", indices, err, want)
	}
	engine, ok := pattern.engine.(*re2Engine)
	if !ok {
		t.Fatal("expected the RE2 engine")
	}
	if got, err := engine.matchesAtDeadline("xy", time.Now().Add(-time.Second)); got || err != ErrMatchTimeout {
		t.Fatalf("match with expired deadline = %t, %v, want false and ErrMatchTimeout", got, err)
	}
}
