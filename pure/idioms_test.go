package pure

import (
	"strings"
	"testing"
)

// idiomParityTests are the tests catalog entries name as their parity test.
var idiomParityTests = map[string]func(*testing.T){
	"TestCookieJarParity":                              TestCookieJarParity,
	"TestErbFastOutputBuffer":                          TestErbFastOutputBuffer,
	"TestStrBlankAndConcurrentMapFast":                 TestStrBlankAndConcurrentMapFast,
	"TestRailsRequestHeadersAndPredicatesFast":         TestRailsRequestHeadersAndPredicatesFast,
	"TestErbFastTagBuilderAndRequestForgeryProtection": TestErbFastTagBuilderAndRequestForgeryProtection,
	"TestErbFastI18n":                                  TestErbFastI18n,
	"TestErbFastTranslateHashResponseCamelize":         TestErbFastTranslateHashResponseCamelize,
	"TestRailsHeaderWritesAndStringHelpersFast":        TestRailsHeaderWritesAndStringHelpersFast,
	"TestArelCompileParity":                            TestArelCompileParity,
	"TestURLHelperParity":                              TestURLHelperParity,
	"TestTranslateParity":                              TestTranslateParity,
	"TestRelationParity":                               TestRelationParity,
	"TestAssociationScopeParity":                       TestAssociationScopeParity,
	"TestCastResultParity":                             TestCastResultParity,
	"TestRepeatedPluckParity":                          TestRepeatedPluckParity,
	"TestRecordParity":                                 TestRecordParity,
	"TestAssetParity":                                  TestAssetParity,
}

func resetIdiomCounters() {
	for i := range idiomCounters {
		c := &idiomCounters[i]
		c.sites.Store(0)
		c.hits.Store(0)
		c.fallbacks.Store(0)
	}
}

// Each catalog entry names a parity test (Ruby and Go give the same
// result), and that test must make the entry run in Go at least once:
// a test that passes because the fast path never fired proves nothing.
func TestIdiomCatalogEntriesHaveParityTests(t *testing.T) {
	saved := idiomCounting
	idiomCounting = true
	defer func() { idiomCounting = saved; resetIdiomCounters() }()

	seen := map[string]bool{}
	entries := map[string][]int{} // by parity test
	for i, e := range callSiteIdioms {
		if seen[e.name] {
			t.Errorf("duplicate catalog entry %q", e.name)
		}
		seen[e.name] = true
		if idiomParityTests[e.parity] == nil {
			t.Errorf("%s: parity test %q is not in idiomParityTests", e.name, e.parity)
			continue
		}
		entries[e.parity] = append(entries[e.parity], i)
	}
	for parity, list := range entries {
		resetIdiomCounters()
		if !t.Run(parity, idiomParityTests[parity]) {
			continue
		}
		for _, i := range list {
			c, name := &idiomCounters[i], callSiteIdioms[i].name
			if c.hits.Load() == 0 {
				t.Errorf("%s: %s never ran it in Go (sites %d)", name, parity, c.sites.Load())
			} else if c.fallbacks.Load() == c.hits.Load() {
				t.Errorf("%s: every call in %s fell back to Ruby", name, parity)
			}
		}
	}
}

