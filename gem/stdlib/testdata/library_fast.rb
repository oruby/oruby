# Methods of delegate, forwardable, cgi, uri and pathname that pure answers in Go (pure/library_fast.go).
# The .txt file beside it is what MRI prints.
$out = []
def t(n = nil); r = begin; yield.inspect; rescue Exception => e; "#{e.class}: #{e.message}"; end; $out << "#{n}: #{r}"; end
require "delegate"; require "forwardable"; require "cgi/escape"; require "uri"; require "pathname"

# --- DelegateClass
class Tgt
  attr_accessor :v
  def initialize(v) = @v = v
  def pos(a, b = 2, *r) = [a, b, r]
  def kws(a, k: 1, **o) = [a, k, o]
  def blk(x) = block_given? ? yield(x) : :none
  def hash_last(h) = h
  def boom = raise(ArgumentError, "boom")
  def private_one = 1
  private :private_one
  def prot = :prot
  protected :prot
end
class Dl < DelegateClass(Tgt)
  def extra = pos(9)
  def callprot = prot
end
d = Dl.new(Tgt.new(5))
t(1) { d.v }
t(2) { d.v = 7; [d.v, d.__getobj__.v] }
t(3) { [d.pos(1), d.pos(1, 3), d.pos(1, 3, 4, 5), d.pos(*(1..20).to_a)] }
t(4) { [d.kws(1), d.kws(1, k: 2), d.kws(1, k: 2, z: 3), d.kws(1, **{})] }
t(5) { [d.blk(3) { |x| x * 2 }, d.blk(3)] }
t(6) { [1, 2].each { |x| d.blk(x) { |y| break y * 10 } } }
def early(d) = (d.blk(4) { |y| return y + 100 }; :no)
t(7) { early(d) }
t(8) { d.hash_last({ a: 1 }) }
t(9) { d.hash_last(a: 1) }
t(10) { d.boom }
t(11) { d.pos }
t(12) { d.private_one }
t(13) { d.prot }
t(14) { [d.extra, d.callprot] }
t(15) { [d.method(:pos).arity, d.public_methods(false).size >= 0, Dl.public_method_defined?(:pos), Dl.protected_method_defined?(:prot)] }
t(16) { x = Dl.allocate; x.v }
t(17) { Dl.new(nil).v }
class Dg < DelegateClass(Tgt); def __getobj__ = (@n = (@n || 0) + 1; Tgt.new(@n)); end
t(18) { g = Dg.new(Tgt.new(0)); [g.v, g.v, g.v] }
class Tgt; def pos(*a) = [:re, a]; end
t(19) { d.pos(1) }
t(20) { d.instance_variables }
t(21) { d.frozen?; e = d.dup; e.v = 1; [d.v, e.v] }
t(22) { d.__setobj__(Tgt.new(:new)); d.v }
t(23) { s = Struct.new(:a, :b).new(1, 2); k = DelegateClass(s.class).new(s); [k.a, k[1], k.to_a, k == s] }
t(24) { DelegateClass(Tgt).public_instance_methods.include?(:pos) }
class Mm; def method_missing(m, *a, **k, &b) = [m, a, k, b&.call]; def respond_to_missing?(*) = true; def known = 1; end
t(25) { DelegateClass(Mm).new(Mm.new).known }
t(26) { Dl.new(Mm.new).pos(1, z: 2) { 3 } }

# --- Forwardable
class Fw
  extend Forwardable
  K = [7, 8]
  def_delegators :@list, :size, :<<, :map, :first, :push
  def_delegator :@list, :[], :at
  def_delegator :other, :kws, :k
  def_delegator "other.list", :join
  def_delegator "Fw::K", :last, :klast
  delegate [:upcase, :length] => :@str
  def initialize = (@list = [1, 2, 3]; @str = "abc")
  def list = @list
  private def other = @o ||= Struct.new(:list) { def kws(a, k: 0) = [a, k] }.new(@list)
end
f = Fw.new
t(30) { [f.size, f.at(1), f.first(2), f.map { |x| x + 1 }, (f << 9).size] }
t(31) { [f.k(1), f.k(1, k: 5), f.join("-"), f.klast, f.upcase, f.length] }
t(32) { Fw.allocate.size }
t(33) { f.map { |x| break x } }
t(34) { f.at }
t(35) { [Fw.instance_method(:at).arity, Fw.def_delegator(:@list, :last, :lst), f.lst] }
class Fwm; def self.method_added(m) = (($added ||= []) << m); extend Forwardable; def_delegator :@a, :x; end
t(36) { $added }
t(37) { class Fz; extend Forwardable; freeze; end; Fz.def_delegator(:@a, :x) }
t(38) { m = Module.new { extend Forwardable; def_delegator :@q, :size }; Class.new { include m; def initialize = @q = [1] }.new.size }

# --- CGI, URI
strs = ["a b&c=d/é?~*'()", "", "plain", "\xff~".b, "日本".encode("EUC-JP"), "x".encode("US-ASCII"), "<a href=\"x\">'&'</a>", "a+b%20c%zz%"]
strs.each_with_index do |s, i|
  t(40 + i) { a = CGI.escape(s); h = CGI.escapeHTML(s); [a, a.encoding, a.frozen?, h.b, h.encoding, h.equal?(s)] }
  t(50 + i) { c = CGI.escapeURIComponent(s); [c, c.encoding] }
  t(60 + i) { u = CGI.unescape(s); [u.b, u.encoding] } unless i == 4
end
t(70) { CGI.escape(nil) }
t(71) { CGI.escapeHTML(1) }
class Sy; def to_str = "s y"; end
class Su < String; end
t(72) { [CGI.escape(Sy.new), CGI.escapeHTML(Sy.new), CGI.escape(Su.new("a b")).class] }
t(73) { CGI.escape }
t(74) { [CGI.h("<"), CGI.escape_html("<")] }
t(75) { o = Object.new; o.extend(CGI::Escape); o.escapeHTML("<b>") }
t(76) { P = URI::DEFAULT_PARSER; [P.unescape("a%20b+c%zz"), P.unescape("abc").encoding, P.escape("a b/é")] }
t(77) { s = "abc"; [P.unescape(s).equal?(s), P.escape(s).equal?(s)] }

# --- Pathname
q = Pathname.new("/a/b.rb")
t(80) { s = q.to_s; s << "x"; [q.to_s, q.to_path, s, q.to_s.frozen?] }
t(81) { [q == Pathname.new("/a/b.rb"), q == "/a/b.rb", q.eql?(Pathname("/a/b.rb")), q === Pathname("x"), q.hash == Pathname("/a/b.rb").hash, { q => 1 }[Pathname("/a/b.rb")]] }
class Ps < Pathname; def to_s = "sub"; end
t(82) { [q == Ps.new("/a/b.rb"), Pathname("sub") == Ps.new("z"), Ps.new("z").to_path, "#{q}", File.join(q, "c")] }
t(83) { "é".then { |x| Pathname(x.b).to_s.encoding } }
t(84) { q.to_s(1) }
t(85) { [Pathname.instance_method(:===) == Pathname.instance_method(:==), Pathname.instance_method(:to_path) == Pathname.instance_method(:to_s), CGI::Escape.instance_method(:h) == CGI::Escape.instance_method(:escapeHTML)] }
puts $out
