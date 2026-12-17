//go:build oruby_pure

package regexp_test

import (
	"testing"

	_ "github.com/oruby/oruby/gem/regexp"
	"github.com/oruby/oruby/pure"
)

func TestRegexpPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("regexp"); err != nil {
		t.Fatalf("require regexp: %v", err)
	}

	reCls, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("Regexp"))
	if err != nil {
		t.Fatalf("Regexp const: %v", err)
	}

	re, err := mrb.Funcall(reCls, "new", mrb.StrNew(`(\w+)-(\d+)`))
	if err != nil {
		t.Fatalf("Regexp.new: %v", err)
	}

	okV, err := mrb.Funcall(re, "match?", mrb.StrNew("abc-123"))
	if err != nil || !okV.Bool() {
		t.Fatalf("Regexp#match? = %v, %v; want true", okV, err)
	}

	subject := mrb.StrNew("éabc-123")
	for _, tc := range []struct {
		pos  int64
		want bool
	}{{1, true}, {-4, false}, {20, false}} {
		for _, call := range []struct{ recv, pattern pure.Value }{{re, subject}, {subject, re}} {
			got, err := mrb.Funcall(call.recv, "match?", call.pattern, pure.IntValue(tc.pos))
			if err != nil || got.Bool() != tc.want {
				t.Fatalf("match? at %d = %v, %v; want %v", tc.pos, got, err, tc.want)
			}
		}
	}

	md, err := mrb.Funcall(re, "match", mrb.StrNew("pre foo-42 post"))
	if err != nil || md.IsNil() {
		t.Fatalf("Regexp#match = %v, %v", md, err)
	}

	for _, tc := range []struct {
		method string
		args   []pure.Value
		want   string
	}{
		{"[]", []pure.Value{pure.IntValue(0)}, "foo-42"},
		{"[]", []pure.Value{pure.IntValue(1)}, "foo"},
		{"[]", []pure.Value{pure.IntValue(2)}, "42"},
		{"pre_match", nil, "pre "},
		{"post_match", nil, " post"},
	} {
		v, err := mrb.Funcall(md, tc.method, tc.args...)
		if err != nil || v.String() != tc.want {
			t.Fatalf("md.%s = %v (%v), want %q", tc.method, v, err, tc.want)
		}
	}

	caps, err := mrb.Funcall(md, "captures")
	if err != nil || caps.Len() != 2 || mrb.AryEntry(caps, 0).String() != "foo" || mrb.AryEntry(caps, 1).String() != "42" {
		t.Fatalf("md.captures = %v, %v", caps, err)
	}

	q, err := mrb.Funcall(reCls, "quote", mrb.StrNew("a+b.c?"))
	if err != nil || q.String() != `a\+b\.c\?` {
		t.Fatalf("Regexp.quote = %v, %v", q, err)
	}

	u, err := mrb.Funcall(reCls, "union", mrb.StrNew("foo"), mrb.StrNew("bar+"))
	if err != nil {
		t.Fatalf("Regexp.union: %v", err)
	}
	if um, err := mrb.Funcall(u, "match?", mrb.StrNew("bar+")); err != nil || !um.Bool() {
		t.Fatalf("union.match? = %v, %v", um, err)
	}

	s := mrb.StrNew("one 1 two 22")
	idx, err := mrb.Funcall(s, "=~", re)
	if err != nil || !idx.IsNil() {
		t.Fatalf("s =~ re = %v, %v; want nil", idx, err)
	}
	numRe, err := mrb.Funcall(reCls, "new", mrb.StrNew(`\d+`))
	if err != nil {
		t.Fatalf("Regexp.new(\\d+): %v", err)
	}
	idx, err = mrb.Funcall(s, "=~", numRe)
	if err != nil || idx.Int() != 4 {
		t.Fatalf("s =~ /\\d+/ = %v, %v; want 4", idx, err)
	}

	subV, err := mrb.Funcall(s, "sub", numRe, mrb.StrNew("X"))
	if err != nil || subV.String() != "one X two 22" {
		t.Fatalf("String#sub = %v, %v", subV, err)
	}

	gsubV, err := mrb.Funcall(s, "gsub", numRe, mrb.StrNew("X"))
	if err != nil || gsubV.String() != "one X two X" {
		t.Fatalf("String#gsub = %v, %v", gsubV, err)
	}

	scanV, err := mrb.Funcall(s, "scan", numRe)
	if err != nil || scanV.Len() != 2 || mrb.AryEntry(scanV, 0).String() != "1" || mrb.AryEntry(scanV, 1).String() != "22" {
		t.Fatalf("String#scan = %v, %v", scanV, err)
	}

	spRe, err := mrb.Funcall(reCls, "new", mrb.StrNew(`\s+`))
	if err != nil {
		t.Fatalf("Regexp.new(\\s+): %v", err)
	}
	splitV, err := mrb.Funcall(s, "split", spRe)
	if err != nil || splitV.Len() != 4 || mrb.AryEntry(splitV, 0).String() != "one" || mrb.AryEntry(splitV, 3).String() != "22" {
		t.Fatalf("String#split = %v, %v", splitV, err)
	}
}
