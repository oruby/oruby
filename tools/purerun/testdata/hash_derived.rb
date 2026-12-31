# what a Hash made from another keeps: default, class, identity comparison
D = Class.new(Hash)
t("to_h of a subclass") { h = D.new(5); h["a"] = 1; r = h.to_h; [r.class, r["b"], D.new { |_, k| k }.to_h[:b], D.new.compare_by_identity.to_h.compare_by_identity?] }
t("to_h leaves the receiver") { h = D.new; h[1] = 2; r = h.to_h; r[3] = 4; [h.keys, r.keys] }
t("except") { h = {a: 1}; h.default = 42; [h.except(:a).default, h.except.default, D.new(3).except.class, D.new(3).except.default] }
t("select reject default") { h = Hash.new(7).merge!(a: 1); [h.select { true }.default, h.reject { false }.default, h.slice(:a).default, h.filter_map { 1 }, h.compact.default, h.transform_values { 1 }.default, h.transform_keys(&:to_s).default, h.merge({}).default, h.dup.default, h.invert.default] }
a, b = "a".dup, "a".dup
i = {}.compare_by_identity
i[a] = 1
i[b] = 2
t("identity") { [i.slice(a, b), i.except, i.except(b), i.transform_values { |v| v }, Hash[i], i.select { true }, i.reject { false }, i.filter { true }, i.compact, i.merge({}), i.dup, i.to_h, i.transform_keys { |k| k }, i.invert, i.to_h { |k, v| [k, v] }, i.sort_by { 1 }.to_h].map { |r| [r.compare_by_identity?, r.size] } }
t("identity empty") { e = {}.compare_by_identity; [e.slice(1), e.except, e.transform_values { 1 }, Hash[e], e.select { 1 }, e.reject { 1 }, e.compact, e.merge({})].map(&:compare_by_identity?) }
t("identity transform_keys!") { g = {}.compare_by_identity; g[1] = 1; g[2] = 2; g.transform_keys! { "x".dup }; [g.compare_by_identity?, g.size] }
t("transform_keys! default") { h = Hash.new(0); h[:a] = 1; h.transform_keys!(&:to_s); x = h[:b]; h.transform_keys!({"a" => :a}); [x, h[:b], h] }
t("transform_keys! default proc") { h = Hash.new { |_, k| [k] }; h[:a] = 1; h.transform_keys!(&:to_s); [h, h[:b]] }
t("transform_keys! own default") { h = Class.new(Hash) { def default(key = nil) = key }.new; h[:a] = 1; h.transform_keys!(&:to_s); [h.keys, h[:b]] }
t("transform_keys 1") { {a: 1}.transform_keys(1) }
t("transform_keys nil") { {a: 1}.transform_keys(nil) { |k| k } }
t("transform_keys! nil") { {a: 1}.transform_keys!(nil) }
t("transform_keys to_hash") { o = Object.new; def o.to_hash = {a: :z}; [{a: 1}.transform_keys(o), {a: 1, b: 2}.transform_keys!(o)] }
t("dig method_missing") { x = Class.new { undef_method :respond_to?; def method_missing(n, *r) = n == :dig ? r : super }; [{a: x.new}.dig(:a, 0), [x.new].dig(0, 1, 2)] }
t("dig private") { x = Class.new { private def dig(*r) = r }; {a: x.new}.dig(:a, 0) }
t("dig none") { {a: 1}.dig(:a, 0) }
t("dig none in Array") { [1].dig(0, 0) }
t("compact! indexed") do
  seen = []
  c = Class.new { define_method(:eql?) { |o| seen << o; equal?(o) }; def hash = 42 }
  h = {}
  40.times { |n| h[n] = (n % 3 == 0 ? nil : n) }
  x, y = c.new, c.new
  h[x] = nil
  h[y] = 1
  h.compact!
  seen.clear
  [h.size, h.key?(x), seen.any? { |o| o.equal?(y) }, h.key?(y), 40.times.all? { |n| h.key?(n) == (n % 3 != 0) }]
end
