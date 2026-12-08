//go:build oruby_pure

package full

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"testing"

	rx "github.com/oruby/oruby/gem/regexp"
	"github.com/oruby/oruby/pure"
)

type modeCase struct {
	Source   string
	Subject  string
	Encoding string
}

var modeCases = []modeCase{
	{`(?a)\w+`, "aあ", "UTF-8"},
	{`(?d)\w+`, "aあ", "UTF-8"},
	{`(?u)\w+`, "aあ", "UTF-8"},
	{`(?u)\d+\s\w`, "１　あ", "UTF-8"},
	{`(?u)[\D&&\w]+`, "１あ！", "UTF-8"},
	{`(?u)\D\S\W`, "abc!", "UTF-8"},
	{`(?a:[[:alpha:]])(?d:[[:alpha:]])(?u:\w)`, "aあい", "UTF-8"},
	{`(?a)(?i:[[:alpha:]])`, "K", "UTF-8"},
	{`(?a)(?i:[[:alpha:]k])`, "K", "UTF-8"},
	{`(?a)\p{Alpha}`, "あ", "UTF-8"},
	{`(?a:\Bあ\B)(?u:\bA\b)`, "あA", "UTF-8"},
	{`(?u:\b(\w))\1`, "ああ", "UTF-8"},
	{`(?a:(?<=\B)あ)`, "あ", "UTF-8"},
	{`(?a:(\B)*?)あ`, "あ", "UTF-8"},
	{"(?ux:# comment\n \\w)z", "あz", "UTF-8"},
	{`(?a)(?u:\w)(?d:\w)\w`, "あab", "UTF-8"},
	{`(?ua)\w`, "あ", "UTF-8"},
	{`(?au)\w`, "あ", "UTF-8"},
	{`(?a)[[:alpha:]]+`, "a\x82\xa0", "Windows-31J"},
	{`(?d)[[:alpha:]]+`, "a\x82\xa0", "Windows-31J"},
	{`(?u)[[:alpha:]]+`, "a\x82\xa0", "Windows-31J"},
	{`(?u)\b(\w+)\b`, "\x82\xa0\xb1!", "Windows-31J"},
	{`(?a)\b.`, "\x82\xa0", "Windows-31J"},
	{`(?d)\b.`, "\x82\xa0", "Windows-31J"},
	{`(?u)[\w&&[^[:alpha:]]]+`, "a\x82\xa0", "Windows-31J"},
	{`(?u)\b(\w)\1`, "\x82\xa0\x82\xa0", "Shift_JIS"},
	{`(?u)[[:alpha:]]+`, "a\xa4\xa2", "EUC-JP"},
	{`(?u)\w+`, "\xa4\xa2\x8e\xb1", "EUC-JP"},
	{`(?u)\w`, "\x8e\xe0", "EUC-JP"},
	{`(?a:\B.)\b(?u:\w)`, "\xa4\xa2", "EUC-JP"},
	{`(?u)\w+`, "\xb5a", "ASCII-8BIT"},
	{`(?u)[[:alpha:]]+`, "\xb5a", "ASCII-8BIT"},
	{`(?u)\b.`, "\xb5a", "ASCII-8BIT"},
	{`(?u)\W+`, "\xb5a", "ASCII-8BIT"},
}

func TestCharacterModesMRI(t *testing.T) {
	ruby := os.Getenv("ORUBY_MRI")
	if ruby == "" {
		t.Skip("set ORUBY_MRI to a reference Ruby executable")
	}
	for _, tc := range modeCases {
		want, err := mriModeMatch(ruby, tc)
		if err != nil {
			t.Fatal(err)
		}
		re := rx.MustCompileRuby(tc.Source, 0)
		got, err := re.FindAtBytes(tc.Subject, 0, tc.Encoding)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s /%s/ on %q: got %v (%v), MRI %v", tc.Encoding, tc.Source, tc.Subject, got, err, want)
		}
	}
}

