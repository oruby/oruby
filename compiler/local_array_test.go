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

Array.define_singleton_method(:new) { |*a| [100] }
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

class Integer
  def times
    yield 100
    self
  end
end
raise "times redefined" unless times_sum(3) == 100 && no_param(3) == 3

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
		"AotCoreClassOK(oruby.AotCoreAryEach)",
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
