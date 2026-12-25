# class: Hash
class SubHash < Hash; end

class ToHash
  def initialize(h) = @h = h
  def to_hash = @h
end

class ToAry
  def initialize(a) = @a = a
  def to_ary = @a
end

# <, <=, >, >=
t("<: subset") { [{ a: 1 } < { a: 1, b: 2 }, { a: 1 } < { a: 1 }, { a: 2 } < { a: 1, b: 2 }] }
t("<: wrong type") { { a: 1 } < 1 }
t("<=: subset") { [{ a: 1 } <= { a: 1, b: 2 }, { a: 1 } <= { a: 1 }, { a: 1, b: 2 } <= { a: 1 }] }
t(">: superset") { [{ a: 1, b: 2 } > { a: 1 }, { a: 1 } > { a: 1 }] }
t(">=: superset") { [{ a: 1, b: 2 } >= { a: 1 }, { a: 1 } >= { a: 1 }, { a: 1 } >= { a: 1, b: 2 }] }

# ==
t("==: equal") { [{ a: 1, b: 2 } == { b: 2, a: 1 }, { a: 1 } == { a: 2 }, {} == {}, { a: 1 } == "x"] }
t("==: to_hash") { { a: 1 } == ToHash.new({ a: 1 }) }

# [] and []=
t("[]: basic and default") { h = { a: 1 }; [h[:a], h[:z], Hash.new(9)[:z], {}[:a]] }
t("[]=: basic and grow") { h = { a: 1 }; h[:b] = 2; h[:a] = 10; h }
t("[]=: frozen") { { a: 1 }.freeze[:b] = 2 }

# any?
t("any?: basic") { [{ a: 1 }.any?, {}.any?, { a: 1, b: 2 }.any? { |k, v| v == 2 }] }

# assoc / rassoc (missing in missing_methods.txt)
t("assoc: missing check") { { a: 1, b: 2 }.assoc(:b) }
t("rassoc: missing check") { { a: 1, b: 2 }.rassoc(2) }

# clear
t("clear: normal") { h = { a: 1 }; [h.clear, h] }
t("clear: frozen") { { a: 1 }.freeze.clear }

# compact / compact!
t("compact: basic") { [{ a: 1, b: nil, c: false }.compact, {}.compact] }
t("compact!: changed and unchanged") { a = { a: 1, b: nil }; b = { a: 1 }; [a.compact!, a, b.compact!, b] }
t("compact!: frozen") { { a: nil }.freeze.compact! }

# compare_by_identity / compare_by_identity?
t("compare_by_identity: basic") { h = {}; h.compare_by_identity; k1 = +"a"; k2 = +"a"; h[k1] = 1; [h.compare_by_identity?, h[k1], h[k2]] }
t("compare_by_identity?: default") { {}.compare_by_identity? }
t("compare_by_identity: frozen") { {}.freeze.compare_by_identity }

# deconstruct_keys
t("deconstruct_keys: self") { h = { a: 1 }; h.deconstruct_keys([:a]).equal?(h) }

# default / default= / default_proc / default_proc=
t("default: basic") { h = Hash.new(:d); [h.default, h.default(:x), {}.default] }
t("default=: set") { h = {}; h.default = 5; [h[:missing], h.default] }
t("default=: frozen") { {}.freeze.default = 1 }
t("default_proc: basic") { h = Hash.new { |hh, k| hh[k] = k.to_s }; [h[:a], h.default_proc.class, {}.default_proc] }
t("default_proc=: set and nil") { h = {}; h.default_proc = ->(hh, k) { k * 2 }; r = h[3]; h.default_proc = nil; [r, h[3], h.default_proc] }
t("default_proc=: frozen") { {}.freeze.default_proc = ->(_, _) { 1 } }

# delete / delete_if
t("delete: found, missing, block") { h = { a: 1, b: 2 }; [h.delete(:a), h, h.delete(:z), h.delete(:z) { |k| "m#{k}" }] }
t("delete: frozen") { { a: 1 }.freeze.delete(:a) }
t("delete_if: block and no block") { h = { a: 1, b: 2, c: 3 }; [h.delete_if { |_, v| v.even? }, h, { a: 1 }.delete_if.to_a] }
t("delete_if: frozen") { { a: 1 }.freeze.delete_if { true } }

# dig
t("dig: nested and missing") { h = { a: { b: [10, 20] } }; [h.dig(:a, :b, 1), h.dig(:a, :z), {}.dig(:a)] }
t("dig: non-diggable") { { a: 1 }.dig(:a, :b) }

