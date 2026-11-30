package compiler_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/compiler"
)

// compileLocalArrays compiles src and returns the generated source of the
// first module, plus the working directory (go.mod written) to build in.
func compileLocalArrays(t *testing.T, src string) (string, string) {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	scriptPath := filepath.Join(work, "app.rb")
	if err := os.WriteFile(scriptPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	comp := compiler.New(compiler.Options{PackageName: "main", Standalone: true})
	mainDir := filepath.Join(work, "main")
	if _, err := comp.CompilePackageDir(mrb, scriptPath, nil, nil, mainDir); err != nil {
		t.Fatalf("CompilePackageDir: %v", err)
	}
	mod0, err := os.ReadFile(filepath.Join(mainDir, "aot_mod_000.go"))
	if err != nil {
		t.Fatal(err)
	}
	modText := fmt.Sprintf("module aotlocalarr\n\ngo 1.27.0\n\nrequire github.com/oruby/oruby v0.0.0\n\nreplace github.com/oruby/oruby => %s\n", root)
	if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte(modText), 0o644); err != nil {
		t.Fatal(err)
	}
	if sum, err := os.ReadFile(filepath.Join(root, "go.sum")); err == nil {
		_ = os.WriteFile(filepath.Join(work, "go.sum"), sum, 0o644)
	}
	return string(mod0), work
}

