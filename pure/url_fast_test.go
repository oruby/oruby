package pure

import (
	"strings"
	"testing"
)

// miniRoutes is the part of Rails 8.1's named route helpers that url_fast.go
// stands in for, as Rails writes it; requirements and escaping go without
// Regexp, which pure's core does not have.
const miniRoutes = `
class Object; def to_param = to_s; end
class NilClass; def to_param = self; end
class TrueClass; def to_param = self; def present? = true; end
class FalseClass; def to_param = self; def present? = false; end
module Kernel; def mattr(n, v) = (instance_variable_set("@#{n}", v); singleton_class.attr_accessor(n)); end
class String; def blank? = strip.empty?; def present? = !blank?; end
class NilClass; def present? = false; end
class Symbol; def present? = true; end
class Integer; def present? = true; end
class Array; def to_param = map(&:to_param).join("/"); end
def cgi(s) = s.to_s.bytes.map { |b| c = b.chr; b < 128 && (c =~ nil; ("a".."z") === c || ("A".."Z") === c || ("0".."9") === c || "-._~".include?(c)) ? c : b == 32 ? "+" : "%" + b.to_s(16).upcase.rjust(2, "0") }.join
def to_q(k, v) = v.is_a?(Array) ? v.map { |x| to_q("#{k}[]", x) }.join("&") : "#{cgi(k)}=#{cgi(v.to_param)}"
module ActionPack; module VERSION; MAJOR = 8; MINOR = 1; end; end
class UrlGenerationError < StandardError; end
module ActionDispatch
  module Http
    module URL
      # without Regexp, as Rails 8.2 does for plain hosts
      module DomainExtractor
        extend self
        def domain_from(host, tld_length) = host.split(".").last(1 + tld_length).join(".")
        def subdomains_from(host, tld_length) = host.split(".")[0..-(tld_length + 2)]
      end
      mattr :secure_protocol, false
      mattr :tld_length, 1
      mattr :domain_extractor, DomainExtractor
      class << self
        def url_for(options) = ($ruby_urls += 1; options[:only_path] ? path_for(options) : full_url_for(options))
        def full_url_for(options)
          host, protocol, port = options[:host], options[:protocol], options[:port]
          raise ArgumentError, "Missing host to link to!" unless host
          build_host_url(host, port, protocol, options, path_for(options))
        end
        private def build_host_url(host, port, protocol, options, path)
          if (i = host.index("://"))
            from_host = host[0, i + 3] if protocol.nil?
            host = host[i + 3..]
          end
          if (i = host.index(":"))
            port = host[i + 1..] unless options.key?(:port)
            host = host[0, i]
          elsif !options.key?(:port)
            port = nil
          end
          result = from_host || normalize_protocol(protocol).dup
          port = nil if port && port.to_i == (result == "https://" ? 443 : 80) && result != "//"
          result << "#{cgi(options[:user])}:#{cgi(options[:password])}@" if options[:user] && options[:password]
          result << normalize_host(host, options)
          result << ":" << port.to_s if port
          result.concat path
        end
        private def normalize_protocol(protocol)
          case protocol
          when nil then secure_protocol ? "https://" : "http://"
          when false, "//" then "//"
          when String then protocol.split(":")[0] + "://"
          else raise ArgumentError, "Invalid :protocol option: #{protocol.inspect}"
          end
        end
        private def normalize_host(given, options)
          tld_length = options[:tld_length] || self.tld_length
          subdomain  = options.fetch :subdomain, true
          domain     = options[:domain]
          return given if subdomain == true && domain.nil?
          host = +""
          if subdomain == true
            host << domain_extractor.subdomains_from(given, tld_length).join(".")
          elsif subdomain
            host << subdomain.to_param
          end
          host << "." unless host.empty?
          host << (domain || domain_extractor.domain_from(given, tld_length))
        end
        def path_for(options)
          path = options[:script_name].to_s.chomp("/")
          path << options[:path] if options.key?(:path)
          path = +"/" if options[:trailing_slash] && path.blank?
          add_params(path, options[:params]) if options.key?(:params)
          path << "##{options[:anchor].to_param}" if options[:anchor]
          path
        end
        private def add_params(path, params)
          params = { params: params } unless params.is_a?(Hash)
          params = params.reject { |_, v| v.to_param.nil? }
          query = params.map { |k, v| to_q(k, v) }.sort.join("&")
          path << "?#{query}" unless query.empty?
        end
      end
    end
  end
  module Journey
    class Router
      class Utils
        class UriEncoder
          def escape(s, extra)
            s.bytes.map { |b| c = b.chr; b < 128 && (("a".."z") === c || ("A".."Z") === c || ("0".."9") === c || extra.include?(c)) ? c : "%" + b.to_s(16).upcase.rjust(2, "0") }.join
          end
        end
        ENCODER = UriEncoder.new
        def self.escape_path(s) = ENCODER.escape(s.to_s, "-._~!$&'()*+,;=:@/")
        def self.escape_segment(s) = ENCODER.escape(s.to_s, "-._~!$&'()*+,;=:@")
      end
    end
    class Format
      ESCAPE_PATH    = ->(value) { Router::Utils.escape_path(value) }
      ESCAPE_SEGMENT = ->(value) { Router::Utils.escape_segment(value) }
      Parameter = Struct.new(:name, :escaper) do
        def escape(value) = escaper.call(value)
      end
      def self.required_path(symbol) = Parameter.new(symbol, ESCAPE_PATH)
      def self.required_segment(symbol) = Parameter.new(symbol, ESCAPE_SEGMENT)
      def initialize(parts)
        @parts, @children, @parameters = parts, [], []
        parts.each_with_index do |object, i|
          case object
          when Format then @children << i
          when Parameter then @parameters << i
          end
        end
      end
      def evaluate(hash)
        parts = @parts.dup
        @parameters.each do |index|
          param = parts[index]
          value = hash[param.name]
          return "" if value.nil?
          parts[index] = param.escape value
        end
        @children.each { |index| parts[index] = parts[index].evaluate(hash) }
        parts.join
      end
    end
    class Pattern
      attr_reader :requirements_for_missing_keys_check
      def initialize(tests) = @requirements_for_missing_keys_check = tests
    end
    class Route
      attr_reader :path, :parts, :required_parts, :defaults, :scope_options, :name
      alias segment_keys parts
      def initialize(name, format, parts, required, defaults, tests, scope)
        @name, @path_formatter, @parts, @required_parts = name, format, parts, required
        @defaults, @path, @scope_options = defaults, Pattern.new(tests), scope
      end
      def format(options) = @path_formatter.evaluate(options)
      def dispatcher? = true
    end
    class Formatter
      attr_reader :routes
      def initialize(routes) = @routes = routes
      class RouteWithParams
        attr_reader :params
        def initialize(route, parameterized_parts, params)
          @route, @parameterized_parts, @params = route, parameterized_parts, params
        end
        def path(_) = @route.format(@parameterized_parts)
      end
      def generate(name, options, path_parameters)
        original_options = options.dup
        path_params = options.delete(:path_params)
        if path_params.is_a?(Hash)
          options = path_params.merge(options)
        else
          path_params = nil
          options = options.dup
        end
        route = routes.named_routes[name]
        parameterized_parts = extract_parameterized_parts(route, options, path_parameters)
        missing = missing_keys(route, parameterized_parts)
        raise UrlGenerationError, "missing #{missing}" if missing && !missing.empty?
        params = options.delete_if do |key, _|
          parameterized_parts.key?(key) || route.defaults.key?(key) ||
            (path_params&.key?(key) && !original_options.key?(key))
        end
        defaults       = route.defaults
        required_parts = route.required_parts
        parameterized_parts.delete_if do |key, value|
          value.to_s.blank? && !required_parts.include?(key)
        end
        route.parts.reverse_each do |key|
          break if defaults[key].nil? && parameterized_parts[key].present?
          next if parameterized_parts[key].to_s != defaults[key].to_s
          break if required_parts.include?(key)
          parameterized_parts.delete(key)
        end
        RouteWithParams.new(route, parameterized_parts, params)
      end
      private
      def extract_parameterized_parts(route, options, recall)
        parameterized_parts = recall.merge(options)
        keys_to_keep = route.parts.reverse.drop_while { |part|
          !(options.key?(part) || route.scope_options.key?(part)) || (options[part].nil? && recall[part].nil?)
        } | route.required_parts
        parameterized_parts.delete_if { |bad_key, _| !keys_to_keep.include?(bad_key) }
        parameterized_parts.each { |k, v| parameterized_parts[k] = k == :controller ? v : v.to_param }
        parameterized_parts.compact!
        parameterized_parts
      end
      def missing_keys(route, parts)
        tests = route.path.requirements_for_missing_keys_check
        route.required_parts.select { |key| tests[key] ? !tests[key].match?(parts[key]) : !parts[key] }
      end
    end
  end
  module Routing
    class RouteSet
      PATH    = ->(options) { ActionDispatch::Http::URL.path_for(options) }
      UNKNOWN = ->(options) { ActionDispatch::Http::URL.url_for(options) }
      RESERVED_OPTIONS = [:host, :protocol, :port, :subdomain, :domain, :tld_length,
                          :trailing_slash, :anchor, :params, :only_path, :script_name,
                          :original_script_name]
      class NamedRouteCollection
        def initialize = @routes = {}
        def []=(name, route)
          @routes[name.to_sym] = route
        end
        def [](name) = @routes[name.to_sym]
        def add(name, route)
          self[name] = route
          UrlHelper.create(route, route.defaults, name)
        end
        class UrlHelper
          def self.create(route, options, route_name)
            if route.path.requirements_for_missing_keys_check.empty?
              OptimizedUrlHelper.new(route, options, route_name)
            else
              new(route, options, route_name)
            end
          end
          attr_reader :route_name
          class OptimizedUrlHelper < UrlHelper
            attr_reader :arg_size
            def initialize(route, options, route_name)
              super
              @required_parts = @route.required_parts
              @arg_size       = @required_parts.size
            end
            def call(t, method_name, args, inner_options, url_strategy)
              if args.size == arg_size && !inner_options && optimize_routes_generation?(t)
                $ruby_short += 1
                options = t.url_options.merge @options
                path = optimized_helper(args)
                path << "/" if options[:trailing_slash] && !path.end_with?("/")
                options[:path] = path
                original_script_name = options.delete(:original_script_name)
                script_name = t._routes.find_script_name(options)
                script_name = original_script_name + script_name if original_script_name
                options[:script_name] = script_name
                url_strategy.call options
              else
                super
              end
            end
            private
            def optimized_helper(args)
              params = {}
              @arg_size.times do |i|
                value = args[i].to_param
                raise UrlGenerationError, "missing #{@required_parts[i]}" if value.nil? || value.empty?
                params[@required_parts[i]] = value
              end
              @route.format params
            end
            def optimize_routes_generation?(t) = t.send(:optimize_routes_generation?)
          end
          def initialize(route, options, route_name)
            @options      = options
            @segment_keys = route.segment_keys.uniq
            @route        = route
            @route_name   = route_name
          end
          def call(t, method_name, args, inner_options, url_strategy)
            $ruby_paths += 1
            controller_options = t.url_options
            options = controller_options.merge @options
            hash = handle_positional_args(controller_options, inner_options || {}, args, options, @segment_keys)
            t._routes.url_for(hash, route_name, url_strategy, method_name)
          end
          def handle_positional_args(controller_options, inner_options, args, result, path_params)
            if args.size > 0
              if path_params.include?(:format)
                path_params_size = path_params.size - 1
              else
                path_params_size = path_params.size
              end
              if args.size < path_params_size
                path_params -= controller_options.keys
                path_params -= (result[:path_params] || {}).merge(result).keys
              else
                path_params = path_params.dup
              end
              inner_options.each_key { |key| path_params.delete(key) }
              args.each_with_index do |arg, index|
                param = path_params[index]
                result[param] = arg if param
              end
            end
            result.merge!(inner_options)
          end
        end
      end
      class Generator
        attr_reader :options, :recall, :set, :named_route
        def initialize(named_route, options, recall, set)
          @named_route, @options, @recall, @set = named_route, options, recall, set
          if options[:controller]
            options[:action]     ||= "index"
            options[:controller]   = options[:controller].to_s
          end
          options[:action] = (options[:action] || "index").to_s if options.key?(:action)
        end
        def generate = @set.formatter.generate(named_route, options, recall)
      end
      attr_accessor :formatter, :named_routes, :default_url_options
      def initialize
        self.named_routes = NamedRouteCollection.new
        self.default_url_options = {}
        @formatter = Journey::Formatter.new self
      end
      def generate(route_name, options, recall = {}, method_name = nil) = Generator.new(route_name, options, recall, self).generate
      def find_script_name(options) = options.delete(:script_name) || "/root"
      def url_for(options, route_name = nil, url_strategy = UNKNOWN, method_name = nil, reserved = RESERVED_OPTIONS)
        options = default_url_options.merge options
        user = password = nil
        if options[:user] && options[:password]
          user     = options.delete :user
          password = options.delete :password
        end
        recall = options.delete(:_recall) { {} }
        original_script_name = options.delete(:original_script_name)
        script_name = find_script_name options
        script_name = original_script_name + script_name if original_script_name
        path_options = options.dup
        reserved.each { |ro| path_options.delete ro }
        route_with_params = generate(route_name, path_options, recall)
        path = route_with_params.path(method_name)
        path += "/" if options[:trailing_slash] && !options[:format] && !path.end_with?("/")
        params = route_with_params.params
        if options.key? :params
          if options[:params].respond_to?(:to_hash)
            params.merge! options[:params]
          else
            params[:params] = options[:params]
          end
        end
        options[:path]        = path
        options[:script_name] = script_name
        options[:params]      = params
        options[:user]        = user
        options[:password]    = password
        url_strategy.call options
      end
    end
  end
end
$ruby_paths = $ruby_short = $ruby_urls = 0
RS = ActionDispatch::Routing::RouteSet
class LazySet < RS; end
class OneOf
  def initialize(*l) = @l = l
  def match?(s) = @l.include?(s)
end
class Rec
  def initialize(p) = @p = p
  def to_param = @p
  def to_s = "rec"
end
class View
  attr_accessor :url_options, :_routes, :fast
  def optimize_routes_generation? = fast
end
F = ActionDispatch::Journey::Format
def seg(n) = F.required_segment(n)
def fmt = F.new([".", seg(:format)])
def route(set, name, format, parts, required, defaults, tests = {}, scope = {})
  set.named_routes.add(name, ActionDispatch::Journey::Route.new(name, F.new(format), parts, required, defaults, tests, scope))
end
CA = {controller: "c", action: "a"}
def helpers(set)
  [
    route(set, :root, ["/"], [], [], CA),
    route(set, "projects", ["/", "projects", fmt], [:format], [], CA),
    route(set, :project, ["/", "projects", "/", seg(:id), fmt], [:id, :format], [:id], CA),
    route(set, :local, ["/", seg(:locale), "/", "p", "/", seg(:id), fmt], [:locale, :id, :format], [:locale, :id], CA, {locale: OneOf.new("en", "sr")}, {locale: true}),
    route(set, :opt_local, [F.new(["/", seg(:locale)]), "/", "q", "/", seg(:id)], [:locale, :id], [:id], CA.merge(locale: "en"), {locale: OneOf.new("en", "sr")}, {locale: true}),
    route(set, :short, ["/", seg(:shortcode), "/", seg(:name)], [:shortcode, :name], [:shortcode, :name], CA, {}, {shortcode: true}),
    route(set, :files, ["/", "files", "/", F.required_path(:path)], [:path], [:path], CA),
    route(set, :paged, ["/", "list", F.new(["/", seg(:page), F.new(["/", seg(:per)])])], [:page, :per], [], CA.merge(page: 1.to_s, per: nil)),
  ]
end
def view(set, options, fast = false) = View.new.tap { |v| v.url_options = options.freeze; v._routes = set; v.fast = fast }
def go(h, t, args, inner, strategy = RS::PATH)
  h.call(t, :x_path, args, inner, strategy)
rescue => e
  "#{e.class}: #{e.message}"
end
SET = LazySet.new
HS = helpers(SET)
BASE = {host: "h", port: nil, protocol: "http://", script_name: ""}
`

