//go:build cgo && !oruby_pure

package full

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	rx "github.com/oruby/oruby/gem/regexp"

	"github.com/oruby/oruby/gem/regexp/mrbre"
)

type mrbreCase struct {
	source  string
	options int
}

func (c *mrbreCase) UnmarshalJSON(data []byte) error {
	var pair [2]json.RawMessage
	if err := json.Unmarshal(data, &pair); err != nil {
		return err
	}
	var source []byte
	if err := json.Unmarshal(pair[0], &source); err != nil {
		return err
	}
	c.source = string(source)
	return json.Unmarshal(pair[1], &c.options)
}

type mrbreCorpus struct {
	Patterns    []mrbreCase
	Classifiers []mrbreCase
	Subjects    []string
	Characters  []string
}

func readMrbreCorpus(t *testing.T) mrbreCorpus {
	t.Helper()
	corpus := mrbreCorpus{
		Patterns: []mrbreCase{
			{"", 0}, {"[a-z&&[^aeiou]]+", 2}, {"NEEDLE", 1},
			{`(a|\2b|())*`, 0}, {`(?<x>a\g<x>?b)`, 0}, {`\g<0>`, 0},
			{`(?<=a|bb)c`, 0}, {`(?~ab)\Kz`, 0}, {`\G(.)`, 0},
			{`\p{Greek}+`, 1}, {`\p{invalid}`, 0}, {`\X`, 0}, {`(?u:a)`, 0},
			{`(?<x>a)\k<x+1>`, 0}, {`\xC4\x80`, 0}, {`\x80`, 32},
		},
		Subjects: []string{"", "aaabbb", "bbcz", "aaa", "x\nab", "abcabcz", "Āā", "µ", "\x80"},
	}
	path := os.Getenv("ORUBY_MRBRE_CORPUS")
	if path == "" {
		return corpus
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var input mrbreCorpus
	if err := json.Unmarshal(data, &input); err != nil {
		t.Fatal(err)
	}
	for _, list := range [][]string{input.Subjects, input.Characters} {
		for i, encoded := range list {
			decoded, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				t.Fatal(err)
			}
			list[i] = string(decoded)
		}
	}
	input.Patterns = append(corpus.Patterns, input.Patterns...)
	input.Subjects = append(corpus.Subjects, input.Subjects...)
	return input
}

func cDiagnostic(err error) string {
	s := err.Error()
	if i := strings.IndexByte(s, 0); i >= 0 {
		s = s[:i]
	}
	if len(s) > 511 {
		s = s[:511]
	}
	return s
}

func compareMrbreCompile(t *testing.T, tc mrbreCase) (*mrbre.Pattern, *nativeEngine) {
	t.Helper()
	goRE, goErr := mrbre.Compile(tc.source, tc.options)
	cRE, cErr := compileNative(tc.source, tc.options)
	switch {
	case (goErr == nil) != (cErr == nil):
		t.Errorf("compile %q (%d): Go %v, C %v", tc.source, tc.options, goErr, cErr)
	case goErr != nil:
		if cDiagnostic(goErr) != cErr.Error() {
			t.Errorf("diagnostic %q (%d): Go %q, C %q", tc.source, tc.options, goErr, cErr)
		}
	default:
		if !reflect.DeepEqual(goRE.SubexpNames(), cRE.SubexpNames()) {
			t.Errorf("names %q (%d): Go %q, C %q", tc.source, tc.options,
				goRE.SubexpNames(), cRE.SubexpNames())
		}
	}
	return goRE, cRE
}

func TestMrbreCompileCorpus(t *testing.T) {
	corpus := readMrbreCorpus(t)
	t.Logf("%d patterns, %d classifiers", len(corpus.Patterns), len(corpus.Classifiers))
	for _, tc := range append(corpus.Patterns, corpus.Classifiers...) {
		compareMrbreCompile(t, tc)
	}
}

func compareMrbreMatch(t *testing.T, goRE *mrbre.Pattern, cRE *nativeEngine, tc mrbreCase, s string, pos int, deadline time.Time) {
	t.Helper()
	a, aErr := goRE.FindAtDeadline(s, pos, deadline)
	b, bErr := cRE.FindAtDeadline(s, pos, deadline)
	if !slices.Equal(a, b) || fmt.Sprint(aErr) != fmt.Sprint(bErr) {
		t.Errorf("match %q (%d) on %q at %d: Go %v (%v), C %v (%v)", tc.source, tc.options, s, pos, a, aErr, b, bErr)
	}
}

func TestMrbreMatchCorpus(t *testing.T) {
	corpus := readMrbreCorpus(t)
	for _, test := range []struct {
		cases    []mrbreCase
		subjects []string
	}{
		{corpus.Patterns, corpus.Subjects},
		{corpus.Classifiers, corpus.Characters},
	} {
		n := 0
		for _, tc := range test.cases {
			goRE, cRE := compareMrbreCompile(t, tc)
			if goRE == nil || cRE == nil {
				continue
			}
			for _, s := range test.subjects {
				compareMrbreMatch(t, goRE, cRE, tc, s, 0, time.Time{})
				n++
				if len(s) > 1 && len(test.cases) == len(corpus.Patterns) {
					compareMrbreMatch(t, goRE, cRE, tc, s, 1, time.Time{})
					n++
				}
			}
		}
		t.Logf("%d searches", n)
	}
}

