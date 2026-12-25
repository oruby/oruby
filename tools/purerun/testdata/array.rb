# class: Array
class SubArr < Array; end

class ToInt
  def initialize(n) = @n = n
  def to_int = @n
end

class ToAry
  def initialize(a) = @a = a
  def to_ary = @a
end

class ToStr
  def initialize(s) = @s = s
  def to_str = @s
end

class DetRand
  def rand(n) = 0
end

# &
t("&: basic") { [1, 2, 2, 3] & [2, 3, 4] }
t("&: empty") { [[] & [1, 2], [1, 2] & []] }
t("&: to_ary") { [1, 2, 3] & ToAry.new([2, 4]) }
t("&: wrong type") { [1, 2] & 3 }
t("&: subclass returns Array") { (SubArr.new([1, 2]) & [2]).class }

# *
t("*: int") { [[1, 2] * 3, [1, 2] * 0, [] * 5] }
t("*: string") { [[1, 2, 3] * ",", [] * ","] }
t("*: to_int") { [1, 2] * ToInt.new(2) }
t("*: to_str") { [1, 2] * ToStr.new("-") }
t("*: negative") { [1, 2] * -1 }
t("*: wrong type") { [1, 2] * :x }
t("*: subclass returns Array") { (SubArr.new([1]) * 2).class }

# +
t("+: basic") { [1, 2] + [3, 4] }
t("+: empty") { [[] + [1], [1] + []] }
t("+: to_ary") { [1] + ToAry.new([2, 3]) }
t("+: wrong type") { [1] + 2 }
t("+: subclass returns Array") { (SubArr.new([1]) + [2]).class }

# -
t("-: basic") { [1, 2, 2, 3] - [2] }
t("-: empty") { [[] - [1], [1, 2] - []] }
t("-: to_ary") { [1, 2, 3] - ToAry.new([2]) }
t("-: wrong type") { [1, 2] - 2 }
t("-: subclass returns Array") { (SubArr.new([1, 2]) - [1]).class }

# <<
t("<<: push and chain") { a = [1]; [a << 2 << 3, a] }
t("<<: frozen") { [1].freeze << 2 }

# <=>
t("<=>: order") { [[1, 2] <=> [1, 3], [1, 2] <=> [1, 2], [1, 3] <=> [1, 2]] }
t("<=>: length") { [[1, 2] <=> [1], [1] <=> [1, 2]] }
t("<=>: nil and wrong type") { [[1] <=> "x", [1] <=> nil, [1] <=> ["a"]] }
t("<=>: empty") { [[] <=> [], [] <=> [1]] }

# ==
t("==: equal and not") { [[1, 2] == [1, 2], [1, 2] == [1, 3], [1, 2] == [1], [1] == "x"] }
t("==: to_ary") { [1, 2] == ToAry.new([1, 2]) }

# []
t("[]: index") { a = [10, 20, 30]; [a[0], a[-1], a[5], a[-5], [][0]] }
t("[]: start and length") { a = [10, 20, 30, 40]; [a[1, 2], a[-2, 2], a[4, 2], a[5, 2], a[1, -1], a[1, 0]] }
t("[]: range") { a = [10, 20, 30, 40]; [a[1..2], a[1...2], a[1..], a[..1], a[10..12]] }
t("[]: to_int") { [10, 20, 30][ToInt.new(1)] }
t("[]: wrong type") { [1, 2]["x"] }
t("[]: subclass returns Array") { SubArr.new([1, 2, 3])[0, 2].class }

# []=
t("[]=: index") { a = [1, 2, 3]; a[1] = 20; a[5] = 60; a[-1] = 99; a }
t("[]=: start and length") { a = [1, 2, 3, 4]; a[1, 2] = [20]; a }
t("[]=: range") { a = [1, 2, 3, 4]; a[1..2] = [:a, :b, :c]; a }
t("[]=: delete via nil") { a = [1, 2, 3]; a[1, 1] = nil; a }
t("[]=: negative index oob") { a = [1]; a[-5] = 2 }
t("[]=: frozen") { a = [1, 2].freeze; a[0] = 9 }

# all?
t("all?: basic") { [[1, 2].all?(&:positive?), [1, -1].all?(&:positive?), [].all?, [1, 2].all?(Integer)] }

# any?
t("any?: basic") { [[1, 2].any?(&:even?), [1, 3].any?(&:even?), [].any?, [1, "a"].any?(String)] }

