# Asset and importmap tags, called again and again while what they depend on
# changes (pure/asset_fast.go).
require "action_view"; require "action_controller"; require "action_dispatch"; require "tmpdir"; require "json"; require "fileutils"; require "logger"
G = ENV.fetch("RAILS_GEMS_DIR"); gem_dir = ->(n) { Dir["#{G}/#{n}-*"].sort.last }
$LOAD_PATH << "#{gem_dir.("importmap-rails")}/lib" << "#{gem_dir.("propshaft")}/lib"
require "propshaft"; require "active_support/ordered_options"
module Importmap; end
require "importmap/map"; require "#{gem_dir.("importmap-rails")}/app/helpers/importmap/importmap_tags_helper"
DIR = Dir.mktmpdir; at_exit { FileUtils.rm_rf(DIR) }
%w[a.css b.css lib/c.css].each { |f| FileUtils.mkdir_p(File.dirname("#{DIR}/app/assets/#{f}")); File.write("#{DIR}/app/assets/#{f}", "x{}") }
def manifest(v) = { "a.css" => "a-#{v}.css", "b.css" => "b-#{v}.css", "lib/c.css" => "lib/c-#{v}.css", "x.svg" => "x-#{v}.svg", "y z.png" => "y z-#{v}.png", "q\"<.png" => "q\"<-#{v}.png", "application.js" => "application-#{v}.js", "ctl/one.js" => "ctl/one-#{v}.js" }
def assembly(v, man = true)
  out = Pathname.new("#{DIR}/public/assets#{v}"); FileUtils.mkdir_p(out); m = out.join(".manifest.json")
  man ? File.write(m, JSON.generate(manifest(v))) : FileUtils.rm_f(m)
  c = ActiveSupport::OrderedOptions.new; c.paths = [Pathname.new("#{DIR}/app/assets")]; c.app_paths = ["#{DIR}/app/assets"]; c.prefix = "/assets"; c.manifest_path = m; c.output_path = out; c.version = "1"; c.compilers = []
  Propshaft::Assembly.new(c)
end
class App; attr_accessor :assets, :importmap, :config; end
module Rails; class << self; attr_writer :application; def application = @application; def root = Pathname.new(DIR); def logger = Logger.new(nil); def env = "production".inquiry; end; end
Propshaft.logger = Logger.new(nil)
A = Rails.application = App.new
A.assets = assembly(1); A.config = ActiveSupport::OrderedOptions.new; A.config.importmap = ActiveSupport::OrderedOptions.new; A.config.importmap.rescuable_asset_errors = [Propshaft::MissingAssetError]
def newmap(*extra) = Importmap::Map.new.tap { |m| m.pin("application"); m.pin("ctl/one", preload: false); m.pin("far", to: "https://cdn.example/far.js"); extra.each { |e| m.pin(e, to: "ctl/one.js") } }
A.importmap = newmap
ActionView::Base.include Propshaft::Helper, Importmap::ImportmapTagsHelper
V0 = ActionView::Base.with_empty_template_cache
class Ctl < ActionController::Base; end
$nonce = nil
def request(env = {}) = ActionDispatch::Request.new(Rack::MockRequest.env_for("http://app.test/x").merge(env)).tap { |r| r.define_singleton_method(:content_security_policy_nonce) { $nonce } }
def view(cls = V0, req: {}, res: true)
  c = Ctl.new; r = request(req); c.set_request!(r); c.set_response!(ActionDispatch::Response.new) if res
  [cls.new(ActionView::LookupContext.new([]), {}, c), c]