func mriModeMatch(ruby string, tc modeCase) ([]int, error) {
	const script = `
s = [ARGV[1]].pack("H*").force_encoding(ARGV[2])
m = Regexp.new(ARGV[0]).match(s)
puts (m && (0...m.size).flat_map { |i| m.byteoffset(i).map { |o| o || -1 } }).to_json
`
	out, err := exec.Command(ruby, "-rjson", "-e", script, "--", tc.Source, fmt.Sprintf("%x", tc.Subject), tc.Encoding).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("MRI %s /%s/: %w: %s", tc.Encoding, tc.Source, err, out)
	}
	var offsets []int
	err = json.Unmarshal(out, &offsets)
	return offsets, err
}

func TestJapaneseCharacterModes(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	reClass, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("Regexp"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		encoding, subject string
		word, alpha       []int64
	}{
		{"UTF-8", "_あa", []int64{0, 5}, []int64{1, 5}},
		{"Windows-31J", "_\x82\xa0a", []int64{0, 4}, []int64{3, 4}},
		{"Shift_JIS", "_\x82\xa0a", []int64{0, 4}, []int64{3, 4}},
		{"EUC-JP", "_\xa4\xa2a", []int64{0, 4}, []int64{3, 4}},
		{"ASCII-8BIT", "_\xffa", []int64{0, 1}, []int64{2, 3}},
	} {
		s, err := mrb.Funcall(mrb.StrNew(tc.subject), "force_encoding", mrb.StrNew(tc.encoding))
		if err != nil {
			t.Fatal(err)
		}
		for _, probe := range []struct {
			source string
			want   []int64
		}{
			{`(?u)\w+`, tc.word},
			{`(?u)[[:alpha:]]+`, tc.alpha},
		} {
			r, err := mrb.Funcall(reClass, "new", mrb.StrNew(probe.source))
			if err != nil {
				t.Fatalf("%s /%s/: %v", tc.encoding, probe.source, err)
			}
			md, err := mrb.Funcall(r, "match", s)
			if err != nil || md.IsNil() {
				t.Fatalf("%s /%s/: match = %v, %v", tc.encoding, probe.source, md, err)
			}
			offset, err := mrb.Funcall(md, "byteoffset", pure.IntValue(0))
			if err != nil {
				t.Fatal(err)
			}
			got := []int64{mrb.AryEntry(offset, 0).Int(), mrb.AryEntry(offset, 1).Int()}
			if !slices.Equal(got, probe.want) {
				t.Errorf("%s /%s/: byte offsets %v, want %v", tc.encoding, probe.source, got, probe.want)
			}
			yes, err := mrb.Funcall(r, "match?", s)
			if err != nil || !yes.Bool() {
				t.Errorf("%s /%s/: match? = %v, %v", tc.encoding, probe.source, yes, err)
			}
		}
	}
}

func TestJapaneseEncodingRoundTripAndFixedUTF8(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	original := mrb.StrNew("あa")
	for _, tc := range []struct {
		name, bytes string
	}{
		{"Windows-31J", "\x82\xa0a"},
		{"Shift_JIS", "\x82\xa0a"},
		{"EUC-JP", "\xa4\xa2a"},
	} {
		s, err := mrb.Funcall(original, "encode", mrb.StrNew(tc.name))
		if err != nil || s.String() != tc.bytes {
			t.Fatalf("encode %s: %q, %v", tc.name, s.String(), err)
		}
		back, err := mrb.Funcall(s, "encode", mrb.StrNew("UTF-8"))
		if err != nil || back.String() != original.String() {
			t.Fatalf("decode %s: %q, %v", tc.name, back.String(), err)
		}
		length, err := mrb.Funcall(s, "length")
		if err != nil || length.Int() != 2 {
			t.Fatalf("length %s: %v, %v", tc.name, length, err)
		}
		reClass, _ := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("Regexp"))
		r, err := mrb.Funcall(reClass, "new", mrb.StrNew(`(?u)\w+`), pure.IntValue(0), mrb.StrNew("u"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := mrb.Funcall(r, "match?", s); err == nil {
			t.Errorf("fixed UTF-8 regexp matched %s", tc.name)
		}
	}
}