# append (alias for push)
t("append: alias") { a = [1]; [a.append(2, 3), a] }

# assoc
t("assoc: found and missing") { a = [[:a, 1], [:b, 2], :c, nil]; [a.assoc(:b), a.assoc(:z), [].assoc(:a)] }

# at
t("at: basic and oob") { a = [10, 20, 30]; [a.at(1), a.at(-1), a.at(9), a.at(-9), [].at(0)] }
t("at: to_int") { [10, 20].at(ToInt.new(1)) }
t("at: wrong type") { [10, 20].at("1") }

# bsearch
t("bsearch: find-min") { [0, 4, 7, 10, 12].bsearch { |x| x >= 6 } }
t("bsearch: find-any") { [0, 4, 7, 10, 12].bsearch { |x| 7 <=> x } }
t("bsearch: miss and empty") { [[1, 2, 3].bsearch { |x| x >= 9 }, [].bsearch { true }] }
t("bsearch: no block") { [1, 2].bsearch.class }

# bsearch_index
t("bsearch_index: find-min") { [0, 4, 7, 10, 12].bsearch_index { |x| x >= 6 } }
t("bsearch_index: find-any") { [0, 4, 7, 10, 12].bsearch_index { |x| 10 <=> x } }
t("bsearch_index: miss and empty") { [[1, 2].bsearch_index { false }, [].bsearch_index { true }] }
t("bsearch_index: no block") { [1, 2].bsearch_index.class }

# clear
t("clear: normal and empty") { a = [1, 2]; [a.clear, a, [].clear] }
t("clear: frozen") { [1].freeze.clear }

# collect (alias for map)
t("collect: alias") { [1, 2].collect { |x| x * 2 } }

# collect! (alias for map!)
t("collect!: alias") { a = [1, 2]; [a.collect! { |x| x * 2 }, a] }

# combination
t("combination: normal") { [1, 2, 3].combination(2).to_a }
t("combination: 0 and larger") { [[1, 2].combination(0).to_a, [1, 2].combination(5).to_a] }
t("combination: size") { [[1, 2, 3, 4].combination(2).size, [1, 2].combination(-1).size] }
t("combination: with block") { r = []; [1, 2, 3].combination(2) { |c| r << c }; r }

# compact
t("compact: basic and empty") { [[1, nil, 2, false, nil].compact, [].compact] }
t("compact: subclass returns Array") { SubArr.new([1, nil]).compact.class }

# compact!
t("compact!: changed and unchanged") { a = [1, nil, 2]; b = [1, 2]; [a.compact!, a, b.compact!, b] }
t("compact!: frozen") { [1, nil].freeze.compact! }

# concat
t("concat: basic and multi") { a = [1]; [a.concat([2], [3, 4]), a] }
t("concat: self") { a = [1, 2]; [a.concat(a), a] }
t("concat: to_ary") { a = [1]; [a.concat(ToAry.new([2, 3])), a] }
t("concat: wrong type") { [1].concat(2) }
t("concat: frozen") { [1].freeze.concat([2]) }

# count
t("count: all forms") { a = [1, 2, 1, 3]; [a.count, a.count(1), a.count(&:odd?), [].count] }
t("count: too many args") { [1, 2].count(1, 2) }

# cycle
t("cycle: n and block") { r = []; [1, 2].cycle(2) { |x| r << x }; [r, [1, 2].cycle(2).to_a, [1, 2].cycle(0).to_a, [].cycle(3).to_a] }
t("cycle: negative and wrong type") { [[1].cycle(-1).to_a, (begin; [1].cycle("x"); rescue => e; e.class; end)] }

# deconstruct
t("deconstruct: self") { a = [1, 2]; a.deconstruct.equal?(a) }

# delete
t("delete: found, missing, block") { a = [1, 2, 1, 3]; [a.delete(1), a, a.delete(9), a.delete(9) { :miss }] }
t("delete: frozen") { [1, 2].freeze.delete(1) }

# delete_at
t("delete_at: normal and oob") { a = [10, 20, 30]; [a.delete_at(1), a, a.delete_at(-1), a, a.delete_at(9)] }
t("delete_at: frozen") { [1, 2].freeze.delete_at(0) }

# delete_if
t("delete_if: block") { a = [1, 2, 3, 4]; [a.delete_if(&:even?), a] }
t("delete_if: no block") { [1, 2].delete_if.to_a }
t("delete_if: frozen") { [1, 2].freeze.delete_if { true } }

