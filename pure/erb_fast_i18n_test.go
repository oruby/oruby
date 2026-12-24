package pure

import "testing"

func TestErbFastTagBuilderAndRequestForgeryProtection(t *testing.T) {
	got, err := run(t, `
module ERB
  module Util
    def self.unwrapped_html_escape(s)
      s.to_s
    end
  end
end
module ActiveSupport
  class SafeBuffer < String
    def html_safe?; true; end
    def to_s; self; end
  end
end
module ActionView
  module Helpers
    module TagHelper
      def ensure_valid_html5_tag_name(name)
        # Rails: unless /\A[a-zA-Z][^\s\/>]*\z/.match?(name) (no Regexp here)
        s = name.to_s
        ok = !s.empty? && ("a".."z").include?(s[0].downcase) && s.each_char.none? { |c| " \t\n\r\f/>".include?(c) }
        raise ArgumentError, "Invalid HTML5 tag name: #{name.inspect}" unless ok
      end
      module_function :ensure_valid_html5_tag_name

      class TagBuilder
        def tag_options(options, escape = true); :fallback_opts; end
        def tag_option(key, value, escape); :fallback_opt; end
        def content_tag_string(name, content, options, escape = true); :fallback_content; end
        def self_closing_tag_string(name, options, escape = true, tag_suffix = " />"); :fallback_self; end
      end
    end
  end
end
module ActionController
  module RequestForgeryProtection
    private
    def xor_byte_strings(s1, s2)
      "fallback"
    end
  end
end
class TestController
  include ActionView::Helpers::TagHelper
  include ActionController::RequestForgeryProtection
  def run_xor(a, b); xor_byte_strings(a, b); end
  def run_valid(n); ensure_valid_html5_tag_name(n); end
end

tb = ActionView::Helpers::TagHelper::TagBuilder.new
tc = TestController.new
res = nil
2.times do
  opts = tb.tag_options({ class: "a & b", disabled: true, data: { x: 1 } })
  opt1 = tb.tag_option(:id, "x<y", true)
  ct = tb.content_tag_string(:div, "hi & <there>", { id: "main" })
  sct = tb.self_closing_tag_string(:input, { type: "text", required: true })
  v_ok = tc.run_valid(:div_1) # "_": Go hands it to Ruby
  v_go = tc.run_valid(:div)    # runs in Go
  v_bad = begin
    ActionView::Helpers::TagHelper.ensure_valid_html5_tag_name("bad>tag")
    :no_raise
  rescue ArgumentError
    :raised_arg
  end
  x_ok = tc.run_xor("ab", "AB").bytes
  x_priv = begin
    tc.xor_byte_strings("ab", "AB")
    :no_raise
  rescue NoMethodError
    :raised_priv
  end
  res = [opts, opt1, ct, ct.is_a?(ActiveSupport::SafeBuffer), sct, v_ok, v_go, v_bad, x_ok, x_priv]
end
p res
`)
	if err != nil {
		t.Fatal(err)
	}
	want := "[\" class=\\\"a &amp; b\\\" disabled=\\\"disabled\\\" data-x=\\\"1\\\"\", \"id=\\\"x&lt;y\\\"\", \"<div id=\\\"main\\\">hi &amp; &lt;there&gt;</div>\", true, \"<input type=\\\"text\\\" required=\\\"required\\\" />\", nil, nil, :raised_arg, [32, 32], :raised_priv]\n"
	if got != want {
		t.Fatalf("got:\n  %q\nwant:\n  %q", got, want)
	}
}

