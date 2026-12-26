# Recursive ==, eql?, hash, <=> on Array, Hash, Struct

# 1. Recursive Arrays
a = []; a << a
b = []; b << b
p [:ary_eq, a == b, a.eql?(b), a == [a], a.eql?([a]), a == [[b]], a.eql?([[b]])]
p [:ary_hash, a.hash == b.hash, a.hash == [a].hash, a.hash == [[a]].hash]
p [:ary_cmp, a <=> a, a <=> b, a <=> [], [] <=> a, a <=> [a]]

# 2-step & branching recursive Arrays
a2 = [1]; a2 << a2
b2 = [1]; b2 << [1, b2]
p [:ary_2step, a2 == b2, a2.eql?(b2), a2.hash == b2.hash, a2 <=> b2]

x = []; 5.times { x << x }
y = []; 5.times { y << y }
p [:ary_branch, x == y, x.eql?(y), x.hash == y.hash, x <=> y]
p [:ary_diff, x == a, x.eql?(a), [x, a] == [a, x], [x, a].eql?([a, x])]

# NaN identity in Array#== and eql? and <=>
nan = Float::NAN
na = [nan]
p [:nan, [nan] == [nan], [nan].eql?([nan]), na <=> na, [nan] <=> [nan]]

# Array#hash calls to_int on custom #hash
class HashInt
  def to_int; 1.hash; end
end
class CustomHashObj
  def hash; HashInt.new; end
end
p [:ary_to_int, [CustomHashObj.new].hash == [1].hash]

# 2. Recursive Hashes and Array <-> Hash mutual recursion
h1 = {}; h1[:x] = h1
h2 = {}; h2[:x] = h2
p [:hash_eq, h1 == h2, h1.eql?(h2), h1.hash == h2.hash]

mh = {}; ma = [mh]; mh[:x] = ma
p [:mutual_hash, ma.hash == [mh].hash, ma.hash == [{x: ma}].hash, ma.eql?([{x: ma}])]

# 3. Recursive Structs
S = Struct.new(:a, :b)
s1 = S.new(nil, 1); s1.a = s1
s2 = S.new(nil, 1); s2.a = s2
s3 = S.new(s1, 1)
p [:struct_eq, s1 == s2, s1.eql?(s2), s1 == s3, s1.eql?(s3)]
p [:struct_hash, s1.hash == s2.hash, s1.hash == s3.hash]
