# Hard cases for Enumerator::Lazy (no # class: header)

# --- map / select / reject / filter_map / flat_map ---
t("map: on endless range") { (1..).lazy.map { |x| x * 10 }.take(4).to_a }
t("collect: alias on endless range") { (1..).lazy.collect { |x| x + 1 }.take(3).to_a }
t("select: on endless range") { (1..).lazy.select(&:even?).take(4).to_a }
t("find_all: alias on endless range") { (1..).lazy.find_all { |x| x % 3 == 0 }.take(3).to_a }
t("filter: alias on endless range") { (1..).lazy.filter(&:odd?).take(3).to_a }
t("reject: on endless range") { (1..).lazy.reject(&:even?).take(4).to_a }
t("filter_map: skips nil and false") {
  (1..).lazy.filter_map { |x| x == 2 ? false : (x == 3 ? nil : x * 2) }.take(4).to_a
}
t("flat_map: array elements on endless range") {
  (1..).lazy.flat_map { |x| [x, -x] }.take(5).to_a
}
t("flat_map: empty arrays skipped") {
  (1..).lazy.flat_map { |x| x.even? ? [x] : [] }.take(4).to_a
}
t("flat_map: non-array scalars kept") {
  [1, [2, 3], 4].lazy.flat_map { |x| x }.to_a
}
t("flat_map: nested lazy enumerator") {
  (1..).lazy.flat_map { |x| (1..x).lazy }.take(6).to_a
}

# --- grep / grep_v / compact / uniq ---
t("grep: without block") { [1, "a", 2, "b", 3].lazy.grep(Integer).to_a }
t("grep: with block") { [1, "a", 2, "b", 3].lazy.grep(Integer) { |x| x * 10 }.to_a }
t("grep_v: without block") { [1, "a", 2, "b", 3].lazy.grep_v(Integer).to_a }
t("grep_v: with block") { [1, "a", 2, "b", 3].lazy.grep_v(Integer) { |s| s.upcase }.to_a }
t("compact: keeps false removes nil") { [1, nil, false, 2, nil, 3].lazy.compact.to_a }
t("compact: on endless mapped range") { (1..).lazy.map { |x| x.even? ? x : nil }.compact.take(4).to_a }
t("uniq: without block on endless") { (0..).lazy.map { |x| x / 2 }.uniq.take(4).to_a }
t("uniq: with block on endless") { (1..).lazy.uniq { |x| x % 3 }.take(3).to_a }
t("uniq: 1 vs 1.0 distinct") { [1, 1.0, 2, 2.0].lazy.uniq.map { |x| [x, x.class] }.to_a }

# --- take / drop / take_while / drop_while / first ---
t("take: 0 returns empty") { (1..).lazy.take(0).to_a }
t("take: negative raises ArgumentError") { (1..).lazy.take(-1) }
t("take: larger than finite source") { [1, 2].lazy.take(10).to_a }
t("drop: 0 returns all") { [1, 2, 3].lazy.drop(0).to_a }
t("drop: negative raises ArgumentError") { (1..).lazy.drop(-1) }
t("drop: larger than finite source") { [1, 2].lazy.drop(10).to_a }
t("drop: on endless range") { (1..).lazy.drop(5).take(3).to_a }
t("take_while: on endless range") { (1..).lazy.take_while { |x| x < 4 }.to_a }
t("drop_while: on endless range") { (1..).lazy.drop_while { |x| x < 4 }.take(3).to_a }
t("first: no arg returns scalar") { (10..).lazy.first }
t("first: 0 returns empty array") { (10..).lazy.first(0) }
t("first: n returns array") { (10..).lazy.first(3) }
t("first: on empty lazy returns nil") { [].lazy.first }

