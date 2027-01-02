package pure

import (
	"fmt"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/railsparts"
)

// miniAssets is a small ActionView, Propshaft and importmap (the real gems:
// cmd/orubyc/testdata/rails_shortcuts/assets.rb).
const miniAssets = `
class SafeBuffer < String; def html_safe? = @html_unsafe.nil?; def html_safe = self; end
class String; def html_safe? = false; def html_safe = ActiveSupport::SafeBuffer.new(self); end
module ActiveSupport; SafeBuffer = ::SafeBuffer; end
class Options < Hash; def initialize(parent = nil) = (@parent = parent; super() { |h, k| @parent && @parent[k] }); def method_missing(n, *) = self[n]; def respond_to_missing?(*) = true; end
module Rails; class << self; def application = @application; attr_writer :application; end; end
class App; attr_accessor :assets, :importmap; end
module ActionView
  module VERSION; MAJOR = 8; MINOR = 1; end
  module Helpers
    module OutputSafetyHelper; def safe_join(a, s) = a.join(s).html_safe; end
    module TagHelper
      class TagBuilder
        def tag_options(o, e = true) = o.map { |k, v| " #{k}=\"#{v}\"" }.join
        def tag_option(*) = nil; def tag_string(*) = nil; def content_tag_string(*) = nil; def self_closing_tag_string(*) = nil
      end
      def tag_builder = @tb ||= TagBuilder.new
      def tag(n, o = {}) = ($ruby += 1; "<#{n}#{o.map { |k, v| " #{k}=\"#{v}\"" }.join}>".html_safe)
    end
    module AssetUrlHelper
      def compute_asset_extname(s, o = {}) = o[:type] == :stylesheet ? ".css" : nil
      def compute_asset_path(s, o = {}) = "/plain/#{s}"
      alias public_compute_asset_path compute_asset_path
      def compute_asset_host(s, o = {}) = o[:host] || config.asset_host
      def asset_path(s, o = {}) = (raise ArgumentError, "nil" if s.nil?; "#{compute_asset_host(s, o)}#{config.relative_url_root}#{compute_asset_path("#{s}#{compute_asset_extname(s, o)}", o)}")
      alias path_to_asset asset_path
      def stylesheet_path(s, o = {}) = path_to_asset(s, { type: :stylesheet }.merge(o)); alias path_to_stylesheet stylesheet_path
      def image_path(s, o = {}) = path_to_asset(s, o); alias path_to_image image_path
    end
    module AssetTagHelper
      class << self; attr_accessor :image_loading, :image_decoding, :preload_links_header, :apply_stylesheet_media_default, :auto_include_nonce_for_styles; end
      %i[image_loading image_decoding preload_links_header apply_stylesheet_media_default auto_include_nonce_for_styles].each { |n| define_method(n) { AssetTagHelper.send(n) } }
      def check_for_image_tag_errors(o) = nil; def extract_dimensions(s) = [s, s]
      def resolve_asset_source(t, s, p) = path_to_asset(s, type: t.to_sym)
      def image_tag(s, o = {}) = (o = o.dup; o[:src] = resolve_asset_source("image", s, nil); o[:loading] ||= image_loading if image_loading; tag("img", o))
      def send_preload_links_header(l) = (h = +response.headers["link"].to_s; l.each { |x| h << "," unless h.empty?; h << x }; response.headers["link"] = h)
      def stylesheet_link_tag(*s)
        o = s.last.is_a?(Hash) ? s.pop : {}; l = []
        t = s.map { |x| p = path_to_stylesheet(x, o); l << p; tag("link", o.merge(href: p, nonce: auto_include_nonce_for_styles)) }.join("\n").html_safe
        send_preload_links_header(l) if preload_links_header; t
      end
    end
  end
end
module Propshaft
  module Resolver; class Static
    def initialize(v) = (@v = v; @logical_paths_by_content_type = {}; @knows_app_assets = true); def resolve(s) = s == "gone" ? nil : "/assets/#{s}-#{@v}"; def all = ["a", "b"]; end
  class Dynamic; def resolve(s) = "/dyn/#{s}-#{$dyn += 1}"; def all = ["d#{$dyn += 1}"]; end; end
  class Assembly; def initialize(r) = @resolver = r; attr_reader :resolver; def load_path = @load_path; end
  module Helper
    def compute_asset_path(s, o = {}) = Rails.application.assets.resolver.resolve(s) || raise("missing #{s}")
    def stylesheet_link_tag(*s) = (o = s.last.is_a?(Hash) ? s.pop : {}; s = Rails.application.assets.resolver.all if s.first == :app; super(*s, o))
  end
end
module Importmap
  class Map; attr_reader :cache; def initialize(j) = @cache = { "json" => j, "application" => { "/x.js" => 1 } }; def to_json(**) = @cache["json"]; def pin(j) = @cache.replace("json" => j, "application" => {}); end
  module ImportmapTagsHelper
    def javascript_importmap_tags(e = "application") = safe_join([javascript_inline_importmap_tag, javascript_import_module_tag(e), javascript_importmap_module_preload_tags], "\n")
    def javascript_inline_importmap_tag = tag("script", { j: Rails.application.importmap.to_json, nonce: request&.content_security_policy_nonce })
    def javascript_import_module_tag(e) = tag("module", { e: e }); def javascript_importmap_module_preload_tags = tag("l", { k: Rails.application.importmap.cache["application"] })
  end
end
class Request; def content_security_policy_nonce = $nonce; def get_header(n) = $hints; end
class Response; attr_reader :headers; def initialize = @headers = {}; def sending? = $sending; end
class View
  include Propshaft::Helper, Importmap::ImportmapTagsHelper, ActionView::Helpers::AssetTagHelper, ActionView::Helpers::AssetUrlHelper, ActionView::Helpers::TagHelper, ActionView::Helpers::OutputSafetyHelper
  attr_reader :config, :request, :response
  def initialize(c = $config) = (@config = Options.new(c); @request = Request.new; @response = Response.new)
end
$ruby = 0; $dyn = 0; $config = Options.new(Options.new)
H = ActionView::Helpers::AssetTagHelper
Rails.application = App.new; Rails.application.assets = Propshaft::Assembly.new(Propshaft::Resolver::Static.new(1)); Rails.application.importmap = Importmap::Map.new("{1}")
def try = (x = yield; "#{x.class} #{x} #{x.frozen?} #{x.html_safe?}") rescue "#{$!.class} #{$!.message}"
OUT = []
def round(n = 4, c = View)
  n.times do
    v = c.new
    OUT << try { v.image_tag("x.svg") } << try { v.image_tag("x.svg", class: "a", aria: { h: [1, nil, :s] }, size: 2) } << try { v.image_tag("gone") } << try { v.image_tag("x.svg", { alt: "<".html_safe }) } << try { v.image_tag("x.svg", alt: "<") } << try { v.image_tag("x.svg", alt: 1.5) }
    OUT << try { v.asset_path("x") } << try { v.asset_path(nil) } << try { v.asset_path("x", host: "h") } << try { v.path_to_asset("x") << "!" }
    OUT << try { v.stylesheet_link_tag("a") } << v.response.headers.inspect << try { v.stylesheet_link_tag("a", "b", media: "m") } << v.response.headers.inspect << try { v.stylesheet_link_tag(:app) } << v.response.headers.inspect << try { v.stylesheet_link_tag("a", "b", "c") }
    OUT << try { v.javascript_importmap_tags } << try { v.javascript_importmap_tags("other") } << try { v.javascript_importmap_tags("application") << "x" }
  end
end
round(8); H.preload_links_header = true; round; H.image_loading = "lazy"; round; H.auto_include_nonce_for_styles = "n"; round; H.auto_include_nonce_for_styles = nil
$nonce = "x"; round; $nonce = nil; $hints = 1; round; $hints = nil; $sending = true; round; $sending = false
Rails.application.assets = Propshaft::Assembly.new(Propshaft::Resolver::Static.new(2)); round; Rails.application.assets = Propshaft::Assembly.new(Propshaft::Resolver::Dynamic.new); round; Rails.application.assets = Propshaft::Assembly.new(Propshaft::Resolver::Static.new(3)); round
Rails.application.importmap.pin("{2}"); round; Rails.application.importmap = Importmap::Map.new("{3}"); round
$config[:asset_host] = "https://cdn"; round; $config[:asset_host] = "https://cdn%d"; round; $config[:asset_host] = "cdn"; round; $config[:asset_host] = nil; $config[:relative_url_root] = "/r"; round; $config.delete(:relative_url_root); round
class Own < View; def compute_asset_host(*) = "own"; end; round(4, Own)
60.times { |i| OUT << try { View.new.image_tag("x", alt: "#{i % 20}") } }
H.module_eval { def image_tag(*) = "patched" }; round
RUBY_TAGS = $ruby
OUT.join("\n")
`

