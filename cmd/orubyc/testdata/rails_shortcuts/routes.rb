# Named route helpers, *_path and *_url, over routes Rails draws: arguments
# and options of all sorts, hosts from the request, the call and the settings,
# with Rails' short way and without (pure/url_fast.go).
require "action_dispatch"
require "action_controller"
LINES = []
def show(l) = LINES << "#{l} #{begin; r = yield; "#{r.inspect} #{r.encoding if r.is_a?(String)}"; rescue => e; "#{e.class}: #{e.message}"; end}"
SET = ActionDispatch::Routing::RouteSet.new
SET.draw do
  root to: "a#b"
  resources(:posts) { resources :notes }
  scope("(:locale)", locale: /en|sr/) { resources :people; get "about", to: "x#y" }
  get "f/*path", to: "f#g", as: :file
  get "d/:a(/:b(/:c))", to: "d#e", as: :deep
  get "v/:id", to: "v#v", as: :ver, constraints: { id: /\d+/ }
  get "df/:x", to: "q#w", as: :dfl, defaults: { x: "9", format: "json" }
  get "ž/:id", to: "v#z", as: :zed
  direct(:home) { "https://direct.example/x" }
end
class View
  attr_accessor :url_options, :fast
  include SET.url_helpers
  def initialize(o, fast) = (@url_options = o.freeze; @fast = fast)
  def optimize_routes_generation? = fast
  def default_url_options = {}
end
RECORD = Struct.new(:id) { def to_param = id&.to_s }
BASE = { host: "h.com", port: nil, protocol: "http://", script_name: "", _recall: { controller: "a", action: "b" }.freeze }
CALLS = [[:root], [:posts], [:post, 1], [:post, RECORD.new(5)], [:post, RECORD.new(nil)], [:post, "a b/ć"], [:post, nil], [:post, ""], [:post], [:post, 1, 2], [:edit_post, 7], [:post_notes, 1], [:post_note, 1, 2],
  [:people], [:people, "sr"], [:person, "en", 3], [:person, 3], [:about, "xx"], [:file, "a/b c"], [:file, %w[a b]], [:deep, 1], [:deep, 1, 2], [:deep, 1, 2, 3], [:ver, "x"], [:ver, 12], [:dfl], [:dfl, 9], [:dfl, 8], [:zed, 1], [:home]]
OPTS = [nil, {}, { page: 1 }, { q: "a b&c", z: nil }, { b: "" }, { c: " " }, { locale: "" }, { locale: "sr" }, { locale: "en", id: 4 }, { format: :json }, { format: "" }, { anchor: "x y" }, { page: [1, 2] }, { f: { a: 1 } }, { trailing_slash: true }, { trailing_slash: true, page: 2 }, { only_path: false }, { only_path: true }, { id: 3 }, { script_name: "/app" }, { params: { a: 1, b: nil } }, { host: "z.com" }, { b: 2 }, { a: 1, c: 3 }, { user: "u", password: "p w" }, { protocol: "https" }, { port: 81 }, { subdomain: "www" }, { domain: "d.org" }]
views = [true, false].map { |k| View.new(BASE, k) }
3.times { views.each { |v| CALLS.each { |n, *a| %w[path url].each { |k| OPTS.each { |o| show([n, k, a, o].inspect) { o ? v.send(:"#{n}_#{k}", *a, **o) : v.send(:"#{n}_#{k}", *a) } } } } } }