# detect (alias for find)
t("detect: alias") { [1, 2, 3].detect(&:even?) }

# difference
t("difference: multi and empty") { [[1, 2, 2, 3, 4].difference([2], [4]), [1, 2].difference, [].difference([1])] }
t("difference: wrong type") { [1, 2].difference(3) }

# dig
t("dig: nested and missing") { a = [[1, 2], { k: :v }]; [a.dig(0, 1), a.dig(1, :k), a.dig(5, 0), [].dig(0)] }
t("dig: non-diggable") { [1].dig(0, 0) }
t("dig: wrong index type") { [1, 2].dig("x") }

# drop
t("drop: normal and edges") { [[1, 2, 3].drop(1), [1, 2].drop(0), [1, 2].drop(5), [].drop(2)] }
t("drop: negative") { [1, 2].drop(-1) }

# drop_while
t("drop_while: block and no block") { [[1, 2, 3, 1].drop_while { |x| x < 3 }, [1, 2].drop_while.to_a, [].drop_while { false }] }

# each
t("each: block and no block") { r = []; [1, 2].each { |x| r << x }; [r, [1, 2].each.to_a, [1, 2].each.size] }

# each_index
t("each_index: block and no block") { r = []; [:a, :b].each_index { |i| r << i }; [r, [:a, :b].each_index.to_a, [:a, :b].each_index.size] }

# empty?
t("empty?: basic") { [[].empty?, [nil].empty?, [1].empty?] }

# eql?
t("eql?: basic") { [[1, 2].eql?([1, 2]), [1].eql?([1.0]), [1].eql?(ToAry.new([1]))] }

# fetch
t("fetch: normal and default and block") { a = [10, 20]; [a.fetch(0), a.fetch(-1), a.fetch(5, :d), a.fetch(5) { |i| i * 2 }] }
t("fetch: oob raises") { [10, 20].fetch(5) }
t("fetch: to_int") { [10, 20].fetch(ToInt.new(1)) }
t("fetch: wrong type") { [10, 20].fetch("1") }

# fetch_values
t("fetch_values: normal and block") { [[:a, :b, :c].fetch_values(0, -1), [:a].fetch_values(0, 5) { |i| "m#{i}" }, [].fetch_values] }
t("fetch_values: oob raises") { [:a].fetch_values(5) }

# fill
t("fill: value and range and len") { [[1, 2, 3].fill(0), [1, 2, 3].fill(0, 1, 2), [1, 2, 3].fill(9, 1..2)] }
t("fill: block") { [1, 2, 3].fill { |i| i * 10 } }
t("fill: frozen") { [1, 2].freeze.fill(0) }

# filter (alias for select)
t("filter: alias") { [1, 2, 3, 4].filter(&:even?) }

# filter! (alias for select!)
t("filter!: alias") { a = [1, 2, 3]; [a.filter!(&:odd?), a] }

# find
t("find: basic") { [[1, 2, 3].find(&:even?), [1, 3].find(&:even?), [1, 2].find.class] }

# find_index
t("find_index: value, block, none") { [[1, 2, 1].find_index(1), [1, 2, 3].find_index(&:even?), [1, 2].find_index(9), [1, 2].find_index.to_a] }

# first
t("first: no arg and n") { [[1, 2, 3].first, [].first, [1, 2, 3].first(0), [1, 2, 3].first(2), [1, 2].first(10), [].first(2)] }
t("first: negative") { [1, 2].first(-1) }
t("first: to_int") { [1, 2, 3].first(ToInt.new(2)) }

# flatten
t("flatten: full and level") { [[1, [2, [3]]].flatten, [1, [2, [3]]].flatten(1), [1, [2, [3]]].flatten(0), [].flatten] }
t("flatten: cyclic") { a = [1]; a << a; a.flatten }

# flatten!
t("flatten!: changed and unchanged") { a = [1, [2]]; b = [1, 2]; [a.flatten!, a, b.flatten!, b] }
t("flatten!: frozen") { [1, [2]].freeze.flatten! }

# freeze
t("freeze: marks frozen") { a = [1, 2]; [a.freeze.frozen?, a.equal?(a.freeze)] }

# hash
t("hash: stable and equal") { [[1, 2].hash == [1, 2].hash, [1, 2].hash.is_a?(Integer)] }

# include?
t("include?: basic") { [[1, nil, 2].include?(2), [1, nil].include?(nil), [1, 2].include?(9), [].include?(1)] }