const urlParityRun = `
views = [
  view(SET, BASE.merge(_recall: {controller: "c", action: "a"}), true),
  view(SET, BASE.merge(_recall: {controller: "c", action: "a", locale: "sr", id: "7", shortcode: "ab"}, locale: "sr")),
  view(SET, BASE.merge(_recall: {locale: "en", id: nil, shortcode: "ab", name: "n"}, shortcode: "zz", script_name: "/mnt/")),
  view(SET, BASE.merge(script_name: "/žš")),
  view(SET, {host: "h"}),
  view(SET, BASE.merge(original_script_name: "/orig")),
]
values = [nil, 1, -20, "x", "", " ", "a b/č?&", :sym, Rec.new("rec 1"), Rec.new(nil), Rec.new(""), true, false, 1.5, "en", "sr", [1, 2], "a\nb"]
keys = [:id, :locale, :format, :page, :per, :shortcode, :name, :path, :q, :"we ird", :controller, :action, :host, :only_path, :anchor, :trailing_slash, :params, :script_name, :user]
seed = 12345
rnd = ->(n) { seed = (seed * 1103515245 + 12345) % 2147483648; (seed / 65536) % n }
cases = 900.times.map do
  inner = [nil, {}, 1, 2, 3][rnd.(5)]
  if inner.is_a?(Integer)
    n = inner
    inner = {}
    n.times { inner[keys[rnd.(rnd.(3) == 0 ? keys.size : 9)]] = values[rnd.(values.size)] }
  end
  [HS[rnd.(HS.size)], views[rnd.(6) < 4 ? rnd.(3) : rnd.(views.size)], rnd.(3).times.map { values[rnd.(values.size)] }, inner]
end
all = -> { cases.map { |h, t, a, i| go(h, t, a.dup, i&.dup) } }
out = [all.call, all.call, all.call]
out << (out[0] == out[2])
P7 = HS[2]
one = -> { 3.times.map { [go(P7, views[1], [5], {q: "z", b: 2}), go(P7, views[0], [5], nil), go(HS[3], views[1], [Rec.new("r")], nil)] }.uniq }
out << one.call
out << go(P7, views[1], [5], {q: 1}, RS::UNKNOWN)
out << go(P7, views[1], [5], {"q" => 1})
out << go(P7, views[1], [5], nil).then { |s| [s.frozen?, s.encoding.to_s, s.class] }
# another set, without the route or with another of the name
other = RS.new
out << go(P7, view(other, BASE), [5], nil)
other.default_url_options = {q: "dflt"}
hs2 = helpers(other)
v2 = view(other, BASE)
out << 3.times.map { [go(hs2[2], v2, [5], nil), go(P7, v2, [6], nil), go(hs2[2], v2, [5], {q: "own"})] }
# a to_param that calls a helper, and one that raises
class Rec; def to_param = go(P7, $v, [@p], nil); end
$v = views[1]
out << 3.times.map { go(P7, views[1], [Rec.new(3)], nil) }
class Rec; def to_param = raise("no param"); end
out << 3.times.map { go(P7, views[1], [Rec.new(3)], nil) }
# patches
class LazySet; def find_script_name(o) = "/lazy" + super; end
out << one.call
class LazySet; remove_method :find_script_name; end
out << one.call
module Pre; def evaluate(h) = "/pre" + super; end
F.prepend(Pre)
out << one.call
class RS::NamedRouteCollection::UrlHelper; def call(*a) = "patched"; end
out << one.call
`

