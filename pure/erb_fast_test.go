package pure

import "testing"

func TestErbFastOutputBuffer(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	v, err := mrb.LoadIrepBytes(compile(t, `
module ERB
  module Util
    ESC = { "&" => "&amp;", '"' => "&quot;", "'" => "&#39;", "<" => "&lt;", ">" => "&gt;" }
    def self.unwrapped_html_escape(s)
      out = +""
      s.to_s.each_char { |c| out << (ESC[c] || c) }
      out
    end
  end
end

class String
  def html_safe?
    false
  end
end

module ActiveSupport
  class SafeBuffer < String
    def html_safe?
      true
    end
    def to_s
      self
    end
  end
end

module ActionView
  class OutputBuffer
    def initialize(buf = "")
      @raw_buffer = String.new(buf)
    end
    attr_reader :raw_buffer

    def <<(value)
      unless value.nil?
        value = value.to_s
        @raw_buffer << if value.html_safe?
          value
        else
          ERB::Util.unwrapped_html_escape(value)
        end
      end
      self
    end
    alias concat <<
    alias append= <<

    def safe_concat(value)
      @raw_buffer << value
      self
    end
    alias safe_append= safe_concat

    def safe_expr_append=(val)
      return self if val.nil?
      @raw_buffer << val.to_s
      self
    end
  end
end

class CustomObj
  def to_s
    "<custom>"
  end
end

out = []
3.times do
  buf = ActionView::OutputBuffer.new
  buf.safe_append = "<p>"
  buf.safe_concat "hi "
  buf.append = nil
  buf.append = "plain "
  buf.append = "<a href=\"x\" title='y'>&</a>"
  buf << ActiveSupport::SafeBuffer.new("<b>ok</b>")
  buf.append = CustomObj.new
  buf.safe_expr_append = nil
  buf.safe_expr_append = " "
  buf.safe_expr_append = 42
  buf.safe_expr_append = CustomObj.new
  buf.safe_append = "</p>"
  out << buf.raw_buffer
end

# Redefining String#html_safe? must fall back to Ruby cleanly
class String
  def html_safe?
    true
  end
end
buf2 = ActionView::OutputBuffer.new
buf2.append = "<i>raw</i>"
out << buf2.raw_buffer

# Redefining OutputBuffer#append= must fall back to Ruby cleanly
class ActionView::OutputBuffer
  def append=(v)
    @raw_buffer << "[#{v}]"
    self
  end
end
buf3 = ActionView::OutputBuffer.new
buf3.append = "z"
out << buf3.raw_buffer

out
`, true))
	if err != nil {
		t.Fatal(err)
	}
	want := `<p>hi plain &lt;a href=&quot;x&quot; title=&#39;y&#39;&gt;&amp;&lt;/a&gt;<b>ok</b>&lt;custom&gt; 42<custom></p>`
	ary := v.Array()
	if len(ary) != 5 {
		t.Fatalf("got %d results, want 5", len(ary))
	}
	for i := 0; i < 3; i++ {
		if got := ary[i].String(); got != want {
			t.Fatalf("iter %d:\n got: %q\nwant: %q", i, got, want)
		}
	}
	if got := ary[3].String(); got != "<i>raw</i>" {
		t.Fatalf("after String#html_safe? override: got %q, want %q", got, "<i>raw</i>")
	}
	if got := ary[4].String(); got != "[z]" {
		t.Fatalf("after OutputBuffer#append= override: got %q, want %q", got, "[z]")
	}
}