# index
t("index: value, block, no arg") { [[1, 2, 1].index(2), [1, 2, 3].index(&:even?), [1, 2].index.to_a, [1, 2].index.class] }

# insert
t("insert: normal and negative and grow") { a = [1, 2]; [a.insert(1, :a, :b), a.insert(-1, :z), [1].insert(3, :x)] }
t("insert: frozen") { [1].freeze.insert(0, 2) }

# inspect
t("inspect: nested and cyclic") { a = [1]; a << a; [[1, "a", nil].inspect, [].inspect, a.inspect] }

# intersect?
t("intersect?: basic") { [[1, 2].intersect?([2, 3]), [1, 2].intersect?([3, 4]), [].intersect?([1])] }
t("intersect?: wrong type") { [1].intersect?(2) }

# intersection
t("intersection: multi and empty") { [[1, 2, 2, 3].intersection([2, 3], [3, 4]), [1, 2].intersection, [].intersection([1])] }
t("intersection: wrong type") { [1].intersection(2) }

# join
t("join: basic and sep and nested") { [[1, 2, 3].join, [1, 2, 3].join("-"), [1, [2, 3], nil].join(","), [].join(",")] }
t("join: to_str sep") { [1, 2].join(ToStr.new(":")) }
t("join: wrong sep type") { [1, 2].join(99) }

# keep_if
t("keep_if: block and no block") { a = [1, 2, 3, 4]; [a.keep_if(&:even?), a, [1, 2].keep_if.to_a] }
t("keep_if: frozen") { [1, 2].freeze.keep_if { false } }

# last
t("last: no arg and n") { [[1, 2, 3].last, [].last, [1, 2, 3].last(0), [1, 2, 3].last(2), [1, 2].last(10), [].last(2)] }
t("last: negative") { [1, 2].last(-1) }
t("last: to_int") { [1, 2, 3].last(ToInt.new(2)) }

# length (alias for size)
t("length: alias") { [[1, 2, 3].length, [].length] }

# map
t("map: block and no block") { [[1, 2].map { |x| x * 3 }, [1, 2].map.to_a, [1, 2].map.size, [].map { 1 }] }
t("map: subclass returns Array") { SubArr.new([1, 2]).map { |x| x }.class }

# map!
t("map!: block and no block") { a = [1, 2]; [a.map! { |x| x + 10 }, a, [1, 2].map!.class] }
t("map!: frozen") { [1].freeze.map! { |x| x } }

# max
t("max: basic, n, block") { [[3, 1, 2].max, [3, 1, 2].max(2), [].max, ["aa", "b"].max { |x, y| x.length <=> y.length }] }
t("max: negative") { [1, 2].max(-1) }

# min
t("min: basic, n, block") { [[3, 1, 2].min, [3, 1, 2].min(2), [].min, ["aa", "b"].min { |x, y| x.length <=> y.length }] }
t("min: negative") { [1, 2].min(-1) }

# minmax
t("minmax: basic and block") { [[3, 1, 2].minmax, [].minmax, ["aa", "b"].minmax { |x, y| x.length <=> y.length }] }

# new
t("new: all forms") { [Array.new, Array.new(3), Array.new(3, :x), Array.new(3) { |i| i * 2 }, Array.new([1, 2])] }
t("new: to_ary") { Array.new(ToAry.new([7, 8])) }
t("new: negative size") { Array.new(-1) }
t("new: wrong arg") { Array.new("x") }

# none?
t("none?: basic") { [[1, 2].none?(&:negative?), [1, 2].none?(&:even?), [].none?, [1, 2].none?(String)] }

# one?
t("one?: basic") { [[1, 2].one?(&:even?), [2, 4].one?(&:even?), [].one?, [1, "a"].one?(String)] }

# pack
t("pack: formats") { [[65, 66].pack("CC"), [1, 2].pack("n*"), ["hi"].pack("a4"), [].pack("C*")] }
t("pack: buffer") { b = +"!"; [[65, 66].pack("CC", buffer: b), b] }

# permutation
t("permutation: normal and size") { [[1, 2, 3].permutation(2).to_a, [1, 2, 3].permutation.size, [1, 2].permutation(5).to_a] }
t("permutation: with block") { r = []; [1, 2].permutation { |p| r << p }; r }

# pop
t("pop: no arg and n") { a = [1, 2, 3, 4]; [a.pop, a, a.pop(2), a, [].pop, [].pop(2)] }
t("pop: negative") { [1, 2].pop(-1) }
t("pop: frozen") { [1].freeze.pop }