end
def bare = V0.empty
LINES = []
def val(v) = "#{v.class}:#{v.inspect}:#{v.encoding}:#{v.frozen?}#{v.respond_to?(:html_safe?) && v.html_safe?}"
def show(l) = LINES << "#{l} #{begin; x = yield; String === x ? val(x) : x.inspect; rescue => e; "#{e.class}: #{e.message[0, 200]}"; end}"
opts = { class: "k", size: 20, aria: { hidden: "true" } }
TAGS = {
  i1: ->(v) { v.image_tag("x.svg") }, i2: ->(v) { v.image_tag("x.svg", class: "a", size: 24, aria: { hidden: "true" }) }, i3: ->(v) { v.image_tag("x.svg", aria: { hidden: true }, data: { a: 1, b: nil, c: "q\"<&", d: [1, "x"] }) },
  i4: ->(v) { v.image_tag("x.svg", opts) }, i5: ->(v) { v.image_tag(:"x.svg", alt: "B\u00f6b <b>", width: 1, height: 2) }, i6: ->(v) { v.image_tag("x.svg", "class" => "s", "data-x" => "y", hidden: true, title: nil) },
  i7: ->(v) { v.image_tag("none.png") }, i8: ->(v) { v.image_tag("x.svg", size: 1, width: 2) }, i9: ->(v) { v.image_tag("/abs.png", alt: "") }, i10: ->(v) { v.image_tag("https://h/x.png?a=1&b=2", loading: "lazy") }, i11: ->(v) { v.image_tag("x.svg?v=1#f", srcset: { "x.svg" => "2x", "y z.png" => "3x" }) },
  i12: ->(v) { v.image_tag("x.svg", skip_pipeline: true) }, i13: ->(v) { v.image_tag("x.svg", class: ["a", nil, { b: true, c: false }], alt: "z".html_safe) }, i14: ->(v) { v.image_tag("x.svg", alt: "&amp;".html_safe) }, i15: ->(v) { v.image_tag("x.svg", alt: "&amp;") }, i16: ->(v) { v.image_tag("q\"<.png", style: "a:b", size: "3x4") }, i17: ->(v) { v.image_tag(nil) }, i18: ->(v) { v.image_tag("x.svg", data: { t: 1.5, r: 1..2 }) }, i19: ->(v) { v.image_tag("", alt: "e") },
  i20: ->(v) { v.image_tag("y z.png".encode("ISO-8859-1"), alt: "\xe9".b.force_encoding("ISO-8859-1")) }, i21: ->(v) { s = v.image_tag("x.svg"); s << "<i>"; [s, v.image_tag("x.svg")] }, i22: ->(v) { o = { alt: +"m" }; r = [v.image_tag("x.svg", **o)]; o[:alt] << "n"; r << v.image_tag("x.svg", **o) },
  p1: ->(v) { v.asset_path("x.svg") }, p2: ->(v) { v.asset_path("x.svg?y=1") }, p3: ->(v) { v.asset_path("a", type: :stylesheet) }, p4: ->(v) { v.path_to_asset("x.svg", protocol: :request) }, p5: ->(v) { v.asset_url("x.svg") }, p6: ->(v) { v.asset_path("x.svg", host: "cdn.q") }, p7: ->(v) { v.asset_path("//h/x") }, p8: ->(v) { v.asset_path(" ") }, p9: ->(v) { v.asset_path(nil) }, p10: ->(v) { v.image_path("x.svg") }, p11: ->(v) { v.asset_path("a", type: :stylesheet, extname: false) }, p12: ->(v) { a = v.asset_path("x.svg"); a << "!"; [a, v.asset_path("x.svg")] }, p13: ->(v) { v.asset_path("a", extname: ".css") }, p14: ->(v) { s = "data:x"; v.asset_path(s).equal?(s) },
  s1: ->(v) { v.stylesheet_link_tag("a") }, s2: ->(v) { v.stylesheet_link_tag("a", "b", "data-turbo-track": "reload") }, s3: ->(v) { v.stylesheet_link_tag(:app, "data-turbo-track": "reload") }, s4: ->(v) { v.stylesheet_link_tag(:all, media: "print") }, s5: ->(v) { v.stylesheet_link_tag("a", "a", "lib/c") }, s6: ->(v) { v.stylesheet_link_tag("a", integrity: true) }, s7: ->(v) { v.stylesheet_link_tag("a", nonce: true) }, s8: ->(v) { v.stylesheet_link_tag("a", preload_links_header: false) }, s9: ->(v) { v.stylesheet_link_tag("a", preload_links_header: true, nopush: false, crossorigin: true) }, s10: ->(v) { v.stylesheet_link_tag("gone") }, s11: ->(v) { v.stylesheet_link_tag }, s12: ->(v) { v.stylesheet_link_tag("https://h/s.css", host: "h2", protocol: "ftp") }, s13: ->(v) { v.stylesheet_link_tag("a", { "media" => "all" }) },
  m1: ->(v) { v.javascript_importmap_tags }, m2: ->(v) { v.javascript_importmap_tags("application") }, m3: ->(v) { v.javascript_importmap_tags("other") }, m4: ->(v) { v.javascript_importmap_tags("application", importmap: newmap("zz")) }, m5: ->(v) { v.javascript_importmap_tags(["application", "b"]) },
  t1: ->(v) { v.tag.div("a<b", class: ["x", { y: true }], data: { k_v: 1, n: nil, h: { "a" => 1 } }, hidden: "until-found", "x<y" => "z") }, t2: ->(v) { v.content_tag(:p, "x", { hidden: true, disabled: false, title: :sym, foo: { bar: 1 }, aria: { l: ["a", { b: true }], m: [] } }) }, t3: ->(v) { v.tag.input(type: "text", value: "'\"<>&", required: true) }, t4: ->(v) { v.tag("br", { "a" => "b" }, true) }
}
def round(tag, n = 4, only = nil, cls: V0, **o)
  n.times do |i|
    v, c = view(cls, **o)
    yield v, c if block_given?
    TAGS.each do |k, f|
      next if only && !k.to_s.match?(only)
      show("#{tag} #{i} #{k}") { f.call(v) }
      LINES << "  link #{c.response.headers["link"].inspect} #{c.response.headers["link"].frozen?}" if k.to_s.start_with?("s") && c.response
    end
  end