func TestAssetParity(t *testing.T) {
	withRailsParts(t, map[string]railsparts.Variant{railsparts.Assets: 0, railsparts.Propshaft: 0, railsparts.Importmap: 0})
	hits, differ := assetCounts.hits.Load(), assetCounts.differ.Load()
	ruby, fast := runIdiomParity(t, miniAssets)
	sameLines(t, ruby, fast)
	if n := assetCounts.hits.Load() - hits; n < 300 {
		t.Errorf("only %d answers were remembered", n)
	}
	// ORUBY_ASSETS_CHECK: each answer compared with Ruby's
	assetCheckAll = true
	defer func() { assetCheckAll = false }()
	ruby, fast = runIdiomParity(t, miniAssets)
	sameLines(t, ruby, fast)
	if n := assetCounts.differ.Load() - differ; n != 0 {
		t.Errorf("%d answers differ from Ruby's", n)
	}
}

// TestAssetMemoryBounded: tags that never come again are not kept, and
// those that do are forgotten when there are too many; the texts outlive
// collections of both generations.
func TestAssetMemoryBounded(t *testing.T) {
	withRailsParts(t, map[string]railsparts.Variant{railsparts.Assets: 0, railsparts.Propshaft: 0})
	mrb := Open()
	defer mrb.Close()
	// (without its end, which patches a helper)
	src, _, _ := strings.Cut(miniAssets, "H.module_eval")
	if _, err := mrb.LoadIrepBytes(compile(t, src, false)); err != nil {
		t.Fatal(err)
	}
	mrb.asset.forget()
	run := func(src string) string {
		v, err := mrb.LoadIrepBytes(compile(t, src, false))
		if err != nil {
			t.Fatal(err)
		}
		return mrb.String(v)
	}
	run(`$v = View.new; 3000.times { |i| $v.asset_path("once#{i}") }; nil`)
	if n := len(mrb.asset.memos); n > 10 {
		t.Errorf("%d answers kept of calls seen once", n)
	}
	run(fmt.Sprintf(`2.times { %d.times { |i| $v.asset_path("twice#{i}") } }; nil`, assetMaxMemos+500))
	if n := len(mrb.asset.memos); n == 0 || n > assetMaxMemos || len(mrb.asset.roots) > 2*assetMaxMemos {
		t.Errorf("%d answers, %d roots kept", n, len(mrb.asset.roots))
	}
	if got := run(`def go = $v.asset_path("kept"); 4.times { go }; 20.times { Array.new(5000) { |i| "junk#{i}" }; GC.start }; go`); got != "/assets/kept-3" {
		t.Errorf("after collections: %q", got)
	}
}
