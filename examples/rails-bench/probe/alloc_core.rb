# allocated objects per operation (steady state, GC.stat total_allocated_objects)
class Foo
  attr_accessor :a
  def initialize; @a = 1; @b = 2; end
  def noop; end
  def one(x); x; end
  def opt(x, y = 1); x; end
  def kw(x, k: 1); x; end
  def kwrest(x, **o); x; end
  def rest(*a); 1; end
  def yielder; yield; end
  def blk(&b); 1; end
  def blk_call(&b); b.call; end
  def blk_pass(&b); yielder(&b); end
  def ivar; @a; end
  def hash_arg(h); h; end
  def optional_hash(o = {}); o; end
  def respond; respond_to?(:noop); end
  def sendit; send(:noop); end
  def tc; Thread.current[:x]; end
  def bg; block_given?; end
  def sup; 1; end
  def sup2; 1; end
  define_method(:dm) { 1 }
end
class Bar < Foo; def sup; super; end; def sup2; super(); end; end
f = Foo.new; b = Bar.new; s = "abc"; arr = [1,2,3]; h = {a: 1}; sym = :noop
N = 2000
def probe(name, n = N)
  GC.start rescue nil
  yield; yield
  a0 = GC.stat(:total_allocated_objects)
  i = 0
  while i < n
    yield
    i += 1
  end
  a1 = GC.stat(:total_allocated_objects)
  base = (a1 - a0).to_f / n
  puts format("%-28s %6.2f", name, base)
end
probe("empty block")            { }
probe("call noop")              { f.noop }
probe("call one(1)")            { f.one(1) }
probe("opt default")            { f.opt(1) }
probe("kw default")             { f.kw(1) }
probe("kw given")               { f.kw(1, k: 2) }
probe("kwrest")                 { f.kwrest(1) }
probe("rest *a")                { f.rest(1, 2) }
probe("yield")                  { f.yielder { 1 } }
probe("&blk (unused)")          { f.blk { 1 } }
probe("blk.call")               { f.blk_call { 1 } }
probe("pass &blk")              { f.blk_pass { 1 } }
probe("block_given?")           { f.bg }
probe("ivar read")              { f.ivar }
probe("attr read")              { f.a }
probe("attr write")             { f.a = 1 }
probe("hash arg literal")       { f.hash_arg({a: 1}) }
probe("hash arg braceless")     { f.hash_arg(a: 1) }
probe("optional {} default")    { f.optional_hash }
probe("respond_to?")            { f.respond }
probe("send")                   { f.sendit }
probe("Thread.current[]")       { f.tc }
probe("super")                  { b.sup }
probe("super()")                { b.sup2 }
probe("define_method call")     { f.dm }
probe("Foo.new")                { Foo.new }
probe("literal string")         { "abc" }
probe("interp string")          { "a#{1}b" }
probe("str + str")              { s + s }
probe("str << ")                { x = +""; x << "a" }
probe("array literal [1,2]")    { [1, 2] }
probe("hash literal")           { {a: 1} }
probe("arr.each {}")            { arr.each { |x| x } }
probe("arr.map {}")             { arr.map { |x| x } }
probe("arr.map(&:to_s)")        { arr.map(&:to_s) }
probe("h.each {}")              { h.each { |k, v| k } }
probe("h[:a]")                  { h[:a] }
probe("h.fetch(:a)")            { h.fetch(:a) }
probe("sym.to_proc")            { sym.to_proc }
probe("lambda {}")              { -> { 1 } }
probe("proc.call")              { pr = proc { 1 }; pr.call }
probe("1.times {}")             { 1.times { } }
probe("x ||= 1 closure")        { x = nil; [1].each { x ||= 1 } }
probe("is_a?")                  { f.is_a?(Foo) }
probe("case/when ===")          { case f when Integer then 1 when Foo then 2 end }
probe("str ==")                 { s == "abc" }
probe("str =~ /b/")             { s =~ /b/ }
probe("s.to_sym")               { s.to_sym }
probe("sym.to_s")               { sym.to_s }
probe("Integer#to_s")           { 12.to_s }
probe("splat call *arr")        { f.one(*[1]) }
probe("a, b = b, a")            { a = 1; b2 = 2; a, b2 = b2, a }
probe("a, b = arr")             { a, b2 = arr }
probe("begin/ensure")           { begin; 1; ensure; 2; end }
probe("rescue (no raise)")      { begin; 1; rescue; 2; end }
probe("raise/rescue")           { begin; raise "x"; rescue; 2; end }
probe("catch/throw")            { catch(:x) { throw :x } }
probe("obj.freeze")             { Object.new.freeze }
probe("instance_variable_get")  { f.instance_variable_get(:@a) }
probe("Struct.new inst")        { $S ||= Struct.new(:a); $S.new(1) }
probe("range 1..2")             { (1..2) }
probe("1.0 + 2.0")              { 1.0 + 2.0 }
probe("Comparable/<=>")         { 1 <=> 2 }
