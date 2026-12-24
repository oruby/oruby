package mrbre

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMatch(t *testing.T) {
	for _, tc := range []struct {
		pattern, subject string
		options, start   int
		want             []int
	}{
		{`(a|\2b|())*`, "aaabbb", 0, 0, []int{0, 6, 6, 6, 6, 6}},
		{`(?<x>a\g<x>?b)`, "xaaabbb", 0, 0, []int{1, 7, 1, 7}},
		{`(?~ab)\Kz`, "aaabz", 0, 0, []int{4, 5}},
		{`(?<=a|Āb)c`, "xĀbc", 0, 0, []int{4, 5}},
		{`(k)\1`, "kK", 1, 0, []int{0, 4, 0, 1}},
		{`\x80`, "Ā\x80", 32, 2, []int{2, 3}},
		{`\p{Greek}+`, "cαβ", 0, 0, []int{1, 5}},
		{`\G(\w+)`, "ab cd", 0, 2, nil},
		// {n,m} after a lookahead (the backtracker): a failing match is linear,
		// not a walk through every subset of the optional copies (MRI 4.1)
		{`(?!a)[a-z0-9]{1,54}\Z`, "org214/", 0, 0, nil},
		{`\A(?:(?!(?i)(privacy|api)\z)[A-Za-z][A-Za-z0-9\-]{1,54}[A-Za-z0-9])\Z`, "org214/", 0, 0, nil},
		{`\A(?:(?!(?i)(privacy|api)\z)[A-Za-z][A-Za-z0-9\-]{1,54}[A-Za-z0-9])\Z`, "org214", 0, 0, []int{0, 6, -1, -1}},
		{`(?=x)(x{1,3})(x{1,3}?)y`, "xxxxy", 0, 0, []int{0, 5, 0, 3, 3, 4}},
		{`(?!b)(ab){0,3}c`, "zabababc", 0, 0, []int{1, 8, 5, 7}},
		{`(?=a)a{2,4}?b`, "aaaab", 0, 0, []int{0, 5}},
	} {
		t.Run(tc.pattern, func(t *testing.T) {
			p, err := Compile(tc.pattern, tc.options)
			if err != nil {
				t.Fatal(err)
			}
			got, err := p.FindAt(tc.subject, tc.start)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, %v, want %v", got, err, tc.want)
			}
		})
	}
}

func TestDeadlineAndOrigin(t *testing.T) {
	p, err := Compile(`.(\G.)`, 0)
	if err != nil {
		t.Fatal(err)
	}
	// the deadline is polled as the match steps: a match that runs long
	// stops at it; one that ends first reads no clock
	slow, err := Compile(`(a+)+b`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := slow.FindAtDeadline(strings.Repeat("a", 5000)+"cb", 0, time.Now().Add(-time.Second)); !errors.Is(err, ErrMatchTimeout) {
		t.Fatalf("expired deadline returned %v", err)
	}
	// a budget starts its clock at the first poll: a long match still stops
	// at a later one, a short one never reads the clock and matches
	if _, err := slow.FindAtOriginTimeout(strings.Repeat("a", 5000)+"cb", 0, 0, time.Nanosecond); !errors.Is(err, ErrMatchTimeout) {
		t.Fatalf("timeout budget returned %v", err)
	}
	if ok, err := slow.MatchAtTimeout("aab", 0, time.Nanosecond); !ok || err != nil {
		t.Fatalf("short match under a budget returned %v, %v", ok, err)
	}
	got, err := p.FindAtOrigin("abc", 0, 1, time.Time{})
	if err != nil || !slices.Equal(got, []int{0, 2, 1, 2}) {
		t.Fatalf("fixed search origin returned %v, %v", got, err)
	}
}

func TestConcurrentMatch(t *testing.T) {
	for _, source := range []string{`(a+)(b+)`, `(a|\2b|())*`} {
		p, err := Compile(source, 0)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for worker := 0; worker < 8; worker++ {
			wg.Go(func() {
				for range 100 {
					got, err := p.FindAt("aaabbb", 0)
					if err != nil || len(got) < 2 || got[0] != 0 || got[1] != 6 {
						t.Errorf("%s: got %v, %v", source, got, err)
						return
					}
				}
			})
		}
		wg.Wait()
	}
}

func BenchmarkSearch(b *testing.B) {
	long := strings.Repeat("lorem ipsum dolor sit amet ", 200) + "needle"
	for _, tc := range []struct {
		name, pattern, subject string
		flags                  int
	}{
		{"digits", `\A\d+\z`, "12345", 0},
		{"folded", "NEEDLE", long, 1},
		{"alternation", `(?:foo|bar|baz|needle)\z`, long, 0},
		{"backreference", `(a|\2b|())*`, "aaabbb", 0},
	} {
		p, err := Compile(tc.pattern, tc.flags)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				ok, err := p.MatchAtDeadline(tc.subject, 0, time.Time{})
				if !ok || err != nil {
					b.Fatal(ok, err)
				}
			}
		})
	}
}

func TestReverseSearch(t *testing.T) {
	for _, tc := range []struct {
		source, subject string
		at              int
		want            []int
	}{
		{"aa", "aaa", 3, []int{1, 3}},
		{`(a)\Ka`, "aaa", 1, []int{2, 3, 1, 2}},
		{`(Ā)`, "ĀxĀ", 4, []int{3, 5, 3, 5}},
		{"needle", "needle" + strings.Repeat("x", 300), 306, []int{0, 6}},
		{"z", "aa", 2, nil},
	} {
		p, err := Compile(tc.source, 0)
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.FindLastAtDeadline(tc.subject, tc.at, time.Time{})
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, %v, want %v", tc.source, got, err, tc.want)
		}
	}
}
