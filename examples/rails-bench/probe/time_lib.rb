s = "hello world"; arr = [1,2,3,4]; sarr = %w[a b c]; h = {a: 1, b: 2}; h2 = {c: 3}; sym = :abc
o = Object.new; kl = Class.new
S = Struct.new(:a, :b); st = S.new(1,2)
class Foo; def method_missing(n, *a); n == :zz ? 1 : super; end; def respond_to_missing?(n, p = false); n == :zz || super; end; def m(*a, **k, &b); 1; end; def pub; 1; end; end
f = Foo.new
N = 1000
def probe(name, n = N)
  n *= 20
  yield; yield
  t = Process.clock_gettime(Process::CLOCK_MONOTONIC)
  i = 0
  while i < n
    yield
    i += 1
  end
  dt = Process.clock_gettime(Process::CLOCK_MONOTONIC) - t
  puts format("%-28s %8.0f", name, dt / n * 1e9)
end
probe("h.each_pair")          { h.each_pair { |k, v| } }
probe("h.each_key")           { h.each_key { |k| } }
probe("h.each_value")         { h.each_value { |k| } }
probe("h.map")                { h.map { |k, v| k } }
probe("h.select")             { h.select { |k, v| v } }
probe("h.reject")             { h.reject { |k, v| v } }
probe("h.any?")               { h.any? { |k, v| v } }
probe("h.each_with_object")   { h.each_with_object({}) { |(k, v), a| } }
probe("h.merge")              { h.merge(h2) }
probe("h.merge!")             { h.merge!(h2) }
probe("h.dup")                { h.dup }
probe("h.to_a")               { h.to_a }
probe("h.keys")               { h.keys }
probe("h.values")             { h.values }
probe("h.key?")               { h.key?(:a) }
probe("h.transform_values")   { h.transform_values { |v| v } }
probe("h.map.to_h")           { h.map { |k, v| [k, v] }.to_h }
probe("h.to_h {}")            { h.to_h { |k, v| [k, v] } }
probe("h.slice")              { h.slice(:a) }
probe("h.except")             { h.except(:a) }
probe("h.fetch w/ default")   { h.fetch(:z, 1) }
probe("h.fetch w/ block")     { h.fetch(:z) { 1 } }
probe("h.dig")                { h.dig(:a) }
probe("h.delete")             { h.delete(:q) }
probe("h.empty?")             { h.empty? }
probe("h.size")               { h.size }
probe("Hash.new")             { Hash.new }
probe("Hash.new {}")          { Hash.new { |hh, k| } }
probe("arr.each_with_index")  { arr.each_with_index { |x, i| } }
probe("arr.each_with_object") { arr.each_with_object([]) { |x, a| } }
probe("arr.inject")           { arr.inject(0) { |a, x| a + x } }
probe("arr.select")           { arr.select { |x| x } }
probe("arr.reject")           { arr.reject { |x| x } }
probe("arr.any?")             { arr.any? { |x| x } }
probe("arr.all?")             { arr.all? { |x| x } }
probe("arr.find")             { arr.find { |x| x == 3 } }
probe("arr.include?")         { arr.include?(3) }
probe("arr.map(&:to_s) sym")  { arr.map(&:itself) }
probe("arr.first / last")     { arr.first; arr.last }
probe("arr + arr")            { arr + arr }
probe("arr.dup")              { arr.dup }
probe("arr.compact")          { arr.compact }
probe("arr.flatten")          { arr.flatten }
probe("arr.join")             { sarr.join(",") }
probe("arr.sort")             { arr.sort }
probe("arr.sort_by")          { arr.sort_by { |x| -x } }
probe("arr.group_by")         { arr.group_by { |x| x } }
probe("arr.zip")              { arr.zip(arr) }
probe("arr.reverse")          { arr.reverse }
probe("arr.index")            { arr.index(3) }
probe("arr.take / drop")      { arr.take(2); arr.drop(2) }
probe("arr.uniq")             { arr.uniq }
probe("arr.min / max")        { arr.min; arr.max }
probe("arr.sum")              { arr.sum }
probe("arr.count{}")          { arr.count { |x| x } }
probe("arr.partition")        { arr.partition { |x| x } }
probe("arr.each_slice")       { arr.each_slice(2) { |x| } }
probe("arr.delete_if")        { arr.dup.delete_if { |x| false } }
probe("Array(x)")             { Array(arr); Array(nil); Array(1) }
probe("arr.empty?")           { arr.empty? }
probe("arr.size")             { arr.size }
probe("arr.push/pop")         { x = []; x.push(1); x.pop }
probe("s.sub")                { s.sub("l", "L") }
probe("s.sub!")               { s.dup.sub!("zz", "L") }
probe("s.gsub str")           { s.gsub("l", "L") }
probe("s.gsub re")            { s.gsub(/l/, "L") }
probe("s.gsub hash")          { s.gsub(/[lo]/, "l" => "1", "o" => "0") }
probe("s.split")              { s.split(" ") }
probe("s.start_with?")        { s.start_with?("he") }
probe("s.strip")              { s.strip }
probe("s.empty?")             { s.empty? }
probe("s.to_s")               { s.to_s }
probe("s.to_str")             { s.to_str }
probe("s.dup")                { s.dup }
probe("+s / -s")              { (+s); (-s) }
probe("s.freeze")             { s.dup.freeze }
probe("s % [x]")              { "%s-%d" % ["a", 1] }
probe("s.tr")                 { s.tr("l", "L") }
probe("s.include?")           { s.include?("wor") }
probe("s.match?")             { s.match?(/wor/) }
probe("s.match")              { s.match(/wor/) }
probe("s =~ /(w)/ ; $1")      { s =~ /(w)or/; $1 }
probe("s.scan")               { s.scan(/o/) }
probe("s[0, 3]")              { s[0, 3] }
probe("s[/re/]")              { s[/wor/] }
probe("s.chars")              { s.chars }
probe("s.bytes")              { s.bytes }
probe("s.encoding")           { s.encoding }
probe("s.force_encoding")     { s.dup.force_encoding("UTF-8") }
probe("s.unpack1")            { s.unpack1("a2") }
probe("s.hash")               { s.hash }
probe("s.upcase")             { s.upcase }
probe("s.to_sym")             { s.to_sym }
probe("s.length")             { s.length }
probe("s * 2")                { s * 2 }
probe("s.each_char")          { s.each_char { |c| } }
probe("s.ljust")              { s.ljust(20) }
probe("s.index")              { s.index("w") }
probe("s.ord/chr")            { s.ord; 65.chr }
probe("sym.to_proc.call")     { sym.to_proc }
probe("sym.start_with?")      { sym.start_with?("a") }
probe("sym <=> sym")          { sym <=> sym }
probe("sym.to_s.to_sym")      { sym.to_s.to_sym }
probe("o.dup")                { o.dup }
probe("o.instance_variables") { o.instance_variables }
probe("o.respond_to?")        { o.respond_to?(:foo) }
probe("o.method(:to_s)")      { o.method(:to_s) }
probe("o.public_send")        { f.public_send(:pub) }
probe("o.send w/ args")       { f.send(:m, 1) }
probe("method_missing")       { f.zz }
probe("o.extend")             { Object.new.extend(Comparable) }
probe("o.singleton_class")    { Object.new.singleton_class }
probe("o.instance_variable_set") { o.instance_variable_set(:@x, 1) }
probe("o.is_a?(Module)")      { o.is_a?(Module) }
probe("Class#===")            { Foo === f }
probe("Module#===")           { Comparable === f }
probe("kl.name")              { Foo.name }
probe("kl.to_s")              { Foo.to_s }
probe("kl.instance_method")   { Foo.instance_method(:pub) }
probe("kl.ancestors")         { Foo.ancestors }
probe("kl.method_defined?")   { Foo.method_defined?(:pub) }
probe("kl.instance_methods")  { Foo.instance_methods(false) }
probe("kl.const_get")         { Object.const_get(:Foo) }
probe("kl.const_defined?")    { Object.const_defined?(:Foo) }
probe("st.a / st[:a]")        { st.a; st[:a] }
probe("st.to_a / to_h")       { st.to_a; st.to_h }
probe("frozen?/nil?/!")       { o.frozen?; o.nil?; !o }
probe("obj ==")               { o == o; o.equal?(o); o.eql?(o) }
probe("Integer#times")        { 3.times { |i| } }
probe("Integer#upto")         { 1.upto(3) { |i| } }
probe("1.step")               { 1.step(3) { |i| } }
probe("Range#each")           { (1..3).each { |i| } }
probe("Range#map")            { (1..3).map { |i| i } }
probe("Range#to_a")           { (1..3).to_a }
probe("Comparable#between?")  { 2.between?(1, 3) }
probe("Integer#clamp")        { 2.clamp(1, 3) }
probe("Float#round")          { 1.234.round(2) }
probe("Integer#to_s(2)")      { 5.to_s(2) }
probe("Time.now")             { Time.now }
probe("Process.clock")        { Process.clock_gettime(Process::CLOCK_MONOTONIC) }
probe("freeze literal")       { "abc".freeze }
probe("Mutex#synchronize")    { $m ||= Mutex.new; $m.synchronize { 1 } }
probe("Kernel#Integer")       { Integer("12") }
probe("Kernel#format")        { format("%05d", 3) }
probe("caller_locations")     { caller_locations(1, 1) }
probe("__method__")           { __method__ }
probe("block.arity / params") { proc { |a| }.arity }
probe("ObjectSpace::WeakMap") { $w ||= ObjectSpace::WeakMap.new; $w[o] = 1; $w[o] }
probe("Set#include?")         { require "set"; $set ||= Set.new([1]); $set.include?(1) }
probe("Set#add")              { $set.add(2) }
probe("Set#each")             { $set.each { |x| } }
probe("Monitor sync")         { require "monitor"; $mon ||= Monitor.new; $mon.synchronize { 1 } }
probe("Comparable ==")        { "a" == "a" }
probe("StringIO write")       { require "stringio"; sio = StringIO.new; sio << "a" }
probe("Regexp.union")         { Regexp.union("a", "b") }
probe("JSON.generate")        { require "json"; JSON.generate({"a" => 1}) }
probe("{}.to_json")           { {"a" => 1}.to_json }
probe("Time#strftime")        { $t ||= Time.now; $t.strftime("%Y-%m-%d") }
probe("Time#utc")             { $t.utc }
probe("Rational/BigDecimal")  { Rational(1, 2) + 1 }
probe("Comparable clamp")     { 5.clamp(..3) }
