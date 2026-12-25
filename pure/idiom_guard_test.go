package pure

import "testing"

const idiomGuardPrelude = `
module ERB
  module Util
    def self.unwrapped_html_escape(s) = s.to_s
  end
end
module ActiveSupport
  class SafeBuffer < String
    def html_safe? = @html_unsafe.nil?
    def to_s = self
    def spoil = (@html_unsafe = true; self)
  end
end
module ActionView
  module Helpers
    module TagHelper
      class TagBuilder
        def tag_options(options, escape = true) = :ruby
        def tag_option(key, value, escape) = :ruby
        def content_tag_string(name, content, options, escape = true) = :ruby
        def self_closing_tag_string(name, options, escape = true, tag_suffix = " />") = :ruby
      end
    end
  end
end
module Rack
  class Headers < Hash
    def [](key) = :ruby
  end
end
def safe(s) = ActiveSupport::SafeBuffer.new(s)
`

// A SafeBuffer changed since html_safe, a Float and a key outside ASCII are
// Ruby's: the Go bodies of the tag and header entries hand them over.
func TestIdiomBodiesLeaveUnsafeValuesToRuby(t *testing.T) {
	got, err := run(t, idiomGuardPrelude+`
tb = ActionView::Helpers::TagHelper::TagBuilder.new
h = Rack::Headers.new
res = nil
2.times do
  ok, bad = safe("<b>"), safe("<b>").spoil
  res = [
    tb.content_tag_string(:p, ok, nil).to_s, tb.content_tag_string(:p, bad, nil),
    tb.tag_option(:a, ok, true), tb.tag_option(:a, bad, true), tb.tag_option(:a, bad, false),
    tb.tag_options({ a: bad }), tb.tag_options({ data: { a: bad } }), tb.self_closing_tag_string(:br, { a: bad }),
    tb.tag_options({ a: 1 }), tb.tag_options({ a: 1.0 }),
    h["Abc"], h["Ä"]
  ]
end
puts res.inspect
`)
	want := `["<p><b></p>", :ruby, "a=\"<b>\"", :ruby, "a=\"<b>\"", :ruby, :ruby, :ruby, " a=\"1\"", :ruby, nil, :ruby]`
	if err != nil || got != want+"\n" {
		t.Fatalf("got  %s, %v\nwant %s", got, err, want)
	}
}

// A method defined again, removed or prepended over loses its Go body.
func TestIdiomsGiveWayToPatches(t *testing.T) {
	got, err := run(t, idiomGuardPrelude+`
# the first call at a site fills its cache and runs the Ruby method
$seen = []
call = ->(tb) { tb.tag_options({ a: 1 }) }
builder = ActionView::Helpers::TagHelper::TagBuilder
res = [call.(builder.new), call.(builder.new)]
builder.prepend(Module.new { def tag_options(o, e = true) = ($seen << :prepended; super) })
res << call.(builder.new) << call.(builder.new)
hdr = ->(h) { h["x"] }
res << hdr.(Rack::Headers.new) << hdr.(Rack::Headers.new)
class Rack::Headers
  def [](key) = :patched
end
res << hdr.(Rack::Headers.new) << hdr.(Rack::Headers.new)
opt = ->(tb) { tb.tag_option(:a, 1, true) }
opt.(builder.new)
res << opt.(builder.new) # prepending leaves the other methods in Go
puts [res, $seen].inspect
`)
	want := `[[:ruby, " a=\"1\"", :ruby, :ruby, :ruby, nil, :patched, :patched, "a=\"1\""], [:prepended, :prepended]]`
	if err != nil || got != want+"\n" {
		t.Fatalf("got  %s, %v\nwant %s", got, err, want)
	}
}

// Active Support prepends its unwrapped_html_escape to ERB::Util: that one
// keeps the Go body, another module's does not.
func TestIdiomKeepsGemsOwnPrepend(t *testing.T) {
	got, err := run(t, `
module ERB
  module Util
    def self.unwrapped_html_escape(s) = :erb
  end
end
module ActiveSupport
  class SafeBuffer < String
    def html_safe? = @html_unsafe.nil?
    def to_s = self
  end
  module CoreExt
    module ERBUtil
      def unwrapped_html_escape(s) = :rails
    end
  end
end
class Object
  def html_safe? = false
end
ERB::Util.singleton_class.prepend(ActiveSupport::CoreExt::ERBUtil)
esc = ->(s) { ERB::Util.unwrapped_html_escape(s) }
res = [esc.("<"), esc.("<")]
ERB::Util.singleton_class.prepend(Module.new { def unwrapped_html_escape(s) = :app })
puts (res << esc.("<") << esc.("<")).inspect
`)
	want := `[:rails, "&lt;", :app, :app]`
	if err != nil || got != want+"\n" {
		t.Fatalf("got  %s, %v\nwant %s", got, err, want)
	}
}

func TestEncodingFindUnknown(t *testing.T) {
	got, err := run(t, `
bad = begin; Encoding.find("not-an-enc"); rescue ArgumentError => e; e.message; end
puts [bad, Encoding.find("utf-8"), Encoding.find("locale"), Encoding.find("iso-8859-1").name, Encoding.find(Encoding::BINARY),
 Encoding::UTF_16BE.dummy?, Encoding::UTF_7.dummy?].inspect
`)
	want := `["unknown encoding name - not-an-enc", #<Encoding:UTF-8>, #<Encoding:UTF-8>, "ISO-8859-1", #<Encoding:BINARY (ASCII-8BIT)>, false, true]`
	if err != nil || got != want+"\n" {
		t.Fatalf("got  %s, %v\nwant %s", got, err, want)
	}
}