# --- zip / with_index / with_object / chunk / slice ---
t("zip: finite with endless range") { [1, 2, 3].lazy.zip(10..).to_a }
t("zip: endless with endless") { (1..).lazy.zip(10..).take(3).to_a }
t("zip: with another lazy enumerator") { (1..).lazy.zip((10..).lazy.map { |x| x * 2 }).take(3).to_a }
t("zip: with shorter array pads nil") { [1, 2, 3].lazy.zip([:a]).to_a }
t("zip: with block evaluates eagerly") {
  out = []
  ret = [1, 2, 3].lazy.zip([10, 20, 30]) { |pair| out << pair.sum }
  [ret, out]
}
t("with_index: default offset 0") { (10..).lazy.with_index.take(3).to_a }
t("with_index: custom offset 1") { (10..).lazy.with_index(1).take(3).to_a }
t("with_index: negative offset") { (1..).lazy.with_index(-2).take(3).to_a }
t("with_index: with block") {
  out = []
  (10..12).lazy.with_index(1) { |v, i| out << [i, v] }
  out
}
t("with_object: on finite lazy") { [1, 2, 3].lazy.with_object([]) { |v, acc| acc << v * 2 } }
t("chunk_while: groups consecutive runs") { [1, 2, 4, 5, 6, 9].lazy.chunk_while { |a, b| b == a + 1 }.to_a }
t("slice_when: splits on gap") { [1, 2, 4, 5, 9].lazy.slice_when { |a, b| b != a + 1 }.to_a }
t("slice_before: splits before matching") { [1, 2, 3, 4, 5].lazy.slice_before(3).to_a }
t("slice_after: splits after matching") { [1, 2, 3, 4, 5].lazy.slice_after(3).to_a }
t("each_slice: on endless take") { (1..).lazy.each_slice(2).take(3).to_a }
t("each_cons: on endless take") { (1..).lazy.each_cons(3).take(3).to_a }

# --- size / eager / force / to_a / next / peek / rewind ---
t("size: preserved through map") { [1, 2, 3].lazy.map { |x| x + 1 }.size }
t("size: nil after select") { [1, 2, 3].lazy.select(&:odd?).size }
t("size: nil after reject") { [1, 2, 3].lazy.reject(&:odd?).size }
t("size: nil after filter_map") { [1, 2, 3].lazy.filter_map { |x| x }.size }
t("size: nil after uniq") { [1, 2, 3].lazy.uniq.size }
t("size: Infinity on endless map") { (1..).lazy.map { |x| x * 2 }.size }
t("size: take caps size") { (1..10).lazy.take(4).size }
t("size: drop subtracts size") { (1..10).lazy.drop(3).size }
t("eager: returns plain Enumerator") { (1..5).lazy.eager.class }
t("force: alias for to_a") { (1..3).lazy.map { |x| x * 2 }.force }
t("lazy: returns self") { l = [1, 2].lazy; l.lazy.equal?(l) }
t("next: peek and rewind on lazy") {
  l = (10..).lazy.map { |x| x * 2 }
  a = l.peek
  b = l.next
  c = l.next
  l.rewind
  [a, b, c, l.next]
}

# --- Short-circuiting verification ---
t("short_circuit: only pulls needed elements") {
  pulled = 0
  res = (1..100).lazy.map { |x| pulled += 1; x * 2 }.select { |x| x > 5 }.take(2).to_a
  [res, pulled]
}
t("short_circuit: any? on endless lazy") { (1..).lazy.any? { |x| x == 5 } }
t("short_circuit: all? on endless lazy") { (1..).lazy.all? { |x| x < 4 } }
t("short_circuit: none? on endless lazy") { (1..).lazy.none? { |x| x == 3 } }
t("short_circuit: one? on endless lazy") { (1..).lazy.one? { |x| x >= 3 } }
t("short_circuit: find on endless lazy") { (1..).lazy.find { |x| x * x > 50 } }
t("break: inside lazy each stops iteration") {
  (1..).lazy.map { |x| x * 3 }.each { |x| break x if x > 10 }
}

# --- Custom Enumerator::Lazy.new & deep pipeline ---
t("new: custom lazy filter") {
  evens = Enumerator::Lazy.new(1..10) { |y, v| y << v if v.even? }
  evens.take(3).to_a
}
t("chain: 5-stage lazy pipeline on endless") {
  (1..).lazy.map { |x| x * 3 }.reject(&:even?).map { |x| x + 1 }.drop(2).take(4).to_a
}
