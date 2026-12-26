# Array's set operations compare up to 16 elements by eql? alone; past that,
# and in every Hash and Set, an error of #hash or #eql? comes out where it is
# raised, and the Hash still works.
def q(s) = puts("#{s}: #{begin; yield.inspect; rescue => e; "#{e.class}: #{e.message}"; end}")
class NoHash; def hash = raise("no hash"); def inspect = "NH"; end
class NoEql; def hash = 7; def eql?(o) = raise("no eql"); def inspect = "NE"; end
class Log
  attr_reader :v
  LOG = []
  def initialize(v) = @v = v
  def hash = (LOG << "h#{@v}"; @v.hash)
  def eql?(o) = (LOG << "e#{@v}"; @v == o.v)
  def inspect = "L#{@v}"
end
k = NoHash.new
long = (1..20).to_a
%i[- & | difference intersection union intersect?].each do |m|
  [[[1, 2], [k]], [[k], [1]], [[k], [k]], [long, [k]], [[k] + long, long]].each_with_index { |(x, y), i| q("#{m} #{i}") { r = x.send(m, y); r.is_a?(Array) ? r.size : r } }
  q("#{m} log") { [[Log.new(1), Log.new(2)].send(m, [Log.new(2)]), Log::LOG.dup.tap { Log::LOG.clear }] } unless m == :union # one #eql? more than Ruby
end
q("uniq log") { [[Log.new(1), Log.new(1), Log.new(2)].uniq, Log::LOG.dup.tap { Log::LOG.clear }] }
[k, [k], [1, [k]], { a: k }, NoEql.new].each do |key|
  h = { 1 => 2 }
  e = { "a" => 1 }
  i = key.inspect
  q("[] #{i}") { h[key] }
  q("[]= #{i}") { h[key] = 1 }
  q("default #{i}") { Hash.new { :default }.merge({ 1 => 1 })[key] }
  q("fetch #{i}") { h.fetch(key) { :block } }
  q("delete #{i}") { e.delete(key) { :block } }
  q("literal #{i}") { { 1 => 2, key => 3 }.size }
  q("each #{i}") { [1].each_with_object({ 2 => 1 }) { |x, o| o[key] = x }.size }
  q("group #{i}") { [1, 2].group_by { key }.size }
  q("set #{i}") { [Set[1].include?(key), (Set[1] - [key]).size] }
  q("set^ #{i}") { (Set[1] ^ [key, key.dup]).size }
  q("tkeys #{i}") { { 1 => 2, 3 => 4 }.transform_keys { key }.size }
  q("after #{i}") { [h[1], e["a"], h.key?(1), h.keys.first] }
end
class Sub < Array; end
q("subclass") { h = { Sub[1, 2] => 1 }; [h[[1, 2]], { [1, 2] => 3 }[Sub[1, 2]], [Sub[1], [1]].uniq.size] }
