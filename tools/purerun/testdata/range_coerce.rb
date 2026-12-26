# Numeric#coerce, Range of Symbols, Range#reverse_each, Range#max, Range#to_a, Range#to_set

# 1. Numeric#coerce
class MyNum < Numeric
  def to_f; 1.5; end
end
p [:coerce, 1.coerce(2), 1.coerce(2.5), 1.5.coerce(2), 1.coerce("2.5"), MyNum.new.coerce(2)]
p [:coerce_same, MyNum.new.coerce(MyNum.new).map(&:class)]
class SubNum < Numeric
  undef_method :coerce
end
p [:undef_coerce, SubNum.new.respond_to?(:coerce)]

# 2. Range of Symbols
p [:sym_to_a, (:A..:z).to_a.size, (:A..:z).to_a[25..32], (:a..:d).to_a, (:a...:d).to_a]
p [:sym_first, (:a..).first(4), (:A..:D).first(2)]
p [:sym_rev, (:A..:D).reverse_each.to_a]

# 3. Range#reverse_each
p [:rev_int, (1..3).reverse_each.to_a, (1...3).reverse_each.to_a]
p [:rev_beginless, (..5).reverse_each.take(3), (...5).reverse_each.take(3)]
p [:rev_big, (0...2**64).reverse_each.take(2)]
p [:rev_flt, (1..3.3).reverse_each.to_a, (1...3.3).reverse_each.to_a]
p [:rev_size, (1..3).reverse_each.size, (1...3).reverse_each.size, (1..3.3).reverse_each.size, (..3).reverse_each.size, ("a".."z").reverse_each.size]

[
  -> { (1..).reverse_each.take(2) },
  -> { ("a"..).reverse_each.take(2) },
  -> { (.."a").reverse_each.to_a },
  -> { (1.1..3).reverse_each.size },
  -> { (1.1..3.3).reverse_each.size },
  -> { (nil..3.3).reverse_each.size },
  -> { (nil..nil).reverse_each.size },
].each do |fn|
  begin
    fn.call
    puts "no error"
  rescue TypeError => e
    puts "#{e.class}: #{e.message}"
  end
end

# 4. Range#max
p [:max, (1..10).max, (1...10).max, (0...2**64).max, (0...2**64).max(2)]
p [:max_beginless, (..1).max, (...1).max, (..1).max(2), (...1).max(2)]
p [:max_str, ("f".."l").max, ("a"..."f").max, ("f".."l").max(2), ("a"..."f").max(2)]
p [:max_empty, (100..10).max, (5...5).max, (100..10).max(2), (5...5).max(2)]
p [:max_blk, (1..10).max(2) { |a, b| a <=> b }]

[
  -> { (1..).max },
  -> { (1..).max(2) },
  -> { (..1).max { |a, b| a <=> b } },
  -> { (...1.0).max },
  -> { (1.5...5).max },
  -> { (..1.0).max(2) },
  -> { (.."f").max(2) },
  -> { (0..2).max(-1) },
].each do |fn|
  begin
    fn.call
    puts "no error"
  rescue Exception => e
    puts "#{e.class}"
  end
end

# 5. Range#to_set
p [:to_set, (1..4).to_set.to_a.sort, (1...4).to_set.to_a.sort, (1..3).to_set { |x| x * x }.to_a.sort]
[-> { (1..).to_set }, -> { (1...).to_set }, -> { (..0).to_set }].each do |fn|
  begin
    fn.call
    puts "no error"
  rescue Exception => e
    puts "#{e.class}: #{e.message}"
  end
end