URL = ActionDispatch::Http::URL
hosts = ["ex.com", "a.b.ex.com", "ex.com:81", "127.0.0.1", "127.0.0.1:3000", "[::1]", "[::1]:3000", "https://in.com", "https://in.com:444", "h/x", "h/posts", "h?q", "h#f", "h\\x", "h\nx", "ex.com".b, "žš.rs", "žš.rs".b, "", " ", nil, :sym, 5]
protocols = [:none, nil, "http://", "https://", "https", "https:", "//", false, "ftp", "a/b", "x\nhttp://", "://", "", :http]
ports = [:none, nil, 80, 443, 3000, "81", "443", "", "8/x", false]
hosts_of = lambda do |some_hosts, more|
  some_hosts.each do |h|
    protocols.each do |p|
      ports.each do |n|
        o = BASE.merge(host: h, protocol: p, port: n, **more).reject { |_, v| v == :none }
        2.times { |i| v = View.new(o, i == 0); show([o.except(:_recall), i].inspect) { v.post_url(3) } }
      end
    end
  end
end
2.times { hosts_of.(hosts, {}) }
[{ subdomain: "w" }, { subdomain: false }, { subdomain: nil }, { domain: "d.org" }, { domain: "d.org", subdomain: :s }, { tld_length: 2, subdomain: "w" }, { subdomain: "a/b" }, { domain: "" }, { user: "u", password: "p" }].each { |m| 2.times { hosts_of.(["a.b.ex.com", "127.0.0.1:3000", "one"], m) } }
# the settings the host falls back to
some = lambda do |l|
  v = View.new({ host: "a.b.c.ex.com", script_name: "" }, false)
  w = View.new({ host: "a.b.c.ex.com", script_name: "/app", protocol: "https" }, true)
  3.times { [v, w].each { |x| show(l) { x.post_url(1) }; show(l) { x.post_url(1, subdomain: "q") }; show(l) { x.posts_url(domain: "z.z", page: 2) } } }
end
some.(:plain)
URL.secure_protocol = true; some.(:secure)
URL.tld_length = 2; some.(:tld)
old = URL.domain_extractor
URL.domain_extractor = Module.new { def self.domain_from(h, n) = ($n = $n.to_i + 1; "own#{$n}"); def self.subdomains_from(h, n) = ["s"] }; some.(:own)
URL.domain_extractor = old; URL.tld_length = 1; URL.secure_protocol = false; some.(:plain)
2.times { 400.times { |i| show(i) { View.new(BASE.merge(host: "h#{i}.com"), i.even?).post_url(i) } } }
# the route set's own default options
SET.default_url_options = { host: "set.com", port: 8080, protocol: "https" }
3.times { [true, false].each { |k| v = View.new({ script_name: "" }, k); show(:set) { v.post_url(1) }; show(:set) { v.post_url(1, page: 1) }; show(:set) { v.post_path(1) }; show(:mod) { SET.url_helpers.post_url(4) } } }
SET.default_url_options = { host: "set.com", locale: "sr" }
3.times { [true, false].each { |k| v = View.new({ script_name: "" }, k); show(:loc) { v.person_url(1) }; show(:loc) { v.post_url(1) }; show(:loc) { v.person_path("en", 1) } } }
SET.default_url_options = {}
# results are new Strings
v = views[0]; v.post_url(1) << "/changed"; v.post_path(1) << "/changed"; show(:own) { v.post_url(1) }; show(:own) { v.post_path(1) }
# a request's own hosts
app = lambda do |env|
  req = ActionDispatch::Request.new(Rack::MockRequest.env_for("/", env).transform_values { |x| x.is_a?(String) ? x.b : x })
  { host: req.host, port: req.optional_port, protocol: req.protocol, script_name: "", _recall: {} }
end
3.times { [{}, { "HTTP_HOST" => "chat.example.com" }, { "HTTP_HOST" => "chat.example.com:3000" }, { "HTTP_HOST" => "c.com", "HTTPS" => "on" }, { "HTTP_HOST" => "evil/x" }, { "HTTP_HOST" => "c.com", "HTTP_X_FORWARDED_HOST" => "f.com, g.com:81" }].each { |e| [true, false].each { |k| show(e) { View.new(app.(e), k).post_url(2) } } } }
# an application's own rule
class << URL; def normalize_port(*) = 9; end
some.(:patched)
puts LINES
