package railscheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/railsparts"
)

func TestTexts(t *testing.T) {
	src := `module A
  X = 1
  LIST = %i[
    a
    b
  ]
  ALIGNED   = ->(v) { v }
  attr_reader :a,
    :b
  # about f
  def f(a, b = 1)
    # inside
    if a

      b
    end
  end
  def one; 1; end
  def short(a) = a + 1
  def self.f?(x)
    x
  end
  private def g = h
  def x=(v)
    @x = v
  end
  def ==(o)
    true
  end
  def [](i) = i
  def <<(s)
    self
  end
  class B
    def f
      2
    end
  end
end
`
	for name, want := range map[string]string{
		"f": "def f(a, b = 1)\nif a\nb\nend\nend\ndef f\n2\nend\n", "one": "def one; 1; end\n", "short": "def short(a) = a + 1\n",
		"f?": "def self.f?(x)\nx\nend\n", "g": "private def g = h\n", "x=": "def x=(v)\n@x = v\nend\n", "==": "def ==(o)\ntrue\nend\n",
		"[]": "def [](i) = i\n", "<<": "def <<(s)\nself\nend\n", "X": "X = 1\n", "LIST": "LIST = %i[\na\nb\n]\n",
		"ALIGNED": "ALIGNED   = ->(v) { v }\n", "attr": "attr_reader :a,\n:b\n", "x": "", "none": "",
	} {
		if got := Texts(src, name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if Fingerprint(src, "none") != Absent {
		t.Error("a missing method is not Absent")
	}
}

// TestKnownComplete: every name of every part has a reviewed fingerprint,
// and none is left over.
func TestKnownComplete(t *testing.T) {
	used := map[string]bool{}
	for _, p := range Parts {
		for _, s := range p.Sources {
			for _, n := range s.Names {
				k := s.File + "#" + n
				used[k] = true
				if len(known[k]) == 0 {
					t.Errorf("%s: no fingerprint of %s", p.Name, k)
				}
			}
		}
	}
	for k := range known {
		if !used[k] {
			t.Errorf("%s is in no part", k)
		}
	}
}

// TestCheckUnknown: a changed method turns off its own part only.
func TestCheckUnknown(t *testing.T) {
	saved := Parts
	defer func() { Parts = saved }()
	dir := t.TempDir()
	write := func(gem, text string) {
		p := filepath.Join(dir, gem, "lib", "m.rb")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("one", "def a\n  1\nend\n")
	write("two", "def b\n  2\nend\n")
	Parts = []Part{{"p1", "first", []Source{{"one", "m.rb", []string{"a"}}}}, {"p2", "second", []Source{{"two", "m.rb", []string{"b"}}}}, {"p3", "third", []Source{{"three", "m.rb", []string{"c"}}}}}
	known["m.rb#a"], known["m.rb#b"] = map[string]railsparts.Variant{Fingerprint("def a\n  1\nend\n", "a"): 4}, map[string]railsparts.Variant{Fingerprint("def b\n  2\nend\n", "b"): 0}
	defer func() { delete(known, "m.rb#a"); delete(known, "m.rb#b") }()
	gems := map[string]string{"one": filepath.Join(dir, "one"), "two": filepath.Join(dir, "two")}
	r := Check(gems)
	if !r[0].OK || r[0].Variants != 4 || !r[1].OK || r[2].OK || r[2].Missing != "three" {
		t.Fatalf("%+v", r)
	}
	write("one", "# a comment\ndef a\n\n  1 # changed\nend\n")
	r = Check(gems)
	if r[0].OK || !r[1].OK || !strings.Contains(r[0].String(), "m.rb#a") {
		t.Fatalf("%+v", r)
	}
}
