package pure

import "testing"

func TestHashDeleteGo(t *testing.T) {
	got, err := run(t, `h = {a: 1, b: 2}
p h.delete(:a), h.delete(:zz), h.delete(:zz) { |k| [:blk, k] }, h.delete(:b) { :never }, h
f = {x: 1}.freeze
begin; f.delete(:x); rescue => e; p e.class; end
class H2 < Hash; end
i = H2.new; i[:k] = 5
p i.delete(:k), i.delete(:k)
`)
	want := "1\nnil\n[:blk, :zz]\n2\n{}\nFrozenError\n5\nnil\n"
	// p with several args prints one per line
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}

func TestTypedSort(t *testing.T) {
	got, err := run(t, `p [3,1,2].sort, [2.5,1.5].sort, %w[b a c].sort, [:b,:a,:c].sort
p %w[bb a ccc].sort_by(&:size), [:b,:a].sort_by { |x| x }, [[2,:b],[1,:a]].sort_by(&:last)
p [3,1,2].sort { |a,b| b<=>a }, [1,2.5,2].sort
begin; [1.0,Float::NAN].sort; rescue => e; p e.class; end
class Integer; alias old_cmp <=>; def <=>(o); -old_cmp(o); end; end
p [1,2,3].sort, [1,2,3].sort_by { |x| x }
class S2 < String; def <=>(o); -super; end; end
p [S2.new("a"), S2.new("b")].sort.map(&:to_s)
# String#<=> asks the redefined Integer#<=>, whose -nil fails (as MRI)
begin; [1,"a"].sort; rescue => e; p e.class; end
`)
	want := "[1, 2, 3]\n[1.5, 2.5]\n[\"a\", \"b\", \"c\"]\n[:a, :b, :c]\n[\"a\", \"bb\", \"ccc\"]\n[:a, :b]\n[[1, :a], [2, :b]]\n[3, 2, 1]\n[1, 2, 2.5]\nArgumentError\n[3, 2, 1]\n[3, 2, 1]\n[\"b\", \"a\"]\nNoMethodError\n"
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}

func TestCaseEqualAndBuiltinSites(t *testing.T) {
	got, err := run(t, `
class PrivEq
  private
  def ===(other); other == :secret; end
end
pe = PrivEq.new
p(case :secret; when pe; :matched; else :no; end)

m = Module.new
c = Class.new { include m }
p(case c.new; when m; :mod; else :no; end)
p(case "abc"; when "abc"; :str; else :no; end)
p(case :sym; when :sym; :sym; else :no; end)

# Inline builtins + redefinition check
h = {a: 1}
h2 = Hash.new { |hh, k| hh[k] = k.to_s }
a = [10, 20, 30]
s = "hello"
p h[:a], h[:missing], h.key?(:a), h.empty?, h2[:x]
p a[1], a[-1], a[9], a.empty?
p s.to_s.equal?(s), s == "hello", s.empty?, :foo.name
p s.is_a?(String), s.nil?, !nil, s.class == String

class String
  def empty?; :redefined; end
end
p s.empty?
`)
	want := ":matched\n:mod\n:str\n:sym\n1\nnil\ntrue\nfalse\n\"x\"\n20\n30\nnil\nfalse\ntrue\ntrue\nfalse\n\"foo\"\ntrue\nfalse\ntrue\ntrue\n:redefined\n"
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}

func TestMethodOwnerModule(t *testing.T) {
	got, err := run(t, `
module SubMod
  def from_sub; :ok; end
end
module Mod
  include SubMod
  def from_mod; :ok; end
end
class Cls
  include Mod
end
p Cls.instance_method(:from_mod).owner == Mod
p Cls.instance_method(:from_sub).owner == SubMod
p Cls.new.method(:from_sub).owner == SubMod
p Mod.ancestors.include?(Cls.instance_method(:from_sub).owner)
`)
	want := "true\ntrue\ntrue\ntrue\n"
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}

func TestCachedHashSendRunsOneLookupBeforeDefault(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	_, err := mrb.LoadIrepBytes(compile(t, `
class CachedHashKey
  def hash
    $cached_hash_lookups += 1
    17
  end
end
$cached_hash_lookups = 0
$cached_hash_defaults = 0
$cached_hash = Hash.new { |_hash, _key| $cached_hash_defaults += 1; 42 }
$cached_hash[CachedHashKey.new] = 1
$cached_hash_missing = CachedHashKey.new
`, false))
	if err != nil {
		t.Fatal(err)
	}
	lookups := mrb.Intern("$cached_hash_lookups")
	defaults := mrb.Intern("$cached_hash_defaults")
	ir := &Irep{Nlocals: 1, Nregs: 4, Syms: []MrbSym{
		mrb.Intern("$cached_hash"), mrb.Intern("$cached_hash_missing"), mrb.Intern("[]"),
	}, Iseq: []byte{
		byte(OpGETGV), 1, 0,
		byte(OpGETGV), 2, 1,
		byte(OpSEND), 1, 2, 1,
		byte(OpRETURN), 1,
	}}
	for i := 0; i < 2; i++ {
		mrb.GVSet(lookups, IntValue(0))
		mrb.GVSet(defaults, IntValue(0))
		v, err := mrb.RunIrep(ir)
		if err != nil || v.Int() != 42 {
			t.Fatalf("lookup %d returned %v, %v", i+1, v, err)
		}
		if got, calls := mrb.GVGet(lookups).Int(), mrb.GVGet(defaults).Int(); got != 1 || calls != 1 {
			t.Fatalf("lookup %d made %d hash calls and %d default calls, want one each", i+1, got, calls)
		}
	}
}

func TestSymbolEqualityIsIndependentOfOrdering(t *testing.T) {
	got, err := run(t, `
class Symbol
  def <=>(other) = 0
end
p [[:one].include?(:two), :one == :two, :one === :two]
class Symbol
  def ==(other) = true
end
p [[:one].include?(:two), :one == :two, :one === :two]
`)
	want := "[false, false, false]\n[true, true, false]\n"
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}