func TestErbFastI18n(t *testing.T) {
	got, err := run(t, `
module I18n
  class Config
    @@default_separator = "."
    def initialize
      @owner = Fiber.current
    end
    def owned_by?(f)
      @owner == f
    end
    def self.default_separator=(s)
      @@default_separator = s
    end
  end
  module Base
    def config
      :ruby_config
    end
    def normalize_key(key, separator)
      [:ruby_norm_key]
    end
    def normalize_keys(locale, key, scope, separator = nil)
      [:ruby_norm_keys]
    end
  end
  extend Base
  module Backend
    module Simple
      module Implementation
        def initialize(tr, init = true)
          @translations = tr
          @initialized = init
        end
        def resolve_entry(locale, key, entry, options)
          :"resolved_#{entry}"
        end
        def lookup(locale, key, scope = [], options = {})
          :ruby_lookup
        end
      end
      class Store
        include Implementation
      end
    end
  end
end
module ActionView
  class I18nProxy < ::I18n::Config
    def initialize(orig, lc)
      @original_config = orig
      @lookup_context = lc
    end
    def initialize_copy(other)
      @owner = Fiber.current
    end
    def owned_by?(f)
      :ruby_proxy_owned
    end
  end
end
module Concurrent
  class Hash < ::Hash
  end
end
module Rack
  class Headers < ::Hash
    def [](key)
      :ruby_headers_get
    end
  end
end

cfg = I18n::Config.new
proxy = ActionView::I18nProxy.new(cfg, Fiber.current)
proxy_owned = proxy.dup
ch = Concurrent::Hash.new
ch[:en] = Concurrent::Hash.new
ch[:en][:pages] = {
  privacy: {
    title: "Privacy",
    int_items: { 0 => "Zero" },
    sym_items: { :"1" => "One", true: "Yes" },
    alias_key: :other
  }
}
store = I18n::Backend::Simple::Store.new(ch, true)
uninit = I18n::Backend::Simple::Store.new(ch, false)
hdrs = Rack::Headers.new
hdrs["content-type"] = "text/html"
hdrs["x-request-id"] = "req-1"
res = nil
2.times do
  Fiber[:i18n_config] = cfg
  c1 = I18n.config.equal?(cfg)
  Fiber[:i18n_config] = proxy_owned
  c_proxy = I18n.config.equal?(proxy_owned)
  p_unset = proxy.owned_by?(Fiber.current)
  p_set = proxy_owned.owned_by?(Fiber.current)
  Fiber[:i18n_config] = nil
  c2 = I18n.config

  h_ct = hdrs["Content-Type"]
  h_req = hdrs["X-Request-Id"]
  h_miss = hdrs["X-Missing"]

  nk1 = I18n.normalize_key("a.b.1.true.false", ".")
  # one Array per key and separator, as I18n's @@normalized_key_cache
  nk_same = I18n.normalize_key("a.b", ".").equal?(I18n.normalize_key(+"a.b", "."))
  nk_more = [I18n.normalize_key("a/b.c", "/"), I18n.normalize_key("a/b.c", "."), I18n.normalize_key(:"x.y", "."), I18n.normalize_key("x.y", ".")]
  nks1 = I18n.normalize_keys(:en, "title.0", [:pages, :privacy])

  l1 = store.lookup(:en, :title, [:pages, :privacy])
  l2 = store.lookup(:en, "pages.privacy.title")
  l3 = store.lookup(:en, "int_items.0", [:pages, :privacy])
  l4 = store.lookup(:en, "sym_items.1", [:pages, :privacy])
  l5 = store.lookup(:en, "sym_items.true", [:pages, :privacy])
  l_miss = store.lookup(:en, "pages.privacy.missing")
  l_not_hash = store.lookup(:en, "pages.privacy.title.sub")
  l_alias = store.lookup(:en, "pages.privacy.alias_key")
  l_sep = store.lookup(:en, "pages/privacy/title", [], { separator: "/" })
  l_uninit = uninit.lookup(:en, :title, [:pages, :privacy])
  res = [c1, c_proxy, p_unset, p_set, c2, h_ct, h_req, h_miss, nk1, nks1, l1, l2, l3, l4, l5, l_miss, l_not_hash, l_alias, l_sep, l_uninit, nk_same, nk_more]
end
p res
`)
	if err != nil {
		t.Fatal(err)
	}
	want := "[true, true, false, true, :ruby_config, \"text/html\", \"req-1\", nil, [:a, :b, 1, true, false], [:en, :pages, :privacy, :title, 0], \"Privacy\", \"Privacy\", \"Zero\", \"One\", \"Yes\", nil, nil, :ruby_lookup, \"Privacy\", :ruby_lookup, true, [[:a, :\"b.c\"], [:\"a/b\", :c], [:x, :y], [:x, :y]]]\n"
	if got != want {
		t.Fatalf("got:\n  %q\nwant:\n  %q", got, want)
	}
}

