# class: Symbol
t("<=>: compare") { [:a <=> :b, :b <=> :b, :c <=> :b, :a <=> "a"] }
t("==: equal") { [:a == :a, :a == :b, :a == "a"] }
t("===: case eq") { [:a === :a, :a === "a"] }
t("=~: regexp") { [:hello =~ /l+/, :hello =~ /z/] }
t("[]: index and range") { [:hello[1], :hello[1, 2], :hello[1..2], :hello[/l+/], :hello[9]] }
t("all_symbols: missing check") { Symbol.all_symbols.include?(:foo) }
t("capitalize: basic") { [:hello.capitalize, :"".capitalize] }
t("casecmp: basic") { [:abc.casecmp(:ABC), :a.casecmp(:b), :a.casecmp("a")] }
t("casecmp?: basic") { [:abc.casecmp?(:ABC), :a.casecmp?(:b), :a.casecmp?("a")] }
t("downcase: basic") { [:HeLLo.downcase, :"".downcase] }
t("empty?: basic") { [:"".empty?, :a.empty?] }
t("encoding: missing check") { :abc.encoding.name }
t("end_with?: basic") { [:hello.end_with?("lo"), :hello.end_with?("x")] }
t("id2name: alias") { :foo.id2name }
t("inspect: basic") { [:foo.inspect, :"a b".inspect, :"".inspect] }
t("intern: alias") { :foo.intern }
t("length: basic") { [:hello.length, :"".length] }
t("match: basic") { [:hello.match(/l+/)[0], :hello.match(/z/)] }
t("match?: basic") { [:hello.match?(/ll/), :hello.match?(/z/)] }
t("name: basic") { [:foo.name, :foo.name.frozen?] }
t("next: basic") { [:a.next, :z.next] }
t("size: alias") { :abc.size }
t("slice: alias") { :hello.slice(1, 3) }
t("start_with?: basic") { [:hello.start_with?("he"), :hello.start_with?("x")] }
t("succ: alias") { :a.succ }
t("swapcase: basic") { [:aBc.swapcase] }
t("to_proc: basic") { [[1, 2, 3].map(&:to_s), :upcase.to_proc.call("hi")] }
t("to_s: basic") { [:foo.to_s, :"".to_s] }
t("to_sym: self") { :foo.to_sym.equal?(:foo) }
t("upcase: basic") { [:heLLo.upcase, :"".upcase] }