end
T = ActionView::Helpers::AssetTagHelper
round("plain"); round("no response", 3, /s/, res: false); 3.times { v = bare; TAGS.each { |k, f| next if k.to_s.start_with?("m"); show("bare #{k}") { f.call(v) } } }
T.preload_links_header = true; round("preload", 4, /s/); round("link set", 3, /s/) { |v, c| c.response.headers["link"] = +"<before>" }; round("link full", 3, /s/) { |v, c| c.response.headers["link"] = "x" * 980 }
hints = []; round("hints", 3, /s[123]/, req: { "rack.early_hints" => ->(h) { hints << h } }); LINES << hints.inspect
round("sent", 3, /s[123]/) { |v, c| c.response.instance_variable_set(:@sending, true) }
T.apply_stylesheet_media_default = true; round("media", 3, /s/); T.apply_stylesheet_media_default = false; T.image_loading = "lazy"; round("lazy", 3, /i[1-9]$/); T.image_decoding = "async"; round("decoding", 3, /i[1-9]$/); T.image_loading = T.image_decoding = nil
T.auto_include_nonce_for_styles = true; round("auto nonce", 3, /s/); T.auto_include_nonce_for_styles = false
$nonce = "n1"; round("nonce", 3, /m|s7/); $nonce = nil; round("no nonce", 3, /m/); T.preload_links_header = nil
A.assets = assembly(2); round("new assets", 3); A.assets = assembly(3, false); round("dynamic", 3, /s|i[1-3]$|p1$/); A.assets = assembly(2); round("static again", 3)
A.importmap = newmap("more"); round("new map", 3, /m/); A.importmap.pin("late", to: "ctl/one.js"); round("late pin", 3, /m/); A.importmap.enable_integrity! if A.importmap.respond_to?(:enable_integrity!); round("integrity", 3, /m/)
%w[https://cdn.test //cdn.test cdn.test https://c%d.test HTTP://UP.test http://u@h/p/].each { |h| round("host #{h}", 3, /i[12]$|p|s[12]|m1/) { |v, _| v.config.asset_host = h } }
round("host proc", 3, /i1|p[1-6]$/) { |v, _| $n = 0; v.config.asset_host = ->(s) { "h#{$n += 1}.test" } }; round("root", 3, /i[19]|p|s2/) { |v, _| v.config.relative_url_root = "/sub" }
Ctl.config.asset_host = "https://ctl.test"; round("controller host", 3, /i1$|p1$/); Ctl.config.asset_host = nil; round("host nil", 3, /i1$|p1$/); round("default protocol", 3, /i1$|p1$/) { |v, _| v.config.asset_host = "h.test"; v.config.default_asset_host_protocol = :relative }
module Own; def compute_asset_host(*) = "https://own.test"; end
class Mine < V0; include Own; end
class Mine2 < V0; def image_tag(s, **o) = "mine ".html_safe + super; end
class Mine3 < V0; def asset_path(s, o = {}) = "/mine#{super}"; def tag(*a, **k) = a.empty? ? super : "T".html_safe; end
[Mine, Mine2, Mine3].each { |c| round(c.name, 3, /i[1-5]$|p1$|s[123]$|m1|t/, cls: c) }
500.times { |i| v, = $v ||= view; show("many") { v.image_tag("x.svg", alt: "u#{i % 120}", data: { n: i % 120 }) } }
late = view; 4.times { show("before") { late[0].image_tag("x.svg") } }; V0.class_eval { def compute_asset_path(p, o = {}) = "/late/#{p}" }; 3.times { show("late") { late[0].image_tag("x.svg") } }; V0.send(:remove_method, :compute_asset_path); 3.times { show("gone") { late[0].image_tag("x.svg") } }
ActionView::Base.class_eval { def compute_asset_extname(*) = ".base" }; 3.times { show("base") { late[0].image_tag("x.svg") } }; ActionView::Base.send(:remove_method, :compute_asset_extname); 3.times { show("base gone") { late[0].image_tag("x.svg") } }
T.module_eval { def image_tag(s, o = {}) = "patched" }; round("patched", 3, /i[12]$|s1$/)
puts LINES.map { |l| l.gsub(DIR, "DIR") }
