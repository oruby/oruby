# Generates a random Ruby program in the shapes the AOT compiler specializes
# (numeric loops, inlined blocks, local arrays, strings, hashes, overflow
# edges). Every method is called with edge-case arguments and its result, or
# the exception it raised, is printed: the interpreter and the compiled program
# must print the same. Usage: ruby scripts/fuzz_aot_gen.rb SEED [METHODS]
seed = (ARGV[0] || 1).to_i
count = (ARGV[1] || 40).to_i
rng = Random.new(seed)
def pick(rng, a) a[rng.rand(a.size)] end

INT_OPS = %w[+ - * % & | ^]
CMP_OPS = %w[< <= > >= == !=]

def int_expr(rng, vars, depth = 0)
  r = rng.rand(10)
  if depth > 2 || r < 3
    return pick(rng, vars) if rng.rand(3) > 0
    return pick(rng, ["0", "1", "2", "3", "7", "10", "100", "-1", "-5", "255", "4611686018427387903", "9223372036854775807", "-9223372036854775808", "1000000007"])
  end
  case r
  when 3, 4, 5 then "(#{int_expr(rng, vars, depth + 1)} #{pick(rng, INT_OPS)} #{int_expr(rng, vars, depth + 1)})"
  when 6 then "(#{int_expr(rng, vars, depth + 1)} / #{pick(rng, ['2', '3', '7', '-3', vars[0]])})"
  when 7 then "(#{int_expr(rng, vars, depth + 1)} % #{pick(rng, ['2', '5', '9', '-4', vars[0]])})"
  when 8 then "-(#{int_expr(rng, vars, depth + 1)})"
  else "(#{int_expr(rng, vars, depth + 1)} #{pick(rng, %w[<< >>])} #{pick(rng, %w[0 1 2 5 31 63 64])})"
  end
end

def small(rng, vars) "((#{int_expr(rng, vars)}).abs % #{pick(rng, [5, 17, 40, 100])})" end
def cond(rng, vars) "#{int_expr(rng, vars)} #{pick(rng, CMP_OPS)} #{int_expr(rng, vars)}" end

TEMPLATES = [
  ->(g, v) { "  acc = 0\n  i = 0\n  while i < #{small(g, v)}\n    acc = acc #{pick(g, %w[+ - ^ |])} #{int_expr(g, v + ['i', 'acc'])}\n    i += 1\n  end\n  acc" },
  ->(g, v) { "  acc = #{int_expr(g, v)}\n  #{small(g, v)}.times { |i| acc += #{int_expr(g, v + ['i'])} }\n  acc" },
  ->(g, v) { "  acc = 0\n  #{pick(g, %w[1 0 -2])}.upto(#{small(g, v)}) { |i| next if #{cond(g, v + ['i'])}; break if i > #{small(g, v)}; acc += #{int_expr(g, v + ['i'])} }\n  acc" },
  ->(g, v) { "  acc = 0\n  (#{pick(g, %w[0 1 3])}..#{small(g, v)}).each { |i| acc = acc * 3 + (i #{pick(g, INT_OPS)} #{int_expr(g, v)}) }\n  acc" },
  ->(g, v) { "  a = []\n  #{small(g, v)}.times { |i| a << #{int_expr(g, v + ['i'])} }\n  #{pick(g, ['a', 'a.size', 'a[0]', 'a[-1]', "a[#{int_expr(g, v)} % 7]", 'a.map { |x| x * 2 }', 'a.select { |x| x.even? }', 'a.inject(0) { |s, x| s + x }', 'a.reverse', 'a.first(2)'])}" },
  ->(g, v) { "  a = Array.new(#{small(g, v)}, #{int_expr(g, v)})\n  a[#{pick(g, %w[0 1 -1 3 100])}] = #{int_expr(g, v)}\n  a.each_with_index { |x, i| a[i] = x + i if i < 5 }\n  a" },
  ->(g, v) { "  a = [#{int_expr(g, v)}, #{int_expr(g, v)}, #{int_expr(g, v)}]\n  s = 0\n  a.each { |x| next if x == #{int_expr(g, v)}; s += x }\n  [s, a.size, a.map { |x| x + 1 }]" },
  ->(g, v) { "  s = +\"\"\n  #{small(g, v)}.times { |i| s << \"#{pick(g, %w[ab é x- ž✓])}\" << i.to_s }\n  #{pick(g, ['s', 's.size', 's.bytesize', 's.empty?', 's == "x"'])}" },
  ->(g, v) { "  t = 0\n  #{small(g, v)}.times { |i| t += \"item-\#{i}-\#{#{int_expr(g, v)}}\".size }\n  t" },
  ->(g, v) { "  h = {}\n  #{small(g, v)}.times { |i| k = #{int_expr(g, v + ['i'])} % #{pick(g, %w[3 7 20])}; h[k] = (h[k] || 0) + 1 }\n  #{pick(g, ['h', 'h.size', 'h.keys', 'h[0]', 'h.key?(1)'])}" },
  ->(g, v) { "  h = Hash.new(#{pick(g, %w[0 5 -1])})\n  #{small(g, v)}.times { |i| h[i % 4] += i }\n  h" },
  ->(g, v) { "  h = { a: #{int_expr(g, v)}, b: 0 }\n  #{small(g, v)}.times { |i| h[:a] += i; h[:b] -= 1 }\n  h" },
  ->(g, v) { "  w = %w[x yy zzz x yy x]\n  c = Hash.new(0)\n  #{small(g, v)}.times { |i| c[w[i % 6]] += 1 }\n  c" },
  ->(g, v) { "  x = #{int_expr(g, v)}\n  #{pick(g, ['x.to_s', 'x.abs', 'x.even?', '(x * 1.5)', 'x.to_f / 3', 'x.divmod(7)', 'x.digits', '[x, x.succ]'])}" },
  ->(g, v) { "  if #{cond(g, v)}\n    #{int_expr(g, v)}\n  else\n    #{int_expr(g, v)}\n  end" },
  ->(g, v) { "  r = []\n  (1..#{small(g, v)}).each { |i| r << i * #{int_expr(g, v)} if i.odd? }\n  r.sum" },
  ->(g, v) { "  l = ->(x) { x + #{int_expr(g, v)} }\n  s = 0\n  #{small(g, v)}.times { |i| s += l.call(i) }\n  s" },
]

puts "# seed #{seed}"
names = []
count.times do |n|
  nv = rng.rand(2) + 1
  vars = nv == 1 ? ['p'] : %w[p q]
  puts "def m#{n}(#{vars.join(', ')})"
  puts pick(rng, TEMPLATES).call(rng, vars)
  puts "end\n\n"
  names << [n, nv]
end

ARGS = [[0, 0], [1, 2], [-3, 5], [7, -2], [100, 3], [4611686018427387903, 2], [-9223372036854775808, 1], [9223372036854775807, -1]]
puts "def show(label, args)\n  r = yield\n  puts \"\#{label}(\#{args.join(',')}) = \#{r.inspect}\"\nrescue StandardError => e\n  puts \"\#{label}(\#{args.join(',')}) raised \#{e.class}: \#{e.message}\"\nend\n"
names.each do |n, nv|
  ARGS.each do |a, b|
    args = nv == 1 ? [a] : [a, b]
    puts "show(\"m#{n}\", #{args.inspect}) { m#{n}(#{args.join(', ')}) }"
  end
end