func TestStrBlankAndConcurrentMapFast(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	v, err := mrb.LoadIrepBytes(compile(t, `
class String
  BLANK_RE = true
  def blank?
    return true if empty? || self == "\u00a0 "
    i = 0
    while i < bytesize
      b = getbyte(i)
      return false unless b == 32 || b == 9 || b == 10 || b == 13
      i += 1
    end
    true
  end
end

module Concurrent
  class Map
    def initialize
      @backend = {}
    end
    def [](k)
      @backend[k]
    end
    def []=(k, v)
      @backend[k] = v
    end
  end
end

res = []
3.times do
  res << "".blank?
  res << " \t\n\r".blank?
  res << "\u00a0 ".blank?
  res << "abc".blank?
  res << " \xff".b.blank?
end

m = Concurrent::Map.new
3.times do |i|
  m[:k] = i
  m["s"] = "v#{i}"
  res << m[:k]
  res << m["s"]
  res << m[:missing]
end

class String
  def blank?
    self == "custom"
  end
end
res << "custom".blank?
res << "   ".blank?

res
`, true))
	if err != nil {
		t.Fatal(err)
	}
	ary := v.Array()
	// First 15: 3x (true, true, true, false, false)
	for i := 0; i < 3; i++ {
		off := i * 5
		if !ary[off].Bool() || !ary[off+1].Bool() || !ary[off+2].Bool() || ary[off+3].Bool() || ary[off+4].Bool() {
			t.Fatalf("blank? iter %d mismatch: %v %v %v %v %v", i, ary[off].Bool(), ary[off+1].Bool(), ary[off+2].Bool(), ary[off+3].Bool(), ary[off+4].Bool())
		}
	}
	// Next 9: 3x (i, "v#{i}", nil)
	for i := 0; i < 3; i++ {
		off := 15 + i*3
		if ary[off].Int() != int64(i) || ary[off+1].String() != "v"+string(rune('0'+i)) || !ary[off+2].IsNil() {
			t.Fatalf("Concurrent::Map iter %d mismatch", i)
		}
	}
	if !ary[24].Bool() || ary[25].Bool() {
		t.Fatalf("after String#blank? override: got %v, %v", ary[24].Bool(), ary[25].Bool())
	}
}

func TestAotErbOutputBufferHelpers(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	v, err := mrb.LoadIrepBytes(compile(t, `
module ERB
  module Util
    ESC = { "&" => "&amp;", '"' => "&quot;", "'" => "&#39;", "<" => "&lt;", ">" => "&gt;" }
    def self.unwrapped_html_escape(s)
      out = +""
      s.to_s.each_char { |c| out << (ESC[c] || c) }
      out
    end
  end
end
class String
  def html_safe? = false
end
module ActiveSupport
  class SafeBuffer < String
    def html_safe? = true
    def to_s = self
  end
end
module ActionView
  class OutputBuffer
    def initialize
      @raw_buffer = +""
    end
    attr_reader :raw_buffer
    def safe_append=(v)
      @raw_buffer << v
      self
    end
    def append=(v)
      @raw_buffer << v.to_s unless v.nil?
      self
    end
    def safe_expr_append=(v)
      @raw_buffer << v.to_s unless v.nil?
      self
    end
  end
end
ActionView::OutputBuffer.new
`, true))
	if err != nil {
		t.Fatal(err)
	}
	var ic1, ic2, ic3 AotIC
	if _, err := mrb.AotErbSafeAppendVal(v, v, mrb.StrNew("<div>"), mrb.Intern("safe_append="), &ic1); err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.AotErbAppendVal(v, v, mrb.StrNew("<x>&"), &ic2); err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.AotErbSafeExprAppendVal(v, v, IntValue(7), &ic3); err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.AotErbSafeAppendVal(v, v, mrb.StrNew("</div>"), mrb.Intern("safe_append="), &ic1); err != nil {
		t.Fatal(err)
	}
	raw, err := mrb.Funcall(v, "raw_buffer")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := raw.String(), "<div>&lt;x&gt;&amp;7</div>"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestRailsRequestHeadersAndPredicatesFast(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	v, err := mrb.LoadIrepBytes(compile(t, `
class NilClass
  def present? = false
end
class String
  def html_safe? = false
end
module ActiveSupport
  class SafeBuffer < String
    def html_safe? = true
  end
end
module ActionDispatch
  class Request
    def initialize(env)
      @env = env
    end
    def get_header(name)
      @env[name]
    end
  end
end
module Rack
  class Headers < Hash
    def [](key)
      super(key.downcase)
    end
  end
end

req = ActionDispatch::Request.new({ "HTTP_HOST" => "example.test" })
hdr = Rack::Headers.new
hdr["content-type"] = "text/html"
sb = ActiveSupport::SafeBuffer.new("ok")

out = []
3.times do
  out << nil.present?
  out << "x".html_safe?
  out << sb.html_safe?
  out << req.get_header("HTTP_HOST")
  out << req.get_header("MISSING")
  out << hdr["content-type"]
  out << hdr["Content-Type"]
end
out
`, true))
	if err != nil {
		t.Fatal(err)
	}
	ary := v.Array()
	if len(ary) != 21 {
		t.Fatalf("got %d results, want 21", len(ary))
	}
	for i := 0; i < 3; i++ {
		off := i * 7
		if ary[off].Bool() || ary[off+1].Bool() || !ary[off+2].Bool() ||
			ary[off+3].String() != "example.test" || !ary[off+4].IsNil() ||
			ary[off+5].String() != "text/html" || ary[off+6].String() != "text/html" {
			t.Fatalf("iter %d mismatch", i)
		}
	}
}