# each / each_key / each_pair / each_value
t("each: block and no block") { r = []; { a: 1, b: 2 }.each { |k, v| r << [k, v] }; [r, { a: 1 }.each.to_a, { a: 1, b: 2 }.each.size] }
t("each_key: block and no block") { r = []; { a: 1, b: 2 }.each_key { |k| r << k }; [r, { a: 1 }.each_key.to_a] }
t("each_pair: alias") { r = []; { a: 1 }.each_pair { |k, v| r << [k, v] }; r }
t("each_value: block and no block") { r = []; { a: 1, b: 2 }.each_value { |v| r << v }; [r, { a: 1 }.each_value.to_a] }

# empty? / eql?
t("empty?: basic") { [{}.empty?, { a: nil }.empty?] }
t("eql?: basic") { [{ a: 1 }.eql?({ a: 1 }), { a: 1 }.eql?({ a: 1.0 }), { a: 1 }.eql?(ToHash.new({ a: 1 }))] }

# except
t("except: basic and empty") { [{ a: 1, b: 2, c: 3 }.except(:b, :z), { a: 1 }.except, {}.except(:a)] }

# fetch / fetch_values
t("fetch: basic, default, block") { h = { a: 1 }; [h.fetch(:a), h.fetch(:z, 9), h.fetch(:z) { |k| k.to_s }] }
t("fetch: missing raises") { { a: 1 }.fetch(:z) }
t("fetch_values: basic and block") { [{ a: 1, b: 2 }.fetch_values(:b, :a), { a: 1 }.fetch_values(:a, :z) { |k| k.to_s }, {}.fetch_values] }
t("fetch_values: missing raises") { { a: 1 }.fetch_values(:z) }

# filter / filter!
t("filter: alias") { { a: 1, b: 2 }.filter { |_, v| v == 2 } }
t("filter!: alias") { h = { a: 1, b: 2 }; [h.filter! { |_, v| v == 2 }, h] }

# flatten
t("flatten: default and level") { [{ a: [1, [2]] }.flatten, { a: [1, [2]] }.flatten(2), { a: [1, [2]] }.flatten(0), {}.flatten] }

# freeze
t("freeze: marks frozen") { h = { a: 1 }; [h.freeze.frozen?, h.equal?(h.freeze)] }

# has_key? / has_value? / include? / key? / member? / value?
t("has_key?: basic") { [{ a: nil }.has_key?(:a), { a: 1 }.has_key?(:b)] }
t("has_value?: basic") { [{ a: 1, b: nil }.has_value?(nil), { a: 1 }.has_value?(9)] }
t("include?: alias") { { a: 1 }.include?(:a) }
t("key?: alias") { { a: 1 }.key?(:a) }
t("member?: alias") { { a: 1 }.member?(:a) }
t("value?: alias") { { a: 1 }.value?(1) }

# hash
t("hash: stable") { [{ a: 1, b: 2 }.hash == { b: 2, a: 1 }.hash, { a: 1 }.hash.is_a?(Integer)] }

# inspect / to_s
t("inspect: basic and cyclic") { h = {}; h[:self] = h; [{ a: 1 }.inspect, {}.inspect, h.inspect] }
t("to_s: alias") { { a: 1 }.to_s }

# invert
t("invert: basic and dup") { [{ a: 1, b: 2 }.invert, { a: 1, b: 1 }.invert, {}.invert] }

# keep_if
t("keep_if: block and no block") { h = { a: 1, b: 2 }; [h.keep_if { |_, v| v == 2 }, h, { a: 1 }.keep_if.to_a] }
t("keep_if: frozen") { { a: 1 }.freeze.keep_if { false } }

# key / keys / values / length / size
t("key: found and missing") { [{ a: 1, b: 1 }.key(1), { a: 1 }.key(9), {}.key(1)] }
t("keys: basic") { [{ a: 1, b: 2 }.keys, {}.keys] }
t("values: basic") { [{ a: 1, b: 2 }.values, {}.values] }
t("length: basic") { [{ a: 1, b: 2 }.length, {}.length] }
t("size: alias") { { a: 1, b: 2 }.size }

