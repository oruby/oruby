//go:build oruby_pure

package full

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"testing"

	"github.com/oruby/oruby/pure"
)

type extensionCase struct {
	pattern, subject string
	encoding         string
	options          int
	offsets          []int
}

func TestGoRegexpExtensions(t *testing.T) {
	cases := []extensionCase{
		{"\x81\xe0", "\x87\x90", "Windows-31J", 0, nil},
		{"\x81\xe0", "\x87\x90\x81\xe0", "Windows-31J", 0, []int{2, 4}},
		{`\x81\xe0`, "\x87\x90\x81\xe0", "Windows-31J", 0, []int{2, 4}},
		{`\x83\x5c`, "\x83\x5c", "Shift_JIS", 0, []int{0, 2}},
		{`\203\134`, "\x83\x5c", "Shift_JIS", 0, []int{0, 2}},
		{"\x83\x5c" + "u", "\x83\x5cu", "Shift_JIS", 0, []int{0, 3}},
		{`\A(.)\1\z`, "\x81\xe0\x87\x90", "Windows-31J", 0, nil},
		{`\A(.)\1\z`, "\x81\xe0\x81\xe0", "Windows-31J", 0, []int{0, 4, 0, 2}},
		{`[\x81\xe0-\x81\xe6]`, "\x87\x90\x81\xe1", "Windows-31J", 0, []int{2, 4}},
		{"\x82\x60", "\x82\x81", "Shift_JIS", 1, []int{0, 2}},
		{`\A(.)\1\z`, "\xa3\xc1\xa3\xe1", "EUC-JP", 1, []int{0, 4, 0, 2}},
		{`\p{Han}`, "\xed\x40", "Windows-31J", 16, []int{0, 2}},
		{`\p{Han}`, "\xed\x40", "Shift_JIS", 16, nil},
		{`\p{Han}`, "\x8f\xb0\xa1", "EUC-JP", 16, []int{0, 3}},
		{`\p{Hiragana}`, "\x8e\xe0\xa4\xa2", "EUC-JP", 16, []int{2, 4}},
		{`\p{Katakana}`, "\xde\xb1", "Shift_JIS", 16, nil},
		{`\p{Katakana}`, "\xde\x83\x41", "Shift_JIS", 16, []int{1, 3}},
		{`\p{Katakana}`, "\x8e\xde\x8e\xb1", "EUC-JP", 16, []int{2, 4}},
		{`(?~x)\X`, "か\u3099", "UTF-8", 0, []int{0, 6}},
		{`\X{2}`, "🇯🇵か\u3099!", "UTF-8", 0, []int{0, 14}},
		{`\X`, "👨‍👩‍👧‍👦!", "UTF-8", 0, []int{0, 25}},
		{`\X`, "\r\n\xff", "ASCII-8BIT", 0, []int{0, 2}},
		{`\X`, "\xa4\xa2\xa4\xa4", "EUC-JP", 0, []int{0, 2}},
		{`\A(?<x>a)\k<x+0>\z`, "aa", "UTF-8", 0, []int{0, 2, 0, 1}},
		{`\A(?<x>a)\k<x+1>\z`, "aa", "UTF-8", 0, nil},
		{`\A(?<x>a){0}\g<x>\k<x+1>\z`, "aa", "UTF-8", 0, []int{0, 2, 0, 1}},
		{`\A(?<x>a)(?<r>\k<x-1>){0}\g<r>\z`, "aa", "UTF-8", 0, []int{0, 2, 0, 1, 1, 2}},
		{`\A(?<p>(?<x>[ab])\g<p>?\k<x+0>)\z`, "abba", "UTF-8", 0, []int{0, 4, 0, 4, 1, 2}},
		{`\A(?<p>(?<x>[ab])\g<p>?\k<x+0>)\z`, "abab", "UTF-8", 0, nil},
		{`\A(?<x>a){0}(?>\g<x>)\k<x+1>\z`, "aa", "UTF-8", 0, []int{0, 2, 0, 1}},
		{`\A(?<x>a){0}(?=\g<x>)a\k<x+1>\z`, "aa", "UTF-8", 0, []int{0, 2, 0, 1}},
		{`\A(?:(?<x>a)b|a)\k<x+0>\z`, "aa", "UTF-8", 0, nil},
		{`\A(?:(?<x>a)b|(?<x>a))\k<x+0>\z`, "aa", "UTF-8", 0, []int{0, 2, -1, -1, 0, 1}},
		{`\A(a){0}\g<1>\k<1+1>\z`, "aa", "UTF-8", 0, []int{0, 2, 0, 1}},
		{`\A(a)\k<-1+0>\z`, "aa", "UTF-8", 0, []int{0, 2, 0, 1}},
		{`\A(?<a>x)\k'a+0'\z`, "xX", "UTF-8", 1, []int{0, 2, 0, 1}},
		{`\A(?<a>x)(?(<a+1>)Y|N)\z`, "xY", "UTF-8", 0, []int{0, 2, 0, 1}},
	}
	mrb := pure.Open()
	defer mrb.Close()
	reClass, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("Regexp"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(hex.EncodeToString([]byte(tc.pattern))+"/"+hex.EncodeToString([]byte(tc.subject)), func(t *testing.T) {
			force := func(s string) pure.Value {
				v, err := mrb.Funcall(mrb.StrNew(s), "force_encoding", mrb.StrNew(tc.encoding))
				if err != nil {
					t.Fatal(err)
				}
				return v
			}
			re, err := mrb.Funcall(reClass, "new", force(tc.pattern), pure.IntValue(int64(tc.options)))
			if err != nil {
				t.Fatalf("%q (%s): %v", tc.pattern, tc.encoding, err)
			}
			subject := force(tc.subject)
			yes, err := mrb.Funcall(re, "match?", subject)
			if err != nil || yes.Bool() != (tc.offsets != nil) {
				t.Errorf("match? /%q/ on %q (%s): got %v (%v), want %v", tc.pattern, tc.subject, tc.encoding, yes, err, tc.offsets != nil)
			}
			md, err := mrb.Funcall(re, "match", subject)
			if err != nil {
				t.Fatal(err)
			}
			var offsets []int
			if !md.IsNil() {
				count, err := mrb.Funcall(md, "size")
				if err != nil {
					t.Fatal(err)
				}
				for i := int64(0); i < count.Int(); i++ {
					pair, err := mrb.Funcall(md, "byteoffset", pure.IntValue(i))
					if err != nil {
						t.Fatal(err)
					}
					for j := range 2 {
						v := mrb.AryEntry(pair, j)
						offset := -1
						if !v.IsNil() {
							offset = int(v.Int())
						}
						offsets = append(offsets, offset)
					}
				}
			}
			if !slices.Equal(offsets, tc.offsets) {
				t.Errorf("/%q/ on %q (%s): got %v, want %v", tc.pattern, tc.subject, tc.encoding, offsets, tc.offsets)
			}
			if ruby := os.Getenv("ORUBY_MRI"); ruby != "" {
				const script = `
src, str = ARGV.first(2).map { |hex| [hex].pack("H*").force_encoding(ARGV[2]) }
m = Regexp.new(src, Integer(ARGV[3])).match(str)
puts (m && (0...m.size).flat_map { |i| m.byteoffset(i).map { |o| o || -1 } }).to_json
`
				out, err := exec.Command(ruby, "-rjson", "-e", script, "--", hex.EncodeToString([]byte(tc.pattern)), hex.EncodeToString([]byte(tc.subject)), tc.encoding, strconv.Itoa(tc.options)).CombinedOutput()
				if err != nil {
					t.Fatalf("MRI: %v: %s", err, out)
				}
				var want []int
				if err := json.Unmarshal(out, &want); err != nil {
					t.Fatalf("MRI: %v: %s", err, out)
				}
				if !slices.Equal(offsets, want) {
					t.Errorf("MRI %v, got %v", want, offsets)
				}
			}
		})
	}
}

