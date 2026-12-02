//go:build oruby_pure

package regexp_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/gem/regexp"
	"github.com/oruby/oruby/pure"
)

// lastMatchProgram checks $~ on pure: frame-local (a called method's match
// does not replace the caller's; a block shares its method's; a new frame
// starts with nil) and, for =~, === and String#index, built only when read
// (lastmatch_pure.go). The expected output is MRI 4.1's.
const lastMatchProgram = `
def inner = ("zz" =~ /z/)
def in_block
  [1].each { "q" =~ /(q)/ }
  [$~[0], $1]
end
def fresh = $~
def setm(s) = (s =~ /./)
def fresh2 = $~
def lm_of(re, s)
  r = (re =~ s)
  [r, $~ && $~[0]]
end
r = []
r << ("abc" =~ /b(c)/) << $~[0] << $1 << $~.pre_match << Regexp.last_match(1)
r << (/(?<w>b)/ =~ "abc") << $~.regexp.source << $~[:w]
"ab" =~ /a/
inner
r << $~[0]
r << in_block
r << fresh
r << (/x/ === "axb") << $~[0] << (/y/ === "axb") << $~
r << "xbx".index(/b/) << $~.post_match
x = ("a" =~ /a/) && $~
"b" =~ /b/
r << x[0] << $~[0]
r << ("a" =~ /z/) << $~
r << "aXbXc".gsub(/X/) { $~[0].downcase } << "q1q2".scan(/q(\d)/) { $1 }
"m" =~ /m/
"nope".match?(/o/)
r << $~[0]
r << lm_of(/c/, "abc")
r << ("é" =~ /x/) << ("aé" =~ /é/)
# the same call sites again: the inlined call path must start each frame
# without the $~ of the frame that used the slot before
fr = []
2.times { setm("k"); fr << fresh2 }
r << fr
p r
`

const lastMatchWant = `[1, "bc", "c", "a", "c", 1, "(?<w>b)", "b", "a", ["q", "q"], nil, true, "x", false, nil, 1, "x", "a", "b", nil, nil, "axbxc", "q1q2", "m", [2, "c"], nil, 1, [nil, nil]]` + "\n"

func TestLastMatchFrameLocalLazy(t *testing.T) {
	mrbc, _ := filepath.Abs("../../mruby/build/host/bin/mrbc")
	if _, err := os.Stat(mrbc); err != nil {
		t.Skip("mrbc not built (run make)")
	}
	dir := t.TempDir()
	src, out := filepath.Join(dir, "lm.rb"), filepath.Join(dir, "lm.mrb")
	if err := os.WriteFile(src, []byte(lastMatchProgram), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command(mrbc, "-o", out, src).CombinedOutput(); err != nil {
		t.Fatalf("mrbc: %v\n%s", err, b)
	}
	bin, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("regexp"); err != nil {
		t.Fatalf("require regexp: %v", err)
	}
	var buf bytes.Buffer
	mrb.Stdout = &buf
	lb, err := pure.ReadIrep(mrb.SymbolTable, bin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.RunIrep(lb.Irep); err != nil {
		t.Fatalf("run: %v\noutput so far:\n%s", err, buf.String())
	}
	if buf.String() != lastMatchWant {
		t.Errorf("got:\n%swant:\n%s", buf.String(), lastMatchWant)
	}
}

// BenchmarkMatchOperator: 1000 `=~` whose $~ nobody reads (a pending $~
// makes no MatchData).
func BenchmarkMatchOperator(b *testing.B) {
	mrbc, _ := filepath.Abs("../../mruby/build/host/bin/mrbc")
	if _, err := os.Stat(mrbc); err != nil {
		b.Skip("mrbc not built (run make)")
	}
	dir := b.TempDir()
	src, out := filepath.Join(dir, "b.rb"), filepath.Join(dir, "b.mrb")
	prog := "n = 0\ni = 0\nwhile i < 1000\n  n += 1 if \"key-#{i}\" =~ /\\d+/\n  i += 1\nend\nn\n"
	if err := os.WriteFile(src, []byte(prog), 0o644); err != nil {
		b.Fatal(err)
	}
	if o, err := exec.Command(mrbc, "-o", out, src).CombinedOutput(); err != nil {
		b.Fatalf("mrbc: %v\n%s", err, o)
	}
	bin, _ := os.ReadFile(out)
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("regexp"); err != nil {
		b.Fatal(err)
	}
	lb, err := pure.ReadIrep(mrb.SymbolTable, bin)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := mrb.RunIrep(lb.Irep); err != nil {
			b.Fatal(err)
		}
	}
}
