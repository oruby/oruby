# Hard cases for Enumerator (no # class: header)

class EnumBox
  def initialize(arr); @arr = arr; end
  def items
    return enum_for(:items) { @arr.size } unless block_given?
    @arr.each { |x| yield x }
  end
  def multi
    return enum_for(:multi) unless block_given?
    yield 1, :a
    yield 2, :b
  end
end

# --- Enumerator.new & Yielder ---
t("new: yielder << collects values") {
  e = Enumerator.new { |y| y << 1; y << 2; y << 3 }
  e.to_a
}
t("new: yielder yield with multiple args") {
  e = Enumerator.new { |y| y.yield(1, 2); y.yield(3, 4) }
  e.to_a
}
t("new: yielder to_proc") {
  e = Enumerator.new { |y| [10, 20].each(&y) }
  e.to_a
}
t("new: explicit integer size") { Enumerator.new(5) { |y| y << 1 }.size }
t("new: explicit proc size evaluated lazily") {
  calls = 0
  e = Enumerator.new(-> { calls += 1; 42 }) { }
  [calls, e.size, e.size, calls]
}
t("new: explicit nil size") { Enumerator.new(nil) { |y| y << 1 }.size }
t("new: infinity size") { Enumerator.new(Float::INFINITY) { |y| y << 1 }.size }
t("new: break inside each runs ensure") {
  log = []
  e = Enumerator.new do |y|
    begin
      y << 1
      y << 2
      y << 3
    ensure
      log << :ensured
    end
  end
  r = e.each { |x| break :done if x == 2 }
  [r, log]
}
t("new: exception propagates out of each") {
  e = Enumerator.new { |y| y << 1; raise "e_boom" }
  e.to_a
}
t("new: generator return value becomes StopIteration result") {
  e = Enumerator.new { |y| y << 1; :finished }
  e.next
  begin
    e.next
  rescue StopIteration => err
    err.result
  end
}

# --- next / peek / next_values / peek_values / rewind / feed ---
t("next: advances through elements") {
  e = [10, 20].each
  [e.next, e.next]
}
t("next: raises StopIteration at end") {
  e = [1].each
  e.next
  e.next
}
t("peek: does not advance cursor") {
  e = [10, 20].each
  [e.peek, e.peek, e.next, e.peek]
}
t("peek: raises StopIteration at end") {
  e = [].each
  e.peek
}
t("rewind: resets iteration to start") {
  e = [1, 2, 3].each
  a = e.next
  b = e.next
  e.rewind
  [a, b, e.next]
}
t("next_values: wraps single value in array") {
  e = [10, 20].each
  [e.next_values, e.next_values]
}
t("next_values: preserves multi-yield array") {
  e = EnumBox.new([]).multi
  [e.next_values, e.next_values]
}
t("peek_values: does not advance") {
  e = [10, 20].each
  [e.peek_values, e.next_values]
}
t("feed: sends value back to yielder") {
  got = []
  e = Enumerator.new do |y|
    got << y.yield(1)
    got << y.yield(2)
  end
  e.next
  e.feed(:from_first)
  e.next
  e.feed(:from_second)
  e.next rescue nil
  got
}
t("feed: feeding twice raises TypeError") {
  e = Enumerator.new { |y| y << 1; y << 2 }
  e.next
  e.feed(:a)
  e.feed(:b)
}
t("next: yields nil properly distinct from end") {
  e = [nil, false, nil].each
  [e.next, e.next, e.next]
}

# --- to_enum / enum_for / size ---
t("enum_for: with size block") { EnumBox.new([1, 2, 3, 4]).items.size }
t("to_enum: returns Enumerator") { [1, 2].to_enum(:each).class }
t("size: array each enumerator size") { [1, 2, 3].each.size }
t("size: hash each enumerator size") { { a: 1, b: 2 }.each.size }
t("size: range each enumerator size") { (1..5).each.size }
t("size: endless range each is Infinity") { (1..).each.size }
t("size: select enumerator size is nil") { [1, 2, 3].select.size }
t("size: map enumerator size equals array length") { [1, 2, 3].map.size }

# --- with_index / with_object / each ---
t("with_index: default start 0") { %i[a b c].each.with_index.to_a }
t("with_index: positive offset") { %i[a b].each.with_index(10).to_a }
t("with_index: negative offset") { %i[a b].each.with_index(-2).to_a }
t("with_index: preserves size") { [1, 2, 3].each.with_index(5).size }
t("with_index: with block") { %i[a b].each.with_index(1) { |v, i| "#{i}:#{v}" } }
t("with_object: accumulates object") {
  [1, 2, 3].each.with_object([]) { |v, acc| acc << v * 2 }
}
t("with_object: preserves size") { [1, 2, 3].each.with_object({}).size }
t("with_object: break returns break value") {
  [1, 2, 3].each.with_object([]) { |v, acc| break :early if v == 2; acc << v }
}
t("each: without block returns self") { e = [1, 2].each; e.each.equal?(e) }
t("each_with_index: chained after map") { [10, 20].map.with_index { |v, i| v + i } }
t("each_with_object: chained after map") { [1, 2, 3].map.with_object(:tag) { |v, t| [t, v] } }

# --- Enumerator#+ (Chain) ---
t("+: chains two enumerators") { ([1, 2].each + [3, 4].each).to_a }
t("+: chain size sums sizes") { ([1, 2].each + (1..3).each).size }
t("+: chain size nil when one unknown") { ([1, 2].each + [3, 4].select).size }
t("+: chain with empty enumerator") { ([].each + [1, 2].each).to_a }
t("+: chain with array") { ([1, 2].each + [3, 4]).to_a }
t("+: chain next and rewind") {
  c = [1].each + [2].each
  a = c.next
  b = c.next
  c.rewind
  [a, b, c.next]
}

# --- Enumerator.produce ---
t("produce: with initial value") { Enumerator.produce(1) { |x| x * 2 }.take(5) }
t("produce: without initial value") {
  n = 0
  Enumerator.produce { n += 1 }.take(4)
}
t("produce: StopIteration terminates sequence") {
  Enumerator.produce(1) { |x| raise StopIteration if x >= 4; x + 1 }.to_a
}
t("produce: size keyword") { Enumerator.produce(1, size: 10) { |x| x + 1 }.size }
t("produce: default size is Infinity") { Enumerator.produce(1) { |x| x + 1 }.size }

# --- Enumerator.product ---
t("product: two arrays") { Enumerator.product([1, 2], [:a, :b]).to_a }
t("product: three arrays size") { Enumerator.product([1, 2], [3, 4, 5], [6, 7]).size }
t("product: with empty array is empty") { Enumerator.product([1, 2], []).to_a }
t("product: with block") {
  out = []
  Enumerator.product([1, 2], [10, 20]) { |a, b| out << a + b }
  out
}
t("product: no args yields empty tuple") { Enumerator.product.to_a }

# --- ArithmeticSequence ---
t("arith_seq: begin end step exclude_end?") {
  s = (1..10).step(3)
  [s.begin, s.end, s.step, s.exclude_end?]
}
t("arith_seq: size") { (1..10).step(3).size }
t("arith_seq: first and last") { s = (1..10).step(3); [s.first, s.last] }
t("arith_seq: equality") { (1..10).step(2) == (1..10).step(2) }
t("arith_seq: inequality different step") { (1..10).step(2) == (1..10).step(3) }

# --- lazy conversion & chain ---
t("lazy: converts to Enumerator::Lazy") { [1, 2, 3].each.lazy.class }
t("chain: produce select take") {
  Enumerator.produce(1) { |x| x + 1 }.lazy.select(&:even?).take(4).to_a
}
