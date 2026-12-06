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