// TestURLHelperParity generates paths with the catalog off and on: random
// arguments and options over the shapes of routes Rails draws, then other
// route sets, to_param methods of all sorts, and patched classes.
func TestURLHelperParity(t *testing.T) {
	fast0, ruby0, differ0 := urlCounts.fast.Load(), urlCounts.ruby.Load(), urlCounts.differ.Load()
	ruby, fast := runIdiomParity(t, miniRoutes+urlParityRun+"out.inspect\n")
	if ruby != fast {
		i := 0
		for i < len(ruby) && i < len(fast) && ruby[i] == fast[i] {
			i++
		}
		t.Fatalf("catalog changes the result at %d:\nruby: %.300s\nfast: %.300s", i, ruby[max(i-150, 0):], fast[max(i-150, 0):])
	}
	for _, want := range []string{`/projects/5?b=2&locale=sr&q=z`, `/sr/p/r`, `/mnt/`, `we+ird=`, `a%20b%2F%C4%8D%3F&`,
		`http://h/projects/5`, `/lazy`, `/pre`, `patched`, `UrlGenerationError`, `no param`, `q=dflt`, `/list/`} {
		if !strings.Contains(ruby, want) {
			t.Errorf("no %s in the result", want)
		}
	}
	n := urlCounts.fast.Load() - fast0
	t.Logf("%d by Go, %d by Ruby, %d shapes differed", n, urlCounts.ruby.Load()-ruby0, urlCounts.differ.Load()-differ0)
	if n < 700 {
		t.Errorf("only %d paths by Go", n)
	}
	// the check of new shapes must have nothing to catch
	if d := urlCounts.differ.Load() - differ0; d != 0 {
		t.Errorf("%d shapes differed", d)
	}
}

