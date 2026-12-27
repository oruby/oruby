package full

import (
	"reflect"
	"testing"
	"time"

	rx "github.com/oruby/oruby/gem/regexp"
)

type encodedEngine interface {
	FindAtEncodedDeadline(s, encoding string, pos int, deadline time.Time) ([]int, error)
}

// findHere is the search asked about pos, findFrom the one that goes on.
func findHere(t *testing.T, e rx.Engine, s, enc string, pos int) []int {
	t.Helper()
	m, err := e.(rx.HereEngine).FindHere(s, enc, pos, 0)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func findFrom(t *testing.T, e rx.Engine, s, enc string, pos int) []int {
	t.Helper()
	find := func() ([]int, error) { return e.FindAt(s, pos) }
	if c, ok := e.(encodedEngine); ok && enc != "" {
		find = func() ([]int, error) { return c.FindAtEncodedDeadline(s, enc, pos, time.Time{}) }
	}
	m, err := find()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// FindHere answers what a search from the position finds, if that begins there.
func TestFindHereIsTheSearchAtOnePosition(t *testing.T) {
	patterns := []string{
		`a`, `ab`, `b+`, `a*`, ``, `^a`, `^`, `$`, `a$`, `\Aa`, `\Ga`, `\G`, `a\z`, `b\Z`, `\b`, `\B`, `\ba`,
		`(?<=a)b`, `(?<!a)b`, `(?=b)`, `(?!b).`, `(a)(b)?`, `(?<n>a|b)\k<n>`, `(a|b)\1`, `(?i)AB`, `[ab]+c`,
		`.`, `(?m:.)+`, `.*c`, `.*?c`, `(?>a+)b`, `é`, `[é日]`, `\w+`, `\W`, `\d+`, `日本`, `(?:a|ab)(?:c|bcd)`,
		`(a*)*c`, `\p{Alpha}+`, `\s*b`, `x|y|a`, `(?:ab)+\n`,
	}
	subjects := []string{"", "a", "abcab", "xxab\nabc", "ab\n", "aébé日本 ab", "aaaaaac", "  b 12", "éa", "\xffab", "a\xe6b", "\xa4\xa2ab\xa4", "\x82\xa0ab"}
	n := 0
	for _, p := range patterns {
		re, err := compileNative(p, 0)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		for _, s := range subjects {
			for _, enc := range []string{"", "ASCII-8BIT", "EUC-JP", "Shift_JIS", "Windows-31J"} {
				for pos := 0; pos <= len(s); pos++ {
					want := findFrom(t, re, s, enc, pos)
					if len(want) == 0 || want[0] != pos {
						want = nil
					}
					got := findHere(t, re, s, enc, pos)
					n++
					if !reflect.DeepEqual(got, want) {
						t.Errorf("/%s/ in %q (%s) at %d: %v, want %v", p, s, enc, pos, got, want)
					}
				}
			}
		}
	}
	t.Log(n, "cases")
}

// A \K moves the match's start on from the position it was tried at.
func TestFindHereKeep(t *testing.T) {
	re, err := compileNative(`a\Kb`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if m := findHere(t, re, "xab", "", 1); !reflect.DeepEqual(m, []int{2, 3}) {
		t.Errorf("at 1: %v", m)
	}
	if m := findHere(t, re, "xab", "", 0); len(m) != 0 {
		t.Errorf("at 0: %v", m)
	}
}
