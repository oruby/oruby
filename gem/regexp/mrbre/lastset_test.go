package mrbre

import (
	"slices"
	"testing"
)

// The end-byte prefilter (lastSet) only skips searches the engine would
// fail: every result matches the engine's with the prefilter off.
func TestLastSetAgreesWithEngine(t *testing.T) {
	patterns := []string{
		`(x|ch|ss|sh)es$`, `s$`, `(ss)$`, `(n)ews$`, `([ti])a$`, `(octop|vir)(us|i)$`, `(quiz)zes$`,
		`(?i)(x|ch|ss|sh)es$`, `(?i)s$`, `(?i)k$`, `(?i)ss$`, `(?i)strasse$`, `(?i)(octop|vir)(us|i)$`,
		`(?:_|\b)html\z`, `html\Z`, `a\z|b$`, `a?$`, `(a|)$`, `(?<=a)$`, `x(?=y)?$`, `(?!ab)..$`,
		`é$`, `[é-ü]$`, `[[:space:]]$`, `\s$`, `\d\z`, `[^a]$`, `.$`, `(?i)é\z`, `a(?=b)\z`, `\Afoo\Z`,
		`(?<!%)x\z`, `(?!ab)[a-z]x$`, `ab|cd\z`, `\bword\z`, `(?:ab){1,3}\z`, `ab?c?\Z`,
		// ActiveSupport's English singular and plural rules
		`(?i)(database)s$`, `(?i)(quiz)zes$`, `(?i)(matr)ices$`, `(?i)(vert|ind)ices$`, `(?i)(alias|status)(es)?$`,
		`(?i)(octop|vir)(us|i)$`, `(?i)^(a)x[ie]s$`, `(?i)(cris|test)(is|es)$`, `(?i)(shoe)s$`, `(?i)(o)es$`,
		`(?i)(bus)(es)?$`, `(?i)^(m|l)ice$`, `(?i)(x|ch|ss|sh)es$`, `(?i)(m)ovies$`, `(?i)(s)eries$`,
		`(?i)([^aeiouy]|qu)ies$`, `(?i)([lr])ves$`, `(?i)(tive)s$`, `(?i)(hive)s$`, `(?i)([^f])ves$`,
		`(?i)(^analy)(sis|ses)$`, `(?i)((a)naly|(b)a|(d)iagno|(p)arenthe|(p)rogno|(s)ynop|(t)he)(sis|ses)$`,
		`(?i)([ti])a$`, `(?i)(n)ews$`, `(?i)(ss)$`, `(?i)s$`, `(?i)(quiz)$`, `(?i)^(oxen)$`, `(?i)^(ox)$`,
		`(?i)(matr|vert|ind)(?:ix|ex)$`, `(?i)(x|ch|ss|sh)$`, `(?i)([^aeiouy]|qu)y$`, `(?i)(hive)$`,
		`(?i)(?:([^f])fe|([lr])f)$`, `(?i)sis$`, `(?i)([ti])um$`, `(?i)(buffal|tomat)o$`, `(?i)(bu)s$`,
		`(?i)(ax|test)is$`, `(?i)(alias|status)$`, `(?i)(octop|vir)i$`, `(?i)(m)an$`, `(?i)(pe)rson$`,
		`(?i)(ch)ild$`, `(?i)(k)ine$`, `(?i)ks$`, `(?i)k\w$`, `é\w\z`, `\w[[:alpha:]]s$`,
	}
	subjects := []string{
		"", "a", "s", "S", "categories", "boxes", "BOXES", "churches", "news", "NEWS", "data", "octopi", "viri",
		"quizzes", "index_html", "html", "html\n", "xhtml\n\n", "foo\n", "foo\nbar", "a\nb", "ab\n", "ſ", "K",
		"ß", "STRAßE", "strasse", "café", "café\n", "über", " ", "x ", "\u00a0", "\u3000", "1", "x1\n", "\xe9",
		"\xc3", "ab", "abab", "ababab", "ac", "abc", "x", "xy", "%x", "a%x", "word", "a word", "sword",
		"projects", "users", "notifications", "PROJECTS", "news", "newſ", "nEWſ", "categorieſ", "ßs", "Ks",
		"KS", "kſ", "databases", "statuses", "status", "aliases", "analyses", "theses", "wives", "lives",
		"halves", "movies", "series", "people", "oxen", "matrices", "vertices", "buses", "shoes", "heroes",
		"quizzes", "crises", "testes", "axes", "octopus", "virus", "datum", "media", "kine", "children",
		"éxs", "éé", "aéx", "x\u212a", "\u212aine", "ſtatus", "ſhoes", "ſhoeſ",
	}
	for _, src := range patterns {
		p, err := Compile(src, 0)
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		off := *p
		off.hasLast, off.nLast = false, 0
		for _, s := range subjects {
			for pos := 0; pos <= len(s); pos++ {
				got, err1 := p.FindAt(s, pos)
				want, err2 := off.FindAt(s, pos)
				if !slices.Equal(got, want) || (err1 == nil) != (err2 == nil) {
					t.Errorf("%q on %q at %d: got %v, %v; engine %v, %v", src, s, pos, got, err1, want, err2)
				}
			}
		}
	}
	// the prefilter is on where it can be
	for _, src := range []string{`(x|ch|ss|sh)es$`, `(?i)(x|ch|ss|sh)es$`, `(?:_|\b)html\z`, `(?!ab)[a-z]x$`} {
		if p, _ := Compile(src, 0); !p.hasLast {
			t.Errorf("%q: no end-byte prefilter", src)
		}
	}
	for _, src := range []string{`a?$`, `(a|)$`, `(?<=a)$`, `.$`} {
		if p, _ := Compile(src, 0); p.hasLast {
			t.Errorf("%q: end-byte prefilter on a pattern it cannot describe", src)
		}
	}
}
