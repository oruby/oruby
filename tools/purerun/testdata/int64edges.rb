# Integers around 2**62, where a pure Integer stops being one word
edges = [2**62 - 1, 2**62, 2**62 + 1, 2**63 - 1, 2**63, 2**64 - 1, 2**64, 10**25]
edges += edges.map(&:-@)
edges.each do |n|
  t("Integer(#{n})") { Integer(n.to_s) }
  t("Integer(#{n}, hex)") { Integer(n.to_s(16), 16) }
  t("to_i #{n}") { [n.to_s.to_i, n.to_s(16).hex, n.to_s(2).to_i(2)] }
  t("float #{n}") { f = n.to_f; [f.to_i, Integer(f), f.floor, f.ceil, f.round, f.truncate] }
  t("div #{n}") { [n.div(1.0), n / 1, n.fdiv(1), n.divmod(1)] }
  t("bits #{n}") { [n & -1, n | 0, n ^ 0, ~n, n.abs, n.succ, n.pred] }
end
%w[q j l! q< q> j>].each do |d|
  t("signed #{d}") { [2**62, -2**62 - 1, 2**63 - 1, -2**63].map { |n| [n].pack(d).unpack1(d) } }
end
%w[Q J L! Q>].each { |d| t("unsigned #{d}") { [2**62, 2**63, 2**64 - 1].map { |n| [n].pack(d).unpack1(d) } } }
%w[c C s S n v l L N V q Q j J e g f d E G].each do |d|
  t("short #{d}") { ["".unpack("#{d}2"), "".unpack("#{d}*"), "".unpack1(d)] }
end
t("size l!") { %w[s! i! l! q! j].map { |d| [0].pack(d).size } }
t("Integer(nan)") { Integer(Float::NAN) }
t("Integer(inf)") { Integer(Float::INFINITY) }
t("flip-flop") { (1..10).select { |i| true if (i == 3)..(i == 5) } }
t("flip-flop exclusive") { (1..10).select { |i| true if (i == 3)...(i == 3) } }
t("no pattern") { case { a: 1 }; in { b: } then b; end }
t("no pattern key") { begin; case { a: 1 }; in { b: } then b; end; rescue NoMatchingPatternKeyError => e; [e.key, e.matchee]; end }