const urlHostRun = `
U = RS::UNKNOWN
http = ActionDispatch::Http::URL
hosts = ["ex.com", "a.b.ex.com", "ex.com:81", "https://in.com:444", "ex.com".b, "xn--a.rs", "h/x", "h/projects", "h?q", "h#f", "//h", "žš.rs", "", nil, :sym, 5]
protos = [nil, "http://", "https", "https://", "//", false, "ftp:", :bad, "http://".b, "a/b", "a//b:"]
ports = [nil, 80, 443, 3000, "81", "443", :none]
more = [{}, {subdomain: "www"}, {subdomain: false}, {subdomain: nil}, {subdomain: true}, {domain: "d.org"}, {domain: "d.org", subdomain: :s}, {tld_length: 2, subdomain: "w"}, {tld_length: 2}, {only_path: true}, {only_path: false}, {user: "u", password: "p/w"}, {user: "u"}, {anchor: "x"}, {trailing_slash: true}, {script_name: "/žš"}, {script_name: "/app/"}, {subdomain: Rec.new("rec")}]
out = []
seed = 99
rnd = ->(n) { seed = (seed * 1103515245 + 12345) % 2147483648; (seed / 65536) % n }
calls = 700.times.map do
  o = BASE.merge(host: hosts[rnd.(3) == 0 ? rnd.(hosts.size) : rnd.(4)], protocol: protos[rnd.(protos.size)], port: ports[rnd.(ports.size)])
  o.delete(:port) if o[:port] == :none
  o.delete(:host) if rnd.(40) == 0
  o.delete(:protocol) if rnd.(8) == 0
  m = more[rnd.(3) == 0 ? rnd.(more.size) : 0]
  given = rnd.(2) == 0
  o = o.merge(m) unless given
  args = [[5], [Rec.new("r 1")], [], [nil], [""], ["a", "b"], [true]][rnd.(4) == 0 ? rnd.(7) : rnd.(2)]
  [HS[rnd.(HS.size)], view(SET, o, rnd.(2) == 0), args, given ? m : nil]
end
all = ->(st) { calls.map { |h, t, a, i| r = go(h, t, a.dup, i&.dup, st); [r, r.encoding.to_s, r.frozen?] } }
out << all.(U) << all.(U) << all.(U) << all.(RS::PATH) << all.(U)
# a host with a slash, first seen with a path that is known
2.times { out << 3.times.map { |i| HS.first(4).map { |h| ["h/projects", "h/x", "ok.com", "h//x", "h?q"].map { |n| go(h, view(SET, BASE.merge(host: n), true), h.equal?(HS[3]) ? ["sr", i] : h.equal?(HS[2]) ? [i] : [], nil, U) } } } }
out << 3.times.map { go(HS[2], view(SET, BASE.merge(host: "ex.com", protocol: "https://"), true), [5], nil, U) }
# the settings these fall back to
v = view(SET, {host: "a.b.c.ex.com", script_name: ""}); w = view(SET, {host: "a.b.c.ex.com", script_name: "", protocol: "https"}, true)
some = -> { 3.times.map { [go(HS[2], v, [1], nil, U), go(HS[2], v, [1], {subdomain: "q"}, U), go(HS[2], w, [1], nil, U), go(HS[2], w, [1], {domain: "z.z"}, U)] } }
out << some.call
http.secure_protocol = true; out << some.call
http.tld_length = 2; out << some.call
http.domain_extractor = Module.new { def self.domain_from(h, n) = ($n = ($n || 0) + 1; "own#{$n}"); def self.subdomains_from(h, n) = ["s"] }; out << some.call
http.domain_extractor = http::DomainExtractor; http.tld_length = 1; http.secure_protocol = false; out << some.call
# more hosts than are kept
out << 2.times.map { 600.times.map { |i| go(HS[2], view(SET, BASE.merge(host: "h#{i}.com"), true), [i], nil, U) } }
long = "l" * 500
out << 3.times.map { go(HS[2], view(SET, BASE.merge(host: long), true), [1], nil, U) }
# results are the caller's
x = go(HS[2], w, [1], nil, U); x << "/changed"; out << go(HS[2], w, [1], nil, U)
# route sets with default options: only the long way takes them (8.1)
other = RS.new; other.default_url_options = {host: "dflt.com", port: 8080}; hs2 = helpers(other)
out << [true, false].map { |k| 3.times.map { [go(hs2[2], view(other, {script_name: ""}, k), [5], nil, U), go(hs2[2], view(other, {script_name: "", host: "o.com"}, k), [5], nil, U)] } }
# the short way ignores what the long way adds
t = view(SET, BASE.merge(extra: 1, locale: "sr", _recall: {page: "7"}), true)
out << 3.times.map { HS.map { |h| [go(h, t, [5], nil, U), go(h, t, [], nil, U), go(h, t, [5], nil), go(h, t, [5, 6], nil), go(h, t, [], nil)] } }
# patches
class << http; def normalize_host(h, o) = "patched.host"; end
out << some.call
`