func TestJapaneseRegexpQuoteAndErrors(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	reClass, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("Regexp"))
	if err != nil {
		t.Fatal(err)
	}
	shiftJIS := func(s string) pure.Value {
		v, err := mrb.Funcall(mrb.StrNew(s), "force_encoding", mrb.StrNew("Shift_JIS"))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, src := range []string{`a(?# \p{Alpha})`, "(?x:a # \\p{Alpha}\n)"} {
		re, err := mrb.Funcall(reClass, "new", shiftJIS(src))
		if err != nil {
			t.Fatal(err)
		}
		fixed, err := mrb.Funcall(re, "fixed_encoding?")
		if err != nil || fixed.Bool() {
			t.Errorf("fixed_encoding? after a commented property = %v, %v", fixed, err)
		}
	}
	text := shiftJIS("\x83\x5c\\")
	escaped, err := mrb.Funcall(reClass, "escape", text)
	if err != nil || escaped.String() != "\x83\x5c\\\\" {
		t.Fatalf("Regexp.escape = %q, %v", escaped.String(), err)
	}
	re, err := mrb.Funcall(reClass, "new", escaped)
	if err != nil {
		t.Fatal(err)
	}
	if yes, err := mrb.Funcall(re, "match?", text); err != nil || !yes.Bool() {
		t.Fatalf("match? of escaped string = %v, %v", yes, err)
	}
	for _, src := range []string{`\x81`, `\p{Emoji}`} {
		if _, err := mrb.Funcall(reClass, "new", shiftJIS(src)); err == nil {
			t.Errorf("Regexp.new accepted %s", src)
		}
	}
}