func buildAndRun(t *testing.T, work string) string {
	t.Helper()
	bin := filepath.Join(work, "bin")
	build := exec.Command("go", "build", "-o", bin, "./main")
	build.Dir = work
	build.Env = append(os.Environ(), "CGO_ENABLED=1", "GOFLAGS=-mod=mod", "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, out)
	}
	out, err := exec.Command(bin).CombinedOutput()
	if err != nil {
		t.Fatalf("compiled binary failed: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

const localArraySrc = `
# Arrays a method makes and never lets out are Go slices in its typed function.
def squares(n)
  a = []
  i = 0
  while i < n
    a << i * i
    i += 1
  end
  a
end

def sieve_count(n)
  flags = Array.new(n + 1, true)
  flags[0] = false
  flags[1] = false
  i = 2
  while i * i <= n
    if flags[i]
      j = i * i
      while j <= n
        flags[j] = false
        j += i
      end
    end
    i += 1
  end
  count = 0
  k = 0
  while k <= n
    count += 1 if flags[k]
    k += 1
  end
  count
end

def primes(n)
  out = []
  flags = Array.new(n + 1, true)
  i = 2
  while i <= n
    if flags[i]
      out << i
      j = i * i
      while j <= n
        flags[j] = false
        j += i
      end
    end
    i += 1
  end
  out
end

def flags_to(n)
  a = Array.new(n, false)
  a[1] = true if n > 1
  a
end

def lit(n)
  a = [1.5, 2.5]
  a << n.to_f
  a[0] + a[2] + a.size
end

def fsum(n)
  a = Array.new(n, 0.5)
  i = 0
  s = 0.0
  while i < a.size
    s += a[i]
    i += 1
  end
  s
end

def empty_float(n)
  a = []
  a << 1.25 if n > 0
  a
end

# type-unstable or out of range: the generic code must answer
def oob(n)
  a = [1, 2, 3]
  a[n]
end

def grow(n)
  a = []
  a[n] = 1
  a.size
end

def neg(n)
  Array.new(n, 0).size
end

def mixed(n)
  a = [1]
  a << 2.5
  a.size + n
end

def leaks(n)
  a = [n, n]
  a.freeze
  a.frozen? ? 1 : 0
end

def zeros_sum(n)
  a = Array.new(n, 7)
  a[0] + a.size
end

def setter(n)
  a = [0, 0]
  a[1] = n
  a[1]
end

def sizer(n)
  a = [1, 2, 3]
  a.size + n
end

def pusher(n)
  a = []
  a << n
  a << n
  a[0] + a[1]
end

# Strings a method builds and does not let out are Go byte slices
def lstr_build(n)
  buf = +""
  n.times { |i| buf << "ab" << i.to_s }
  buf
end

def lstr_size(n)
  c = 0
  n.times { |i| c += "item-#{i}".size }
  c
end

def lstr_make(n)
  s = "x"
  s << "yz"
  s << n.to_s
  s
end

def lstr_digits(n)
  n.to_s
end

def lstr_utf8(n)
  s = "é"
  s << "ž"
  s << n.to_s
  s.size * 100 + s.bytesize
end

def lstr_empty(n)
  s = +""
  e1 = s.empty?
  s << "a"
  e2 = s.empty?
  (e1 && !e2) ? n : 0
end

def lstr_ascii_then(n)
  s = n.to_s
  s << "x"
  s
end

def lstr_sizer(n)
  s = "abc"
  s << n.to_s
  s.size
end

def lstr_tos(n)
  n.to_s.size
end

# String parameters are read as bytes; == and + on strings stay in Go
def sp_greet(name)
  "Hello, " + name + "!"
end

def sp_interp(name, n)
  "#{name}-#{n}"
end

def sp_len(s)
  s.size
end

def sp_eq(s)
  s == "abc" ? 1 : 0
end

def sp_neq(a, b)
  a != b ? 1 : 0
end

def sp_empty(s)
  s.empty? ? 0 : s.bytesize
end

def sp_utf8(s)
  s.size * 10 + s.bytesize
end

def sp_build(s, n)
  out = +""
  n.times { out << s << "," }
  out
end

# Range#each, map and select inline into loops
def rg_sum(n)
  s = 0
  (1..n).each { |i| s += i }
  (0...n).each { |i| s += 1 }
  s
end

def rg_empty(n)
  s = 0
  (5..n).each { |i| s += 1 }
  s
end

def rg_map(n)
  a = [1, 2, 3]
  b = a.map { |x| x * n }
  b
end

def rg_select(n)
  a = [1, 2, 3, 4, 5]
  c = a.select { |x| x > n }
  c
end

def rg_both(n)
  a = []
  (1..n).each { |i| a << i }
  m = a.map { |x| x * x }
  q = m.select { |x| x.odd? }
  q.size * 1000 + m.size
end

def rg_fmap(n)
  a = [1, 2]
  a.map { |x| x.to_f * 0.5 + n }
end

def rg_smap(n)
  a = [1, 2, 3]
  a.map { |x| x.to_s }
end

def rg_value_used(n)
  r = (1..n)
  r.each { |i| i }
  r
end

# proc.call runs compiled blocks and lambdas from Go
def pc_lambda(n)
  total = 0
  add = ->(x) { total += x }
  n.times { |i| add.call(i) }
  total
end

def pc_two(n)
  f = ->(a, b) { a * b + 1 }
  f.call(n, 3) + f.(2, 2) + f[1, 1]
end

def pc_proc_splat(n)
  pr = proc { |a, b| [a, b] }
  [pr.call([1, 2]), pr.call(1), pr.call(1, 2, 3), pr.call, n]
end

def pc_lambda_return(n)
  l = lambda { |x| return x * 2 if x > 1; 0 }
  [l.call(n), l.call(0)]
end

def pc_next(n)
  pr = proc { |x| next 7 if x > 1; x }
  [pr.call(n), pr.call(0)]
end

def pc_break_proc(n)
  pr = proc { |x| break x }
  begin
    pr.call(n)
  rescue LocalJumpError
    :local_jump
  end
end

def pc_arity(n)
  l = ->(a, b) { a + b }
  begin
    l.call(n)
  rescue ArgumentError => e
    e.message
  end
end

def pc_raise(n)
  l = ->(x) { raise "boom #{x}" }
  begin
    l.call(n)
  rescue => e
    e.message
  end
end

def pc_self(n)
  l = -> { self.class }
  l.call
end

def pc_method_to_proc(n)
  m = 5.method(:+).to_proc
  m.call(n)
end

def pc_counter
  count = 0
  inc = -> { count += 1 }
  3.times { inc.call }
  count
end

# next, break, each_with_index and inject in inlined blocks
def nb_loop(n)
  s = 0
  n.times { |i| next if i.odd?; break if i > 6; s += 1 }
  s
end

def nb_each(n)
  a = [5, 6, 7, 8]
  t = 0
  a.each { |x| next if x == 6; t += x }
  t + n
end

def nb_range(n)
  s = 0
  (1..n).each { |i| break if i > 3; s += i }
  s
end

def nb_break_used(n)
  r = n.times { |i| break 99 if i == 2 }
  r
end

def ewi_sum(n)
  a = [10, 20, 30]
  s = 0
  a.each_with_index { |x, i| s += x * i }
  s + n
end

def inj_sum(n)
  a = [1, 2, 3, 4]
  a.inject(n) { |acc, x| acc + x }
end

def inj_float(n)
  a = [0.5, 1.5]
  a.inject(0.0) { |acc, x| acc + x * n }
end

def inj_empty(n)
  a = []
  a << n
  a.inject(100) { |acc, x| acc + x }
end

# Arrays of Strings and String keys of a local Hash
def ws_count(n)
  w = %w[apple banana cherry apple banana apple]
  c = Hash.new(0)
  n.times { |i| c[w[i % 6]] += 1 }
  c
end

def ws_apple(n)
  w = %w[apple banana apple]
  c = Hash.new(0)
  n.times { |i| c[w[i % 3]] += 1 }
  c["apple"]
end

def ws_arr(n)
  a = ["x", "y"]
  a << n.to_s
  a
end

def ws_alias(n)
  s = "a"
  a = [s, s]
  a[0] << "b"
  a
end

def ws_key(s)
  h = {}
  h[s] = 1
  h[s] += 1
  h
end

def ws_has(s)
  h = { "k" => 5 }
  h.key?(s) ? 1 : 0
end

def ws_len(n)
  a = ["abc", "de"]
  a << "f"
  a[0].size + a[1].size + a[2].size + a.size
end

# Hashes a method builds and does not let out are Go maps with insertion order
def lh_count(n)
  h = {}
  n.times { |i| k = i % 100; h[k] = (h[k] || 0) + 1 }
  h.size
end

def lh_sym(n)
  h = { a: 0, b: 0 }
  n.times { |i| h[:a] += i; h[:b] += 1 }
  h[:a] + h[:b]
end

def lh_counts(n)
  c = Hash.new(0)
  n.times { |i| c[i % 3] += 1 }
  c
end

def lh_order(n)
  h = {}
  h[5] = 1
  h[3] = 2
  h[5] = 3
  h[9] = n
  h
end

def lh_syms(n)
  h = {}
  h[:x] = n
  h[:y] = n * 2
  h[:x] += 1
  h
end

def lh_float(n)
  h = { a: 0.5 }
  h[:b] = n.to_f
  h[:a] += 1.5
  h
end

def lh_key(n)
  h = {}
  h[1] = 10
  [h.key?(1), h.key?(2), h.size, h.empty?].size + (h.key?(1) ? n : 0)
end

def lh_miss(n)
  h = {}
  h[1] = n
  h[2]
end

def lh_default_float(n)
  h = Hash.new(0.5)
  h[1] += n.to_f
  h
end

def lh_empty(n)
  {}
end

def lh_lit(n)
  h = { 1 => 10, 2 => 20 }
  h[1] + h[2] + n
end

# strings and hashes through the faster generic paths
def build_str(n)
  buf = +""
  n.times { |i| buf << "ab" << i.to_s }
  buf
end

def interp(i)
  "item-#{i}-x"
end

def lit_push
  x = []
  2.times { x << "ab" }
  x
end

def hash_big(n)
  h = {}
  n.times { |i| h[i] = i * 2 }
  [h[3], h[n - 1], h[n], h.size]
end

def hash_str(k)
  h = {}
  h[k] = 1
  h[k] += 1
  h
end

raise "lstr_build" unless lstr_build(3) == "ab0ab1ab2" && lstr_build(0) == "" && lstr_build(12) == (0...12).map { |i| "ab#{i}" }.join
raise "lstr_build enc" unless lstr_build(2).encoding == Encoding::UTF_8
raise "lstr_size" unless lstr_size(12) == (0...12).sum { |i| "item-#{i}".size } && lstr_size(0) == 0
raise "lstr_make" unless lstr_make(42) == "xyz42" && lstr_make(-1) == "xyz-1" && lstr_make(1).encoding == Encoding::UTF_8
mk1 = lstr_make(1)
mk1 << "!"
raise "lstr result is independent and mutable" unless mk1 == "xyz1!" && lstr_make(1) == "xyz1" && !lstr_make(1).equal?(lstr_make(1))
raise "lstr_digits" unless lstr_digits(7) == "7" && lstr_digits(-30) == "-30" && lstr_digits(7).encoding == Encoding::US_ASCII
raise "lstr_utf8" unless lstr_utf8(5) == 305
raise "lstr_empty" unless lstr_empty(9) == 9
raise "lstr ascii tagged << falls back" unless lstr_ascii_then(5) == "5x" && lstr_ascii_then(5).encoding == Encoding::US_ASCII
raise "lstr_sizer" unless lstr_sizer(12) == 5 && lstr_tos(12345) == 5
big_s = lstr_build(20_000)
raise "lstr big" unless big_s.size == 20_000 * 2 + (0...20_000).sum { |i| i.to_s.size }

raise "sp_greet" unless sp_greet("Bob") == "Hello, Bob!" && sp_greet("") == "Hello, !" && sp_greet("é") == "Hello, é!"
sp_in = +"Al"
raise "sp_greet leaves the argument alone" unless sp_greet(sp_in) == "Hello, Al!" && sp_in == "Al" && !sp_greet(sp_in).equal?(sp_in)
sp_err = begin; sp_greet(5); false; rescue TypeError; true; end
raise "sp_greet non-String falls back" unless sp_err
raise "sp_greet frozen" unless sp_greet("x".freeze) == "Hello, x!"
raise "sp_interp" unless sp_interp("a", 5) == "a-5" && sp_interp("é", -2) == "é--2"
raise "sp_interp non-String" unless sp_interp(:sym, 1) == "sym-1" && sp_interp(nil, 1) == "-1"
raise "sp_len" unless sp_len("héllo") == 5 && sp_len("") == 0 && sp_len([1, 2]) == 2
raise "sp_len binary" unless sp_len("é".b) == 2
raise "sp_eq" unless sp_eq("abc") == 1 && sp_eq("abd") == 0 && sp_eq("abc".b) == 1 && sp_eq(:abc) == 0
raise "sp_neq" unless sp_neq("a", "a") == 0 && sp_neq("a", "b") == 1
raise "sp_empty" unless sp_empty("") == 0 && sp_empty("héy") == 4
raise "sp_utf8" unless sp_utf8("éé") == 24
raise "sp_build" unless sp_build("ab", 3) == "ab,ab,ab," && sp_build("", 2) == ",,"
class SpSub < String; def size; 42; end; end
raise "sp subclass override is seen" unless sp_len(SpSub.new("abc")) == 42

raise "pc_lambda" unless pc_lambda(100) == 4950 && pc_lambda(0) == 0
raise "pc_two" unless pc_two(4) == 13 + 5 + 2
raise "pc_proc_splat" unless pc_proc_splat(9) == [[1, 2], [1, nil], [1, 2], [nil, nil], 9]
raise "pc_lambda_return" unless pc_lambda_return(5) == [10, 0]
raise "pc_next" unless pc_next(5) == [7, 0]
raise "pc_break_proc" unless pc_break_proc(3) == :local_jump
raise "pc_arity" unless pc_arity(1).include?("wrong number of arguments (given 1, expected 2)")
raise "pc_raise" unless pc_raise(4) == "boom 4"
raise "pc_self" unless pc_self(0) == Object
raise "pc_method_to_proc" unless pc_method_to_proc(2) == 7
raise "pc_counter" unless pc_counter == 3

raise "nb_loop" unless nb_loop(10) == 4 && nb_loop(2) == 1
raise "nb_each" unless nb_each(1) == 5 + 7 + 8 + 1
raise "nb_range" unless nb_range(10) == 6 && nb_range(2) == 3
raise "nb_break_used keeps the value" unless nb_break_used(5) == 99 && nb_break_used(1) == 1
raise "ewi_sum" unless ewi_sum(1) == 0 + 20 + 60 + 1
raise "inj_sum" unless inj_sum(10) == 20 && inj_sum(0) == 10
raise "inj_float" unless inj_float(2) == 4.0
raise "inj_empty" unless inj_empty(5) == 105

raise "rg_sum" unless rg_sum(4) == 10 + 4 && rg_sum(0) == 0
raise "rg_empty" unless rg_empty(3) == 0 && rg_empty(7) == 3
raise "rg_map" unless rg_map(10) == [10, 20, 30] && rg_map(0) == [0, 0, 0] && rg_map(2).class == Array
raise "rg_select" unless rg_select(2) == [3, 4, 5] && rg_select(9) == [] && rg_select(0) == [1, 2, 3, 4, 5]
raise "rg_both" unless rg_both(5) == 3 * 1000 + 5 && rg_both(0) == 0
raise "rg_fmap" unless rg_fmap(1) == [1.5, 2.0]
raise "rg_smap" unless rg_smap(0) == ["1", "2", "3"]
raise "rg_value_used keeps the Range" unless rg_value_used(3) == (1..3)

raise "ws_count" unless ws_count(6) == { "apple" => 3, "banana" => 2, "cherry" => 1 } && ws_count(6).keys == ["apple", "banana", "cherry"]
raise "ws_count keys frozen, default kept" unless ws_count(6).keys.all?(&:frozen?) && ws_count(6)["zzz"] == 0 && ws_count(0) == {}
raise "ws_apple" unless ws_apple(9) == 6 && ws_apple(0) == 0
raise "ws_arr" unless ws_arr(7) == ["x", "y", "7"] && ws_arr(7)[2].encoding == Encoding::US_ASCII && ws_arr(7)[0].encoding == Encoding::UTF_8
wa = ws_alias(0)
raise "ws_alias keeps one object" unless wa == ["ab", "ab"] && wa[0].equal?(wa[1])
raise "ws_key" unless ws_key("k") == { "k" => 2 } && ws_key("é") == { "é" => 2 }
raise "ws_key leaves the key" unless (wk = +"abc"; ws_key(wk); wk == "abc" && !wk.frozen?)
raise "ws_has" unless ws_has("k") == 1 && ws_has("z") == 0 && ws_has(:k) == 0
raise "ws_len" unless ws_len(0) == 3 + 2 + 1 + 3

raise "lh_count" unless lh_count(1000) == 100 && lh_count(5) == 5 && lh_count(0) == 0
raise "lh_sym" unless lh_sym(5) == 15
raise "lh_counts" unless lh_counts(7) == { 0 => 3, 1 => 2, 2 => 2 } && lh_counts(7).default == 0 && lh_counts(7)[99] == 0
raise "lh_order" unless lh_order(4).to_a == [[5, 3], [3, 2], [9, 4]]
raise "lh_syms" unless lh_syms(3) == { x: 4, y: 6 } && lh_syms(3).keys == [:x, :y]
raise "lh_float" unless lh_float(2) == { a: 2.0, b: 2.0 } && lh_float(2)[:b].class == Float
raise "lh_key" unless lh_key(7) == 11
raise "lh_miss" unless lh_miss(1).nil?
raise "lh_default_float" unless lh_default_float(2) == { 1 => 2.5 } && lh_default_float(2).default == 0.5
raise "lh_empty" unless lh_empty(1) == {} && lh_empty(1).class == Hash
raise "lh_lit" unless lh_lit(1) == 31
lh_r = lh_counts(2)
lh_r[7] = :other
raise "lh result is a real mutable Hash" unless lh_r == { 0 => 1, 1 => 1, 7 => :other }

raise "build_str" unless build_str(3) == "ab0ab1ab2" && build_str(12) == (0...12).map { |i| "ab#{i}" }.join
raise "build_str encoding" unless build_str(3).encoding == Encoding::UTF_8
raise "interp" unless interp(5) == "item-5-x" && interp(-12) == "item--12-x" && interp(2**70) == "item-#{2**70}-x"
raise "interp float/nil/str" unless interp(1.5) == "item-1.5-x" && interp(nil) == "item--x" && interp("s") == "item-s-x"
raise "to_s encoding" unless 5.to_s.encoding == Encoding::US_ASCII && 5.to_s == "5" && (-7).to_s == "-7"
ws = +"é"
ws << 7.to_s
raise "utf8 << ascii digits" unless ws == "é7" && ws.encoding == Encoding::UTF_8 && ws.size == 2
xs = lit_push
xs[0] << "c"
raise "literal appended without a copy must stay intact" unless xs == ["abc", "ab"] && lit_push == ["ab", "ab"]
fa = "abc"
fa << "def"
raise "chilled literal append" unless fa == "abcdef"
fz_err = begin; "abc".freeze << "x"; false; rescue FrozenError; true; end
raise "frozen literal append" unless fz_err
raise "hash_big" unless hash_big(100) == [6, 198, nil, 100]
dh = Hash.new(5)
raise "hash default" unless dh[:q] == 5 && Hash.new { |_, k| k.to_s }[:z] == "z"
big_dh = Hash.new(9)
40.times { |i| big_dh[i] = i }
raise "large hash default" unless big_dh[100] == 9 && big_dh[7] == 7
fh = { a: 1 }.freeze
fh_err = begin; fh[:b] = 2; false; rescue FrozenError; true; end
raise "frozen hash store" unless fh_err
sk = +"key"
hs = hash_str(sk)
sk << "!"
raise "string key" unless hs == { "key" => 2 } && hs.keys[0].frozen?
raise "array key" unless ({ [1] => 2 }[[1]] == 2)

# singleton definitions at the top level are public (OP_SDEF), not the scope's private default
class SDefK; end
def SDefK.cm(x)
  x + 1
end
sd_obj = Object.new
def sd_obj.om
  5
end
raise "def Const.m" unless SDefK.cm(1) == 2 && SDefK.singleton_methods == [:cm]
raise "def obj.m" unless sd_obj.om == 5 && sd_obj.singleton_methods == [:om]

# blocks of core iterators inline into the typed loop
def times_push(n)
  a = []
  n.times { |i| a << i * i }
  a.size
end

def times_sum(n)
  s = 0
  n.times { |i| s += i }
  s
end

def loops3(n)
  s = 0
  n.times { |i| s += i }
  1.upto(n) { |j| s += j }
  n.downto(1) { |j| s -= 1 }
  s
end

def nested_times(n)
  s = 0
  n.times { |i| s += i }
  n.times { |i| s += 2 }
  s
end

def each_local(n)
  a = []
  n.times { |i| a << i * 2 }
  s = 0
  a.each { |x| s += x }
  s
end

def each_float(n)
  a = [0.5, 1.5]
  n.times { |i| a << i.to_f }
  t = 0.0
  a.each { |x| t += x }
  t
end

def times_value(n)
  r = n.times { |i| i }
  r
end

def no_param(n)
  c = 0
  n.times { c += 3 }
  c
end

def with_break(n)
  s = 0
  n.times { |i| break if i > 2; s += 1 }
  s
end

def next_in_block(n)
  s = 0
  n.times { |i| next if i.odd?; s += 1 }
  s
end

def block_local(n)
  s = 0
  n.times { |i| t = i * 2; s += t }
  s
end

# 1. results are real mruby Arrays
raise "squares" unless squares(5) == [0, 1, 4, 9, 16]
raise "squares empty" unless squares(0) == [] && squares(0).class == Array
sq = squares(3)
sq << :sym
raise "squares result is a plain Array" unless sq == [0, 1, 4, :sym]
raise "sieve" unless sieve_count(100) == 25 && sieve_count(1) == 0 && sieve_count(2) == 1
raise "primes" unless primes(30) == [2, 3, 5, 7, 11, 13, 17, 19, 23, 29]
raise "flags_to" unless flags_to(3) == [false, true, false] && flags_to(1) == [false]
raise "lit" unless lit(3) == 7.5
raise "fsum" unless fsum(4) == 2.0
raise "empty_float" unless empty_float(1) == [1.25] && empty_float(0) == []
big = squares(100_000)
raise "big" unless big.size == 100_000 && big.last == 99_999 * 99_999

# blocks inlined into typed loops answer as Ruby does
raise "times_push" unless times_push(5) == 5 && times_push(0) == 0
raise "times_sum" unless times_sum(5) == 10 && times_sum(0) == 0
raise "loops3" unless loops3(4) == (0 + 1 + 2 + 3) + (1 + 2 + 3 + 4) - 4
raise "nested_times" unless nested_times(3) == 3 + 6
raise "each_local" unless each_local(4) == 12
raise "each_float" unless each_float(3) == 0.5 + 1.5 + 0.0 + 1.0 + 2.0
raise "times_value" unless times_value(4) == 4
raise "no_param" unless no_param(3) == 9
raise "with_break" unless with_break(10) == 3
raise "next_in_block" unless next_in_block(5) == 3
raise "block_local" unless block_local(4) == 12
big_t = times_push(300_000)
raise "big times" unless big_t == 300_000

# 2. out of range, growth, negative size, mixed types: the generic code answers
raise "oob in" unless oob(1) == 2 && oob(-1) == 3
raise "oob nil" unless oob(5).nil?
raise "grow" unless grow(3) == 4
neg_err = begin; neg(-1); false; rescue ArgumentError; true; end
raise "neg" unless neg_err && neg(3) == 3
raise "mixed" unless mixed(10) == 12
raise "leaks" unless leaks(1) == 1

# 3. redefining an Array method the typed code relies on is seen at once
raise "zeros_sum" unless zeros_sum(3) == 10
raise "setter" unless setter(5) == 5
raise "sizer" unless sizer(1) == 4
raise "pusher" unless pusher(4) == 8

class Hash
  alias_method :__orig_hset, :[]=
  def []=(k, v)
    __orig_hset(k, v + 1000)
  end
end
raise "Hash#[]= redefined" unless lh_order(4).to_a == [[5, 1003], [3, 1002], [9, 1004]]

def Array.new(*a)
  [100]
end
raise "Array.new redefined" unless zeros_sum(3) == 101

class Array
  alias_method :__orig_aset, :[]=
  def []=(i, v)
    __orig_aset(i, v + 1)
  end
end
raise "[]= redefined" unless setter(5) == 6

class Array
  def size
    99
  end
end
raise "size redefined" unless sizer(1) == 100

class Array
  alias_method :__orig_push, :<<
  def <<(x)
    __orig_push(x + 100)
  end
end
raise "<< redefined" unless pusher(4) == 208 && squares(3) == [100, 101, 104]

class Proc
  alias_method :__orig_call, :call
  def call(*a)
    [:patched] + a
  end
end
raise "Proc#call redefined is seen" unless pc_lambda(3) == 0
class Proc
  alias_method :call, :__orig_call
end

class Range
  def each
    yield 100
    self
  end
end
raise "Range#each redefined" unless rg_sum(3) == 101

class Integer
  def times
    yield 100
    self
  end
end
raise "times redefined" unless times_sum(3) == 100 && no_param(3) == 3

class String
  alias_method :__orig_eqq, :==
  def ==(o)
    true
  end
end
raise "String#== redefined" unless sp_eq("zzz") == 1
class String
  alias_method :==, :__orig_eqq
end

class Integer
  def to_s
    "int"
  end
end
raise "Integer#to_s redefined" unless lstr_make(1) == "xyzint" && lstr_tos(5) == 3

class String
  def size
    99
  end
end
raise "String#size redefined" unless lstr_sizer(1) == 99

puts "LOCAL_ARRAYS_OK"
`

func TestLocalArraysAOT(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles and runs an AOT Go binary")
	}
	src, work := compileLocalArrays(t, localArraySrc)
	for _, want := range []string{
		"&aotLArr{i: ",
		"&aotLArr{f: ",
		"&aotLArr{b: ",
		"AotAryFromInt64s(",
		"AotAryFromFloat64s(",
		"AotAryFromBools(",
		"AotIdxArmed(oruby.AotIdxAryAset)",
		"AotAryPushRedefined()",
		"AotCoreConstOK(",
		"AotCoreClassOK(oruby.AotCoreIntTimes)",
		"&aotLStr{",
		"&aotLHash{",
		"AotIsPlainStr(",
		"aotBoxStrs(",
		"aotLStrPlus(",
		"AotHashFromLocal(",
		"AotIdxArmed(oruby.AotIdxHashAset)",
		"AotStrFromLocal(",
		"AotLocalStrSize(",
		"AotCoreClassOK(oruby.AotCoreAryEach)",
		"AotCoreClassOK(oruby.AotCoreRangeEach)",
		"AotCoreClassOK(oruby.AotCoreAryMap)",
		"AotCoreClassOK(oruby.AotCoreArySelect)",
		"AotCoreClassOK(oruby.AotCoreAryInject)",
		"AotCoreClassOK(oruby.AotCoreAryEachWithIndex)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("generated code missing %q", want)
		}
	}
	if got := buildAndRun(t, work); got != "LOCAL_ARRAYS_OK" {
		t.Fatalf("output = %q, want LOCAL_ARRAYS_OK", got)
	}
}

// An array that is passed on, stored or used by an unknown method escapes: the
// typed plan must not exist (the generic code runs, with real mruby Arrays).
func TestLocalArraysEscapeRejected(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	comp := compiler.New(compiler.Options{PackageName: "main"})
	out, err := comp.CompileRuby(mrb, `
def passes(n)
  a = [n, n]
  puts a
  n
end
def stores(n)
  a = [n]
  @keep = a
  n
end
def calls(n)
  a = [n, 2]
  a.reverse.size
end
def ok_local(n)
  a = [n, 2]
  a[0] + a[1]
end
`)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(out, "&aotLArr{"); got != 1 {
		t.Errorf("only ok_local keeps its array in Go, found %d allocations", got)
	}
}