# prepend (alias for unshift)
t("prepend: alias") { a = [3]; [a.prepend(1, 2), a] }

# product
t("product: basic and empty") { [[1, 2].product([:a, :b]), [1, 2].product([]), [1, 2].product] }
t("product: with block") { r = []; [1, 2].product([:a]) { |p| r << p }; r }
t("product: wrong type") { [1].product(2) }

# push
t("push: multi and empty") { a = [1]; [a.push(2, 3), a.push, a] }
t("push: frozen") { [1].freeze.push(2) }

# rassoc
t("rassoc: found and missing") { a = [[:a, 1], [:b, 2], :c]; [a.rassoc(2), a.rassoc(9), [].rassoc(1)] }

# reject
t("reject: block and no block") { [[1, 2, 3, 4].reject(&:even?), [1, 2].reject.to_a, [].reject { false }] }

# reject!
t("reject!: changed and unchanged") { a = [1, 2, 3]; b = [1, 3]; [a.reject!(&:even?), a, b.reject!(&:even?), b] }
t("reject!: frozen") { [1, 2].freeze.reject! { true } }

# repeated_combination
t("repeated_combination: basic and size") { [[1, 2].repeated_combination(2).to_a, [1, 2, 3].repeated_combination(2).size, [1, 2].repeated_combination(0).to_a] }

# repeated_permutation
t("repeated_permutation: basic and size") { [[1, 2].repeated_permutation(2).to_a, [1, 2, 3].repeated_permutation(2).size, [1, 2].repeated_permutation(0).to_a] }

# replace
t("replace: normal and to_ary") { a = [1, 2]; [a.replace([9]), a, a.replace(ToAry.new([3, 4]))] }
t("replace: frozen") { [1].freeze.replace([2]) }

# reverse
t("reverse: basic and empty") { [[1, 2, 3].reverse, [].reverse] }

# reverse!
t("reverse!: basic and empty") { a = [1, 2, 3]; [a.reverse!, a, [].reverse!] }
t("reverse!: frozen") { [1, 2].freeze.reverse! }

# reverse_each
t("reverse_each: block and no block") { r = []; [1, 2, 3].reverse_each { |x| r << x }; [r, [1, 2].reverse_each.to_a, [1, 2].reverse_each.size] }

# rfind
t("rfind: basic") { [[1, 2, 3, 4].rfind(&:even?), [1, 3].rfind(&:even?), [1, 2].rfind(-> { :miss }) { false }, [].rfind { true }] }
t("rfind: no block") { [1, 2].rfind.to_a }

# rindex
t("rindex: value, block, no arg") { [[1, 2, 1].rindex(1), [1, 2, 3, 4].rindex(&:even?), [1, 2].rindex(9), [1, 2].rindex.class] }

# rotate
t("rotate: basic, neg, wrap, empty") { [[1, 2, 3].rotate, [1, 2, 3].rotate(2), [1, 2, 3].rotate(-1), [1, 2, 3].rotate(5), [].rotate] }
t("rotate: to_int") { [1, 2, 3].rotate(ToInt.new(1)) }

# rotate!
t("rotate!: basic and frozen") { a = [1, 2, 3]; [a.rotate!(-1), a] }
t("rotate!: frozen") { [1, 2].freeze.rotate! }

# sample
t("sample: deterministic") { [[].sample, [].sample(2), [42].sample, [1, 2, 3].sample(5).sort, [10, 20, 30].sample(random: DetRand.new)] }
t("sample: negative") { [1, 2].sample(-1) }

# select
t("select: block and no block") { [[1, 2, 3, 4].select(&:even?), [1, 2].select.to_a, [].select { true }] }

# select!
t("select!: changed and unchanged") { a = [1, 2, 3]; b = [2, 4]; [a.select!(&:even?), a, b.select!(&:even?), b] }
t("select!: frozen") { [1, 2].freeze.select! { false } }

# shift
t("shift: no arg and n") { a = [1, 2, 3, 4]; [a.shift, a, a.shift(2), a, [].shift, [].shift(2)] }
t("shift: negative") { [1, 2].shift(-1) }
t("shift: frozen") { [1].freeze.shift }

# shuffle
t("shuffle: deterministic") { [[].shuffle, [42].shuffle, [1, 2, 3].shuffle(random: DetRand.new)] }

