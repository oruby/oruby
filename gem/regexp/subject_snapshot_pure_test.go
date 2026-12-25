//go:build oruby_pure

package regexp_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/oruby/oruby/pure"
)

// subjectSnapshotProgram: a MatchData keeps its subject as a view shared
// with the String (StrSnapshot), not a copy. Writes to the String after the
// match (in place, appends, replace, sub!/gsub! on itself) must leave $~ as
// it was. The expected output is MRI 4.1's.
const subjectSnapshotProgram = `r = []
s = +"hello world"
s =~ /o (w)/
s[0] = "J"; s << "!"; s.upcase!
r << $~[0] << $~[1] << $~.pre_match << $~.string << s
t = +"abcabc"
u = t.gsub(/b/, "X")
t.replace("zzz")
r << u << $~.string << $~.pre_match << t
v = +"aXbXc"
v.sub!(/X/) { |m| m.downcase }
r << v << $~.string
w = +"q1q2"
w.gsub!(/\d/) { |d| (d.to_i * 2).to_s }
r << w << $~.string
x = +"tail"
x =~ /a/
x.concat("-more"); x.setbyte(0, 84)
r << $~.post_match << $~.string << x
y = "frozen lit".freeze
r << y.gsub(/z/, "Z") << (y =~ /lit/) << $~.string
z = +"same"
r << z.gsub(/q/, "Q").equal?(z) << z.sub(/m/, z)
p r
`

const subjectSnapshotWant = `["o w", "w", "hell", "hello world", "JELLO WORLD!", "aXcaXc", "abcabc", "abca", "zzz", "axbXc", "aXbXc", "q2q4", "q1q2", "il", "tail", "Tail-more", "froZen lit", 7, "frozen lit", false, "sasamee"]` + "\n"

func TestSubjectSnapshotPure(t *testing.T) {
	if got := runPure(t, subjectSnapshotProgram); got != subjectSnapshotWant {
		t.Errorf("got:\n%swant:\n%s", got, subjectSnapshotWant)
	}
}

func TestSubBang(t *testing.T) {
	if got := runPure(t, "puts begin\n"+subBangProgram+"end\n"); got != subBangWant+"\n" {
		t.Errorf("got:\n%swant:\n%s", got, subBangWant)
	}
}

// runPure runs a program on the pure runtime and returns what it prints.
func runPure(t *testing.T, program string) string {
	t.Helper()
	mrbc, _ := filepath.Abs("../../mruby/build/host/bin/mrbc")
	if _, err := os.Stat(mrbc); err != nil {
		t.Skip("mrbc not built (run make)")
	}
	dir := t.TempDir()
	src, out := filepath.Join(dir, "ss.rb"), filepath.Join(dir, "ss.mrb")
	if err := os.WriteFile(src, []byte(program), 0o644); err != nil {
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
	return buf.String()
}
