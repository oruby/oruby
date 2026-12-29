package mrbre

import (
	"strings"
	"testing"
	"time"
)

// TestWholeClass compares \A[class]*\z and \A[class]+\z, answered by
// matchWhole, with the engine's answer to the same pattern.
func TestWholeClass(t *testing.T) {
	texts := []string{"", " ", "  \t\n", " a", "a ", "abc", "123", "12a", "\u00a0 ", "é", "ée", "\xff", "a\xff", "\n", "12\n", "\u3000"}
	for _, src := range []string{`\A[[:space:]]*\z`, `\A\d+\z`, `\A\s+\z`, `\A[a-z]*\z`, `\A[^a-z]+\z`, `\A[^\d]*\z`, `\A[é-ü]+\z`, `\A\w*\z`} {
		for _, opt := range []int{0, flagIgnoreCase} {
			for _, enc := range []CharacterEncoding{CharacterUTF8, CharacterEUCJP} {
				p, err := CompileRuby(src, opt, enc)
				if err != nil {
					t.Fatal(src, err)
				}
				if p.whole == nil && !strings.Contains(src, "[^") {
					t.Errorf("%s: not recognized", src)
				}
				slow := *p
				slow.whole = nil
				for _, s := range texts {
					a, _ := p.FindAtDeadline(s, 0, time.Time{})
					b, _ := slow.FindAtDeadline(s, 0, time.Time{})
					if len(a) != len(b) || len(a) == 2 && (a[0] != b[0] || a[1] != b[1]) {
						t.Errorf("%s on %q: %v, engine %v", src, s, a, b)
					}
				}
			}
		}
	}
	for _, src := range []string{`\A(\d)+\z`, `\A\d+`, `\d+\z`, `\A\d+\Z`, `\A\d+?\z`, `\A\d{2,}\z`, `\A\d+a\z`, `\A\d*+\z`} {
		if p, err := CompileRuby(src, 0, CharacterUTF8); err == nil && p.whole != nil && src != `\A\d+?\z` {
			t.Errorf("%s: taken for a class alone", src)
		}
	}
}