func TestIdiomStatsCountsCalls(t *testing.T) {
	saved := idiomCounting
	idiomCounting = true
	resetIdiomCounters()
	defer func() { idiomCounting = saved; resetIdiomCounters() }()

	mrb := Open()
	defer mrb.Close()
	v, err := mrb.LoadIrepBytes(compile(t, `
class Hash
  def stringify_keys
    h = {}
    each { |k, v| h[k.to_s] = v }
    h
  end
end
def run
  r = nil
  3.times { r = {a: 1, "b" => 2}.stringify_keys }
  r
end
run.inspect
`, false))
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != `{"a" => 1, "b" => 2}` {
		t.Fatalf("got %s", got)
	}
	idx := -1
	for i, e := range callSiteIdioms {
		if strings.HasPrefix(e.name, "activesupport: Hash#stringify_keys") {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatal("no stringify_keys entry")
	}
	c := &idiomCounters[idx]
	// the first call fills the site through the ordinary send
	if c.sites.Load() != 1 || c.hits.Load() != 2 {
		t.Fatalf("sites %d hits %d, want 1 and 2", c.sites.Load(), c.hits.Load())
	}
	if !strings.Contains(IdiomStats(), "activesupport: Hash#stringify_keys") {
		t.Fatalf("report lacks the entry:\n%s", IdiomStats())
	}
}

// runIdiomParity runs src with the catalog off (all Ruby) and on, and
// returns both results' inspect strings.
func runIdiomParity(t *testing.T, src string) (ruby, fast string) {
	t.Helper()
	bin := compile(t, src, false)
	run := func(off bool) string {
		saved := idiomsOff
		idiomsOff = off
		defer func() { idiomsOff = saved }()
		mrb := Open()
		defer mrb.Close()
		v, err := mrb.LoadIrepBytes(bin)
		if err != nil {
			t.Fatal(err)
		}
		return mrb.String(v)
	}
	return run(true), run(false)
}

// Rails 7.1+ SafeBuffer: html_safe? is @html_unsafe.nil?, and a buffer
// marked unsafe (as after `safe_buffer[0..2]`-style copies) is escaped.
func TestIdiomRails8SafeBufferParity(t *testing.T) {
	saved := idiomCounting
	idiomCounting = true
	resetIdiomCounters()
	defer func() { idiomCounting = saved; resetIdiomCounters() }()

	ruby, fast := runIdiomParity(t, `
module ERB
  module Util
    ESC = { "&" => "&amp;", '"' => "&quot;", "'" => "&#39;", "<" => "&lt;", ">" => "&gt;" }
    def self.unwrapped_html_escape(s)
      s = s.to_s
      return s if s.html_safe?
      out = +""
      s.each_char { |c| out << (ESC[c] || c) }
      out
    end
  end
end
class String
  def html_safe? = false
  def html_safe = ActiveSupport::SafeBuffer.new(self)
end
module ActiveSupport
  class SafeBuffer < String
    def initialize(str = "")
      super
    end
    def html_safe?
      @html_unsafe.nil?
    end
    def to_s
      self
    end
    def mark_unsafe! = @html_unsafe = true
  end
end
module ActionView
  class OutputBuffer
    def initialize = @raw_buffer = String.new("")
    attr_reader :raw_buffer
    def <<(value)
      unless value.nil?
        value = value.to_s
        @raw_buffer << (value.html_safe? ? value : ERB::Util.unwrapped_html_escape(value))
      end
      self
    end
    alias append= <<
  end
end

out = []
3.times do
  buf = ActionView::OutputBuffer.new
  safe = "<b>ok</b>".html_safe
  unsafe = "<i>no</i>".html_safe
  unsafe.mark_unsafe!
  buf << safe
  buf << unsafe
  buf << "<u>"
  out << [buf.raw_buffer, safe.class, safe.html_safe?, unsafe.html_safe?,
          ERB::Util.unwrapped_html_escape(safe), ERB::Util.unwrapped_html_escape(unsafe)]
end
out.inspect
`)
	if ruby != fast {
		t.Fatalf("catalog changes the result:\nruby: %s\nfast: %s", ruby, fast)
	}
	if !strings.Contains(ruby, `"<b>ok</b>&lt;i&gt;no&lt;/i&gt;&lt;u&gt;"`) {
		t.Fatalf("unexpected result %s", ruby)
	}
	for _, name := range []string{"activesupport: String#html_safe", "actionview: OutputBuffer#<<, #concat, #append="} {
		for i, e := range callSiteIdioms {
			if e.name == name {
				c := &idiomCounters[i]
				if c.hits.Load() == 0 || c.fallbacks.Load()*2 > c.hits.Load() {
					t.Errorf("%s: %d calls, %d to Ruby: Rails 8 SafeBuffers should run in Go", name, c.hits.Load(), c.fallbacks.Load())
				}
			}
		}
	}
}