// TestURLHelperHosts: *_url helpers, whose host is Ruby's own text, and
// Rails' short way for helpers without options.
func TestURLHelperHosts(t *testing.T) {
	fast0, full0, differ0 := urlCounts.fast.Load(), urlCounts.full.Load(), urlCounts.differ.Load()
	ruby, fast := runIdiomParity(t, miniRoutes+urlHostRun+"out.flatten(3).map(&:inspect).join(\"\\n\")\n")
	sameLines(t, ruby, fast)
	for _, want := range []string{`https://ex.com/projects/5`, `http://in.com:444/`, `ftp://`, `"//ex.com`, `www.ex.com`, `a.b.d.org`, `u:p%2Fw@`, `own`, `patched.host`, `https://q.c.ex.com`, `Missing host`, `Invalid :protocol`, `h599.com/projects/599`, `dflt.com:8080`} {
		if !strings.Contains(ruby, want) {
			t.Errorf("no %s in the result", want)
		}
	}
	n, full := urlCounts.fast.Load()-fast0, urlCounts.full.Load()-full0
	t.Logf("%d by Go, %d with a host", n, full)
	if full < 500 || n-full < 300 {
		t.Errorf("only %d paths by Go, %d with a host", n, full)
	}
	if d := urlCounts.differ.Load() - differ0; d != 0 {
		t.Errorf("%d shapes differed", d)
	}
}