func FuzzMrbreNative(f *testing.F) {
	for _, seed := range []struct{ pattern, subject string }{
		{`(a|\2b|())*`, "aaabbb"},
		{`(?<x>a\g<x>?b)`, "aaabbb"},
		{`((a)?){2}\1`, "aaa"},
		{`(?<x>a(?~b))\k<x>`, "aabaa"},
		{`(?<=a|bb)c`, "abbc"},
		{`\G.\K.`, "Āabc"},
		{`[[:^upper:]&&[^z]]`, "ZzĀā\xff"},
		{`\p{Greek}+`, "Áα"},
		{`(a*)*b\1`, "aaaaaaaaaaaaa"},
	} {
		f.Add(seed.pattern, seed.subject, uint8(0), uint8(0))
	}
	f.Fuzz(func(t *testing.T, pattern, subject string, options, offset uint8) {
		if len(pattern) > 256 || len(subject) > 1024 {
			t.Skip()
		}
		tc := mrbreCase{pattern, int(options & (1 | 2 | 4 | 32))}
		goRE, cRE := compareMrbreCompile(t, tc)
		if goRE == nil || cRE == nil {
			return
		}
		pos := int(offset) % (len(subject) + 1)
		// Each engine gets the same timeout budget. Ignore elapsed-time
		// races near the wall clock bound, but compare engine step limits.
		budget := 250 * time.Millisecond
		a, aErr := goRE.FindAtDeadline(subject, pos, time.Now().Add(budget))
		b, bErr := cRE.FindAtDeadline(subject, pos, time.Now().Add(budget))
		if aErr == mrbre.ErrMatchTimeout || bErr == rx.ErrMatchTimeout {
			t.Skip()
		}
		if !slices.Equal(a, b) || fmt.Sprint(aErr) != fmt.Sprint(bErr) {
			t.Fatalf("match %q (%d) on %q at %d: Go %v (%v), C %v (%v)", pattern, tc.options, subject, pos, a, aErr, b, bErr)
		}
	})
}

func BenchmarkMrbreNativeSearch(b *testing.B) {
	benchCases := []struct {
		name, pattern, subject string
		flags                  int
	}{
		{"digits", `\A\d+\z`, "12345", 0},
		{"capture", `(a+)(b+)`, "aaabbb", 0},
	}
	for _, tc := range benchCases {
		goRE, err := mrbre.Compile(tc.pattern, tc.flags)
		if err != nil {
			b.Fatal(err)
		}
		cRE, err := compileNative(tc.pattern, tc.flags)
		if err != nil {
			b.Fatal(err)
		}
		for _, engine := range []struct {
			name string
			re   rx.Engine
		}{
			{"go", goRE},
			{"c", cRE},
		} {
			b.Run(tc.name+"/"+engine.name, func(b *testing.B) {
				b.ReportAllocs()
				b.RunParallel(func(worker *testing.PB) {
					for worker.Next() {
						result, err := engine.re.FindAt(tc.subject, 0)
						if err != nil || len(result) < 2 {
							b.Error(result, err)
							return
						}
					}
				})
			})
		}
	}
}

func TestMrbreNativeLimits(t *testing.T) {
	tc := mrbreCase{`(a)*?b`, 0}
	goRE, cRE := compareMrbreCompile(t, tc)
	if goRE == nil || cRE == nil {
		t.FailNow()
	}
	subject := strings.Repeat("a", 900) + "b"
	compareMrbreMatch(t, goRE, cRE, tc, subject, 0, time.Time{})
	if _, err := goRE.FindAt(subject, 0); err == nil {
		t.Error("expected the backtracking stack limit")
	}
	// (an expired deadline: the Go engine reads it only as a long match
	// steps, see mrbre TestDeadlineAndOrigin; C checks before the search)
}

// TestMrbreNestedRepeat: after a lookahead (the backtracker), {n,m}'s
// optional copies nest in both engines, so a failing match is linear
// instead of hitting the step limit (Rails routing a /:shortcode
// constraint, `(?!...)[A-Za-z0-9\-]{1,54}`). Results are MRI 4.1's.
func TestMrbreNestedRepeat(t *testing.T) {
	for _, c := range []struct {
		pattern, subject string
		want             []int
	}{
		{`(?!a)[a-z0-9]{1,54}\Z`, "org214/", nil},
		{`\A(?:(?!(?i)(privacy|api)\z)[A-Za-z][A-Za-z0-9\-]{1,54}[A-Za-z0-9])\Z`, "org214/", nil},
		{`\A(?:(?!(?i)(privacy|api)\z)[A-Za-z][A-Za-z0-9\-]{1,54}[A-Za-z0-9])\Z`, "org214", []int{0, 6, -1, -1}},
		{`(?=x)(x{1,3})(x{1,3}?)y`, "xxxxy", []int{0, 5, 0, 3, 3, 4}},
	} {
		tc := mrbreCase{c.pattern, 0}
		goRE, cRE := compareMrbreCompile(t, tc)
		if goRE == nil || cRE == nil {
			t.Fatalf("%s: did not compile", c.pattern)
		}
		compareMrbreMatch(t, goRE, cRE, tc, c.subject, 0, time.Time{})
		got, err := cRE.FindAt(c.subject, 0)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s on %q: got %v, %v, want %v", c.pattern, c.subject, got, err, c.want)
		}
	}
}
