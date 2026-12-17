package mrbre

import (
	"bufio"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestUnicodeGraphemeBreakCorpus(t *testing.T) {
	filename := os.Getenv("ORUBY_GRAPHEME_TEST")
	if filename == "" {
		t.Skip("set ORUBY_GRAPHEME_TEST to Unicode 17's GraphemeBreakTest.txt")
	}
	data, err := os.Open(filename)
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	p, err := CompileRuby(`\X`, 0, CharacterUTF8)
	if err != nil {
		t.Fatal(err)
	}
	suite := bufio.NewScanner(data)
	for line := 1; suite.Scan(); line++ {
		content, _, _ := strings.Cut(suite.Text(), "#")
		var input strings.Builder
		var want, got []int
		for _, token := range strings.Fields(content) {
			switch token {
			case "÷":
				want = append(want, input.Len())
			case "×":
			default:
				cp, err := strconv.ParseUint(token, 16, 32)
				if err != nil {
					t.Fatalf("line %d: %v", line, err)
				}
				input.WriteRune(rune(cp))
			}
		}
		if len(want) == 0 {
			continue
		}
		s := input.String()
		got = append(got, 0)
		for pos := 0; pos < len(s); {
			offsets, err := p.FindAt(s, pos)
			if err != nil || len(offsets) != 2 || offsets[0] != pos || offsets[1] <= pos {
				t.Fatalf("line %d (%q) at %d: %v, %v", line, s, pos, offsets, err)
			}
			got = append(got, offsets[1])
			pos = offsets[1]
		}
		if !slices.Equal(got, want) {
			t.Errorf("line %d (%q): boundaries %v, want %v", line, s, got, want)
		}
	}
	if err := suite.Err(); err != nil {
		t.Fatal(err)
	}
}
