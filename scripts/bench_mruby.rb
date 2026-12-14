# Micro-benchmarks of what an mruby update touches: VM calls, the regexp
# engine (mruby-regexp is oruby's primary one), Integer/Float/Bignum/
# Rational, sprintf, String and Hash. scripts/bench_core.rb covers the Ruby
# overrides in gem/core_ext.
#
#   bin/oruby scripts/bench_mruby.rb                # one binary, best of 5
#   ruby scripts/bench_mruby.rb OLD_BIN NEW_BIN     # both, side by side
#
# Comparing runs each binary twice, alternately, and keeps each row's best
# time. Build the old binary first (go build -o bin/oruby-old ./cmd/oruby
# before moving the submodule). Run on an idle machine.

if ARGV.size >= 2
  bins = ARGV
  runs = Hash.new { |h, k| h[k] = {} }
  2.times do
    bins.each do |bin|
      IO.popen([bin, __FILE__], &:read).each_line do |line|
        name, t = line.chomp.rpartition(" ").values_at(0, 2)
        name = name.strip
        runs[bin][name] = [runs[bin][name], t.to_f].compact.min
      end
    end
  end
  base = runs[bins[0]]
  printf("%-28s %s\n", "", bins.map { |b| File.basename(b).rjust(14) }.join(" "))
  base.each_key do |name|
    cols = bins.map { |b| format("%9.4f", runs[b][name] || 0) }
    old = base[name]
    rel = bins[1..].map do |b|
      n = runs[b][name]
      n && old && old > 0 ? format("%+5.0f%%", (n / old - 1) * 100) : ""
    end
    printf("%-28s %s   %s\n", name, cols.map { |c| c.rjust(14) }.join(" "), rel.join(" "))
  end
  exit
end

def bm(name)
  best = nil
  5.times do
    t = Process.clock_gettime(Process::CLOCK_MONOTONIC)
    yield
    d = Process.clock_gettime(Process::CLOCK_MONOTONIC) - t
    best = d if best.nil? || d < best
  end
  printf("%-28s %.4f\n", name, best)
  $stdout.flush
end

def fib(n) = n < 2 ? n : fib(n - 1) + fib(n - 2)

class BenchP
  attr_reader :x
  def initialize(x) = @x = x
  def m(a, b = 1, *r, k: 2) = a + b + k
end

text = "lorem ipsum dolor sit amet, consectetur adipiscing elit 12345 foo@example.com " * 2000
words = %w[UserAccount admin_users HTMLParser posts/comments ApiV2::Thing created_at user_id] * 300
strs = ["  ", "hello world", "foo@example.com", "not an email", "a=1&b=2;c=3", "/users/42/edit", "%E2%9C%93 ok"] * 400
html = '<div class="row" id="r1"><a href="/p/1?x=1&amp;y=2">Link &lt;b&gt;</a></div>' * 200
log = 'Started GET "/users/42" for 127.0.0.1 at 2026-12-14 10:00:00 +0100'

# VM
bm("fib(25)")                    { fib(25) }
bm("send/kwargs")                { p = BenchP.new(1); 200_000.times { p.m(1, k: 3) } }
bm("block yield")                { s = 0; 300_000.times { |i| s += i } }
bm("ivar/attr")                  { p = BenchP.new(3); s = 0; 300_000.times { s += p.x } }

# regexp engine
bm("regexp =~ simple")           { 50_000.times { "foo bar 123" =~ /\d+/ } }
bm("regexp scan \\w+@\\w+\\.com") { 5.times { text.scan(/\w+@\w+\.com/) } }
bm("regexp scan \\w+@")          { 5.times { text.scan(/\w+@/) } }
bm("regexp scan @\\w+")          { 5.times { text.scan(/@\w+/) } }
bm("regexp scan [a-z]+")         { 5.times { text.scan(/[a-z]+/) } }
bm("regexp gsub [aeiou]")        { 5.times { text.gsub(/[aeiou]/, "*") } }
bm("regexp /i long, no match")   { 200.times { text =~ /ZZZ/i } }
bm("regexp split [ ,]+")         { 20.times { text.split(/[ ,]+/) } }
# regexps as Rails and Rack use them
bm("blank? \\A[[:space:]]*\\z")   { strs.each { |s| s.match?(/\A[[:space:]]*\z/) } }
bm("underscore gsubs")           { words.each { |w| w.gsub(/([A-Z\d]+)([A-Z][a-z])/, '\1_\2').gsub(/([a-z\d])([A-Z])/, '\1_\2').downcase } }
bm("camelize sub/gsub")          { words.each { |w| w.sub(/^[a-z\d]*/) { $&.capitalize }.gsub(/(?:_|(\/))([a-z\d]*)/i) { "#{$1}#{$2.capitalize}" } } }
bm("email \\A[^@\\s]+@[^@\\s]+\\z") { strs.each { |s| s.match?(/\A[^@\s]+@[^@\s]+\z/) } }
bm("query split [&;] *")         { strs.each { |s| s.split(/[&;] */n) } }
bm("route =~ captures")          { strs.each { |s| s =~ %r{\A/users/(\d+)(?:/(\w+))?\z} } }
bm("unescape %XX gsub")          { strs.each { |s| s.gsub(/%[0-9a-fA-F]{2}/) { |m| m[1, 2].hex.chr } } }
bm("html escape gsub hash")      { 20.times { html.gsub(/[&<>"']/, "&" => "&amp;", "<" => "&lt;", ">" => "&gt;", '"' => "&quot;", "'" => "&#39;") } }
bm("html attr scan")             { 20.times { html.scan(/(\w+)="([^"]*)"/) } }
bm("tokenize \\w+|[^\\w\\s]")     { 10.times { html.scan(/\w+|[^\w\s]/) } }
bm("log line =~ 4 captures")     { 3000.times { log =~ /Started (\w+) "([^"]+)" for ([\d.]+) at (.+)$/ } }

# numbers
bm("str to_f/to_i")              { 100_000.times { "3.14159".to_f; "12345".to_i } }
bm("float to_s")                 { 100_000.times { |i| (i * 1.1).to_s } }
bm("format %f/%d/%s")            { 50_000.times { |i| format("%.3f %05d %s", i * 0.5, i, "x") } }
bm("float round/floor")          { 200_000.times { |i| (i / 3.0).round; (i / 3.0).floor } }
bm("bigint mul/to_s")            { 20.times { (3**5000 * 7**4000).to_s } }
bm("bigint fact 2000")           { 3.times { (1..2000).inject(:*) } }
bm("bigint gcd/divmod")          { a = 3**3000; b = 7**2000; 200.times { a.gcd(b); a.divmod(b) } }
bm("rational sum 1/i")           { r = Rational(0); 2_000.times { |i| r += Rational(1, i + 1) } }

# String, Hash, Array
bm("string ops")                 { 50_000.times { |i| s = "abc" * 3; s << i.to_s; s.upcase; s.include?("bc") } }
bm("hash int set/get")           { h = {}; 100_000.times { |i| h[i] = i }; 100_000.times { |i| h[i] } }
bm("hash str keys, ==")          { h = {}; 50_000.times { |i| h["k#{i}"] = i }; h == h.dup }
bm("array sort_by")              { a = (1..50_000).map { |i| (i * 7919) % 10007 }; a.sort_by { |x| -x } }
