# Scans common core methods for pathological slowness: prints "<name> <ms>" for
# each. Run under oruby and CRuby and compare (scripts: see bench/aot/README.md).
def t(name)
  s = Process.clock_gettime(Process::CLOCK_MONOTONIC)
  yield
  puts "#{name.ljust(22)} #{((Process.clock_gettime(Process::CLOCK_MONOTONIC) - s) * 1000).round.to_s.rjust(6)} ms"
rescue => e
  puts "#{name.ljust(22)} ERROR #{e.class}"
end

N = 50_000
a = (0...N).map { |i| (i * 7919) % 10_000 }
s = (0...N).map { |i| "k#{(i * 31) % 5000}" }
words = ("lorem ipsum dolor sit amet " * 4000)
h = {}; a.each { |x| h[x] = x }
sh = {}; s.each { |x| sh[x] = 1 }

t("Array#sort")            { a.sort }
t("Array#sort block")      { a.sort { |x, y| y <=> x } }
t("Array#sort_by")         { a.sort_by { |x| -x } }
t("Array#sort strings")    { s.sort }
t("Array#min/max")         { a.min; a.max; a.minmax }
t("Array#min_by")          { a.min_by { |x| -x } }
t("Array#uniq")            { a.uniq }
t("Array#uniq block")      { a.uniq { |x| x % 100 } }
t("Array#include?")        { 200.times { |i| a.include?(i) } }
t("Array#index")           { 200.times { |i| a.index(i) } }
t("Array#flatten")         { a.each_slice(10).to_a.flatten }
t("Array#join")            { a.join(",") }
t("Array#reverse")         { 20.times { a.reverse } }
t("Array#zip")             { a.zip(a) }
t("Array#each_slice")      { a.each_slice(7).to_a }
t("Array#each_cons")       { a.each_cons(3).to_a }
t("Array#group_by")        { a.group_by { |x| x % 100 } }
t("Array#partition")       { a.partition { |x| x.even? } }
t("Array#tally")           { a.tally }
t("Array#sum")             { a.sum }
t("Array#take_while")      { a.take_while { |x| x >= 0 } }
t("Array#combination")     { (0...22).to_a.combination(4).count }
t("Array#permutation")     { (0...8).to_a.permutation.count }
t("Array#product")         { (0...150).to_a.product((0...150).to_a).size }
t("Array#transpose")       { Array.new(200) { |i| Array.new(200) { |j| i + j } }.transpose }
t("Array#shuffle")         { 5.times { a.shuffle } }
t("Array#rotate/drop")     { 50.times { a.rotate(3); a.drop(5) } }
t("Array#flat_map")        { a.flat_map { |x| [x, x] } }
t("Array#each_with_object"){ a.each_with_object({}) { |x, m| m[x] = 1 } }
t("Array#pack")            { 20.times { a.first(2000).pack("N*") } }
t("Array#<<")              { r = []; N.times { |i| r << i } }
t("Array#unshift")         { r = []; 5000.times { |i| r.unshift(i) } }
t("Array#delete_at")       { r = a.dup; 2000.times { r.delete_at(0) } }
t("Array#+")               { r = []; 300.times { r += a.first(100) } }
t("Array#==")              { 20.times { a == a.dup } }
t("Array#hash")            { 20.times { a.hash } }
t("Hash#[]= ints")         { m = {}; N.times { |i| m[i] = i } }
t("Hash#[]= strings")      { m = {}; s.each { |k| m[k] = 1 } }
t("Hash#[] hit")           { N.times { |i| h[i % 5000] } }
t("Hash#each")             { 10.times { h.each { |k, v| k + v } } }
t("Hash#map")              { h.map { |k, v| k + v } }
t("Hash#select")           { h.select { |k, v| v.even? } }
t("Hash#merge")            { 20.times { h.merge(h) } }
t("Hash#keys/values")      { 20.times { h.keys; h.values } }
t("Hash#sort_by")          { h.sort_by { |k, v| -v } }
t("Hash#group/count")      { s.group_by { |x| x }.size }
t("Hash#delete")           { m = h.dup; 5000.times { |i| m.delete(i) } }
t("Hash#to_a")             { 20.times { h.to_a } }
t("Hash#transform")        { h.transform_values { |v| v + 1 } }
t("String#split")          { words.split(" ") }
t("String#scan")           { words.scan(/\w+/) }
t("String#gsub")           { words.gsub("o", "0") }
t("String#gsub re")        { words.gsub(/[aeiou]/) { |m| m.upcase } }
t("String#tr")             { 5.times { words.tr("a-y", "b-z") } }
t("String#upcase")         { 20.times { words.upcase } }
t("String#index")          { 200.times { words.index("amet", 1000) } }
t("String#+")              { r = ""; 3000.times { |i| r = r + "ab" } }
t("String#<<")             { r = +""; N.times { r << "ab" } }
t("String#*")              { 200.times { "ab" * 5000 } }
t("String#[]")             { N.times { |i| words[i] } }
t("String#slice range")    { N.times { |i| words[i, 5] } }
t("String#each_char")      { words.each_char { |c| c } }
t("String#chars")          { 5.times { words.chars } }
t("String#bytes")          { 5.times { words.bytes } }
t("String#reverse")        { 20.times { words.reverse } }
t("String#==")             { x = words.dup; 200.times { x == words } }
t("String#hash")           { s.each { |k| k.hash } }
t("String#to_sym")         { s.each { |k| k.to_sym } }
t("String#%")              { N.times { |i| "%05d-%s" % [i, "x"] } }
t("String#ljust")          { N.times { |i| "ab".ljust(20) } }
t("String#start_with?")    { N.times { |i| words.start_with?("lorem") } }
t("String#center/strip")   { N.times { |i| "  ab ".strip } }
t("String#to_i/to_f")      { N.times { |i| "12345".to_i; "3.14".to_f } }
t("String#=~")             { N.times { |i| "abc123" =~ /\d+/ } }
t("String#unpack")         { 200.times { "abcdefgh" * 100; ("abcd" * 500).unpack("C*") } }
t("Integer#to_s")          { N.times { |i| i.to_s } }
t("Integer#digits")        { N.times { |i| i.digits } }
t("Integer#pow big")       { 200.times { |i| (i + 2) ** 200 } }
t("Integer#gcd")           { N.times { |i| i.gcd(36) } }
t("Integer#times")         { N.times { |i| i } }
t("Float ops")             { x = 0.0; N.times { |i| x += Math.sqrt(i) * 1.5 } }
t("Float#round")           { N.times { |i| (i * 0.37).round(2) } }
t("Range#to_a")            { 20.times { (1..N).to_a } }
t("Range#step")            { (1..N).step(2).to_a }
t("Range#sum")             { (1..N).sum { |i| i } }
t("Comparable/<=>")        { N.times { |i| i <=> 5 } }
t("Struct new/read")       { st = Struct.new(:a, :b); N.times { |i| s2 = st.new(i, i); s2.a + s2.b } }
t("Object#send")           { N.times { |i| i.send(:+, 1) } }
t("Object#respond_to?")    { N.times { |i| i.respond_to?(:foo) } }
t("method_missing")        { c = Class.new { def method_missing(n, *a); 1; end }.new; 20_000.times { c.foo } }
t("define_method")         { c = Class.new { define_method(:x) { |y| y } }.new; N.times { |i| c.x(i) } }
t("catch/throw")           { 20_000.times { catch(:a) { throw :a } } }
t("raise/rescue")          { 20_000.times { begin; raise "x"; rescue; end } }
t("Array#dup/freeze")      { 200.times { a.dup.freeze } }
t("Marshal round trip")    { 5.times { Marshal.load(Marshal.dump(a.first(5000))) } }
t("Set ops")               { require "set"; st = Set.new(a); 2000.times { |i| st.include?(i) }; st | st }
t("Time.now")              { 20_000.times { Time.now } }
t("Comparable sort objs")  { Array.new(5000) { |i| [i % 10, i] }.sort }
t("Enumerator next")       { e = (1..2000).each; 2000.times { e.next } }
t("lazy")                  { (1..N).lazy.map { |x| x * 2 }.select(&:even?).first(100) }
