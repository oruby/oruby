# class: Range
t("%: step alias") { (1..5) % 2 }
t("==: equal") { [(1..3) == (1..3), (1..3) == (1...3), (1..3) == (1..4), (1..3) == "x"] }
t("===: case eq") { [(1..5) === 3, (1...5) === 5, (1..5) === 6, ("a".."z") === "m"] }
t("begin: basic") { [(1..5).begin, (..5).begin] }
t("bsearch: missing check") { (1..10).bsearch { |x| x >= 6 } }
t("clamp: missing check") { (1..5).clamp(2..4) }
t("count: basic") { [(1..5).count, (1..5).count(3), (1..5).count(&:even?), (5..1).count] }
t("cover?: basic") { [(1..5).cover?(3), (1...5).cover?(5), (1..5).cover?(2..4), (1..5).cover?(2..6)] }
t("each: block and no block") { r = []; (1..3).each { |x| r << x }; [r, (1..3).each.to_a, (1..3).each.size] }
t("end: basic") { [(1..5).end, (1..).end] }
t("entries: alias") { (1..3).entries }
t("eql?: basic") { [(1..3).eql?(1..3), (1..3).eql?(1..3.0), (1..3).eql?(1...3)] }
t("exclude_end?: basic") { [(1..3).exclude_end?, (1...3).exclude_end?] }
t("first: basic") { [(1..5).first, (1..5).first(3), (5..1).first(2)] }
t("hash: stable") { [(1..3).hash == (1..3).hash, (1..3).hash.is_a?(Integer)] }
t("include?: basic") { [(1..5).include?(3), (1...5).include?(5), ("a".."c").include?("b")] }
t("inspect: basic") { [(1..3).inspect, (1...3).inspect, (..3).inspect, (1..).inspect] }
t("last: basic") { [(1..5).last, (1..5).last(2), (1...5).last(2)] }
t("max: basic") { [(1..5).max, (1...5).max, (5..1).max, (1..5).max(2)] }
t("member?: alias") { (1..5).member?(4) }
t("min: basic") { [(1..5).min, (5..1).min, (1..5).min(2)] }
t("minmax: basic") { [(1..5).minmax, (5..1).minmax] }
t("overlap?: basic") { [(1..5).overlap?(4..8), (1..3).overlap?(4..6), (1...3).overlap?(3..5)] }
t("reverse_each: basic") { r = []; (1..3).reverse_each { |x| r << x }; [r, (1..3).reverse_each.to_a] }
t("size: basic") { [(1..5).size, (1...5).size, (5..1).size, (1..).size, ("a".."c").size] }
t("step: basic") { [(1..5).step(2).to_a, (1..4).step.to_a] }
t("to_a: basic") { [(1..3).to_a, (1...3).to_a, (5..1).to_a] }
t("to_s: alias") { [(1..3).to_s, (1...3).to_s] }
t("to_set: basic") { (1..3).to_set.sort }
