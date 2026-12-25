# class: Enumerator::Lazy
LZ = [1, 2, 3, 4, 5].lazy

t("chunk: basic") { LZ.chunk(&:even?).to_a }
t("chunk_while: basic") { [1, 2, 4, 3, 5].lazy.chunk_while { |a, b| a < b }.to_a }
t("collect: alias") { LZ.collect { |x| x * 2 }.take(3).to_a }
t("collect_concat: alias") { [1, 2].lazy.collect_concat { |x| [x, -x] }.to_a }
t("compact: basic") { [1, nil, 2, false, nil].lazy.compact.to_a }
t("drop: basic") { LZ.drop(2).to_a }
t("drop_while: basic") { LZ.drop_while { |x| x < 3 }.to_a }
t("each_with_index: basic") { LZ.each_with_index.take(2).to_a }
t("eager: basic") { e = LZ.eager; [e.class, e.to_a] }
t("enum_for: basic") { LZ.enum_for(:each).take(2).to_a }
t("filter: alias") { LZ.filter(&:even?).to_a }
t("filter_map: basic") { LZ.filter_map { |x| x * 10 if x.even? }.to_a }
t("find_all: alias") { LZ.find_all { |x| x > 3 }.to_a }
t("flat_map: basic") { [1, 2].lazy.flat_map { |x| [x, x * 10] }.to_a }
t("force: alias") { LZ.map { |x| x + 1 }.force }
t("grep: basic") { [1, "a", 2, "b"].lazy.grep(String).to_a }
t("grep_v: basic") { [1, "a", 2, "b"].lazy.grep_v(String).to_a }
t("lazy: self") { LZ.lazy.equal?(LZ) }
t("map: basic") { LZ.map { |x| x * 2 }.to_a }
t("reject: basic") { LZ.reject(&:even?).to_a }
t("select: basic") { LZ.select(&:odd?).to_a }
t("slice_after: basic") { [1, 2, 3, 4].lazy.slice_after(&:even?).to_a }
t("slice_before: basic") { [1, 2, 3, 4].lazy.slice_before(&:odd?).to_a }
t("slice_when: basic") { [1, 2, 4, 3, 5].lazy.slice_when { |a, b| a > b }.to_a }
t("take: basic") { LZ.take(3).to_a }
t("take_while: basic") { LZ.take_while { |x| x < 4 }.to_a }
t("tap_each: basic") { seen = []; r = [1, 2, 3].lazy.tap_each { |x| seen << x }.to_a; [r, seen] }
t("to_enum: alias") { LZ.to_enum(:each).take(2).to_a }
t("uniq: basic") { [1, 2, 1, 3, 2].lazy.uniq.to_a }
t("with_index: basic") { LZ.with_index(1).take(2).to_a }
t("zip: basic") { [1, 2].lazy.zip([:a, :b]).to_a }
