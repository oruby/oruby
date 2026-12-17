package regexp

import (
	"testing"
	"time"
)

func TestCompileRubySharedZeroAllocsAndIsolation(t *testing.T) {
	r1, err := compileRubyShared(`\A\d+\z`, `\A\d+\z`, "UTF-8", 0)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := compileRubyShared(`\A\d+\z`, `\A\d+\z`, "UTF-8", 0)
	if err != nil {
		t.Fatal(err)
	}
	if r1 != r2 {
		t.Fatalf("expected shared pointer on cache hit, got %p != %p", r1, r2)
	}

	allocs := testing.AllocsPerRun(100, func() {
		r, err := compileRubyShared(`\A\d+\z`, `\A\d+\z`, "UTF-8", 0)
		if err != nil || r == nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs/op on cache hit, got %.1f", allocs)
	}

	// Different options / encodings must remain distinct.
	rIC, err := compileRubyShared(`\A\d+\z`, `\A\d+\z`, "UTF-8", IgnoreCase)
	if err != nil {
		t.Fatal(err)
	}
	if rIC == r1 {
		t.Fatal("expected distinct *Regexp for different options")
	}

	rASCII, err := compileRubyShared(`\A\d+\z`, `\A\d+\z`, "US-ASCII", 0)
	if err != nil {
		t.Fatal(err)
	}
	if rASCII == r1 {
		t.Fatal("expected distinct *Regexp for different encoding")
	}

	// Private timeout instances must not mutate shared cache entries.
	priv, err := compileRuby(`\A\d+\z`, 0)
	if err != nil {
		t.Fatal(err)
	}
	priv.timeout = 50 * time.Millisecond
	if r1.timeout != 0 {
		t.Fatalf("shared entry timeout mutated: %v", r1.timeout)
	}
}

func TestRegexpToSUnionBalancedParens(t *testing.T) {
	if hasBalancedParens("a)|(?-mix:b") {
		t.Fatal("expected unbalanced parens for union body")
	}
	if !hasBalancedParens("(a|b)[)](c)") {
		t.Fatal("expected balanced parens")
	}
	src, opts := regexToSOptions("(?-mix:a)|(?-mix:b)", 0)
	if src != "(?-mix:a)|(?-mix:b)" || opts != 0 {
		t.Fatalf("got (%q, %d), want original union", src, opts)
	}
}