# shuffle!
t("shuffle!: deterministic") { a = [1, 2, 3]; [a.shuffle!(random: DetRand.new), a] }
t("shuffle!: frozen") { [1, 2].freeze.shuffle! }

# size (alias for length)
t("size: alias") { [[1, 2].size, [].size] }

# slice
t("slice: index, len, range") { a = [10, 20, 30, 40]; [a.slice(1), a.slice(1, 2), a.slice(1..2), a.slice(9)] }

# slice!
t("slice!: index, len, range") { a = [1, 2, 3, 4, 5]; [a.slice!(1), a.slice!(1, 2), a.slice!(0..0), a] }
t("slice!: frozen") { [1, 2].freeze.slice!(0) }

# sort
t("sort: basic and block") { [[3, 1, 2].sort, [].sort, ["aa", "b", "ccc"].sort { |x, y| x.length <=> y.length }] }
t("sort: incompatible") { [1, "a"].sort }

# sort!
t("sort!: basic and block") { a = [3, 1, 2]; [a.sort!, a] }
t("sort!: frozen") { [2, 1].freeze.sort! }

# sort_by!
t("sort_by!: block and no block") { a = ["aa", "b", "ccc"]; [a.sort_by!(&:length), a, [1, 2].sort_by!.class] }
t("sort_by!: frozen") { [2, 1].freeze.sort_by! { |x| x } }

# sum
t("sum: basic, init, block") { [[1, 2, 3].sum, [1, 2].sum(10), [].sum, [].sum(5), [1, 2].sum { |x| x * 2 }, ["a", "b"].sum("")] }

# take
t("take: normal and edges") { [[1, 2, 3].take(2), [1, 2].take(0), [1, 2].take(9), [].take(2)] }
t("take: negative") { [1, 2].take(-1) }

# take_while
t("take_while: block and no block") { [[1, 2, 3, 1].take_while { |x| x < 3 }, [1, 2].take_while.to_a, [].take_while { true }] }

# to_a
t("to_a: self and subclass") { a = [1, 2]; [a.to_a.equal?(a), SubArr.new([1, 2]).to_a.class] }

# to_ary
t("to_ary: self") { a = [1, 2]; a.to_ary.equal?(a) }

# to_h
t("to_h: pairs, block, bad") { [[[:a, 1], [:b, 2]].to_h, [1, 2].to_h { |x| [x, x * 2] }, [].to_h] }
t("to_h: wrong element") { [1, 2].to_h }

# to_s (alias for inspect)
t("to_s: alias") { [1, "a"].to_s }

# transpose
t("transpose: normal and empty") { [[[1, 2], [3, 4]].transpose, [].transpose] }
t("transpose: ragged") { [[1, 2], [3]].transpose }
t("transpose: wrong type") { [1, 2].transpose }

# try_convert
t("try_convert: array, to_ary, other") { [Array.try_convert([1]), Array.try_convert(ToAry.new([2])), Array.try_convert("x"), Array.try_convert(nil)] }

# union
t("union: multi and empty") { [[1, 2].union([2, 3], [3, 4]), [1, 1, 2].union, [].union([1])] }
t("union: wrong type") { [1].union(2) }

# uniq
t("uniq: basic, block, empty") { [[1, 2, 1, 3, 2].uniq, [1, 2, 3, 4].uniq { |x| x % 2 }, [].uniq] }

# uniq!
t("uniq!: changed and unchanged") { a = [1, 2, 1]; b = [1, 2]; [a.uniq!, a, b.uniq!, b] }
t("uniq!: frozen") { [1, 1].freeze.uniq! }

# unshift
t("unshift: multi and empty") { a = [3]; [a.unshift(1, 2), a.unshift, a] }
t("unshift: frozen") { [1].freeze.unshift(0) }

# values_at
t("values_at: indices and ranges") { [10, 20, 30, 40].values_at(0, -1, 9, 1..2) }

# zip
t("zip: normal, shorter, longer, block") { r = []; [1, 2].zip([:a, :b]) { |p| r << p }; [[1, 2].zip([:a, :b, :c]), [1, 2, 3].zip([:a]), r] }
t("zip: wrong type") { [1].zip(2) }

# |
t("|: basic and empty") { [[1, 2, 2] | [2, 3, 3], [] | [1], [1] | []] }
t("|: to_ary and wrong type") { [[1] | ToAry.new([1, 2]), (begin; [1] | 2; rescue => e; e.class; end)] }
