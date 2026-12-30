package ucd

import "testing"

func TestCharLen(t *testing.T) {
	for s, want := range map[string]int{
		"a": 1, "é": 2, "日x": 3, "😀": 4, "\x80": 1, "\xe3": 1, "\xe3\x81": 2, "\xe3\x81x": 1,
		"\xf0\x9f": 2, "\xf0\x9f\x98": 3, "\xf0\x9f\x98x": 1, "\xe0\x80": 1, "\xed\xa0": 1,
		"\xf4\x90": 1, "\xf4\x8f\xbf": 3, "\xf5\x80": 1, "\xe3\xe3": 1,
	} {
		if got := CharLen([]byte(s), 0); got != want {
			t.Errorf("CharLen(%q) = %d, want %d", s, got, want)
		}
	}
}