func TestErbFastTranslateHashResponseCamelize(t *testing.T) {
	got, err := run(t, `
class Hash
  def stringify_keys; :ruby_str_keys; end
  def symbolize_keys; :ruby_sym_keys; end
  alias_method :to_options, :symbolize_keys
end
module I18n
  class Config
    @@default_separator = "."
  end
  module Base
    def normalize_key(k, sep)
      k.to_s.split(sep).reject(&:empty?).map(&:to_sym)
    end
    def normalize_keys(loc, k, scope, sep = nil)
      sep ||= "."
      normalize_key(loc, sep) + normalize_key(scope, sep) + normalize_key(k, sep)
    end
  end
  extend Base
  module Backend
    module Base
      def translate(locale, key, options = {})
        :ruby_translate
      end
    end
    class Simple
      module Implementation
        include Base
        def initialize(tr)
          @translations = tr
          @initialized = true
        end
        def lookup(locale, key, scope = [], options = {})
          :ruby_lookup
        end
      end
      include Implementation
    end
  end
end
module ActionDispatch
  class Response
    ContentTypeHeader = Struct.new(:mime_type, :charset)
    NullContentTypeHeader = ContentTypeHeader.new(nil, nil)
    def parse_content_type(ct)
      ContentTypeHeader.new("fallback", nil)
    end
  end
end
module ActiveSupport
  module Inflector
    class Inflections
      @__instances__ = {}
      def self.instance(loc = :en)
        @__instances__[loc] ||= new
      end
      def initialize
        @acronyms = { "ssl" => "SSL" }
      end
    end
    def camelize(term, upper = true)
      :ruby_camelize
    end
    module_function :camelize
  end
end

ActiveSupport::Inflector::Inflections.instance(:en)
tr = {
  en: {
    pages: {
      privacy: {
        title: "Privacy",
        greet: "Hello %{name}"
      }
    }
  }
}
be = I18n::Backend::Simple.new(tr)
resp = ActionDispatch::Response.new
res = nil
2.times do
  t1 = be.translate(:en, :title, { scope: [:pages, :privacy] })
  t2 = be.translate(:en, "pages.privacy.title")
  t_miss = be.translate(:en, "pages.privacy.missing")
  t_interp = be.translate(:en, "pages.privacy.greet")
  t_count = be.translate(:en, :title, { scope: [:pages, :privacy], count: 2 })
  t_extra = be.translate(:en, :title, { scope: [:pages, :privacy], name: "x" })

  h1 = { a: 1, b: 2 }.stringify_keys
  h2 = { "a" => 1, "b" => 2 }.symbolize_keys
  h3 = { "x" => 9 }.to_options

  ct1 = resp.parse_content_type("text/html; charset=utf-8")
  ct2 = resp.parse_content_type("application/json")
  ct3 = resp.parse_content_type(nil)
  ct4 = resp.parse_content_type("text/html; charset=\"utf-8\"")

  c1 = ActiveSupport::Inflector.camelize("rails/health")
  c2 = ActiveSupport::Inflector.camelize("public_pages/ssl_error")
  c3 = ActiveSupport::Inflector.camelize("public_pages", :lower)

  res = [
    t1, t2, t_miss, t_interp, t_count, t_extra,
    h1, h2, h3,
    [ct1.mime_type, ct1.charset, ct2.mime_type, ct2.charset, ct3.equal?(ActionDispatch::Response::NullContentTypeHeader), ct4.mime_type],
    [c1, c2, c3]
  ]
end
p res
`)
	if err != nil {
		t.Fatal(err)
	}
	want := "[\"Privacy\", \"Privacy\", :ruby_translate, :ruby_translate, :ruby_translate, :ruby_translate, {\"a\" => 1, \"b\" => 2}, {a: 1, b: 2}, {x: 9}, [\"text/html\", \"utf-8\", \"application/json\", nil, true, \"fallback\"], [\"Rails::Health\", \"PublicPages::SSLError\", :ruby_camelize]]\n"
	if got != want {
		t.Fatalf("got:\n  %q\nwant:\n  %q", got, want)
	}
}
