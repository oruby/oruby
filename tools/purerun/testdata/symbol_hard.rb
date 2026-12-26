# Hard cases for Symbol (no # class: header)

class ToIntOk
  def initialize(n); @n = n; end
  def to_int; @n; end
end

class ToIntBad
  def to_int; "bad"; end
end

class SymReceiver
  def zero; :z; end
  def one(x); x * 2; end
  def two(a, b); a + b; end
  def kw(a:, b: 10); [a, b]; end
  def priv_m; :secret; end
  private :priv_m
end

# --- Special / empty / UTF-8 / binary symbols ---
t("empty: empty? is true") { :"".empty? }
t("empty: length is 0") { :"".length }
t("empty: inspect") { :"".inspect }
t("utf8: length counts chars not bytes") { :"héllo 🌍".length }
t("utf8: size counts chars not bytes") { :"héllo 🌍".size }
t("utf8: encoding is UTF-8") { :"héllo".encoding.name }
t("ascii: encoding is US-ASCII") { :hello.encoding.name }
t("inspect: spaces quoted") { :"hello world".inspect }
t("inspect: newline escaped") { :"a\nb".inspect }
t("inspect: operator") { :+.inspect }
t("inspect: ivar") { :@foo.inspect }
t("inspect: cvar") { :@@foo.inspect }
t("inspect: gvar") { :$foo.inspect }
t("inspect: predicate and bang") { [:foo?.inspect, :foo!.inspect] }
t("inspect: starts with digit") { :"123".inspect }
t("inspect: setter") { :foo=.inspect }
t("inspect: aref") { :[].inspect }
t("inspect: aset") { :[]=.inspect }

# --- to_proc ---
t("to_proc: map with 1-arg method") { %w[a bb ccc].map(&:length) }
t("to_proc: map with 0-arg method on receiver") { [SymReceiver.new].map(&:zero) }
t("to_proc: reduce with binary operator") { [1, 2, 3, 4].reduce(&:+) }
t("to_proc: call with keyword args") { :kw.to_proc.call(SymReceiver.new, a: 1, b: 2) }
t("to_proc: call with multiple args") { :two.to_proc.call(SymReceiver.new, 3, 4) }
t("to_proc: call with no args raises ArgumentError") { :to_s.to_proc.call }
t("to_proc: private method raises NoMethodError") { :priv_m.to_proc.call(SymReceiver.new) }
t("to_proc: arity is -1") { :to_s.to_proc.arity }
t("to_proc: lambda? is false") { :to_s.to_proc.lambda? }
t("to_proc: select with predicate") { [1, 2, 3, 4].select(&:even?) }
t("to_proc: frozen symbol works") { :upcase.freeze.to_proc.call("abc") }

# --- [] / slice ---
t("[]: positive integer index") { :abcdef[1] }
t("[]: negative integer index") { :abcdef[-1] }
t("[]: out of range index returns nil") { :abc[10] }
t("[]: start and length") { :abcdef[2, 3] }
t("[]: negative start and length") { :abcdef[-3, 2] }
t("[]: float index truncated") { :abcdef[1.9] }
t("[]: to_int index") { :abcdef[ToIntOk.new(2)] }
t("[]: to_int returning wrong type") { :abcdef[ToIntBad.new] }
t("[]: endless range") { :abcdef[2..] }
t("[]: beginless inclusive range") { :abcdef[..2] }
t("[]: beginless exclusive range") { :abcdef[...2] }
t("[]: negative range") { :abcdef[-3..-1] }
t("[]: UTF-8 multibyte range") { :"héllo"[1..3] }
t("[]: regexp match") { :hello123[/\d+/] }
t("[]: regexp with group index") { :hello123[/([a-z]+)(\d+)/, 2] }
t("[]: regexp with named capture") { :hello123[/(?<n>\d+)/, :n] }
t("slice: missing regexp returns nil") { :hello.slice(/\d+/) }
t("slice: string argument") { :abcdef.slice("cd") }

# --- match / match? / =~ ---
t("match: with offset") { :abcabc.match(/b/, 2).begin(0) }
t("match: negative offset") { :abcabc.match(/b/, -3).begin(0) }
t("match: sets $~") {
  :foo123.match(/(\d+)/)
  $1
}
t("match?: true with offset") { :hello.match?(/lo/, 2) }
t("match?: false with offset past match") { :hello.match?(/he/, 1) }
t("=~: regexp returns index") { :hello123 =~ /\d+/ }
t("=~: non-matching returns nil") { :hello =~ /\d+/ }
t("=~: string raises TypeError") { :hello =~ "he" }

# --- start_with? / end_with? ---
t("start_with?: multiple strings") { :foobar.start_with?("xx", "foo") }
t("start_with?: regexp") { :foobar.start_with?(/f..b/) }
t("start_with?: false") { :foobar.start_with?("bar") }
t("end_with?: multiple strings") { :foobar.end_with?("xx", "bar") }
t("end_with?: false") { :foobar.end_with?("foo") }

# --- Case conversions ---
t("upcase: basic") { :hello.upcase }
t("upcase: ascii option on UTF-8") { :"héllo".upcase(:ascii) }
t("downcase: basic") { :HELLO.downcase }
t("downcase: fold option on sharp s") { :"Straße".downcase(:fold) }
t("capitalize: basic") { :hELLO.capitalize }
t("capitalize: ascii option on UTF-8") { :"éBC".capitalize(:ascii) }
t("swapcase: UTF-8") { :"HéLLo".swapcase }

# --- Comparisons & identity ---
t("<=>: less than") { :apple <=> :banana }
t("<=>: equal") { :apple <=> :apple }
t("<=>: non-symbol returns nil") { :apple <=> "apple" }
t("casecmp: equal ignores case") { :ABC.casecmp(:abc) }
t("casecmp: less than") { :abc.casecmp(:abd) }
t("casecmp: non-symbol returns nil") { :abc.casecmp("abc") }
t("casecmp?: true") { :Hello.casecmp?(:hello) }
t("casecmp?: false") { :Hello.casecmp?(:world) }
t("casecmp?: non-symbol returns nil") { :Hello.casecmp?("hello") }
t("==: symbol not equal to string") { :abc == "abc" }
t("eql?: symbol not eql to string") { :abc.eql?("abc") }
t("===: matches same symbol") { :abc === :abc }
t("===: does not match string") { :abc === "abc" }

# --- name / to_s / id2name / intern / to_sym / succ ---
t("name: returns frozen string") { :hello.name.frozen? }
t("name: same object across calls") { :hello.name.equal?(:hello.name) }
t("to_s: returns frozen string in Ruby 3+/4.1") { :hello.to_s.frozen? }
t("id2name: equals to_s") { :hello.id2name == :hello.to_s }
t("intern: returns self") { :hello.intern.equal?(:hello) }
t("to_sym: returns self") { :hello.to_sym.equal?(:hello) }
t("succ: increments symbol") { :ab.succ }
t("next: carries across z") { :az.next }
t("succ: empty symbol") { :"".succ }

# --- Chained combinations ---
t("chain: upcase slice start_with?") { :hello_world.upcase[0..4].start_with?("HEL") }
t("chain: map to_proc on symbols") { %i[foo bar baz].map(&:upcase).map(&:to_s).join("-") }