# merge / merge! / update
t("merge: basic, multi, block") { [{ a: 1, b: 2 }.merge({ b: 3, c: 4 }), { a: 1 }.merge({ b: 2 }, { c: 3 }), { a: 1 }.merge({ a: 2 }) { |_, o, n| o + n }, { a: 1 }.merge] }
t("merge: to_hash and wrong type") { [{ a: 1 }.merge(ToHash.new({ b: 2 })), (begin; { a: 1 }.merge(1); rescue => e; e.class; end)] }
t("merge!: basic and block") { h = { a: 1, b: 2 }; [h.merge!({ b: 3 }) { |_, o, n| o + n }, h] }
t("merge!: frozen") { { a: 1 }.freeze.merge!({ b: 2 }) }
t("update: alias") { h = { a: 1 }; [h.update({ b: 2 }), h] }

# rehash (missing in missing_methods.txt)
t("rehash: missing check") { h = { a: 1 }; h.rehash }

# reject / reject! / select / select!
t("reject: block and no block") { [{ a: 1, b: 2 }.reject { |_, v| v == 1 }, { a: 1 }.reject.to_a] }
t("reject!: changed and unchanged") { a = { a: 1, b: 2 }; b = { a: 1 }; [a.reject! { |_, v| v == 2 }, a, b.reject! { |_, v| v == 9 }, b] }
t("reject!: frozen") { { a: 1 }.freeze.reject! { true } }
t("select: block and no block") { [{ a: 1, b: 2 }.select { |_, v| v == 2 }, { a: 1 }.select.to_a] }
t("select!: changed and unchanged") { a = { a: 1, b: 2 }; b = { a: 2 }; [a.select! { |_, v| v == 2 }, a, b.select! { |_, v| v == 2 }, b] }
t("select!: frozen") { { a: 1 }.freeze.select! { false } }

# replace
t("replace: normal and to_hash") { h = { a: 1 }; [h.replace({ b: 2 }), h, h.replace(ToHash.new({ c: 3 }))] }
t("replace: frozen") { { a: 1 }.freeze.replace({ b: 2 }) }

# ruby2_keywords_hash / ruby2_keywords_hash?
t("ruby2_keywords_hash: basic") { h = { a: 1 }; k = Hash.ruby2_keywords_hash(h); [Hash.ruby2_keywords_hash?(h), Hash.ruby2_keywords_hash?(k), k] }
t("ruby2_keywords_hash?: basic") { [Hash.ruby2_keywords_hash?({}), Hash.ruby2_keywords_hash?(Hash.ruby2_keywords_hash({}))] }

# shift
t("shift: normal and empty") { h = { a: 1, b: 2 }; [h.shift, h, {}.shift, Hash.new(:d).shift] }
t("shift: frozen") { { a: 1 }.freeze.shift }

# slice / store
t("slice: basic and missing") { [{ a: 1, b: 2, c: 3 }.slice(:c, :a, :z), {}.slice(:a)] }
t("store: alias") { h = {}; [h.store(:a, 1), h] }

# to_a / to_h / to_hash / to_proc
t("to_a: basic") { [{ a: 1, b: 2 }.to_a, {}.to_a] }
t("to_h: self, subclass, block") { h = { a: 1 }; [h.to_h.equal?(h), SubHash[:a, 1].to_h.class, { a: 1 }.to_h { |k, v| [k.to_s, v * 2] }] }
t("to_hash: self") { h = { a: 1 }; h.to_hash.equal?(h) }
t("to_proc: basic") { p = { a: 1 }.to_proc; [p.call(:a), p.call(:z)] }

# transform_keys / transform_keys! / transform_values / transform_values!
t("transform_keys: hash, block, both, no block") { h = { a: 1, b: 2 }; [h.transform_keys(&:to_s), h.transform_keys(a: :x), h.transform_keys(a: :x, &:to_s), h.transform_keys.to_a] }
t("transform_keys!: normal and frozen") { h = { a: 1 }; [h.transform_keys!(&:to_s), h] }
t("transform_keys!: frozen") { { a: 1 }.freeze.transform_keys!(&:to_s) }
t("transform_values: block and no block") { h = { a: 1, b: 2 }; [h.transform_values { |v| v * 10 }, h.transform_values.to_a] }
t("transform_values!: normal") { h = { a: 1, b: 2 }; [h.transform_values! { |v| v + 1 }, h] }
t("transform_values!: frozen") { { a: 1 }.freeze.transform_values! { |v| v } }

# try_convert
t("try_convert: hash, to_hash, other") { [Hash.try_convert({ a: 1 }), Hash.try_convert(ToHash.new({ b: 2 })), Hash.try_convert(1), Hash.try_convert(nil)] }

# values_at
t("values_at: basic and default") { [{ a: 1, b: 2 }.values_at(:b, :z, :a), Hash.new(0).values_at(:x, :y)] }
