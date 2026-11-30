# ORuby AOT benchmark suite: the same file runs under the interpreter and as
# compiled Go (compiler/bench_aot_test.go compares them). Each line printed is
# "<name> <milliseconds> ms <result>"; the results of both runs must agree.
# Sizes are small on purpose (a 16 GB laptop must cope).

def t(name)
  s = Process.clock_gettime(Process::CLOCK_MONOTONIC)
  r = yield
  puts "#{name.ljust(16)} #{((Process.clock_gettime(Process::CLOCK_MONOTONIC) - s) * 1000).round.to_s.rjust(5)} ms  #{r}"
end

def fib(n)
  return n if n < 2
  fib(n - 1) + fib(n - 2)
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

def times_push(n)
  a = []
  n.times { |i| a << i * i }
  a.size
end

def range_sum(n)
  s = 0
  (1..n).each { |i| s += i * 2 }
  s
end

def map_select(n)
  a = []
  (0...n).each { |i| a << i }
  m = a.map { |x| x * 3 }
  q = m.select { |x| x.even? }
  q.size
end

def inject_sum(n)
  a = []
  n.times { |i| a << i }
  a.inject(0) { |acc, x| acc + x }
end

def each_with_index_sum(n)
  a = []
  n.times { |i| a << i }
  s = 0
  a.each_with_index { |x, i| s += x * (i % 7) }
  s
end

def str_build(n)
  buf = +""
  n.times { |i| buf << "ab" << i.to_s }
  buf.size
end

def str_interp(n)
  c = 0
  n.times { |i| c += "item-#{i}".size }
  c
end

def greet_len(name, n)
  c = 0
  n.times { |i| c += ("Hello, " + name + "!").size }
  c
end

def hash_count(n)
  h = {}
  n.times { |i| k = i % 100; h[k] = (h[k] || 0) + 1 }
  h.size
end

def hash_sym(n)
  h = { a: 0, b: 0 }
  n.times { |i| h[:a] += i; h[:b] += 1 }
  h[:a] + h[:b]
end

def words(n)
  w = %w[apple banana cherry apple banana apple]
  c = Hash.new(0)
  n.times { |i| c[w[i % 6]] += 1 }
  c["apple"]
end

N = 300_000
t("fib(27)")            { fib(27) }
t("sieve 2M")           { sieve_count(2_000_000) }
t("times_push")         { times_push(N) }
t("range_sum")          { range_sum(N) }
t("map_select")         { map_select(N) }
t("inject_sum")         { inject_sum(N) }
t("each_with_index")    { each_with_index_sum(N) }
t("str_build")          { str_build(N) }
t("str_interp")         { str_interp(N) }
t("string param")       { greet_len("World", N) }
t("hash_count")         { hash_count(N) }
t("hash_sym")           { hash_sym(N) }
t("word count")         { words(N) }
